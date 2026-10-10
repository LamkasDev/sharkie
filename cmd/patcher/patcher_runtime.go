package patcher

import "sync"

var GlobalPatcherRuntime = NewPatcherRuntime()

// PatcherRuntime keeps track of runtime patching state.
type PatcherRuntime struct {
	FailedPatchAddresses map[uint64]bool
	mutex                sync.RWMutex
}

// NewPatcherRuntime creates a new PatcherRuntime.
func NewPatcherRuntime() *PatcherRuntime {
	return &PatcherRuntime{
		FailedPatchAddresses: make(map[uint64]bool),
	}
}

// IsTcbAccess checks if the instruction at the given instruction pointer is a flagged TCB access.
func (pr *PatcherRuntime) IsTcbAccess(rip uint64) bool {
	pr.mutex.RLock()
	defer pr.mutex.RUnlock()
	return pr.FailedPatchAddresses[rip]
}

func (pr *PatcherRuntime) recordTcbAccess(rip uint64) {
	pr.mutex.Lock()
	defer pr.mutex.Unlock()
	pr.FailedPatchAddresses[rip] = true
}
