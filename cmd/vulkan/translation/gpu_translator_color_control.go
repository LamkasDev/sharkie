package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// handleColorMetadata handles passes that must not execute their placeholder shaders
// A fast-clear elimination after color writes preserves those pixels; before any it materializes the clear.
func (t *GpuTranslator) handleColorMetadata(frame uint64, bind *gpu.LiverpoolBindPipeline) bool {
	switch bind.RtColorControl.Mode() {
	case reg.CbModeFmaskDecompress:
		return true // Vulkan images are stored without guest FMASK compression.
	case reg.CbModeResolve:
		t.resolveColorTarget(frame, bind)
		return true
	case reg.CbModeEliminateFastClear:
		for slot, surface := range t.activeColorSurfaces {
			target := bind.ColorTargets[slot]
			if surface == nil || !target.Info.FastClear() || (surface.ContentValid && surface.ColorFrameWritten == frame) {
				continue
			}
			t.EndRenderPass()
			image := surface.ImageView.Image
			image.BarrierTransferWrite(t.commandBuffer)
			clearValue := vk.ClearValue{}
			clearValue.SetColor(vkGcn.TranslateClearColor(target.ClearWord0, target.ClearWord1,
				target.Info.Format(), target.Info.NumberType(), target.Info.CompSwap()))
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
			surface.ColorFrameWritten = frame
		}
		return true
	default:
		return false
	}
}

// resolveColorTarget performs a CB resolve pass, copying target 0 into target 1.
// Our images are single-sampled, so resolving MSAA reduces to an image copy.
func (t *GpuTranslator) resolveColorTarget(frame uint64, bind *gpu.LiverpoolBindPipeline) {
	src := t.activeColorSurfaces[0]
	dst := t.activeColorSurfaces[1]
	if dst == nil {
		// The resolve destination is written regardless of CB_TARGET_MASK.
		var err error
		dst, err = t.bindColorTarget(frame, reg.CbModeResolve, bind.ColorTargets[1])
		if err != nil {
			panic(err)
		}
	}
	if src == nil || dst == nil || src == dst {
		return
	}
	t.EndRenderPass()
	if err := src.ImageView.Image.CopyToImage(t.handles, t.commandBuffer, dst.ImageView.Image, frame); err != nil {
		t.LogDebug("  Resolve skipped: %s", err.Error())
		return
	}
	dst.ImageView.Image.MarkGpuModified(frame)
	dst.ContentValid = true
	dst.FrameUsed = frame
	dst.ColorFrameWritten = frame
}
