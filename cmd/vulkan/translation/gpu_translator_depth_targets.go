package translation

import (
	"math"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// bindDepthTarget returns the surface of the bound depth target, or nil when
// the pipeline neither tests nor writes depth or stencil.
func (t *GpuTranslator) bindDepthTarget(bind *gpu.LiverpoolBindPipeline) (*vulkan.VulkanSurface, error) {
	address := bind.DbZWriteBase.Address()
	format, _ := vkGcn.TranslateGcnFormat(uint8(bind.DbZInfo.Format()), gcn.GcnNumFormatConvertToDepthPls, 0)
	control := bind.DbDepthControl
	if address == 0 || format == vk.FormatUndefined || !(control.ZEnable() || control.ZWriteEnable() || control.StencilEnable()) {
		return nil, nil
	}

	// Without explicit dimensions, the tile counts give the padded size.
	width := uint32(bind.DbWidth)
	if width == 0 {
		width = (bind.DbDepthSize.PitchTileMax() + 1) * 8
	}
	height := uint32(bind.DbHeight)
	if height == 0 {
		height = (bind.DbDepthSize.HeightTileMax() + 1) * 8
	}

	return t.GetSurface(spirvStructs.ImageDescriptor{
		BaseAddress: address,
		Width:       uint16(width),
		Height:      uint16(height),
		DataFormat:  uint8(bind.DbZInfo.Format()), NumFormat: gcn.GcnNumFormatConvertToDepthPls,
		DstSelX: 4, DstSelY: 5, DstSelZ: 6, DstSelW: 7,
		Depth: 1, Pitch: uint16(width),
	}, 0)
}

// usesDepth reports whether a pipeline tests, writes or clears depth.
func usesDepth(control reg.DbDepthControl, render reg.DbRenderControl) bool {
	return control.ZEnable() || control.ZWriteEnable() || render.DepthClearEnable()
}

// usesStencil reports whether a pipeline tests or clears stencil.
func usesStencil(control reg.DbDepthControl, render reg.DbRenderControl) bool {
	return control.StencilEnable() || render.StencilClearEnable()
}

// depthStencilLoadOps returns the load ops of a combined depth/stencil
// attachment and marks the aspects the pipeline uses as valid and used.
func depthStencilLoadOps(surface *vulkan.VulkanSurface, frame uint64, control reg.DbDepthControl, render reg.DbRenderControl) (depth, stencil vk.AttachmentLoadOp) {
	// A combined attachment can be used by a stencil-only pass before depth
	// rendering, or after it. Clearing/loading one aspect must not clear the
	// other or consume its first-use state.
	depth, stencil = vk.AttachmentLoadOpLoad, vk.AttachmentLoadOpLoad
	if usesDepth(control, render) {
		if !surface.DepthContentValid {
			depth = vk.AttachmentLoadOpClear
			surface.DepthContentValid = true
		}
		surface.DepthFrameUsed = frame
		surface.FrameUsed = frame
	}
	if usesStencil(control, render) {
		if !surface.StencilContentValid {
			stencil = vk.AttachmentLoadOpClear
			surface.StencilContentValid = true
		}
		surface.StencilFrameUsed = frame
		surface.FrameUsed = frame
	}

	return depth, stencil
}

// depthStencilAttachments transitions the bound depth surface and returns its
// depth and stencil attachments for a new render pass.
func (t *GpuTranslator) depthStencilAttachments(frame uint64, bind *gpu.LiverpoolBindPipeline, view vk.ImageView) (depth, stencil []vk.RenderingAttachmentInfo) {
	surface := t.activeDepthSurface
	surface.ImageView.Image.BarrierDepthStencilAttachment(t.commandBuffer, surface.ImageView.Mips())
	depthLoad, stencilLoad := depthStencilLoadOps(surface, frame, bind.DbDepthControl, bind.DbRenderControl)
	t.LogDebug("  Depth/stencil attachment: depthLoad=%d stencilLoad=%d depthValid=%t stencilValid=%t", depthLoad, stencilLoad, surface.DepthContentValid, surface.StencilContentValid)

	clearValue := vk.ClearValue{}
	clearValue.SetDepthStencil(depthClearValue(bind, surface), bind.DbStencilClearValue)
	attachment := vk.RenderingAttachmentInfo{
		SType:       vk.StructureTypeRenderingAttachmentInfo,
		ImageView:   view,
		ImageLayout: vk.ImageLayoutDepthStencilAttachmentOptimal,
		LoadOp:      depthLoad,
		StoreOp:     vk.AttachmentStoreOpStore,
		ClearValue:  clearValue,
	}
	stencilAttachment := attachment
	stencilAttachment.LoadOp = stencilLoad

	return []vk.RenderingAttachmentInfo{attachment}, []vk.RenderingAttachmentInfo{stencilAttachment}
}

// recordDepthConvention notes whether a bind's depth test orders depth as
// reversed Z; tests that don't order values (ALWAYS, EQUAL, ...) keep the
// surface's previous convention.
func recordDepthConvention(bind *gpu.LiverpoolBindPipeline, surface *vulkan.VulkanSurface) {
	if surface == nil || !bind.DbDepthControl.ZEnable() {
		return
	}
	switch bind.DbDepthControl.Zfunc() {
	case vkGcn.CompareOpLess, vkGcn.CompareOpLessOrEqual:
		surface.DepthReversed = false
	case vkGcn.CompareOpGreater, vkGcn.CompareOpGreaterOrEqual:
		surface.DepthReversed = true
	}
}

// depthClearValue returns the depth clear value, treating an unset zero as
// the far plane unless the surface's depth tests pass on greater values.
func depthClearValue(bind *gpu.LiverpoolBindPipeline, surface *vulkan.VulkanSurface) float32 {
	if bind.DbDepthClearValue == 0 && !surface.DepthReversed {
		return 1.0
	}

	return math.Float32frombits(bind.DbDepthClearValue)
}
