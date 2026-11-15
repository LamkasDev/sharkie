package translation

import (
	"github.com/LamkasDev/cimgui-go-vulkan/imgui"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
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
// a surface at the same address whose image changed, and brings its
// attachment up to date with guest writes.
func (t *GpuTranslator) GetSurface(descriptor spirvStructs.ImageDescriptor, compSwap uint32) (*vulkan.VulkanSurface, error) {
	image, err, _ := t.GetImage(descriptor, compSwap, true)
	if err != nil {
		return nil, err
	}

	t.surfacesMutex.Lock()
	surface, ok := t.surfaces[descriptor.BaseAddress]
	if ok && surface.ImageView.Image == image {
		t.surfacesMutex.Unlock()
		return surface, t.syncSurfaceBacking(surface)
	}

	if ok {
		t.retireSurface(surface)
	}
	t.surfacesMutex.Unlock()

	surface, err = vulkan.CreateSurface(t.handles, vulkan.VulkanSurfaceRequest{
		Descriptor: descriptor,
		CompSwap:   compSwap,
		Image:      image,
	})
	if err != nil {
		return nil, err
	}
	surface.Address = descriptor.BaseAddress
	surface.FirstUse = true
	surface.ContentValid = false
	surface.FrameUsed = 0
	surface.TextureId = imgui.TextureRef{}
	t.surfacesMutex.Lock()
	t.surfaces[descriptor.BaseAddress] = surface
	t.surfacesMutex.Unlock()

	return surface, t.syncSurfaceBacking(surface)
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
	image := surface.ImageView.Image
	if vulkan.IsDepthFormat(image.ImageFormat) || !image.HasSync(vulkan.ImageSyncCpuModified) {
		return nil
	}
	t.EndRenderPass()
	if err := image.UploadToVkImage(t.handles, t.commandBuffer, t.GetLinearBuffer, t.currentGuestFrame); err != nil {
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
