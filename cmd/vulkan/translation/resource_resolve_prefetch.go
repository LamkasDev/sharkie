package translation

import (
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
)

// Resolve slot states. A pending slot is claimed by exactly one side; the
// worker moves it to working and then ready, the render thread to inline.
const (
	resolveSlotPending uint32 = iota
	resolveSlotWorking
	resolveSlotReady
	resolveSlotInline
)

// resolveWaitSpins bounds the busy wait for a slot the worker is resolving
// before yielding; one resolution takes a few microseconds.
const resolveWaitSpins = 4096

// resolveSlot holds one bind's resolution, filled by whichever side claims it.
type resolveSlot struct {
	state    atomic.Uint32
	bind     *gpu.LiverpoolBindResources
	resolved resolvedBind
}

// resolveJob is one prefetch step in translation order; a bind to resolve
// into a slot or a const RAM dump later binds' scalar loads must see.
type resolveJob struct {
	bind *gpu.LiverpoolBindResources
	dump *gpu.LiverpoolConstRamDump
	slot int
}

// resolvePrefetcher resolves one ring work's binds on a persistent worker
// thread ahead of the render thread, which takes them in the same order.
// Slots and their access storage are reused across ring works.
type resolvePrefetcher struct {
	jobs  []resolveJob
	slots []*resolveSlot
	used  int

	// cursor is the render thread's next slot; active is cleared when the
	// translation order stops matching the queued binds.
	cursor  int
	active  bool
	running bool
	stop    atomic.Bool
	worker  sync.WaitGroup

	// wake starts the worker on a ring work, carrying the render thread's
	// CPU so the worker can share its last-level cache.
	wake chan int

	// shadow replays the const RAM dumps the worker has passed.
	shadow gpu.DwordBlocks
}

// addSlot queues a pending slot for a bind and returns its index.
func (p *resolvePrefetcher) addSlot(bind *gpu.LiverpoolBindResources) int {
	if p.used == len(p.slots) {
		p.slots = append(p.slots, new(resolveSlot))
	}
	slot := p.slots[p.used]
	slot.state.Store(resolveSlotPending)
	slot.bind = bind
	p.used++

	return p.used - 1
}

// TranslateStreams records the streams' remaining commands in order while a
// worker resolves their binds' resources ahead of recording.
func (t *GpuTranslator) TranslateStreams(frame uint64, streams ...*gpu.LiverpoolCommandStream) {
	t.startResolvePrefetch(streams)
	defer t.stopResolvePrefetch()
	for _, stream := range streams {
		t.Translate(frame, stream)
	}
}

// startResolvePrefetch queues the streams' remaining binds and const RAM
// dumps in translation order and starts the worker. Debug dumps log from
// the resolver in recording order, so they resolve inline instead.
func (t *GpuTranslator) startResolvePrefetch(streams []*gpu.LiverpoolCommandStream) {
	p := &t.resolvePrefetch
	clear(p.jobs)
	p.jobs, p.used, p.cursor, p.active = p.jobs[:0], 0, 0, false
	if t.IsDebugDumpEnabled() {
		return
	}
	for _, stream := range streams {
		for _, command := range stream.Commands[stream.CommandIndex:] {
			switch command.Type {
			case gpu.LiverpoolCommandTypeBindResources:
				bind := &stream.BindResources[command.Index]
				p.jobs = append(p.jobs, resolveJob{bind: bind, slot: p.addSlot(bind)})
			case gpu.LiverpoolCommandTypeConstRamDump:
				p.jobs = append(p.jobs, resolveJob{dump: &stream.ConstRamDumps[command.Index]})
			}
		}
	}
	if p.used == 0 {
		return
	}

	if p.wake == nil {
		p.wake = make(chan int, 1)
		go t.resolvePrefetchWorker(p)
	}
	p.active, p.running = true, true
	p.stop.Store(false)
	p.worker.Add(1)
	p.wake <- currentCpu()
}

// stopResolvePrefetch stops the worker and waits for it, so the slots and
// the streams' commands can be reused.
func (t *GpuTranslator) stopResolvePrefetch() {
	p := &t.resolvePrefetch
	if !p.running {
		return
	}
	p.stop.Store(true)
	p.worker.Wait()
	p.running, p.active = false, false
}

// resolvePrefetchWorker runs each woken ring work's prefetch on one locked
// OS thread, kept on the render thread's last-level cache; the render
// thread reads every record it writes and a cross-cache transfer costs
// most of what resolving saved.
func (t *GpuTranslator) resolvePrefetchWorker(p *resolvePrefetcher) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var affinity cacheAffinity
	for cpu := range p.wake {
		affinity.follow(cpu)
		t.runResolvePrefetch(p)
		p.worker.Done()
	}
}

// runResolvePrefetch resolves the queued binds in order, replaying const RAM
// dumps into its own shadow and skips slots the render thread claimed.
func (t *GpuTranslator) runResolvePrefetch(p *resolvePrefetcher) {
	p.shadow.Reset()
	for _, job := range p.jobs {
		if p.stop.Load() {
			return
		}
		if job.dump != nil {
			if _, _, ok := t.constRamDumpTarget(job.dump); ok {
				p.shadow.Store(job.dump.Address, job.dump.Data)
			}
			continue
		}
		slot := p.slots[job.slot]
		if slot.state.CompareAndSwap(resolveSlotPending, resolveSlotWorking) {
			t.resolveBind(job.bind, &p.shadow, &slot.resolved)
			slot.state.Store(resolveSlotReady)
		}
	}
}

// takeResolvedBind returns the resolution of the bind being recorded: the
// worker's when it claimed the slot first, otherwise one resolved here
// against the render thread's own const RAM shadow.
func (t *GpuTranslator) takeResolvedBind(bind *gpu.LiverpoolBindResources) *resolvedBind {
	p := &t.resolvePrefetch
	if !p.active || p.cursor >= p.used {
		t.resolveBind(bind, &t.constRamShadow, &t.inlineResolved)

		return &t.inlineResolved
	}
	slot := p.slots[p.cursor]
	p.cursor++

	// A bind out of queue order means every later slot is misaligned too.
	if slot.bind != bind {
		logger.Printf("resolve prefetch: bind order diverged at slot %d; resolving inline.\n", p.cursor-1)
		p.active = false
		t.resolveBind(bind, &t.constRamShadow, &t.inlineResolved)

		return &t.inlineResolved
	}
	if slot.state.CompareAndSwap(resolveSlotPending, resolveSlotInline) {
		t.resolveBind(bind, &t.constRamShadow, &slot.resolved)

		return &slot.resolved
	}

	waitResolveSlot(slot)

	return &slot.resolved
}

// waitResolveSlot waits for the worker to finish a slot it claimed,
// spinning briefly before yielding the processor.
func waitResolveSlot(slot *resolveSlot) {
	for spins := 0; slot.state.Load() != resolveSlotReady; spins++ {
		if spins >= resolveWaitSpins {
			runtime.Gosched()
		}
	}
}
