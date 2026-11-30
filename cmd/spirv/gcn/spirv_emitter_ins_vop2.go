package gcn

import (
	"fmt"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

func EmitVOP2(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.VectorDetails)
	switch details.Op {
	case gcnSpec.Vop2OpReadlaneB32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		value := ctx.GetOperandValue(b, details.Src0, instr.Literal)
		lane := ctx.GetOperandValue(b, details.Src1, 0)
		lane = b.EmitBitwiseAnd(typeUint, lane, b.EmitConstantUint(typeUint, 63))
		scope := b.EmitConstantUint(typeUint, spec.SpvScopeSubgroup)
		result := b.EmitGroupNonUniformShuffle(typeUint, scope, value, lane)

		// READLANE's destination is scalar (ignores EXEC).
		ctx.StoreRegisterPointer(b, details.Vdst, result)
	case gcnSpec.Vop2OpWritelaneB32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		value := ctx.GetOperandValue(b, details.Src0, instr.Literal)
		lane := ctx.GetOperandValue(b, details.Src1, 0)
		lane = b.EmitBitwiseAnd(typeUint, lane, b.EmitConstantUint(typeUint, 63))
		threadId := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
		selected := b.EmitIEqual(ctx.GetId(BlockContextIdTypeBool), threadId, lane)
		dst := details.Vdst + gcnSpec.OpVgpr0
		oldValue := ctx.LoadRegisterPointer(b, dst)
		result := b.EmitSelect(typeUint, selected, value, oldValue)

		// V_WRITELANE updates the selected lane (ignores EXEC).
		ctx.StoreRegisterPointer(b, dst, result)
	case gcnSpec.Vop2OpAddF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resF := b.EmitFAdd(ctx.GetId(BlockContextIdTypeFloat), val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpAddI32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)

		resStruct := b.EmitIAddCarry(ctx.GetId(BlockContextIdTypeStructUintUint), val0, val1)
		resSum := b.EmitCompositeExtract(ctx.GetId(BlockContextIdTypeUint), resStruct, 0)
		resCarry := b.EmitCompositeExtract(ctx.GetId(BlockContextIdTypeUint), resStruct, 1)

		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resSum, false)
		cond := b.EmitINotEqual(ctx.GetId(BlockContextIdTypeBool), resCarry, ctx.GetConstId(ConstIdUint0))
		emitComparisonResultUpdate(b, ctx, cond, details.Sdst)
	case gcnSpec.Vop2OpAddcU32:
		typeUint, typeUint64 := ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeUint64)
		x := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		y := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)
		maskOperand := uint32(gcnSpec.OpVccLo)
		if instr.Encoding == gcnSpec.EncVOP3 {
			maskOperand = details.Src2
		}
		maskLo, maskHi := ctx.GetOperand64Value(b, maskOperand, 0)
		lane := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
		carryIn := emitLaneCarry(b, typeUint, typeUint64, ctx.Pack64(b, maskLo, maskHi), lane)
		result, carryOut := emitAddcU32(b, typeUint, typeUint64, ctx.GetId(BlockContextIdTypeBool), x, y, carryIn)
		ctx.StoreRegisterPointerMasked(b, details.Vdst+gcnSpec.OpVgpr0, result)
		emitComparisonResultUpdate(b, ctx, carryOut, details.Sdst)
	case gcnSpec.Vop2OpSubI32, gcnSpec.Vop2OpSubrevI32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		if details.Op == gcnSpec.Vop2OpSubrevI32 {
			val0, val1 = val1, val0
		}

		resStruct := b.EmitISubBorrow(ctx.GetId(BlockContextIdTypeStructUintUint), val0, val1)
		resDiff := b.EmitCompositeExtract(ctx.GetId(BlockContextIdTypeUint), resStruct, 0)
		resBorrow := b.EmitCompositeExtract(ctx.GetId(BlockContextIdTypeUint), resStruct, 1)

		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resDiff, false)
		// AMD GCN V_SUB_I32 (carry-out is 1 if NO borrow). OpISubBorrow sets borrow to 1 if there IS a borrow.
		cond := b.EmitIEqual(ctx.GetId(BlockContextIdTypeBool), resBorrow, ctx.GetConstId(ConstIdUint0))
		emitComparisonResultUpdate(b, ctx, cond, details.Sdst)
	case gcnSpec.Vop2OpSubF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resF := b.EmitFSub(ctx.GetId(BlockContextIdTypeFloat), val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpSubrevF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resF := b.EmitFSub(ctx.GetId(BlockContextIdTypeFloat), val1, val0)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMulF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resF := b.EmitFMul(ctx.GetId(BlockContextIdTypeFloat), val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMacLegacyF32:
		typeFloat := ctx.GetId(BlockContextIdTypeFloat)
		typeBool := ctx.GetId(BlockContextIdTypeBool)
		idZeroF := ctx.GetConstId(ConstIdFloat0)

		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		valD := b.EmitBitcast(typeFloat, ctx.LoadRegisterPointer(b, details.Vdst+gcnSpec.OpVgpr0))

		isZero0 := b.EmitFOrdEqual(typeBool, val0, idZeroF)
		isZero1 := b.EmitFOrdEqual(typeBool, val1, idZeroF)
		anyZero := b.EmitLogicalOr(typeBool, isZero0, isZero1)

		mulF := b.EmitFMul(typeFloat, val0, val1)
		resMul := b.EmitSelect(typeFloat, anyZero, idZeroF, mulF)
		resF := b.EmitFAdd(typeFloat, resMul, valD)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMulLegacyF32:
		typeFloat := ctx.GetId(BlockContextIdTypeFloat)
		typeBool := ctx.GetId(BlockContextIdTypeBool)
		idZeroF := ctx.GetConstId(ConstIdFloat0)

		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)

		isZero0 := b.EmitFOrdEqual(typeBool, val0, idZeroF)
		isZero1 := b.EmitFOrdEqual(typeBool, val1, idZeroF)
		anyZero := b.EmitLogicalOr(typeBool, isZero0, isZero1)

		mulF := b.EmitFMul(typeFloat, val0, val1)
		resF := b.EmitSelect(typeFloat, anyZero, idZeroF, mulF)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMinF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resF := b.EmitExtInst(ctx.GetId(BlockContextIdTypeFloat), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpFMin, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMaxF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resF := b.EmitExtInst(ctx.GetId(BlockContextIdTypeFloat), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpFMax, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMinLegacyF32, gcnSpec.Vop2OpMaxLegacyF32:
		// DX9 rules: an ordered compare picks S0, so a NaN operand yields S1.
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		typeBool := ctx.GetId(BlockContextIdTypeBool)
		pickSrc0 := b.EmitFOrdLessThan(typeBool, val0, val1)
		if details.Op == gcnSpec.Vop2OpMaxLegacyF32 {
			pickSrc0 = b.EmitFOrdGreaterThan(typeBool, val0, val1)
		}
		resF := b.EmitSelect(ctx.GetId(BlockContextIdTypeFloat), pickSrc0, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMacF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		valD := b.EmitBitcast(ctx.GetId(BlockContextIdTypeFloat), ctx.LoadRegisterPointer(b, details.Vdst+gcnSpec.OpVgpr0))
		resF := b.EmitExtInst(ctx.GetId(BlockContextIdTypeFloat), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpFma, val0, val1, valD)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpCvtPkrtzF16F32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		vec := b.EmitCompositeConstruct(ctx.GetId(BlockContextIdTypeV2Float), val0, val1)
		resU := b.EmitExtInst(ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpPackHalf2x16, vec)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpCvtPknormI16F32, gcnSpec.Vop2OpCvtPknormU16F32:
		emitVOP2PackNorm(b, instr, ctx, details)
	case gcnSpec.Vop2OpCvtPkU16U32, gcnSpec.Vop2OpCvtPkI16I32:
		emitVOP2PackInt16(b, instr, ctx, details)
	case gcnSpec.Vop2OpLshlB32, gcnSpec.Vop2OpLshlrevB32, gcnSpec.Vop2OpLshrB32, gcnSpec.Vop2OpLshrrevB32,
		gcnSpec.Vop2OpAshrI32, gcnSpec.Vop2OpAshrrevI32:
		emitVOP2Shift(b, instr, ctx, details)
	case gcnSpec.Vop2OpBfmB32:
		// D = ((1 << S0[4:0]) - 1) << S1[4:0].
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		width := b.EmitBitwiseAnd(typeUint, val0, ctx.GetConstId(ConstIdUint31))
		offset := b.EmitBitwiseAnd(typeUint, val1, ctx.GetConstId(ConstIdUint31))
		mask := b.EmitISub(typeUint, b.EmitShiftLeftLogical(typeUint, ctx.GetConstId(ConstIdUint1), width), ctx.GetConstId(ConstIdUint1))
		resU := b.EmitShiftLeftLogical(typeUint, mask, offset)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpBcntU32B32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)

		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		cnt := b.EmitBitCount(typeUint, val0)
		resU := b.EmitIAdd(typeUint, cnt, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpMbcntLoU32B32, gcnSpec.Vop2OpMbcntHiU32B32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		mask := ctx.GetOperandValue(b, details.Src0, instr.Literal)
		accumulator := ctx.GetOperandValue(b, details.Src1, 0)
		lane := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
		result := emitMaskedBitCount(b, typeUint, ctx.GetId(BlockContextIdTypeUint64), mask, accumulator, lane,
			details.Op == gcnSpec.Vop2OpMbcntHiU32B32)
		ctx.StoreRegisterPointerMasked(b, details.Vdst+gcnSpec.OpVgpr0, result)
	case gcnSpec.Vop2OpMinU32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resU := b.EmitExtInst(ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpUMin, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpMaxU32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resU := b.EmitExtInst(ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpUMax, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpMinI32, gcnSpec.Vop2OpMaxI32:
		typeInt := ctx.GetId(BlockContextIdTypeInt)
		val0 := b.EmitBitcast(typeInt, GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0))
		val1 := b.EmitBitcast(typeInt, GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1))
		op := spec.SpvGlslOpSMin
		if details.Op == gcnSpec.Vop2OpMaxI32 {
			op = spec.SpvGlslOpSMax
		}
		resI := b.EmitExtInst(typeInt, ctx.GetId(BlockContextIdTypeGlsl), op, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, b.EmitBitcast(ctx.GetId(BlockContextIdTypeUint), resI), false)
	case gcnSpec.Vop2OpAndB32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resU := b.EmitBitwiseAnd(ctx.GetId(BlockContextIdTypeUint), val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpCndmaskB32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		typeBool := ctx.GetId(BlockContextIdTypeBool)
		idZeroU := ctx.GetConstId(ConstIdUint0)
		idOneU := ctx.GetConstId(ConstIdUint1)

		// D.u = VCC[i] ? S1.u : S0.u (i = threadID in wave); VOP3: specify VCC as a scalar GPR in S2.
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		var maskVal SpirvId
		if instr.Encoding == gcnSpec.EncVOP3 {
			maskVal = ctx.GetOperandValue(b, details.Src2, 0)
		} else {
			maskVal = ctx.GetOperandValue(b, gcnSpec.OpVccLo, 0)
		}

		// Get mask bit based on thread ID.
		threadId := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
		shiftedMask := b.EmitShiftRightLogical(typeUint, maskVal, threadId)
		bitVal := b.EmitBitwiseAnd(typeUint, shiftedMask, idOneU)

		// D.u = mask[i] ? S1.u : S0.u.
		cond := b.EmitINotEqual(typeBool, bitVal, idZeroU)
		resU := b.EmitSelect(typeUint, cond, val1, val0)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpMadmkF32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		typeFloat := ctx.GetId(BlockContextIdTypeFloat)

		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, instr.Literal, 1)
		valK := b.EmitBitcast(typeFloat, b.EmitConstantUint(typeUint, instr.Literal))

		// D.f = S0.f * K + S1.f
		resF := b.EmitExtInst(typeFloat, ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpFma, val0, valK, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMadakF32:
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		typeFloat := ctx.GetId(BlockContextIdTypeFloat)

		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, instr.Literal, 1)
		valK := b.EmitBitcast(typeFloat, b.EmitConstantUint(typeUint, instr.Literal))

		// D.f = S0.f * S1.f + K
		resF := b.EmitExtInst(typeFloat, ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpFma, val0, val1, valK)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resF, true)
	case gcnSpec.Vop2OpMulI32I24:
		typeInt := ctx.GetId(BlockContextIdTypeInt)
		typeUint := ctx.GetId(BlockContextIdTypeUint)

		val0 := GetOperandIntValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandIntValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)

		// Set up offset (0) and count (24) for the 24-bit bitfield extraction.
		offset := b.EmitConstantUint(typeUint, 0)
		count := b.EmitConstantUint(typeUint, 24)

		// Extract the lower 24 bits and sign-extend them to 32 bits.
		val0Ext := b.EmitBitFieldSExtract(typeInt, val0, offset, count)
		val1Ext := b.EmitBitFieldSExtract(typeInt, val1, offset, count)

		// Result = S0.i[23:0] * S1.i[23:0]
		res := b.EmitIMul(typeInt, val0Ext, val1Ext)

		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, res, false)
	case gcnSpec.Vop2OpMulU32U24, gcnSpec.Vop2OpMulHiU32U24, gcnSpec.Vop2OpMulHiI32I24:
		emitVOP2Mul24(b, instr, ctx, details)
	case gcnSpec.Vop2OpOrB32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resU := b.EmitBitwiseOr(ctx.GetId(BlockContextIdTypeUint), val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpXorB32:
		val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
		resU := b.EmitBitwiseXor(ctx.GetId(BlockContextIdTypeUint), val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
	case gcnSpec.Vop2OpLdexpF32:
		val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
		val1 := GetOperandIntValueModified(b, ctx, details.Abs, details.Neg, details.Src1, instr.Literal, 1)

		res := b.EmitExtInst(ctx.GetId(BlockContextIdTypeFloat), ctx.GetId(BlockContextIdTypeGlsl), spec.SpvGlslOpLdexp, val0, val1)
		StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, res, true)
	default:
		panic(fmt.Sprintf("unknown vop2 op %s", gcnSpec.Mnemotics[gcnSpec.EncVOP2][details.Op]))
	}
}

