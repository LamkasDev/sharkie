package libc

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/libc"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000028E70
// __int64 __fastcall malloc_init(__int64)
func libSceLibcInternal__malloc_init() uintptr {
	runUserMallocInit()
	logger.Printf("%-132s %s initialized allocator.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("_malloc_init"),
	)

	return 0
}

// 0x0000000000028D60
// __int64 malloc()
func libSceLibcInternal_malloc(size uintptr) uintptr {
	address := GlobalGoAllocator.Malloc(size)
	if address == 0 {
		logger.Printf("%-132s %s failed due to allocation error.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("malloc"),
		)
		emu.SetErrno(ENOMEM)
		return 0
	}
	if logger.LogAlloc {
		logger.Printf("%-132s %s allocated %s bytes at %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("malloc"),
			color.Yellow.Sprintf("0x%X", size),
			color.Yellow.Sprintf("0x%X", address),
		)
	}

	return address
}

// 0x0000000000026AD0
// unsigned __int64 __fastcall memcpy(unsigned __int64 _RDI, __int64 _RSI, unsigned __int64 _RDX, __int64, __int64, __int64, char)
func libSceLibcInternal_memcpy(dst, src, n uintptr) uintptr {
	if n == 0 {
		return dst
	}
	dstSlice := unsafe.Slice((*byte)(unsafe.Pointer(dst)), n)
	srcSlice := unsafe.Slice((*byte)(unsafe.Pointer(src)), n)
	copy(dstSlice, srcSlice)

	return dst
}

// 0x0000000000027350
// unsigned __int64 __fastcall memset(unsigned __int64 _RDI, int _ESI, unsigned __int64 _RDX, double, __m128 _XMM1, __int64, __int64, __int64, char)
func libSceLibcInternal_memset(dst, c, n uintptr) uintptr {
	if n == 0 {
		return dst
	}
	dstSlice := unsafe.Slice((*byte)(unsafe.Pointer(dst)), n)
	fillValue := byte(c)
	for i := range dstSlice {
		dstSlice[i] = fillValue
	}

	return dst
}

// 0x0000000000028D80
// __int64 calloc()
func libSceLibcInternal_calloc(nmemb, size uintptr) uintptr {
	totalSize := nmemb * size
	address := libSceLibcInternal_malloc(totalSize)
	if address != 0 {
		libSceLibcInternal_memset(address, 0, totalSize)
	}

	return address
}

// 0x0000000000028D70
// __int64 __fastcall free(_QWORD)
func libSceLibcInternal_free(ptr uintptr) uintptr {
	if ptr == 0 {
		return 0
	}
	if !GlobalGoAllocator.Free(ptr) {
		logger.Printf("%-132s %s failed freeing untracked pointer %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("free"),
			color.Yellow.Sprintf("0x%X", ptr),
		)
		return 0
	}
	if logger.LogAlloc {
		logger.Printf("%-132s %s freed %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("free"),
			color.Yellow.Sprintf("0x%X", ptr),
		)
	}

	return 0
}

// 0x0000000000028D90
// __int64 realloc()
func libSceLibcInternal_realloc(ptr, newSize uintptr) uintptr {
	address := GlobalGoAllocator.Realloc(ptr, newSize)
	if address == 0 {
		logger.Printf("%-132s %s failed due to allocation error.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("realloc"),
		)
		emu.SetErrno(ENOMEM)
		return 0
	}
	if logger.LogAlloc {
		logger.Printf("%-132s %s reallocated %s to %s (newSize=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("realloc"),
			color.Yellow.Sprintf("0x%X", ptr),
			color.Yellow.Sprintf("0x%X", address),
			color.Yellow.Sprintf("0x%X", newSize),
		)
	}

	return address
}

