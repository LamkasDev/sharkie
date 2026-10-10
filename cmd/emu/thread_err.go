package emu

import "unsafe"

// GetErrnoAddress returns address of the errno variable for current thread.
func GetErrnoAddress() uintptr {
	thread := GetCurrentThread()
	return uintptr(unsafe.Pointer(&thread.Errno))
}

// GetErrno returns error number of current thread.
func GetErrno() uintptr {
	return uintptr(GetCurrentThread().Errno)
}

// SetErrno sets error number for current thread.
func SetErrno(err uintptr) {
	GetCurrentThread().Errno = uint32(err)
}
