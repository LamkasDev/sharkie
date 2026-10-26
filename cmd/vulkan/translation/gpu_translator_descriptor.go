package translation

import (
	"fmt"
	"syscall"
	"unsafe"

	gcn2 "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

func (t *GpuTranslator) createDummyTextures() error {
	createDummy := func(addr uintptr, imgType uint32) (*vulkan.VulkanSurface, error) {
		descriptor := spirvStructs.ImageDescriptor{
			BaseAddress: addr,
			Width:       1, Height: 1,
			DataFormat: gcn2.GcnDataFormat8_8_8_8, NumFormat: gcn2.GcnNumFormatUnorm,
			DstSelX: 4, DstSelY: 5, DstSelZ: 6, DstSelW: 7,
			Depth: 1, Pitch: 1,
			Type: uint8(imgType),
		}
		size := vulkan.DescriptorGuestSize(descriptor)
		data, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
		if err != nil {
			return nil, fmt.Errorf("map dummy texture memory: %w", err)
		}
		descriptor.BaseAddress = uintptr(unsafe.Pointer(&data[0]))
		*(*uint32)(unsafe.Pointer(descriptor.BaseAddress)) = 0xFFFF00FF // magenta

		// These fallback textures have host-only backing, outside the guest's
		// direct allocations. Create their views without the guest attachment
		// synchronization performed by GetSurface.
		image, err, _ := t.GetImage(descriptor, 0, true)
		if err != nil {
			return nil, fmt.Errorf("create dummy image: %w", err)
		}
		surface, err := vulkan.CreateSurface(t.handles, vulkan.VulkanSurfaceRequest{Descriptor: descriptor, Image: image})
		if err != nil {
			return nil, fmt.Errorf("create dummy surface: %w", err)
		}
		surface.Address = descriptor.BaseAddress
		t.surfacesMutex.Lock()
		t.surfaces[descriptor.BaseAddress] = surface
		t.surfacesMutex.Unlock()

		return surface, nil
	}

	var surfaces [4]*vulkan.VulkanSurface
	for i, kind := range []uint32{gcn2.GcnImageTypeColor1D, gcn2.GcnImageTypeColor2D, gcn2.GcnImageTypeColor3D, gcn2.GcnImageTypeCubeOrArray} {
		var err error
		surfaces[i], err = createDummy(uintptr(i), kind)
		if err != nil {
			return fmt.Errorf("initialize fallback texture type %d: %w", kind, err)
		}
	}
	surface1D, surface2D, surface3D, surface2DArray := surfaces[0], surfaces[1], surfaces[2], surfaces[3]
	t.defaultSampler = surface2D.Sampler
	t.initDescriptorSets(
		surface2D.ImageView.ImageView,
		surface1D.ImageView.ImageView,
		surface3D.ImageView.ImageView,
		surface2DArray.ImageView.ImageView,
		surface2D.Sampler,
	)

	return nil
}

func (t *GpuTranslator) initDescriptorSets(view2D, view1D, view3D, view2DArray vk.ImageView, sampler vk.Sampler) {
	sampledInfos1D := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	sampledInfos2D := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	storageInfos2D := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	storageInfos1D := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	storageInfos3D := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	storageInfos2DArray := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	sampledInfos3D := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	sampledInfos2DArray := make([]vk.DescriptorImageInfo, spirvStructs.MaxStaticBindings)
	for i := range sampledInfos2D {
		sampledInfos1D[i] = vk.DescriptorImageInfo{Sampler: sampler, ImageView: view1D, ImageLayout: vk.ImageLayoutGeneral}
		sampledInfos2D[i] = vk.DescriptorImageInfo{Sampler: sampler, ImageView: view2D, ImageLayout: vk.ImageLayoutGeneral}
		storageInfos2D[i] = vk.DescriptorImageInfo{ImageView: view2D, ImageLayout: vk.ImageLayoutGeneral}
		storageInfos1D[i] = vk.DescriptorImageInfo{ImageView: view1D, ImageLayout: vk.ImageLayoutGeneral}
		storageInfos3D[i] = vk.DescriptorImageInfo{ImageView: view3D, ImageLayout: vk.ImageLayoutGeneral}
		storageInfos2DArray[i] = vk.DescriptorImageInfo{ImageView: view2DArray, ImageLayout: vk.ImageLayoutGeneral}
		sampledInfos3D[i] = vk.DescriptorImageInfo{Sampler: sampler, ImageView: view3D, ImageLayout: vk.ImageLayoutGeneral}
		sampledInfos2DArray[i] = vk.DescriptorImageInfo{Sampler: sampler, ImageView: view2DArray, ImageLayout: vk.ImageLayoutGeneral}
	}

	for i, pool := range t.globalDescriptorPool.Pools {
		vk.UpdateDescriptorSets(t.handles.Device, 1, []vk.WriteDescriptorSet{
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.GlobalBindingAddressTranslation,
				DstArrayElement: 0,
				DescriptorCount: 1,
				DescriptorType:  vk.DescriptorTypeStorageBuffer,
				PBufferInfo: []vk.DescriptorBufferInfo{{
					Buffer: t.addressTranslationRing.Buffers[i%len(t.addressTranslationRing.Buffers)].Buffer,
					Offset: 0,
					Range:  vk.DeviceSize(spirvStructs.AddressTranslationBlockSize),
				}},
			},
		}, 0, nil)
	}

	for _, pool := range t.imageDescriptorPool.Pools {
		writes := []vk.WriteDescriptorSet{
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingSampledImages1D,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeCombinedImageSampler,
				PImageInfo:      sampledInfos1D,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingSampledImages2D,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeCombinedImageSampler,
				PImageInfo:      sampledInfos2D,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingStorageImages2D,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeStorageImage,
				PImageInfo:      storageInfos2D,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingStorageImages1D,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeStorageImage,
				PImageInfo:      storageInfos1D,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingStorageImages3D,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeStorageImage,
				PImageInfo:      storageInfos3D,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingStorageImages2DArray,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeStorageImage,
				PImageInfo:      storageInfos2DArray,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingSampledImages3D,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeCombinedImageSampler,
				PImageInfo:      sampledInfos3D,
			},
			{
				SType:           vk.StructureTypeWriteDescriptorSet,
				DstSet:          pool.DefaultSet,
				DstBinding:      spirvStructs.ImageBindingSampledImages2DArray,
				DstArrayElement: 0,
				DescriptorCount: spirvStructs.MaxStaticBindings,
				DescriptorType:  vk.DescriptorTypeCombinedImageSampler,
				PImageInfo:      sampledInfos2DArray,
			},
		}
		vk.UpdateDescriptorSets(t.handles.Device, uint32(len(writes)), writes, 0, nil)
	}
}