// emitVOP2PackNorm packs two floats as 16-bit snorm/unorm with S0 in the low half.
func emitVOP2PackNorm(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.VectorDetails) {
	val0 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
	val1 := GetOperandFloatValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
	vec := b.EmitCompositeConstruct(ctx.GetId(BlockContextIdTypeV2Float), val0, val1)
	op := spec.SpvGlslOpPackUnorm2x16
	if details.Op == gcnSpec.Vop2OpCvtPknormI16F32 {
		op = spec.SpvGlslOpPackSnorm2x16
	}
	resU := b.EmitExtInst(ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeGlsl), op, vec)
	StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
}

// emitVOP2PackInt16 saturates two 32-bit integers to 16 bits and packs them with S0 in the low half.
func emitVOP2PackInt16(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.VectorDetails) {
	typeUint, typeInt := ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdTypeInt)
	glsl := ctx.GetId(BlockContextIdTypeGlsl)
	val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
	val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
	saturate := func(value SpirvId) SpirvId {
		if details.Op == gcnSpec.Vop2OpCvtPkU16U32 {
			return b.EmitExtInst(typeUint, glsl, spec.SpvGlslOpUMin, value, b.EmitConstantUint(typeUint, 0xFFFF))
		}
		low := b.EmitBitcast(typeInt, b.EmitConstantUint(typeUint, 0xFFFF8000))
		high := b.EmitBitcast(typeInt, b.EmitConstantUint(typeUint, 0x7FFF))
		clamped := b.EmitExtInst(typeInt, glsl, spec.SpvGlslOpSClamp, b.EmitBitcast(typeInt, value), low, high)

		return b.EmitBitwiseAnd(typeUint, b.EmitBitcast(typeUint, clamped), b.EmitConstantUint(typeUint, 0xFFFF))
	}

	// D = {sat16(S1), sat16(S0)}.
	high := b.EmitShiftLeftLogical(typeUint, saturate(val1), b.EmitConstantUint(typeUint, 16))
	resU := b.EmitBitwiseOr(typeUint, saturate(val0), high)
	StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, resU, false)
}

