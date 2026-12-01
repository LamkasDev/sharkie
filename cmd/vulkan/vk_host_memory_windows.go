//go:build windows

package vulkan

/*
#include <stdint.h>

typedef struct {
    uint32_t sType;
    void* pNext;
    uint32_t memoryTypeBits;
} HostPointerProperties;

typedef void* (*vgo_getInstanceProcAddr)(void* instance, const char* pName);
typedef int32_t (*vgo_vkGetMemoryHostPointerPropertiesEXT)(void* device, uint32_t handleType, const void* pHostPointer, HostPointerProperties* pProperties);

static int32_t callVkGetMemoryHostPointerPropertiesEXT(void* address, void* instance, void* device, uint32_t handleType, const void* pHostPointer, HostPointerProperties* pProperties) {
    vgo_getInstanceProcAddr getProc = (vgo_getInstanceProcAddr)address;
    vgo_vkGetMemoryHostPointerPropertiesEXT fn = (vgo_vkGetMemoryHostPointerPropertiesEXT)getProc(instance, "vkGetMemoryHostPointerPropertiesEXT");
    if (!fn) { return -7; } // VK_ERROR_EXTENSION_NOT_PRESENT
    return fn(device, handleType, pHostPointer, pProperties);
}
*/
import "C"

import (
	"fmt"
	"unsafe"

	"github.com/elokore/glfw/v3.4/glfw"
	vk "github.com/goki/vulkan"
)

// ImportHostBuffer wraps existing host memory (page-aligned, size a multiple of
// the import alignment) in a Vulkan buffer via VK_EXT_external_memory_host.
//
// Windows cannot mmap an exported Vulkan allocation into the guest address
// space the way Linux does with dma-buf, so the guest memory is owned by a
// file mapping instead and one view of it is imported into Vulkan.
func ImportHostBuffer(handles *VulkanHandles, ptr uintptr, size vk.DeviceSize, usage vk.BufferUsageFlags) (vk.Buffer, vk.DeviceMemory, error) {
	handleType := vk.ExternalMemoryHandleTypeHostAllocationBit

	var buffer vk.Buffer
	result := vk.CreateBuffer(handles.Device, &vk.BufferCreateInfo{
		SType: vk.StructureTypeBufferCreateInfo,
		PNext: unsafe.Pointer(&vk.ExternalMemoryBufferCreateInfo{
			SType:       vk.StructureTypeExternalMemoryBufferCreateInfo,
			HandleTypes: vk.ExternalMemoryHandleTypeFlags(handleType),
		}),
		Size:  size,
		Usage: usage,
	}, nil, &buffer)
	if err := NewError(result); err != nil {
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkCreateBuffer: %w", err)
	}

	var memReqs vk.MemoryRequirements
	vk.GetBufferMemoryRequirements(handles.Device, buffer, &memReqs)
	memReqs.Deref()

	props := C.HostPointerProperties{sType: C.uint32_t(vk.StructureTypeMemoryHostPointerProperties)}
	if ret := C.callVkGetMemoryHostPointerPropertiesEXT(
		unsafe.Pointer(glfw.GetVulkanGetInstanceProcAddress()),
		unsafe.Pointer(handles.Instance),
		unsafe.Pointer(handles.Device),
		C.uint32_t(handleType),
		unsafe.Pointer(ptr),
		&props,
	); ret != 0 {
		vk.DestroyBuffer(handles.Device, buffer, nil)
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkGetMemoryHostPointerPropertiesEXT: %w", NewError(vk.Result(ret)))
	}
	typeBits := memReqs.MemoryTypeBits & uint32(props.memoryTypeBits)
	memoryType, ok := pickMemoryType(handles, typeBits,
		vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit|vk.MemoryPropertyHostCachedBit,
		vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit,
		0,
	)
	if !ok {
		vk.DestroyBuffer(handles.Device, buffer, nil)
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("no memory type can import host pointer 0x%X (buffer bits 0x%X, host bits 0x%X)", ptr, memReqs.MemoryTypeBits, uint32(props.memoryTypeBits))
	}

	var mem vk.DeviceMemory
	priorityInfo := NewPriorityInfo(usage, 1.0)
	result = vk.AllocateMemory(handles.Device, &vk.MemoryAllocateInfo{
		SType: vk.StructureTypeMemoryAllocateInfo,
		PNext: unsafe.Pointer(&vk.ImportMemoryHostPointerInfo{
			SType:        vk.StructureTypeImportMemoryHostPointerInfo,
			PNext:        unsafe.Pointer(&priorityInfo),
			HandleType:   handleType,
			PHostPointer: unsafe.Pointer(ptr),
		}),
		AllocationSize:  max(size, memReqs.Size),
		MemoryTypeIndex: memoryType,
	}, nil, &mem)
	if err := NewError(result); err != nil {
		vk.DestroyBuffer(handles.Device, buffer, nil)
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkAllocateMemory (host import of 0x%X bytes): %w", size, err)
	}
	if err := NewError(vk.BindBufferMemory(handles.Device, buffer, mem, 0)); err != nil {
		vk.DestroyBuffer(handles.Device, buffer, nil)
		vk.FreeMemory(handles.Device, mem, nil)
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkBindBufferMemory: %w", err)
	}

	return buffer, mem, nil
}

// pickMemoryType returns the first type in typeBits matching the earliest satisfiable property set.
func pickMemoryType(handles *VulkanHandles, typeBits uint32, preferences ...vk.MemoryPropertyFlagBits) (uint32, bool) {
	for _, want := range preferences {
		for i := range handles.MemoryProperties.MemoryTypeCount {
			memoryType := handles.MemoryProperties.MemoryTypes[i]
			memoryType.Deref()
			if typeBits&(1<<i) != 0 && vk.MemoryPropertyFlagBits(memoryType.PropertyFlags)&want == want {
				return i, true
			}
		}
	}

	return 0, false
}
