package spirv

import (
	"slices"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
)

// Rebind returns the shader with its static layout keyed by the instructions
// of shader and fetch, which must parse the same code it was translated
// from. It returns the shader itself when the instructions are already the
// ones it uses, and nil when the instruction lists do not line up.
//
// Static layouts are keyed by instruction pointers, while resource
// resolution walks the instructions of the current parse. A shader or fetch
// shader re-parsed after its memory was rewritten has new instruction
// objects, so a cached translation would otherwise pair none of them.
func (s *SpirvShader) Rebind(shader *GcnShader, fetch []*gcnSpec.Instruction) *SpirvShader {
	if s.GcnShader == shader && slices.Equal(s.FetchInstructions, fetch) {
		return s
	}
	oldMain, newMain := shaderInstructions(s.GcnShader), shaderInstructions(shader)
	if len(oldMain) != len(newMain) || len(s.FetchInstructions) != len(fetch) {
		return nil
	}

	// Identical code parses to the same instruction order.
	remap := make(map[*gcnSpec.Instruction]*gcnSpec.Instruction, len(oldMain)+len(fetch))
	for i, instr := range oldMain {
		remap[instr] = newMain[i]
	}
	for i, instr := range s.FetchInstructions {
		remap[instr] = fetch[i]
	}
	layout := make(SpirvShaderStaticLayout, len(s.StaticLayout))
	for instr, binding := range s.StaticLayout {
		next, ok := remap[instr]
		if !ok {
			return nil
		}
		if binding.Instruction != nil {
			binding.Instruction = remap[binding.Instruction]
		}
		layout[next] = binding
	}

	return &SpirvShader{GcnShader: shader, Code: s.Code, StaticLayout: layout, FetchInstructions: fetch}
}

// shaderInstructions lists a shader's instructions in block order.
func shaderInstructions(shader *GcnShader) []*gcnSpec.Instruction {
	var instructions []*gcnSpec.Instruction
	for i := range shader.Cfg.Blocks {
		block := &shader.Cfg.Blocks[i]
		for j := range block.Instructions {
			instructions = append(instructions, &block.Instructions[j])
		}
	}

	return instructions
}
