package rwlock

import "sync"

// GuestRWLock implements the custom RWLock mechanism
type GuestRWLock struct {
	Mu    sync.RWMutex
	Owner uintptr
}

func NewGuestRWLock() *GuestRWLock {
	return &GuestRWLock{}
}

var (
	// RwlockRepo maps guest addresses (uintptr) to host rwlocks (*GuestRWLock).
	RwlockRepo sync.Map

	// RwlockLock serializes static rwlock initialization in guest memory.
	RwlockLock sync.Mutex
)

// GetRwlock retrieves or creates Go GuestRWLock corresponding to a guest address.
func GetRwlock(guestAddress uintptr) *GuestRWLock {
	if rwlock, ok := RwlockRepo.Load(guestAddress); ok {
		return rwlock.(*GuestRWLock)
	}
	rwlock, _ := RwlockRepo.LoadOrStore(guestAddress, NewGuestRWLock())

	return rwlock.(*GuestRWLock)
}
