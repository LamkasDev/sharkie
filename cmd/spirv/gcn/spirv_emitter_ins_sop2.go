package gcn

import (
	"fmt"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
)

func EmitSOP2(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	idC0 := ctx.GetConstId(ConstIdUint0)

	switch details.Op {
	case gcnSpec.Sop2OpCselectB32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)
		scc := ctx.LoadRegisterPointer(b, gcnSpec.OpScc)

		isSccNonZero := b.EmitINotEqual(typeBool, scc, idC0)
		res := b.EmitSelect(typeUint, isSccNonZero, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)
	case gcnSpec.Sop2OpCselectB64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)
		scc := ctx.LoadRegisterPointer(b, gcnSpec.OpScc)

		isSccNonZero := b.EmitINotEqual(typeBool, scc, idC0)
		resLo := b.EmitSelect(typeUint, isSccNonZero, val0Lo, val1Lo)
		resHi := b.EmitSelect(typeUint, isSccNonZero, val0Hi, val1Hi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)
	case gcnSpec.Sop2OpLshlB32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// D.u = S0.u << S1.u[4:0]
		shift := b.EmitBitwiseAnd(typeUint, val1, ctx.GetConstId(ConstIdUint31))
		res := b.EmitShiftLeftLogical(typeUint, val0, shift)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero(b, ctx, res)
	case gcnSpec.Sop2OpAndB32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		res := b.EmitBitwiseAnd(typeUint, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero(b, ctx, res)
	case gcnSpec.Sop2OpAndB64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)

		resLo := b.EmitBitwiseAnd(typeUint, val0Lo, val1Lo)
		resHi := b.EmitBitwiseAnd(typeUint, val0Hi, val1Hi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero64(b, ctx, resLo, resHi)
	case gcnSpec.Sop2OpOrB64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)

		resLo := b.EmitBitwiseOr(typeUint, val0Lo, val1Lo)
		resHi := b.EmitBitwiseOr(typeUint, val0Hi, val1Hi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero64(b, ctx, resLo, resHi)
	case gcnSpec.Sop2OpOrn2B64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)
		not1Lo := b.EmitNot(typeUint, val1Lo)
		not1Hi := b.EmitNot(typeUint, val1Hi)

		resLo := b.EmitBitwiseOr(typeUint, val0Lo, not1Lo)
		resHi := b.EmitBitwiseOr(typeUint, val0Hi, not1Hi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero64(b, ctx, resLo, resHi)
	case gcnSpec.Sop2OpNorB64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)

		orLo := b.EmitBitwiseOr(typeUint, val0Lo, val1Lo)
		orHi := b.EmitBitwiseOr(typeUint, val0Hi, val1Hi)
		resLo := b.EmitNot(typeUint, orLo)
		resHi := b.EmitNot(typeUint, orHi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero64(b, ctx, resLo, resHi)
	case gcnSpec.Sop2OpAndn2B64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)

		not1Lo := b.EmitNot(typeUint, val1Lo)
		not1Hi := b.EmitNot(typeUint, val1Hi)

		resLo := b.EmitBitwiseAnd(typeUint, val0Lo, not1Lo)
		resHi := b.EmitBitwiseAnd(typeUint, val0Hi, not1Hi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero64(b, ctx, resLo, resHi)
	case gcnSpec.Sop2OpBfeU32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// offset = src1[6:0]
		// width = src1[22:16]
		offset := b.EmitBitwiseAnd(typeUint, val1, ctx.GetConstId(ConstIdUint7F))
		width := b.EmitBitwiseAnd(typeUint, b.EmitShiftRightLogical(typeUint, val1, ctx.GetConstId(ConstIdUint16)), ctx.GetConstId(ConstIdUint7F))

		// If (width == 0) dst = 0
		// Else if (width + offset <= 32) dst = bitfieldUExtract(src0, offset, width)
		// Else dst = src0 >> offset
		isWidthZero := b.EmitIEqual(typeBool, width, idC0)
		isShortExtract := b.EmitULessThan(typeBool, b.EmitIAdd(typeUint, width, offset), ctx.GetConstId(ConstIdUint33))

		// Short extract: bitfieldUExtract(src0, offset, width)
		resShort := b.EmitBitFieldUExtract(typeUint, val0, offset, width)

		// Long extract: src0 >> offset
		resLong := b.EmitShiftRightLogical(typeUint, val0, offset)

		res := b.EmitSelect(typeUint, isWidthZero, idC0, b.EmitSelect(typeUint, isShortExtract, resShort, resLong))
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero(b, ctx, res)
	case gcnSpec.Sop2OpMulI32:
		val0 := ctx.GetOperandIntValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandIntValue(b, details.Src1, instr.Literal)
		res := b.EmitIMul(typeUint, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)
	case gcnSpec.Sop2OpAddU32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// D.u = S0.u + S1.u
		res := b.EmitIAdd(typeUint, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = unsigned carry out
		// carry occurs if res < val0
		isCarry := b.EmitULessThan(typeBool, res, val0)
		sccVal := b.EmitSelect(typeUint, isCarry, b.EmitConstantUint(typeUint, 1), idC0)
		ctx.StoreRegisterPointer(b, gcnSpec.OpScc, sccVal)
	case gcnSpec.Sop2OpAddcU32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)
		sccIn := ctx.LoadRegisterPointer(b, gcnSpec.OpScc)

		// D.u = S0.u + S1.u + SCC
		sum1 := b.EmitIAdd(typeUint, val0, val1)
		res := b.EmitIAdd(typeUint, sum1, sccIn)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = unsigned carry out
		// carry occurs if sum1 < val0 OR res < sum1
		isCarry1 := b.EmitULessThan(typeBool, sum1, val0)
		isCarry2 := b.EmitULessThan(typeBool, res, sum1)
		isCarryOut := b.EmitLogicalOr(typeBool, isCarry1, isCarry2)

		sccVal := b.EmitSelect(typeUint, isCarryOut, b.EmitConstantUint(typeUint, 1), idC0)
		ctx.StoreRegisterPointer(b, gcnSpec.OpScc, sccVal)
	case gcnSpec.Sop2OpAddI32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// D.u = S0.i + S1.i
		res := b.EmitIAdd(typeUint, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = signed overflow
		// Overflow logic: ((~(val0 ^ val1)) & (val0 ^ res)) & 0x80000000 != 0
		xor01 := b.EmitBitwiseXor(typeUint, val0, val1)
		notXor01 := b.EmitNot(typeUint, xor01)
		xor0Res := b.EmitBitwiseXor(typeUint, val0, res)

		andMask := b.EmitBitwiseAnd(typeUint, notXor01, xor0Res)
		signBit := b.EmitConstantUint(typeUint, 0x80000000)
		overflowBits := b.EmitBitwiseAnd(typeUint, andMask, signBit)

		isOverflow := b.EmitINotEqual(typeBool, overflowBits, idC0)

		// Store 1 into SCC if overflowed, else 0.
		sccVal := b.EmitSelect(typeUint, isOverflow, b.EmitConstantUint(typeUint, 1), idC0)
		ctx.StoreRegisterPointer(b, gcnSpec.OpScc, sccVal)
	case gcnSpec.Sop2OpLshrB32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)
		shift := b.EmitBitwiseAnd(typeUint, val1, ctx.GetConstId(ConstIdUint31))
		res := b.EmitShiftRightLogical(typeUint, val0, shift)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero(b, ctx, res)
	case gcnSpec.Sop2OpSubI32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// D.u = S0.i - S1.i
		res := b.EmitISub(typeUint, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = signed overflow
		// Overflow logic: ((val0 ^ val1) & (val0 ^ res)) & 0x80000000 != 0
		xor01 := b.EmitBitwiseXor(typeUint, val0, val1)
		xor0Res := b.EmitBitwiseXor(typeUint, val0, res)

		andMask := b.EmitBitwiseAnd(typeUint, xor01, xor0Res)
		signBit := b.EmitConstantUint(typeUint, 0x80000000)
		overflowBits := b.EmitBitwiseAnd(typeUint, andMask, signBit)

		isOverflow := b.EmitINotEqual(typeBool, overflowBits, idC0)

		// Store 1 into SCC if overflowed, else 0.
		sccVal := b.EmitSelect(typeUint, isOverflow, b.EmitConstantUint(typeUint, 1), idC0)
		ctx.StoreRegisterPointer(b, gcnSpec.OpScc, sccVal)
	case gcnSpec.Sop2OpMinU32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// D.u = (S0.u < S1.u) ? S0.u : S1.u
		isLess := b.EmitULessThan(typeBool, val0, val1)
		res := b.EmitSelect(typeUint, isLess, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = 1 if S0 is min (S0 < S1).
		sccVal := b.EmitSelect(typeUint, isLess, b.EmitConstantUint(typeUint, 1), idC0)
		ctx.StoreRegisterPointer(b, gcnSpec.OpScc, sccVal)
	case gcnSpec.Sop2OpBfmB32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		size := b.EmitBitwiseAnd(typeUint, val0, ctx.GetConstId(ConstIdUint31))
		offset := b.EmitBitwiseAnd(typeUint, val1, ctx.GetConstId(ConstIdUint31))

		one := b.EmitConstantUint(typeUint, 1)
		pow := b.EmitShiftLeftLogical(typeUint, one, size)
		mask := b.EmitISub(typeUint, pow, one)

		res := b.EmitShiftLeftLogical(typeUint, mask, offset)

		ctx.StoreRegisterPointer(b, details.Dst, res)
	case gcnSpec.Sop2OpOrB32, gcnSpec.Sop2OpXorB32, gcnSpec.Sop2OpAndn2B32, gcnSpec.Sop2OpOrn2B32,
		gcnSpec.Sop2OpNandB32, gcnSpec.Sop2OpNorB32, gcnSpec.Sop2OpXnorB32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)
		res := emitScalarBitwise(b, typeUint, details.Op, val0, val1)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero(b, ctx, res)
	case gcnSpec.Sop2OpXorB64, gcnSpec.Sop2OpNandB64, gcnSpec.Sop2OpXnorB64:
		val0Lo, val0Hi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
		val1Lo, val1Hi := ctx.GetOperand64Value(b, details.Src1, instr.Literal)
		resLo := emitScalarBitwise(b, typeUint, details.Op, val0Lo, val1Lo)
		resHi := emitScalarBitwise(b, typeUint, details.Op, val0Hi, val1Hi)
		ctx.StoreRegisterPointer(b, details.Dst, resLo)
		ctx.StoreRegisterPointer(b, details.Dst+1, resHi)

		// SCC = 1 if result is non-zero.
		emitSccUpdateNonZero64(b, ctx, resLo, resHi)
	case gcnSpec.Sop2OpAshrI32:
		val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
		val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)

		// D.i = S0.i >> S1.u[4:0]
		shift := b.EmitBitwiseAnd(typeUint, val1, ctx.GetConstId(ConstIdUint31))
		res := b.EmitShiftRightArithmetic(typeUint, val0, shift)
		ctx.StoreRegisterPointer(b, details.Dst, res)
		emitSccUpdateNonZero(b, ctx, res)
	case gcnSpec.Sop2OpLshlB64, gcnSpec.Sop2OpLshrB64, gcnSpec.Sop2OpAshrI64:
		emitScalarShift64(b, instr, ctx, details)
	default:
		panic(fmt.Sprintf("unknown sop2 op %s", gcnSpec.Mnemotics[gcnSpec.EncSOP2][details.Op]))
	}
}

