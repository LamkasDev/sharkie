package gcn

import (
	"fmt"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

func EmitSMRD(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.SmrdDetails)
	count := SmrdLoadDwordCount(details.Op)
	switch {
	case details.Op <= gcnSpec.SmrdOpLoadDwordx16:
		emitSMRDLoadScalar(b, instr, ctx, count)
	case details.Op <= gcnSpec.SmrdOpBufferLoadDwordx16:
		emitSMRDLoadBuffer(b, instr, ctx, count)
	default:
		panic(fmt.Sprintf("unknown smrd op 0x%X %q (dword 0x%08X) in shader 0x%X at 0x%X",
			details.Op, gcnSpec.Mnemotics[gcnSpec.EncSMRD][details.Op], instr.Dwords[0], ctx.Address, instr.DwordOffset*4))
	}
}

func SmrdLoadDwordCount(op uint32) uint32 {
	switch op {
	case gcnSpec.SmrdOpLoadDword, gcnSpec.SmrdOpBufferLoadDword:
		return 1
	case gcnSpec.SmrdOpLoadDwordx2, gcnSpec.SmrdOpBufferLoadDwordx2:
		return 2
	case gcnSpec.SmrdOpLoadDwordx4, gcnSpec.SmrdOpBufferLoadDwordx4:
		return 4
	case gcnSpec.SmrdOpLoadDwordx8, gcnSpec.SmrdOpBufferLoadDwordx8:
		return 8
	case gcnSpec.SmrdOpLoadDwordx16, gcnSpec.SmrdOpBufferLoadDwordx16:
		return 16
	default:
		return 0
	}
}

// emitSMRDLoadScalar emits s_load_dword*: count dwords from a 64-bit SGPR base.
func emitSMRDLoadScalar(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, count uint32) {
	details := instr.Details.(*gcnSpec.SmrdDetails)
	typeUint := ctx.GetId(BlockContextIdTypeUint)

	// S_LOAD_* uses a 64-bit byte base address from SGPR[SBASE*2].
	// base := details.Base * 2

	// Calculate offset in bytes.
	var byteOffset SpirvId
	if instr.HasLiteral {
		byteOffset = b.EmitConstantUint(typeUint, instr.Literal*4)
	} else if details.ImmOff {
		byteOffset = b.EmitConstantUint(typeUint, details.Offset*4)
	} else {
		// Offset is an SGPR index containing an unsigned byte offset.
		byteOffset = ctx.GetOperandUintValue(b, gcnSpec.OpSgpr0+details.Offset, 0)
	}

	// S_LOAD_DWORD does not have out-of-bounds checks, so always false.
	outOfRange := ctx.GetId(BlockContextIdFalse)
	bindingIndex := ctx.StaticLayout[instr].BindingIndex

	emitSMRDLoadFromBase(b, instr, ctx, count, bindingIndex, byteOffset, outOfRange, 0)
}

// emitSMRDLoadBuffer emits s_buffer_load_dword*: count dwords from a V#,
// bounds-checked against its size.
func emitSMRDLoadBuffer(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, count uint32) {
	details := instr.Details.(*gcnSpec.SmrdDetails)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)

	// S_BUFFER_LOAD_* uses a 4-SGPR buffer resource constant.
	// Base address is {SGPR[SBASE*2+1][15:0], SGPR[SBASE*2]}.
	hi := ctx.GetOperandUintValue(b, gcnSpec.OpSgpr0+details.Base*2+1, 0)

	// Stride is dw1[29:16].
	dw2 := ctx.GetOperandUintValue(b, gcnSpec.OpSgpr0+details.Base*2+2, 0)
	stride := b.EmitBitwiseAnd(typeUint, b.EmitShiftRightLogical(typeUint, hi, ctx.GetConstId(ConstIdUint16)), ctx.GetConstId(ConstIdUint3FFF))
	numRecords := dw2

	// Calculate offset in bytes.
	var byteOffset SpirvId
	if instr.HasLiteral {
		byteOffset = b.EmitConstantUint(typeUint, instr.Literal*4)
	} else if details.ImmOff {
		byteOffset = b.EmitConstantUint(typeUint, details.Offset*4)
	} else {
		byteOffset = ctx.GetOperandUintValue(b, gcnSpec.OpSgpr0+details.Offset, 0)
	}

	// Buffer resource bounds check, in bytes; num_records with a zero
	// stride, stride * num_records otherwise.
	strideIsZero := b.EmitIEqual(typeBool, stride, ctx.GetConstId(ConstIdUint0))
	limit := b.EmitSelect(typeUint, strideIsZero, numRecords, b.EmitIMul(typeUint, stride, numRecords))
	outOfRange := b.EmitUGreaterThanEqual(typeBool, byteOffset, limit)
	bindingIndex := ctx.StaticLayout[instr].BindingIndex

	emitSMRDLoadFromBase(b, instr, ctx, count, bindingIndex, byteOffset, outOfRange, limit)
}

