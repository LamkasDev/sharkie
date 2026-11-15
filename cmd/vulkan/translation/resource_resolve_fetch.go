package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
)

// ParseFetchShaderInstructions returns the fetch shader's instructions in
// reverse post-order; the cached slice is shared and must not be modified.
func ParseFetchShaderInstructions(shader *gcn.GcnShader) []*gcnSpec.Instruction {
	return getResolvePlan(shader).allInstructions
}

func (t *GpuTranslator) GetFetchShaderPC(shader *gcn.GcnShader, userData []uint32) uintptr {
	stageBase := spirvStructs.GcnStageToUserDataOffset[shader.Stage]
	registers := gcnSpec.GcnRegisters{}
	for i := range uint32(16) {
		offset := int(stageBase) + int(i)
		if offset < len(userData) {
			registers[i] = userData[offset]
		}
	}

	// The plan keeps only scalar and memory instructions, the ones read here.
	for _, block := range getResolvePlan(shader).blocks {
		for _, instr := range block.instructions {
			switch instr.Encoding {
			case gcnSpec.EncSOP1:
				applySOP1(shader, instr, &registers)
				details := instr.Details.(*gcnSpec.ScalarDetails)
				if details.Op == gcnSpec.Sop1OpSwappcB64 {
					fetchPCLo := registers[details.Src0]
					fetchPCHi := registers[details.Src0+1]
					return uintptr(fetchPCLo) | (uintptr(fetchPCHi) << 32)
				}
			case gcnSpec.EncSOP2:
				applySOP2(instr, &registers)
			case gcnSpec.EncSOPC:
				applySOPC(instr, &registers)
			case gcnSpec.EncSOPK:
				applySOPK(instr, &registers)
			case gcnSpec.EncSMRD:
				t.applyAndResolveSMRD(instr, &registers)
			}
		}
	}
	return 0
}