// 0x00000000000279C0
// __int64 __fastcall reallocalign(unsigned __int64, unsigned __int64, __int64, __m128)
func libSceLibcInternal_reallocalign(ptr, newSize, alignment uintptr) uintptr {
	// Perform initial pointer checks.
	if alignment != 0 && (alignment&(alignment-1)) != 0 {
		logger.Printf("%-132s %s failed due to invalid alignment %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("reallocalign"),
			color.Yellow.Sprintf("0x%X", alignment),
		)
		emu.SetErrno(EINVAL)
		return ERR_PTR
	}
	address := GlobalGoAllocator.ReallocAligned(ptr, newSize, alignment)
	if address == 0 {
		logger.Printf("%-132s %s failed due to allocation error.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("reallocalign"),
		)
		emu.SetErrno(ENOMEM)
		return 0
	}
	if logger.LogAlloc {
		logger.Printf("%-132s %s reallocated %s to %s (newSize=%s, alignment=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("reallocalign"),
			color.Yellow.Sprintf("0x%X", ptr),
			color.Yellow.Sprintf("0x%X", address),
			color.Yellow.Sprintf("0x%X", newSize),
			color.Yellow.Sprintf("0x%X", alignment),
		)
	}

	return address
}

// 0x0000000000028DB0
// __int64 memalign()
func libSceLibcInternal_memalign(alignment, size uintptr) uintptr {
	// Perform initial pointer checks.
	if alignment != 0 && (alignment&(alignment-1)) != 0 {
		logger.Printf("%-132s %s failed due to invalid alignment %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("memalign"),
			color.Yellow.Sprintf("0x%X", alignment),
		)
		emu.SetErrno(EINVAL)
		return ERR_PTR
	}
	address := GlobalGoAllocator.MallocAligned(size, alignment)
	if address == 0 {
		logger.Printf("%-132s %s failed due to allocation error.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("memalign"),
		)
		emu.SetErrno(ENOMEM)
		return 0
	}
	if logger.LogAlloc {
		logger.Printf("%-132s %s allocated %s bytes at %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("memalign"),
			color.Yellow.Sprintf("0x%X", size),
			color.Yellow.Sprintf("0x%X", address),
		)
	}

	return address
}

// 0x0000000000028DC0
// __int64 posix_memalign()
func libSceLibcInternal_posix_memalign(outPtr *uintptr, alignment, size uintptr) uintptr {
	// POSIX requires a power-of-two alignment that is a multiple of the pointer size.
	if outPtr == nil || alignment < 8 || (alignment&(alignment-1)) != 0 {
		logger.Printf("%-132s %s failed due to invalid alignment %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("posix_memalign"),
			color.Yellow.Sprintf("0x%X", alignment),
		)

		return uintptr(EINVAL)
	}
	address := GlobalGoAllocator.MallocAligned(size, alignment)
	if address == 0 {
		logger.Printf("%-132s %s failed due to allocation error.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("posix_memalign"),
		)

		return uintptr(ENOMEM)
	}
	*outPtr = address

	return 0
}

// 0x0000000000028DA0
// __int64 aligned_alloc()
func libSceLibcInternal_aligned_alloc(alignment, size uintptr) uintptr {
	// Perform initial pointer checks.
	if alignment != 0 {
		if (alignment & (alignment - 1)) != 0 {
			logger.Printf("%-132s %s failed due to invalid alignment %s.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("aligned_alloc"),
				color.Yellow.Sprintf("0x%X", alignment),
			)
			emu.SetErrno(EINVAL)
			return ERR_PTR
		}
		if size%alignment != 0 {
			logger.Printf("%-132s %s failed due to invalid size %s.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("aligned_alloc"),
				color.Yellow.Sprintf("0x%X", size),
			)
			emu.SetErrno(EINVAL)
			return ERR_PTR
		}
	}
	address := GlobalGoAllocator.MallocAligned(size, alignment)
	if address == 0 {
		logger.Printf("%-132s %s failed due to allocation error.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("aligned_alloc"),
		)
		emu.SetErrno(ENOMEM)
		return 0
	}
	if logger.LogAlloc {
		logger.Printf("%-132s %s allocated %s bytes at %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("memalign"),
			color.Yellow.Sprintf("0x%X", size),
			color.Yellow.Sprintf("0x%X", address),
		)
	}

	return address
}
