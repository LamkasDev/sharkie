package translation

import (
	"math"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// maxViewportExtent is the extent used when clipping is disabled or no
// target bounds the scissor.
const maxViewportExtent = 16384

// SetDynamicState records the viewport, scissor and blend constants of a
// dynamic state bind, skipping values the command buffer already holds.
func (t *GpuTranslator) SetDynamicState(dynamicState *gpu.LiverpoolSetDynamicState) {
	t.activeVteControl = uint32(dynamicState.PaClVteCntl)
	t.activeClipControl = uint32(dynamicState.ClipControl)
	t.activeDynamicState = dynamicState

	t.setViewport(dynamicState)
	t.setScissor(dynamicState)
	blend := [4]uint32{dynamicState.BlendRed, dynamicState.BlendGreen, dynamicState.BlendBlue, dynamicState.BlendAlpha}
	if t.recordedDynamicState.blend.update(blend) {
		vk.CmdSetBlendConstants(t.commandBuffer.CommandBuffer, &[4]float32{
			math.Float32frombits(blend[0]), math.Float32frombits(blend[1]),
			math.Float32frombits(blend[2]), math.Float32frombits(blend[3]),
		})
	}
}

// viewportTransform is the guest viewport scale and offset per axis.
type viewportTransform struct {
	xScale, xOffset float32
	yScale, yOffset float32
	zScale, zOffset float32
}

// enabledViewportTransform returns the viewport transform with disabled
// scales replaced by one and disabled offsets by zero.
func enabledViewportTransform(dynamicState *gpu.LiverpoolSetDynamicState) viewportTransform {
	control := dynamicState.PaClVteCntl
	pick := func(enabled bool, value, fallback float32) float32 {
		if enabled {
			return value
		}

		return fallback
	}

	return viewportTransform{
		xScale:  pick(control.VpXScaleEnable(), dynamicState.VpXScale, 1),
		xOffset: pick(control.VpXOffsetEnable(), dynamicState.VpXOffset, 0),
		yScale:  pick(control.VpYScaleEnable(), dynamicState.VpYScale, 1),
		yOffset: pick(control.VpYOffsetEnable(), dynamicState.VpYOffset, 0),
		zScale:  pick(control.VpZScaleEnable(), dynamicState.VpZScale, 1),
		zOffset: pick(control.VpZOffsetEnable(), dynamicState.VpZOffset, 0),
	}
}

// setViewport records the viewport derived from the guest viewport transform.
func (t *GpuTranslator) setViewport(dynamicState *gpu.LiverpoolSetDynamicState) {
	transform := enabledViewportTransform(dynamicState)
	viewport := vk.Viewport{Width: maxViewportExtent, Height: maxViewportExtent}
	if !dynamicState.ClipControl.ClipDisable() && t.activePrimType != vkGcn.PrimTypeRectList {
		viewport.X, viewport.Y = transform.xOffset-transform.xScale, transform.yOffset-transform.yScale
		viewport.Width, viewport.Height = transform.xScale*2, transform.yScale*2

		// A zero-sized viewport covers the bound target instead.
		if viewport.Width == 0 || viewport.Height == 0 {
			width, height, _ := t.primaryTargetExtent()
			viewport.X, viewport.Y = 0, 0
			viewport.Width, viewport.Height = float32(width), float32(height)
		}
	}

	// With [-W, W] clip space the vertex shader applies the Z transform
	// itself, since its range can leave [0, 1].
	viewport.MinDepth, viewport.MaxDepth = transform.zOffset, transform.zOffset+transform.zScale
	if !dynamicState.ClipControl.DxClipSpaceDef() {
		viewport.MinDepth, viewport.MaxDepth = 0, 1
	}
	viewport.MinDepth = max(0.0, min(1.0, viewport.MinDepth))
	viewport.MaxDepth = max(0.0, min(1.0, viewport.MaxDepth))
	if t.recordedDynamicState.viewport.update(viewportKey(viewport)) {
		vulkan.CmdSetViewport(t.commandBuffer.CommandBuffer, viewport)
	}
}

// ScissorRect is a scissor in screen coordinates with exclusive bottom-right.
type ScissorRect struct {
	X1, Y1, X2, Y2 int32
}

// Intersect returns the overlap of two scissors.
func (s ScissorRect) Intersect(other ScissorRect) ScissorRect {
	return ScissorRect{
		X1: max(s.X1, other.X1),
		Y1: max(s.Y1, other.Y1),
		X2: min(s.X2, other.X2),
		Y2: min(s.Y2, other.Y2),
	}
}

// decodeScissor decodes a window-relative scissor register pair, applying
// the window offset unless the top-left word disables it.
func decodeScissor(tl, br uint32, offsetX, offsetY int32) ScissorRect {
	rect := ScissorRect{
		X1: int32(tl & 0x7FFF), Y1: int32(tl >> 16 & 0x7FFF),
		X2: int32(br & 0x7FFF), Y2: int32(br >> 16 & 0x7FFF),
	}
	if tl>>31&1 == 0 {
		rect.X1, rect.Y1 = rect.X1+offsetX, rect.Y1+offsetY
		rect.X2, rect.Y2 = rect.X2+offsetX, rect.Y2+offsetY
	}

	return rect
}

// setScissor records the intersection of the screen, window, viewport and
// generic scissors, clamped to the bound target.
func (t *GpuTranslator) setScissor(dynamicState *gpu.LiverpoolSetDynamicState) {
	offsetX := int32(int16(dynamicState.WindowOffset.WindowXOffset()))
	offsetY := int32(int16(dynamicState.WindowOffset.WindowYOffset()))

	// The screen scissor ignores the window offset; the others apply when set.
	scissor := ScissorRect{
		X1: int32(int16(dynamicState.ScissorTl.TlX())),
		Y1: int32(int16(dynamicState.ScissorTl.TlY())),
		X2: int32(int16(dynamicState.ScissorBr & 0xFFFF)),
		Y2: int32(int16((dynamicState.ScissorBr >> 16) & 0xFFFF)),
	}
	if dynamicState.WindowScissorTl != 0 || dynamicState.WindowScissorBr != 0 {
		scissor = scissor.Intersect(decodeScissor(uint32(dynamicState.WindowScissorTl), dynamicState.WindowScissorBr, offsetX, offsetY))
	}
	if dynamicState.PaScModeCntl0.VpScissorEnable() {
		scissor = scissor.Intersect(decodeScissor(uint32(dynamicState.VpScissorTl), dynamicState.VpScissorBr, offsetX, offsetY))
	}
	if dynamicState.GenericScissorTl != 0 || dynamicState.GenericScissorBr != 0 {
		scissor = scissor.Intersect(decodeScissor(uint32(dynamicState.GenericScissorTl), dynamicState.GenericScissorBr, offsetX, offsetY))
	}

	// Vulkan needs a non-negative scissor; an empty one covers the target.
	targetWidth, targetHeight := int32(maxViewportExtent), int32(maxViewportExtent)
	if width, height, ok := t.primaryTargetExtent(); ok {
		targetWidth, targetHeight = int32(width), int32(height)
	}
	x1, y1 := max(0, scissor.X1), max(0, scissor.Y1)
	x2, y2 := min(targetWidth, max(0, scissor.X2)), min(targetHeight, max(0, scissor.Y2))
	rect := vk.Rect2D{
		Offset: vk.Offset2D{X: x1, Y: y1},
		Extent: vk.Extent2D{Width: uint32(max(0, x2-x1)), Height: uint32(max(0, y2-y1))},
	}
	if rect.Extent.Width == 0 || rect.Extent.Height == 0 {
		rect = vk.Rect2D{Extent: vk.Extent2D{Width: uint32(targetWidth), Height: uint32(targetHeight)}}
	}
	if t.recordedDynamicState.scissor.update(scissorKey(rect)) {
		vulkan.CmdSetScissor(t.commandBuffer.CommandBuffer, rect)
	}
}
