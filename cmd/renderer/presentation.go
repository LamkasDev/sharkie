package renderer

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/video"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

type presentationKey struct {
	width, height uint32
	format        vk.Format
}

// getPresentationSurface returns the cached presentation image for a flip of
// source at the guest address, creating it on first use.
func (r *Renderer) getPresentationSurface(source *vulkan.VulkanImageView, address uintptr) (*vulkan.VulkanSurface, error) {
	extent := vulkan.PresentationExtent(source)
	format := scanoutFormat(source.Image.ImageFormat, address)
	key := presentationKey{extent.Width, extent.Height, format}
	if surface := r.presentationSurfaces[key]; surface != nil {
		return surface, nil
	}
	surface, err := vulkan.CreatePresentationSurface(r.Handles, source, format)
	if err != nil {
		return nil, err
	}
	// Retain each size/format until device-idle shutdown: an older frontend
	// command buffer may still reference its descriptor. Guest buffer addresses
	// do not add entries, so ordinary flips reuse one allocation.
	r.presentationSurfaces[key] = surface
	return surface, nil
}

// scanoutFormat returns the presentation format for a flip of an image of
// format at address. Image bytes mirror guest memory, whichever channel
// order the image's own format names (colour exports and storage views
// swap to match), so the red/blue order is the one video-out reads that
// memory with (the registered buffer's pixel format).
func scanoutFormat(format vk.Format, address uintptr) vk.Format {
	format = vulkan.PresentationFormat(format)
	display, ok := gpu.GlobalLiverpool.GetDisplaySurface(address)
	if !ok {
		return format
	}
	switch display.PixelFormat {
	case video.VideoOutPixelFormat_A8R8G8B8_SRGB:
		if swapped, ok := vulkan.RedBlueSwappedFormat(format); ok && !vulkan.IsBgraFormat(format) {
			return swapped
		}
	case video.VideoOutPixelFormat_A8B8G8R8_SRGB:
		if swapped, ok := vulkan.RedBlueSwappedFormat(format); ok && vulkan.IsBgraFormat(format) {
			return swapped
		}
	case video.VideoOutPixelFormat_A2R10G10B10, video.VideoOutPixelFormat_A2R10G10B10_SRGB,
		video.VideoOutPixelFormat_A2R10G10B10_BT2020_PQ:
		if format == vk.FormatA2b10g10r10UnormPack32 {
			return vk.FormatA2r10g10b10UnormPack32
		}
	}

	return format
}
