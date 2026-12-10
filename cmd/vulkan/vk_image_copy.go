package vulkan

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// CanCopyToImage reports whether a GPU copy can carry the image's levels into dst.
func (image *VulkanImage) CanCopyToImage(dst *VulkanImage) bool {
	if GetFormatAspectFlags(image.ImageFormat) != GetFormatAspectFlags(dst.ImageFormat) {
		return false
	}
	if IsDepthFormat(image.ImageFormat) || IsDepthFormat(dst.ImageFormat) {
		return image.ImageFormat == dst.ImageFormat
	}
	srcDimensions := image.GetLinearDimensions()
	dstDimensions := dst.GetLinearDimensions()
	if srcDimensions.Bpp != dstDimensions.Bpp {
		return false
	}
	if srcDimensions.IsBlock == dstDimensions.IsBlock {
		return true
	}

	// Vulkan copies between a compressed format and an uncompressed one whose
	// texel size equals the block size, one texel per block. Only images of
	// the same block grid share a guest layout.
	return blockGrid(image) == blockGrid(dst)
}

// blockGrid returns the base level's width and height in copy units; blocks
// for compressed formats, texels otherwise.
func blockGrid(image *VulkanImage) [2]uint32 {
	width, height := uint32(image.Descriptor.Width), uint32(image.Descriptor.Height)
	if image.GetLinearDimensions().IsBlock {
		width, height = (width+3)/4, (height+3)/4
	}

	return [2]uint32{width, height}
}

// CopyToImage copies the levels of a range into the same levels of dst on
// the GPU, each taking the source level's sync state. CPU-modified source
// levels are not copied; their dst levels upload from guest memory instead.
func (image *VulkanImage) CopyToImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, dst *VulkanImage, frame uint64, mips MipRange) error {
	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()

	if !image.CanCopyToImage(dst) {
		return fmt.Errorf("incompatible image copy formats: %d to %d", image.ImageFormat, dst.ImageFormat)
	}
	mips = dst.clampMips(image.clampMips(mips))
	copies := image.copyRegions(dst, mips)
	image.SyncLock.Lock()
	dst.SyncLock.Lock()
	defer image.SyncLock.Unlock()
	defer dst.SyncLock.Unlock()

	if len(copies) != 0 {
		image.recordCopy(commandBuffer, dst, mips, copies)
	}

	// Mark synced levels before GPU-modified ones, so the traps end in the
	// state the GPU-only levels need.
	copied := make(map[uint32]bool, len(copies))
	for _, region := range copies {
		copied[region.DstSubresource.MipLevel] = true
	}
	for level := mips.Base; level < mips.End(); level++ {
		switch {
		case image.HasSync(SingleMip(level), ImageSyncCpuModified):
			dst.MarkCpuModified(frame, SingleMip(level))
		case copied[level] && !image.HasSync(SingleMip(level), ImageSyncGpuModified):
			dst.MarkSynced(frame, SingleMip(level))
		}
	}
	for level := range copied {
		if image.HasSync(SingleMip(level), ImageSyncGpuModified) {
			dst.MarkGpuModified(frame, SingleMip(level))
		}
	}
	if logger.LogRenderer {
		logger.Printf("[%s] copied image 0x%X (%dx%d) to 0x%X (%dx%d), levels %d-%d.\n",
			color.Blue.Sprintf("Frame %d", frame),
			image.Address, image.Descriptor.Width, image.Descriptor.Height,
			dst.Address, dst.Descriptor.Width, dst.Descriptor.Height,
			mips.Base, mips.End()-1,
		)
	}

	return nil
}

// recordCopy records the copy of the regions with barriers around both images' levels.
func (image *VulkanImage) recordCopy(commandBuffer *VulkanCommandBuffer, dst *VulkanImage, mips MipRange, copies []vk.ImageCopy) {
	image.BarrierTransferSrc(commandBuffer, mips)
	dst.BarrierTransferWrite(commandBuffer, mips)
	vk.CmdCopyImage(commandBuffer.CommandBuffer,
		image.Image, vk.ImageLayoutTransferSrcOptimal,
		dst.Image, vk.ImageLayoutGeneral,
		uint32(len(copies)), copies)
	image.BarrierGeneralShaderAccess(commandBuffer, mips)
	if !IsDepthFormat(dst.ImageFormat) {
		dst.BarrierGeneralShaderAccess(commandBuffer, mips)
		return
	}
	ImageBarrier(commandBuffer, dst, mips,
		vk.ImageLayoutDepthStencilAttachmentOptimal,
		vk.AccessFlags(vk.AccessDepthStencilAttachmentReadBit|vk.AccessDepthStencilAttachmentWriteBit),
		vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit),
		GetFormatAspectFlags(dst.ImageFormat),
	)
}

