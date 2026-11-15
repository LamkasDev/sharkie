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

// createDescriptorPools creates the shared pipeline layout and the global
// and image descriptor pools, whose sets start as copies of the default set.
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
	t.globalDescriptorPool.SetCopyTemplate([]vk.CopyDescriptorSet{
		descriptorCopy(spirvStructs.GlobalBindingAddressTranslation, 1),
	})

	t.imageDescriptorPool, err = vulkan.CreateDescriptorPool2(t.handles, imageLayout, []vk.DescriptorPoolSize{
		{Type: vk.DescriptorTypeCombinedImageSampler, DescriptorCount: spirvStructs.MaxSampleImageBindingsPerFrame},
		{Type: vk.DescriptorTypeStorageImage, DescriptorCount: spirvStructs.MaxStorageImageBindingsPerFrame},
	}, spirvStructs.MaxSampleImageBindingsPerFrame)
	if err != nil {
		return fmt.Errorf("GpuTranslator: image descriptor pool: %w", err)
	}
	var imageCopies []vk.CopyDescriptorSet
	for _, bindings := range imageBindings {
		imageCopies = append(imageCopies,
			descriptorCopy(bindings.sampled, spirvStructs.MaxStaticBindings),
			descriptorCopy(bindings.storage, spirvStructs.MaxStaticBindings))
	}
	t.imageDescriptorPool.SetCopyTemplate(imageCopies)

	return nil
}

// descriptorCopy copies a whole binding array between sets of one layout.
func descriptorCopy(binding uint32, count uint32) vk.CopyDescriptorSet {
	return vk.CopyDescriptorSet{
		SType:           vk.StructureTypeCopyDescriptorSet,
		SrcBinding:      binding,
		DstBinding:      binding,
		DescriptorCount: count,
	}
}

// initDescriptorSets fills every pool's default sets: the first address
// translation block, and the fallback view of each dimension in every image slot.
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
				Range:  vk.DeviceSize(spirvStructs.AddressTranslationBlockSize),
			}},
		}}, 0, nil)
	}

	// Every set shares the same image infos; only the destination differs.
	sampledInfos := make([][]vk.DescriptorImageInfo, imageDimensionCount)
	storageInfos := make([][]vk.DescriptorImageInfo, imageDimensionCount)
	for dimension, view := range views {
		sampledInfos[dimension] = repeatImageInfo(vk.DescriptorImageInfo{Sampler: sampler, ImageView: view, ImageLayout: vk.ImageLayoutGeneral})
		storageInfos[dimension] = repeatImageInfo(vk.DescriptorImageInfo{ImageView: view, ImageLayout: vk.ImageLayoutGeneral})
	}
	for _, pool := range t.imageDescriptorPool.Pools {
		var writes []vk.WriteDescriptorSet
		for dimension, bindings := range imageBindings {
			writes = append(writes,
				imageArrayWrite(pool.DefaultSet, bindings.sampled, vk.DescriptorTypeCombinedImageSampler, sampledInfos[dimension]),
				imageArrayWrite(pool.DefaultSet, bindings.storage, vk.DescriptorTypeStorageImage, storageInfos[dimension]))
		}
		vk.UpdateDescriptorSets(t.handles.Device, uint32(len(writes)), writes, 0, nil)
	}
}

// repeatImageInfo returns one image info per static binding slot.
func repeatImageInfo(info vk.DescriptorImageInfo) []vk.DescriptorImageInfo {
	infos := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	for i := range infos {
		infos[i] = info
	}

	return infos
}

// imageArrayWrite writes a whole image binding array of a set.
func imageArrayWrite(set vk.DescriptorSet, binding uint32, descriptorType vk.DescriptorType, infos []vk.DescriptorImageInfo) vk.WriteDescriptorSet {
	return vk.WriteDescriptorSet{
		SType:           vk.StructureTypeWriteDescriptorSet,
		DstSet:          set,
		DstBinding:      binding,
		DescriptorCount: uint32(len(infos)),
		DescriptorType:  descriptorType,
		PImageInfo:      infos,
	}
}

// appendImageDescriptorWrites appends writes binding the sampled and/or
// storage view at an array index, using infos[0:2] as their backing storage.
func appendImageDescriptorWrites(writes []vk.WriteDescriptorSet, set vk.DescriptorSet, index uint32, sampledView *vulkan.VulkanImageView, storageView *vulkan.VulkanImageView, sampler vk.Sampler, infos []vk.DescriptorImageInfo) []vk.WriteDescriptorSet {
	if sampledView != nil && sampledView.ImageView != vk.NullImageView {
		infos[0] = vk.DescriptorImageInfo{Sampler: sampler, ImageView: sampledView.ImageView, ImageLayout: vk.ImageLayoutGeneral}
		binding := imageBindings[viewImageDimension(sampledView)].sampled
		writes = append(writes, imageElementWrite(set, binding, index, vk.DescriptorTypeCombinedImageSampler, infos[:1]))
	}
	if storageView != nil && storageView.StorageImageView != vk.NullImageView {
		infos[1] = vk.DescriptorImageInfo{ImageView: storageView.StorageImageView, ImageLayout: vk.ImageLayoutGeneral}
		binding := imageBindings[viewImageDimension(storageView)].storage
		writes = append(writes, imageElementWrite(set, binding, index, vk.DescriptorTypeStorageImage, infos[1:2]))
	}

	return writes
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
