package gcn

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	vk "github.com/goki/vulkan"
	"go101.org/nstd"
)

func TranslateDepthControl(depthControl reg.DbDepthControl, stencilControl reg.DbStencilControl, stencilRefMask reg.DbStencilrefmask, stencilRefMaskBf reg.DbStencilrefmaskBf, renderControl reg.DbRenderControl) vk.PipelineDepthStencilStateCreateInfo {
	frontState := vk.StencilOpState{
		FailOp:      TranslateStencilOp(stencilControl.Stencilfail()),
		PassOp:      TranslateStencilOp(stencilControl.Stencilzpass()),
		DepthFailOp: TranslateStencilOp(stencilControl.Stencilzfail()),
		CompareOp:   TranslateCompareOp(depthControl.Stencilfunc()),
		CompareMask: stencilRefMask.Stencilmask(),
		WriteMask:   stencilRefMask.Stencilwritemask(),
		Reference:   stencilReference(depthControl.Stencilfunc(), stencilRefMask.Stencilmask(), stencilRefMask.Stenciltestval(), stencilRefMask.Stencilopval(), stencilControl.Stencilfail(), stencilControl.Stencilzpass(), stencilControl.Stencilzfail()),
	}

	backfaceEnable := depthControl.BackfaceEnable()
	var backState vk.StencilOpState
	if backfaceEnable {
		backState = vk.StencilOpState{
			FailOp:      TranslateStencilOp(stencilControl.StencilfailBf()),
			PassOp:      TranslateStencilOp(stencilControl.StencilzpassBf()),
			DepthFailOp: TranslateStencilOp(stencilControl.StencilzfailBf()),
			CompareOp:   TranslateCompareOp(depthControl.StencilfuncBf()),
			CompareMask: stencilRefMaskBf.StencilmaskBf(),
			WriteMask:   stencilRefMaskBf.StencilwritemaskBf(),
			Reference:   stencilReference(depthControl.StencilfuncBf(), stencilRefMaskBf.StencilmaskBf(), stencilRefMaskBf.StenciltestvalBf(), stencilRefMaskBf.StencilopvalBf(), stencilControl.StencilfailBf(), stencilControl.StencilzpassBf(), stencilControl.StencilzfailBf()),
		}
	} else {
		backState = frontState
	}

	// Draw performs an explicit Vulkan stencil clear. The guest clear draw
	// must not subsequently replace that value with its stencil reference.
	if renderControl.StencilClearEnable() {
		frontState.WriteMask = 0
		backState.WriteMask = 0
	}
	zfunc := depthControl.Zfunc()
	depthWriteEnable := depthControl.ZWriteEnable() && !renderControl.DepthClearEnable()

	return vk.PipelineDepthStencilStateCreateInfo{
		SType:                 vk.StructureTypePipelineDepthStencilStateCreateInfo,
		DepthTestEnable:       vk.Bool32(nstd.Btoi(depthControl.ZEnable())),
		DepthWriteEnable:      vk.Bool32(nstd.Btoi(depthWriteEnable)),
		DepthCompareOp:        TranslateCompareOp(zfunc),
		DepthBoundsTestEnable: vk.Bool32(nstd.Btoi(depthControl.DepthBoundsEnable())),
		StencilTestEnable:     vk.Bool32(nstd.Btoi(depthControl.StencilEnable())),
		Front:                 frontState,
		Back:                  backState,
	}
}

func stencilReference(compare, mask, testValue, opValue, fail, pass, depthFail uint32) uint32 {
	// GCN has separate test and operation values; Vulkan shares one reference.
	// Consider only operations reachable through the stencil comparison.
	ops := []uint32{fail, pass, depthFail}
	if compare == 7 { // ALWAYS.
		ops = ops[1:]
	} else if compare == 0 { // NEVER.
		ops = ops[:1]
	}
	usesOpValue := false
	for _, op := range ops {
		if op == 4 { // STENCIL_REPLACE_OP.
			usesOpValue = true
		}
		if op == 3 && testValue != opValue { // STENCIL_REPLACE_TEST.
			return testValue
		}
		if op == 2 && opValue != 0xFF { // STENCIL_ONES.
			return testValue
		}
	}

	// Preserve comparisons when they depend on the reference. Mixed replacement
	// values need a separate emulation path, so retain the test reference there.
	if usesOpValue && (compare == 0 || compare == 7 || testValue&mask == opValue&mask) {
		return opValue
	}

	return testValue
}

