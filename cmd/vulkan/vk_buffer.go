package vulkan

import "C"
import (
	"fmt"
	"runtime"
	"unsafe"

	vk "github.com/goki/vulkan"
)

// Memory priorities for VK_EXT_memory_priority; when video memory runs
// short the driver demotes lower priorities first.
const (
	// MemoryPriorityGpuWritten covers render targets and GPU-written memory.
	MemoryPriorityGpuWritten = float32(1.0)

	// MemoryPriorityTexture covers images the GPU only samples.
	MemoryPriorityTexture = float32(0.5)

	// MemoryPriorityHostStaging covers host-written staging and uniform data.
	MemoryPriorityHostStaging = float32(0.25)
)

// AllocateExternalBuffer creates a buffer bound to exportable memory of the
// given priority, which guest address space can map.
func AllocateExternalBuffer(handles *VulkanHandles, size vk.DeviceSize, usage vk.BufferUsageFlags, props vk.MemoryPropertyFlags, priority float32) (vk.Buffer, vk.DeviceMemory, error) {
	handleType := vk.ExternalMemoryHandleTypeDmaBufBit
	if runtime.GOOS == "windows" {
		handleType = vk.ExternalMemoryHandleTypeOpaqueWin32Bit
	}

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

	var mem vk.DeviceMemory
	priorityInfo := NewPriorityInfo(usage, priority)
	result = vk.AllocateMemory(handles.Device, &vk.MemoryAllocateInfo{
		SType: vk.StructureTypeMemoryAllocateInfo,
		PNext: unsafe.Pointer(&vk.ExportMemoryAllocateInfo{
			SType:       vk.StructureTypeExportMemoryAllocateInfo,
			PNext:       unsafe.Pointer(&priorityInfo),
			HandleTypes: vk.ExternalMemoryHandleTypeFlags(handleType),
		}),
		AllocationSize:  memReqs.Size,
		MemoryTypeIndex: handles.FindMemoryType(memReqs.MemoryTypeBits, vk.MemoryPropertyFlagBits(props)),
	}, nil, &mem)
	if err := NewError(result); err != nil {
		vk.DestroyBuffer(handles.Device, buffer, nil)
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkAllocateMemory: %w", err)
	}

	SetDeviceMemoryPriority(handles.Instance, handles.Device, mem, priority)
	vk.BindBufferMemory(handles.Device, buffer, mem, 0)

	return buffer, mem, nil
}

// AllocateBuffer creates a buffer bound to its own memory of the given priority.
func AllocateBuffer(handles *VulkanHandles, size vk.DeviceSize, usage vk.BufferUsageFlags, props vk.MemoryPropertyFlags, priority float32) (vk.Buffer, vk.DeviceMemory, error) {
	var buffer vk.Buffer
	result := vk.CreateBuffer(handles.Device, &vk.BufferCreateInfo{
		SType: vk.StructureTypeBufferCreateInfo,
		Size:  size,
		Usage: usage,
	}, nil, &buffer)
	if err := NewError(result); err != nil {
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkCreateBuffer: %w", err)
	}

	var memReqs vk.MemoryRequirements
	vk.GetBufferMemoryRequirements(handles.Device, buffer, &memReqs)
	memReqs.Deref()

	var mem vk.DeviceMemory
	priorityInfo := NewPriorityInfo(usage, priority)
	result = vk.AllocateMemory(handles.Device, &vk.MemoryAllocateInfo{
		SType:           vk.StructureTypeMemoryAllocateInfo,
		PNext:           unsafe.Pointer(&priorityInfo),
		AllocationSize:  memReqs.Size,
		MemoryTypeIndex: handles.FindMemoryType(memReqs.MemoryTypeBits, vk.MemoryPropertyFlagBits(props)),
	}, nil, &mem)
	if err := NewError(result); err != nil {
		vk.DestroyBuffer(handles.Device, buffer, nil)
		return vk.NullBuffer, vk.NullDeviceMemory, fmt.Errorf("vkAllocateMemory: %w", err)
	}

	SetDeviceMemoryPriority(handles.Instance, handles.Device, mem, priority)
	vk.BindBufferMemory(handles.Device, buffer, mem, 0)

	return buffer, mem, nil
}

func NewPriorityInfo(usage vk.BufferUsageFlags, priority float32) VkMemoryPriorityAllocateInfoEXT {
	allocateFlags := vk.MemoryAllocateFlagsInfo{
		SType: vk.StructureTypeMemoryAllocateFlagsInfo,
	}
	if usage&vk.BufferUsageFlags(vk.BufferUsageShaderDeviceAddressBit) != 0 {
		allocateFlags.Flags = vk.MemoryAllocateFlags(vk.MemoryAllocateDeviceAddressBit)
	}

	return VkMemoryPriorityAllocateInfoEXT{
		SType:    StructureTypeMemoryPriorityAllocateInfoExt,
		PNext:    unsafe.Pointer(&allocateFlags),
		Priority: priority,
	}
}
