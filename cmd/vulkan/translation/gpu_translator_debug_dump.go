package translation

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	vk "github.com/goki/vulkan"
)

func (t *GpuTranslator) recordFailureProgress(bind *gpu.LiverpoolBindResources) {
	t.EndRenderPass()
	t.failureProgressLabels = append(t.failureProgressLabels, fmt.Sprintf("VS=0x%X FS=0x%X GS=0x%X CS=0x%X UserData=%d", bind.VertexShaderAddress, bind.FragmentShaderAddress, bind.GeometryShaderAddress, bind.ComputeShaderAddress, bind.UserDataHash))

	// This marker executes only after earlier draws/dispatches have finished.
	// Coherent host memory remains readable when waiting returns DEVICE_LOST.
	vk.CmdPipelineBarrier(t.commandBuffer.CommandBuffer, vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit), vk.PipelineStageFlags(vk.PipelineStageTransferBit), 0, 0, nil, 0, nil, 0, nil)
	vk.CmdFillBuffer(t.commandBuffer.CommandBuffer, t.failureProgressBuffer, 0, 4, uint32(len(t.failureProgressLabels)))
	vk.CmdPipelineBarrier(t.commandBuffer.CommandBuffer, vk.PipelineStageFlags(vk.PipelineStageTransferBit), vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit|vk.PipelineStageHostBit), 0, 1, []vk.MemoryBarrier{{
		SType: vk.StructureTypeMemoryBarrier, SrcAccessMask: vk.AccessFlags(vk.AccessTransferWriteBit), DstAccessMask: vk.AccessFlags(vk.AccessHostReadBit),
	}}, 0, nil, 0, nil)
}

// A failed submission may never reach video-out, so F9 cannot save its frame.
// Keep references only for the current batch and serialize once, after failure.
func (t *GpuTranslator) dumpFailedSubmission(err error) {
	if !t.failureDumpEnabled {
		return
	}
	t.EnableDebugDump(t.currentGuestFrame)
	t.LogDebug("SUBMISSION FAILED: %v", err)
	if len(t.failureProgressData) == 4 {
		progress := binary.LittleEndian.Uint32(t.failureProgressData)
		t.LogDebug("GPU PROGRESS: %d/%d resource bindings reached", progress, len(t.failureProgressLabels))
		for index, label := range t.failureProgressLabels {
			t.LogDebug("GPU marker %d: %s", index+1, label)
		}
	}
	addresses := make(map[uintptr]bool)
	for _, stream := range t.failureStreams {
		t.LogDebug("--- COMMAND STREAM %s ---", stream.Name)
		for _, command := range stream.Commands {
			t.LogDebug("Command: Type=%d Index=%d", command.Type, command.Index)
			switch command.Type {
			case gpu.LiverpoolCommandTypeBindResources:
				bind := &stream.BindResources[command.Index]
				t.LogDebug("Resources: %+v", bind.LiverpoolBindResourcesInternal)
				userData, _ := gpu.GetUserDataSnapshot(bind.UserDataHash)
				t.LogDebug("UserData snapshot %d: %08X", bind.UserDataHash, userData)
				for _, address := range []uintptr{bind.VertexShaderAddress, bind.FragmentShaderAddress, bind.GeometryShaderAddress, bind.ComputeShaderAddress, bind.HullShaderAddress, bind.EvalShaderAddress} {
					addresses[address] = true
				}
			case gpu.LiverpoolCommandTypeBindPipeline:
				t.RecordBindPipelineDebug(&stream.Pipelines[command.Index])
			case gpu.LiverpoolCommandTypeSetDynamicState:
				t.RecordDynamicStateDebug(&stream.DynamicStates[command.Index])
			case gpu.LiverpoolCommandTypeDraw:
				t.LogDebug("Draw: %+v", stream.Draws[command.Index])
			case gpu.LiverpoolCommandTypeDispatch:
				t.LogDebug("Dispatch: %+v", stream.Dispatches[command.Index])
			}
		}
	}
	t.shadersMutex.Lock()
	for key, shader := range t.shaders {
		if addresses[key.Address] {
			t.RecordShaderDebug(key, shader)
		}
	}
	t.shadersMutex.Unlock()
	report, frame := t.GetAndClearDebugDump()
	path := fmt.Sprintf("gpu_failure_frame_%d.txt", frame)
	if writeErr := os.WriteFile(path, []byte(report), 0600); writeErr != nil {
		logger.Printf("Failed saving GPU failure dump: %v\n", writeErr)
	} else {
		logger.Printf("Saved GPU failure dump to %s\n", path)
	}
}

func PrimTypeName(primType uint32) string {
	switch primType {
	case 1:
		return "POINTLIST"
	case 2:
		return "LINELIST"
	case 3:
		return "LINESTRIP"
	case 4:
		return "TRILIST"
	case 5:
		return "TRIFAN"
	case 6:
		return "TRISTRIP"
	case 9:
		return "PATCH"
	case 10:
		return "LINELIST_ADJ"
	case 11:
		return "LINESTRIP_ADJ"
	case 12:
		return "TRILIST_ADJ"
	case 13:
		return "TRISTRIP_ADJ"
	case 16:
		return "TRI_WITH_WFLAGS"
	case 17:
		return "RECTLIST"
	case 18:
		return "LINELOOP"
	case 19:
		return "QUADLIST"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", primType)
	}
}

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

