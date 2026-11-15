package translation

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"

	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/spirv"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// BindResources resolves and binds a draw's or dispatch's resources. An open
// render pass stays open unless binding records barriers or transfers, which
// close it through the command buffer's hook.
func (t *GpuTranslator) BindResources(frame uint64, bind *gpu.LiverpoolBindResources) {
	if t.failureProgressBuffer != vk.NullBuffer {
		t.recordFailureProgress(bind)
	}

	// Get buffer addresses.
	t.userDataBuffersMutex.Lock()
	userData, _ := gpu.GetUserDataSnapshot(bind.UserDataHash)
	t.userDataBuffersMutex.Unlock()

	// Gather shaders.
	scratch := &t.resourceBinding
	scratch.init()
	defer scratch.reset()
	if bind.VertexShader != nil {
		// Parse fetch shader layout.
		var fetchInstructions []*gcnSpec.Instruction
		fetchShaderAddress := t.GetFetchShaderPC(bind.VertexShader, userData[:])
		if fetchShaderAddress != 0 {
			fetchShader := gpu.GlobalLiverpool.GetShader(gcn.GcnShaderStageFetch, fetchShaderAddress)
			if fetchShader != nil {
				fetchInstructions = ParseFetchShaderInstructions(fetchShader)
			}
		}
		bind.VertexContext.FetchShaderAddress = fetchShaderAddress
		bind.VertexContext.FetchShaderInstructions = fetchInstructions
		bind.VertexContext.MubufFormats = resolvedMubufFormats(scratch.resolve(t, bind.VertexShader, userData[:]))

		vsSpirv, vsKey := t.GetShaderWithContext(bind.VertexShader, bind.VertexContext)
		t.activeVertexShader = vsSpirv
		t.activeVertexShaderKey = vsKey
		scratch.addLayout(vsSpirv.StaticLayout)
	} else {
		t.activeVertexShader = nil
		t.activeVertexShaderKey = spirvCommon.SpirvShaderKey{}
	}
	if bind.FragmentShader != nil {
		bind.FragmentContext.MubufFormats = resolvedMubufFormats(scratch.resolve(t, bind.FragmentShader, userData[:]))
		psSpirv, psKey := t.GetShaderWithContext(bind.FragmentShader, bind.FragmentContext)
		t.activeFragmentShader = psSpirv
		t.activeFragmentShaderKey = psKey
		scratch.addLayout(psSpirv.StaticLayout)
	} else {
		t.activeFragmentShader = nil
		t.activeFragmentShaderKey = spirvCommon.SpirvShaderKey{}
	}
	if bind.GeometryShader != nil {
		scratch.resolve(t, bind.GeometryShader, userData[:])
		gsSpirv, gsKey := t.GetShaderWithContext(bind.GeometryShader, spirvCommon.SpirvShaderContext(nil))
		t.activeGeometryShader = gsSpirv
		t.activeGeometryShaderKey = gsKey
		scratch.addLayout(gsSpirv.StaticLayout)
	} else {
		t.activeGeometryShader = nil
		t.activeGeometryShaderKey = spirvCommon.SpirvShaderKey{}
	}
	if bind.ComputeShader != nil {
		bind.ComputeContext.MubufFormats = resolvedMubufFormats(scratch.resolve(t, bind.ComputeShader, userData[:]))
		t.handleMetadataClears(bind.ComputeShader, scratch.buffers)
		csSpirv, csKey := t.GetShaderWithContext(bind.ComputeShader, bind.ComputeContext)
		t.activeComputeShader = csSpirv
		t.activeComputeShaderKey = csKey
		scratch.addLayout(csSpirv.StaticLayout)
	}

	// Bind resources.
	globalSetToBind := t.globalDescriptorPool.DefaultSet(frame)
	imageSetToBind := t.imageDescriptorPool.DefaultSet(frame)
	storeTargets, storeBufferTargets, activeGlobalSet, activeImageSet, err := t.bindResolvedResources(scratch)
	if err != nil {
		panic(err)
	}
	if activeGlobalSet != vk.NullDescriptorSet {
		globalSetToBind = activeGlobalSet
	}
	if activeImageSet != vk.NullDescriptorSet {
		imageSetToBind = activeImageSet
	}
	t.activeComputeStoreTargets = storeTargets
	t.activeComputeStoreBufferTargets = storeBufferTargets

	vk.CmdBindDescriptorSets(
		t.commandBuffer.CommandBuffer, vk.PipelineBindPointGraphics,
		t.pipelineLayout, spirvStructs.DescriptorSetSlotGlobal,
		2, []vk.DescriptorSet{globalSetToBind, imageSetToBind},
		0, nil,
	)
	vk.CmdBindDescriptorSets(
		t.commandBuffer.CommandBuffer, vk.PipelineBindPointCompute,
		t.pipelineLayout, spirvStructs.DescriptorSetSlotGlobal,
		2, []vk.DescriptorSet{globalSetToBind, imageSetToBind},
		0, nil,
	)
}

