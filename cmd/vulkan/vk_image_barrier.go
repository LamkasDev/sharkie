package vulkan

import (
	vk "github.com/goki/vulkan"
)

// ImageBarrier transitions the levels of a range to a layout, access and
// stage with one barrier per run of levels that share their previous state.
func ImageBarrier(commandBuffer *VulkanCommandBuffer, image *VulkanImage, mips MipRange,
	newLayout vk.ImageLayout,
	dstAccess vk.AccessFlags,
	dstStage vk.PipelineStageFlags,
	aspectMask vk.ImageAspectFlags,
) {
	mips = image.clampMips(mips)
	if mips.Count == 0 {
		return
	}

	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()

	var barriers []vk.ImageMemoryBarrier
	srcStage := vk.PipelineStageFlags(0)
	for level := mips.Base; level < mips.End(); {
		previous := image.Mips[level]
		end := level + 1
		for end < mips.End() && image.Mips[end].sameBarrierState(previous) {
			end++
		}
		barriers = append(barriers, vk.ImageMemoryBarrier{
			SType:               vk.StructureTypeImageMemoryBarrier,
			OldLayout:           previous.layout,
			NewLayout:           newLayout,
			SrcQueueFamilyIndex: vk.QueueFamilyIgnored,
			DstQueueFamilyIndex: vk.QueueFamilyIgnored,
			Image:               image.Image,
			SubresourceRange: vk.ImageSubresourceRange{
				AspectMask:     aspectMask,
				BaseMipLevel:   level,
				LevelCount:     end - level,
				BaseArrayLayer: 0,
				LayerCount:     vk.RemainingArrayLayers,
			},
			SrcAccessMask: previous.access,
			DstAccessMask: dstAccess,
		})
		srcStage |= previous.stage
		level = end
	}
	vk.CmdPipelineBarrier(commandBuffer.CommandBuffer, srcStage, dstStage, 0, 0, nil, 0, nil, uint32(len(barriers)), barriers)

	for level := mips.Base; level < mips.End(); level++ {
		image.Mips[level].layout = newLayout
		image.Mips[level].access = dstAccess
		image.Mips[level].stage = dstStage
	}
}

// sameBarrierState reports whether two levels were left by the same barrier.
func (mip imageMip) sameBarrierState(other imageMip) bool {
	return mip.layout == other.layout && mip.access == other.access && mip.stage == other.stage
}

// inState reports whether every level of the range is in a layout with an
// access and has no writes awaiting a read barrier.
func (image *VulkanImage) inState(mips MipRange, layout vk.ImageLayout, access vk.AccessFlags) bool {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		mip := image.Mips[level]
		if mip.layout != layout || mip.access != access || mip.sync&ImageSyncNeedsReadBarrier != 0 {
			return false
		}
	}

	return true
}

// BarrierColorAttachment makes the levels writable as color attachments.
func (image *VulkanImage) BarrierColorAttachment(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	access := vk.AccessFlags(vk.AccessColorAttachmentReadBit | vk.AccessColorAttachmentWriteBit)
	if IsDepthFormat(image.ImageFormat) || image.inState(mips, vk.ImageLayoutGeneral, access) {
		return
	}
	image.ClearSync(mips, ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutGeneral,
		access,
		vk.PipelineStageFlags(vk.PipelineStageColorAttachmentOutputBit),
		vk.ImageAspectFlags(vk.ImageAspectColorBit),
	)
}

// BarrierDepthStencilAttachment makes the levels writable as depth/stencil attachments.
func (image *VulkanImage) BarrierDepthStencilAttachment(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	access := vk.AccessFlags(vk.AccessDepthStencilAttachmentReadBit | vk.AccessDepthStencilAttachmentWriteBit)
	if image.inState(mips, vk.ImageLayoutDepthStencilAttachmentOptimal, access) {
		return
	}
	image.ClearSync(mips, ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutDepthStencilAttachmentOptimal,
		access,
		vk.PipelineStageFlags(vk.PipelineStageEarlyFragmentTestsBit|vk.PipelineStageLateFragmentTestsBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// BarrierSampledRead makes the levels readable by graphics and compute
// shaders, unless no write happened since they last were.
func (image *VulkanImage) BarrierSampledRead(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	// Sampled-image descriptors use GENERAL for both color and depth.
	// Attachment-only depth layouts do not permit these shader reads.
	if image.sampledReadable(mips) {
		return
	}
	image.ClearSync(mips, ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutGeneral,
		vk.AccessFlags(vk.AccessShaderReadBit),
		vk.PipelineStageFlags(vk.PipelineStageAllGraphicsBit|vk.PipelineStageComputeShaderBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// SampledReadReady reports whether sampling the levels needs neither an
// upload nor a barrier, so a binding recorded earlier can be reused as is.
func (image *VulkanImage) SampledReadReady(mips MipRange) bool {
	return !image.ShouldUploadToVkImage(mips) && image.sampledReadable(mips)
}

// sampledReadable reports whether the levels' last barriers made their
// writes visible to shader reads in every stage; a sampled-read barrier or
// a general barrier to all commands such as the one ending an upload.
func (image *VulkanImage) sampledReadable(mips MipRange) bool {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		mip := image.Mips[level]
		if mip.layout != vk.ImageLayoutGeneral || mip.sync&ImageSyncNeedsReadBarrier != 0 {
			return false
		}
		readOnly := mip.access == vk.AccessFlags(vk.AccessShaderReadBit)
		readAll := mip.access&vk.AccessFlags(vk.AccessShaderReadBit) != 0 && mip.stage == vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit)
		if !readOnly && !readAll {
			return false
		}
	}

	return true
}

// BarrierComputeStorageWrite makes the levels writable by compute shader stores.
func (image *VulkanImage) BarrierComputeStorageWrite(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	access := vk.AccessFlags(vk.AccessShaderReadBit | vk.AccessShaderWriteBit)
	if image.inState(mips, vk.ImageLayoutGeneral, access) {
		return
	}
	image.ClearSync(mips, ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutGeneral,
		access,
		vk.PipelineStageFlags(vk.PipelineStageComputeShaderBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// BarrierTransferSrc makes the levels readable by transfers.
func (image *VulkanImage) BarrierTransferSrc(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutTransferSrcOptimal,
		vk.AccessFlags(vk.AccessTransferReadBit),
		vk.PipelineStageFlags(vk.PipelineStageTransferBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// BarrierTransferWrite makes the levels writable by transfers.
func (image *VulkanImage) BarrierTransferWrite(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutGeneral,
		vk.AccessFlags(vk.AccessTransferWriteBit),
		vk.PipelineStageFlags(vk.PipelineStageTransferBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// BarrierGeneralShaderAccess makes the levels' writes visible to every
// later command, leaving them in GENERAL.
func (image *VulkanImage) BarrierGeneralShaderAccess(commandBuffer *VulkanCommandBuffer, mips MipRange) {
	ImageBarrier(commandBuffer, image, mips,
		vk.ImageLayoutGeneral,
		vk.AccessFlags(vk.AccessShaderReadBit|vk.AccessShaderWriteBit),
		vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}
