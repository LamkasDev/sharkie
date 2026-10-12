package translation

import (
	"maps"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	vk "github.com/goki/vulkan"
)

type resourceBindingScratch struct {
	images  []ResolvedImageAccess
	buffers []ResolvedBufferAccess
	memory  []ResolvedMemoryAccess

	layouts             map[*gcnSpec.Instruction]spirvCommon.ShaderResourceBinding
	imagesByInstr       map[*gcnSpec.Instruction]ResolvedImageAccess
	buffersByInstr      map[*gcnSpec.Instruction]ResolvedBufferAccess
	memoryByInstr       map[*gcnSpec.Instruction]ResolvedMemoryAccess
	addressTranslations []deviceAddressTranslation

	writes      []vk.WriteDescriptorSet
	imageInfos  []vk.DescriptorImageInfo
	bufferInfos [1]vk.DescriptorBufferInfo
}

func (s *resourceBindingScratch) init() {
	if s.layouts != nil {
		return
	}
	s.layouts = make(map[*gcnSpec.Instruction]spirvCommon.ShaderResourceBinding)
	s.imagesByInstr = make(map[*gcnSpec.Instruction]ResolvedImageAccess)
	s.buffersByInstr = make(map[*gcnSpec.Instruction]ResolvedBufferAccess)
	s.memoryByInstr = make(map[*gcnSpec.Instruction]ResolvedMemoryAccess)
}

func (s *resourceBindingScratch) reset() {
	// Drop references to instructions, samplers and descriptor backing slices,
	// retaining only capacities for the next draw.
	clear(s.images)
	clear(s.buffers)
	clear(s.memory)
	clear(s.writes)
	clear(s.imageInfos)
	clear(s.bufferInfos[:])
	s.images = s.images[:0]
	s.buffers = s.buffers[:0]
	s.memory = s.memory[:0]
	s.writes = s.writes[:0]
	s.imageInfos = s.imageInfos[:0]
	s.addressTranslations = s.addressTranslations[:0]
	clear(s.layouts)
	clear(s.imagesByInstr)
	clear(s.buffersByInstr)
	clear(s.memoryByInstr)
}

func (s *resourceBindingScratch) addLayout(layout map[*gcnSpec.Instruction]spirvCommon.ShaderResourceBinding) {
	maps.Copy(s.layouts, layout)
}

func (s *resourceBindingScratch) resolve(t *GpuTranslator, shader *gcn.GcnShader, userData []uint32) []ResolvedBufferAccess {
	start := len(s.buffers)
	s.images, s.buffers, s.memory = t.resolveResourcesInto(shader, userData, s.images, s.buffers, s.memory)
	return s.buffers[start:]
}

func (s *resourceBindingScratch) indexAccesses() {
	for _, access := range s.images {
		s.imagesByInstr[access.Instruction] = access
	}
	for _, access := range s.buffers {
		s.buffersByInstr[access.Instruction] = access
	}
	for _, access := range s.memory {
		s.memoryByInstr[access.Instruction] = access
	}
}

func (s *resourceBindingScratch) bindingAddress(instr *gcnSpec.Instruction, binding spirvCommon.ShaderResourceBinding) uintptr {
	switch binding.Type {
	case spirvCommon.SpirvShaderResourceTypeBuffer:
		return s.buffersByInstr[instr].Descriptor.BaseAddress
	case spirvCommon.SpirvShaderResourceTypeMemory:
		return s.memoryByInstr[instr].BaseAddress
	default:
		return 0
	}
}

func (s *resourceBindingScratch) prepareWrites() {
	count := len(s.layouts)
	if cap(s.writes) < count+1 {
		s.writes = make([]vk.WriteDescriptorSet, 0, count+1)
	}
	if cap(s.imageInfos) < 2*count {
		s.imageInfos = make([]vk.DescriptorImageInfo, 2*count)
	} else {
		s.imageInfos = s.imageInfos[:2*count]
	}
}
