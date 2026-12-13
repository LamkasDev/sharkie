package translation

import (
	"math"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// Draw records a draw into the open render pass and marks its targets
// GPU-modified. Metadata passes and draws without a bound pipeline are skipped.
func (t *GpuTranslator) Draw(frame uint64, draw *gpu.LiverpoolDraw) {
	// These packets operate on compression metadata, not shader exports.
	// Vulkan render targets already hold the expanded color data.
	if t.activeCbMode == reg.CbModeEliminateFastClear || t.activeCbMode == reg.CbModeFmaskDecompress {
		t.LogDebug("--- METADATA PASS: color mode %d, shader draw skipped ---", t.activeCbMode)
		return
	}
	if !t.insideRenderPass || t.activePipeline == vk.NullPipeline {
		return
	}

	if draw.DbRenderControl.DepthClearEnable() || draw.DbRenderControl.StencilClearEnable() {
		t.clearDepthStencil(draw)
	}
	pushVs := t.pushDrawConstants(draw)
	t.RecordDrawDebug(frame, draw, pushVs)
	if logger.LogRenderer {
		logger.Printf("[%s] Drawing %s vertices (userData=%s, topology=%s, indexed=%s).\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Green.Sprint(draw.IndexCount),
			color.Yellow.Sprintf("0x%X", draw.UserDataHash),
			color.Green.Sprint(draw.PrimType),
			color.Green.Sprint(draw.IsIndexed),
		)
	}
	t.recordDraw(draw)
	t.markDrawTargetsWritten()
	t.graphicsWritesPending = t.graphicsWritesPending || t.activeGraphicsStores
}

// clearDepthStencil clears the depth and/or stencil aspects a draw requests
// over the area shared by the depth target and color target 0.
func (t *GpuTranslator) clearDepthStencil(draw *gpu.LiverpoolDraw) {
	var aspectMask vk.ImageAspectFlags
	if draw.DbRenderControl.DepthClearEnable() {
		aspectMask |= vk.ImageAspectFlags(vk.ImageAspectDepthBit)
	}
	if draw.DbRenderControl.StencilClearEnable() {
		aspectMask |= vk.ImageAspectFlags(vk.ImageAspectStencilBit)
	}
	clearValue := vk.ClearValue{}
	clearValue.SetDepthStencil(math.Float32frombits(draw.DbDepthClearValue), draw.DbStencilClearValue)

	width, height := intersectSurfaceExtent(0, 0, t.activeDepthSurface)
	width, height = intersectSurfaceExtent(width, height, t.activeSurface)
	vk.CmdClearAttachments(t.commandBuffer.CommandBuffer,
		1, []vk.ClearAttachment{{AspectMask: aspectMask, ClearValue: clearValue}},
		1, []vk.ClearRect{{
			Rect:       vk.Rect2D{Extent: vk.Extent2D{Width: width, Height: height}},
			LayerCount: 1,
		}})
}

// pushDrawConstants pushes the vertex and fragment push constants of a draw
// and returns the vertex ones.
func (t *GpuTranslator) pushDrawConstants(draw *gpu.LiverpoolDraw) spirvStructs.PushConstants {
	// Rect lists are drawn without clipping.
	clipControl := t.activeClipControl
	if draw.PrimType == vkGcn.PrimTypeRectList {
		clipControl |= 1 << 16
	}
	transform := viewportTransform{xScale: 1, yScale: 1, zScale: 1}
	if t.activeDynamicState != nil {
		transform = enabledViewportTransform(t.activeDynamicState)
	}

	pushVs := t.basePushConstants(draw.UserDataHash, draw.VertexShRsrc2, t.activeImageBases[imageTableRangeVertex])
	pushVs.AddressTranslationBase = t.activeTranslationBases[imageTableRangeVertex]
	pushVs.StorageSwapMask = t.activeStorageSwapMasks[imageTableRangeVertex]
	pushVs.VteControl = t.activeVteControl
	pushVs.ClipControl = clipControl
	pushVs.VpXScale, pushVs.VpXOffset = transform.xScale, transform.xOffset
	pushVs.VpYScale, pushVs.VpYOffset = transform.yScale, transform.yOffset
	pushVs.VpZScale, pushVs.VpZOffset = transform.zScale, transform.zOffset
	// The fragment control word's high bits carry per-target export remaps.
	pushFs := pushVs
	pushFs.UserSgprCount = gpu.DecodeUserSgprCount(draw.PixelShRsrc2)
	pushFs.ShaderRsrc2 = draw.PixelShRsrc2
	pushFs.ImageTableBase = t.activeImageBases[imageTableRangeFragment]
	pushFs.AddressTranslationBase = t.activeTranslationBases[imageTableRangeFragment]
	pushFs.StorageSwapMask = t.activeStorageSwapMasks[imageTableRangeFragment]
	pushFs.VteControl = t.activeVteControl |
		t.activeColorExportSwapMask<<spirvStructs.FragmentColorSwapShift |
		t.activeColorExportAlphaMask<<spirvStructs.FragmentColorAlphaToRedShift
	block := spirvStructs.PackPushConstants(&pushVs, &pushFs)
	vk.CmdPushConstants(t.commandBuffer.CommandBuffer, t.pipelineLayout, vulkan.PushConstantStageFlags,
		0, spirvStructs.PushConstantsSize, unsafe.Pointer(&block))

	return pushVs
}

// recordDraw records the draw command, binding the index buffer of indexed draws.
func (t *GpuTranslator) recordDraw(draw *gpu.LiverpoolDraw) {
	if !draw.IsIndexed {
		vk.CmdDraw(t.commandBuffer.CommandBuffer, draw.IndexCount, draw.InstanceCount, draw.VertexOffset, 0)
		return
	}

	buffer, offset, err := t.GetLinearBuffer(draw.IndexBase)
	if err != nil {
		panic(err)
	}
	indexType := vk.IndexTypeUint16
	if draw.IndexType == 1 {
		indexType = vk.IndexTypeUint32
	}
	vk.CmdBindIndexBuffer(t.commandBuffer.CommandBuffer, buffer, vk.DeviceSize(offset), indexType)
	vk.CmdDrawIndexed(t.commandBuffer.CommandBuffer, draw.IndexCount, draw.InstanceCount, draw.IndexOffset, int32(draw.VertexOffset), 0)
}

// markDrawTargetsWritten marks the bound targets valid and GPU-modified.
func (t *GpuTranslator) markDrawTargetsWritten() {
	// Masked-out targets (e.g. stencil-only passes) keep their pixels, so
	// they do not count as color writes.
	for slot, surface := range t.activeColorSurfaces {
		if surface == nil {
			continue
		}
		surface.ContentValid = true
		surface.ImageView.Image.MarkGpuModified(t.currentGuestFrame, surface.ImageView.Mips())
		if targetMaskEnabled(t.activeColorTargetMask, slot) {
			surface.ColorWrittenSinceEliminate = true
		}
	}
	if t.activeDepthSurface != nil {
		t.activeDepthSurface.ContentValid = true
		t.activeDepthSurface.ImageView.Image.MarkGpuModified(t.currentGuestFrame, t.activeDepthSurface.ImageView.Mips())
	}
}

// basePushConstants returns the push constants every stage shares: the
// user data snapshot and memory bases, and the stage's user SGPR count and
// image table base.
func (t *GpuTranslator) basePushConstants(userDataHash uint32, shRsrc2 uint32, imageBase uint32) spirvStructs.PushConstants {
	t.userDataBuffersMutex.Lock()
	t.uploadUserData(userDataHash)
	userDataOffset := t.userDataOffsets[userDataHash]
	t.userDataBuffersMutex.Unlock()

	return spirvStructs.PushConstants{
		UserDataAddress:         t.userDataBufferAddress + uint64(userDataOffset),
		OnionMemoryBaseAddress:  GlobalAllocator.DeviceAddress,
		GarlicMemoryBaseAddress: GlobalGpuAllocator.DeviceAddress,
		GdsMemoryBaseAddress:    t.gdsBufferAddress,
		UserSgprCount:           gpu.DecodeUserSgprCount(shRsrc2),
		ShaderRsrc2:             shRsrc2,
		ImageTableBase:          imageBase,
	}
}
