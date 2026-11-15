package translation

import (
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// ResolvedBufferAccess is a MUBUF/MTBUF instruction with the V# it accesses.
type ResolvedBufferAccess struct {
	Instruction *gcnSpec.Instruction
	Kind        BufferAccessKind
	Descriptor  spirvStructs.BufferDescriptor
}

// resolveBufferAccess reads the V# of a MUBUF or MTBUF instruction.
func resolveBufferAccess(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) ResolvedBufferAccess {
	var srsrc uint32
	var kind BufferAccessKind
	switch details := instr.Details.(type) {
	case *gcnSpec.MubufDetails:
		srsrc, kind = details.Srsrc, spirv.MubufAccessKind(details.Op)
	case *gcnSpec.MtbufDetails:
		srsrc, kind = details.Srsrc, spirv.MtbufAccessKind(details.Op)
	}
	start := int(srsrc * 4)

	return ResolvedBufferAccess{
		Instruction: instr,
		Kind:        kind,
		Descriptor:  spirvStructs.NewBufferDescriptor(registers[start : start+4]),
	}
}

// ResolveBufferTargets returns the images sharing memory with buffers
// accessed by the given kind, each once.
func (t *GpuTranslator) ResolveBufferTargets(accesses []ResolvedBufferAccess, kind BufferAccessKind) []*vulkan.VulkanImage {
	seen := map[uintptr]struct{}{}
	var images []*vulkan.VulkanImage
	for _, access := range accesses {
		if access.Kind != kind {
			continue
		}
		if _, ok := seen[access.Descriptor.BaseAddress]; ok {
			continue
		}
		t.imageGroupsMutex.Lock()
		group, ok := t.imageGroups[access.Descriptor.BaseAddress]
		t.imageGroupsMutex.Unlock()
		if !ok {
			continue
		}
		seen[access.Descriptor.BaseAddress] = struct{}{}
		images = append(images, group.LeadingImage)
	}

	return images
}
