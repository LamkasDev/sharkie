package gcn

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

// EmitDS emits an LDS/GDS instruction: swizzles, fragment LDS spills, and
// plain reads and writes of one or two 32- or 64-bit elements.
func EmitDS(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.DsDetails)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	if details.Op == gcnSpec.DsOpSwizzleB32 {
		emitDsSwizzleB32(b, instr, ctx, details)
		return
	}
	isFragmentLds := ctx.Stage == gcn.GcnShaderStageFragment && !details.Gds
	if (details.Op == gcnSpec.DsOpAppend || details.Op == gcnSpec.DsOpConsume) && !isFragmentLds {
		emitDsAppendConsume(b, ctx, details)
		return
	}
	if atomic, ok := dsAtomics[details.Op]; ok && !isFragmentLds {
		emitDsAtomic(b, ctx, details, atomic)
		return
	}
	if isFragmentLds {
		emitFragmentLdsScratch(b, ctx, details)
		return
	}

	access, ok := dsAccesses[details.Op]
	if !ok {
		panic(fmt.Sprintf("unknown ds op %s", gcnSpec.Mnemotics[gcnSpec.EncDS][details.Op]))
	}

	// Read the base address from a VGPR; M0 bounds the accessible range.
	addr := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Addr, 0)
	var ptrBase SpirvId
	if details.Gds {
		gdsBase := ctx.LoadPushConstantValue(b, PushConstantGdsMemoryBaseAddress)
		ptrBase = b.EmitConvertUToPtr(ctx.GetId(BlockContextIdPtrPsbUint), gdsBase)
	} else {
		ptrBase = ctx.GetId(BlockContextIdLdsArray)
	}

	// Single accesses combine the two offset fields into one byte offset;
	// paired accesses scale each by the element size (and 64 for ST64).
	if !access.pair {
		offset := b.EmitConstantUint(typeUint, details.Offset0|details.Offset1<<8)
		emitDsAccess(b, ctx, details, access, ptrBase, b.EmitIAdd(typeUint, addr, offset), details.Data0, details.Vdst)
		return
	}
	scale := access.dwords * 4 * access.stride
	offset0 := b.EmitConstantUint(typeUint, details.Offset0*scale)
	offset1 := b.EmitConstantUint(typeUint, details.Offset1*scale)
	emitDsAccess(b, ctx, details, access, ptrBase, b.EmitIAdd(typeUint, addr, offset0), details.Data0, details.Vdst)
	emitDsAccess(b, ctx, details, access, ptrBase, b.EmitIAdd(typeUint, addr, offset1), details.Data1, details.Vdst+access.dwords)
}

// dsAccess describes a plain LDS/GDS read or write: its element size in
// dwords, whether it accesses two elements, and the pair offset stride.
type dsAccess struct {
	read   bool
	dwords uint32
	pair   bool
	stride uint32
}

var dsAccesses = map[uint32]dsAccess{
	gcnSpec.DsOpReadB32:       {read: true, dwords: 1, stride: 1},
	gcnSpec.DsOpRead2B32:      {read: true, dwords: 1, pair: true, stride: 1},
	gcnSpec.DsOpRead2st64B32:  {read: true, dwords: 1, pair: true, stride: 64},
	gcnSpec.DsOpReadB64:       {read: true, dwords: 2, stride: 1},
	gcnSpec.DsOpRead2B64:      {read: true, dwords: 2, pair: true, stride: 1},
	gcnSpec.DsOpRead2st64B64:  {read: true, dwords: 2, pair: true, stride: 64},
	gcnSpec.DsOpWriteB32:      {dwords: 1, stride: 1},
	gcnSpec.DsOpWrite2B32:     {dwords: 1, pair: true, stride: 1},
	gcnSpec.DsOpWrite2st64B32: {dwords: 1, pair: true, stride: 64},
	gcnSpec.DsOpWriteB64:      {dwords: 2, stride: 1},
	gcnSpec.DsOpWrite2B64:     {dwords: 2, pair: true, stride: 1},
	gcnSpec.DsOpWrite2st64B64: {dwords: 2, pair: true, stride: 64},
}