// GetBindDescriptorSet resolves compute operands, prepares VkImages and returns a descriptor set to bind.
func (t *GpuTranslator) GetBindDescriptorSet(shaders []*spirv.SpirvShader, userData spirvStructs.UserData) ([]*vulkan.VulkanImage, []*vulkan.VulkanImage, vk.DescriptorSet, vk.DescriptorSet, error) {
	scratch := &t.resourceBinding
	scratch.init()
	defer scratch.reset()
	for _, shader := range shaders {
		scratch.resolve(t, shader.GcnShader, userData[:])
		scratch.addLayout(shader.StaticLayout)
	}
	return t.bindResolvedResources(scratch)
}

func (t *GpuTranslator) bindResolvedResources(scratch *resourceBindingScratch) ([]*vulkan.VulkanImage, []*vulkan.VulkanImage, vk.DescriptorSet, vk.DescriptorSet, error) {
	imageAccesses, bufferAccesses, memoryAccesses := scratch.images, scratch.buffers, scratch.memory
	if len(imageAccesses) == 0 && len(bufferAccesses) == 0 && len(memoryAccesses) == 0 {
		return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, nil
	}

	// Get a descriptor set for each pool.
	activeGlobalSet, err := t.globalDescriptorPool.Get(t.handles, t.currentGuestFrame)
	if err != nil {
		return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
	}
	activeImageSet, err := t.imageDescriptorPool.Get(t.handles, t.currentGuestFrame)
	if err != nil {
		return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
	}

	// Pair accesses with their bindings.
	scratch.indexAccesses()

	// Update address translation buffer.
	ringBuffer := t.addressTranslationRing.Get(t.currentGuestFrame)
	slice := unsafe.Slice((*uint64)(unsafe.Pointer(&ringBuffer.Mapped[t.addressTranslationOffset])), spirvStructs.AddressTranslationBlockEntries)
	t.writeAddressTranslations(slice, scratch)
	var boundText string
	if logger.LogRenderer {
		boundText = fmt.Sprintf("[Frame %d] Bound memory slot", t.currentGuestFrame)
		for _, translation := range scratch.addressTranslations {
			boundText += fmt.Sprintf(" %d (0x%X->0x%X)", translation.slot, translation.address, slice[translation.slot])
		}
	}
	scratch.prepareWrites()
	descriptorWrites := scratch.writes
	scratch.bufferInfos[0] = vk.DescriptorBufferInfo{
		Buffer: ringBuffer.Buffer,
		Offset: vk.DeviceSize(t.addressTranslationOffset),
		Range:  vk.DeviceSize(spirvStructs.AddressTranslationBlockSize),
	}
	descriptorWrites = append(descriptorWrites, vk.WriteDescriptorSet{
		SType:           vk.StructureTypeWriteDescriptorSet,
		DstSet:          activeGlobalSet,
		DstBinding:      spirvStructs.GlobalBindingAddressTranslation,
		DstArrayElement: 0,
		DescriptorCount: 1,
		DescriptorType:  vk.DescriptorTypeStorageBuffer,
		PBufferInfo:     scratch.bufferInfos[:],
	})
	// Save the used length on every exit so reset drops all backing references.
	defer func() { scratch.writes = descriptorWrites }()
	t.addressTranslationOffset += spirvStructs.AddressTranslationBlockSize
	if logger.LogRenderer {
		boundText += ".\n"
		logger.Print(boundText)
	}

	// Bind images to slots.
	if logger.LogRenderer {
		boundText = fmt.Sprintf("[Frame %d] Bound image slot", t.currentGuestFrame)
	}
	imageInfoOffset := 0
	for i, access := range imageAccesses {
		binding := scratch.imageBindings[i]
		if binding.Type != spirvCommon.SpirvShaderResourceTypeImage || access.Descriptor.BaseAddress == 0 {
			continue
		}
		instr := access.Instruction

		// Get image view and sampler.
		descriptor := access.Descriptor
		if access.Kind == spirvCommon.ImageAccessSample {
			descriptor = sampledImageDescriptor(descriptor, access.Sampler)
		}
		view, err, _ := t.GetImageView(descriptor, 0, access.Kind != spirvCommon.ImageAccessStore)
		if err != nil {
			return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
		}
		sampler := t.defaultSampler
		if access.Kind == spirvCommon.ImageAccessSample {
			// The compare function is always present in a GCN sampler.
			// Depth-reference instructions require comparison-enabled samplers.
			op := instr.Details.(*gcnSpec.MimgDetails).Op
			comparison := op == gcnSpec.MimgOpSampleC || op == gcnSpec.MimgOpSampleCLz || op == gcnSpec.MimgOpSampleCO || op == gcnSpec.MimgOpSampleCLzO ||
				op == gcnSpec.MimgOpGather4CLz || op == gcnSpec.MimgOpGather4CLzO
			sampler, err = t.GetSampler(*access.Sampler, comparison)
			if err != nil {
				return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
			}
		}

		// Transition image layout, update descriptor set.
		infos := scratch.imageInfos[imageInfoOffset : imageInfoOffset+2]
		imageInfoOffset += 2
		switch binding.Kind {
		case spirvCommon.ImageAccessLoad, spirvCommon.ImageAccessSample:
			view.Image.BarrierSampledRead(t.commandBuffer)
			descriptorWrites = appendImageDescriptorBindingsWithInfo(descriptorWrites, activeImageSet, binding.BindingIndex, view, nil, sampler, infos)
		case spirvCommon.ImageAccessStore:
			view.Image.BarrierComputeStorageWrite(t.commandBuffer)
			descriptorWrites = appendImageDescriptorBindingsWithInfo(descriptorWrites, activeImageSet, binding.BindingIndex, nil, view, sampler, infos)
		}
		if logger.LogRenderer {
			boundText += fmt.Sprintf(" %s %d (0x%X/%dx%d fmt=%d numFmt=%d sel=%d,%d,%d,%d)",
				binding.Kind, binding.BindingIndex, access.Descriptor.BaseAddress, access.Descriptor.Width, access.Descriptor.Height,
				access.Descriptor.DataFormat, access.Descriptor.NumFormat,
				access.Descriptor.DstSelX, access.Descriptor.DstSelY, access.Descriptor.DstSelZ, access.Descriptor.DstSelW)
		}
		if t.IsDebugDumpEnabled() {
			t.LogDebug("  Image binding: Slot=%d, Kind=%v, Descriptor=%+v, VulkanFormat=%d", binding.BindingIndex, binding.Kind, access.Descriptor, view.Image.ImageFormat)
			if access.Sampler != nil {
				t.LogDebug("  Sampler binding: Slot=%d, Descriptor=%+v", binding.BindingIndex, *access.Sampler)
			}
		}
	}
	vk.UpdateDescriptorSets(t.handles.Device, uint32(len(descriptorWrites)), descriptorWrites, 0, nil)
	if logger.LogRenderer {
		boundText += ".\n"
		logger.Print(boundText)
	}

	// Bind buffers to slots (not really).
	if logger.LogRenderer {
		boundText = fmt.Sprintf("[Frame %d] Bound buffer slot", t.currentGuestFrame)
	}
	for i, access := range bufferAccesses {
		binding := scratch.bufferBindings[i]
		if binding.Type != spirvCommon.SpirvShaderResourceTypeBuffer || access.Descriptor.BaseAddress == 0 {
			continue
		}
		if logger.LogRenderer {
			boundText += fmt.Sprintf(" %s %d (0x%X/%d)", binding.Kind, binding.BindingIndex, access.Descriptor.BaseAddress, access.Descriptor.NumRecords)
		}
	}
	if logger.LogRenderer {
		boundText += ".\n"
		logger.Print(boundText)
	}

	/* for _, shader := range shaders {
		offset := spirvStructs.GcnStageToUserDataOffset[shader.GcnShader.Stage]
		logger.Printf("Using user data for vv: %+v\n", userData[offset:offset+16])
	} */

	// Download accessed buffer images.
	loadBufferTargets, err := t.ResolveBufferTargets(bufferAccesses, spirvCommon.BufferAccessLoad)
	for _, image := range loadBufferTargets {
		if !image.ShouldDownloadFromVkImage() {
			continue
		}
		if err = image.DownloadFromVkImage(t.handles, t.commandBuffer, t.GetLinearBuffer, t.currentGuestFrame); err != nil {
			return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
		}
	}

	// Find out which resources were written to.
	storeTargets, err := t.ResolveImageTargets(imageAccesses, spirvCommon.ImageAccessStore)
	if err != nil {
		return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
	}
	storeBufferTargets, err := t.ResolveBufferTargets(bufferAccesses, spirvCommon.BufferAccessStore)
	if err != nil {
		return nil, nil, vk.NullDescriptorSet, vk.NullDescriptorSet, err
	}

	return storeTargets, storeBufferTargets, activeGlobalSet, activeImageSet, nil
}

