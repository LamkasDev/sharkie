package gcn

import (
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

// emitDsAppendConsume emits DS_APPEND/DS_CONSUME: once per wave, add or subtract
// the active lane count at M0.base + offset and return the pre-op value to every active lane.
func emitDsAppendConsume(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.DsDetails) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	typeGlsl := ctx.GetId(BlockContextIdTypeGlsl)
	zero := ctx.GetConstId(ConstIdUint0)

	// The wave's counter delta is the EXEC population; consume adds its negation.
	execLo := ctx.LoadRegisterPointer(b, gcnSpec.OpExecLo)
	execHi := ctx.LoadRegisterPointer(b, gcnSpec.OpExecHi)
	delta := b.EmitIAdd(typeUint, b.EmitBitCount(typeUint, execLo), b.EmitBitCount(typeUint, execHi))
	if details.Op == gcnSpec.DsOpConsume {
		delta = b.EmitISub(typeUint, zero, delta)
	}

	// Elect the lowest active lane (as READFIRSTLANE does) to perform the one atomic.
	lowLane := b.EmitExtInst(typeUint, typeGlsl, spec.SpvGlslOpFindILsb, execLo)
	highLane := b.EmitIAdd(typeUint, b.EmitExtInst(typeUint, typeGlsl, spec.SpvGlslOpFindILsb, execHi), b.EmitConstantUint(typeUint, 32))
	hasLow := b.EmitINotEqual(typeBool, execLo, zero)
	electedLane := b.EmitSelect(typeUint, hasLow, lowLane, highLane)
	anyActive := b.EmitLogicalOr(typeBool, hasLow, b.EmitINotEqual(typeBool, execHi, zero))
	laneId := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
	elected := b.EmitLogicalAnd(typeBool, anyActive, b.EmitIEqual(typeBool, laneId, electedLane))

	pointer, scope, inBounds := dsCounterPointer(b, ctx, details)
	if inBounds != 0 {
		elected = b.EmitLogicalAnd(typeBool, elected, inBounds)
	}

	// Only the elected lane touches memory; the others take zero until the shuffle.
	atomicLabel, skipLabel, mergeLabel := b.AllocId(), b.AllocId(), b.AllocId()
	b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(elected, atomicLabel, skipLabel)
	b.EmitLabel(atomicLabel)
	previous := b.EmitAtomicIAdd(typeUint, pointer, scope, zero, delta)
	b.EmitBranch(mergeLabel)
	b.EmitLabel(skipLabel)
	b.EmitBranch(mergeLabel)
	b.EmitLabel(mergeLabel)
	value := b.EmitPhi(typeUint, previous, atomicLabel, zero, skipLabel)

	// Broadcast from the elected lane in converged control flow.
	subgroup := b.EmitConstantUint(typeUint, spec.SpvScopeSubgroup)
	result := b.EmitGroupNonUniformShuffle(typeUint, subgroup, value, electedLane)
	ctx.StoreRegisterPointerMasked(b, gcnSpec.OpVgpr0+details.Vdst, result)
}

// dsCounterPointer returns the counter dword at M0.base + offset, the atomic scope,
// and for LDS a bounds condition (zero for GDS, which has no host-side limit here).
// GDS keeps its base in M0[31:16] ({base, size}); LDS uses M0[15:0].
func dsCounterPointer(b *SpvBuilder, ctx *SpirvBlockContext, details *gcnSpec.DsDetails) (SpirvId, SpirvId, SpirvId) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	m0 := b.EmitLoad(typeUint, ctx.GetGcnSpecialId(GcnSpecIdM0))
	offset := b.EmitConstantUint(typeUint, details.Offset0|details.Offset1<<8)
	if details.Gds {
		base := b.EmitShiftRightLogical(typeUint, m0, b.EmitConstantUint(typeUint, 16))
		index := b.EmitShiftRightLogical(typeUint, b.EmitIAdd(typeUint, base, offset), b.EmitConstantUint(typeUint, 2))
		gdsBase := ctx.LoadPushConstantValue(b, PushConstantGdsMemoryBaseAddress)
		ptrBase := b.EmitConvertUToPtr(ctx.GetId(BlockContextIdPtrPsbUint), gdsBase)
		pointer := b.EmitPtrAccessChain(ctx.GetId(BlockContextIdPtrPsbUint), ptrBase, index)

		return pointer, ctx.GetConstId(ConstIdScopeDevice), 0
	}

	base := b.EmitBitwiseAnd(typeUint, m0, b.EmitConstantUint(typeUint, 0xFFFF))
	address := b.EmitIAdd(typeUint, base, offset)
	end := b.EmitIAdd(typeUint, address, b.EmitConstantUint(typeUint, 4))
	inBounds := b.EmitULessThanEqual(typeBool, end, b.EmitConstantUint(typeUint, WorkgroupLdsBytes))
	index := b.EmitShiftRightLogical(typeUint, address, b.EmitConstantUint(typeUint, 2))
	ptrType := b.EmitTypePointer(spec.SpvStorageWorkgroup, typeUint)
	pointer := b.EmitAccessChain(ptrType, ctx.GetId(BlockContextIdLdsArray), index)

	return pointer, b.EmitConstantUint(typeUint, spec.SpvScopeWorkgroup), inBounds
}
