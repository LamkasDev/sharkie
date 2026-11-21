package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// resourceBindingScratch holds one bind's resolved accesses and the bindings
// they map to, reusing capacity across binds.
type resourceBindingScratch struct {
	resolvedAccesses

	// layouts references each bound shader's static layout; the *Bindings
	// slices pair every access with its layout entry (zero when it has none).
	layouts             []map[*gcnSpec.Instruction]spirvCommon.ShaderResourceBinding
	layoutEnds          []resourceAccessCounts
	layoutRanges        []imageTableRange
	imageBindings       []spirvCommon.ShaderResourceBinding
	imageRanges         []imageTableRange
	bufferBindings      []spirvCommon.ShaderResourceBinding
	bufferRanges        []imageTableRange
	memoryBindings      []spirvCommon.ShaderResourceBinding
	memoryRanges        []imageTableRange
	addressTranslations []deviceAddressTranslation

	writes      []vk.WriteDescriptorSet
	imageInfos  []vk.DescriptorImageInfo
	bufferInfos [1]vk.DescriptorBufferInfo

	// imageViews pairs every image access with the view written for it
	// (nil when none was); imagesReusable reports whether the whole image
	// table range was written with sampled views only.
	imageViews     []*vulkan.VulkanImageView
	imagesReusable bool
}

// reset drops references to instructions, samplers and descriptor backing
// slices, retaining only capacities for the next bind.
func (s *resourceBindingScratch) reset() {
	clear(s.images)
	clear(s.buffers)
	clear(s.memory)
	clear(s.layouts)
	s.layoutEnds = s.layoutEnds[:0]
	s.layoutRanges = s.layoutRanges[:0]
	s.imageRanges = s.imageRanges[:0]
	s.bufferRanges = s.bufferRanges[:0]
	s.memoryRanges = s.memoryRanges[:0]
	clear(s.imageBindings)
	clear(s.bufferBindings)
	clear(s.memoryBindings)
	clear(s.writes)
	clear(s.imageInfos)
	clear(s.bufferInfos[:])
	s.images = s.images[:0]
	s.buffers = s.buffers[:0]
	s.memory = s.memory[:0]
	s.layouts = s.layouts[:0]
	s.imageBindings = s.imageBindings[:0]
	s.bufferBindings = s.bufferBindings[:0]
	s.memoryBindings = s.memoryBindings[:0]
	s.writes = s.writes[:0]
	s.imageInfos = s.imageInfos[:0]
	s.addressTranslations = s.addressTranslations[:0]
	clear(s.imageViews)
	s.imageViews = s.imageViews[:0]
	s.imagesReusable = false
}

// resourceAccessCounts marks where one shader's accesses end in each slice.
type resourceAccessCounts struct {
	images, buffers, memory int
}

// addShaderLayout records a bound shader's static layout without copying
// it; an empty binding adds nothing. Each layout follows its shader's
// resolve, so it owns the accesses appended since the previous layout.
func (s *resourceBindingScratch) addShaderLayout(bound boundShader) {
	if bound.shader == nil {
		return
	}
	s.layouts = append(s.layouts, bound.shader.StaticLayout)
	s.layoutRanges = append(s.layoutRanges, stageImageTableRange(bound.shader.GcnShader.Stage))
	s.layoutEnds = append(s.layoutEnds, resourceAccessCounts{len(s.images), len(s.buffers), len(s.memory)})
}

// resolve appends a shader's resolved accesses and returns its buffer accesses.
func (s *resourceBindingScratch) resolve(t *GpuTranslator, shader *gcn.GcnShader, userData []uint32) []ResolvedBufferAccess {
	start := len(s.buffers)
	t.resolveResourcesInto(shader, userData, &s.resolvedAccesses)

	return s.buffers[start:]
}

// indexAccesses pairs every resolved access with its own shader's layout
// entry; accesses without one get a zero binding and are not bound.
func (s *resourceBindingScratch) indexAccesses() {
	var start resourceAccessCounts
	for i, layout := range s.layouts {
		end := s.layoutEnds[i]
		for _, access := range s.images[start.images:end.images] {
			s.imageBindings = append(s.imageBindings, layout[access.Instruction])
			s.imageRanges = append(s.imageRanges, s.layoutRanges[i])
		}
		for _, access := range s.buffers[start.buffers:end.buffers] {
			s.bufferBindings = append(s.bufferBindings, layout[access.Instruction])
			s.bufferRanges = append(s.bufferRanges, s.layoutRanges[i])
		}
		for _, access := range s.memory[start.memory:end.memory] {
			s.memoryBindings = append(s.memoryBindings, layout[access.Instruction])
			s.memoryRanges = append(s.memoryRanges, s.layoutRanges[i])
		}
		start = end
	}

	// Accesses resolved after the last layout have no binding.
	for range s.images[start.images:] {
		s.imageBindings = append(s.imageBindings, spirvCommon.ShaderResourceBinding{})
		s.imageRanges = append(s.imageRanges, imageTableRangeVertex)
	}
	for range s.buffers[start.buffers:] {
		s.bufferBindings = append(s.bufferBindings, spirvCommon.ShaderResourceBinding{})
		s.bufferRanges = append(s.bufferRanges, imageTableRangeVertex)
	}
	for range s.memory[start.memory:] {
		s.memoryBindings = append(s.memoryBindings, spirvCommon.ShaderResourceBinding{})
		s.memoryRanges = append(s.memoryRanges, imageTableRangeVertex)
	}
}

// prepareWrites sizes the descriptor write and image info backing storage
// for every image access plus the address translation block.
func (s *resourceBindingScratch) prepareWrites() {
	count := len(s.images)
	if cap(s.writes) < count+1 {
		s.writes = make([]vk.WriteDescriptorSet, 0, count+1)
	}
	if cap(s.imageInfos) < 2*count {
		s.imageInfos = make([]vk.DescriptorImageInfo, 2*count)
	} else {
		s.imageInfos = s.imageInfos[:2*count]
	}
}

// graphicsStores reports whether the bind's vertex or fragment shaders write
// buffers or storage images. Accesses of unknown kind count as writes.
func (s *resourceBindingScratch) graphicsStores() bool {
	for i, access := range s.buffers {
		if i < len(s.bufferRanges) && s.bufferRanges[i] != imageTableRangeCompute && access.Kind != spirvCommon.BufferAccessLoad {
			return true
		}
	}
	for i, access := range s.images {
		if i < len(s.imageRanges) && s.imageRanges[i] != imageTableRangeCompute && isStorageImageAccess(access.Kind) {
			return true
		}
	}

	return false
}
