package translation

import (
	"math"
	"time"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

var startTime time.Time

func init() {
	startTime = time.Now()
}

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

	// Get buffer addresses.
	t.userDataBuffersMutex.Lock()
	userDataOffset := t.userDataOffsets[draw.UserDataHash]
	t.userDataBuffersMutex.Unlock()

	// Perform depth/stencil clears before rendering the draw
	if draw.DbRenderControl.DepthClearEnable() || draw.DbRenderControl.StencilClearEnable() {
		var aspectMask vk.ImageAspectFlags
		if draw.DbRenderControl.DepthClearEnable() {
			aspectMask |= vk.ImageAspectFlags(vk.ImageAspectDepthBit)
		}
		if draw.DbRenderControl.StencilClearEnable() {
			aspectMask |= vk.ImageAspectFlags(vk.ImageAspectStencilBit)
		}
		clearValue := vk.ClearValue{}
		clearValue.SetDepthStencil(math.Float32frombits(draw.DbDepthClearValue), draw.DbStencilClearValue)
		clearAttachments := []vk.ClearAttachment{{
			AspectMask: aspectMask,
			ClearValue: clearValue,
		}}

		var clearWidth, clearHeight uint32
		if t.activeDepthSurface != nil {
			clearWidth = uint32(t.activeDepthSurface.ImageView.Image.FirstDescriptor.Width)
			clearHeight = uint32(t.activeDepthSurface.ImageView.Image.FirstDescriptor.Height)
		}
		if t.activeSurface != nil {
			colorWidth := uint32(t.activeSurface.ImageView.Image.FirstDescriptor.Width)
			colorHeight := uint32(t.activeSurface.ImageView.Image.FirstDescriptor.Height)
			if t.activeDepthSurface == nil {
				clearWidth, clearHeight = colorWidth, colorHeight
			}
			clearWidth, clearHeight = min(clearWidth, colorWidth), min(clearHeight, colorHeight)
		}
		clearRects := []vk.ClearRect{{
			Rect: vk.Rect2D{
				Extent: vk.Extent2D{
					Width:  clearWidth,
					Height: clearHeight,
				},
			},
			BaseArrayLayer: 0,
			LayerCount:     1,
		}}
		vk.CmdClearAttachments(t.commandBuffer.CommandBuffer, 1, clearAttachments, 1, clearRects)
	}

	// Push constants to vertex shader.
	clipControl := t.activeClipControl
	if draw.PrimType == 17 {
		clipControl |= 1 << 16
	}
	pushDataVs := spirvStructs.PushConstants{
		UserDataAddress:         t.userDataBufferAddress + uint64(userDataOffset),
		OnionMemoryBaseAddress:  GlobalAllocator.DeviceAddress,
		GarlicMemoryBaseAddress: GlobalGpuAllocator.DeviceAddress,
		UserSgprCount:           gpu.DecodeUserSgprCount(draw.VertexShRsrc2),
		VteControl:              t.activeVteControl,
		ClipControl:             clipControl,
		VpXScale:                1.0,
		VpXOffset:               0.0,
		VpYScale:                1.0,
		VpYOffset:               0.0,
	}
	if t.activeDynamicState != nil {
		if t.activeDynamicState.PaClVteCntl.VpXScaleEnable() {
			pushDataVs.VpXScale = t.activeDynamicState.VpXScale
		}
		if t.activeDynamicState.PaClVteCntl.VpXOffsetEnable() {
			pushDataVs.VpXOffset = t.activeDynamicState.VpXOffset
		}
		if t.activeDynamicState.PaClVteCntl.VpYScaleEnable() {
			pushDataVs.VpYScale = t.activeDynamicState.VpYScale
		}
		if t.activeDynamicState.PaClVteCntl.VpYOffsetEnable() {
			pushDataVs.VpYOffset = t.activeDynamicState.VpYOffset
		}
	}
	vk.CmdPushConstants(
		t.commandBuffer.CommandBuffer, t.pipelineLayout,
		vk.ShaderStageFlags(vk.ShaderStageVertexBit|vk.ShaderStageComputeBit), 0,
		spirvStructs.PushConstantsSize, unsafe.Pointer(&pushDataVs),
	)
	t.RecordDrawDebug(frame, draw, pushDataVs)

	// Push constants to fragment shader; its high control bits carry per-target export remaps.
	fragmentControl := t.activeVteControl |
		t.activeColorExportSwapMask<<spirvStructs.FragmentColorSwapShift |
		t.activeColorExportAlphaMask<<spirvStructs.FragmentColorAlphaToRedShift
	pushDataFs := spirvStructs.PushConstants{
		UserDataAddress:         t.userDataBufferAddress + uint64(userDataOffset),
		OnionMemoryBaseAddress:  GlobalAllocator.DeviceAddress,
		GarlicMemoryBaseAddress: GlobalGpuAllocator.DeviceAddress,
		UserSgprCount:           gpu.DecodeUserSgprCount(draw.PixelShRsrc2),
		ShaderRsrc2:             draw.PixelShRsrc2,
		VteControl:              fragmentControl,
		ClipControl:             clipControl,
		VpXScale:                pushDataVs.VpXScale,
		VpXOffset:               pushDataVs.VpXOffset,
		VpYScale:                pushDataVs.VpYScale,
		VpYOffset:               pushDataVs.VpYOffset,
	}
	vk.CmdPushConstants(
		t.commandBuffer.CommandBuffer, t.pipelineLayout,
		vk.ShaderStageFlags(vk.ShaderStageFragmentBit), spirvStructs.PushConstantsSize,
		spirvStructs.PushConstantsSize, unsafe.Pointer(&pushDataFs),
	)

	// Draw.
	if logger.LogRenderer {
		logger.Printf("[%s] Drawing %s vertices (userData=%s, topology=%s, indexed=%s).\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Green.Sprint(draw.IndexCount),
			color.Yellow.Sprintf("0x%X", draw.UserDataHash),
			color.Green.Sprint(draw.PrimType),
			color.Green.Sprint(draw.IsIndexed),
		)
	}
	if draw.IsIndexed {
		targetBuffer, relativeOffset, err := t.GetLinearBuffer(draw.IndexBase)
		if err != nil {
			panic(err)
		}
		indexType := vk.IndexTypeUint16
		if draw.IndexType == 1 {
			indexType = vk.IndexTypeUint32
		}
		vk.CmdBindIndexBuffer(t.commandBuffer.CommandBuffer, targetBuffer, vk.DeviceSize(relativeOffset), indexType)
		vk.CmdDrawIndexed(t.commandBuffer.CommandBuffer, draw.IndexCount, draw.InstanceCount, draw.IndexOffset, int32(draw.VertexOffset), 0)
	} else {
		vk.CmdDraw(t.commandBuffer.CommandBuffer, draw.IndexCount, draw.InstanceCount, draw.VertexOffset, 0)
	}

	// Mark surface as modified. Masked-out targets (e.g. stencil-only
	// passes) keep their pixels, so they do not count as color writes.
	for slot, surface := range t.activeColorSurfaces {
		if surface != nil {
			surface.ContentValid = true
			surface.ImageView.Image.MarkGpuModified(t.currentGuestFrame)
			if uint32(t.activeColorTargetMask)>>(slot*4)&0xF != 0 {
				surface.ColorFrameWritten = frame
			}
		}
	}
	if t.activeDepthSurface != nil {
		t.activeDepthSurface.ContentValid = true
		t.activeDepthSurface.ImageView.Image.MarkGpuModified(t.currentGuestFrame)
	}
}
