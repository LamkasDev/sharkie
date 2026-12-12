package kernel

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/gookit/color"
)

// TODO: review
// 0x0000000000017800
// __int64 __fastcall sceKernelReleaseDirectMemory(double)
func libKernel_sceKernelReleaseDirectMemory(start uintptr, length uint64) uintptr {
	if length == 0 || start%uintptr(MemoryPageSize) != 0 || length%MemoryPageSize != 0 {
		logger.Printf("%-132s %s failed due to unaligned range %s (length=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceKernelReleaseDirectMemory"),
			color.Yellow.Sprintf("0x%X", start),
			color.Yellow.Sprintf("0x%X", length),
		)
		emu.SetErrno(EINVAL)

		return emu.GetErrno() - SonyErrorOffset
	}

	// Unmap mapped ranges and release direct memory.
	mappings := structs.GlobalMemoryManager.DirectMappings(start, uintptr(length))
	for _, mapping := range mappings {
		if result := libKernel_sceKernelMunmap(mapping.Start, uint64(mapping.End-mapping.Start)); result != 0 {
			return result
		}
	}
	structs.GlobalMemoryManager.ReleaseDirect(start, uintptr(length))
	HookFreeMemoryVulkan(start, length)

	logger.Printf("%-132s %s released %s bytes at %s (unmapped %s ranges).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelReleaseDirectMemory"),
		color.Yellow.Sprintf("0x%X", length),
		color.Yellow.Sprintf("0x%X", start),
		color.Green.Sprint(len(mappings)),
	)
	return 0
}

// 0x0000000000017890
// __int64 __fastcall sceKernelCheckedReleaseDirectMemory(double)
func libKernel_sceKernelCheckedReleaseDirectMemory(start uintptr, length uint64) uintptr {
	if length == 0 {
		return 0
	}

	return libKernel_sceKernelReleaseDirectMemory(start, length)
}
