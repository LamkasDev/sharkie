package posix

import (
	"encoding/binary"
	"unsafe"
)

// Guest errno values use the PS4/FreeBSD ABI, independent of the host OS.
const (
	EPERM        = 1
	ENOENT       = 2
	ESRCH        = 3
	EBADF        = 9
	EDEADLK      = 11
	ENOMEM       = 12
	EACCES       = 13
	EFAULT       = 14
	EBUSY        = 16
	EEXIST       = 17
	EXDEV        = 18
	ENOTDIR      = 20
	EISDIR       = 21
	EINVAL       = 22
	ESPIPE       = 29
	EAGAIN       = 35
	ETIMEDOUT    = 60
	ENAMETOOLONG = 63
	ENOTEMPTY    = 66
	EOVERFLOW    = 84
)

const ERR_PTR = ^uintptr(0)
const ERR_PTRI = -1
const ERR_HANDLE = ^uint32(0)

// ResolveHandle converts a guest handle (double pointer) into a host structs pointer.
// Returns the structs pointer and 0 on success, or nil and an error code (EINVAL).
func ResolveHandle[T any](handlePtr *uintptr) (*T, uintptr) {
	if handlePtr == nil {
		return nil, EINVAL
	}

	ptr := *handlePtr
	if ptr == 0 {
		return nil, EINVAL
	}

	return (*T)(unsafe.Pointer(ptr)), 0
}

func WriteAddress(addressPtr uintptr, address uintptr) {
	handleSlice := unsafe.Slice((*byte)(unsafe.Pointer(addressPtr)), 8)
	binary.LittleEndian.PutUint64(handleSlice, uint64(address))
}

func WriteResult(resultPtr uintptr, result uint32) {
	resultSlice := unsafe.Slice((*byte)(unsafe.Pointer(resultPtr)), 4)
	binary.LittleEndian.PutUint32(resultSlice, result)
}
