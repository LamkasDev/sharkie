package common

import (
	"fmt"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

type SpirvBlockContext struct {
	Stage    GcnShaderStage
	Address  uintptr
	LabelIds []SpirvId
	Ids      map[SpirvId]SpirvUsedId
	ConstIds map[SpirvId]SpirvUsedId

	// ExecLaneKnownAt says, per instruction, whether this invocation's EXEC
	// bit is known to be set when it starts; ExecLaneKnown holds it for the
	// instruction being emitted. Masked writes then store unconditionally.
	ExecLaneKnownAt map[*gcnSpec.Instruction]bool
	ExecLaneKnown   bool

	// CodeHash identifies the shader in diagnostics baked into the module.
	// Unlike Address it is stable across runs, keeping the module's words,
	// and so the driver's shader cache key, the same.
	CodeHash uint64

	GcnSgprArrayId SpirvId
	GcnVgprArrayId SpirvId
	GcnSpecialIds  [27]SpirvUsedId
	GcnConstIds    [120]SpirvUsedId
	GcnConditionId SpirvId
	StaticLayout   map[*gcnSpec.Instruction]ShaderResourceBinding

	Context SpirvShaderContext
}

const WorkgroupLdsBytes = uint32(32 * 1024)

type ShaderResourceBinding struct {
	Instruction  *gcnSpec.Instruction
	Type         SpirvShaderResourceType
	Kind         ResourceAccessKind
	BindingIndex uint32
}

func (ctx *SpirvBlockContext) GetMubufFormat(pc uint32) (uint32, uint32) {
	var formats []SpirvMubufFormat
	switch c := ctx.Context.(type) {
	case SpirvVertexShaderContext:
		formats = c.MubufFormats
	case SpirvFragmentShaderContext:
		formats = c.MubufFormats
	case SpirvComputeShaderContext:
		formats = c.MubufFormats
	}
	for _, f := range formats {
		if f.PC == pc {
			return uint32(f.DataFormat), uint32(f.NumFormat)
		}
	}

	return 0, 0
}

func (ctx *SpirvBlockContext) GetLabelId(i int) SpirvId {
	id := ctx.LabelIds[i]
	if id == 0 {
		panic(fmt.Sprintf("label id %d is zero", i))
	}

	return id
}

func (ctx *SpirvBlockContext) GetId(i SpirvId) SpirvId {
	id := ctx.Ids[i]
	if id.Id == 0 {
		panic(fmt.Sprintf("id %d is zero", i))
	}
	id.Used = true
	ctx.Ids[i] = id

	return id.Id
}

func (ctx *SpirvBlockContext) GetConstId(i SpirvId) SpirvId {
	id := ctx.ConstIds[i]
	if id.Id == 0 {
		panic(fmt.Sprintf("const id %d is zero", i))
	}
	id.Used = true
	ctx.ConstIds[i] = id

	return id.Id
}

func (ctx *SpirvBlockContext) GetGcnSgprPtr(b *SpvBuilder, reg uint32) SpirvId {
	idPtrFnUint := ctx.GetId(BlockContextIdPtrFnUint)
	return b.EmitAccessChain(idPtrFnUint, ctx.GcnSgprArrayId, ctx.GetConstId(ConstIdUint0+SpirvId(reg)))
}

func (ctx *SpirvBlockContext) GetGcnSgprId(b *SpvBuilder, reg uint32) SpirvId {
	return b.EmitLoad(ctx.GetId(BlockContextIdTypeUint), ctx.GetGcnSgprPtr(b, reg))
}

func (ctx *SpirvBlockContext) SetGcnSgprId(b *SpvBuilder, reg uint32, value SpirvId) {
	b.EmitStore(ctx.GetGcnSgprPtr(b, reg), value)
}

func (ctx *SpirvBlockContext) GetGcnVgprPtr(b *SpvBuilder, reg uint32) SpirvId {
	idPtrFnUint := ctx.GetId(BlockContextIdPtrFnUint)
	return b.EmitAccessChain(idPtrFnUint, ctx.GcnVgprArrayId, ctx.GetConstId(ConstIdUint0+SpirvId(reg)))
}

// GetGcnVgprPtrRelative returns a pointer to VGPR reg+M0, as MOVREL* address it;
// the index wraps within the 256-entry register array instead of leaving it.
func (ctx *SpirvBlockContext) GetGcnVgprPtrRelative(b *SpvBuilder, reg uint32) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	m0 := ctx.LoadRegisterPointer(b, gcnSpec.OpM0)
	index := b.EmitIAdd(typeUint, m0, b.EmitConstantUint(typeUint, reg))
	index = b.EmitBitwiseAnd(typeUint, index, b.EmitConstantUint(typeUint, 255))

	return b.EmitAccessChain(ctx.GetId(BlockContextIdPtrFnUint), ctx.GcnVgprArrayId, index)
}

