package translation

import (
	"fmt"
	"math"

	gcn2 "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"

	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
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

// renderingKey identifies the attachments and area of an open render pass.
type renderingKey struct {
	colorViews    [8]vk.ImageView
	depthView     vk.ImageView
	width, height uint32
}

// attachmentsInitialized reports whether every target already holds valid
// content, so continuing a render pass skips no load-op clear.
func attachmentsInitialized(bind *gpu.LiverpoolBindPipeline, colors [8]*vulkan.VulkanSurface, depth *vulkan.VulkanSurface) bool {
	for _, surface := range colors {
		if surface != nil && !surface.ContentValid {
			return false
		}
	}
	if depth == nil {
		return true
	}
	needsDepth := bind.DbDepthControl.ZEnable() || bind.DbDepthControl.ZWriteEnable() || bind.DbRenderControl.DepthClearEnable()
	needsStencil := bind.DbDepthControl.StencilEnable() || bind.DbRenderControl.StencilClearEnable()

	return (!needsDepth || depth.DepthContentValid) && (!needsStencil || depth.StencilContentValid)
}

func (t *GpuTranslator) bindPipeline(frame uint64, bind *gpu.LiverpoolBindPipeline) bool {
	t.activeCbMode = bind.RtColorControl.Mode()
	t.activeColorExportSwapMask = colorExportSwapMask(bind, [8]*vulkan.VulkanSurface{})
	t.activeColorExportAlphaMask = colorExportAlphaMask(bind)
	rtAddress := bind.ColorTargets[0].Base.Address()
	dbAddress := bind.DbZWriteBase.Address()
	if t.activeCbMode == reg.CbModeFmaskDecompress {
		return false
	}

	// Handle depth surface.
	var dbWidth, dbHeight uint32
	var depthSurface *vulkan.VulkanSurface
	depthTestEnable := bind.DbDepthControl.ZEnable()
	depthWriteEnable := bind.DbDepthControl.ZWriteEnable()
	stencilTestEnable := bind.DbDepthControl.StencilEnable()
	depthFormat, _ := vkGcn.TranslateGcnFormat(uint8(bind.DbZInfo.Format()), gcn2.GcnNumFormatConvertToDepthPls, 0)
	if dbAddress != 0 && depthFormat != vk.FormatUndefined && (depthTestEnable || depthWriteEnable || stencilTestEnable) {
		dbWidth = uint32(bind.DbWidth)
		if dbWidth == 0 {
			dbWidth = (bind.DbDepthSize.PitchTileMax() + 1) * 8
		}
		dbHeight = uint32(bind.DbHeight)
		if dbHeight == 0 {
			dbHeight = (bind.DbDepthSize.HeightTileMax() + 1) * 8
		}

		var err error
		depthSurface, err = t.GetSurface(spirvStructs.ImageDescriptor{
			BaseAddress: dbAddress,
			Width:       uint16(dbWidth),
			Height:      uint16(dbHeight),
			DataFormat:  uint8(bind.DbZInfo.Format()), NumFormat: gcn2.GcnNumFormatConvertToDepthPls,
			DstSelX: 4, DstSelY: 5, DstSelZ: 6, DstSelW: 7,
			Depth: 1, Pitch: uint16(dbWidth),
		}, 0)
		if err != nil {
			return false
		}
		dbWidth = uint32(depthSurface.ImageView.Image.FirstDescriptor.Width)
		dbHeight = uint32(depthSurface.ImageView.Image.FirstDescriptor.Height)
	} else {
		dbAddress = 0
		dbWidth = 0
		dbHeight = 0
	}
	t.activeDepthSurface = depthSurface
	t.trackDepthHtile(bind, depthSurface)

	// Bind target 0 separately because it supplies the primary pipeline extent.
	colorSurface, err := t.bindPrimaryColorTarget(frame, bind)
	if err != nil {
		return false
	}
	rtWidth, rtHeight := dbWidth, dbHeight
	if colorSurface != nil {
		rtWidth = uint32(colorSurface.ImageView.Image.FirstDescriptor.Width)
		rtHeight = uint32(colorSurface.ImageView.Image.FirstDescriptor.Height)
	}
	rtWidth, rtHeight, err = t.bindSecondaryColorTargets(frame, bind, rtWidth, rtHeight)
	if err != nil {
		panic(err)
	}
	if depthSurface != nil {
		rtWidth, rtHeight = min(rtWidth, dbWidth), min(rtHeight, dbHeight)
	}

	// Handle metadata surfaces and masks.
	t.activeColorExportSwapMask = colorExportSwapMask(bind, t.activeColorSurfaces)
	t.activeColorTargetMask = bind.RtTargetMask
	t.trackColorCmasks(bind)
	if rtWidth == 0 || rtHeight == 0 {
		t.EndRenderPass()
		t.activePipeline = vk.NullPipeline
		return false
	}
	t.activePrimType = bind.PrimType
	if t.handleColorMetadata(frame, bind) {
		return false
	}

	// Get or create framebuffer.
	fbRequest := vulkan.FramebufferRequest{
		FramebufferKey: vulkan.FramebufferKey{
			DepthGpuAddress: dbAddress,
			ColorFormats:    colorFormats(t.activeColorSurfaces),
			Width:           rtWidth,
			Height:          rtHeight,
		},
	}
	for slot, surface := range t.activeColorSurfaces {
		if surface != nil {
			fbRequest.ImageViews[slot] = surface.ImageView
			fbRequest.GpuAddresses[slot] = surface.Address
		}
	}
	if depthSurface != nil {
		fbRequest.DepthFormat = depthSurface.ImageView.Image.ImageFormat
		fbRequest.DepthImageView = depthSurface.ImageView
	}
	fb, err := t.GetFramebuffer(fbRequest)
	if err != nil {
		return false
	}

	// Gather shaders.
	var vsModule, psModule vk.ShaderModule
	var vertexShaderKey, fragmentShaderKey spirvCommon.SpirvShaderKey
	if t.activeVertexShader != nil {
		vsModule, err = t.GetShaderModule(t.activeVertexShaderKey, t.activeVertexShader)
		if err != nil {
			return false
		}
		vertexShaderKey = t.activeVertexShaderKey
	}
	if t.activeFragmentShader != nil {
		psModule, err = t.GetShaderModule(t.activeFragmentShaderKey, t.activeFragmentShader)
		if err != nil {
			return false
		}
		fragmentShaderKey = t.activeFragmentShaderKey
	}
	var tcsModule, tesModule, gsModule vk.ShaderModule
	if bind.PrimType == 17 { // RECTLIST
		tcsModule, err = t.GetRectlistTescShader()
		if err != nil {
			return false
		}
		tesModule, err = t.GetRectlistTeseShader()
		if err != nil {
			return false
		}
	} else if bind.PrimType == 19 { // QUADLIST
		tcsModule, err = t.GetQuadlistTescShader()
		if err != nil {
			return false
		}
		tesModule, err = t.GetRectlistTeseShader()
		if err != nil {
			return false
		}
	} else if t.activeGeometryShader != nil {
		gsModule, err = t.GetShaderModule(t.activeGeometryShaderKey, t.activeGeometryShader)
		if err != nil {
			return false
		}
	}

	// Translate pipeline parameters.
	logicOpEnable := vk.Bool32(vk.False)
	logicOp := vk.LogicOpCopy
	if !bind.ColorTargets[0].BlendControl.Enable() { // 0 means blending disabled.
		if !bind.ColorTargets[0].BlendControl.DisableRop3() { // 1 means ROP3 disabled.
			rop3 := bind.RtColorControl.Rop3()
			logicOpEnable = vk.Bool32(vk.True)
			logicOp = vkGcn.TranslateLogicOp(rop3)
		}
	}

	// Get pipeline.
	key := vulkan.GraphicsPipelineKey{
		VertexShaderKey:     vertexShaderKey,
		FragmentShaderKey:   fragmentShaderKey,
		RenderTargetAddress: rtAddress,
		DepthTargetAddress:  dbAddress,

		Width:    rtWidth,
		Height:   rtHeight,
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
		ColorFormats:              fb.ColorFormats,
		DepthStencilState:         vkGcn.TranslateDepthControl(bind.DbDepthControl, bind.DbStencilControl, bind.DbStencilRefMask, bind.DbStencilRefMaskBf, bind.DbRenderControl),
		LogicOpEnable:             logicOpEnable,
		LogicOp:                   logicOp,
	}
	pipeline, err := t.GetPipeline(vulkan.GraphicsPipelineRequest{
		VertexModule:        vsModule,
		TessControlModule:   tcsModule,
		TessEvalModule:      tesModule,
		GeometryModule:      gsModule,
		FragmentModule:      psModule,
		DepthFormat:         fb.DepthFormat,
		GraphicsPipelineKey: key,
	})
	if err != nil {
		return false
	}

	// Keep drawing in the open render pass when the attachments are unchanged
	// and need no load-op clears; restarting it per draw forces barriers.
	passKey := renderingKey{colorViews: fb.ColorViews, depthView: fb.DepthView, width: rtWidth, height: rtHeight}
	if t.insideRenderPass && passKey == t.activeRenderingKey && attachmentsInitialized(bind, t.activeColorSurfaces, depthSurface) {
		t.markColorAttachmentsUsed(frame, vulkan.ColorAttachmentCount(fb.ColorFormats))
		if depthSurface != nil {
			depthStencilLoadOps(depthSurface, frame, bind.DbDepthControl, bind.DbRenderControl)
		}
		if pipeline != t.activePipeline {
			vk.CmdBindPipeline(t.commandBuffer.CommandBuffer, vk.PipelineBindPointGraphics, pipeline)
			t.activePipeline = pipeline
		}

		return true
	}
	t.EndRenderPass()

	// Prepare rendering info.
	renderingInfo := &vk.RenderingInfo{
		SType:      vk.StructureTypeRenderingInfo,
		RenderArea: vk.Rect2D{Extent: vk.Extent2D{Width: rtWidth, Height: rtHeight}},
		LayerCount: 1,
	}

	renderingInfo.ColorAttachmentCount = vulkan.ColorAttachmentCount(fb.ColorFormats)
	renderingInfo.PColorAttachments = t.colorAttachments(frame, bind, fb.ColorViews, renderingInfo.ColorAttachmentCount)

	var depthAttachments []vk.RenderingAttachmentInfo
	var stencilAttachments []vk.RenderingAttachmentInfo
	if depthSurface != nil {
		depthSurface.ImageView.Image.BarrierDepthStencilAttachment(t.commandBuffer)
		depthLoad, stencilLoad := depthStencilLoadOps(depthSurface, frame, bind.DbDepthControl, bind.DbRenderControl)
		t.LogDebug("  Depth/stencil attachment: depthLoad=%d stencilLoad=%d depthValid=%t stencilValid=%t", depthLoad, stencilLoad, depthSurface.DepthContentValid, depthSurface.StencilContentValid)

		clearDepth := vk.ClearValue{}
		clearDepthVal := math.Float32frombits(bind.DbDepthClearValue)
		if bind.DbDepthClearValue == 0 && bind.DbDepthControl.Zfunc() != 4 && bind.DbDepthControl.Zfunc() != 6 {
			clearDepthVal = 1.0
		}
		clearDepth.SetDepthStencil(clearDepthVal, bind.DbStencilClearValue)

		depthAttachments = append(depthAttachments, vk.RenderingAttachmentInfo{
			SType:       vk.StructureTypeRenderingAttachmentInfo,
			ImageView:   fb.DepthView,
			ImageLayout: vk.ImageLayoutDepthStencilAttachmentOptimal,
			LoadOp:      depthLoad,
			StoreOp:     vk.AttachmentStoreOpStore,
			ClearValue:  clearDepth,
		})
		stencilAttachment := depthAttachments[0]
		stencilAttachment.LoadOp = stencilLoad
		stencilAttachments = append(stencilAttachments, stencilAttachment)

		renderingInfo.PDepthAttachment = depthAttachments
		renderingInfo.PStencilAttachment = stencilAttachments
	}

	// Start rendering and bind pipeline.
	vulkan.CmdBeginRendering(t.handles.Instance, t.commandBuffer.CommandBuffer, renderingInfo)
	vk.CmdBindPipeline(t.commandBuffer.CommandBuffer, vk.PipelineBindPointGraphics, pipeline)

	t.insideRenderPass = true
	t.activeRenderingKey = passKey
	t.activePipeline = pipeline

	if logger.LogRenderer {
		logger.Printf("[%s] Bound pipeline (vertex=%s, fragment=%s, rtAddress=0x%X, rtPitch=%d, rtSize=%dx%d).\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Yellow.Sprintf("0x%X", vertexShaderKey.Address),
			color.Yellow.Sprintf("0x%X", fragmentShaderKey.Address),
			rtAddress, bind.ColorTargets[0].Pitch, rtWidth, rtHeight,
		)
	}

	return true
}

func (t *GpuTranslator) BindComputePipeline(frame uint64, bind *gpu.LiverpoolBindComputePipeline) {
	// Gather shaders.
	var csModule vk.ShaderModule
	var err error
	if t.activeComputeShader != nil {
		csModule, err = t.GetShaderModule(t.activeComputeShaderKey, t.activeComputeShader)
		if err != nil {
			panic(err)
		}
	}

	// Get pipeline.
	pipeline, err := t.GetComputePipeline(vulkan.ComputePipelineRequest{
		ComputeModule: csModule,
		ComputePipelineKey: vulkan.ComputePipelineKey{
			ComputeModuleAddress: t.activeComputeShader.GcnShader.Address,
		},
	})
	if err != nil {
		panic(err)
	}

	// Bind pipeline.
	vk.CmdBindPipeline(t.commandBuffer.CommandBuffer, vk.PipelineBindPointCompute, pipeline)
}

func (t *GpuTranslator) GetPipeline(request vulkan.GraphicsPipelineRequest) (vk.Pipeline, error) {
	// Get already created pipeline.
	t.pipelinesMutex.Lock()
	pipeline, ok := t.pipelines[request.GraphicsPipelineKey]
	t.pipelinesMutex.Unlock()
	if ok {
		return pipeline, nil
	}

	// Create the pipeline.
	pipeline, err := vulkan.CreateGraphicsPipeline(t.handles, request, t.pipelineLayout, vk.NullPipelineCache)
	if err != nil {
		return vk.NullPipeline, fmt.Errorf("createGraphicsPipeline: %w", err)
	}
	t.pipelinesMutex.Lock()
	t.pipelines[request.GraphicsPipelineKey] = pipeline
	t.pipelinesMutex.Unlock()

	return pipeline, nil
}

func (t *GpuTranslator) GetComputePipeline(request vulkan.ComputePipelineRequest) (vk.Pipeline, error) {
	// Get already created pipeline.
	t.computePipelinesMutex.Lock()
	pipeline, ok := t.computePipelines[request.ComputePipelineKey]
	t.computePipelinesMutex.Unlock()
	if ok {
		return pipeline, nil
	}

	// Create the pipeline.
	pipeline, err := vulkan.CreateComputePipeline(t.handles, request, t.pipelineLayout, vk.NullPipelineCache)
	if err != nil {
		return vk.NullPipeline, fmt.Errorf("createComputePipeline: %w", err)
	}
	t.computePipelinesMutex.Lock()
	t.computePipelines[request.ComputePipelineKey] = pipeline
	t.computePipelinesMutex.Unlock()

	return pipeline, nil
}
