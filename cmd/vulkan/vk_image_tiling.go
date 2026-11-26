package vulkan

import (
	"fmt"
	"unsafe"

	vk "github.com/goki/vulkan"
)

// MemoryBarrier records a global memory barrier between pipeline stages.
func (commandBuffer *VulkanCommandBuffer) MemoryBarrier(srcStages, dstStages vk.PipelineStageFlagBits, srcAccess, dstAccess vk.AccessFlagBits) {
	vk.CmdPipelineBarrier(commandBuffer.CommandBuffer,
		vk.PipelineStageFlags(srcStages), vk.PipelineStageFlags(dstStages), 0,
		1, []vk.MemoryBarrier{{
			SType:         vk.StructureTypeMemoryBarrier,
			SrcAccessMask: vk.AccessFlags(srcAccess),
			DstAccessMask: vk.AccessFlags(dstAccess),
		}}, 0, nil, 0, nil)
}

// tiledMipLevel returns the mip level a tiled image synchronizes and its
// tiled dimensions.
func (image *VulkanImage) tiledMipLevel() (int, ImageDimensions, error) {
	mipLevel := int(image.FirstDescriptor.BaseLevel)
	if mipLevel >= len(image.Layouts) {
		return 0, ImageDimensions{}, fmt.Errorf("mip level %d out of range", mipLevel)
	}

	return mipLevel, image.GetTiledDimensions(mipLevel), nil
}

// linearLayerCopy is one array layer's copy between a linear image and the
// guest buffer backing that layer.
type linearLayerCopy struct {
	buffer vk.Buffer
	region vk.BufferImageCopy
}

// linearLayerCopies returns the copies between a linear image and its guest
// backing, one per array layer; the guest pitch is used when it is valid.
func (image *VulkanImage) linearLayerCopies(getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) ([]linearLayerCopy, error) {
	// Levels past the first have their own extent and the pitch of their layout.
	dimensions := image.GetLinearDimensions()
	mipLevel := image.FirstDescriptor.BaseLevel
	layout := image.Layouts[mipLevel]
	width, height, pitch := max(dimensions.Width>>mipLevel, 1), max(dimensions.Height>>mipLevel, 1), dimensions.Pitch
	if mipLevel != 0 {
		pitch = uint32(layout.Pitch)
	}
	if pitch < width {
		pitch = 0
	}

	// Layers sit LayerSize apart in guest memory, each keeping its own
	// alignment, and an array can span several direct allocations.
	layers := image.tiledLayerCount()
	copies := make([]linearLayerCopy, 0, layers)
	for layer := range layers {
		buffer, offset, err := getLinearBuffer(image.Address + uintptr(layout.Offset+int(layer)*layout.LayerSize))
		if err != nil {
			return nil, err
		}
		region := image.mipCopyRegion(vk.DeviceSize(offset), pitch, height, width, height, 1)
		region.ImageSubresource.BaseArrayLayer = layer
		copies = append(copies, linearLayerCopy{buffer: buffer, region: region})
	}

	return copies, nil
}

// tiledCopyRegion returns the copy between a tiled image's mip level and a
// linear staging buffer with the given row length and height.
func (image *VulkanImage) tiledCopyRegion(rowLength, height uint32) vk.BufferImageCopy {
	mipLevel := uint(image.FirstDescriptor.BaseLevel)
	width := max(uint32(image.FirstDescriptor.Width)>>mipLevel, 1)
	extentHeight := max(uint32(image.FirstDescriptor.Height)>>mipLevel, 1)

	return image.mipCopyRegion(0, rowLength, height, width, extentHeight, image.tiledLayerCount())
}

// mipCopyRegion returns a buffer/image copy of the image's base mip level
// and its first layers; the buffer holds the layers back to back.
func (image *VulkanImage) mipCopyRegion(offset vk.DeviceSize, rowLength, height, extentWidth, extentHeight, layers uint32) vk.BufferImageCopy {
	mipLevel := uint32(image.FirstDescriptor.BaseLevel)

	return vk.BufferImageCopy{
		BufferOffset:      offset,
		BufferRowLength:   rowLength,
		BufferImageHeight: image.bufferCopyHeight(height),
		ImageSubresource: vk.ImageSubresourceLayers{
			AspectMask: GetFormatAspectFlags(image.ImageFormat),
			MipLevel:   mipLevel,
			LayerCount: layers,
		},
		ImageExtent: vk.Extent3D{Width: extentWidth, Height: extentHeight, Depth: mipDepth(image.FirstDescriptor, mipLevel)},
	}
}