func (ctx *SpirvBlockContext) GetGcnVgprId(b *SpvBuilder, reg uint32) SpirvId {
	return b.EmitLoad(ctx.GetId(BlockContextIdTypeUint), ctx.GetGcnVgprPtr(b, reg))
}

func (ctx *SpirvBlockContext) SetGcnVgprId(b *SpvBuilder, reg uint32, value SpirvId) {
	b.EmitStore(ctx.GetGcnVgprPtr(b, reg), value)
}

func (ctx *SpirvBlockContext) GetGcnSpecialId(specialId SpirvId) SpirvId {
	id := ctx.GcnSpecialIds[specialId]
	if id.Id == 0 {
		panic(fmt.Sprintf("gcn special id %d is zero", specialId))
	}
	id.Used = true
	ctx.GcnSpecialIds[specialId] = id

	return id.Id
}

func (ctx *SpirvBlockContext) GetGcnConstId(constId SpirvId) SpirvId {
	id := ctx.GcnConstIds[constId]
	if id.Id == 0 {
		panic(fmt.Sprintf("gcn const id %d is zero", constId))
	}
	id.Used = true
	ctx.GcnConstIds[constId] = id

	return id.Id
}

func (ctx *SpirvBlockContext) EmitDebugPrintRegisters(b *SpvBuilder) {
	formatId := b.EmitString("Vertex %d: SGPRs: %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x\n" +
		"VGPRs: %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x %08x\n")
	vertexIndexId := b.EmitLoad(ctx.GetId(BlockContextIdTypeUint), ctx.GetId(BlockContextIdVertexIndex))

	args := make([]SpirvId, 0, 33)
	args = append(args, formatId, vertexIndexId)
	for i := uint32(0); i < 16; i++ {
		args = append(args, ctx.GetGcnSgprId(b, i))
	}
	for i := uint32(0); i < 16; i++ {
		args = append(args, ctx.GetGcnVgprId(b, i))
	}

	b.EmitExtInst(ctx.GetId(BlockContextIdTypeVoid), ctx.GetId(BlockContextIdTypeDebugPrintf), 1, args...)
}

// GetRegisterPointer returns the result ID of the pointer to the given register.
func (ctx *SpirvBlockContext) GetRegisterPointer(b *SpvBuilder, op uint32) SpirvId {
	switch {
	case op >= gcnSpec.OpSgpr0 && op <= gcnSpec.OpSgpr103:
		return ctx.GetGcnSgprPtr(b, op)
	case op >= gcnSpec.OpFlatScratchLo && op <= gcnSpec.OpExecHi:
		return ctx.GetGcnSpecialId(SpirvId(op - gcnSpec.OpFlatScratchLo))
	case op >= gcnSpec.OpVccz && op <= gcnSpec.OpScc:
		return ctx.GetGcnSpecialId(SpirvId(op-gcnSpec.OpVccz) + GcnSpecIdVccz)
	case op >= gcnSpec.OpVgpr0 && op <= gcnSpec.OpVgpr255:
		return ctx.GetGcnVgprPtr(b, op-gcnSpec.OpVgpr0)
	}

	panic(fmt.Sprintf("unknown op %d", op))
}

// LoadRegisterPointer loads the value from the given register pointer.
func (ctx *SpirvBlockContext) LoadRegisterPointer(b *SpvBuilder, op uint32) SpirvId {
	return b.EmitLoad(ctx.GetId(BlockContextIdTypeUint), ctx.GetRegisterPointer(b, op))
}

// StoreRegisterPointer stores the given value into the given register pointer.
func (ctx *SpirvBlockContext) StoreRegisterPointer(b *SpvBuilder, op uint32, value SpirvId) {
	b.EmitStore(ctx.GetRegisterPointer(b, op), value)
}