func (t *GpuTranslator) writeAddressTranslations(addresses []uint64, scratch *resourceBindingScratch) {
	clear(addresses)
	scratch.addressTranslations = scratch.addressTranslations[:0]
	add := func(binding spirvCommon.ShaderResourceBinding, address uintptr) {
		if binding.Type == spirvCommon.SpirvShaderResourceTypeImage || binding.Instruction == nil || address == 0 {
			return
		}
		scratch.addressTranslations = append(scratch.addressTranslations, deviceAddressTranslation{
			slot: binding.BindingIndex, address: address,
		})
	}
	for i, access := range scratch.buffers {
		add(scratch.bufferBindings[i], access.Descriptor.BaseAddress)
	}
	for i, access := range scratch.memory {
		add(scratch.memoryBindings[i], access.BaseAddress)
	}
	t.translateDeviceAddresses(scratch.addressTranslations, addresses)
}

func appendImageDescriptorBindings(writes []vk.WriteDescriptorSet, set vk.DescriptorSet, index uint32, sampledView *vulkan.VulkanImageView, storageView *vulkan.VulkanImageView, sampler vk.Sampler) []vk.WriteDescriptorSet {
	return appendImageDescriptorBindingsWithInfo(writes, set, index, sampledView, storageView, sampler, make([]vk.DescriptorImageInfo, 2))
}

