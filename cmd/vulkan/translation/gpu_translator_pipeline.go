package translation

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// BindPipeline binds a draw's targets and graphics pipeline. When binding
// fails or the pipeline only handles metadata, no render pass stays open, so
// following draws are skipped rather than run with a stale pipeline.
func (t *GpuTranslator) BindPipeline(frame uint64, bind *gpu.LiverpoolBindPipeline) {
	if t.bindPipeline(frame, bind) {
		return
	}
	t.EndRenderPass()
	t.activePipeline = vk.NullPipeline
}

// bindPipeline binds targets and the pipeline, continuing the open render
// pass when possible. It returns false when draws must be skipped.
func (t *GpuTranslator) bindPipeline(frame uint64, bind *gpu.LiverpoolBindPipeline) bool {
	// Consecutive draws mostly repeat the previous pipeline state; only the
	// user data, which this bind does not use, changes between them.
	state := bind.LiverpoolBindPipelineInternal
	state.UserDataHash = 0
	if t.reuseBoundPipeline(frame, bind, &state) {
		return true
	}

	t.activeCbMode = bind.RtColorControl.Mode()
	t.activeColorExportSwapMask = colorExportSwapMask(bind, [8]*vulkan.VulkanSurface{})
	t.activeColorExportAlphaMask = colorExportAlphaMask(bind)
	if t.activeCbMode == reg.CbModeFmaskDecompress {
		return false
	}

	// Bind targets; the render area is their common extent.
	depthSurface, err := t.bindDepthTarget(bind)
	if err != nil {
		return false
	}
	t.activeDepthSurface = depthSurface
	t.trackDepthHtile(bind, depthSurface)
	recordDepthConvention(bind, depthSurface)
	width, height, err := t.bindColorTargets(frame, bind)
	if err != nil {
		return false
	}
	t.activeColorExportSwapMask = colorExportSwapMask(bind, t.activeColorSurfaces)
	t.activeColorTargetMask = bind.RtTargetMask
	t.trackColorCmasks(bind)
	if width == 0 || height == 0 {
		return false
	}
	t.activePrimType = bind.PrimType
	if t.handleColorMetadata(frame, bind) {
		return false
	}

	// Get the framebuffer and pipeline.
	var depthAddress uintptr
	if t.activeDepthSurface != nil {
		depthAddress = t.activeDepthSurface.Address
	}
	fb, err := t.GetFramebuffer(t.activeFramebufferRequest(depthAddress, width, height))
	if err != nil {
		return false
	}
	request := vulkan.GraphicsPipelineRequest{
		DepthFormat:         fb.DepthFormat,
		GraphicsPipelineKey: t.graphicsPipelineKey(bind, depthAddress, width, height, fb.ColorFormats),
	}
	if err = t.setGraphicsShaderModules(&request, bind.PrimType); err != nil {
		return false
	}
	pipeline, err := t.GetPipeline(request)
	if err != nil {
		return false
	}

	// Draw into the open render pass or start a new one.
	key := renderingKey{
		colorViews: fb.ColorViews, depthView: fb.DepthView, width: width, height: height,
		colorCount: vulkan.ColorAttachmentCount(fb.ColorFormats),
	}
	if t.continueRenderPass(frame, bind, key, pipeline) {
		t.recordPipelineBind(frame, &state, pipeline)

		return true
	}
	t.beginRenderPass(frame, bind, fb, key, pipeline)
	t.recordPipelineBind(frame, &state, pipeline)
	if logger.LogRenderer {
		logger.Printf("[%s] Bound pipeline (vertex=%s, fragment=%s, rtAddress=0x%X, rtPitch=%d, rtSize=%dx%d).\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Yellow.Sprintf("0x%X", t.activeVertexShader.key.Address),
			color.Yellow.Sprintf("0x%X", t.activeFragmentShader.key.Address),
			bind.ColorTargets[0].Base.Address(), bind.ColorTargets[0].Pitch, width, height,
		)
	}

	return true
}