// emitScalarShift64 emits a 64-bit scalar shift of S0 by S1[5:0], setting
// SCC when the result is non-zero.
func emitScalarShift64(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.ScalarDetails) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeUint64 := ctx.GetId(BlockContextIdTypeUint64)
	valLo, valHi := ctx.GetOperand64Value(b, details.Src0, instr.Literal)
	value := ctx.Pack64(b, valLo, valHi)
	shift := b.EmitBitwiseAnd(typeUint, ctx.GetOperandUintValue(b, details.Src1, instr.Literal), b.EmitConstantUint(typeUint, 63))

	var res SpirvId
	switch details.Op {
	case gcnSpec.Sop2OpLshlB64:
		res = b.EmitShiftLeftLogical(typeUint64, value, shift)
	case gcnSpec.Sop2OpLshrB64:
		res = b.EmitShiftRightLogical(typeUint64, value, shift)
	default:
		res = b.EmitShiftRightArithmetic(typeUint64, value, shift)
	}
	resLo := b.EmitUConvert(typeUint, res)
	resHi := b.EmitUConvert(typeUint, b.EmitShiftRightLogical(typeUint64, res, ctx.GetConstId(ConstId64Uint32)))
	ctx.StoreRegisterPointer(b, details.Dst, resLo)
	ctx.StoreRegisterPointer(b, details.Dst+1, resHi)
	emitSccUpdateNonZero64(b, ctx, resLo, resHi)
}

