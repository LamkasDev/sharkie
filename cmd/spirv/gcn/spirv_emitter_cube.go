package gcn

import (
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/spirv/spec"
)

func emitCubeOperation(b *SpvBuilder, ctx *SpirvBlockContext, op uint32, x, y, z SpirvId) SpirvId {
	typeFloat := ctx.GetId(BlockContextIdTypeFloat)
	typeBool := ctx.GetId(BlockContextIdTypeBool)
	typeGlsl := ctx.GetId(BlockContextIdTypeGlsl)
	absX := b.EmitExtInst(typeFloat, typeGlsl, spec.SpvGlslOpFAbs, x)
	absY := b.EmitExtInst(typeFloat, typeGlsl, spec.SpvGlslOpFAbs, y)
	absZ := b.EmitExtInst(typeFloat, typeGlsl, spec.SpvGlslOpFAbs, z)

	// Equal magnitudes prefer Z, then Y, then X. Preserve the selected
	// coordinate's sign for CUBEMA; the shader applies abs before reciprocal.
	zMajor := b.EmitLogicalAnd(typeBool, b.EmitFOrdGreaterThanEqual(typeBool, absZ, absX), b.EmitFOrdGreaterThanEqual(typeBool, absZ, absY))
	yMajor := b.EmitFOrdGreaterThanEqual(typeBool, absY, absX)
	var xResult, yResult, zResult SpirvId
	switch op {
	case gcnSpec.Vop3OpCubemaF32:
		major := b.EmitSelect(typeFloat, zMajor, z, b.EmitSelect(typeFloat, yMajor, y, x))
		return b.EmitFMul(typeFloat, major, b.EmitConstantFloat(typeFloat, 2))
	case gcnSpec.Vop3OpCubeidF32:
		zero := b.EmitConstantFloat(typeFloat, 0)
		xResult = b.EmitSelect(typeFloat, b.EmitFOrdLessThan(typeBool, x, zero), b.EmitConstantFloat(typeFloat, 1), zero)
		yResult = b.EmitSelect(typeFloat, b.EmitFOrdLessThan(typeBool, y, zero), b.EmitConstantFloat(typeFloat, 3), b.EmitConstantFloat(typeFloat, 2))
		zResult = b.EmitSelect(typeFloat, b.EmitFOrdLessThan(typeBool, z, zero), b.EmitConstantFloat(typeFloat, 5), b.EmitConstantFloat(typeFloat, 4))
	case gcnSpec.Vop3OpCubescF32:
		zero := b.EmitConstantFloat(typeFloat, 0)
		xResult = b.EmitSelect(typeFloat, b.EmitFOrdLessThan(typeBool, x, zero), z, b.EmitFNegate(typeFloat, z))
		yResult = x
		zResult = b.EmitSelect(typeFloat, b.EmitFOrdLessThan(typeBool, z, zero), b.EmitFNegate(typeFloat, x), x)
	case gcnSpec.Vop3OpCubetcF32:
		xResult = b.EmitFNegate(typeFloat, y)
		yResult = b.EmitSelect(typeFloat, b.EmitFOrdLessThan(typeBool, y, b.EmitConstantFloat(typeFloat, 0)), b.EmitFNegate(typeFloat, z), z)
		zResult = xResult
	default:
		panic("invalid cube operation")
	}

	return b.EmitSelect(typeFloat, zMajor, zResult, b.EmitSelect(typeFloat, yMajor, yResult, xResult))
}