// setGraphicsShaderModules fills the request's stage modules from the bound
// shaders, emulating rect and quad lists with tessellation shaders.
func (t *GpuTranslator) setGraphicsShaderModules(request *vulkan.GraphicsPipelineRequest, primType uint32) error {
	var err error
	if request.VertexModule, err = t.boundShaderModule(t.activeVertexShader); err != nil {
		return err
	}
	if request.FragmentModule, err = t.boundShaderModule(t.activeFragmentShader); err != nil {
		return err
	}
	switch primType {
	case vkGcn.PrimTypeRectList:
		if request.TessControlModule, err = t.GetRectlistTescShader(); err != nil {
			return err
		}
		request.TessEvalModule, err = t.GetRectlistTeseShader()
	case vkGcn.PrimTypeQuadList:
		if request.TessControlModule, err = t.GetQuadlistTescShader(); err != nil {
			return err
		}
		request.TessEvalModule, err = t.GetRectlistTeseShader()
	default:
		request.GeometryModule, err = t.boundShaderModule(t.activeGeometryShader)
	}

	return err
}

// graphicsPipelineKey collects the pipeline state of a bind.
func (t *GpuTranslator) graphicsPipelineKey(bind *gpu.LiverpoolBindPipeline, depthAddress uintptr, width, height uint32, colorFormats [8]vk.Format) vulkan.GraphicsPipelineKey {
	logicOpEnable, logicOp := colorLogicOp(bind)

	return vulkan.GraphicsPipelineKey{
		VertexShaderKey:     t.activeVertexShader.key,
		FragmentShaderKey:   t.activeFragmentShader.key,
		RenderTargetAddress: bind.ColorTargets[0].Base.Address(),
		DepthTargetAddress:  depthAddress,

		Width:    width,
		Height:   height,
		PrimType: bind.PrimType,

		PaSuScModeCntl:            bind.PaSuScModeCntl,
		PaScModeCntl0:             bind.PaScModeCntl0,
		DbShaderControl:           bind.DbShaderControl,
		PaScAaConfig:              bind.PaScAaConfig,
		VgtMultiPrimIbResetEn:     bind.VgtMultiPrimIbResetEn,
		PaSuLineCntl:              bind.PaSuLineCntl,
		PaScAaMaskX0y0X1y0:        bind.PaScAaMaskX0y0X1y0,
		PaScAaMaskX0y1X1y1:        bind.PaScAaMaskX0y1X1y1,
		SpiShaderColFormat:        bind.SpiShaderColFormat,
		SpiShaderZFormat:          bind.SpiShaderZFormat,
		SpiVsOutConfig:            bind.SpiVsOutConfig,
		PaClVsOutCntl:             bind.PaClVsOutCntl,
		CbTargetMask:              colorTargetWriteMask(bind.RtTargetMask, t.activeColorExportSwapMask, t.activeColorExportAlphaMask),
		CbShaderMask:              bind.CbShaderMask,
		CbColorControl:            bind.RtColorControl,
		PaSuPolyOffsetClamp:       bind.PaSuPolyOffsetClamp,
		PaSuPolyOffsetFrontScale:  bind.PaSuPolyOffsetFrontScale,
		PaSuPolyOffsetFrontOffset: bind.PaSuPolyOffsetFrontOffset,
		PaSuPolyOffsetBackScale:   bind.PaSuPolyOffsetBackScale,
		PaSuPolyOffsetBackOffset:  bind.PaSuPolyOffsetBackOffset,
		DbRenderControl:           bind.DbRenderControl,
		BlendAttachments:          colorBlendAttachments(bind),
		ColorFormats:              colorFormats,
		DepthStencilState:         vkGcn.TranslateDepthControl(bind.DbDepthControl, bind.DbStencilControl, bind.DbStencilRefMask, bind.DbStencilRefMaskBf, bind.DbRenderControl),
		LogicOpEnable:             logicOpEnable,
		LogicOp:                   logicOp,
	}
}

// colorLogicOp returns the ROP3 logic op, which applies only while target 0
// has blending disabled and ROP3 enabled.
func colorLogicOp(bind *gpu.LiverpoolBindPipeline) (vk.Bool32, vk.LogicOp) {
	blend := bind.ColorTargets[0].BlendControl
	if blend.Enable() || blend.DisableRop3() {
		return vk.False, vk.LogicOpCopy
	}

	return vk.True, vkGcn.TranslateLogicOp(bind.RtColorControl.Rop3())
}