// emitScalarBitwise emits one 32-bit half of a scalar bitwise SOP2 operation.
func emitScalarBitwise(b *SpvBuilder, typeUint SpirvId, op uint32, val0, val1 SpirvId) SpirvId {
	switch op {
	case gcnSpec.Sop2OpOrB32:
		return b.EmitBitwiseOr(typeUint, val0, val1)
	case gcnSpec.Sop2OpXorB32, gcnSpec.Sop2OpXorB64:
		return b.EmitBitwiseXor(typeUint, val0, val1)
	case gcnSpec.Sop2OpAndn2B32:
		return b.EmitBitwiseAnd(typeUint, val0, b.EmitNot(typeUint, val1))
	case gcnSpec.Sop2OpOrn2B32:
		return b.EmitBitwiseOr(typeUint, val0, b.EmitNot(typeUint, val1))
	case gcnSpec.Sop2OpNandB32, gcnSpec.Sop2OpNandB64:
		return b.EmitNot(typeUint, b.EmitBitwiseAnd(typeUint, val0, val1))
	case gcnSpec.Sop2OpNorB32:
		return b.EmitNot(typeUint, b.EmitBitwiseOr(typeUint, val0, val1))
	case gcnSpec.Sop2OpXnorB32, gcnSpec.Sop2OpXnorB64:
		return b.EmitNot(typeUint, b.EmitBitwiseXor(typeUint, val0, val1))
	default:
		panic(fmt.Sprintf("unknown scalar bitwise op %d", op))
	}
}
