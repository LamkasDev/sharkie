package translation

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// imageDimension selects the image descriptor arrays matching a view type.
type imageDimension int

const (
	imageDimension1D imageDimension = iota
	imageDimension2D
	imageDimension3D
	imageDimension2DArray
	imageDimensionCount
)

// imageBindings holds the sampled and storage binding of each dimension.
var imageBindings = [imageDimensionCount]struct{ sampled, storage uint32 }{
	imageDimension1D:      {spirvStructs.ImageBindingSampledImages1D, spirvStructs.ImageBindingStorageImages1D},
	imageDimension2D:      {spirvStructs.ImageBindingSampledImages2D, spirvStructs.ImageBindingStorageImages2D},
	imageDimension3D:      {spirvStructs.ImageBindingSampledImages3D, spirvStructs.ImageBindingStorageImages3D},
	imageDimension2DArray: {spirvStructs.ImageBindingSampledImages2DArray, spirvStructs.ImageBindingStorageImages2DArray},
}

// viewImageDimension returns the descriptor arrays a view binds to; views
// without an image default to 2D.
func viewImageDimension(view *vulkan.VulkanImageView) imageDimension {
	if view.Image == nil {
		return imageDimension2D
	}
	switch view.Image.FirstDescriptor.InferredType() {
	case gcn.GcnImageTypeBuffer, gcn.GcnImageTypeColor1D:
		return imageDimension1D
	case gcn.GcnImageTypeColor3D:
		return imageDimension3D
	case gcn.GcnImageTypeCubeOrArray, gcn.GcnImageTypeColor1DArray, gcn.GcnImageTypeColor2DArray, gcn.GcnImageTypeColor2DMsaaArray:
		// Cubes and arrays use 2D array views.
		return imageDimension2DArray
	default:
		return imageDimension2D
	}
}

// imageTableFallbackSlot is the image table slot holding the fallback
// textures; shaders read it for every dimension an image does not have.
const imageTableFallbackSlot = 0

// createDescriptorPools creates the shared pipeline layout, the per-bind
// address translation sets and one image table set per frame slot.
func (t *GpuTranslator) createDescriptorPools() error {
	var globalLayout, imageLayout vk.DescriptorSetLayout
	var err error
	t.pipelineLayout, globalLayout, imageLayout, err = vulkan.CreateStubPipelineLayout(t.handles)
	if err != nil {
		return fmt.Errorf("GpuTranslator: pipeline layout: %w", err)
	}

	t.globalDescriptorPool, err = vulkan.CreateDescriptorPool2(t.handles, globalLayout, []vk.DescriptorPoolSize{
		{Type: vk.DescriptorTypeStorageBuffer, DescriptorCount: spirvStructs.MaxCommandsPerFrame},
	}, spirvStructs.MaxCommandsPerFrame)
	if err != nil {
		return fmt.Errorf("GpuTranslator: global descriptor pool: %w", err)
	}

	// Each pool holds only its default set, which is the frame's image table.
	tableDescriptors := uint32(imageDimensionCount) * spirvStructs.ImageTableSize
	t.imageDescriptorPool, err = vulkan.CreateDescriptorPool2(t.handles, imageLayout, []vk.DescriptorPoolSize{
		{Type: vk.DescriptorTypeCombinedImageSampler, DescriptorCount: tableDescriptors},
		{Type: vk.DescriptorTypeStorageImage, DescriptorCount: tableDescriptors},
	}, 1)
	if err != nil {
		return fmt.Errorf("GpuTranslator: image descriptor pool: %w", err)
	}

	return nil
}