// IsExecLaneActive tests the guest EXEC bit for this invocation. Memory writes
// need the same mask as VGPR writes: inactive lanes retain stale registers.
func (ctx *SpirvBlockContext) IsExecLaneActive(b *SpvBuilder) SpirvId {
	if ctx.ExecLaneKnown {
		return ctx.GetId(BlockContextIdTrue)
	}
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeUint64 := ctx.GetId(BlockContextIdTypeUint64)
	typeBool := ctx.GetId(BlockContextIdTypeBool)

	// Get current EXEC mask.
	execLo, execHi := ctx.GetOperand64Value(b, gcnSpec.OpExecLo, 0)
	exec64 := ctx.Pack64(b, execLo, execHi)

	// Get the current thread's bit (bitMask = 1 << SubgroupLocalInvocationId).
	subgroupId := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
	subgroupId64 := b.EmitUConvert(typeUint64, subgroupId)
	subgroupMask := b.EmitShiftLeftLogical(typeUint64, ctx.GetConstId(ConstId64Uint1), subgroupId64)

	// Check if this thread is active (exec64 & bitMask != 0).
	masked := b.EmitBitwiseAnd(typeUint64, exec64, subgroupMask)
	return b.EmitINotEqual(typeBool, masked, ctx.GetConstId(ConstId64Uint0))
}

// StoreRegisterPointerMasked stores a register only when this lane is active.
func (ctx *SpirvBlockContext) StoreRegisterPointerMasked(b *SpvBuilder, reg uint32, newValue SpirvId) {
	if ctx.ExecLaneKnown {
		ctx.StoreRegisterPointer(b, reg, newValue)

		return
	}
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	isActive := ctx.IsExecLaneActive(b)

	// Load old value from the register.
	oldValue := ctx.LoadRegisterPointer(b, reg)

	// If active, take newValue. If inactive, keep oldValue.
	finalValue := b.EmitSelect(typeUint, isActive, newValue, oldValue)

	ctx.StoreRegisterPointer(b, reg, finalValue)
}

// GetOperandValue returns the result ID of the value of the given operand.
func (ctx *SpirvBlockContext) GetOperandValue(b *SpvBuilder, op uint32, literal uint32) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	switch {
	case op >= gcnSpec.OpSgpr0 && op <= gcnSpec.OpSgpr103:
		return ctx.GetGcnSgprId(b, op)
	case op >= gcnSpec.OpFlatScratchLo && op <= gcnSpec.OpExecHi:
		return b.EmitLoad(typeUint, ctx.GetGcnSpecialId(SpirvId(op-gcnSpec.OpFlatScratchLo)))
	case op >= gcnSpec.OpInt0 && op <= gcnSpec.OpFloatNeg40:
		return ctx.GetGcnConstId(SpirvId(op - gcnSpec.OpInt0))
	case op >= gcnSpec.OpVccz && op <= gcnSpec.OpScc:
		return b.EmitLoad(typeUint, ctx.GetGcnSpecialId(SpirvId(op-gcnSpec.OpVccz)+GcnSpecIdVccz))
	case op == gcnSpec.OpLiteral:
		return b.EmitConstantUint(typeUint, literal)
	case op >= gcnSpec.OpVgpr0 && op <= gcnSpec.OpVgpr255:
		return ctx.GetGcnVgprId(b, op-gcnSpec.OpVgpr0)
	}

	panic(fmt.Sprintf("unknown op %d", op))
}

// GetOperand64Value returns the result IDs of the low and high parts of the value of the given 64-bit operand.
func (ctx *SpirvBlockContext) GetOperand64Value(b *SpvBuilder, op uint32, literal uint32) (SpirvId, SpirvId) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	switch {
	case op >= gcnSpec.OpSgpr0 && op <= gcnSpec.OpSgpr103:
		return ctx.GetGcnSgprId(b, op), ctx.GetGcnSgprId(b, op+1)
	case op >= gcnSpec.OpFlatScratchLo && op <= gcnSpec.OpExecHi:
		return b.EmitLoad(typeUint, ctx.GetGcnSpecialId(SpirvId(op-gcnSpec.OpFlatScratchLo))), b.EmitLoad(typeUint, ctx.GetGcnSpecialId(SpirvId(op+1-gcnSpec.OpFlatScratchLo)))
	case op >= gcnSpec.OpVgpr0 && op <= gcnSpec.OpVgpr255:
		return ctx.GetGcnVgprId(b, op-gcnSpec.OpVgpr0), ctx.GetGcnVgprId(b, op-gcnSpec.OpVgpr0+1)
	case op >= gcnSpec.OpInt0 && op <= gcnSpec.OpPosInt64:
		return ctx.GetGcnConstId(SpirvId(op - gcnSpec.OpInt0)), ctx.GetConstId(ConstIdUint0)
	case op >= gcnSpec.OpNegInt1 && op <= gcnSpec.OpNegInt16:
		return ctx.GetGcnConstId(SpirvId(op - gcnSpec.OpInt0)), ctx.GetConstId(ConstIdUintFFFFFFFF)
	case op >= gcnSpec.OpFloat05 && op <= gcnSpec.OpFloatNeg40:
		return ctx.GetGcnConstId(SpirvId(op - gcnSpec.OpInt0)), ctx.GetConstId(ConstIdUint0)
	case op >= gcnSpec.OpVccz && op <= gcnSpec.OpScc:
		return b.EmitLoad(typeUint, ctx.GetGcnSpecialId(SpirvId(op-gcnSpec.OpVccz)+GcnSpecIdVccz)), ctx.GetConstId(ConstIdUint0)
	case op == gcnSpec.OpLiteral:
		return b.EmitConstantUint(typeUint, literal), ctx.GetConstId(ConstIdUint0)
	}

	panic(fmt.Sprintf("unknown 64-bit op %d", op))
}

