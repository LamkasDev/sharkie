//go:build windows

package translation

import (
	"fmt"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
	"golang.org/x/sys/windows"
)

// directBacking is the pagefile-backed section that owns a direct allocation's
// pages, plus the host view of it that Vulkan imports.
//
// Windows cannot map an exported (opaque Win32) Vulkan allocation into the
// guest address space, so the relationship is inverted relative to Linux: the
// section owns the memory, guest mappings are further views of it at fixed
// addresses, and Vulkan imports the host view via VK_EXT_external_memory_host.
// All views alias the same physical pages.
type directBacking struct {
	Section  windows.Handle
	HostView uintptr
}

// newDirectAllocation creates a section, maps a host view of it and imports that view into Vulkan.
func (t *GpuTranslator) newDirectAllocation(length uint64) (DirectAllocation, error) {
	size := (length + uint64(WindowsAllocationGranularity) - 1) &^ uint64(WindowsAllocationGranularity-1)
	section, err := windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_EXECUTE_READWRITE, uint32(size>>32), uint32(size), nil)
	if err != nil {
		return DirectAllocation{}, fmt.Errorf("CreateFileMapping (0x%X bytes): %w", size, err)
	}
	view, err := windows.MapViewOfFile(section, windows.FILE_MAP_WRITE|windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		windows.CloseHandle(section)
		return DirectAllocation{}, fmt.Errorf("MapViewOfFile (0x%X bytes): %w", size, err)
	}
	buffer, mem, err := vulkan.ImportHostBuffer(t.handles, view, vk.DeviceSize(size), vk.BufferUsageFlags(directAllocationUsage))
	if err != nil {
		windows.UnmapViewOfFile(view)
		windows.CloseHandle(section)
		return DirectAllocation{}, err
	}

	return DirectAllocation{
		Buffer:  buffer,
		Memory:  mem,
		Length:  length,
		Backing: directBacking{Section: section, HostView: view},
	}, nil
}

// mapDirectAllocation maps another view of the allocation's section into the guest address space at addr.
func (t *GpuTranslator) mapDirectAllocation(alloc DirectAllocation, addr uintptr, length uint64) error {
	return MapVulkanMemory(addr, length, uintptr(alloc.Backing.Section), 0)
}

// releaseDirectAllocation releases the Vulkan import, the host view and the section.
// Guest views keep the pages alive until they are unmapped.
func (t *GpuTranslator) releaseDirectAllocation(alloc DirectAllocation) {
	vk.DestroyBuffer(t.handles.Device, alloc.Buffer, nil)
	vk.FreeMemory(t.handles.Device, alloc.Memory, nil)
	windows.UnmapViewOfFile(alloc.Backing.HostView)
	windows.CloseHandle(alloc.Backing.Section)
}
