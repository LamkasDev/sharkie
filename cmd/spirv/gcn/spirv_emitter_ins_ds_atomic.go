package gcn

import (
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

// dsAtomicKind selects how a 32-bit DS atomic combines memory with its data.
type dsAtomicKind int

const (
	dsAtomicNative  dsAtomicKind = iota // a SPIR-V atomic opcode with DATA0
	dsAtomicCompare                     // CMPST: MEM = MEM == DATA0 ? DATA1 : MEM
	dsAtomicRsub                        // MEM = DATA0 - MEM
	dsAtomicInc                         // MEM = MEM >= DATA0 ? 0 : MEM + 1
	dsAtomicDec                         // MEM = MEM == 0 || MEM > DATA0 ? DATA0 : MEM - 1
	dsAtomicMskor                       // MEM = (MEM & ~DATA0) | DATA1
)

// dsAtomic describes a 32-bit LDS/GDS atomic and whether it returns the pre-op value.
type dsAtomic struct {
	kind   dsAtomicKind
	opcode uint32
	rtn    bool
}

var dsAtomics = map[uint32]dsAtomic{
	gcnSpec.DsOpAddU32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicIAdd},
	gcnSpec.DsOpSubU32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicISub},
	gcnSpec.DsOpRsubU32:      {kind: dsAtomicRsub},
	gcnSpec.DsOpIncU32:       {kind: dsAtomicInc},
	gcnSpec.DsOpDecU32:       {kind: dsAtomicDec},
	gcnSpec.DsOpMinI32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicSMin},
	gcnSpec.DsOpMaxI32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicSMax},
	gcnSpec.DsOpMinU32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicUMin},
	gcnSpec.DsOpMaxU32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicUMax},
	gcnSpec.DsOpAndB32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicAnd},
	gcnSpec.DsOpOrB32:        {kind: dsAtomicNative, opcode: spec.SpvOpAtomicOr},
	gcnSpec.DsOpXorB32:       {kind: dsAtomicNative, opcode: spec.SpvOpAtomicXor},
	gcnSpec.DsOpMskorB32:     {kind: dsAtomicMskor},
	gcnSpec.DsOpCmpstB32:     {kind: dsAtomicCompare},
	gcnSpec.DsOpAddRtnU32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicIAdd, rtn: true},
	gcnSpec.DsOpSubRtnU32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicISub, rtn: true},
	gcnSpec.DsOpRsubRtnU32:   {kind: dsAtomicRsub, rtn: true},
	gcnSpec.DsOpIncRtnU32:    {kind: dsAtomicInc, rtn: true},
	gcnSpec.DsOpDecRtnU32:    {kind: dsAtomicDec, rtn: true},
	gcnSpec.DsOpMinRtnI32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicSMin, rtn: true},
	gcnSpec.DsOpMaxRtnI32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicSMax, rtn: true},
	gcnSpec.DsOpMinRtnU32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicUMin, rtn: true},
	gcnSpec.DsOpMaxRtnU32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicUMax, rtn: true},
	gcnSpec.DsOpAndRtnB32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicAnd, rtn: true},
	gcnSpec.DsOpOrRtnB32:     {kind: dsAtomicNative, opcode: spec.SpvOpAtomicOr, rtn: true},
	gcnSpec.DsOpXorRtnB32:    {kind: dsAtomicNative, opcode: spec.SpvOpAtomicXor, rtn: true},
	gcnSpec.DsOpMskorRtnB32:  {kind: dsAtomicMskor, rtn: true},
	gcnSpec.DsOpWrxchgRtnB32: {kind: dsAtomicNative, opcode: spec.SpvOpAtomicExchange, rtn: true},
	gcnSpec.DsOpCmpstRtnB32:  {kind: dsAtomicCompare, rtn: true},
}

// emitDsAtomic emits a per-lane 32-bit LDS/GDS atomic at VGPR[addr] + offset for
// active lanes within M0 (and LDS); returning ops write the pre-op value or 0 when skipped.
func emitDsAtomic(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.DsDetails, atomic dsAtomic) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	zero := ctx.GetConstId(ConstIdUint0)

	// Same address and validity rules as plain single-dword accesses.
	addr := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Addr, 0)
	address := b.EmitIAdd(typeUint, addr, b.EmitConstantUint(typeUint, details.Offset0|details.Offset1<<8))
	end := b.EmitIAdd(typeUint, address, b.EmitConstantUint(typeUint, 4))
	m0 := b.EmitLoad(typeUint, ctx.GetGcnSpecialId(GcnSpecIdM0))
	valid := b.EmitULessThanEqual(typeBool, end, m0)
	if !details.Gds {
		valid = b.EmitLogicalAnd(typeBool, valid, b.EmitULessThanEqual(typeBool, end, b.EmitConstantUint(typeUint, WorkgroupLdsBytes)))
	}
	valid = b.EmitLogicalAnd(typeBool, valid, b.EmitUGreaterThanEqual(typeBool, end, address))
	valid = b.EmitLogicalAnd(typeBool, valid, ctx.IsExecLaneActive(b))
	data0 := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Data0, 0)
	data1 := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Data1, 0)

	atomicLabel, skipLabel, mergeLabel := b.AllocId(), b.AllocId(), b.AllocId()
	b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(valid, atomicLabel, skipLabel)
	b.EmitLabel(atomicLabel)
	pointer, scope := dsLanePointer(b, ctx, details, address)
	previous := emitDsAtomicOp(b, ctx, atomic, pointer, scope, data0, data1)
	atomicEnd := b.AllocId()
	b.EmitBranch(atomicEnd)
	b.EmitLabel(atomicEnd)
	b.EmitBranch(mergeLabel)
	b.EmitLabel(skipLabel)
	b.EmitBranch(mergeLabel)
	b.EmitLabel(mergeLabel)
	if !atomic.rtn {
		return
	}

	result := b.EmitPhi(typeUint, previous, atomicEnd, zero, skipLabel)
	ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdst, result)
}

