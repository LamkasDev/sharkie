package renderer

import (
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

type presentationKey struct {
	width, height uint32
	format        vk.Format
}

func (r *Renderer) getPresentationSurface(source *vulkan.VulkanImageView) (*vulkan.VulkanSurface, error) {
	extent := vulkan.PresentationExtent(source)
	key := presentationKey{extent.Width, extent.Height, source.Image.ImageFormat}
	if surface := r.presentationSurfaces[key]; surface != nil {
		return surface, nil
	}
	surface, err := vulkan.CreatePresentationSurface(r.Handles, source)
	if err != nil {
		return nil, err
	}
	// Retain each size/format until device-idle shutdown: an older frontend
	// command buffer may still reference its descriptor. Guest buffer addresses
	// do not add entries, so ordinary flips reuse one allocation.
	r.presentationSurfaces[key] = surface
	return surface, nil
}
