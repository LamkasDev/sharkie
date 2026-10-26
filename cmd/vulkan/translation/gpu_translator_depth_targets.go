package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// A combined attachment can be used by a stencil-only pass before depth
// rendering, or after it. Clearing/loading one aspect must not clear the other
// or consume its first-use state.
func depthStencilLoadOps(surface *vulkan.VulkanSurface, frame uint64, control reg.DbDepthControl, render reg.DbRenderControl) (depth, stencil vk.AttachmentLoadOp) {
	depth, stencil = vk.AttachmentLoadOpLoad, vk.AttachmentLoadOpLoad
	if control.ZEnable() || control.ZWriteEnable() || render.DepthClearEnable() {
		if !surface.DepthContentValid {
			depth = vk.AttachmentLoadOpClear
			surface.DepthContentValid = true
		}
		surface.DepthFrameUsed = frame
		surface.FrameUsed = frame
	}
	if control.StencilEnable() || render.StencilClearEnable() {
		if !surface.StencilContentValid {
			stencil = vk.AttachmentLoadOpClear
			surface.StencilContentValid = true
		}
		surface.StencilFrameUsed = frame
		surface.FrameUsed = frame
	}
	return
}