// dsLanePointer returns the dword pointer and atomic scope for an LDS or GDS byte address.
func dsLanePointer(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.DsDetails, address SpirvId) (SpirvId, SpirvId) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	index := b.EmitShiftRightLogical(typeUint, address, b.EmitConstantUint(typeUint, 2))
	if details.Gds {
		gdsBase := ctx.LoadPushConstantValue(b, PushConstantGdsMemoryBaseAddress)
		ptrBase := b.EmitConvertUToPtr(ctx.GetId(BlockContextIdPtrPsbUint), gdsBase)
		pointer := b.EmitPtrAccessChain(ctx.GetId(BlockContextIdPtrPsbUint), ptrBase, index)

		return pointer, ctx.GetConstId(ConstIdScopeDevice)
	}
	ptrType := b.EmitTypePointer(spec.SpvStorageWorkgroup, typeUint)
	pointer := b.EmitAccessChain(ptrType, ctx.GetId(BlockContextIdLdsArray), index)

	return pointer, b.EmitConstantUint(typeUint, spec.SpvScopeWorkgroup)
}

// emitDsAtomicOp performs the atomic and returns the pre-op value; kinds without
// a SPIR-V opcode use a compare-exchange loop.
func emitDsAtomicOp(b *SpvBuilder, ctx *SpirvBlockContext, atomic dsAtomic, pointer, scope, data0, data1 SpirvId) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	relaxed := ctx.GetConstId(ConstIdUint0)
	switch atomic.kind {
	case dsAtomicNative:
		return b.EmitAtomicOp(atomic.opcode, typeUint, pointer, scope, relaxed, data0)
	case dsAtomicCompare:
		return b.EmitAtomicCompareExchange(typeUint, pointer, scope, relaxed, relaxed, data1, data0)
	}

	return emitDsAtomicLoop(b, ctx, pointer, scope, func(old SpirvId) SpirvId {
		return dsAtomicDesired(b, ctx, atomic.kind, old, data0, data1)
	})
}

// dsAtomicDesired computes the new memory value of a looped atomic from the old one.
func dsAtomicDesired(b *SpvBuilder, ctx *SpirvBlockContext, kind dsAtomicKind, old, data0, data1 SpirvId) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	zero := ctx.GetConstId(ConstIdUint0)
	one := ctx.GetConstId(ConstIdUint1)
	switch kind {
	case dsAtomicRsub:
		return b.EmitISub(typeUint, data0, old)
	case dsAtomicInc:
		return b.EmitSelect(typeUint, b.EmitUGreaterThanEqual(typeBool, old, data0), zero, b.EmitIAdd(typeUint, old, one))
	case dsAtomicDec:
		wrap := b.EmitLogicalOr(typeBool, b.EmitIEqual(typeBool, old, zero), b.EmitUGreaterThan(typeBool, old, data0))
		return b.EmitSelect(typeUint, wrap, data0, b.EmitISub(typeUint, old, one))
	default:
		kept := b.EmitBitwiseAnd(typeUint, old, b.EmitNot(typeUint, data0))
		return b.EmitBitwiseOr(typeUint, kept, data1)
	}
}

// emitDsAtomicLoop retries a compare-exchange until memory still holds the value
// the desired one was computed from, and returns that pre-op value.
func emitDsAtomicLoop(b *SpvBuilder, ctx *SpirvBlockContext, pointer, scope SpirvId, desired func(old SpirvId) SpirvId) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	relaxed := ctx.GetConstId(ConstIdUint0)
	preLabel, headerLabel, bodyLabel, continueLabel, mergeLabel := b.AllocId(), b.AllocId(), b.AllocId(), b.AllocId(), b.AllocId()
	b.EmitBranch(preLabel)
	b.EmitLabel(preLabel)
	first := b.EmitAtomicLoad(typeUint, pointer, scope, relaxed)
	b.EmitBranch(headerLabel)

	// The phi's back-edge value is the observed word from the failed exchange.
	b.EmitLabel(headerLabel)
	observedId := b.AllocId()
	expected := b.EmitPhi(typeUint, first, preLabel, observedId, continueLabel)
	b.EmitLoopMerge(mergeLabel, continueLabel, spec.SpvLoopControlNone)
	b.EmitBranch(bodyLabel)
	b.EmitLabel(bodyLabel)
	b.EmitAtomicCompareExchangeTo(observedId, typeUint, pointer, scope, relaxed, relaxed, desired(expected), expected)
	b.EmitBranchConditional(b.EmitIEqual(typeBool, observedId, expected), mergeLabel, continueLabel)
	b.EmitLabel(continueLabel)
	b.EmitBranch(headerLabel)
	b.EmitLabel(mergeLabel)

	return expected
}
