package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

func (t *GpuTranslator) DmaCopy(frame uint64, dmaCopy *gpu.LiverpoolDmaCopy) {
	t.EndRenderPass()
	if dmaCopy.IsFill {
		t.DmaFill(frame, dmaCopy)
		return
	}

	// Download images intersecting DMA source region; get bound buffers.
	copySize := uintptr(dmaCopy.Count)
	err := t.DownloadRegionVkImages(dmaCopy.SrcAddress, copySize, t.commandBuffer)
	if err != nil {
		panic(err)
	}
	srcBuffer, srcOffset, err1 := t.GetLinearBuffer(dmaCopy.SrcAddress)
	dstBuffer, dstOffset, err2 := t.GetLinearBuffer(dmaCopy.DstAddress)
	if err1 != nil {
		panic(err1)
	}
	if err2 != nil {
		panic(err2)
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

	// Upload DMA destination region into any overlapping VkImages.
	for _, group := range t.CollectGpuResourcesInRange(dmaCopy.DstAddress, copySize) {
		group.MarkCpuModified(t.currentGuestFrame)
	}
}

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

	// Upload DMA destination region into any overlapping VkImages.
	for _, group := range t.CollectGpuResourcesInRange(dmaCopy.DstAddress, fillSize) {
		group.MarkCpuModified(t.currentGuestFrame)
	}
}
