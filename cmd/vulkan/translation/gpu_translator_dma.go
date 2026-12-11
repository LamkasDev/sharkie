package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// DmaCopy records a DMA copy or fill between direct memory buffers and
// marks the images over the destination CPU-modified.
func (t *GpuTranslator) DmaCopy(frame uint64, dmaCopy *gpu.LiverpoolDmaCopy) {
	t.EndRenderPass()
	if dmaCopy.SrcGds || dmaCopy.DstGds {
		// Shader atomics on GDS must finish before the transfer and later shaders see its result.
		t.commandBuffer.MemoryBarrier(vk.PipelineStageAllCommandsBit, vk.PipelineStageTransferBit,
			vk.AccessShaderWriteBit|vk.AccessTransferWriteBit, vk.AccessTransferReadBit|vk.AccessTransferWriteBit)
		if err := t.dmaGdsCopy(dmaCopy); err != nil {
			logger.Printf("[%s] %s.\n", color.Blue.Sprintf("Frame %d", frame), err.Error())
		}
		t.commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageAllCommandsBit,
			vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessShaderWriteBit|vk.AccessTransferReadBit|vk.AccessIndirectCommandReadBit)
		return
	}
	if dmaCopy.IsFill {
		t.DmaFill(frame, dmaCopy)
		return
	}

	// Download images intersecting DMA source region; get bound buffers.
	copySize := uintptr(dmaCopy.Count)
	if err := t.downloadImagesInRange(dmaCopy.SrcAddress, copySize, t.commandBuffer); err != nil {
		panic(err)
	}
	srcBuffer, srcOffset, err := t.GetLinearBuffer(dmaCopy.SrcAddress)
	if err != nil {
		panic(err)
	}
	dstBuffer, dstOffset, err := t.GetLinearBuffer(dmaCopy.DstAddress)
	if err != nil {
		panic(err)
	}

	if logger.LogRenderer {
		logger.Printf("[%s] DMA copy of %s bytes from %s to %s.\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Yellow.Sprintf("0x%X", dmaCopy.Count),
			color.Yellow.Sprintf("0x%X", dmaCopy.SrcAddress),
			color.Yellow.Sprintf("0x%X", dmaCopy.DstAddress),
		)
	}
	vk.CmdCopyBuffer(t.commandBuffer.CommandBuffer, srcBuffer, dstBuffer, 1, []vk.BufferCopy{{
		SrcOffset: vk.DeviceSize(srcOffset),
		DstOffset: vk.DeviceSize(dstOffset),
		Size:      vk.DeviceSize(copySize),
	}})

	// Images over the destination re-upload on their next use.
	t.markImagesCpuModified(dmaCopy.DstAddress, copySize)
}

// DmaFill records a dword fill of direct memory; a fill of tracked metadata
// also invalidates its render target.
func (t *GpuTranslator) DmaFill(frame uint64, dmaCopy *gpu.LiverpoolDmaCopy) {
	dstBuffer, dstOffset, err := t.GetLinearBuffer(dmaCopy.DstAddress)
	if err != nil {
		panic(err)
	}
	fillSize := uintptr(dmaCopy.Count) &^ 3
	if dstOffset%4 != 0 || fillSize == 0 {
		logger.Printf("dma fill at 0x%X (0x%X bytes) is not dword aligned.\n", dmaCopy.DstAddress, dmaCopy.Count)
		return
	}

	if logger.LogRenderer {
		logger.Printf("[%s] DMA fill of %s bytes from %s to %s.\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Yellow.Sprintf("0x%X", dmaCopy.Count),
			color.Yellow.Sprintf("0x%X", dmaCopy.SrcAddress),
			color.Yellow.Sprintf("0x%X", dmaCopy.DstAddress),
		)
	}
	vk.CmdFillBuffer(t.commandBuffer.CommandBuffer, dstBuffer, vk.DeviceSize(dstOffset), vk.DeviceSize(fillSize), dmaCopy.FillValue)
	t.handleMetadataFill(dmaCopy.DstAddress)

	// Images over the destination re-upload on their next use.
	t.markImagesCpuModified(dmaCopy.DstAddress, fillSize)
}
