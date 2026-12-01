//go:build windows

package translation

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// allocHostMemory maps zeroed, host-only read/write memory outside the guest's allocations.
func allocHostMemory(size int) ([]byte, error) {
	addr, err := windows.VirtualAlloc(0, uintptr(size), windows.MEM_RESERVE|windows.MEM_COMMIT, windows.PAGE_READWRITE)
	if err != nil {
		return nil, err
	}

	return unsafe.Slice((*byte)(unsafe.Pointer(addr)), size), nil
}
