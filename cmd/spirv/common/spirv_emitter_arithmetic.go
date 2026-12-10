package common

import "github.com/LamkasDev/sharkie/cmd/spirv/spec"

// EmitIAdd emits OpIAdd and returns the result ID.
func (b *SpvBuilder) EmitIAdd(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpIAdd, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitIAddCarry emits OpIAddCarry and returns the result ID.
func (b *SpvBuilder) EmitIAddCarry(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpIAddCarry, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitISubBorrow emits OpISubBorrow and returns the result ID.
func (b *SpvBuilder) EmitISubBorrow(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpISubBorrow, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitUMulExtended emits OpUMulExtended, whose result struct holds the low
// and high words of the unsigned product, and returns the result ID.
func (b *SpvBuilder) EmitUMulExtended(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpUMulExtended, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitSMulExtended emits OpSMulExtended, whose result struct holds the low
// and high words of the signed product, and returns the result ID.
func (b *SpvBuilder) EmitSMulExtended(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpSMulExtended, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitISub emits OpISub and returns the result ID.
func (b *SpvBuilder) EmitISub(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpISub, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// noContraction keeps a float result from being fused into an FMA; GCN's
// v_mad/v_mac round the product and the sum separately and positions of
// depth prepasses must match the base pass bit for bit.
func (b *SpvBuilder) noContraction(id SpirvId) {
	b.EmitDecorate(id, spec.SpvDecorationNoContraction)
}

// EmitFAdd emits OpFAdd, never fused with neighbouring operations and
// returns the result ID.
func (b *SpvBuilder) EmitFAdd(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFAdd, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	b.noContraction(id)

	return id
}

// EmitFSub emits OpFSub, never fused with neighbouring operations and
// returns the result ID.
func (b *SpvBuilder) EmitFSub(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFSub, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	b.noContraction(id)

	return id
}

// EmitFNegate emits OpFNegate and returns the result ID.
func (b *SpvBuilder) EmitFNegate(resultType, operand SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFNegate, uint32(resultType), uint32(id), uint32(operand))
	return id
}

// EmitIMul emits OpIMul and returns the result ID.
func (b *SpvBuilder) EmitIMul(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpIMul, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFMul emits OpFMul, never fused with neighbouring operations and
// returns the result ID.
func (b *SpvBuilder) EmitFMul(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFMul, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	b.noContraction(id)

	return id
}

// EmitUDiv emits OpUDiv and returns the result ID.
func (b *SpvBuilder) EmitUDiv(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpUDiv, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitUMod emits OpUMod and returns the result ID.
func (b *SpvBuilder) EmitUMod(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpUMod, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFDiv emits OpFDiv and returns the result ID.
func (b *SpvBuilder) EmitFDiv(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFDiv, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitLogicalOr emits OpLogicalOr and returns the result ID.
func (b *SpvBuilder) EmitLogicalOr(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpLogicalOr, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitLogicalAnd emits OpLogicalAnd and returns the result ID.
func (b *SpvBuilder) EmitLogicalAnd(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpLogicalAnd, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitLogicalNot emits OpLogicalNot and returns the result ID.
func (b *SpvBuilder) EmitLogicalNot(resultType, operand SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpLogicalNot, uint32(resultType), uint32(id), uint32(operand))
	return id
}

// EmitIEqual emits OpIEqual and returns the result ID.
func (b *SpvBuilder) EmitIEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpIEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitBitwiseAnd emits OpBitwiseAnd and returns the result ID.
func (b *SpvBuilder) EmitBitwiseAnd(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitwiseAnd, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitNot emits OpNot and returns the result ID.
func (b *SpvBuilder) EmitNot(resultType, operand SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpNot, uint32(resultType), uint32(id), uint32(operand))
	return id
}

// EmitBitwiseOr emits OpBitwiseOr and returns the result ID.
func (b *SpvBuilder) EmitBitwiseOr(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitwiseOr, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitBitwiseXor emits OpBitwiseOr and returns the result ID.
func (b *SpvBuilder) EmitBitwiseXor(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitwiseXor, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitShiftLeftLogical emits OpShiftLeftLogical and returns the result ID.
func (b *SpvBuilder) EmitShiftLeftLogical(resultType, base, shift SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpShiftLeftLogical, uint32(resultType), uint32(id), uint32(base), uint32(shift))
	return id
}

// EmitShiftRightLogical emits OpShiftRightLogical and returns the result ID.
func (b *SpvBuilder) EmitShiftRightLogical(resultType, base, shift SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpShiftRightLogical, uint32(resultType), uint32(id), uint32(base), uint32(shift))
	return id
}

// EmitShiftRightArithmetic emits OpShiftRightArithmetic and returns the result ID.
func (b *SpvBuilder) EmitShiftRightArithmetic(resultType, base, shift SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpShiftRightArithmetic, uint32(resultType), uint32(id), uint32(base), uint32(shift))
	return id
}

// EmitBitCount emits OpBitCount and returns the result ID.
func (b *SpvBuilder) EmitBitCount(resultType, base SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitCount, uint32(resultType), uint32(id), uint32(base))
	return id
}

// EmitINotEqual emits OpINotEqual and returns the result ID.
func (b *SpvBuilder) EmitINotEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpINotEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitUGreaterThan emits OpUGreaterThan and returns the result ID.
func (b *SpvBuilder) EmitUGreaterThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpUGreaterThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitUGreaterThanEqual emits OpUGreaterThanEqual and returns the result ID.
func (b *SpvBuilder) EmitUGreaterThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpUGreaterThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitULessThan emits OpULessThan and returns the result ID.
func (b *SpvBuilder) EmitULessThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpULessThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitULessThanEqual emits OpULessThan and returns the result ID.
func (b *SpvBuilder) EmitULessThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpULessThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitSLessThan emits OpSLessThan and returns the result ID.
func (b *SpvBuilder) EmitSLessThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpSLessThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitSLessThanEqual emits OpSLessThanEqual and returns the result ID.
func (b *SpvBuilder) EmitSLessThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpSLessThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitBitFieldSExtract emits OpBitFieldSExtract and returns the result ID.
func (b *SpvBuilder) EmitBitFieldSExtract(resultType, base, offset, count SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitFieldSExtract, uint32(resultType), uint32(id), uint32(base), uint32(offset), uint32(count))
	return id
}

// EmitBitFieldUExtract emits OpBitFieldUExtract and returns the result ID.
func (b *SpvBuilder) EmitBitFieldUExtract(resultType, base, offset, count SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitFieldUExtract, uint32(resultType), uint32(id), uint32(base), uint32(offset), uint32(count))
	return id
}

// EmitBitFieldInsert emits OpBitFieldInsert and returns the result ID.
func (b *SpvBuilder) EmitBitFieldInsert(resultType, base, insert, offset, count SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitFieldInsert, uint32(resultType), uint32(id), uint32(base), uint32(insert), uint32(offset), uint32(count))
	return id
}

// EmitBitReverse emits OpBitReverse and returns the result ID.
func (b *SpvBuilder) EmitBitReverse(resultType, base SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpBitReverse, uint32(resultType), uint32(id), uint32(base))
	return id
}

// EmitFOrdEqual emits OpFOrdEqual and returns the result ID.
func (b *SpvBuilder) EmitFOrdEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFOrdEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFUnordEqual emits OpFUnordEqual and returns the result ID.
func (b *SpvBuilder) EmitFUnordEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFUnordEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFUnordNotEqual emits OpFUnordNotEqual and returns the result ID.
func (b *SpvBuilder) EmitFUnordNotEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFUnordNotEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFOrdLessThan emits OpFOrdLessThan and returns the result ID.
func (b *SpvBuilder) EmitFOrdLessThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFOrdLessThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFOrdGreaterThan emits OpFOrdGreaterThan and returns the result ID.
func (b *SpvBuilder) EmitFOrdGreaterThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFOrdGreaterThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFOrdLessThanEqual emits OpFFOrdLessThanEqual and returns the result ID.
func (b *SpvBuilder) EmitFOrdLessThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFOrdLessThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFOrdGreaterThanEqual emits OpFOrdGreaterThanEqual and returns the result ID.
func (b *SpvBuilder) EmitFOrdGreaterThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFOrdGreaterThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFOrdNotEqual emits OpFOrdNotEqual and returns the result ID.
func (b *SpvBuilder) EmitFOrdNotEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFOrdNotEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFUnordLessThan emits OpFUnordLessThan and returns the result ID.
func (b *SpvBuilder) EmitFUnordLessThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFUnordLessThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFUnordGreaterThan emits OpFUnordGreaterThan and returns the result ID.
func (b *SpvBuilder) EmitFUnordGreaterThan(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFUnordGreaterThan, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFUnordLessThanEqual emits OpFUnordLessThanEqual and returns the result ID.
func (b *SpvBuilder) EmitFUnordLessThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFUnordLessThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}

// EmitFUnordGreaterThanEqual emits OpFUnordGreaterThanEqual and returns the result ID.
func (b *SpvBuilder) EmitFUnordGreaterThanEqual(resultType, op1, op2 SpirvId) SpirvId {
	id := b.AllocId()
	b.instr(&b.code, spec.SpvOpFUnordGreaterThanEqual, uint32(resultType), uint32(id), uint32(op1), uint32(op2))
	return id
}
