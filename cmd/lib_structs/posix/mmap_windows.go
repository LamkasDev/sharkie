//go:build windows

package posix

import (
	"fmt"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/sys_struct"
	"golang.org/x/sys/windows"
)

// MemoryProtToWindowsProt converts memory protection flags to Windows VirtualAlloc flags.
func MemoryProtToWindowsProt(prot int32) uintptr {
	isRead := (prot&PROT_READ) != 0 || (prot&PROT_GPU_READ) != 0
	isWrite := (prot&PROT_WRITE) != 0 || (prot&PROT_GPU_WRITE) != 0
	isExec := (prot & PROT_EXEC) != 0

	switch {
	case isExec && isWrite:
		return windows.PAGE_EXECUTE_READWRITE
	case isExec:
		return windows.PAGE_EXECUTE_READ
	case isWrite:
		return windows.PAGE_READWRITE
	case isRead:
		return windows.PAGE_READONLY
	default:
		return windows.PAGE_NOACCESS
	}
}

// WindowsAllocationGranularity is the alignment VirtualAlloc requires for reservation base addresses.
const WindowsAllocationGranularity = uintptr(0x10000) // 64KB

func AllocKernelMemory(addr uintptr, length uint64, prot, flags int32, alignment uintptr) (uintptr, error) {
	allocationType := uintptr(windows.MEM_RESERVE | windows.MEM_COMMIT)
	if alignment < WindowsAllocationGranularity {
		alignment = WindowsAllocationGranularity
	}
	addr = GetNextAlignedAddress(addr, length, alignment)
	winProt := MemoryProtToWindowsProt(prot)
	allocatedAddr, _, err := sys_struct.VirtualAlloc.Call(addr, uintptr(length), allocationType, winProt)
	if allocatedAddr == 0 && flags&MAP_FIXED == 0 {
		// Like mmap without MAP_FIXED, treat the address as a hint and let the OS pick.
		allocatedAddr, _, err = sys_struct.VirtualAlloc.Call(0, uintptr(length), allocationType, winProt)
	}
	if allocatedAddr == 0 {
		return 0, err
	}

	return allocatedAddr, nil
}

func FreeKernelMemory(addr uintptr, length uint64) (uintptr, error) {
	// Views of section-backed (GPU-shared) memory cannot be decommitted; unmap the view instead.
	var info windows.MemoryBasicInformation
	if err := windows.VirtualQuery(addr, &info, unsafe.Sizeof(info)); err == nil && info.Type == 0x40000 { // MEM_MAPPED
		if err = windows.UnmapViewOfFile(info.AllocationBase); err != nil {
			return 0, err
		}
		return addr, nil
	}
	ret, _, err := sys_struct.VirtualFree.Call(
		addr,
		uintptr(length),
		windows.MEM_DECOMMIT,
	)
	if ret == 0 {
		return 0, err
	}

	return ret, nil
}

func ProtectKernelMemory(addr uintptr, length uint64, prot int32) (uintptr, error) {
	var oldProt uint32
	ret, _, err := sys_struct.VirtualProtect.Call(
		addr,
		uintptr(length),
		MemoryProtToWindowsProt(prot),
		uintptr(unsafe.Pointer(&oldProt)),
	)
	if ret == 0 {
		return 0, err
	}

	return ret, nil
}

func MapVulkanMemory(addr uintptr, length uint64, handle uintptr, backingOffset uint64) error {
	ret, _, _ := sys_struct.UnmapViewOfFile.Call(addr)
	_ = ret // unmapping an unmapped view is fine
	allocatedAddr, _, err := sys_struct.MapViewOfFileEx.Call(
		handle,
		0xF001F|0x20, // FILE_MAP_ALL_ACCESS | FILE_MAP_EXECUTE, so guests may mprotect views to PROT_EXEC.
		uintptr(backingOffset>>32),
		uintptr(backingOffset&0xFFFFFFFF),
		uintptr(length),
		addr,
	)
	if allocatedAddr == 0 {
		return err
	}
	if allocatedAddr != addr {
		return fmt.Errorf("MapVulkanMemory: failed to map at fixed address")
	}

	return nil
}
