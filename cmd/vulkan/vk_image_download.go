package vulkan

import (
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// DownloadFromVkImage records a copy of the Vulkan image back into its guest
// memory, retiling tiled layouts on the GPU, and marks it synced.
func (image *VulkanImage) DownloadFromVkImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64) error {
	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()

	image.SyncLock.Lock()
	defer image.SyncLock.Unlock()

	// Linear guest memory receives the image directly, layer by layer;
	// tiled memory is retiled from a staging buffer.
	linear := isLinearTileMode(image.FirstDescriptor.TilingIndex)
	if linear {
		copies, err := image.linearLayerCopies(getLinearBuffer)
		if err != nil {
			return err
		}
		image.BarrierTransferSrc(commandBuffer)
		for _, layerCopy := range copies {
			vk.CmdCopyImageToBuffer(commandBuffer.CommandBuffer, image.Image, vk.ImageLayoutTransferSrcOptimal, layerCopy.buffer,
				1, []vk.BufferImageCopy{layerCopy.region})
		}
		commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageComputeShaderBit|vk.PipelineStageHostBit,
			vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit|vk.AccessHostReadBit)
		image.BarrierGeneralShaderAccess(commandBuffer)
	} else if err := image.downloadTiled(handles, commandBuffer, frame, getLinearBuffer); err != nil {
		return err
	}

	image.MarkSynced(frame)
	if logger.LogRenderer {
		logger.Printf("[%s] downloaded image 0x%X (%dx%d/%v) to RAM.\n",
			color.Blue.Sprintf("Frame %d", frame),
			image.Address, image.FirstDescriptor.Width, image.FirstDescriptor.Height,
			linear,
		)
	}

	return nil
}

// downloadTiled copies a tiled image's mip level into a staging buffer and
// retiles it into guest memory.
func (image *VulkanImage) downloadTiled(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, frame uint64, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) error {
	mipLevel, dimensions, err := image.tiledMipLevel()
	if err != nil {
		return err
	}
	staging, err := handles.TileStagingBufferPool.Get(handles, image.GetStagingBufferSize())
	if err != nil {
		return err
	}
	defer handles.TileStagingBufferPool.Put(staging)

	// The staging buffer may still be in use by an earlier conversion.
	commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit|vk.PipelineStageComputeShaderBit, vk.PipelineStageTransferBit,
		vk.AccessTransferReadBit|vk.AccessTransferWriteBit|vk.AccessShaderReadBit|vk.AccessShaderWriteBit, vk.AccessTransferWriteBit)
	image.BarrierTransferSrc(commandBuffer)

	// Row lengths count texels, like the upload's; a compressed width counts blocks.
	vk.CmdCopyImageToBuffer(commandBuffer.CommandBuffer, image.Image, vk.ImageLayoutTransferSrcOptimal, staging.Buffer,
		1, []vk.BufferImageCopy{image.tiledCopyRegion(dimensions.Pitch, dimensions.Height)})
	image.BarrierGeneralShaderAccess(commandBuffer)
	commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageComputeShaderBit,
		vk.AccessTransferWriteBit, vk.AccessShaderReadBit)

	return image.retileThroughVram(handles, commandBuffer, frame, mipLevel, dimensions, getLinearBuffer, staging.Buffer)
}

// retileThroughVram retiles a linear staging buffer into a VRAM copy of the
// mip level's guest bytes and copies that back to guest memory in bulk.
// Shader stores straight into host memory run at ~100 MB/s; transfers don't.
func (image *VulkanImage) retileThroughVram(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, frame uint64, mipLevel int, dimensions ImageDimensions, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), linear vk.Buffer) error {
	layout := image.Layouts[mipLevel]
	base := image.Address + uintptr(layout.Offset)
	size := vk.DeviceSize(max(layout.Size, layout.LayerSize*int(image.tiledLayerCount())))
	guestBuffer, guestOffset, err := getLinearBuffer(base)
	if err != nil {
		return err
	}
	tiled, err := handles.TileStagingBufferPool.Get(handles, size)
	if err != nil {
		return err
	}
	defer handles.TileStagingBufferPool.Put(tiled)

	// Start from the guest bytes so padding the shader skips stays intact.
	vk.CmdCopyBuffer(commandBuffer.CommandBuffer, guestBuffer, tiled.Buffer, 1, []vk.BufferCopy{{SrcOffset: vk.DeviceSize(guestOffset), Size: size}})
	commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageComputeShaderBit,
		vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit)

	// The shader addresses layers by guest address; map them into the copy.
	tiledBuffer := func(address uintptr) (vk.Buffer, uintptr, error) {
		return tiled.Buffer, address - base, nil
	}
	if err = image.recordTileConversion(handles, commandBuffer, frame, mipLevel, dimensions, tiledBuffer, linear, true); err != nil {
		return err
	}
	commandBuffer.MemoryBarrier(vk.PipelineStageComputeShaderBit, vk.PipelineStageTransferBit,
		vk.AccessShaderWriteBit, vk.AccessTransferReadBit)

	// goki/vulkan caches a struct's C copy on first use, so never reuse one.
	vk.CmdCopyBuffer(commandBuffer.CommandBuffer, tiled.Buffer, guestBuffer, 1, []vk.BufferCopy{{DstOffset: vk.DeviceSize(guestOffset), Size: size}})
	commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageComputeShaderBit|vk.PipelineStageHostBit,
		vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit|vk.AccessHostReadBit)

	return nil
}

// ShouldDownloadFromVkImage reports whether GPU writes left guest memory
// stale. Surfaces and depth images are never downloaded.
func (image *VulkanImage) ShouldDownloadFromVkImage() bool {
	if image.IsSurface || IsDepthFormat(image.ImageFormat) {
		return false
	}

	return image.HasSync(ImageSyncGpuModified)
}

// ShouldDownloadForBufferRead reports whether a GPU buffer read of the
// image's memory needs its GPU writes first; unlike CPU reads, it includes
// color surfaces.
func (image *VulkanImage) ShouldDownloadForBufferRead() bool {
	if IsDepthFormat(image.ImageFormat) {
		return false
	}

	return image.HasSync(ImageSyncGpuModified)
}