// recordTileConversion dispatches the detile shader converting a mip level
// between tiled guest memory and a linear staging buffer: detiling reads
// guest memory, retiling writes it. Each layer's guest buffer is resolved on
// its own, since an array can span several direct allocations.
func (image *VulkanImage) recordTileConversion(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, frame uint64, mipLevel int, dimensions ImageDimensions, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), staging vk.Buffer, retile bool) error {
	tilingIndex := tileModeForMip(image.FirstDescriptor, uint32(mipLevel), dimensions.Bpp)
	pipeline, err := GetDetilePipeline(handles, int(dimensions.Bpp), tilingIndex)
	if err != nil {
		return err
	}
	set, err := pipeline.DescriptorPool.Get(handles, frame)
	if err != nil {
		return err
	}

	vk.CmdBindPipeline(commandBuffer.CommandBuffer, vk.PipelineBindPointCompute, pipeline.Pipeline)
	layers := image.tiledLayerCount()
	stride := image.tiledLayerStride()
	layerStaging := image.GetStagingBufferSize() - stride*vk.DeviceSize(layers-1)
	for layer := range layers {
		// A padded dispatch may spill into the next layer's start, so each
		// layer's writes land before the next layer's.
		if layer != 0 {
			commandBuffer.MemoryBarrier(vk.PipelineStageComputeShaderBit, vk.PipelineStageComputeShaderBit,
				vk.AccessShaderWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit)
			if set, err = pipeline.DescriptorPool.Get(handles, frame); err != nil {
				return err
			}
		}

		// Binding 0 is the shader's input, binding 1 its output. Each guest
		// layer is a whole tiled slice of the mip level.
		layout := image.Layouts[mipLevel]
		guestBuffer, guestOffset, err := getLinearBuffer(image.Address + uintptr(layout.Offset+int(layer)*layout.LayerSize))
		if err != nil {
			return err
		}
		guest := vk.DescriptorBufferInfo{
			Buffer: guestBuffer,
			Offset: vk.DeviceSize(guestOffset),
			Range:  vk.DeviceSize(^uint64(0)), // VK_WHOLE_SIZE
		}
		linear := vk.DescriptorBufferInfo{Buffer: staging, Offset: vk.DeviceSize(layer) * stride, Range: layerStaging}
		input, output := guest, linear
		if retile {
			input, output = linear, guest
		}
		vk.UpdateDescriptorSets(handles.Device, 2, []vk.WriteDescriptorSet{
			storageBufferWrite(set, 0, input),
			storageBufferWrite(set, 1, output),
		}, 0, nil)
		vk.CmdBindDescriptorSets(commandBuffer.CommandBuffer, vk.PipelineBindPointCompute,
			pipeline.PipelineLayout, 0, 1, []vk.DescriptorSet{set}, 0, nil)
		image.dispatchTileConversion(commandBuffer, pipeline, mipLevel, dimensions, retile)
	}

	return nil
}

// dispatchTileConversion pushes a mip level's tiling constants and
// dispatches the bound tile conversion over one layer.
func (image *VulkanImage) dispatchTileConversion(commandBuffer *VulkanCommandBuffer, pipeline *DetilePipeline, mipLevel int, dimensions ImageDimensions, retile bool) {
	// The shader walks whole 8x8 micro-tiles, 64 texels per workgroup.
	paddedHeight := (dimensions.Height + 7) &^ uint32(7)
	depth := uint32(image.Layouts[mipLevel].Depth)
	pushConstants := DetilePushConstants{
		Pitch:  dimensions.Width,
		Height: paddedHeight,
		C0:     dimensions.Width / 8,
		C1:     dimensions.Width / 8 * (paddedHeight / 8),
		Sizes:  [16]uint32{depth, dimensions.Bpp},
	}
	if retile {
		pushConstants.IsRetile = 1
	}
	vk.CmdPushConstants(commandBuffer.CommandBuffer, pipeline.PipelineLayout,
		vk.ShaderStageFlags(vk.ShaderStageComputeBit), 0, uint32(DetilePushConstantsSize), unsafe.Pointer(&pushConstants))
	texels := dimensions.Width * paddedHeight * depth
	groups := (texels + 63) / 64
	if usesThickMicroTiling(image.FirstDescriptor.TilingIndex) {
		groups = (texels*dimensions.Bpp/4 + 63) / 64
	}
	vk.CmdDispatch(commandBuffer.CommandBuffer, groups, 1, 1)
}

// storageBufferWrite writes a storage buffer descriptor of a set.
func storageBufferWrite(set vk.DescriptorSet, binding uint32, info vk.DescriptorBufferInfo) vk.WriteDescriptorSet {
	return vk.WriteDescriptorSet{
		SType:           vk.StructureTypeWriteDescriptorSet,
		DstSet:          set,
		DstBinding:      binding,
		DescriptorCount: 1,
		DescriptorType:  vk.DescriptorTypeStorageBuffer,
		PBufferInfo:     []vk.DescriptorBufferInfo{info},
	}
}