// GetOperandUintValue returns the result ID of the value of the given operand as a uint.
func (ctx *SpirvBlockContext) GetOperandUintValue(b *SpvBuilder, op uint32, literal uint32) SpirvId {
	return ctx.GetOperandValue(b, op, literal)
}

// GetOperandIntValue returns the result ID of the value of the given operand as an int.
func (ctx *SpirvBlockContext) GetOperandIntValue(b *SpvBuilder, op uint32, literal uint32) SpirvId {
	return b.EmitBitcast(ctx.GetId(BlockContextIdTypeInt), ctx.GetOperandValue(b, op, literal))
}

// GetOperandFloatValue returns the result ID of the value of the given operand as a float.
func (ctx *SpirvBlockContext) GetOperandFloatValue(b *SpvBuilder, op uint32, literal uint32) SpirvId {
	return b.EmitBitcast(ctx.GetId(BlockContextIdTypeFloat), ctx.GetOperandValue(b, op, literal))
}

// TestMask returns a boolean result ID of (val & mask) != 0.
func (ctx *SpirvBlockContext) TestMask(b *SpvBuilder, value SpirvId, mask uint32) SpirvId {
	maskId := b.EmitConstantUint(ctx.GetId(BlockContextIdTypeUint), mask)
	andId := b.EmitBitwiseAnd(ctx.GetId(BlockContextIdTypeUint), value, maskId)
	return b.EmitINotEqual(ctx.GetId(BlockContextIdTypeBool), andId, ctx.GetConstId(ConstIdUint0))
}

// Pack64 combines two 32-bit values into one 64-bit value.
func (ctx *SpirvBlockContext) Pack64(b *SpvBuilder, lo, hi SpirvId) SpirvId {
	typeUint64 := ctx.GetId(BlockContextIdTypeUint64)

	lo64 := b.EmitUConvert(typeUint64, lo)
	hi64 := b.EmitUConvert(typeUint64, hi)
	hiShifted := b.EmitShiftLeftLogical(typeUint64, hi64, ctx.GetConstId(ConstId64Uint32))
	return b.EmitBitwiseOr(typeUint64, lo64, hiShifted)
}

// LoadPushConstantValue loads a value from the push constant at the given index.
func (ctx *SpirvBlockContext) LoadPushConstantValue(b *SpvBuilder, i uint32) SpirvId {
	var valType, ptrType SpirvId
	switch i {
	case PushConstantUserDataAddress:
		valType = ctx.GetId(BlockContextIdPtrPsbUint)
		ptrType = ctx.GetId(BlockContextIdPtrPcPsbUint)
	case PushConstantOnionMemoryBaseAddress, PushConstantGarlicMemoryBaseAddress, PushConstantGdsMemoryBaseAddress:
		valType = ctx.GetId(BlockContextIdTypeUint64)
		ptrType = ctx.GetId(BlockContextIdPtrPcUint64)
	case PushConstantUserSgprCount, PushConstantShaderRsrc2, PushConstantVteControl, PushConstantClipControl, PushConstantImageTableBase,
		PushConstantAddressTranslationBase, PushConstantStorageSwapMask:
		valType = ctx.GetId(BlockContextIdTypeUint)
		ptrType = ctx.GetId(BlockContextIdPtrPcUint)
	case PushConstantVpXScale, PushConstantVpXOffset, PushConstantVpYScale, PushConstantVpYOffset,
		PushConstantVpZScale, PushConstantVpZOffset:
		valType = ctx.GetId(BlockContextIdTypeFloat)
		ptrType = ctx.GetId(BlockContextIdPtrPcFloat)
	default:
		panic(fmt.Sprintf("unknown push constant index %d", i))
	}

	ptr := b.EmitAccessChain(ptrType, ctx.GetId(BlockContextIdPcVar), b.EmitConstantUint(ctx.GetId(BlockContextIdTypeUint), i))
	return b.EmitLoad(valType, ptr)
}