// BindComputePipeline binds the compute pipeline of the bound compute shader.
func (t *GpuTranslator) BindComputePipeline(frame uint64, bind *gpu.LiverpoolBindComputePipeline) {
	module, err := t.boundShaderModule(t.activeComputeShader)
	if err != nil {
		panic(err)
	}
	pipeline, err := t.GetComputePipeline(vulkan.ComputePipelineRequest{
		ComputeModule: module,
		ComputePipelineKey: vulkan.ComputePipelineKey{
			ComputeModuleAddress: t.activeComputeShader.shader.GcnShader.Address,
		},
	})
	if err != nil {
		panic(err)
	}
	vk.CmdBindPipeline(t.commandBuffer.CommandBuffer, vk.PipelineBindPointCompute, pipeline)
}

// GetPipeline returns the cached graphics pipeline for a request, creating it on first use.
func (t *GpuTranslator) GetPipeline(request vulkan.GraphicsPipelineRequest) (vk.Pipeline, error) {
	if pipeline, ok := t.pipelines.get(request.GraphicsPipelineKey); ok {
		return pipeline, nil
	}
	pipeline, err := vulkan.CreateGraphicsPipeline(t.handles, request, t.pipelineLayout, t.pipelineCache())
	if err != nil {
		return vk.NullPipeline, fmt.Errorf("createGraphicsPipeline: %w", err)
	}
	t.notePipelineCreated()
	t.pipelines.put(request.GraphicsPipelineKey, pipeline)

	return pipeline, nil
}

// GetComputePipeline returns the cached compute pipeline for a request, creating it on first use.
func (t *GpuTranslator) GetComputePipeline(request vulkan.ComputePipelineRequest) (vk.Pipeline, error) {
	if pipeline, ok := t.computePipelines.get(request.ComputePipelineKey); ok {
		return pipeline, nil
	}
	pipeline, err := vulkan.CreateComputePipeline(t.handles, request, t.pipelineLayout, t.pipelineCache())
	if err != nil {
		return vk.NullPipeline, fmt.Errorf("createComputePipeline: %w", err)
	}
	t.notePipelineCreated()
	t.computePipelines.put(request.ComputePipelineKey, pipeline)

	return pipeline, nil
}

// pipelineBindSnapshot is the last pipeline bind that drew, with the shaders
// and render pass it bound.
type pipelineBindSnapshot struct {
	valid    bool
	state    gpu.LiverpoolBindPipelineInternal
	frame    uint64
	serial   uint64
	pipeline vk.Pipeline
	vertex   boundShader
	fragment boundShader
	geometry boundShader
}

// recordPipelineBind remembers a pipeline bind that left its render pass
// open, for reuse by identical binds that follow.
func (t *GpuTranslator) recordPipelineBind(frame uint64, state *gpu.LiverpoolBindPipelineInternal, pipeline vk.Pipeline) {
	t.lastPipelineBind = pipelineBindSnapshot{
		valid:    true,
		state:    *state,
		frame:    frame,
		serial:   t.renderPassSerial,
		pipeline: pipeline,
		vertex:   t.activeVertexShader,
		fragment: t.activeFragmentShader,
		geometry: t.activeGeometryShader,
	}
}

// reuseBoundPipeline continues the open render pass for a bind identical to
// the last one in the same pass and frame, skipping target and pipeline
// lookups. Anything recorded outside the pass ends it, which invalidates
// the snapshot.
func (t *GpuTranslator) reuseBoundPipeline(frame uint64, bind *gpu.LiverpoolBindPipeline, state *gpu.LiverpoolBindPipelineInternal) bool {
	last := &t.lastPipelineBind
	if !last.valid || !t.insideRenderPass || last.frame != frame || last.serial != t.renderPassSerial {
		return false
	}
	if last.vertex != t.activeVertexShader || last.fragment != t.activeFragmentShader || last.geometry != t.activeGeometryShader {
		return false
	}
	if *state != last.state || !t.attachmentsInitialized(bind) {
		return false
	}

	return t.continueRenderPass(frame, bind, t.activeRenderingKey, last.pipeline)
}
