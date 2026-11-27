package translation

import (
	"slices"

	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// GetImageByAddress returns the image group at a guest address, or nil.
func (t *GpuTranslator) GetImageByAddress(address uintptr) *vulkan.VulkanImageGroup {
	t.imageGroupsMutex.Lock()
	group := t.imageGroups[address]
	t.imageGroupsMutex.Unlock()

	return group
}

// GetImage returns the image for a descriptor from the image group at its
// address, registering or expanding the group's guest memory tracking.
func (t *GpuTranslator) GetImage(descriptor spirvStructs.ImageDescriptor, compSwap uint32, isSurface bool) (*vulkan.VulkanImage, error, bool) {
	t.imageGroupsMutex.Lock()
	group, ok := t.imageGroups[descriptor.BaseAddress]
	if !ok {
		guestSize := vulkan.DescriptorGuestSize(descriptor)
		group = vulkan.NewVulkanImageGroup(descriptor.BaseAddress, guestSize)
	}
	t.imageGroupsMutex.Unlock()

	// Get image from the group.
	oldSize := group.GuestSize
	image, err, created := group.GetImage(t.handles, descriptor, compSwap, isSurface, t.commandBuffer, t.currentGuestFrame, t.GetLinearBuffer)
	if err != nil {
		return nil, err, false
	}

	// Expand memory tracking region.
	if !ok {
		t.registerImageGroup(group)
		structs.GlobalMemoryManager.Track(group.Address, group.GuestSize, group)
		if logger.LogRenderer {
			logger.Printf("registered image group at 0x%X (0x%X bytes).\n", group.Address, group.GuestSize)
		}
	}
	if group.GuestSize > oldSize {
		// Keep the old pages registered while expanding: guest writes can fault
		// concurrently, and must never find a protected page without a handler.
		structs.GlobalMemoryManager.Track(group.Address, group.GuestSize, group)
		if logger.LogRenderer {
			logger.Printf("expanded image group at 0x%X (0x%X bytes -> 0x%X bytes).\n", group.Address, oldSize, group.GuestSize)
		}
	}

	return image, nil, created
}

// registerImageGroup adds a group to the address map and its ordered index.
func (t *GpuTranslator) registerImageGroup(group *vulkan.VulkanImageGroup) {
	t.imageGroupsMutex.Lock()
	defer t.imageGroupsMutex.Unlock()

	t.imageGroups[group.Address] = group
	i, _ := slices.BinarySearch(t.imageGroupOrder, group.Address)
	t.imageGroupOrder = slices.Insert(t.imageGroupOrder, i, group.Address)
}

// containingImageGroups returns the groups starting at or below an address,
// nearest first, whose full mip chains could reach it.
func (t *GpuTranslator) containingImageGroups(address uintptr) []*vulkan.VulkanImageGroup {
	t.imageGroupsMutex.Lock()
	defer t.imageGroupsMutex.Unlock()

	// Chains rarely overlap, so a few nearest groups below suffice.
	var groups []*vulkan.VulkanImageGroup
	i, found := slices.BinarySearch(t.imageGroupOrder, address)
	if found {
		i++
	}
	for j := i - 1; j >= 0 && j >= i-4; j-- {
		group := t.imageGroups[t.imageGroupOrder[j]]
		if address < group.ChainEnd() {
			groups = append(groups, group)
		}
	}

	return groups
}

// IsOwnedSurfaceImageView reports whether a surface owns an image view.
func (t *GpuTranslator) IsOwnedSurfaceImageView(view *vulkan.VulkanImageView) bool {
	t.surfacesMutex.Lock()
	defer t.surfacesMutex.Unlock()
	for _, surface := range t.surfaces {
		if surface.ImageView == view {
			return true
		}
	}

	return false
}
