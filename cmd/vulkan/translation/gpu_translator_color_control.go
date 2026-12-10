package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// handleColorMetadata performs the color passes that act on compression
// metadata instead of running their placeholder shaders, and reports
// whether the bind was one.
func (t *GpuTranslator) handleColorMetadata(frame uint64, bind *gpu.LiverpoolBindPipeline) bool {
	switch bind.RtColorControl.Mode() {
	case reg.CbModeFmaskDecompress:
		// Vulkan images are stored without guest FMASK compression.
		return true
	case reg.CbModeResolve:
		t.resolveColorTarget(frame, bind)
		return true
	case reg.CbModeEliminateFastClear:
		// We don't track CMASK, so pixels written since the previous
		// elimination stand for the tiles drawn after the fast clear. An
		// elimination after such writes preserves them; without any, it
		// materializes the clear. The writes may come from earlier ring works.
		for slot, surface := range t.activeColorSurfaces {
			target := bind.ColorTargets[slot]
			if surface == nil || !target.Info.FastClear() {
				continue
			}
			if !(surface.ContentValid && surface.ColorWrittenSinceEliminate) {
				t.clearColorTarget(frame, surface, target)
			}
			surface.ColorWrittenSinceEliminate = false
		}

		return true
	default:
		return false
	}
}

// clearColorTarget fills a color surface with its target's clear color.
func (t *GpuTranslator) clearColorTarget(frame uint64, surface *vulkan.VulkanSurface, target gpu.LiverpoolColorTarget) {
	t.EndRenderPass()
	image, mips := surface.ImageView.Image, surface.ImageView.Mips()
	image.BarrierTransferWrite(t.commandBuffer, mips)
	clearValue := vk.ClearValue{}
	clearValue.SetColor(vkGcn.TranslateClearColor(target.ClearWord0, target.ClearWord1,
		target.Info.Format(), target.Info.NumberType(), target.Info.CompSwap()))
	vk.CmdClearColorImage(t.commandBuffer.CommandBuffer, image.Image, vk.ImageLayoutGeneral,
		(*vk.ClearColorValue)(unsafe.Pointer(&clearValue)), 1, []vk.ImageSubresourceRange{{
			AspectMask:   vk.ImageAspectFlags(vk.ImageAspectColorBit),
			BaseMipLevel: mips.Base,
			LevelCount:   mips.Count,
			LayerCount:   1,
		}})
	image.BarrierGeneralShaderAccess(t.commandBuffer, mips)
	markColorWritten(frame, surface)
}

// markColorWritten marks a surface's color content valid and written this frame.
func markColorWritten(frame uint64, surface *vulkan.VulkanSurface) {
	surface.ImageView.Image.MarkGpuModified(frame, surface.ImageView.Mips())
	surface.ContentValid = true
	surface.FrameUsed = frame
	surface.ColorWrittenSinceEliminate = true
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
	if err := src.ImageView.Image.CopyToImage(t.handles, t.commandBuffer, dst.ImageView.Image, frame, src.ImageView.Mips()); err != nil {
		t.LogDebug("  Resolve skipped: %s", err.Error())
		return
	}
	markColorWritten(frame, dst)
}
