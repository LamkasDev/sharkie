package vulkan

import (
	"fmt"

	"unsafe"

	gcn2 "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

type VulkanImageView struct {
	Descriptor       spirvStructs.ImageDescriptor
	Image            *VulkanImage
	ImageView        vk.ImageView
	StorageImageView vk.ImageView

	// StorageSwapsRedBlue reports that the storage view's byte order lacks
	// the R/B exchange its T# selectors ask for (the device can't store the
	// exchanged format), so image stores must exchange X and Z themselves.
	StorageSwapsRedBlue bool
}

type VulkanImageViewRequest struct {
	Image           *VulkanImage
	Descriptor      spirvStructs.ImageDescriptor
	IsSurface       bool
	ForPresentation bool
}

func CreateImageView(handles *VulkanHandles, request VulkanImageViewRequest) (*VulkanImageView, error) {
	imageView, err := CreateVkImageView(handles, request, false)
	if err != nil {
		return nil, err
	}
	var storageImageView vk.ImageView
	var storageSwapsRedBlue bool
	isBlock := request.Descriptor.DataFormat >= gcn2.GcnDataFormatBC1 && request.Descriptor.DataFormat <= gcn2.GcnDataFormatBC7
	if !isBlock && !IsDepthFormat(request.Image.ImageFormat) && request.Image.ImageUsage&vk.ImageUsageFlags(vk.ImageUsageStorageBit) != 0 {
		storageImageView, err = CreateVkImageView(handles, request, true)
		if err != nil {
			vk.DestroyImageView(handles.Device, imageView, nil)
			return nil, err
		}
		_, storageSwapsRedBlue = storageViewByteOrder(handles, request, StorageImageFormat(request.Image.ImageFormat))
	} else {
		storageImageView = vk.NullImageView
	}

	return &VulkanImageView{
		Descriptor:          request.Descriptor,
		Image:               request.Image,
		ImageView:           imageView,
		StorageImageView:    storageImageView,
		StorageSwapsRedBlue: storageSwapsRedBlue,
	}, nil
}

func CreateVkImageView(handles *VulkanHandles, request VulkanImageViewRequest, storageLayout bool) (vk.ImageView, error) {
	components := imageViewComponentMapping(request, storageLayout)
	format := request.Image.ImageFormat
	if storageLayout {
		format, _ = storageViewByteOrder(handles, request, StorageImageFormat(format))
	}
	if !request.IsSurface && !request.ForPresentation {
		format = ShaderViewFormat(format)
	}

	// Only array types select layers; others ignore BASE_ARRAY.
	viewType := vk.ImageViewType2d
	baseArray := uint32(0)
	layerCount := uint32(1)
	switch request.Descriptor.InferredType() {
	case gcn2.GcnImageTypeBuffer, gcn2.GcnImageTypeColor1D:
		viewType = vk.ImageViewType1d
	case gcn2.GcnImageTypeColor3D:
		viewType = vk.ImageViewType3d
	case gcn2.GcnImageTypeCubeOrArray:
		baseArray = uint32(request.Descriptor.BaseArray)
		viewType = vk.ImageViewType2dArray
		layerCount = (uint32(request.Descriptor.LastArray) + 1) - baseArray
	case gcn2.GcnImageTypeColor1DArray:
		viewType = vk.ImageViewType1dArray
		baseArray = uint32(request.Descriptor.BaseArray)
		layerCount = (uint32(request.Descriptor.LastArray) + 1) - baseArray
	case gcn2.GcnImageTypeColor2DMsaa:
		viewType = vk.ImageViewType2d
	case gcn2.GcnImageTypeColor2DArray, gcn2.GcnImageTypeColor2DMsaaArray:
		viewType = vk.ImageViewType2dArray
		baseArray = uint32(request.Descriptor.BaseArray)
		layerCount = (uint32(request.Descriptor.LastArray) + 1) - baseArray
	}

	// Descriptors can select levels or layers the backing image lacks.
	baseLevel := uint32(request.Descriptor.BaseLevel)
	if baseLevel >= request.Image.MipLevels || baseArray >= request.Image.ArrayLayers {
		return vk.NullImageView, fmt.Errorf("view of mip %d, layer %d exceeds the image's %d mips and %d layers",
			baseLevel, baseArray, request.Image.MipLevels, request.Image.ArrayLayers)
	}
	layerCount = max(1, min(layerCount, request.Image.ArrayLayers-baseArray))

	// Filter unsupported usage bits based on format properties.
	var formatProps vk.FormatProperties
	vk.GetPhysicalDeviceFormatProperties(handles.PhysicalDevice, format, &formatProps)
	formatProps.Deref()
	imageUsage := request.Image.ImageUsage
	if storageLayout {
		// The compatible linear view is used only for storage. Attachment and
		// sampling support are checked against the original image format.
		imageUsage = vk.ImageUsageFlags(vk.ImageUsageStorageBit)
	} else if request.ForPresentation {
		imageUsage = vk.ImageUsageFlags(vk.ImageUsageSampledBit)
	}
	if (formatProps.OptimalTilingFeatures & vk.FormatFeatureFlags(vk.FormatFeatureStorageImageBit)) == 0 {
		// Sampled views of sRGB images drop the storage usage by design.
		if storageLayout {
			logger.Printf("Failed assigning storage bit to format %d.\n", format)
		}
		imageUsage &^= vk.ImageUsageFlags(vk.ImageUsageStorageBit)
	}

	usageInfo := vk.ImageViewUsageCreateInfo{
		SType: vk.StructureTypeImageViewUsageCreateInfo,
		Usage: imageUsage,
	}

	var view vk.ImageView
	aspect := imageViewAspect(request)
	result := vk.CreateImageView(handles.Device, &vk.ImageViewCreateInfo{
		SType:      vk.StructureTypeImageViewCreateInfo,
		PNext:      unsafe.Pointer(&usageInfo),
		Image:      request.Image.Image,
		ViewType:   viewType,
		Format:     format,
		Components: components,
		SubresourceRange: vk.ImageSubresourceRange{
			AspectMask:     aspect,
			BaseMipLevel:   baseLevel,
			LevelCount:     1,
			BaseArrayLayer: baseArray,
			LayerCount:     layerCount,
		},
	}, nil, &view)
	if err := NewError(result); err != nil {
		return vk.NullImageView, err
	}

	return view, nil
}

func (view *VulkanImageView) Destroy(device vk.Device) {
	if view.ImageView != vk.NullImageView {
		vk.DestroyImageView(device, view.ImageView, nil)
		view.ImageView = vk.NullImageView
	}
	if view.StorageImageView != vk.NullImageView {
		vk.DestroyImageView(device, view.StorageImageView, nil)
		view.StorageImageView = vk.NullImageView
	}
}

// storageViewByteOrder picks the 8_8_8_8 storage view format whose byte order
// matches the T#: an image store applies the inverse of its X/Z selectors, so
// a Z,Y,X,W descriptor writes blue to the first byte. Storage views cannot
// swizzle, so the R/B-exchanged format of the same class carries the swap.
// When the device can't store that format, the image's own order is kept and
// unswapped reports that the shader has to exchange red and blue instead.
func storageViewByteOrder(handles *VulkanHandles, request VulkanImageViewRequest, format vk.Format) (_ vk.Format, unswapped bool) {
	descriptor := request.Descriptor
	if descriptor.DataFormat != gcn2.GcnDataFormat8_8_8_8 {
		return format, false
	}
	swapsRedBlue := descriptor.DstSelX == 6 && descriptor.DstSelZ == 4
	if IsBgraFormat(format) == swapsRedBlue {
		return format, false
	}
	swapped, ok := RedBlueSwappedFormat(format)
	if !ok {
		return format, false
	}

	// NVIDIA has no storage support for B8G8R8A8_UINT, for example.
	var props vk.FormatProperties
	vk.GetPhysicalDeviceFormatProperties(handles.PhysicalDevice, swapped, &props)
	props.Deref()
	if props.OptimalTilingFeatures&vk.FormatFeatureFlags(vk.FormatFeatureStorageImageBit) == 0 {
		return format, true
	}

	return swapped, false
}

func imageViewAspect(request VulkanImageViewRequest) vk.ImageAspectFlags {
	if !request.IsSurface && IsDepthFormat(request.Image.ImageFormat) {
		return vk.ImageAspectFlags(vk.ImageAspectDepthBit)
	}

	return request.Image.ImageAspect
}

func imageViewComponentMapping(request VulkanImageViewRequest, storageLayout bool) vk.ComponentMapping {
	components := gcn.TranslateComponentMapping(
		request.Descriptor.DataFormat, request.Descriptor.NumFormat,
		request.Descriptor.DstSelX, request.Descriptor.DstSelY, request.Descriptor.DstSelZ, request.Descriptor.DstSelW,
	)

	// Texture selectors address the guest format's memory components. A BGRA
	// or A2R10G10B10 target exchanges physical X/Z when Vulkan decodes it, so
	// compose the selectors with that exchange rather than applying it twice.
	if request.Descriptor.DataFormat == gcn2.GcnDataFormat8_8_8_8 || request.Descriptor.DataFormat == gcn2.GcnDataFormat2_10_10_10 {
		switch request.Image.ImageFormat {
		case vk.FormatB8g8r8a8Unorm, vk.FormatB8g8r8a8Snorm,
			vk.FormatB8g8r8a8Uscaled, vk.FormatB8g8r8a8Sscaled,
			vk.FormatB8g8r8a8Uint, vk.FormatB8g8r8a8Sint, vk.FormatB8g8r8a8Srgb,
			vk.FormatA2r10g10b10UnormPack32, vk.FormatA2r10g10b10SnormPack32,
			vk.FormatA2r10g10b10UintPack32, vk.FormatA2r10g10b10SintPack32:
			remap := func(component vk.ComponentSwizzle) vk.ComponentSwizzle {
				switch component {
				case vk.ComponentSwizzleR:
					return vk.ComponentSwizzleB
				case vk.ComponentSwizzleB:
					return vk.ComponentSwizzleR
				default:
					return component
				}
			}
			components.R = remap(components.R)
			components.G = remap(components.G)
			components.B = remap(components.B)
			components.A = remap(components.A)
		}
	}
	if request.IsSurface || storageLayout {
		components = vk.ComponentMapping{
			R: vk.ComponentSwizzleIdentity,
			G: vk.ComponentSwizzleIdentity,
			B: vk.ComponentSwizzleIdentity,
			A: vk.ComponentSwizzleIdentity,
		}
	}
	if request.ForPresentation {
		// Video-out buffers are opaque. Their alpha remains available to guest
		// shaders, but must not blend the completed frame against the host UI.
		components = vk.ComponentMapping{
			R: vk.ComponentSwizzleIdentity,
			G: vk.ComponentSwizzleIdentity,
			B: vk.ComponentSwizzleIdentity,
			A: vk.ComponentSwizzleOne,
		}
	}

	return components
}
