package translation

import (
	"fmt"
	"math"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
)

// EnableDebugDump starts recording a debug dump of a frame.
func (t *GpuTranslator) EnableDebugDump(frame uint64) {
	t.debugDumpMutex.Lock()
	defer t.debugDumpMutex.Unlock()
	t.debugDumpEnabled = true
	t.debugDumpActive.Store(true)
	t.debugDumpFrame = frame
	t.debugDumpLog.Reset()
	t.debugDumpShaders = make(map[spirvCommon.SpirvShaderKey]bool)
	t.debugDumpLog.WriteString(fmt.Sprintf("==================== FRAME %d DEBUG DUMP ====================\n", frame))
}

// DisableDebugDump stops recording, keeping what was recorded.
func (t *GpuTranslator) DisableDebugDump() {
	t.debugDumpMutex.Lock()
	defer t.debugDumpMutex.Unlock()
	t.debugDumpEnabled = false
	t.debugDumpActive.Store(false)
}

// IsDebugDumpEnabled reports whether the current frame records a debug dump.
func (t *GpuTranslator) IsDebugDumpEnabled() bool {
	return t.debugDumpActive.Load()
}

// LogDebug appends a formatted line to the debug dump while one is recorded.
func (t *GpuTranslator) LogDebug(format string, args ...any) {
	t.debugDumpMutex.Lock()
	defer t.debugDumpMutex.Unlock()
	if t.debugDumpEnabled {
		t.debugDumpLog.WriteString(fmt.Sprintf(format, args...))
		t.debugDumpLog.WriteByte('\n')
	}
}

// GetAndClearDebugDump stops recording and returns the dump with its frame.
func (t *GpuTranslator) GetAndClearDebugDump() (string, uint64) {
	t.debugDumpMutex.Lock()
	defer t.debugDumpMutex.Unlock()
	t.debugDumpEnabled = false
	t.debugDumpActive.Store(false)
	frame := t.debugDumpFrame
	res := t.debugDumpLog.String()
	t.debugDumpLog.Reset()
	t.debugDumpShaders = nil

	return res, frame
}

// RecordShaderDebug saves each translated variant once in an explicitly
// requested frame. Ordinary rendering does not serialize shader programs.
func (t *GpuTranslator) RecordShaderDebug(key spirvCommon.SpirvShaderKey, shader *spirv.SpirvShader) {
	if shader == nil {
		return
	}
	t.debugDumpMutex.Lock()
	defer t.debugDumpMutex.Unlock()
	if !t.debugDumpEnabled || t.debugDumpShaders[key] {
		return
	}
	t.debugDumpShaders[key] = true
	fmt.Fprintf(&t.debugDumpLog, "--- SHADER: Address=0x%X, Context=0x%X, Stage=%s ---\n", key.Address, key.ContextHash, shader.GcnShader.Stage)
	for _, block := range shader.GcnShader.Cfg.Blocks {
		fmt.Fprintf(&t.debugDumpLog, "  GCN Block %d: Successors=%v\n", block.Id, block.Successors)
		for _, instruction := range block.Instructions {
			fmt.Fprintf(&t.debugDumpLog, "    0x%04X: %s\n", instruction.DwordOffset, instruction.String())
		}
	}
	fmt.Fprintf(&t.debugDumpLog, "  SPIR-V Words: %08X\n", shader.Code)
}

// RecordBindPipelineDebug dumps a pipeline bind's targets and state.
func (t *GpuTranslator) RecordBindPipelineDebug(bind *gpu.LiverpoolBindPipeline) {
	if !t.IsDebugDumpEnabled() {
		return
	}
	t.LogDebug("--- BIND PIPELINE ---")
	for i, target := range bind.ColorTargets {
		if i == 0 || targetMaskEnabled(bind.RtTargetMask, i) {
			t.LogDebug("  Color Target %d: Addr=0x%016X, Size=%dx%d, Pitch=%d, Format=%d, NumType=%d, CompSwap=%d", i,
				target.Base.Address(), target.Width, target.Height, target.Pitch, target.Info.Format(), target.Info.NumberType(), target.Info.CompSwap())
			t.LogDebug("    Blend: Enable=%t, ROP3Disable=%t; ClearWords=0x%08X/0x%08X, FastClear=%t",
				target.BlendControl.Enable(), target.BlendControl.DisableRop3(), target.ClearWord0, target.ClearWord1, target.Info.FastClear())
		}
	}
	t.LogDebug("  Depth Target: Addr=0x%016X, Size=%dx%d, Format=%d, ZEnable=%t, ZWriteEnable=%t, ZFunc=%d (%s), ClearVal=0x%08X (%f), ClearEna=%t",
		bind.DbZWriteBase.Address(), bind.DbWidth, bind.DbHeight,
		bind.DbZInfo.Format(), bind.DbDepthControl.ZEnable(), bind.DbDepthControl.ZWriteEnable(),
		bind.DbDepthControl.Zfunc(), vkGcn.CompareOpName(bind.DbDepthControl.Zfunc()),
		bind.DbDepthClearValue, math.Float32frombits(bind.DbDepthClearValue),
		bind.DbRenderControl.DepthClearEnable())
	t.LogDebug("  Topology/PrimType: %d (%s)", bind.PrimType, vkGcn.PrimTypeName(bind.PrimType))
	t.LogDebug("  Color Control: Mode=%d, ROP3=0x%02X, ColorMask=0x%X",
		bind.RtColorControl.Mode(), bind.RtColorControl.Rop3(), bind.RtTargetMask)
	t.LogDebug("  Raster Control: 0x%08X, Depth Control: 0x%08X, Stencil Control: 0x%08X",
		uint32(bind.PaSuScModeCntl), uint32(bind.DbDepthControl), uint32(bind.DbStencilControl))
	t.LogDebug("  Stencil References: Front=0x%08X, Back=0x%08X, Clear=0x%02X",
		uint32(bind.DbStencilRefMask), uint32(bind.DbStencilRefMaskBf), bind.DbStencilClearValue)
}