// initDescriptorSets fills every pool's default sets: the first address
// translation block, and the fallback view of each dimension in the image
// tables' fallback slot.
func (t *GpuTranslator) initDescriptorSets(views [imageDimensionCount]vk.ImageView, sampler vk.Sampler) {
	for i, pool := range t.globalDescriptorPool.Pools {
		ring := t.addressTranslationRing.Buffers
		vk.UpdateDescriptorSets(t.handles.Device, 1, []vk.WriteDescriptorSet{{
			SType:           vk.StructureTypeWriteDescriptorSet,
			DstSet:          pool.DefaultSet,
			DstBinding:      spirvStructs.GlobalBindingAddressTranslation,
			DescriptorCount: 1,
			DescriptorType:  vk.DescriptorTypeStorageBuffer,
			PBufferInfo: []vk.DescriptorBufferInfo{{
				Buffer: ring[i%len(ring)].Buffer,
				Range:  vk.DeviceSize(spirvStructs.AddressTranslationBlockAlignment),
			}},
		}}, 0, nil)
	}

	t.fallbackViews = views
	for _, pool := range t.imageDescriptorPool.Pools {
		writes := appendFallbackImageWrites(nil, pool.DefaultSet, imageTableFallbackSlot, views, sampler, true)
		writes = appendFallbackImageWrites(writes, pool.DefaultSet, imageTableFallbackSlot, views, sampler, false)
		vk.UpdateDescriptorSets(t.handles.Device, uint32(len(writes)), writes, 0, nil)
	}
}

// appendFallbackImageWrites appends writes binding each dimension's fallback
// view at a table slot, to the sampled or the storage arrays.
func appendFallbackImageWrites(writes []vk.WriteDescriptorSet, set vk.DescriptorSet, slot uint32, views [imageDimensionCount]vk.ImageView, sampler vk.Sampler, sampled bool) []vk.WriteDescriptorSet {
	for dimension, view := range views {
		bindings := imageBindings[dimension]
		if sampled {
			info := []vk.DescriptorImageInfo{{Sampler: sampler, ImageView: view, ImageLayout: vk.ImageLayoutGeneral}}
			writes = append(writes, imageElementWrite(set, bindings.sampled, slot, vk.DescriptorTypeCombinedImageSampler, info))
		} else {
			info := []vk.DescriptorImageInfo{{ImageView: view, ImageLayout: vk.ImageLayoutGeneral}}
			writes = append(writes, imageElementWrite(set, bindings.storage, slot, vk.DescriptorTypeStorageImage, info))
		}
	}

	return writes
}

// appendImageDescriptorWrites appends writes binding the sampled and/or
// storage view at a table slot, using infos[0:2] as their backing storage.
// It reports false when no write was made because the view is unusable.
func appendImageDescriptorWrites(writes []vk.WriteDescriptorSet, set vk.DescriptorSet, slot uint32, sampledView *vulkan.VulkanImageView, storageView *vulkan.VulkanImageView, sampler vk.Sampler, infos []vk.DescriptorImageInfo) ([]vk.WriteDescriptorSet, bool) {
	if sampledView != nil && sampledView.ImageView != vk.NullImageView {
		infos[0] = vk.DescriptorImageInfo{Sampler: sampler, ImageView: sampledView.ImageView, ImageLayout: vk.ImageLayoutGeneral}
		binding := imageBindings[viewImageDimension(sampledView)].sampled
		return append(writes, imageElementWrite(set, binding, slot, vk.DescriptorTypeCombinedImageSampler, infos[:1])), true
	}
	if storageView != nil && storageView.StorageImageView != vk.NullImageView {
		infos[1] = vk.DescriptorImageInfo{ImageView: storageView.StorageImageView, ImageLayout: vk.ImageLayoutGeneral}
		binding := imageBindings[viewImageDimension(storageView)].storage
		return append(writes, imageElementWrite(set, binding, slot, vk.DescriptorTypeStorageImage, infos[1:2])), true
	}

	return writes, false
}

// imageElementWrite writes one element of an image binding array.
func imageElementWrite(set vk.DescriptorSet, binding, index uint32, descriptorType vk.DescriptorType, info []vk.DescriptorImageInfo) vk.WriteDescriptorSet {
	return vk.WriteDescriptorSet{
		SType:           vk.StructureTypeWriteDescriptorSet,
		DstSet:          set,
		DstBinding:      binding,
		DstArrayElement: index,
		DescriptorCount: 1,
		DescriptorType:  descriptorType,
		PImageInfo:      info,
	}
}
