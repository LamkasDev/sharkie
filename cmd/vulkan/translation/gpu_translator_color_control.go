package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// handleColorMetadata handles passes that must not execute their placeholder shaders
// A fast-clear elimination after rendering preserves those pixels; before rendering it materializes the same clear as the first attachment load.
func (t *GpuTranslator) handleColorMetadata(frame uint64, bind *gpu.LiverpoolBindPipeline, surface *vulkan.VulkanSurface) bool {
	switch bind.RtColorControl.Mode() {
	case reg.CbModeFmaskDecompress:
		return true // Vulkan images are stored without guest FMASK compression.
	case reg.CbModeEliminateFastClear:
		if surface == nil || !bind.CbColorInfo0.FastClear() || (surface.ContentValid && surface.FrameUsed == frame) {
			return true
		}
		t.EndRenderPass()
		image := surface.ImageView.Image
		image.BarrierTransferWrite(t.commandBuffer)
		clearValue := vk.ClearValue{}
		clearValue.SetColor(vkGcn.TranslateClearColor(bind.RtClearWord0, bind.RtClearWord1,
			bind.CbColorInfo0.Format(), bind.CbColorInfo0.NumberType(), bind.CbColorInfo0.CompSwap()))
		vk.CmdClearColorImage(t.commandBuffer.CommandBuffer, image.Image, vk.ImageLayoutGeneral,
			(*vk.ClearColorValue)(unsafe.Pointer(&clearValue)), 1, []vk.ImageSubresourceRange{{
				AspectMask: vk.ImageAspectFlags(vk.ImageAspectColorBit),
				LevelCount: 1,
				LayerCount: 1,
			}})
		image.BarrierGeneralShaderAccess(t.commandBuffer)
		image.MarkGpuModified(frame)
		surface.ContentValid = true
		surface.FrameUsed = frame
		return true
	default:
		return false
	}
}
