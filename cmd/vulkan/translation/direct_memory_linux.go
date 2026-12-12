//go:build linux

package translation

import (
	"fmt"
	"syscall"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// directBacking holds platform-specific state behind a direct allocation (none on Linux).
type directBacking struct{}

// newDirectAllocation allocates exportable (dma-buf) device memory for a direct allocation.
func (t *GpuTranslator) newDirectAllocation(length uint64) (DirectAllocation, error) {
	buffer, mem, err := vulkan.AllocateExternalBuffer(t.handles, vk.DeviceSize(length), vk.BufferUsageFlags(directAllocationUsage),
		vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit|vk.MemoryPropertyHostCachedBit),
		vulkan.MemoryPriorityGpuWritten)
	if err != nil {
		return DirectAllocation{}, err
	}

	return DirectAllocation{Buffer: buffer, Memory: mem, Length: length}, nil
}

// mapDirectAllocation maps a direct allocation into the guest address space at addr.
func (t *GpuTranslator) mapDirectAllocation(alloc DirectAllocation, addr uintptr, length uint64) error {
	fd := vulkan.GetMemoryFd(t.handles.Instance, t.handles.Device, alloc.Memory)
	if fd < 0 {
		return fmt.Errorf("vkGetMemoryFdKHR failed")
	}
	// The mapping holds its own dma-buf reference; an open fd would keep the
	// memory alive after vkFreeMemory.
	defer syscall.Close(fd)

	return MapVulkanMemory(addr, length, uintptr(fd), 0)
}

// releaseDirectAllocation releases a direct allocation's buffer and memory.
func (t *GpuTranslator) releaseDirectAllocation(alloc DirectAllocation) {
	vk.DestroyBuffer(t.handles.Device, alloc.Buffer, nil)
	vk.FreeMemory(t.handles.Device, alloc.Memory, nil)
}
