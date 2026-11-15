package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

func (t *GpuTranslator) bindColorTarget(frame uint64, mode uint32, target gpu.LiverpoolColorTarget) (*vulkan.VulkanSurface, error) {
	if target.Base.Address() == 0 || target.Info.Format() == 0 {
		return nil, nil
	}
	descriptor := colorTargetDescriptor(target)
	format, _ := vkGcn.TranslateGcnFormat(descriptor.DataFormat, descriptor.NumFormat, target.Info.CompSwap())
	if format == vk.FormatUndefined || descriptor.Width == 0 || descriptor.Height == 0 {
		return nil, nil
	}
	if mode == reg.CbModeEliminateFastClear {
		if surface := t.GetSurfaceByAddress(descriptor.BaseAddress); surface != nil && surface.ContentValid && surface.FrameUsed == frame {
			return surface, nil
		}
	}

	return t.GetSurface(descriptor, target.Info.CompSwap())
}

func (t *GpuTranslator) bindPrimaryColorTarget(frame uint64, bind *gpu.LiverpoolBindPipeline) (*vulkan.VulkanSurface, error) {
	clear(t.activeColorSurfaces[:])
	t.activeSurface = nil
	surface, err := t.bindColorTarget(frame, bind.RtColorControl.Mode(), bind.ColorTargets[0])
	if err != nil {
		return nil, err
	}
	t.activeColorSurfaces[0] = surface
	t.activeSurface = surface

	return surface, nil
}

func (t *GpuTranslator) bindSecondaryColorTargets(frame uint64, bind *gpu.LiverpoolBindPipeline, width, height uint32) (uint32, uint32, error) {
	for slot := 1; slot < len(bind.ColorTargets); slot++ {
		if uint32(bind.RtTargetMask)>>uint(slot*4)&15 == 0 {
			continue
		}
		surface, err := t.bindColorTarget(frame, bind.RtColorControl.Mode(), bind.ColorTargets[slot])
		if err != nil {
			return 0, 0, err
		}
		t.activeColorSurfaces[slot] = surface
		if surface == nil {
			continue
		}
		descriptor := surface.ImageView.Image.FirstDescriptor
		if width == 0 || height == 0 {
			width, height = uint32(descriptor.Width), uint32(descriptor.Height)
		} else {
			width, height = min(width, uint32(descriptor.Width)), min(height, uint32(descriptor.Height))
		}
	}

	return width, height, nil
}

func (t *GpuTranslator) colorAttachments(frame uint64, bind *gpu.LiverpoolBindPipeline, views [8]vk.ImageView, count uint32) []vk.RenderingAttachmentInfo {
	attachments := make([]vk.RenderingAttachmentInfo, count)
	for slot, surface := range t.activeColorSurfaces[:count] {
		attachments[slot].SType = vk.StructureTypeRenderingAttachmentInfo
		if surface == nil {
			continue
		}
		target := bind.ColorTargets[slot]
		loadOp := colorAttachmentLoadOp(surface, frame)
		t.LogDebug("  Color Attachment %d: LoadOp=%d, Address=0x%X", slot, loadOp, surface.Address)
		clearValue := vk.ClearValue{}
		clearValue.SetColor(vkGcn.TranslateClearColor(target.ClearWord0, target.ClearWord1, target.Info.Format(), target.Info.NumberType(), clearColorCompSwap(target, surface)))
		surface.ImageView.Image.BarrierColorAttachment(t.commandBuffer)
		attachments[slot] = vk.RenderingAttachmentInfo{
			SType: vk.StructureTypeRenderingAttachmentInfo, ImageView: views[slot],
			ImageLayout: vk.ImageLayoutGeneral, LoadOp: loadOp, StoreOp: vk.AttachmentStoreOpStore, ClearValue: clearValue,
		}
	}

	return attachments
}

// markColorAttachmentsUsed records frame use of the bound color targets when
// an open render pass continues; their content is already valid.
func (t *GpuTranslator) markColorAttachmentsUsed(frame uint64, count uint32) {
	for _, surface := range t.activeColorSurfaces[:count] {
		if surface == nil {
			continue
		}
		colorAttachmentLoadOp(surface, frame)
	}
}

func colorAttachmentLoadOp(surface *vulkan.VulkanSurface, frame uint64) vk.AttachmentLoadOp {
	loadOp := vk.AttachmentLoadOpLoad
	if !surface.ContentValid {
		loadOp = vk.AttachmentLoadOpClear
		surface.ContentValid = true
	}
	surface.FrameUsed = frame

	return loadOp
}