func emitLaneCarry(b *SpvBuilder, typeUint, typeUint64, mask, lane SpirvId) SpirvId {
	shifted := b.EmitShiftRightLogical(typeUint64, mask, b.EmitUConvert(typeUint64, lane))
	return b.EmitUConvert(typeUint, b.EmitBitwiseAnd(typeUint64, shifted, b.EmitConstantUint64(typeUint64, 1)))
}

func emitAddcU32(b *SpvBuilder, typeUint, typeUint64, typeBool, x, y, carryIn SpirvId) (SpirvId, SpirvId) {
	sum := b.EmitIAdd(typeUint64, b.EmitUConvert(typeUint64, x), b.EmitUConvert(typeUint64, y))
	sum = b.EmitIAdd(typeUint64, sum, b.EmitUConvert(typeUint64, carryIn))
	carryOut := b.EmitUGreaterThan(typeBool, sum, b.EmitConstantUint64(typeUint64, 0xffffffff))

	return b.EmitUConvert(typeUint, sum), carryOut
}

// MBCNT counts source-mask bits below the current lane in the selected half of a 64-lane wave.
func emitMaskedBitCount(b *SpvBuilder, typeUint, typeUint64, mask, accumulator, lane SpirvId, high bool) SpirvId {
	one := b.EmitConstantUint64(typeUint64, 1)
	belowLane := b.EmitISub(typeUint64, b.EmitShiftLeftLogical(typeUint64, one, lane), one)
	if high {
		belowLane = b.EmitShiftRightLogical(typeUint64, belowLane, b.EmitConstantUint(typeUint, 32))
	}
	selectedHalf := b.EmitUConvert(typeUint, belowLane)
	count := b.EmitBitCount(typeUint, b.EmitBitwiseAnd(typeUint, mask, selectedHalf))

	return b.EmitIAdd(typeUint, count, accumulator)
}

