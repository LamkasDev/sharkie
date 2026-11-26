package gcn

import (
	"fmt"
	"math/bits"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
	"github.com/LamkasDev/sharkie/cmd/spirv/structs"
)

func EmitEXP(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.ExpDetails)
	var comps [4]SpirvId
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	typeV4Float := ctx.GetId(BlockContextIdTypeV4Float)
	typeBool := ctx.GetId(BlockContextIdTypeBool)

	if details.Vm {
		// Get current EXEC mask.
		execLo, execHi := ctx.GetOperand64Value(b, gcnSpec.OpExecLo, 0)
		exec64 := ctx.Pack64(b, execLo, execHi)

		// Get the current thread's bit (bitMask = 1 << SubgroupLocalInvocationId).
		subgroupId := b.EmitLoad(ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
		subgroupId64 := b.EmitUConvert(ctx.GetId(BlockContextIdTypeUint64), subgroupId)
		subgroupMask := b.EmitShiftLeftLogical(ctx.GetId(BlockContextIdTypeUint64), ctx.GetConstId(ConstId64Uint1), subgroupId64)

		// Check if this thread is active (exec64 & bitMask != 0).
		masked := b.EmitBitwiseAnd(ctx.GetId(BlockContextIdTypeUint64), exec64, subgroupMask)
		isActive := b.EmitINotEqual(ctx.GetId(BlockContextIdTypeBool), masked, ctx.GetConstId(ConstId64Uint0))

		b.EmitStore(ctx.GetId(BlockContextIdIsValidPixel), isActive)
	}

	integer, signed := exportIntegerTarget(details, ctx)
	if details.Compr && integer {
		// Compressed integer exports pack 16-bit integers; carry each as raw bits.
		if details.En&0b0001 != 0 {
			comps[0], comps[1] = unpackInt16Pair(b, ctx, details.VSrcs[0], signed)
		}
		if details.En&0b0100 != 0 {
			comps[2], comps[3] = unpackInt16Pair(b, ctx, details.VSrcs[1], signed)
		}
	} else if details.Compr {
		// Compressed: 16-bit pairs in 2 VGPRs.
		// EN[0] enables VSRC0 (R,G), EN[2] enables VSRC1 (B,A).
		if details.En&0b0001 != 0 {
			val0 := ctx.GetOperandValue(b, details.VSrcs[0]+gcnSpec.OpVgpr0, 0)
			v01 := b.EmitExtInst(ctx.GetId(BlockContextIdTypeV2Float), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpUnpackHalf2x16, val0)
			comps[0] = b.EmitCompositeExtract(typeFloat, v01, 0)
			comps[1] = b.EmitCompositeExtract(typeFloat, v01, 1)
		}
		if details.En&0b0100 != 0 {
			val1 := ctx.GetOperandValue(b, details.VSrcs[1]+gcnSpec.OpVgpr0, 0)
			v23 := b.EmitExtInst(ctx.GetId(BlockContextIdTypeV2Float), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpUnpackHalf2x16, val1)
			comps[2] = b.EmitCompositeExtract(typeFloat, v23, 0)
			comps[3] = b.EmitCompositeExtract(typeFloat, v23, 1)
		}
	} else {
		// Uncompressed: 32-bit components in 4 VGPRs.
		for i := range comps {
			if details.En&(1<<i) != 0 {
				comps[i] = ctx.GetOperandFloatValue(b, details.VSrcs[i]+gcnSpec.OpVgpr0, 0)
			}
		}
	}

	// Determine output ID based on target.
	var outId SpirvId
	switch {
	case details.Target <= 7: // MRT 0..7
		outId = ctx.GetId(BlockContextIdColorOut0 + SpirvId(details.Target))
	case details.Target == 8: // Z
		outId = ctx.GetId(BlockContextIdFragDepthOut)
	case details.Target == 9: // Null
		return
	case details.Target == 12: // Position 0
		outId = ctx.GetId(BlockContextIdPosOut)
	case details.Target >= 13 && details.Target <= 15: // Position 1..3
		if ctx.Stage == gcn.GcnShaderStageVertex {
			emitVertexDistanceExport(b, details, comps, ctx)
		}
		return
	case details.Target >= 32 && details.Target <= 63: // Param 0..31
		outId = ctx.GetId(BlockContextIdParamOut0 + SpirvId(details.Target-32))
	default:
		panic(fmt.Sprintf("unknown export target %d", details.Target))
	}
	if outId == 0 {
		return // Not declared for this stage.
	}

	// Handle non-vec4 targets.
	idZeroF := ctx.GetConstId(ConstIdFloat0)
	idOneF := ctx.GetConstId(ConstIdFloat1)
	switch {
	case details.Target == 8:
		// Depth is a single float.
		if details.En&1 != 0 {
			b.EmitStore(outId, comps[0])
		}
		return
	}

	// Prepare vec4 components.
	for i := range comps {
		if comps[i] == 0 {
			if details.Target <= 7 && i == 3 && integer { // Integer MRT alpha
				comps[i] = b.EmitBitcast(typeFloat, ctx.GetConstId(ConstIdUint1))
			} else if details.Target <= 7 && i == 3 { // MRT alpha
				comps[i] = idOneF
			} else {
				comps[i] = idZeroF
			}
		} else if details.Target >= 12 && details.Target <= 15 { // Position 0..3
			isNaN := b.EmitFUnordNotEqual(typeBool, comps[i], comps[i])
			defaultValue := idZeroF
			if i == 3 {
				defaultValue = idOneF
			}
			comps[i] = b.EmitSelect(typeFloat, isNaN, defaultValue, comps[i])
		}
	}

	// Pre-process based on target.
	switch {
	case details.Target <= 7:
		control := ctx.LoadPushConstantValue(b, PushConstantVteControl)
		swap := ctx.TestMask(b, control, 1<<(structs.FragmentColorSwapShift+details.Target))
		red, blue := comps[0], comps[2]
		comps[0] = b.EmitSelect(typeFloat, swap, blue, red)
		comps[2] = b.EmitSelect(typeFloat, swap, red, blue)
		alphaToRed := ctx.TestMask(b, control, 1<<(structs.FragmentColorAlphaToRedShift+details.Target))
		comps[0] = b.EmitSelect(typeFloat, alphaToRed, comps[3], comps[0])
	case details.Target >= 12 && details.Target <= 15:
		// Adjust Z based on DX_CLIP_SPACE_DEF (bit 19). With [-W, W] clip
		// space the hardware writes depth Z/W * scale + offset, which can
		// leave the [0, 1] Vulkan viewport range, so the transform happens
		// here and the viewport stays [0, 1]; depth clamp then clamps the
		// result as the hardware does.
		clipControl := ctx.LoadPushConstantValue(b, PushConstantClipControl)
		dxClipSpaceDef := ctx.TestMask(b, clipControl, 1<<19)

		zGl := comps[2]
		zScale := ctx.LoadPushConstantValue(b, PushConstantVpZScale)
		zOffset := ctx.LoadPushConstantValue(b, PushConstantVpZOffset)
		zTransformed := b.EmitFAdd(typeFloat, b.EmitFMul(typeFloat, zGl, zScale), b.EmitFMul(typeFloat, comps[3], zOffset))
		comps[2] = b.EmitSelect(typeFloat, dxClipSpaceDef, zGl, zTransformed)

		// CLIP_DISABLE (bit 16): skip view-volume clipping.
		// wnd = pos * scale + offset; ndc = wnd / 8192 - 1
		clipDisable := ctx.TestMask(b, clipControl, 1<<16)
		xScale := ctx.LoadPushConstantValue(b, PushConstantVpXScale)
		xOffset := ctx.LoadPushConstantValue(b, PushConstantVpXOffset)
		yScale := ctx.LoadPushConstantValue(b, PushConstantVpYScale)
		yOffset := ctx.LoadPushConstantValue(b, PushConstantVpYOffset)
		halfWindow := b.EmitConstantFloat(typeFloat, 8192.0)
		wndX := b.EmitFAdd(typeFloat, b.EmitFMul(typeFloat, comps[0], xScale), xOffset)
		wndY := b.EmitFAdd(typeFloat, b.EmitFMul(typeFloat, comps[1], yScale), yOffset)
		ndcX := b.EmitFSub(typeFloat, b.EmitFDiv(typeFloat, wndX, halfWindow), idOneF)
		ndcY := b.EmitFSub(typeFloat, b.EmitFDiv(typeFloat, wndY, halfWindow), idOneF)
		comps[0] = b.EmitSelect(typeFloat, clipDisable, ndcX, comps[0])
		comps[1] = b.EmitSelect(typeFloat, clipDisable, ndcY, comps[1])
		if ctx.Stage == gcn.GcnShaderStageVertex {
			emitNearClipDistance(b, ctx, clipControl, dxClipSpaceDef, clipDisable, zGl, comps[3])
		}
	}

	// Store result; integer color buffers receive the raw export bits.
	if integer {
		storeIntegerColor(b, ctx, outId, comps, signed)

		return
	}
	vec := b.EmitCompositeConstruct(typeV4Float, comps[0], comps[1], comps[2], comps[3])
	b.EmitStore(outId, vec)
}