func colorTargetDescriptor(target gpu.LiverpoolColorTarget) spirvStructs.ImageDescriptor {
	pitch := vkGcn.ColorBufferPitch(target.Pitch)
	width, height := uint32(target.Width), uint32(target.Height)
	if width == 0 {
		width = pitch
	}
	if height == 0 {
		height = vkGcn.ColorBufferHeight(target.Pitch, target.Slice)
	}
	// TODO: derive the visible extent instead of recognizing padded dimensions.
	if width == 1920 && height == 1088 {
		height = 1080
	}
	if width == 640 && height == 512 {
		height = 480
	}

	return spirvStructs.ImageDescriptor{
		BaseAddress: target.Base.Address(), Width: uint16(width), Height: uint16(height), Pitch: uint16(pitch),
		DataFormat: uint8(target.Info.Format()), NumFormat: target.Info.TextureNumberFormat(),
		DstSelX: 4, DstSelY: 5, DstSelZ: 6, DstSelW: 7,
		Depth: 1, Type: gcn.GcnImageTypeColor2D, TilingIndex: uint8(target.Attrib.TileModeIndex()),
	}
}

func colorBlendAttachments(bind *gpu.LiverpoolBindPipeline) (attachments [8]vk.PipelineColorBlendAttachmentState) {
	for slot, target := range bind.ColorTargets {
		attachments[slot] = vkGcn.TranslateBlendControl(target.BlendControl, target.Info.BlendBypass())
	}
	return
}

// colorExportSwapMask returns the targets whose exports exchange red and blue to keep guest byte order.
func colorExportSwapMask(bind *gpu.LiverpoolBindPipeline, surfaces [8]*vulkan.VulkanSurface) uint32 {
	var mask uint32
	for slot, target := range bind.ColorTargets {
		swap := vkGcn.ColorExportRedBlueSwap(target.Info.Format(), target.Info.CompSwap())

		// An 8_8_8_8 address shares one image across swap modes, so compare
		// the guest's channel order with the backing image's actual order.
		if target.Info.Format() == gcn.GcnDataFormat8_8_8_8 && surfaces[slot] != nil {
			swap = (target.Info.CompSwap() == 1) != vulkan.IsBgraFormat(surfaces[slot].ImageView.Image.ImageFormat)
		}
		if swap {
			mask |= 1 << uint(slot)
		}
	}

	return mask
}

// colorExportAlphaMask returns the single-channel targets that store the shader's alpha export.
func colorExportAlphaMask(bind *gpu.LiverpoolBindPipeline) uint32 {
	var mask uint32
	for slot, target := range bind.ColorTargets {
		if vkGcn.ColorExportAlphaToRed(target.Info.Format(), target.Info.CompSwap()) {
			mask |= 1 << uint(slot)
		}
	}

	return mask
}

// clearColorCompSwap returns the swap mode matching how the surface image stores the clear word.
func clearColorCompSwap(target gpu.LiverpoolColorTarget, surface *vulkan.VulkanSurface) uint32 {
	if target.Info.Format() != gcn.GcnDataFormat8_8_8_8 {
		return target.Info.CompSwap()
	}
	if vulkan.IsBgraFormat(surface.ImageView.Image.ImageFormat) {
		return 1
	}

	return 0
}

// colorTargetWriteMask remaps guest export write enables onto the host
// channels that receive them after red/blue and alpha-to-red remapping.
func colorTargetWriteMask(mask reg.CbTargetMask, swaps, alphaToRed uint32) reg.CbTargetMask {
	value := uint32(mask)
	for slot := range uint32(8) {
		shift := slot * 4
		channels := value >> shift & 15
		if swaps&(1<<slot) != 0 {
			channels = channels&10 | (channels&1)<<2 | (channels&4)>>2
		}
		if alphaToRed&(1<<slot) != 0 {
			channels = channels&^1 | channels>>3&1
		}
		value = value&^(15<<shift) | channels<<shift
	}

	return reg.CbTargetMask(value)
}

func colorFormats(surfaces [8]*vulkan.VulkanSurface) (formats [8]vk.Format) {
	for slot, surface := range surfaces {
		if surface != nil {
			formats[slot] = surface.ImageView.Image.ImageFormat
		}
	}
	return
}
