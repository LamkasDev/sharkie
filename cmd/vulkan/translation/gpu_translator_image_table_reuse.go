package translation

import (
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// imageTableSnapshot is the image table range the last bind wrote, with the
// accesses and views it holds. Consecutive draws mostly bind the same
// textures, so an identical bind points at this range instead of writing a
// new one.
type imageTableSnapshot struct {
	valid      bool
	frame      uint64
	generation uint64
	bases      imageTableBases
	accesses   []ResolvedImageAccess
	samplers   []spirvStructs.SamplerDescriptor
	bindings   []spirvCommon.ShaderResourceBinding
	ranges     []imageTableRange
	views      []*vulkan.VulkanImageView
}

// recordImageTable remembers the range a bind wrote when it holds only
// sampled views, or forgets the last one otherwise.
func (t *GpuTranslator) recordImageTable(scratch *resourceBindingScratch, bases imageTableBases) {
	last := &t.lastImageTable
	last.valid = scratch.imagesReusable
	if !last.valid {
		return
	}
	last.frame = t.currentGuestFrame
	last.generation = vulkan.ImageBindingGeneration.Load()
	last.bases = bases
	last.accesses = append(last.accesses[:0], scratch.images...)
	last.bindings = append(last.bindings[:0], scratch.imageBindings...)
	last.ranges = append(last.ranges[:0], scratch.imageRanges...)
	last.views = append(last.views[:0], scratch.imageViews...)

	// Sampler descriptors live in resolver storage reused by later binds.
	last.samplers = last.samplers[:0]
	for _, access := range scratch.images {
		var sampler spirvStructs.SamplerDescriptor
		if access.Sampler != nil {
			sampler = *access.Sampler
		}
		last.samplers = append(last.samplers, sampler)
	}
}

// reuseImageTable returns the last bind's image table bases when this bind
// resolves to the same accesses and every view samples without an upload
// or barrier. Debug dumps always write, so they list every binding.
func (t *GpuTranslator) reuseImageTable(scratch *resourceBindingScratch) (imageTableBases, bool) {
	last := &t.lastImageTable
	if !last.valid || last.frame != t.currentGuestFrame || last.generation != vulkan.ImageBindingGeneration.Load() ||
		len(scratch.images) != len(last.accesses) || t.IsDebugDumpEnabled() {
		return imageTableBases{}, false
	}
	for i, access := range scratch.images {
		if !sameImageAccess(access, last.accesses[i], last.samplers[i]) ||
			scratch.imageBindings[i] != last.bindings[i] || scratch.imageRanges[i] != last.ranges[i] {
			return imageTableBases{}, false
		}
	}
	for _, view := range last.views {
		if view != nil && !view.Image.SampledReadReady(t.currentGuestFrame) {
			return imageTableBases{}, false
		}
	}

	return last.bases, true
}

// sameImageAccess reports whether an access resolves to the recorded one,
// comparing samplers by value.
func sameImageAccess(access, recorded ResolvedImageAccess, recordedSampler spirvStructs.SamplerDescriptor) bool {
	if access.Instruction != recorded.Instruction || access.Kind != recorded.Kind || access.Descriptor != recorded.Descriptor {
		return false
	}
	if (access.Sampler == nil) != (recorded.Sampler == nil) {
		return false
	}

	return access.Sampler == nil || *access.Sampler == recordedSampler
}