// exportIntegerTarget reports whether an export writes an integer MRT, and whether it is signed.
func exportIntegerTarget(details *gcnSpec.ExpDetails, ctx *SpirvBlockContext) (bool, bool) {
	if ctx.Stage != gcn.GcnShaderStageFragment || details.Target > 7 {
		return false, false
	}
	fragment := ctx.Context.(SpirvFragmentShaderContext)
	bit := uint8(1) << details.Target
	if fragment.ColorSintMask&bit != 0 {
		return true, true
	}

	return fragment.ColorUintMask&bit != 0, false
}

// unpackInt16Pair splits a compressed export VGPR into its low and high
// 16-bit integers, extended to 32 bits and returned as float-typed bits.
func unpackInt16Pair(b *SpvBuilder, ctx *SpirvBlockContext, vsrc uint32, signed bool) (SpirvId, SpirvId) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeInt := ctx.GetId(BlockContextIdTypeInt)
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	value := ctx.GetOperandUintValue(b, vsrc+gcnSpec.OpVgpr0, 0)
	sixteen := b.EmitConstantUint(typeUint, 16)
	if signed {
		// Shift each half to the top, then back down arithmetically.
		asInt := b.EmitBitcast(typeInt, value)
		low := b.EmitShiftRightArithmetic(typeInt, b.EmitShiftLeftLogical(typeInt, asInt, sixteen), sixteen)
		high := b.EmitShiftRightArithmetic(typeInt, asInt, sixteen)

		return b.EmitBitcast(typeFloat, low), b.EmitBitcast(typeFloat, high)
	}
	low := b.EmitBitwiseAnd(typeUint, value, b.EmitConstantUint(typeUint, 0xFFFF))
	high := b.EmitShiftRightLogical(typeUint, value, sixteen)

	return b.EmitBitcast(typeFloat, low), b.EmitBitcast(typeFloat, high)
}

