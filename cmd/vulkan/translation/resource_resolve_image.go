package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	"github.com/gookit/color"
)

// ResolvedImageAccess is a MIMG instruction with the T# (and S# for
// samples) it accesses.
type ResolvedImageAccess struct {
	Instruction *gcnSpec.Instruction
	Kind        ImageAccessKind
	Descriptor  spirvStructs.ImageDescriptor
	Sampler     *spirvStructs.SamplerDescriptor
}

// Bound reports whether the access has an image: a null address or the
// INVALID data format makes hardware treat the T# as unbound.
func (access ResolvedImageAccess) Bound() bool {
	return access.Descriptor.BaseAddress != 0 && access.Descriptor.DataFormat != gcn.GcnDataFormatInvalid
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

// isStorageImageAccess reports whether an access binds a storage image:
// stores and atomics write the image in place.
func isStorageImageAccess(kind ImageAccessKind) bool {
	return kind == ImageAccessStore || kind == ImageAccessAtomic
}

// ResolveImageTargets returns the views accessed by the given kind, one per
// image level.
func (t *GpuTranslator) ResolveImageTargets(accesses []ResolvedImageAccess, kind ImageAccessKind) []*vulkan.VulkanImageView {
	type target struct {
		address uintptr
		level   uint8
	}
	seen := map[target]struct{}{}
	var views []*vulkan.VulkanImageView
	for _, access := range accesses {
		key := target{access.Descriptor.BaseAddress, access.Descriptor.BaseLevel}
		if access.Kind != kind || !access.Bound() {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		view, err, _ := t.GetImageView(access.Descriptor, 0, !isStorageImageAccess(access.Kind))
		seen[key] = struct{}{}
		if err != nil {
			t.reportUnbindableImage(access, err)
			continue
		}
		views = append(views, view)
	}

	return views
}

// reportUnbindableImage logs, once per address, an image access whose T#
// cannot be bound. Shaders often keep stale descriptors in slots that only
// disabled paths read, which hardware never touches; such accesses get the
// fallback textures instead.
func (t *GpuTranslator) reportUnbindableImage(access ResolvedImageAccess, err error) {
	address := access.Descriptor.BaseAddress
	if _, ok := t.unbindableImages[address]; ok {
		return
	}
	t.unbindableImages[address] = struct{}{}
	logger.Printf("[%s] Binding a fallback for image at dword 0x%X: %v\n", color.Yellow.Sprint("GPU"), access.Instruction.DwordOffset, err)
}
