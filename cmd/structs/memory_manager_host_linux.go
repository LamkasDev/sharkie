//go:build linux

package structs

import (
	"syscall"
	"unsafe"
)

// hostPageSize is the granularity mincore reports residency at.
const hostPageSize = 4096

// isHostRangeMapped reports whether any host page in the range is mapped;
// mincore fails with ENOMEM for ranges containing unmapped pages.
func isHostRangeMapped(address, size uintptr) bool {
	start := address &^ (hostPageSize - 1)
	end := (address + size + hostPageSize - 1) &^ (hostPageSize - 1)
	var residency [1]byte
	for page := start; page < end; page += hostPageSize {
		_, _, errno := syscall.Syscall(syscall.SYS_MINCORE, page, hostPageSize, uintptr(unsafe.Pointer(&residency[0])))
		if errno != syscall.ENOMEM {
			return true
		}
	}

	return false
}
