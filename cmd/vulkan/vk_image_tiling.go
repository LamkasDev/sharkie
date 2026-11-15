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

// linearCopyRegion returns the copy between a linear image and its guest
// backing at a buffer offset; the guest pitch is used when it is valid.
func (image *VulkanImage) linearCopyRegion(offset vk.DeviceSize) vk.BufferImageCopy {
	dimensions := image.GetLinearDimensions()
	pitch := dimensions.Pitch
	if pitch < dimensions.Width {
		pitch = 0
	}

	return image.mipCopyRegion(offset, pitch, dimensions.Height, dimensions.Width, dimensions.Height)
}

// tiledCopyRegion returns the copy between a tiled image's mip level and a
// linear staging buffer with the given row length and height.
func (image *VulkanImage) tiledCopyRegion(rowLength, height uint32) vk.BufferImageCopy {
	mipLevel := uint(image.FirstDescriptor.BaseLevel)
	width := max(uint32(image.FirstDescriptor.Width)>>mipLevel, 1)
	extentHeight := max(uint32(image.FirstDescriptor.Height)>>mipLevel, 1)

	return image.mipCopyRegion(0, rowLength, height, width, extentHeight)
}

// mipCopyRegion returns a buffer/image copy of the image's base mip level.
func (image *VulkanImage) mipCopyRegion(offset vk.DeviceSize, rowLength, height, extentWidth, extentHeight uint32) vk.BufferImageCopy {
	mipLevel := uint32(image.FirstDescriptor.BaseLevel)

	return vk.BufferImageCopy{
		BufferOffset:      offset,
		BufferRowLength:   rowLength,
		BufferImageHeight: image.bufferCopyHeight(height),
		ImageSubresource: vk.ImageSubresourceLayers{
			AspectMask: GetFormatAspectFlags(image.ImageFormat),
			MipLevel:   mipLevel,
			LayerCount: 1,
		},
		ImageExtent: vk.Extent3D{Width: extentWidth, Height: extentHeight, Depth: mipDepth(image.FirstDescriptor, mipLevel)},
	}
}

// recordTileConversion dispatches the detile shader converting a mip level
// between tiled guest memory, whose buffer holds the image at guestOffset,
// and a linear staging buffer: detiling reads guest memory, retiling writes it.
func (image *VulkanImage) recordTileConversion(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, frame uint64, mipLevel int, dimensions ImageDimensions, guestBuffer vk.Buffer, guestOffset uintptr, staging vk.Buffer, retile bool) error {
	tilingIndex := tileModeForMip(image.FirstDescriptor, uint32(mipLevel), dimensions.Bpp)
	pipeline, err := GetDetilePipeline(handles, int(dimensions.Bpp), tilingIndex)
	if err != nil {
		return err
	}
	set, err := pipeline.DescriptorPool.Get(handles, frame)
	if err != nil {
		return err
	}

	// Binding 0 is the shader's input, binding 1 its output.
	guest := vk.DescriptorBufferInfo{
		Buffer: guestBuffer,
		Offset: vk.DeviceSize(guestOffset) + vk.DeviceSize(image.Layouts[mipLevel].Offset),
		Range:  vk.DeviceSize(^uint64(0)), // VK_WHOLE_SIZE
	}
	linear := vk.DescriptorBufferInfo{Buffer: staging, Range: image.GetStagingBufferSize()}
	input, output := guest, linear
	if retile {
		input, output = linear, guest
	}
	vk.CmdBindPipeline(commandBuffer.CommandBuffer, vk.PipelineBindPointCompute, pipeline.Pipeline)
	vk.UpdateDescriptorSets(handles.Device, 2, []vk.WriteDescriptorSet{
		storageBufferWrite(set, 0, input),
		storageBufferWrite(set, 1, output),
	}, 0, nil)
	vk.CmdBindDescriptorSets(commandBuffer.CommandBuffer, vk.PipelineBindPointCompute,
		pipeline.PipelineLayout, 0, 1, []vk.DescriptorSet{set}, 0, nil)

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

	return nil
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
