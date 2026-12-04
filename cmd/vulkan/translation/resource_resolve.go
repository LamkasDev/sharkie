package translation

import (
	"sync"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
)

// resolvePlan is a shader's resource-resolution walk: blocks in reverse
// post-order with only the instructions that update scalar state or access
// resources, so binds skip vector ALU work.
type resolvePlan struct {
	blocks []resolvePlanBlock

	// instructions lists every instruction in reverse post-order.
	instructions []*gcnSpec.Instruction
}

// resolvePlanBlock is one CFG block of a resolve plan.
type resolvePlanBlock struct {
	id           int
	predecessors []int
	instructions []*gcnSpec.Instruction
}

// resolveScratch holds per-resolution register states; blocks without
// instructions share their predecessor's state instead of copying it.
type resolveScratch struct {
	entry    gcnSpec.GcnRegisters
	states   []*gcnSpec.GcnRegisters
	storage  []gcnSpec.GcnRegisters
	resolved []bool
	spills   laneSpills
	shadow   *gpu.DwordBlocks
}

var resolveScratchPool = sync.Pool{New: func() any {
	return new(resolveScratch)
}}

// resolvedAccesses collects the resources shaders access.
type resolvedAccesses struct {
	images  []ResolvedImageAccess
	buffers []ResolvedBufferAccess
	memory  []ResolvedMemoryAccess
}

// getResolvePlan returns the shader's cached resolution plan, building it once.
func getResolvePlan(shader *gcn.GcnShader) *resolvePlan {
	if plan, ok := shader.ResolvePlan.Load().(*resolvePlan); ok {
		return plan
	}
	plan := &resolvePlan{}
	for _, blockId := range shader.Cfg.ReversePostOrderInto(make([]bool, len(shader.Cfg.Blocks)), nil) {
		block := &shader.Cfg.Blocks[blockId]
		planBlock := resolvePlanBlock{id: blockId, predecessors: block.Predecessors}
		for i := range block.Instructions {
			instr := &block.Instructions[i]
			plan.instructions = append(plan.instructions, instr)
			switch instr.Encoding {
			case gcnSpec.EncSOP1, gcnSpec.EncSOP2, gcnSpec.EncSOPC, gcnSpec.EncSOPK,
				gcnSpec.EncSMRD, gcnSpec.EncMIMG, gcnSpec.EncMUBUF, gcnSpec.EncMTBUF:
				planBlock.instructions = append(planBlock.instructions, instr)
			case gcnSpec.EncVOP2, gcnSpec.EncVOP3:
				// SGPR spills move descriptors through VGPR lanes.
				if isLaneInstruction(instr) {
					planBlock.instructions = append(planBlock.instructions, instr)
				}
			}
		}
		plan.blocks = append(plan.blocks, planBlock)
	}
	shader.ResolvePlan.Store(plan)

	return plan
}

// loadEntryRegisters sets registers to a shader's state on entry: its user
// SGPRs from the bind's user data, everything else zero.
func loadEntryRegisters(registers *gcnSpec.GcnRegisters, shader *gcn.GcnShader, userData []uint32) {
	*registers = gcnSpec.GcnRegisters{}
	stageBase := int(spirvStructs.GcnStageToUserDataOffset[shader.Stage])
	if stageBase < len(userData) {
		copy(registers[:16], userData[stageBase:])
	}
}

// resolveResourcesInto walks the shader's plan from the bind's user data,
// loading through shadow, and appends every resolved image, buffer and
// memory access. It may run off the render thread.
func (t *GpuTranslator) resolveResourcesInto(shader *gcn.GcnShader, userData []uint32, shadow *gpu.DwordBlocks, accesses *resolvedAccesses) {
	plan := getResolvePlan(shader)
	scratch := resolveScratchPool.Get().(*resolveScratch)
	defer resolveScratchPool.Put(scratch)
	loadEntryRegisters(&scratch.entry, shader, userData)
	scratch.spills = scratch.spills[:0]
	scratch.shadow = shadow

	n := len(shader.Cfg.Blocks)
	if cap(scratch.states) < n {
		scratch.states = make([]*gcnSpec.GcnRegisters, n)
		scratch.storage = make([]gcnSpec.GcnRegisters, n)
		scratch.resolved = make([]bool, n)
	}
	states, resolved := scratch.states[:n], scratch.resolved[:n]
	clear(resolved)
	for _, block := range plan.blocks {
		// RPO can visit a loop exit before its body. Inherit a predecessor's
		// state, never the state of an unrelated block visited immediately
		// before this one. Ignore backedges not yet evaluated in this pass.
		base := &scratch.entry
		for _, predecessor := range block.predecessors {
			if resolved[predecessor] {
				base = states[predecessor]
				break
			}
		}
		if len(block.instructions) != 0 {
			registers := &scratch.storage[block.id]
			*registers = *base
			for _, instr := range block.instructions {
				t.resolveInstruction(shader, instr, registers, scratch, accesses)
			}
			base = registers
		}
		states[block.id], resolved[block.id] = base, true
	}
	clear(states)
}

// resolveInstruction applies one scalar instruction to registers, or appends
// the resource a memory instruction accesses. A fetch shader call resolves
// the fetch shader's accesses in place; lane moves go through the scratch's
// spills and scalar loads through its shadow.
func (t *GpuTranslator) resolveInstruction(shader *gcn.GcnShader, instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters, scratch *resolveScratch, accesses *resolvedAccesses) {
	if address, ok := swappcTarget(instr, registers); ok {
		for _, fetchInstr := range fetchShaderInstructions(address) {
			if _, ok := swappcTarget(fetchInstr, registers); !ok {
				t.resolveInstruction(shader, fetchInstr, registers, scratch, accesses)
			}
		}
	}
	if applyScalar(shader, instr, registers) || applyLane(instr, registers, &scratch.spills) {
		return
	}

	switch instr.Encoding {
	case gcnSpec.EncSMRD:
		accesses.memory = append(accesses.memory, t.applyAndResolveSMRD(instr, registers, scratch.shadow))
	case gcnSpec.EncMIMG:
		accesses.images = append(accesses.images, resolveMIMG(instr, registers))
	case gcnSpec.EncMUBUF, gcnSpec.EncMTBUF:
		accesses.buffers = append(accesses.buffers, resolveBufferAccess(instr, registers))
	}
}

// resolvedMubufFormats returns the buffer formats of the MUBUF/MTBUF
// accesses, which shader contexts key their translation on.
func resolvedMubufFormats(bufferAccesses []ResolvedBufferAccess) []spirvCommon.SpirvMubufFormat {
	var formats []spirvCommon.SpirvMubufFormat
	if len(bufferAccesses) != 0 {
		// Contexts can outlive this binding, so give them their own storage.
		formats = make([]spirvCommon.SpirvMubufFormat, 0, len(bufferAccesses))
	}
	for _, access := range bufferAccesses {
		switch access.Instruction.Encoding {
		case gcnSpec.EncMUBUF, gcnSpec.EncMTBUF:
			formats = append(formats, spirvCommon.SpirvMubufFormat{
				PC:         uint32(access.Instruction.DwordOffset),
				DataFormat: access.Descriptor.DataFormat,
				NumFormat:  access.Descriptor.NumFormat,
			})
		}
	}

	return formats
}