// Depth and stencil compare functions (FRAG_*/REF_*).
const (
	CompareOpNever          = 0
	CompareOpLess           = 1
	CompareOpEqual          = 2
	CompareOpLessOrEqual    = 3
	CompareOpGreater        = 4
	CompareOpNotEqual       = 5
	CompareOpGreaterOrEqual = 6
	CompareOpAlways         = 7
)

var compareOps = [...]struct {
	name string
	op   vk.CompareOp
}{
	CompareOpNever:          {"NEVER", vk.CompareOpNever},
	CompareOpLess:           {"LESS", vk.CompareOpLess},
	CompareOpEqual:          {"EQUAL", vk.CompareOpEqual},
	CompareOpLessOrEqual:    {"LEQUAL", vk.CompareOpLessOrEqual},
	CompareOpGreater:        {"GREATER", vk.CompareOpGreater},
	CompareOpNotEqual:       {"NOTEQUAL", vk.CompareOpNotEqual},
	CompareOpGreaterOrEqual: {"GEQUAL", vk.CompareOpGreaterOrEqual},
	CompareOpAlways:         {"ALWAYS", vk.CompareOpAlways},
}

// TranslateCompareOp maps a compare function to Vulkan, treating unknown
// values as ALWAYS.
func TranslateCompareOp(op uint32) vk.CompareOp {
	if op < uint32(len(compareOps)) {
		return compareOps[op].op
	}

	return vk.CompareOpAlways
}

// CompareOpName returns the register name of a compare function for logs.
func CompareOpName(op uint32) string {
	if op < uint32(len(compareOps)) {
		return compareOps[op].name
	}

	return fmt.Sprintf("UNKNOWN(%d)", op)
}

func TranslateStencilOp(op uint32) vk.StencilOp {
	switch op {
	case 0: // STENCIL_KEEP
		return vk.StencilOpKeep
	case 1: // STENCIL_ZERO
		return vk.StencilOpZero
	case 2: // STENCIL_ONES
		return vk.StencilOpReplace // No Oned, Replace with 0xFF? Vulkan StencilOpReplace uses reference.
	case 3: // STENCIL_REPLACE_TEST
		return vk.StencilOpReplace
	case 4: // STENCIL_REPLACE_OP
		return vk.StencilOpReplace
	case 5: // STENCIL_ADD_CLAMP
		return vk.StencilOpIncrementAndClamp
	case 6: // STENCIL_SUB_CLAMP
		return vk.StencilOpDecrementAndClamp
	case 7: // STENCIL_INVERT
		return vk.StencilOpInvert
	case 8: // STENCIL_ADD_WRAP
		return vk.StencilOpIncrementAndWrap
	case 9: // STENCIL_SUB_WRAP
		return vk.StencilOpDecrementAndWrap
	default:
		return vk.StencilOpKeep
	}
}

// TranslateGcnDepthFormat maps GCN depth formats to Vulkan VkFormat and byte size.
func TranslateGcnDepthFormat(dataFormat uint8) (vk.Format, uint32) {
	// TODO: finish checking format support.
	switch dataFormat {
	case 0:
		return vk.FormatUndefined, 0
	default:
		return vk.FormatD32SfloatS8Uint, 4
	}

	switch dataFormat {
	case 0:
		return vk.FormatUndefined, 0
	case 1: // Z_16: 16-bit UNORM depth surface.
		return vk.FormatD16UnormS8Uint, 2
	case 2: // Z_24: 24-bit UNORM depth surface.
		return vk.FormatD24UnormS8Uint, 3
	case 3: // Z_32_FLOAT: 32-bit FLOAT depth surface.
		return vk.FormatD32SfloatS8Uint, 4
	}

	panic(fmt.Sprintf("unhandled data format %d", dataFormat))
}