// copyDimension allows a partial compressed block only at both image edges.
// Unequal dimensions smaller than one block have no legal overlap at offset 0.
func copyDimension(src, dst, block uint32) uint32 {
	if src == dst {
		return src
	}

	return min(src, dst) / block * block
}

// mixedCopyDimension returns the source extent copying whole blocks between
// compressed and uncompressed levels, where a texel of one is a block of the
// other. A compressed destination region may not run past its level.
func mixedCopyDimension(src, dst, srcBlock, dstBlock uint32) uint32 {
	blocks := min((src+srcBlock-1)/srcBlock, (dst+dstBlock-1)/dstBlock)
	if blocks*dstBlock > dst {
		blocks = dst / dstBlock
	}

	return min(blocks*srcBlock, src)
}

// copyRegions returns the copies of the range's levels that the source holds
// (not CPU-modified) and that overlap dst in whole blocks.
func (image *VulkanImage) copyRegions(dst *VulkanImage, mips MipRange) []vk.ImageCopy {
	srcBlock, dstBlock := uint32(1), uint32(1)
	if image.GetLinearDimensions().IsBlock {
		srcBlock = 4
	}
	if dst.GetLinearDimensions().IsBlock {
		dstBlock = 4
	}

	var copies []vk.ImageCopy
	for level := mips.Base; level < mips.End(); level++ {
		if image.HasSync(SingleMip(level), ImageSyncCpuModified) {
			continue
		}
		srcWidth := max(uint32(image.Descriptor.Width)>>level, 1)
		srcHeight := max(uint32(image.Descriptor.Height)>>level, 1)
		dstWidth := max(uint32(dst.Descriptor.Width)>>level, 1)
		dstHeight := max(uint32(dst.Descriptor.Height)>>level, 1)

		extentWidth := copyDimension(srcWidth, dstWidth, srcBlock)
		extentHeight := copyDimension(srcHeight, dstHeight, srcBlock)
		if srcBlock != dstBlock {
			extentWidth = mixedCopyDimension(srcWidth, dstWidth, srcBlock, dstBlock)
			extentHeight = mixedCopyDimension(srcHeight, dstHeight, srcBlock, dstBlock)
		}
		if extentWidth == 0 || extentHeight == 0 {
			continue
		}
		extentDepth := min(mipDepth(image.Descriptor, level), mipDepth(dst.Descriptor, level))

		copies = append(copies, vk.ImageCopy{
			SrcSubresource: vk.ImageSubresourceLayers{
				AspectMask: GetFormatAspectFlags(image.ImageFormat),
				MipLevel:   level,
				LayerCount: 1,
			},
			DstSubresource: vk.ImageSubresourceLayers{
				AspectMask: GetFormatAspectFlags(dst.ImageFormat),
				MipLevel:   level,
				LayerCount: 1,
			},
			Extent: vk.Extent3D{Width: extentWidth, Height: extentHeight, Depth: extentDepth},
		})
	}

	return copies
}

// CopyToLayer copies the image's base level into one layer of a dst level
// on the GPU and marks that level GPU-modified. Stale guest data of the
// level uploads first, so it cannot overwrite the copy later.
func (image *VulkanImage) CopyToLayer(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, dst *VulkanImage, frame uint64, level, layer uint32, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) error {
	if dst.ShouldUploadToVkImage(SingleMip(level)) {
		if err := dst.UploadToVkImage(handles, commandBuffer, getLinearBuffer, frame, SingleMip(level)); err != nil {
			return err
		}
	}

	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()
	image.SyncLock.Lock()
	dst.SyncLock.Lock()
	defer image.SyncLock.Unlock()
	defer dst.SyncLock.Unlock()

	region := vk.ImageCopy{
		SrcSubresource: vk.ImageSubresourceLayers{AspectMask: GetFormatAspectFlags(image.ImageFormat), LayerCount: 1},
		DstSubresource: vk.ImageSubresourceLayers{
			AspectMask:     GetFormatAspectFlags(dst.ImageFormat),
			MipLevel:       level,
			BaseArrayLayer: layer,
			LayerCount:     1,
		},
		Extent: vk.Extent3D{Width: uint32(image.Descriptor.Width), Height: uint32(image.Descriptor.Height), Depth: 1},
	}
	image.BarrierTransferSrc(commandBuffer, SingleMip(0))
	dst.BarrierTransferWrite(commandBuffer, SingleMip(level))
	vk.CmdCopyImage(commandBuffer.CommandBuffer, image.Image, vk.ImageLayoutTransferSrcOptimal,
		dst.Image, vk.ImageLayoutGeneral, 1, []vk.ImageCopy{region})
	image.BarrierGeneralShaderAccess(commandBuffer, SingleMip(0))
	dst.BarrierGeneralShaderAccess(commandBuffer, SingleMip(level))
	dst.MarkGpuModified(frame, SingleMip(level))

	return nil
}

