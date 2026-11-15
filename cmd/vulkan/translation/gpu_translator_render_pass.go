package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// renderingKey identifies the attachments and area of an open render pass.
type renderingKey struct {
	colorViews    [8]vk.ImageView
	depthView     vk.ImageView
	width, height uint32
}

// continueRenderPass binds pipeline inside the open render pass when it uses
// the same attachments and none needs a load-op clear; restarting the pass
// per draw forces barriers. It reports whether the pass was continued.
func (t *GpuTranslator) continueRenderPass(frame uint64, bind *gpu.LiverpoolBindPipeline, key renderingKey, colorCount uint32, pipeline vk.Pipeline) bool {
	if !t.insideRenderPass || key != t.activeRenderingKey || !t.attachmentsInitialized(bind) {
		return false
	}

	// Record the frame use a new pass would have recorded on load.
	for _, surface := range t.activeColorSurfaces[:colorCount] {
		if surface != nil {
			colorAttachmentLoadOp(surface, frame)
		}
	}
	if t.activeDepthSurface != nil {
		depthStencilLoadOps(t.activeDepthSurface, frame, bind.DbDepthControl, bind.DbRenderControl)
	}
	if pipeline != t.activePipeline {
		vk.CmdBindPipeline(t.commandBuffer.CommandBuffer, vk.PipelineBindPointGraphics, pipeline)
		t.activePipeline = pipeline
	}

	return true
}

// attachmentsInitialized reports whether every bound target already holds
// valid content in the aspects the pipeline uses.
func (t *GpuTranslator) attachmentsInitialized(bind *gpu.LiverpoolBindPipeline) bool {
	for _, surface := range t.activeColorSurfaces {
		if surface != nil && !surface.ContentValid {
			return false
		}
	}
	depth := t.activeDepthSurface
	if depth == nil {
		return true
	}
	depthReady := !usesDepth(bind.DbDepthControl, bind.DbRenderControl) || depth.DepthContentValid
	stencilReady := !usesStencil(bind.DbDepthControl, bind.DbRenderControl) || depth.StencilContentValid

	return depthReady && stencilReady
}

// beginRenderPass ends any open render pass, transitions the framebuffer's
// attachments, begins rendering to them and binds pipeline.
func (t *GpuTranslator) beginRenderPass(frame uint64, bind *gpu.LiverpoolBindPipeline, fb *vulkan.VulkanFramebuffer, key renderingKey, pipeline vk.Pipeline) {
	t.EndRenderPass()
	renderingInfo := &vk.RenderingInfo{
		SType:      vk.StructureTypeRenderingInfo,
		RenderArea: vk.Rect2D{Extent: vk.Extent2D{Width: key.width, Height: key.height}},
		LayerCount: 1,
	}
	renderingInfo.ColorAttachmentCount = vulkan.ColorAttachmentCount(fb.ColorFormats)
	renderingInfo.PColorAttachments = t.colorAttachments(frame, bind, fb.ColorViews, renderingInfo.ColorAttachmentCount)
	if t.activeDepthSurface != nil {
		renderingInfo.PDepthAttachment, renderingInfo.PStencilAttachment = t.depthStencilAttachments(frame, bind, fb.DepthView)
	}

	vulkan.CmdBeginRendering(t.handles.Instance, t.commandBuffer.CommandBuffer, renderingInfo)
	vk.CmdBindPipeline(t.commandBuffer.CommandBuffer, vk.PipelineBindPointGraphics, pipeline)
	t.insideRenderPass = true
	t.activeRenderingKey = key
	t.activePipeline = pipeline
}