// RecordDynamicStateDebug dumps a dynamic state bind's viewport and scissors.
func (t *GpuTranslator) RecordDynamicStateDebug(dyn *gpu.LiverpoolSetDynamicState) {
	if !t.IsDebugDumpEnabled() {
		return
	}
	t.LogDebug("--- SET DYNAMIC STATE ---")
	t.LogDebug("  Viewport Registers: Scale=(%f, %f, %f) Offset=(%f, %f, %f)",
		dyn.VpXScale, dyn.VpYScale, dyn.VpZScale,
		dyn.VpXOffset, dyn.VpYOffset, dyn.VpZOffset)
	t.LogDebug("  PaClVteCntl (0x%08X): XScaleEna=%t, XOffsetEna=%t, YScaleEna=%t, YOffsetEna=%t, ZScaleEna=%t, ZOffsetEna=%t",
		uint32(dyn.PaClVteCntl),
		dyn.PaClVteCntl.VpXScaleEnable(), dyn.PaClVteCntl.VpXOffsetEnable(),
		dyn.PaClVteCntl.VpYScaleEnable(), dyn.PaClVteCntl.VpYOffsetEnable(),
		dyn.PaClVteCntl.VpZScaleEnable(), dyn.PaClVteCntl.VpZOffsetEnable())
	t.LogDebug("  PaClClipCntl (0x%08X): ClipDisable=%t, DxClipSpaceDef=%t",
		uint32(dyn.ClipControl), dyn.ClipControl.ClipDisable(), dyn.ClipControl.DxClipSpaceDef())
	t.LogDebug("  Scissors: Screen=[%d,%d..%d,%d] Window=[%d,%d..%d,%d] Vp=[%d,%d..%d,%d] Generic=[%d,%d..%d,%d]",
		dyn.ScissorTl.TlX(), dyn.ScissorTl.TlY(), dyn.ScissorBr&0xFFFF, (dyn.ScissorBr>>16)&0xFFFF,
		dyn.WindowScissorTl&0x7FFF, (dyn.WindowScissorTl>>16)&0x7FFF, dyn.WindowScissorBr&0x7FFF, (dyn.WindowScissorBr>>16)&0x7FFF,
		dyn.VpScissorTl&0x7FFF, (dyn.VpScissorTl>>16)&0x7FFF, dyn.VpScissorBr&0x7FFF, (dyn.VpScissorBr>>16)&0x7FFF,
		dyn.GenericScissorTl&0x7FFF, (dyn.GenericScissorTl>>16)&0x7FFF, dyn.GenericScissorBr&0x7FFF, (dyn.GenericScissorBr>>16)&0x7FFF)
}

// RecordDrawDebug dumps a draw, its push constants and its shaders.
func (t *GpuTranslator) RecordDrawDebug(frame uint64, draw *gpu.LiverpoolDraw, pushVs spirvStructs.PushConstants) {
	if !t.IsDebugDumpEnabled() {
		return
	}
	t.LogDebug("--- DRAW CALL ---")
	t.LogDebug("  Indices: Count=%d, InstanceCount=%d, PrimType=%d (%s), Indexed=%t, IndexOffset=%d, VertexOffset=%d, IndexBase=0x%016X",
		draw.IndexCount, draw.InstanceCount, draw.PrimType, vkGcn.PrimTypeName(draw.PrimType), draw.IsIndexed, draw.IndexOffset, draw.VertexOffset, draw.IndexBase)
	t.LogDebug("  Shaders: VS=0x%016X, FS=0x%016X, GS=0x%016X",
		t.activeVertexShader.key.Address, t.activeFragmentShader.key.Address, t.activeGeometryShader.key.Address)
	t.LogDebug("  PushConstants: VpXScale=%f, VpXOffset=%f, VpYScale=%f, VpYOffset=%f, ClipControl=0x%08X (ClipDisable=%t)",
		pushVs.VpXScale, pushVs.VpXOffset, pushVs.VpYScale, pushVs.VpYOffset,
		pushVs.ClipControl, (pushVs.ClipControl&(1<<16)) != 0)
	if draw.DbRenderControl.DepthClearEnable() || draw.DbRenderControl.StencilClearEnable() {
		t.LogDebug("  Draw Clear: DepthClear=%t, StencilClear=%t, ClearVal=0x%08X (%f)",
			draw.DbRenderControl.DepthClearEnable(), draw.DbRenderControl.StencilClearEnable(),
			draw.DbDepthClearValue, math.Float32frombits(draw.DbDepthClearValue))
	}
	for _, bound := range []boundShader{t.activeVertexShader, t.activeFragmentShader, t.activeGeometryShader} {
		t.RecordShaderDebug(bound.key, bound.shader)
	}
}