// CanCopyDepthToColor reports whether CopyDepthToColor can carry the image's
// 32-bit float depth into dst (a color image with 32-bit texels).
func (image *VulkanImage) CanCopyDepthToColor(dst *VulkanImage) bool {
	if image.ImageFormat != vk.FormatD32Sfloat && image.ImageFormat != vk.FormatD32SfloatS8Uint {
		return false
	}
	if IsDepthFormat(dst.ImageFormat) || dst.GetLinearDimensions().IsBlock {
		return false
	}

	return dst.GetLinearDimensions().Bpp == 4
}

// CopyDepthToColor copies the base level's depth bits into dst's base level
// through a VRAM staging buffer, since images of different aspects cannot be
// copied directly and marks that level GPU-modified. The guest reads depth
// as an R32 texture this way after copying the depth surface's memory.
func (image *VulkanImage) CopyDepthToColor(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, dst *VulkanImage, frame uint64) error {
	width := min(uint32(image.Descriptor.Width), uint32(dst.Descriptor.Width))
	height := min(uint32(image.Descriptor.Height), uint32(dst.Descriptor.Height))
	staging, err := handles.TileStagingBufferPool.Get(handles, vk.DeviceSize(width*height*4))
	if err != nil {
		return err
	}
	defer handles.TileStagingBufferPool.Put(staging)

	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()
	image.SyncLock.Lock()
	dst.SyncLock.Lock()
	defer image.SyncLock.Unlock()
	defer dst.SyncLock.Unlock()

	// The staging buffer may still be in use by an earlier conversion.
	commandBuffer.MemoryBarrier(vk.PipelineStageComputeShaderBit|vk.PipelineStageTransferBit, vk.PipelineStageTransferBit,
		vk.AccessShaderReadBit|vk.AccessShaderWriteBit|vk.AccessTransferReadBit|vk.AccessTransferWriteBit, vk.AccessTransferWriteBit)
	extent := vk.Extent3D{Width: width, Height: height, Depth: 1}
	image.BarrierTransferSrc(commandBuffer, SingleMip(0))
	vk.CmdCopyImageToBuffer(commandBuffer.CommandBuffer, image.Image, vk.ImageLayoutTransferSrcOptimal, staging.Buffer, 1, []vk.BufferImageCopy{{
		ImageSubresource: vk.ImageSubresourceLayers{AspectMask: vk.ImageAspectFlags(vk.ImageAspectDepthBit), LayerCount: 1},
		ImageExtent:      extent,
	}})
	image.BarrierGeneralShaderAccess(commandBuffer, SingleMip(0))

	// Then from the buffer into the color image.
	commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageTransferBit, vk.AccessTransferWriteBit, vk.AccessTransferReadBit)
	dst.BarrierTransferWrite(commandBuffer, SingleMip(0))
	vk.CmdCopyBufferToImage(commandBuffer.CommandBuffer, staging.Buffer, dst.Image, vk.ImageLayoutGeneral, 1, []vk.BufferImageCopy{{
		ImageSubresource: vk.ImageSubresourceLayers{AspectMask: vk.ImageAspectFlags(vk.ImageAspectColorBit), LayerCount: 1},
		ImageExtent:      extent,
	}})
	dst.BarrierGeneralShaderAccess(commandBuffer, SingleMip(0))
	dst.MarkGpuModified(frame, SingleMip(0))

	return nil
}
