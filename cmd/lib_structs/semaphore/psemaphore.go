package semaphore

import (
	"math"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/cond"
)

const (
	PSemaphoreMagic    = 0x736D
	PSemaphoreValueMax = math.MaxInt32
)

var (
	// PSemaphoreRepo maps guest addresses (uintptr) to host semaphores (*CondWaitable).
	PSemaphoreRepo = map[uintptr]*cond.CondWaitable{}

	// PSemaphoreLock protects PSemaphoreRepo, so multiple threads can look up locks safely.
	PSemaphoreLock sync.RWMutex
)

type PSemaphore struct {
	Magic       uint16
	Flags       uint16
	WaitAddress uint32
	Value       int32
	Pshared     int32
	_           [16]byte
}

const PSemaphoreSize = unsafe.Sizeof(PSemaphore{})

// TryAcquire must also be used while holding the host wait mutex: fast-path
// waiters and posters do not take that mutex when updating the guest value.
func (semaphore *PSemaphore) TryAcquire() bool {
	for {
		value := atomic.LoadInt32(&semaphore.Value)
		if value <= 0 {
			return false
		}
		if atomic.CompareAndSwapInt32(&semaphore.Value, value, value-1) {
			return true
		}
	}
}

// TryPost increments the guest value without wrapping on overflow.
func (semaphore *PSemaphore) TryPost() bool {
	for {
		value := atomic.LoadInt32(&semaphore.Value)
		if value == PSemaphoreValueMax {
			return false
		}
		if atomic.CompareAndSwapInt32(&semaphore.Value, value, value+1) {
			return true
		}
	}
}

// GetPSemaphore retrieves or creates CondWaitable corresponding to a guest address.
func GetPSemaphore(guestAddress uintptr) *cond.CondWaitable {
	PSemaphoreLock.RLock()
	semaphore, ok := PSemaphoreRepo[guestAddress]
	PSemaphoreLock.RUnlock()
	if ok {
		return semaphore
	}

	// Create new semaphore.
	PSemaphoreLock.Lock()
	defer PSemaphoreLock.Unlock()
	if semaphore, ok = PSemaphoreRepo[guestAddress]; ok {
		return semaphore
	}

	semaphore = cond.NewCondWaitable()
	PSemaphoreRepo[guestAddress] = semaphore
	return semaphore
}