// emitDsAccess reads one element into the VGPRs at dst or writes one from
// the VGPRs at src, for active lanes whose address lies within M0 and LDS.
func emitDsAccess(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.DsDetails, access dsAccess, ptrBase, address SpirvId, src, dst uint32) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	end := b.EmitIAdd(typeUint, address, b.EmitConstantUint(typeUint, access.dwords*4))

	// The end must not wrap and must stay within M0 and the LDS size.
	m0 := b.EmitLoad(typeUint, ctx.GetGcnSpecialId(GcnSpecIdM0))
	valid := b.EmitULessThanEqual(typeBool, end, m0)
	if !details.Gds {
		valid = b.EmitLogicalAnd(typeBool, valid, b.EmitULessThanEqual(typeBool, end, b.EmitConstantUint(typeUint, WorkgroupLdsBytes)))
	}
	valid = b.EmitLogicalAnd(typeBool, valid, b.EmitUGreaterThanEqual(typeBool, end, address))
	valid = b.EmitLogicalAnd(typeBool, valid, ctx.IsExecLaneActive(b))
	validLabel, mergeLabel := b.AllocId(), b.AllocId()
	b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(valid, validLabel, mergeLabel)
	b.EmitLabel(validLabel)

	first := b.EmitShiftRightLogical(typeUint, address, b.EmitConstantUint(typeUint, 2))
	for i := range access.dwords {
		index := b.EmitIAdd(typeUint, first, b.EmitConstantUint(typeUint, i))
		var pointer SpirvId
		if details.Gds {
			pointer = b.EmitPtrAccessChain(ctx.GetId(BlockContextIdPtrPsbUint), ptrBase, index)
		} else {
			pointer = b.EmitAccessChain(b.EmitTypePointer(spec.SpvStorageWorkgroup, typeUint), ptrBase, index)
		}
		if access.read {
			value := b.EmitLoad(typeUint, pointer, spec.SpvMemoryAccessAligned, 4)
			ctx.StoreRegisterPointer(b, gcnSpec.OpVgpr0+dst+i, value)
		} else {
			value := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+src+i, 0)
			b.EmitStore(pointer, value, spec.SpvMemoryAccessAligned, 4)
		}
	}

	b.EmitBranch(mergeLabel)
	b.EmitLabel(mergeLabel)
}

func emitFragmentLdsScratch(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.DsDetails) {
	offset := details.Offset0 | details.Offset1<<8
	if offset%256 != 0 || (details.Op != gcnSpec.DsOpWriteB32 && details.Op != gcnSpec.DsOpReadB32) {
		panic(fmt.Sprintf("unsupported fragment LDS op %s at byte offset 0x%X", gcnSpec.Mnemotics[gcnSpec.EncDS][details.Op], offset))
	}
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	ptrType := b.EmitTypePointer(spec.SpvStoragePrivate, typeUint)
	ptr := b.EmitAccessChain(ptrType, ctx.GetId(BlockContextIdLdsArray), b.EmitConstantUint(typeUint, offset/256))
	if details.Op == gcnSpec.DsOpReadB32 {
		value := b.EmitLoad(typeUint, ptr)
		ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdst, value)
		return
	}

	// A disabled EXEC lane must keep its spilled value for later restoration.
	active := ctx.IsExecLaneActive(b)
	write, merge := b.AllocId(), b.AllocId()
	b.EmitSelectionMerge(merge, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(active, write, merge)
	b.EmitLabel(write)
	value := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Data0, 0)
	b.EmitStore(ptr, value)
	b.EmitBranch(merge)
	b.EmitLabel(merge)
}

func emitDsSwizzleB32(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext, details *gcnSpec.DsDetails) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	laneId := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))

	src := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Addr, 0)
	offset0 := details.Offset0
	offset1 := details.Offset1

	var targetLane SpirvId
	if (offset1 & 0x80) != 0 {
		// Quad mode.
		idInGroup := b.EmitBitwiseAnd(typeUint, laneId, ctx.GetConstId(ConstIdUint3))
		base := b.EmitShiftLeftLogical(typeUint, idInGroup, ctx.GetConstId(ConstIdUint1))
		offset0Id := b.EmitConstantUint(typeUint, uint32(offset0))
		indexInQuad := b.EmitBitFieldUExtract(typeUint, offset0Id, base, ctx.GetConstId(ConstIdUint2))

		laneBase := b.EmitBitwiseAnd(typeUint, laneId, b.EmitConstantUint(typeUint, 0xFFFFFFFC))
		targetLane = b.EmitBitwiseOr(typeUint, laneBase, indexInQuad)
	} else {
		// 32-thread mode.
		andMaskVal := uint32(offset0&0x1F) | 0xFFFFFFE0
		orMaskVal := uint32(offset0>>5) | uint32((offset1&0x3)<<3)
		xorMaskVal := uint32(offset1 >> 2)

		andMask := b.EmitConstantUint(typeUint, andMaskVal)
		orMask := b.EmitConstantUint(typeUint, orMaskVal)
		xorMask := b.EmitConstantUint(typeUint, xorMaskVal)

		// index = ((lane_id & and_mask) | or_mask) ^ xor_mask.
		masked := b.EmitBitwiseAnd(typeUint, laneId, andMask)
		ored := b.EmitBitwiseOr(typeUint, masked, orMask)
		targetLane = b.EmitBitwiseXor(typeUint, ored, xorMask)
	}

	scope := b.EmitConstantUint(typeUint, spec.SpvScopeSubgroup)
	res := b.EmitGroupNonUniformShuffle(typeUint, scope, src, targetLane)
	ctx.StoreRegisterPointer(b, details.Vdst+gcnSpec.OpVgpr0, res)
}
