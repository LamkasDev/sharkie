package gcn

import (
	"fmt"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
)

func EmitSOPK(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	switch details.Op {
	case gcnSpec.SopkOpMovkI32:
		// D.i = signext(SIMM16)
		typeUint := ctx.GetId(BlockContextIdTypeUint)

		simm16 := uint32(int32(int16(instr.Literal)))
		val := b.EmitConstantUint(typeUint, simm16)
		ctx.StoreRegisterPointer(b, details.Dst, val)
	case gcnSpec.SopkOpAddkI32:
		// D.i = D.i + signext(SIMM16). SCC = signed overflow.
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		idC31 := ctx.GetConstId(ConstIdUint31)

		simm16 := uint32(int32(int16(instr.Literal)))
		val := b.EmitConstantUint(typeUint, simm16)
		dst := ctx.GetOperandUintValue(b, details.Dst, 0)
		res := b.EmitIAdd(typeUint, dst, val)
		ctx.StoreRegisterPointer(b, details.Dst, res)

		// Calculate signed overflow - MSB of ((A ^ Result) & (B ^ Result)).
		dstXorRes := b.EmitBitwiseXor(typeUint, dst, res)
		valXorRes := b.EmitBitwiseXor(typeUint, val, res)
		overflowMask := b.EmitBitwiseAnd(typeUint, dstXorRes, valXorRes)
		overflowBit := b.EmitShiftRightLogical(typeUint, overflowMask, idC31)

		emitSccUpdateNonZero(b, ctx, overflowBit)
	case gcnSpec.SopkOpCmovkI32:
		// if (SCC) D.i = signext(SIMM16).
		typeUint := ctx.GetId(BlockContextIdTypeUint)
		typeBool := ctx.GetId(BlockContextIdTypeBool)

		simm16 := b.EmitConstantUint(typeUint, uint32(int32(int16(instr.Literal))))
		scc := ctx.LoadRegisterPointer(b, gcnSpec.OpScc)
		isSet := b.EmitINotEqual(typeBool, scc, ctx.GetConstId(ConstIdUint0))
		dst := ctx.GetOperandUintValue(b, details.Dst, 0)
		ctx.StoreRegisterPointer(b, details.Dst, b.EmitSelect(typeUint, isSet, simm16, dst))
	case gcnSpec.SopkOpMulkI32:
		// D.i = D.i * signext(SIMM16).
		typeUint := ctx.GetId(BlockContextIdTypeUint)

		simm16 := b.EmitConstantUint(typeUint, uint32(int32(int16(instr.Literal))))
		dst := ctx.GetOperandUintValue(b, details.Dst, 0)
		ctx.StoreRegisterPointer(b, details.Dst, b.EmitIMul(typeUint, dst, simm16))
	case gcnSpec.SopkOpCmpkEqI32, gcnSpec.SopkOpCmpkLgI32, gcnSpec.SopkOpCmpkGtI32,
		gcnSpec.SopkOpCmpkGeI32, gcnSpec.SopkOpCmpkLtI32, gcnSpec.SopkOpCmpkLeI32,
		gcnSpec.SopkOpCmpkEqU32, gcnSpec.SopkOpCmpkLgU32, gcnSpec.SopkOpCmpkGtU32,
		gcnSpec.SopkOpCmpkGeU32, gcnSpec.SopkOpCmpkLtU32, gcnSpec.SopkOpCmpkLeU32:
		emitSopkCompare(b, instr, ctx, details)
	default:
		panic(fmt.Sprintf("unknown sopk op %s", gcnSpec.Mnemotics[gcnSpec.EncSOPK][details.Op]))
	}
}

// emitSopkCompare sets SCC from comparing SDST with SIMM16, which signed
// compares sign-extend and unsigned compares zero-extend.
func emitSopkCompare(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.ScalarDetails) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	signed := details.Op <= gcnSpec.SopkOpCmpkLeI32
	simm16 := uint32(uint16(instr.Literal))
	if signed {
		simm16 = uint32(int32(int16(instr.Literal)))
	}
	val0 := ctx.GetOperandUintValue(b, details.Dst, 0)
	val1 := b.EmitConstantUint(typeUint, simm16)

	// Map each op to its relation; unsigned ops mirror the signed ones.
	var condition SpirvId
	switch details.Op {
	case gcnSpec.SopkOpCmpkEqI32, gcnSpec.SopkOpCmpkEqU32:
		condition = b.EmitIEqual(typeBool, val0, val1)
	case gcnSpec.SopkOpCmpkLgI32, gcnSpec.SopkOpCmpkLgU32:
		condition = b.EmitINotEqual(typeBool, val0, val1)
	case gcnSpec.SopkOpCmpkGtI32:
		condition = b.EmitSLessThan(typeBool, val1, val0)
	case gcnSpec.SopkOpCmpkGeI32:
		condition = b.EmitSLessThanEqual(typeBool, val1, val0)
	case gcnSpec.SopkOpCmpkLtI32:
		condition = b.EmitSLessThan(typeBool, val0, val1)
	case gcnSpec.SopkOpCmpkLeI32:
		condition = b.EmitSLessThanEqual(typeBool, val0, val1)
	case gcnSpec.SopkOpCmpkGtU32:
		condition = b.EmitULessThan(typeBool, val1, val0)
	case gcnSpec.SopkOpCmpkGeU32:
		condition = b.EmitULessThanEqual(typeBool, val1, val0)
	case gcnSpec.SopkOpCmpkLtU32:
		condition = b.EmitULessThan(typeBool, val0, val1)
	case gcnSpec.SopkOpCmpkLeU32:
		condition = b.EmitULessThanEqual(typeBool, val0, val1)
	}
	scc := b.EmitSelect(typeUint, condition, ctx.GetConstId(ConstIdUint1), ctx.GetConstId(ConstIdUint0))
	ctx.StoreRegisterPointer(b, gcnSpec.OpScc, scc)
}