func appendImageDescriptorBindingsWithInfo(writes []vk.WriteDescriptorSet, set vk.DescriptorSet, index uint32, sampledView *vulkan.VulkanImageView, storageView *vulkan.VulkanImageView, sampler vk.Sampler, infos []vk.DescriptorImageInfo) []vk.WriteDescriptorSet {
	if sampledView != nil && sampledView.ImageView != vk.NullImageView {
		dstBinding := uint32(spirvStructs.ImageBindingSampledImages2D)
		if sampledView.Image != nil {
			switch sampledView.Image.FirstDescriptor.InferredType() {
			case gcn.GcnImageTypeBuffer, gcn.GcnImageTypeColor1D:
				dstBinding = spirvStructs.ImageBindingSampledImages1D
			case gcn.GcnImageTypeColor3D:
				dstBinding = spirvStructs.ImageBindingSampledImages3D
			case gcn.GcnImageTypeCubeOrArray, gcn.GcnImageTypeColor1DArray, gcn.GcnImageTypeColor2DArray, gcn.GcnImageTypeColor2DMsaaArray:
				// Cube and Arrays use 2DArray view type.
				dstBinding = spirvStructs.ImageBindingSampledImages2DArray
			}
		}
		infos[0] = vk.DescriptorImageInfo{
			Sampler:     sampler,
			ImageView:   sampledView.ImageView,
			ImageLayout: vk.ImageLayoutGeneral,
		}
		writes = append(writes, vk.WriteDescriptorSet{
			SType:           vk.StructureTypeWriteDescriptorSet,
			DstSet:          set,
			DstBinding:      dstBinding,
			DstArrayElement: index,
			DescriptorCount: 1,
			DescriptorType:  vk.DescriptorTypeCombinedImageSampler,
			PImageInfo:      infos[:1],
		})
	}
	if storageView != nil && storageView.StorageImageView != vk.NullImageView {
		dstBinding := uint32(spirvStructs.ImageBindingStorageImages2D)
		if storageView.Image != nil {
			switch storageView.Image.FirstDescriptor.InferredType() {
			case gcn.GcnImageTypeBuffer, gcn.GcnImageTypeColor1D:
				dstBinding = spirvStructs.ImageBindingStorageImages1D
			case gcn.GcnImageTypeColor3D:
				dstBinding = spirvStructs.ImageBindingStorageImages3D
			case gcn.GcnImageTypeCubeOrArray, gcn.GcnImageTypeColor1DArray, gcn.GcnImageTypeColor2DArray, gcn.GcnImageTypeColor2DMsaaArray:
				dstBinding = spirvStructs.ImageBindingStorageImages2DArray
			}
		}
		infos[1] = vk.DescriptorImageInfo{
			ImageView:   storageView.StorageImageView,
			ImageLayout: vk.ImageLayoutGeneral,
		}
		writes = append(writes, vk.WriteDescriptorSet{
			SType:           vk.StructureTypeWriteDescriptorSet,
			DstSet:          set,
			DstBinding:      dstBinding,
			DstArrayElement: index,
			DescriptorCount: 1,
			DescriptorType:  vk.DescriptorTypeStorageImage,
			PImageInfo:      infos[1:2],
		})
	}

	return writes
}
