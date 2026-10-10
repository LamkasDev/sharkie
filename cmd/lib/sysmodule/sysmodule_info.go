package sysmodule

import (
	"github.com/LamkasDev/sharkie/cmd/lib/kernel"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/module"
)

// 0x0000000000000BB0
// __int64 __fastcall sceSysmoduleGetModuleInfoForUnwind(__m128 _XMM0, __int64, __int64, __int64)
func libSceSysmodule_sceSysmoduleGetModuleInfoForUnwind(addr, flags uintptr, info *ModuleInfoForUnwind) uintptr {
	return kernel.SceKernelGetModuleInfoForUnwind(addr, flags, info)
}
