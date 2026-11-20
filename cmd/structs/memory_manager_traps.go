package structs

import (
	"sync/atomic"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
)

func init() {
	posix.HookPrepareGuestWrite = GlobalMemoryManager.PrepareGuestWrite
}

// PrepareGuestWrite makes tracked pages of a range writable before the host
// kernel writes them, e.g. in a file read, which fails with EFAULT on a
// protected page instead of faulting. An atomic add of zero is a write
// access that leaves the data unchanged, so the fault handler services it
// like a guest write.
func (m *MemoryManager) PrepareGuestWrite(address, size uintptr) {
	if size == 0 {
		return
	}
	end := address + size
	for page := address &^ (posix.SystemPageSize - 1); page < end; page += posix.SystemPageSize {
		m.Lock.Lock()
		record, ok := m.Pages[page>>posix.SystemPageShift]
		tracked := ok && len(record.Resources) != 0
		m.Lock.Unlock()
		if !tracked {
			continue
		}

		// The page's first word lies in the range or before it; either way
		// it is guest memory of the same page.
		atomic.AddUint32((*uint32)(unsafe.Pointer(page)), 0)
	}
}