// storeIntegerColor stores float-typed export bits into an integer color output.
func storeIntegerColor(b *SpvBuilder, ctx *SpirvBlockContext, outId SpirvId, comps [4]SpirvId, signed bool) {
	scalar, vector := ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeV4Uint)
	if signed {
		scalar, vector = ctx.GetId(BlockContextIdTypeInt), ctx.GetId(BlockContextIdTypeV4Int)
	}
	var raw [4]SpirvId
	for i, comp := range comps {
		raw[i] = b.EmitBitcast(scalar, comp)
	}
	b.EmitStore(outId, b.EmitCompositeConstruct(vector, raw[0], raw[1], raw[2], raw[3]))
}

// emitNearClipDistance stores the emulated near-plane clip distance: the
// hardware clips Z >= -W ([-W, W] clip space) or Z >= 0 (DX) unless
// ZCLIP_NEAR_DISABLE (bit 26) or CLIP_DISABLE is set.
func emitNearClipDistance(b *SpvBuilder, ctx *SpirvBlockContext, clipControl, dxClipSpaceDef, clipDisable, z, w SpirvId) {
	index, ok := ctx.Context.(SpirvVertexShaderContext).NearClipDistanceIndex()
	if !ok {
		return
	}
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	distance := b.EmitSelect(typeFloat, dxClipSpaceDef, z, b.EmitFAdd(typeFloat, z, w))
	disabled := b.EmitLogicalOr(typeBool, clipDisable, ctx.TestMask(b, clipControl, 1<<26))
	distance = b.EmitSelect(typeFloat, disabled, ctx.GetConstId(ConstIdFloat1), distance)

	ptr := b.EmitAccessChain(ctx.GetId(BlockContextIdPtrOutFloat), ctx.GetId(BlockContextIdClipDistanceOut), b.EmitConstantUint(ctx.GetId(BlockContextIdTypeUint), index))
	b.EmitStore(ptr, distance)
}

// POS1..3 carry enabled miscellaneous and clip/cull vectors in register order;
// they are separate outputs and must never overwrite the POS0 position.
func emitVertexDistanceExport(b *SpvBuilder, details *gcnSpec.ExpDetails, comps [4]SpirvId, ctx *SpirvBlockContext) {
	vertex := ctx.Context.(SpirvVertexShaderContext)
	target := uint32(13)
	for vector, enable := range []uint32{1 << 21, 1 << 22, 1 << 23} {
		if vertex.PositionExportControl&enable == 0 {
			continue
		}
		if target != details.Target {
			target++
			continue
		}
		if vector == 0 {
			return
		} // Miscellaneous outputs are not position.

		base := uint32((vector - 1) * 4)
		for component, value := range comps {
			if value == 0 {
				continue
			}
			bit := base + uint32(component)
			for _, output := range []struct {
				id   SpirvId
				mask uint8
			}{
				{BlockContextIdClipDistanceOut, vertex.ClipDistEnable},
				{BlockContextIdCullDistanceOut, vertex.CullDistEnable},
			} {
				if output.mask&(1<<bit) == 0 {
					continue
				}
				index := uint32(bits.OnesCount8(output.mask & uint8((1<<bit)-1)))
				ptr := b.EmitAccessChain(ctx.GetId(BlockContextIdPtrOutFloat), ctx.GetId(output.id), b.EmitConstantUint(ctx.GetId(BlockContextIdTypeUint), index))
				b.EmitStore(ptr, value)
			}
		}
		return
	}
}