// emitVOP2Mul24 emits the 24-bit multiplies: the low word of the unsigned
// product, or bits 63:32 of the unsigned or signed 48-bit product.
func emitVOP2Mul24(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.VectorDetails) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeInt := ctx.GetId(BlockContextIdTypeInt)
	typeStruct := ctx.GetId(BlockContextIdTypeStructUintUint)
	val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
	val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
	offset := b.EmitConstantUint(typeUint, 0)
	count := b.EmitConstantUint(typeUint, 24)

	var res SpirvId
	switch details.Op {
	case gcnSpec.Vop2OpMulU32U24:
		res = b.EmitIMul(typeUint, b.EmitBitFieldUExtract(typeUint, val0, offset, count), b.EmitBitFieldUExtract(typeUint, val1, offset, count))
	case gcnSpec.Vop2OpMulHiU32U24:
		product := b.EmitUMulExtended(typeStruct, b.EmitBitFieldUExtract(typeUint, val0, offset, count), b.EmitBitFieldUExtract(typeUint, val1, offset, count))
		res = b.EmitCompositeExtract(typeUint, product, 1)
	default:
		// The signed form multiplies sign-extended operands; its struct
		// members share the unsigned word type, as SPIR-V allows.
		ext0 := b.EmitBitcast(typeUint, b.EmitBitFieldSExtract(typeInt, b.EmitBitcast(typeInt, val0), offset, count))
		ext1 := b.EmitBitcast(typeUint, b.EmitBitFieldSExtract(typeInt, b.EmitBitcast(typeInt, val1), offset, count))
		product := b.EmitSMulExtended(typeStruct, ext0, ext1)
		res = b.EmitCompositeExtract(typeUint, product, 1)
	}
	StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, res, false)
}

