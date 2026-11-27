package vulkan

import (
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// UploadToVkImage records copies of the CPU-modified levels of a range from
// guest memory into the Vulkan image and marks them synced.
func (image *VulkanImage) UploadToVkImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64, mips MipRange) error {
	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()

	image.SyncLock.Lock()
	defer image.SyncLock.Unlock()
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		if !image.HasSync(SingleMip(level), ImageSyncCpuModified) {
			continue
		}
		if err := image.uploadMip(handles, commandBuffer, getLinearBuffer, frame, level); err != nil {
			return err
		}
		image.MarkSynced(frame, SingleMip(level))
	}

	return nil
}

// uploadMip records the copy of one level's guest memory into the image.
// Linear memory is copied directly, layer by layer; tiled memory is
// detiled into a staging buffer first.
func (image *VulkanImage) uploadMip(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64, level uint32) error {
	var copies []linearLayerCopy
	linear := isLinearTileMode(image.Descriptor.TilingIndex)
	if linear {
		var err error
		if copies, err = image.linearLayerCopies(level, getLinearBuffer); err != nil {
			return err
		}
		commandBuffer.MemoryBarrier(vk.PipelineStageHostBit|vk.PipelineStageComputeShaderBit, vk.PipelineStageTransferBit,
			vk.AccessHostWriteBit|vk.AccessShaderWriteBit, vk.AccessTransferReadBit)
	} else {
		staging, err := handles.TileStagingBufferPool.Get(handles, image.GetStagingBufferSize(level))
		if err != nil {
			return err
		}
		defer handles.TileStagingBufferPool.Put(staging)

		// The staging buffer may still be in use by an earlier conversion.
		dimensions := image.GetTiledDimensions(level)
		commandBuffer.MemoryBarrier(vk.PipelineStageHostBit|vk.PipelineStageComputeShaderBit|vk.PipelineStageTransferBit, vk.PipelineStageComputeShaderBit,
			vk.AccessHostWriteBit|vk.AccessShaderWriteBit|vk.AccessTransferReadBit|vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit)
		if err = image.recordTileConversion(handles, commandBuffer, frame, level, dimensions, getLinearBuffer, staging.Buffer, false); err != nil {
			return err
		}
		commandBuffer.MemoryBarrier(vk.PipelineStageComputeShaderBit, vk.PipelineStageTransferBit,
			vk.AccessShaderWriteBit, vk.AccessTransferReadBit)
		copies = []linearLayerCopy{{buffer: staging.Buffer, region: image.tiledCopyRegion(level, dimensions.Pitch, dimensions.Height)}}
	}

	image.BarrierTransferWrite(commandBuffer, SingleMip(level))
	for _, layerCopy := range copies {
		vk.CmdCopyBufferToImage(commandBuffer.CommandBuffer, layerCopy.buffer, image.Image, vk.ImageLayoutGeneral, 1, []vk.BufferImageCopy{layerCopy.region})
	}
	image.BarrierGeneralShaderAccess(commandBuffer, SingleMip(level))
	if logger.LogRenderer {
		logger.Printf("[%s] uploaded level %d of image 0x%X (%dx%d/%v) to VRAM.\n",
			color.Blue.Sprintf("Frame %d", frame),
			level, image.Address, image.Descriptor.Width, image.Descriptor.Height, linear,
		)
	}

	return nil
}

// ShouldUploadToVkImage reports whether CPU writes left a level of the range
// stale. Render-target levels and depth images are never uploaded this way.
func (image *VulkanImage) ShouldUploadToVkImage(mips MipRange) bool {
	if IsDepthFormat(image.ImageFormat) {
		return false
	}
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		if !image.Mips[level].surface && image.Mips[level].sync&ImageSyncCpuModified != 0 {
			return true
		}
	}

	return false
}
