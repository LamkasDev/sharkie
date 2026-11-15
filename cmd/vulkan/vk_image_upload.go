package vulkan

import (
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// UploadToVkImage records a copy of the image's guest memory into the
// Vulkan image, detiling tiled layouts on the GPU, and marks it synced.
func (image *VulkanImage) UploadToVkImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64) error {
	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()

	image.SyncLock.Lock()
	defer image.SyncLock.Unlock()
	guestBuffer, guestOffset, err := getLinearBuffer(image.Address)
	if err != nil {
		return err
	}

	// Linear guest memory is copied directly; tiled memory is detiled into
	// a staging buffer first.
	srcBuffer := guestBuffer
	var region vk.BufferImageCopy
	linear := isLinearTileMode(image.FirstDescriptor.TilingIndex)
	if linear {
		region = image.linearCopyRegion(vk.DeviceSize(guestOffset))
		commandBuffer.MemoryBarrier(vk.PipelineStageHostBit|vk.PipelineStageComputeShaderBit, vk.PipelineStageTransferBit,
			vk.AccessHostWriteBit|vk.AccessShaderWriteBit, vk.AccessTransferReadBit)
	} else {
		mipLevel, dimensions, err := image.tiledMipLevel()
		if err != nil {
			return err
		}
		staging, err := handles.StagingBufferPool.Get(handles, image.GetStagingBufferSize())
		if err != nil {
			return err
		}
		defer handles.StagingBufferPool.Put(staging)
		srcBuffer = staging.Buffer

		// The staging buffer may still be in use by an earlier conversion.
		commandBuffer.MemoryBarrier(vk.PipelineStageHostBit|vk.PipelineStageComputeShaderBit|vk.PipelineStageTransferBit, vk.PipelineStageComputeShaderBit,
			vk.AccessHostWriteBit|vk.AccessShaderWriteBit|vk.AccessTransferReadBit|vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit)
		if err = image.recordTileConversion(handles, commandBuffer, frame, mipLevel, dimensions, guestBuffer, guestOffset, staging.Buffer, false); err != nil {
			return err
		}
		commandBuffer.MemoryBarrier(vk.PipelineStageComputeShaderBit, vk.PipelineStageTransferBit,
			vk.AccessShaderWriteBit, vk.AccessTransferReadBit)
		region = image.tiledCopyRegion(dimensions.Pitch, dimensions.Height)
	}

	image.BarrierTransferWrite(commandBuffer)
	vk.CmdCopyBufferToImage(commandBuffer.CommandBuffer, srcBuffer, image.Image, vk.ImageLayoutGeneral, 1, []vk.BufferImageCopy{region})
	image.BarrierGeneralShaderAccess(commandBuffer)
	image.MarkSynced(frame)
	if logger.LogRenderer {
		logger.Printf("[%s] uploaded image 0x%X (%dx%d/%v) to VRAM.\n",
			color.Blue.Sprintf("Frame %d", frame),
			image.Address, image.FirstDescriptor.Width, image.FirstDescriptor.Height,
			linear,
		)
	}

	return nil
}

// ShouldUploadToVkImage reports whether CPU writes left the image stale.
// Surfaces and depth images are never uploaded.
func (image *VulkanImage) ShouldUploadToVkImage(frame uint64) bool {
	if image.IsSurface || IsDepthFormat(image.ImageFormat) {
		return false
	}

	return image.HasSync(ImageSyncCpuModified)
}
