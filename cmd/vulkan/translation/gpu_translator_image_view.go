package translation

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// GetImageView returns the cached view for a descriptor, recreating it when
// its image changed, and uploads pending guest writes to a cached view's
// image. It also reports whether the view or its image was (re)created.
func (t *GpuTranslator) GetImageView(descriptor spirvStructs.ImageDescriptor, compSwap uint32, readOnly bool) (*vulkan.VulkanImageView, error, bool) {
	hash := descriptor.Hash()
	format, _ := vkGcn.TranslateGcnFormat(descriptor.DataFormat, descriptor.NumFormat, 0)
	if format == vk.FormatUndefined {
		return nil, fmt.Errorf("image 0x%X has no Vulkan format for data format %d, number format %d", descriptor.BaseAddress, descriptor.DataFormat, descriptor.NumFormat), false
	}

	// A float texture at a rendered Z32 address reads the depth attachment.
	// Creating a color alias instead uploads stale guest memory: depth surfaces
	// are never downloaded by the generic image-group synchronization path.
	var image *vulkan.VulkanImage
	if readOnly {
		if surface := t.GetSurfaceByAddress(descriptor.BaseAddress); surface != nil && surface.ContentValid {
			candidate := surface.ImageView.Image
			if canSampleDepthAlias(candidate, descriptor, format) {
				image = candidate
			}
		}
	}
	var err error
	var created bool
	if image == nil {
		image, err, created = t.GetImage(descriptor, compSwap, false)
	}
	if err != nil {
		return nil, err, false
	}

	t.imageViewsMutex.Lock()
	view, ok := t.imageViews[hash]
	if ok && view.Image == image {
		t.imageViewsMutex.Unlock()
		if image.ShouldUploadToVkImage(t.currentGuestFrame) {
			if err = image.UploadToVkImage(t.handles, t.commandBuffer, t.GetLinearBuffer, t.currentGuestFrame); err != nil {
				return nil, err, false
			}
		}

		return view, nil, false
	}
	recreated := created || ok
	vulkan.ImageBindingGeneration.Add(1)
	// Draws recorded earlier in this ring work may still reference the old
	// view; destroy it only after the work is submitted.
	if ok && !t.IsOwnedSurfaceImageView(view) {
		t.handles.DeferDestroyImageView(view)
	}
	if ok {
		delete(t.imageViews, hash)
	}
	t.imageViewsMutex.Unlock()

	view, err = vulkan.CreateImageView(t.handles, vulkan.VulkanImageViewRequest{
		Image:      image,
		Descriptor: descriptor,
		IsSurface:  false,
	})
	if err != nil {
		return nil, err, false
	}
	t.imageViewsMutex.Lock()
	t.imageViews[hash] = view
	t.imageViewsMutex.Unlock()

	return view, nil, recreated
}

// canSampleDepthAlias reports whether a read-only float descriptor can
// sample a Z32 depth image directly.
func canSampleDepthAlias(image *vulkan.VulkanImage, descriptor spirvStructs.ImageDescriptor, format vk.Format) bool {
	return format == vk.FormatR32Sfloat &&
		image.FirstDescriptor.NumFormat == gcn.GcnNumFormatConvertToDepthPls && image.FirstDescriptor.DataFormat == 3 && // DB Z_32_FLOAT
		(image.ImageFormat == vk.FormatD32Sfloat || image.ImageFormat == vk.FormatD32SfloatS8Uint) &&
		descriptor.Width == image.FirstDescriptor.Width && descriptor.Height == image.FirstDescriptor.Height &&
		descriptor.BaseLevel == 0 && descriptor.BaseArray == 0 && descriptor.LastArray == 0 &&
		descriptor.InferredType() == image.FirstDescriptor.InferredType()
}

// sampledImageDescriptor applies the sampler's FORCE_DEGAMMA to a sampled
// texture's descriptor. An sRGB image makes Vulkan decode RGB before
// filtering and component selection, while leaving alpha linear. Fetches,
// stores and render targets keep their original descriptors.
func sampledImageDescriptor(descriptor spirvStructs.ImageDescriptor, sampler *spirvStructs.SamplerDescriptor) spirvStructs.ImageDescriptor {
	if sampler == nil || !sampler.ForceDegamma {
		return descriptor
	}
	switch descriptor.DataFormat {
	case gcn.GcnDataFormat8_8_8_8, gcn.GcnDataFormatBC1, gcn.GcnDataFormatBC2, gcn.GcnDataFormatBC3, gcn.GcnDataFormatBC7:
		descriptor.NumFormat = gcn.GcnNumFormatSrgb
	}

	return descriptor
}
