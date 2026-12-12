package asm

import (
	"math"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// guestEntryMutex guards gcDone and the gate transitions; guest admission
	// itself is lock-free. gcMutex serializes collectors and module-loading GC windows.
	guestEntryMutex sync.Mutex
	gcMutex         sync.Mutex
	gcTickerOnce    sync.Once
	gcDone          chan struct{}
	guestParked     = make(chan struct{}, 1)
	hostGCPercent   = 100
	hostMemoryLimit = int64(math.MaxInt64)
	heapGoal        atomic.Uint64
	nextGCAttempt   atomic.Int64

	// Callbacks to coordinate guest/host stack transitions.
	GuestEnterCallback func()
	GuestLeaveCallback func()

	// TrackedFaultsInFlight reports whether a thread waits in the tracked-page
	// fault handler, which a stop-the-world cannot preempt. Nil means never.
	TrackedFaultsInFlight func() bool

	// GCFence is independently owned by the PM4 walker.
	GCFence            atomic.Bool
	NeedsGC            atomic.Bool
	GCInProgress       atomic.Bool
	ActiveGuestThreads atomic.Int32
)

// SetupCooperativeGC keeps automatic collection away from native guest stacks.
func SetupCooperativeGC() {
	gcTickerOnce.Do(func() {
		if previous := debug.SetGCPercent(-1); previous >= 0 {
			hostGCPercent = previous
		}

		// GOMEMLIMIT can trigger GC even with GOGC disabled. Apply it only while
		// guest stacks are parked, just like the normal allocation-based trigger.
		hostMemoryLimit = debug.SetMemoryLimit(math.MaxInt64)
		heapGoal.Store(128 << 20)
		go func() {
			samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				// Unlike ReadMemStats, metrics.Read does not stop the world.
				metrics.Read(samples)
				if samples[0].Value.Uint64() >= heapGoal.Load() {
					NeedsGC.Store(true)
				}
			}
		}()
	})
}

// WithHostGC permits automatic GC during allocation-heavy host work such as
// loading and patching modules. The caller must already be on a Go stack and
// must not call guest code or nest another GC window inside work.
func WithHostGC(work func() error) error {
	gcMutex.Lock()
	defer gcMutex.Unlock()
	closeGCGate()
	defer openGCGate()
	for ActiveGuestThreads.Load() != 0 {
		<-guestParked
	}

	debug.SetGCPercent(hostGCPercent)
	debug.SetMemoryLimit(hostMemoryLimit)
	defer func() {
		// Disabling GC waits for any concurrent mark to finish. Only then may
		// threads resume on native stacks.
		debug.SetMemoryLimit(math.MaxInt64)
		debug.SetGCPercent(-1)
	}()
	err := work()

	// Release decoding buffers and the final patch batch before resuming play.
	runtime.GC()
	updateHeapGoal()

	return err
}

// CheckAndRunGC services heap pressure at native -> Go boundaries. A guest
// which does not park promptly must not freeze the whole game for 500 ms.
func CheckAndRunGC() {
	if !NeedsGC.Load() || !gcMutex.TryLock() {
		return
	}
	defer gcMutex.Unlock()
	if !NeedsGC.Load() {
		return
	}
	now := time.Now().UnixNano()
	if ActiveGuestThreads.Load() != 0 && now < nextGCAttempt.Load() {
		return
	}
	closeGCGate()
	defer openGCGate()
	if ActiveGuestThreads.Load() != 0 {
		timer := time.NewTimer(2 * time.Millisecond)
		defer timer.Stop()
		for ActiveGuestThreads.Load() != 0 {
			select {
			case <-guestParked:
			case <-timer.C:
				// Keep the request pending; a boundary with no active guests
				// can still collect immediately, otherwise retry at most 10/s.
				nextGCAttempt.Store(time.Now().Add(100 * time.Millisecond).UnixNano())
				return
			}
		}
	}

	// The fault's worker may need a lock a stopped goroutine holds, so a
	// collection now could never stop the faulting thread. Retry shortly.
	if TrackedFaultsInFlight != nil && TrackedFaultsInFlight() {
		nextGCAttempt.Store(time.Now().Add(10 * time.Millisecond).UnixNano())

		return
	}
	runtime.GC()
	updateHeapGoal()
}

// GuestEnter admits the calling thread back into guest code, waiting while
// a collection or the PM4 walker's fence holds the gate closed.
func GuestEnter() {
	if GuestEnterCallback != nil {
		GuestEnterCallback()
	}
	for {
		// Publish the entry before checking the gate. A collector stores
		// GCInProgress before reading ActiveGuestThreads, so with sequentially
		// consistent atomics one side always sees the other, and the common
		// path never touches guestEntryMutex.
		ActiveGuestThreads.Add(1)
		if !GCInProgress.Load() && !GCFence.Load() {
			return
		}
		backOutOfGuest()

		// gcDone is only stable under guestEntryMutex.
		guestEntryMutex.Lock()
		if GCInProgress.Load() {
			done := gcDone
			guestEntryMutex.Unlock()
			<-done
			continue
		}
		guestEntryMutex.Unlock()
		runtime.Gosched()
	}
}

// backOutOfGuest withdraws a refused entry and wakes a collector that may
// have seen it.
func backOutOfGuest() {
	ActiveGuestThreads.Add(-1)
	if GCInProgress.Load() {
		select {
		case guestParked <- struct{}{}:
		default:
		}
	}
}

func GuestLeave() {
	if GuestLeaveCallback != nil {
		GuestLeaveCallback()
	}
	ActiveGuestThreads.Add(-1)
	if GCInProgress.Load() {
		select {
		case guestParked <- struct{}{}:
		default:
		}
	}
}

func openGCGate() {
	guestEntryMutex.Lock()
	GCInProgress.Store(false)
	close(gcDone)
	guestEntryMutex.Unlock()
}

// closeGCGate requires gcMutex. GuestLeave signals when a native thread parks.
func closeGCGate() {
	guestEntryMutex.Lock()
	gcDone = make(chan struct{})
	GCInProgress.Store(true)
	guestEntryMutex.Unlock()
}

func updateHeapGoal() {
	samples := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(samples)
	live := samples[0].Value.Uint64()

	// Bound garbage accumulated between safe collections, without repeatedly
	// collecting a large persistent shader/resource cache.
	headroom := min(max(live/2, 64<<20), 256<<20)
	heapGoal.Store(live + headroom)
	NeedsGC.Store(false)
	nextGCAttempt.Store(0)
}