func (t *GpuTranslator) LogDebug(format string, args ...any) {
	t.debugDumpMutex.Lock()
	defer t.debugDumpMutex.Unlock()
	if t.debugDumpEnabled {
		t.debugDumpLog.WriteString(fmt.Sprintf(format, args...))
		t.debugDumpLog.WriteByte('\n')
	}
}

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

func CompareOpName(op uint32) string {
	switch op {
	case 0:
		return "NEVER"
	case 1:
		return "LESS"
	case 2:
		return "EQUAL"
	case 3:
		return "LEQUAL"
	case 4:
		return "GREATER"
	case 5:
		return "NOTEQUAL"
	case 6:
		return "GEQUAL"
	case 7:
		return "ALWAYS"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", op)
	}
}

func (t *GpuTranslator) RecordBindPipelineDebug(bind *gpu.LiverpoolBindPipeline) {
	if !t.IsDebugDumpEnabled() {
		return
	}
	t.LogDebug("--- BIND PIPELINE ---")
	for i, target := range bind.ColorTargets {
		if i == 0 || uint32(bind.RtTargetMask)>>uint(i*4)&15 != 0 {
			t.LogDebug("  Color Target %d: Addr=0x%016X, Size=%dx%d, Pitch=%d, Format=%d, NumType=%d, CompSwap=%d", i,
				target.Base.Address(), target.Width, target.Height, target.Pitch, target.Info.Format(), target.Info.NumberType(), target.Info.CompSwap())
			t.LogDebug("    Blend: Enable=%t, ROP3Disable=%t; ClearWords=0x%08X/0x%08X, FastClear=%t",
				target.BlendControl.Enable(), target.BlendControl.DisableRop3(), target.ClearWord0, target.ClearWord1, target.Info.FastClear())
		}
	}
	t.LogDebug("  Depth Target: Addr=0x%016X, Size=%dx%d, Format=%d, ZEnable=%t, ZWriteEnable=%t, ZFunc=%d (%s), ClearVal=0x%08X (%f), ClearEna=%t",
		bind.DbZWriteBase.Address(), bind.DbWidth, bind.DbHeight,
		bind.DbZInfo.Format(), bind.DbDepthControl.ZEnable(), bind.DbDepthControl.ZWriteEnable(),
		bind.DbDepthControl.Zfunc(), CompareOpName(bind.DbDepthControl.Zfunc()),
		bind.DbDepthClearValue, math.Float32frombits(bind.DbDepthClearValue),
		bind.DbRenderControl.DepthClearEnable())
	t.LogDebug("  Topology/PrimType: %d (%s)", bind.PrimType, PrimTypeName(bind.PrimType))
	t.LogDebug("  Color Control: Mode=%d, ROP3=0x%02X, ColorMask=0x%X",
		bind.RtColorControl.Mode(), bind.RtColorControl.Rop3(), bind.RtTargetMask)
	t.LogDebug("  Raster Control: 0x%08X, Depth Control: 0x%08X, Stencil Control: 0x%08X",
		uint32(bind.PaSuScModeCntl), uint32(bind.DbDepthControl), uint32(bind.DbStencilControl))
	t.LogDebug("  Stencil References: Front=0x%08X, Back=0x%08X, Clear=0x%02X",
		uint32(bind.DbStencilRefMask), uint32(bind.DbStencilRefMaskBf), bind.DbStencilClearValue)
}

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

func (t *GpuTranslator) RecordDrawDebug(frame uint64, draw *gpu.LiverpoolDraw, pushVs spirvStructs.PushConstants) {
	if !t.IsDebugDumpEnabled() {
		return
	}
	t.LogDebug("--- DRAW CALL ---")
	t.LogDebug("  Indices: Count=%d, InstanceCount=%d, PrimType=%d (%s), Indexed=%t, IndexOffset=%d, VertexOffset=%d, IndexBase=0x%016X",
		draw.IndexCount, draw.InstanceCount, draw.PrimType, PrimTypeName(draw.PrimType), draw.IsIndexed, draw.IndexOffset, draw.VertexOffset, draw.IndexBase)
	t.LogDebug("  Shaders: VS=0x%016X, FS=0x%016X, GS=0x%016X",
		t.activeVertexShaderKey.Address, t.activeFragmentShaderKey.Address, t.activeGeometryShaderKey.Address)
	t.LogDebug("  PushConstants: VpXScale=%f, VpXOffset=%f, VpYScale=%f, VpYOffset=%f, ClipControl=0x%08X (ClipDisable=%t)",
		pushVs.VpXScale, pushVs.VpXOffset, pushVs.VpYScale, pushVs.VpYOffset,
		pushVs.ClipControl, (pushVs.ClipControl&(1<<16)) != 0)
	if draw.DbRenderControl.DepthClearEnable() || draw.DbRenderControl.StencilClearEnable() {
		t.LogDebug("  Draw Clear: DepthClear=%t, StencilClear=%t, ClearVal=0x%08X (%f)",
			draw.DbRenderControl.DepthClearEnable(), draw.DbRenderControl.StencilClearEnable(),
			draw.DbDepthClearValue, math.Float32frombits(draw.DbDepthClearValue))
	}
	t.RecordShaderDebug(t.activeVertexShaderKey, t.activeVertexShader)
	t.RecordShaderDebug(t.activeFragmentShaderKey, t.activeFragmentShader)
	t.RecordShaderDebug(t.activeGeometryShaderKey, t.activeGeometryShader)
}
