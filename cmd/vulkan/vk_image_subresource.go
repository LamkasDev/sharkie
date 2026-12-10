package vulkan

import (
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	vk "github.com/goki/vulkan"
)

// FindSubresource returns an image of the group and the level whose guest
// memory a render target occupies; the guest renders into a texture's mip
// by pointing a color target at that mip's address and into an array layer
// by selecting a slice of it. The level must match the target's extent and
// format and hold the target's layer.
func (g *VulkanImageGroup) FindSubresource(target spirvStructs.ImageDescriptor, format vk.Format) (*VulkanImage, uint32, bool) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()

	// The leading image holds the newest contents, so it is tried first.
	if image := g.LeadingImage; image != nil {
		if level, ok := image.subresourceLevel(target, format); ok {
			return image, level, true
		}
	}
	for _, image := range g.Images {
		if level, ok := image.subresourceLevel(target, format); ok {
			return image, level, true
		}
	}

	return nil, 0, false
}

// ChainEnd returns the end of the guest memory the group's full mip chains
// could occupy, past the levels any view declared so far.
func (g *VulkanImageGroup) ChainEnd() uintptr {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()

	end := g.Address + g.GuestSize
	for _, image := range g.Images {
		for level := range image.MipLevels {
			_, levelEnd := image.mipGuestRange(level)
			end = max(end, levelEnd)
		}
	}

	return end
}

// subresourceLevel returns the level of the image at a render target's
// address with its extent and format, if the image can be rendered to and
// holds the target's layer. Tiling is not compared; our tile modes of small
// mips differ from the guest's and the rendered level stays on the GPU.
func (image *VulkanImage) subresourceLevel(target spirvStructs.ImageDescriptor, format vk.Format) (uint32, bool) {
	if image.ImageFormat != format || IsDepthFormat(format) || uint32(target.BaseArray) >= image.ArrayLayers ||
		image.ImageUsage&vk.ImageUsageFlags(vk.ImageUsageColorAttachmentBit) == 0 {
		return 0, false
	}
	for level := range image.MipLevels {
		start, _ := image.mipGuestRange(level)
		width := max(uint32(image.Descriptor.Width)>>level, 1)
		height := max(uint32(image.Descriptor.Height)>>level, 1)
		if start == target.BaseAddress && width == uint32(target.Width) && height == uint32(target.Height) {
			return level, true
		}
	}

	return 0, false
}

// SubresourceDescriptor returns a descriptor of the image selecting one
// level and one layer, for rendering into it.
func (image *VulkanImage) SubresourceDescriptor(level, layer uint32) spirvStructs.ImageDescriptor {
	descriptor := image.Descriptor
	descriptor.BaseLevel, descriptor.LastLevel = uint8(level), uint8(level)
	descriptor.BaseArray, descriptor.LastArray = uint16(layer), uint16(layer)

	return descriptor
}

// FindLayer returns an image of the group, a level and an array layer past
// the first that starts at address and matches src's base level extent and
// copy format. The guest fills cube faces this way, copying separate render
// targets' memory into each face.
func (g *VulkanImageGroup) FindLayer(address uintptr, src *VulkanImage) (*VulkanImage, uint32, uint32, bool) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	for _, image := range g.Images {
		if level, layer, ok := image.layerAt(address, src); ok {
			return image, level, layer, true
		}
	}

	return nil, 0, 0, false
}

// layerAt returns the level and layer past the first of an array image
// starting at address, when its extent matches src's base level and src can
// be copied into it.
func (image *VulkanImage) layerAt(address uintptr, src *VulkanImage) (uint32, uint32, bool) {
	if image.ArrayLayers <= 1 || !src.CanCopyToImage(image) {
		return 0, 0, false
	}
	for level := range image.MipLevels {
		start, _ := image.mipGuestRange(level)
		layerSize := uintptr(image.Layouts[level].LayerSize)
		if address <= start || layerSize == 0 || (address-start)%layerSize != 0 {
			continue
		}
		layer := uint32((address - start) / layerSize)
		width := max(uint32(image.Descriptor.Width)>>level, 1)
		height := max(uint32(image.Descriptor.Height)>>level, 1)
		if layer < image.ArrayLayers && width == uint32(src.Descriptor.Width) && height == uint32(src.Descriptor.Height) {
			return level, layer, true
		}
	}

	return 0, 0, false
}
