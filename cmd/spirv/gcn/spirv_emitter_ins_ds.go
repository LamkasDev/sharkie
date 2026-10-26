package gcn

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

func EmitDS(b *SpvBuilder, instr *gcnSpec.Instruction, ctx *SpirvBlockContext) {
	details := instr.Details.(*gcnSpec.DsDetails)
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	if details.Op == gcnSpec.DsOpSwizzleB32 {
		emitDsSwizzleB32(b, instr, ctx, details)
		return
	}
	if ctx.Stage == gcn.GcnShaderStageFragment && !details.Gds {
		emitFragmentLdsScratch(b, ctx, details)
		return
	}

	// Read base address from VGPR and M0 for bounds checking.
	addr := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+details.Addr, 0)
	m0 := b.EmitLoad(typeUint, ctx.GetGcnSpecialId(GcnSpecIdM0))

	// Single accesses combine the two offset fields into a byte offset;
	// paired accesses use two separate element offsets scaled by eight.
	addr0, addr1 := emitDsB64Addresses(b, typeUint, addr, details)

	// Determine base pointer based on memory space.
	var ptrBase SpirvId
	if details.Gds {
		gdsBase := ctx.LoadPushConstantValue(b, PushConstantGdsMemoryBaseAddress)
		ptrBase = b.EmitConvertUToPtr(ctx.GetId(BlockContextIdPtrPsbUint), gdsBase)
	} else {
		ptrBase = ctx.GetId(BlockContextIdLdsArray)
	}

	// Helper function to emit bounded memory access for an address.
	emitAccess := func(targetAddr SpirvId, isAddr1 bool) {
		addrPlus8 := b.EmitIAdd(typeUint, targetAddr, b.EmitConstantUint(typeUint, 8))

		// Perform bounds checking.
		isValid := b.EmitULessThanEqual(typeBool, addrPlus8, m0)
		if !details.Gds {
			isValid = b.EmitLogicalAnd(typeBool, isValid, b.EmitULessThanEqual(typeBool, addrPlus8, b.EmitConstantUint(typeUint, WorkgroupLdsBytes)))
		}
		isValid = b.EmitLogicalAnd(typeBool, isValid, b.EmitUGreaterThanEqual(typeBool, addrPlus8, targetAddr))
		isValid = b.EmitLogicalAnd(typeBool, isValid, ctx.IsExecLaneActive(b))
		validLabel := b.AllocId()
		mergeLabel := b.AllocId()

		b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
		b.EmitBranchConditional(isValid, validLabel, mergeLabel)

		b.EmitLabel(validLabel)

		// Convert byte address to uint32 index (targetAddr >> 2).
		idxLo := b.EmitShiftRightLogical(typeUint, targetAddr, b.EmitConstantUint(typeUint, 2))
		idxHi := b.EmitIAdd(typeUint, idxLo, ctx.GetConstId(ConstIdUint1))

		// Fetch the pointers for the low and high 32-bit halves.
		var ptrType, ptrLo, ptrHi SpirvId
		if details.Gds {
			ptrType = ctx.GetId(BlockContextIdPtrPsbUint)
			ptrLo = b.EmitPtrAccessChain(ptrType, ptrBase, idxLo)
			ptrHi = b.EmitPtrAccessChain(ptrType, ptrBase, idxHi)
		} else {
			// The first index directly accesses the array element in SPIR-V.
			ptrType = b.EmitTypePointer(spec.SpvStorageWorkgroup, typeUint)
			ptrLo = b.EmitAccessChain(ptrType, ptrBase, idxLo)
			ptrHi = b.EmitAccessChain(ptrType, ptrBase, idxHi)
		}

		switch details.Op {
		case gcnSpec.DsOpReadB64, gcnSpec.DsOpRead2B64:
			valLo := b.EmitLoad(typeUint, ptrLo, spec.SpvMemoryAccessAligned, 4)
			valHi := b.EmitLoad(typeUint, ptrHi, spec.SpvMemoryAccessAligned, 4)

			destBase := details.Vdst
			if isAddr1 {
				destBase += 2
			}
			ctx.StoreRegisterPointer(b, gcnSpec.OpVgpr0+destBase, valLo)
			ctx.StoreRegisterPointer(b, gcnSpec.OpVgpr0+destBase+1, valHi)
		case gcnSpec.DsOpWriteB64, gcnSpec.DsOpWrite2B64:
			srcBase := details.Data0
			if isAddr1 {
				srcBase = details.Data1
			}
			valLo := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+srcBase, 0)
			valHi := ctx.GetOperandUintValue(b, gcnSpec.OpVgpr0+srcBase+1, 0)

			b.EmitStore(ptrLo, valLo, spec.SpvMemoryAccessAligned, 4)
			b.EmitStore(ptrHi, valHi, spec.SpvMemoryAccessAligned, 4)
		}

		b.EmitBranch(mergeLabel)
		b.EmitLabel(mergeLabel)
	}

	switch details.Op {
	case gcnSpec.DsOpReadB64, gcnSpec.DsOpWriteB64:
		emitAccess(addr0, false)
	case gcnSpec.DsOpRead2B64, gcnSpec.DsOpWrite2B64:
		emitAccess(addr0, false)
		emitAccess(addr1, true)
	default:
		panic(fmt.Sprintf("unknown ds op %s", gcnSpec.Mnemotics[gcnSpec.EncDS][details.Op]))
	}
}

func emitDsB64Addresses(b *SpvBuilder, typeUint, addr SpirvId, details *gcnSpec.DsDetails) (SpirvId, SpirvId) {
	if details.Op == gcnSpec.DsOpReadB64 || details.Op == gcnSpec.DsOpWriteB64 {
		offset := b.EmitConstantUint(typeUint, details.Offset0|details.Offset1<<8)
		return b.EmitIAdd(typeUint, addr, offset), 0
	}
	offset0 := b.EmitConstantUint(typeUint, details.Offset0*8)
	offset1 := b.EmitConstantUint(typeUint, details.Offset1*8)

	return b.EmitIAdd(typeUint, addr, offset0), b.EmitIAdd(typeUint, addr, offset1)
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
