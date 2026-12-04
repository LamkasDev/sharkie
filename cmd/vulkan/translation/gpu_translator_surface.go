package translation

import (
	"github.com/LamkasDev/cimgui-go-vulkan/imgui"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// GetSurfaceByAddress returns the surface at a guest address, or nil.
func (t *GpuTranslator) GetSurfaceByAddress(address uintptr) *vulkan.VulkanSurface {
	t.surfacesMutex.Lock()
	surface := t.surfaces[address]
	t.surfacesMutex.Unlock()

	return surface
}

// GetSurface returns the render target surface for a descriptor, replacing
// a surface at the same address whose image, level or layer changed, and
// brings its attachment up to date with guest writes. A target inside a
// texture's mip or array layer renders straight into that texture's image.
func (t *GpuTranslator) GetSurface(descriptor spirvStructs.ImageDescriptor, compSwap uint32) (*vulkan.VulkanSurface, error) {
	image, view, err := t.surfaceImage(descriptor, compSwap)
	if err != nil {
		return nil, err
	}

	t.surfacesMutex.Lock()
	surface, ok := t.surfaces[descriptor.BaseAddress]
	if ok && surface.ImageView.Image == image && surface.ImageView.Descriptor.BaseLevel == view.BaseLevel &&
		surface.ImageView.Descriptor.BaseArray == view.BaseArray {
		t.surfacesMutex.Unlock()
		return surface, t.syncSurfaceBacking(surface)
	}
	if ok {
		t.retireSurface(surface)
	}
	t.surfacesMutex.Unlock()

	surface, err = vulkan.CreateSurface(t.handles, vulkan.VulkanSurfaceRequest{
		Descriptor: view,
		CompSwap:   compSwap,
		Image:      image,
	})
	if err != nil {
		return nil, err
	}
	surface.Address = descriptor.BaseAddress
	surface.FirstUse = true

	// An image holding GPU writes, such as one synced from another format's
	// view of the same memory, must load them; only undefined content clears.
	surface.ContentValid = image.HasSync(surface.ImageView.Mips(), vulkan.ImageSyncGpuModified)
	surface.FrameUsed = 0
	surface.TextureId = imgui.TextureRef{}
	t.surfacesMutex.Lock()
	t.surfaces[descriptor.BaseAddress] = surface
	t.surfacesMutex.Unlock()

	return surface, t.syncSurfaceBacking(surface)
}

// surfaceImage returns the image a render target draws into and the
// descriptor of its view. A target at a texture's deeper mip, or selecting
// an array layer past the first, is that texture's subresource; any other
// target gets an image of its own, on its first layer.
func (t *GpuTranslator) surfaceImage(descriptor spirvStructs.ImageDescriptor, compSwap uint32) (*vulkan.VulkanImage, spirvStructs.ImageDescriptor, error) {
	format, _ := vkGcn.TranslateGcnFormat(descriptor.DataFormat, descriptor.NumFormat, compSwap)
	for _, group := range t.containingImageGroups(descriptor.BaseAddress) {
		texture, level, ok := group.FindSubresource(descriptor, format)
		if !ok || (level == 0 && descriptor.BaseArray == 0) {
			continue
		}

		// Getting the texture again marks the level a render target and
		// extends its tracked memory to it.
		textureDescriptor := texture.Descriptor
		textureDescriptor.BaseLevel = uint8(level)
		textureDescriptor.LastLevel = max(textureDescriptor.LastLevel, uint8(level))
		image, err, _ := t.GetImage(textureDescriptor, compSwap, true)
		if err != nil {
			return nil, spirvStructs.ImageDescriptor{}, err
		}

		return image, image.SubresourceDescriptor(level, uint32(descriptor.BaseArray)), nil
	}

	descriptor.BaseArray, descriptor.LastArray = 0, 0
	image, err, _ := t.GetImage(descriptor, compSwap, true)

	return image, descriptor, err
}

// retireSurface unbinds and forgets a surface whose image was replaced and
// defers its destruction. It requires surfacesMutex.
func (t *GpuTranslator) retireSurface(surface *vulkan.VulkanSurface) {
	delete(t.surfaces, surface.Address)
	for slot, active := range t.activeColorSurfaces {
		if active == surface {
			t.activeColorSurfaces[slot] = nil
		}
	}
	t.activeSurface = t.activeColorSurfaces[0]
	if t.activeDepthSurface != nil && t.activeDepthSurface.Address == surface.Address {
		t.activeDepthSurface = nil
	}
	t.handles.DeferDestroySurface(surface)
}

// syncSurfaceBacking uploads guest writes to a color surface's backing
// memory, such as compute buffer-store clears, before it is drawn to.
// TODO: review
func (t *GpuTranslator) syncSurfaceBacking(surface *vulkan.VulkanSurface) error {
	// Buffer-store compute shaders can clear a render target through its guest
	// backing. Surface texture uploads are normally skipped, but these writes
	// must reach the attachment before another draw loads or blends with it.
	image, mips := surface.ImageView.Image, surface.ImageView.Mips()
	if vulkan.IsDepthFormat(image.ImageFormat) || !image.HasSync(mips, vulkan.ImageSyncCpuModified) {
		return nil
	}
	t.EndRenderPass()
	if err := image.UploadToVkImage(t.handles, t.commandBuffer, t.GetLinearBuffer, t.currentGuestFrame, mips); err != nil {
		return err
	}

	// The uploaded clear pattern already defines the pixels. An implicit
	// first-use attachment clear would overwrite it (including its alpha).
	surface.ContentValid = true

	return nil
}

// GetSurfaceTexture returns an imgui texture presenting a surface, creating
// its presentation view and texture on first use.
func (t *GpuTranslator) GetSurfaceTexture(surface *vulkan.VulkanSurface) (imgui.TextureRef, error) {
	t.surfacesMutex.Lock()
	defer t.surfacesMutex.Unlock()
	if surface.TextureId.CData == nil {
		if surface.PresentationView == vk.NullImageView {
			view, err := vulkan.CreateVkImageView(t.handles, vulkan.VulkanImageViewRequest{
				Image:           surface.ImageView.Image,
				Descriptor:      surface.ImageView.Descriptor,
				ForPresentation: true,
			}, false)
			if err != nil {
				return imgui.TextureRef{}, err
			}
			surface.PresentationView = view
		}
		surface.TextureId = t.backend.CreateVulkanTexture(surface.Sampler, surface.PresentationView, vk.ImageLayoutGeneral)
	}

	return surface.TextureId, nil
}
