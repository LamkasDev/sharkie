package translation

import (
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// ResolvedImageAccess is a MIMG instruction with the T# (and S# for
// samples) it accesses.
type ResolvedImageAccess struct {
	Instruction *gcnSpec.Instruction
	Kind        ImageAccessKind
	Descriptor  spirvStructs.ImageDescriptor
	Sampler     *spirvStructs.SamplerDescriptor
}

// resolveMIMG reads the T# of a MIMG instruction, and its S# when it samples.
func resolveMIMG(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) ResolvedImageAccess {
	details := instr.Details.(*gcnSpec.MimgDetails)
	start := int(details.Srsrc * 4)
	access := ResolvedImageAccess{
		Instruction: instr,
		Kind:        spirv.MimgAccessKind(details.Op),
		Descriptor:  spirvStructs.NewImageDescriptor(registers[start : start+8]),
	}
	if access.Kind == ImageAccessSample {
		samplerStart := int(details.Ssamp * 4)
		access.Sampler = spirvStructs.NewSamplerDescriptor(registers[samplerStart : samplerStart+4])
	}

	return access
}

// ResolveImageTargets returns the images accessed by the given kind, each once.
func (t *GpuTranslator) ResolveImageTargets(accesses []ResolvedImageAccess, kind ImageAccessKind) ([]*vulkan.VulkanImage, error) {
	seen := map[uintptr]struct{}{}
	var images []*vulkan.VulkanImage
	for _, access := range accesses {
		if access.Kind != kind || access.Descriptor.BaseAddress == 0 {
			continue
		}
		if _, ok := seen[access.Descriptor.BaseAddress]; ok {
			continue
		}
		view, err, _ := t.GetImageView(access.Descriptor, 0, access.Kind != ImageAccessStore)
		if err != nil {
			return nil, err
		}
		seen[access.Descriptor.BaseAddress] = struct{}{}
		images = append(images, view.Image)
	}

	return images, nil
}
