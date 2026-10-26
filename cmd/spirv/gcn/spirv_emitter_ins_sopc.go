package gcn

import (
	"fmt"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
)

func EmitSOPC(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	val0 := ctx.GetOperandUintValue(b, details.Src0, instr.Literal)
	val1 := ctx.GetOperandUintValue(b, details.Src1, instr.Literal)
	if details.Op <= gcnSpec.SopcOpCmpLeI32 {
		val0 = b.EmitBitcast(ctx.GetId(BlockContextIdTypeInt), val0)
		val1 = b.EmitBitcast(ctx.GetId(BlockContextIdTypeInt), val1)
	}
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	var condition SpirvId
	switch details.Op {
	case gcnSpec.SopcOpCmpEqI32, gcnSpec.SopcOpCmpEqU32:
		condition = b.EmitIEqual(typeBool, val0, val1)
	case gcnSpec.SopcOpCmpLgI32, gcnSpec.SopcOpCmpLgU32:
		condition = b.EmitINotEqual(typeBool, val0, val1)
	case gcnSpec.SopcOpCmpLtI32:
		condition = b.EmitSLessThan(typeBool, val0, val1)
	case gcnSpec.SopcOpCmpLeI32:
		condition = b.EmitSLessThanEqual(typeBool, val0, val1)
	case gcnSpec.SopcOpCmpGtI32:
		condition = b.EmitSLessThan(typeBool, val1, val0)
	case gcnSpec.SopcOpCmpGeI32:
		condition = b.EmitSLessThanEqual(typeBool, val1, val0)
	case gcnSpec.SopcOpCmpLtU32:
		condition = b.EmitULessThan(typeBool, val0, val1)
	case gcnSpec.SopcOpCmpLeU32:
		condition = b.EmitULessThanEqual(typeBool, val0, val1)
	case gcnSpec.SopcOpCmpGtU32:
		condition = b.EmitULessThan(typeBool, val1, val0)
	case gcnSpec.SopcOpCmpGeU32:
		condition = b.EmitULessThanEqual(typeBool, val1, val0)
	default:
		panic(fmt.Sprintf("unknown sopc op %s", gcnSpec.Mnemotics[gcnSpec.EncSOPC][details.Op]))
	}
	scc := b.EmitSelect(ctx.GetId(BlockContextIdTypeUint), condition, ctx.GetConstId(ConstIdUint1), ctx.GetConstId(ConstIdUint0))
	ctx.StoreRegisterPointer(b, gcnSpec.OpScc, scc)
}
