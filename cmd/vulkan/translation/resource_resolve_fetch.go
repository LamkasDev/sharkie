package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
)

// fetchShaderInstructions returns the instructions of the fetch shader at
// address in reverse post-order, or nil when none is loaded there. The
// cached slice is shared and must not be modified.
func fetchShaderInstructions(address uintptr) []*gcnSpec.Instruction {
	if address == 0 {
		return nil
	}
	shader := gpu.GlobalLiverpool.GetShader(gcn.GcnShaderStageFetch, address)
	if shader == nil {
		return nil
	}

	return getResolvePlan(shader).instructions
}

// swappcTarget returns the call target of an S_SWAPPC_B64 instruction, the
// way vertex shaders call their fetch shader.
func swappcTarget(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) (uintptr, bool) {
	if instr.Encoding != gcnSpec.EncSOP1 {
		return 0, false
	}
	details := instr.Details.(*gcnSpec.ScalarDetails)
	if details.Op != gcnSpec.Sop1OpSwappcB64 {
		return 0, false
	}

	return uintptr(registers[details.Src0]) | uintptr(registers[details.Src0+1])<<32, true
}

// GetFetchShaderPC simulates a vertex shader's scalar code up to its fetch
// shader call, loading through shadow and returns the call target or zero
// when it makes none.
func (t *GpuTranslator) GetFetchShaderPC(shader *gcn.GcnShader, userData []uint32, shadow *gpu.DwordBlocks) uintptr {
	var registers gcnSpec.GcnRegisters
	loadEntryRegisters(&registers, shader, userData)

	// The plan keeps only scalar and memory instructions, the ones read here.
	for _, block := range getResolvePlan(shader).blocks {
		for _, instr := range block.instructions {
			if address, ok := swappcTarget(instr, &registers); ok {
				return address
			}
			if !applyScalar(shader, instr, &registers) && instr.Encoding == gcnSpec.EncSMRD {
				t.applyAndResolveSMRD(instr, &registers, shadow)
			}
		}
	}

	return 0
}