// emitVOP2Shift emits the 32-bit shifts. The plain forms shift S0 by S1[4:0]
// and the rev forms shift S1 by S0[4:0].
func emitVOP2Shift(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.VectorDetails) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	val0 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src0, instr.Literal, 0)
	val1 := GetOperandUintValueModified(b, ctx, details.Abs, details.Neg, details.Src1, 0, 1)
	value, amount := val0, val1
	switch details.Op {
	case gcnSpec.Vop2OpLshlrevB32, gcnSpec.Vop2OpLshrrevB32, gcnSpec.Vop2OpAshrrevI32:
		value, amount = val1, val0
	}
	shift := b.EmitBitwiseAnd(typeUint, amount, ctx.GetConstId(ConstIdUint31))

	var res SpirvId
	switch details.Op {
	case gcnSpec.Vop2OpLshlB32, gcnSpec.Vop2OpLshlrevB32:
		res = b.EmitShiftLeftLogical(typeUint, value, shift)
	case gcnSpec.Vop2OpLshrB32, gcnSpec.Vop2OpLshrrevB32:
		res = b.EmitShiftRightLogical(typeUint, value, shift)
	default:
		typeInt := ctx.GetId(BlockContextIdTypeInt)
		res = b.EmitShiftRightArithmetic(typeInt, b.EmitBitcast(typeInt, value), shift)
	}
	StoreRegisterPointerMaskedModified(b, ctx, details.Clamp, details.OMod, details.Vdst+gcnSpec.OpVgpr0, res, false)
}