// emitSMRDLoadFromBase loads count dwords into consecutive SGPRs. Dwords at
// or past a nonzero byte limit, and every dword of an out-of-range or
// unmapped access, read zero as on hardware.
func emitSMRDLoadFromBase(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, count uint32, bindingIndex uint32, byteOffset, outOfRange, limit SpirvId) {
	details := instr.Details.(*gcnSpec.SmrdDetails)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeUint64 := ctx.GetId(BlockContextIdTypeUint64)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	idPtrPsbUint := ctx.GetId(BlockContextIdPtrPsbUint)
	idNot3 := ctx.GetConstId(ConstId64UintNot3)

	// m_offset & ~0x3
	byteOffset64 := b.EmitUConvert(typeUint64, byteOffset)
	byteOffset64Aligned := b.EmitBitwiseAnd(typeUint64, byteOffset64, idNot3)

	// Translate and cast to pointer.
	translatedAddr64 := ctx.TranslateAddress(b, bindingIndex, byteOffset64Aligned)
	ptrBase := b.EmitBitcast(idPtrPsbUint, translatedAddr64)

	// Perform bounds checking.
	isValid := b.EmitLogicalNot(typeBool, outOfRange)
	isValidAddress := b.EmitINotEqual(typeBool, translatedAddr64, ctx.GetConstId(ConstId64Uint0))
	isValid = b.EmitLogicalAnd(typeBool, isValid, isValidAddress)
	validLabel := b.AllocId()
	invalidLabel := b.AllocId()
	mergeLabel := b.AllocId()

	b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(isValid, validLabel, invalidLabel)

	// Load dwords. A dword past the limit loads the in-range first dword
	// instead, so the access stays valid, and then reads as zero.
	b.EmitLabel(validLabel)
	zero := ctx.GetConstId(ConstIdUint0)
	for i := range count {
		index := ctx.GetConstId(ConstIdUint0 + SpirvId(i))
		inRange := SpirvId(0)
		if limit != 0 && i != 0 {
			dwordOffset := b.EmitIAdd(typeUint, byteOffset, b.EmitConstantUint(typeUint, 4*i))
			inRange = b.EmitULessThan(typeBool, dwordOffset, limit)
			index = b.EmitSelect(typeUint, inRange, index, zero)
		}
		ptr := b.EmitPtrAccessChain(idPtrPsbUint, ptrBase, index)
		val := b.EmitLoad(typeUint, ptr, spec.SpvMemoryAccessAligned, 4)
		if inRange != 0 {
			val = b.EmitSelect(typeUint, inRange, val, zero)
		}
		ctx.StoreRegisterPointer(b, gcnSpec.OpSgpr0+details.Dst+i, val)
	}
	b.EmitBranch(mergeLabel)

	// Out-of-range or unmapped accesses return zeros.
	b.EmitLabel(invalidLabel)
	ctx.EmitDebugPrintf(b, "TranslateAddress failed (shader code 0x%lx): unmapped address base[%d] + offset 0x%x\n",
		b.EmitConstantUint64(typeUint64, ctx.CodeHash), b.EmitConstantUint(typeUint, bindingIndex), byteOffset)
	for i := range count {
		ctx.StoreRegisterPointer(b, gcnSpec.OpSgpr0+details.Dst+i, zero)
	}
	b.EmitBranch(mergeLabel)

	b.EmitLabel(mergeLabel)
}
