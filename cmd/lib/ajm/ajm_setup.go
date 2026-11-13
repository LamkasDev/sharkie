package ajm

import (
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/ajm"
)

// int sceAjmInitialize(int64_t reserved, uint32_t* context)
func libSceAjm_sceAjmInitialize(reserved int64, contextOut *uint32) uintptr {
	if contextOut == nil || reserved != 0 {
		return ErrorInvalidParameter
	}
	*contextOut = CreateContext()

	return 0
}

// int sceAjmFinalize(uint32_t context)
func libSceAjm_sceAjmFinalize() uintptr {
	return 0
}

// int sceAjmModuleRegister(uint32_t context, uint32_t codec, int64_t reserved)
func libSceAjm_sceAjmModuleRegister(contextId uint32, codecType uint32, reserved int64) uintptr {
	if reserved != 0 {
		return ErrorInvalidParameter
	}
	ctx := GetContext(contextId)
	if ctx == nil {
		return ErrorInvalidContext
	}

	return uintptr(ctx.ModuleRegister(codecType))
}

// int sceAjmModuleUnregister(uint32_t context, uint32_t codec)
func libSceAjm_sceAjmModuleUnregister() uintptr {
	return 0
}

// int sceAjmMemoryRegister(uint32_t context, void* ptr, size_t pages)
func libSceAjm_sceAjmMemoryRegister() uintptr {
	return 0 // Guest memory is directly accessible.
}

// int sceAjmMemoryUnregister(uint32_t context, void* ptr)
func libSceAjm_sceAjmMemoryUnregister() uintptr {
	return 0
}

// int sceAjmInstanceCreate(uint32_t context, uint32_t codec, uint64_t flags, uint32_t* instance)
func libSceAjm_sceAjmInstanceCreate(contextId uint32, codecType uint32, flags uint64, instanceOut *uint32) uintptr {
	ctx := GetContext(contextId)
	if ctx == nil {
		return ErrorInvalidContext
	}
	if instanceOut == nil {
		return ErrorInvalidParameter
	}
	id, err := ctx.InstanceCreate(codecType, flags)
	if err != 0 {
		return uintptr(err)
	}
	*instanceOut = id

	return 0
}

// int sceAjmInstanceDestroy(uint32_t context, uint32_t instance)
func libSceAjm_sceAjmInstanceDestroy(contextId uint32, instanceId uint32) uintptr {
	ctx := GetContext(contextId)
	if ctx == nil {
		return ErrorInvalidContext
	}

	return uintptr(ctx.InstanceDestroy(instanceId))
}

// uint32_t sceAjmInstanceCodecType(uint32_t instance)
func libSceAjm_sceAjmInstanceCodecType(instanceId uint32) uintptr {
	return uintptr((instanceId >> 14) & 0x1F)
}