// LoadPsInputParameter loads a pixel shader input parameter.
func (ctx *SpirvBlockContext) LoadPsInputParameter(b *SpvBuilder, i uint32) SpirvId {
	typeV4Float := ctx.GetId(BlockContextIdTypeV4Float)
	control := ctx.Context.(SpirvFragmentShaderContext).PsInputControls[i]
	offset := control & 0x3F
	if match := offset&0x20 == 0; match {
		key := BlockContextIdParamIn0 + SpirvId(i)
		if ctx.Ids[key].Id != 0 {
			return b.EmitLoad(typeV4Float, ctx.GetId(key))
		}
	}

	// No vertex shader match, use default value.
	// Composite constants must follow their scalar constituents in the module;
	// context constants are deferred until after the regular types/constants.
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	idZeroF := b.EmitConstantFloat(typeFloat, 0)
	idOneF := b.EmitConstantFloat(typeFloat, 1)
	defaultValue := (control >> 8) & 3
	switch defaultValue {
	case 0: // 0.0, 0.0, 0.0, 0.0
		return b.EmitConstantComposite(typeV4Float, idZeroF, idZeroF, idZeroF, idZeroF)
	case 1: // 0.0, 0.0, 0.0, 1.0
		return b.EmitConstantComposite(typeV4Float, idZeroF, idZeroF, idZeroF, idOneF)
	case 2: // 1.0, 1.0, 1.0, 0.0
		return b.EmitConstantComposite(typeV4Float, idOneF, idOneF, idOneF, idZeroF)
	case 3: // 1.0, 1.0, 1.0, 1.0
		return b.EmitConstantComposite(typeV4Float, idOneF, idOneF, idOneF, idOneF)
	}

	return ctx.GetId(BlockContextIdTypeZeroVec4)
}

// TranslateAddress translates a PS4 address into a memory buffer address.
func (ctx *SpirvBlockContext) TranslateAddress(b *SpvBuilder, bindingIndex uint32, offset SpirvId) SpirvId {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeUint64 := ctx.GetId(BlockContextIdTypeUint64)

	// Pointers.
	idPtrStorageUint64 := b.EmitTypePointer(spec.SpvStorageStorageBuffer, typeUint64)
	idBufferVar := ctx.GetId(BlockContextIdAddressTranslationBuffer)

	// Slots are relative to the stage range's base in the bind's block.
	base := ctx.LoadPushConstantValue(b, PushConstantAddressTranslationBase)
	idIndex := b.EmitIAdd(typeUint, base, b.EmitConstantUint(typeUint, bindingIndex))
	idBasePtr := b.EmitAccessChain(idPtrStorageUint64, idBufferVar, ctx.GetConstId(ConstIdUint0), idIndex)
	idBase := b.EmitLoad(typeUint64, idBasePtr)

	// Keep an unmapped base null even when the instruction adds an offset.
	// Callers must branch around the physical-memory access in this case.
	isMapped := b.EmitINotEqual(ctx.GetId(BlockContextIdTypeBool), idBase, ctx.GetConstId(ConstId64Uint0))

	return b.EmitSelect(typeUint64, isMapped, b.EmitIAdd(typeUint64, idBase, offset), ctx.GetConstId(ConstId64Uint0))
}

// EmitDebugPrintfLane emits a debug printf only for a specific subgroup lane.
func (ctx *SpirvBlockContext) EmitDebugPrintfLane(b *SpvBuilder, lane uint32, format string, args ...SpirvId) {
	typeUint := ctx.GetId(BlockContextIdTypeUint)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	idLane := b.EmitLoad(typeUint, ctx.GetId(BlockContextIdSubgroupLocalInvocationId))
	isLane := b.EmitIEqual(typeBool, idLane, ctx.GetConstId(ConstIdUint0+SpirvId(lane)))

	thenLabel := b.AllocId()
	mergeLabel := b.AllocId()
	b.EmitSelectionMerge(mergeLabel, spec.SpvSelectionControlNone)
	b.EmitBranchConditional(isLane, thenLabel, mergeLabel)

	b.EmitLabel(thenLabel)
	ctx.EmitDebugPrintf(b, format, args...)
	b.EmitBranch(mergeLabel)

	b.EmitLabel(mergeLabel)
}

// EmitDebugPrintfLane emits a debug printf.
func (ctx *SpirvBlockContext) EmitDebugPrintf(b *SpvBuilder, format string, args ...SpirvId) {
	ins := make([]SpirvId, 0, len(args)+1)
	ins = append(ins, b.EmitString(format))
	ins = append(ins, args...)
	b.EmitExtInst(ctx.GetId(BlockContextIdTypeVoid), ctx.GetId(BlockContextIdTypeDebugPrintf), 1, ins...)
}
