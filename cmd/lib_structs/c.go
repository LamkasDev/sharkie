package lib_structs

import "C"
import (
	"bytes"
	"unsafe"
)

// Cstring represents a C-style null-terminated string (const char*).
type Cstring unsafe.Pointer

func CString(ptr Cstring, s string) {
	if ptr == nil {
		return
	}
	dest := unsafe.Slice((*byte)(ptr), len(s)+1)
	copy(dest, s)
	dest[len(s)] = 0
}

func GoString(s Cstring) string {
	if s == nil {
		return ""
	}
	return C.GoString((*C.char)(s))
}

// CStringFixed writes s into a fixed-size buffer, truncated to leave room for the NUL, zeroing the rest.
func CStringFixed(buf []byte, s string) {
	if len(buf) == 0 {
		return
	}
	n := copy(buf[:len(buf)-1], s)
	clear(buf[n:])
}

// GoStringFixed reads a NUL-padded string from a fixed-size buffer, which may lack the NUL when full.
func GoStringFixed(buf []byte) string {
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		return string(buf[:i])
	}

	return string(buf)
}
