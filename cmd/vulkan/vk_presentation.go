package vulkan

import (
	"fmt"
	"runtime"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	vk "github.com/goki/vulkan"
)

// PresentationExtent describes the single mip/layer sampled by video-out.
func PresentationExtent(source *VulkanImageView) vk.Extent3D {
	level := min(uint32(source.Descriptor.BaseLevel), 15)
	return vk.Extent3D{
		Width:  max(1, uint32(source.Image.Descriptor.Width)>>level),
		Height: max(1, uint32(source.Image.Descriptor.Height)>>level),
		Depth:  1,
	}
}

// CreatePresentationSurface owns a host image of format, which must be
// size-compatible with the source, independent of guest allocations.
// Only completed frame copies write it; the frontend never samples a guest
// render target that may be cleared or replaced for the next frame.
func CreatePresentationSurface(handles *VulkanHandles, source *VulkanImageView, format vk.Format) (_ *VulkanSurface, err error) {
	if source.Image.ImageAspect != vk.ImageAspectFlags(vk.ImageAspectColorBit) {
		return nil, fmt.Errorf("presentation requires a color image")
	}
	extent := PresentationExtent(source)
	descriptor := source.Descriptor
	descriptor.BaseAddress = 0
	descriptor.Width, descriptor.Height = uint16(extent.Width), uint16(extent.Height)
	descriptor.Type = uint8(gcn.GcnImageTypeColor2D)
	descriptor.BaseLevel, descriptor.LastLevel = 0, 0
	descriptor.BaseArray, descriptor.LastArray, descriptor.Depth = 0, 0, 0
	image := &VulkanImage{
		Descriptor:  descriptor,
		ImageFormat: format,
		ImageAspect: vk.ImageAspectFlags(vk.ImageAspectColorBit),
		ImageUsage:  vk.ImageUsageFlags(vk.ImageUsageSampledBit | vk.ImageUsageTransferDstBit | vk.ImageUsageTransferSrcBit),
		MipLevels:   1,
		ArrayLayers: 1,
		Mips:        newImageMips(1, 0),
	}
	image.MarkSurface(image.AllMips())
	if swapchainFormat := vk.Format(handles.Context.SwapchainDimensions.Format); StorageImageFormat(swapchainFormat) == swapchainFormat {
		image.ImageFormat = StorageImageFormat(image.ImageFormat)
	}
	surface := &VulkanSurface{ImageView: &VulkanImageView{Image: image, Descriptor: descriptor}}

	// Vulkan writes handles into the image, so cgo needs its level state pinned.
	pinner := runtime.Pinner{}
	pinner.Pin(image)
	pinner.Pin(&image.Mips[0])
	defer pinner.Unpin()
	defer func() {
		if err != nil {
			surface.Destroy(handles.Device)
			image.Destroy(handles.Device)
		}
	}()
	if err = NewError(vk.CreateImage(handles.Device, &vk.ImageCreateInfo{
		SType:     vk.StructureTypeImageCreateInfo,
		ImageType: vk.ImageType2d,
		Format:    image.ImageFormat,
		Extent:    extent,
		MipLevels: 1, ArrayLayers: 1,
		Samples:       vk.SampleCount1Bit,
		Tiling:        vk.ImageTilingOptimal,
		Usage:         image.ImageUsage,
		InitialLayout: vk.ImageLayoutUndefined,
	}, nil, &image.Image)); err != nil {
		return nil, err
	}
	var requirements vk.MemoryRequirements
	vk.GetImageMemoryRequirements(handles.Device, image.Image, &requirements)
	requirements.Deref()
	if err = NewError(vk.AllocateMemory(handles.Device, &vk.MemoryAllocateInfo{
		SType:           vk.StructureTypeMemoryAllocateInfo,
		AllocationSize:  requirements.Size,
		MemoryTypeIndex: handles.FindMemoryType(requirements.MemoryTypeBits, vk.MemoryPropertyDeviceLocalBit),
	}, nil, &image.ImageMem)); err != nil {
		return nil, err
	}
	SetDeviceMemoryPriority(handles.Instance, handles.Device, image.ImageMem, MemoryPriorityGpuWritten)
	if err = NewError(vk.BindImageMemory(handles.Device, image.Image, image.ImageMem, 0)); err != nil {
		return nil, err
	}
	var sampler vk.Sampler
	if err = NewError(vk.CreateSampler(handles.Device, &vk.SamplerCreateInfo{
		SType:     vk.StructureTypeSamplerCreateInfo,
		MagFilter: vk.FilterNearest, MinFilter: vk.FilterNearest,
		AddressModeU: vk.SamplerAddressModeClampToEdge,
		AddressModeV: vk.SamplerAddressModeClampToEdge,
		AddressModeW: vk.SamplerAddressModeClampToEdge,
	}, nil, &sampler)); err != nil {
		return nil, err
	}
	surface.Sampler = sampler

	return surface, nil
}

func CopyToPresentation(command *VulkanCommandBuffer, source *VulkanImageView, destination *VulkanImage) {
	source.Image.SyncLock.Lock()
	defer source.Image.SyncLock.Unlock()
	source.Image.BarrierTransferSrc(command, source.Mips())
	destination.BarrierTransferWrite(command, destination.AllMips())
	vk.CmdCopyImage(command.CommandBuffer,
		source.Image.Image, vk.ImageLayoutTransferSrcOptimal,
		destination.Image, vk.ImageLayoutGeneral, 1, []vk.ImageCopy{{
			SrcSubresource: vk.ImageSubresourceLayers{
				AspectMask:     vk.ImageAspectFlags(vk.ImageAspectColorBit),
				MipLevel:       min(uint32(source.Descriptor.BaseLevel), 15),
				BaseArrayLayer: uint32(source.Descriptor.BaseArray), LayerCount: 1,
			},
			DstSubresource: vk.ImageSubresourceLayers{AspectMask: vk.ImageAspectFlags(vk.ImageAspectColorBit), LayerCount: 1},
			Extent:         PresentationExtent(source),
		}})
	source.Image.BarrierGeneralShaderAccess(command, source.Mips())
	destination.BarrierSampledRead(command, destination.AllMips())
}
