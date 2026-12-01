//go:build linux

package translation

import "syscall"

// allocHostMemory maps zeroed, host-only read/write memory outside the guest's allocations.
func allocHostMemory(size int) ([]byte, error) {
	return syscall.Mmap(-1, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
}
