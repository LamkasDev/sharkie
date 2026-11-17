package translation

import (
	"fmt"
	"strings"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// boundResources is the result of binding one set of resolved accesses.
type boundResources struct {
	// Images written through image stores and through buffer stores.
	storeTargets       []*vulkan.VulkanImage
	storeBufferTargets []*vulkan.VulkanImage

	// The address translation set, or null when nothing was bound, and the
	// bind's image table bases.
	globalSet  vk.DescriptorSet
	imageBases imageTableBases
}

// BindResources translates a draw's or dispatch's shaders and binds the
// resources they access. An open render pass stays open unless binding
// records barriers or transfers, which close it through the command
// buffer's hook.
func (t *GpuTranslator) BindResources(frame uint64, bind *gpu.LiverpoolBindResources) {
	if t.failureProgressBuffer != vk.NullBuffer {
		t.recordFailureProgress(bind)
	}
	t.userDataBuffersMutex.Lock()
	userData, _ := gpu.GetUserDataSnapshot(bind.UserDataHash)
	t.userDataBuffersMutex.Unlock()

	scratch := &t.resourceBinding
	defer scratch.reset()
	t.bindShaders(bind, userData[:], scratch)
	resources, err := t.bindResolvedResources(scratch)
	if err != nil {
		panic(err)
	}
	t.activeComputeStoreTargets = resources.storeTargets
	t.activeComputeStoreBufferTargets = resources.storeBufferTargets
	for _, r := range scratch.layoutRanges {
		t.activeImageBases[r] = resources.imageBases[r]
	}
	t.bindDescriptorSets(frame, resources)
}

// bindShaders resolves each bound shader's resources, translates it for the
// context those resources imply and records its layout.
func (t *GpuTranslator) bindShaders(bind *gpu.LiverpoolBindResources, userData []uint32, scratch *resourceBindingScratch) {
	t.activeVertexShader = boundShader{}
	if shader := bind.VertexShader; shader != nil {
		bind.VertexContext.FetchShaderAddress, bind.VertexContext.FetchShaderInstructions = t.fetchShader(shader, userData)
		bind.VertexContext.MubufFormats = resolvedMubufFormats(scratch.resolve(t, shader, userData))
		t.activeVertexShader = t.bindShader(shader, bind.VertexContext)
	}
	scratch.addShaderLayout(t.activeVertexShader)

	t.activeFragmentShader = boundShader{}
	if shader := bind.FragmentShader; shader != nil {
		bind.FragmentContext.MubufFormats = resolvedMubufFormats(scratch.resolve(t, shader, userData))
		t.activeFragmentShader = t.bindShader(shader, bind.FragmentContext)
	}
	scratch.addShaderLayout(t.activeFragmentShader)

	t.activeGeometryShader = boundShader{}
	if shader := bind.GeometryShader; shader != nil {
		scratch.resolve(t, shader, userData)
		t.activeGeometryShader = t.bindShader(shader, nil)
	}
	scratch.addShaderLayout(t.activeGeometryShader)

	// Graphics binds leave the compute shader bound.
	if shader := bind.ComputeShader; shader != nil {
		bufferAccesses := scratch.resolve(t, shader, userData)
		bind.ComputeContext.MubufFormats = resolvedMubufFormats(bufferAccesses)
		t.handleMetadataClears(shader, bufferAccesses)
		t.activeComputeShader = t.bindShader(shader, bind.ComputeContext)
		scratch.addShaderLayout(t.activeComputeShader)
	}
}

// fetchShader returns the address and instructions of the fetch shader a
// vertex shader calls; both are zero when it calls none.
func (t *GpuTranslator) fetchShader(shader *gcn.GcnShader, userData []uint32) (uintptr, []*gcnSpec.Instruction) {
	address := t.GetFetchShaderPC(shader, userData)

	return address, fetchShaderInstructions(address)
}

// bindDescriptorSets binds the bind's address translation set, or the
// default one when nothing was bound, and the frame's image table for both
// graphics and compute. Texture uploads bind other layouts in between, so
// every bind rebinds both.
func (t *GpuTranslator) bindDescriptorSets(frame uint64, resources boundResources) {
	sets := []vk.DescriptorSet{t.globalDescriptorPool.DefaultSet(frame), t.imageDescriptorPool.DefaultSet(frame)}
	if resources.globalSet != vk.NullDescriptorSet {
		sets[0] = resources.globalSet
	}
	for _, bindPoint := range []vk.PipelineBindPoint{vk.PipelineBindPointGraphics, vk.PipelineBindPointCompute} {
		vk.CmdBindDescriptorSets(t.commandBuffer.CommandBuffer, bindPoint, t.pipelineLayout,
			spirvStructs.DescriptorSetSlotGlobal, uint32(len(sets)), sets, 0, nil)
	}
}

// bindResolvedResources writes descriptor sets for the scratch's resolved
// accesses, synchronizes the images they touch and returns the store targets.
func (t *GpuTranslator) bindResolvedResources(scratch *resourceBindingScratch) (boundResources, error) {
	if len(scratch.images) == 0 && len(scratch.buffers) == 0 && len(scratch.memory) == 0 {
		return boundResources{}, nil
	}
	globalSet, err := t.globalDescriptorPool.Get(t.handles, t.currentGuestFrame)
	if err != nil {
		return boundResources{}, err
	}

	// Write the descriptors of every access paired with a binding.
	scratch.indexAccesses()
	scratch.prepareWrites()
	t.writeAddressTranslationBlock(scratch, globalSet)
	imageBases, tableReserved := t.allocateImageTable(scratch)
	if err = t.writeImageDescriptors(scratch, imageBases, tableReserved); err != nil {
		return boundResources{}, err
	}
	vk.UpdateDescriptorSets(t.handles.Device, uint32(len(scratch.writes)), scratch.writes, 0, nil)
	if logger.LogRenderer {
		t.logBufferBindings(scratch)
	}

	// Buffer loads must see GPU writes to images sharing their memory.
	for _, image := range t.ResolveBufferTargets(scratch.buffers, spirvCommon.BufferAccessLoad) {
		if !image.ShouldDownloadFromVkImage() {
			continue
		}
		if err = image.DownloadFromVkImage(t.handles, t.commandBuffer, t.GetLinearBuffer, t.currentGuestFrame); err != nil {
			return boundResources{}, err
		}
	}

	return boundResources{
		storeTargets:       t.ResolveImageTargets(scratch.images, spirvCommon.ImageAccessStore),
		storeBufferTargets: t.ResolveBufferTargets(scratch.buffers, spirvCommon.BufferAccessStore),
		globalSet:          globalSet,
		imageBases:         imageBases,
	}, nil
}

// writeAddressTranslationBlock fills the next address translation block with
// the device addresses of buffer and memory accesses and queues its write.
func (t *GpuTranslator) writeAddressTranslationBlock(scratch *resourceBindingScratch, set vk.DescriptorSet) {
	ring := t.addressTranslationRing.Get(t.currentGuestFrame)
	block := unsafe.Slice((*uint64)(unsafe.Pointer(&ring.Mapped[t.addressTranslationOffset])), spirvStructs.AddressTranslationBlockEntries)
	t.writeAddressTranslations(block, scratch)
	if logger.LogRenderer {
		var text strings.Builder
		fmt.Fprintf(&text, "[Frame %d] Bound memory slot", t.currentGuestFrame)
		for _, translation := range scratch.addressTranslations {
			fmt.Fprintf(&text, " %d (0x%X->0x%X)", translation.slot, translation.address, block[translation.slot])
		}
		logger.Print(text.String() + ".\n")
	}

	scratch.bufferInfos[0] = vk.DescriptorBufferInfo{
		Buffer: ring.Buffer,
		Offset: vk.DeviceSize(t.addressTranslationOffset),
		Range:  vk.DeviceSize(spirvStructs.AddressTranslationBlockSize),
	}
	scratch.writes = append(scratch.writes, vk.WriteDescriptorSet{
		SType:           vk.StructureTypeWriteDescriptorSet,
		DstSet:          set,
		DstBinding:      spirvStructs.GlobalBindingAddressTranslation,
		DescriptorCount: 1,
		DescriptorType:  vk.DescriptorTypeStorageBuffer,
		PBufferInfo:     scratch.bufferInfos[:],
	})
	t.addressTranslationOffset += spirvStructs.AddressTranslationBlockSize
}

// writeAddressTranslations clears an address translation block and fills
// the slots of buffer and memory accesses with their device addresses.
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

// writeImageDescriptors transitions every bound image access and, when the
// bind reserved table slots, queues its descriptor write. Accesses without a
// usable view get the fallback textures, since their slot holds stale views.
func (t *GpuTranslator) writeImageDescriptors(scratch *resourceBindingScratch, bases imageTableBases, reserved bool) error {
	set := t.imageDescriptorPool.DefaultSet(t.currentGuestFrame)

	// The log line is only built when renderer logging is on.
	var text *strings.Builder
	if logger.LogRenderer {
		text = new(strings.Builder)
		fmt.Fprintf(text, "[Frame %d] Bound image slot", t.currentGuestFrame)
	}
	infoOffset := 0
	for i, access := range scratch.images {
		binding := scratch.imageBindings[i]
		if binding.Type != spirvCommon.SpirvShaderResourceTypeImage {
			continue
		}
		slot := bases[scratch.imageRanges[i]] + binding.BindingIndex
		storage := binding.Kind == spirvCommon.ImageAccessStore
		if !access.Bound() {
			if reserved {
				scratch.writes = appendFallbackImageWrites(scratch.writes, set, slot, t.fallbackViews, t.defaultSampler, !storage)
			}
			continue
		}
		view, sampler, err := t.imageAccessView(access)
		if err != nil {
			t.reportUnbindableImage(access, err)
			if reserved {
				scratch.writes = appendFallbackImageWrites(scratch.writes, set, slot, t.fallbackViews, t.defaultSampler, !storage)
			}
			continue
		}

		// Barriers are recorded even when the table is full.
		var sampledView, storageView *vulkan.VulkanImageView
		if storage {
			view.Image.BarrierComputeStorageWrite(t.commandBuffer)
			storageView = view
		} else {
			view.Image.BarrierSampledRead(t.commandBuffer)
			sampledView = view
		}
		if reserved {
			infos := scratch.imageInfos[infoOffset : infoOffset+2]
			infoOffset += 2
			var written bool
			scratch.writes, written = appendImageDescriptorWrites(scratch.writes, set, slot, sampledView, storageView, sampler, infos)
			if !written {
				scratch.writes = appendFallbackImageWrites(scratch.writes, set, slot, t.fallbackViews, t.defaultSampler, !storage)
			}
		}

		if text != nil {
			descriptor := access.Descriptor
			fmt.Fprintf(text, " %s %d (0x%X/%dx%d fmt=%d numFmt=%d sel=%d,%d,%d,%d)",
				binding.Kind, binding.BindingIndex, descriptor.BaseAddress, descriptor.Width, descriptor.Height,
				descriptor.DataFormat, descriptor.NumFormat,
				descriptor.DstSelX, descriptor.DstSelY, descriptor.DstSelZ, descriptor.DstSelW)
		}
		if t.IsDebugDumpEnabled() {
			t.LogDebug("  Image binding: Slot=%d, Kind=%v, Descriptor=%+v, VulkanFormat=%d", binding.BindingIndex, binding.Kind, access.Descriptor, view.Image.ImageFormat)
			if access.Sampler != nil {
				t.LogDebug("  Sampler binding: Slot=%d, Descriptor=%+v", binding.BindingIndex, *access.Sampler)
			}
		}
	}
	if text != nil {
		logger.Print(text.String() + ".\n")
	}

	return nil
}

// imageAccessView returns the image view and sampler an image access binds.
func (t *GpuTranslator) imageAccessView(access ResolvedImageAccess) (*vulkan.VulkanImageView, vk.Sampler, error) {
	if access.Kind != spirvCommon.ImageAccessSample {
		view, err, _ := t.GetImageView(access.Descriptor, 0, access.Kind != spirvCommon.ImageAccessStore)

		return view, t.defaultSampler, err
	}

	view, err, _ := t.GetImageView(sampledImageDescriptor(access.Descriptor, access.Sampler), 0, true)
	if err != nil {
		return nil, vk.NullSampler, err
	}

	// GCN samplers always carry a compare function; only depth-reference
	// instructions enable comparison.
	op := access.Instruction.Details.(*gcnSpec.MimgDetails).Op
	sampler, err := t.GetSampler(*access.Sampler, isDepthCompareSample(op))

	return view, sampler, err
}

// isDepthCompareSample reports whether a MIMG op samples with a depth reference.
func isDepthCompareSample(op uint32) bool {
	switch op {
	case gcnSpec.MimgOpSampleC, gcnSpec.MimgOpSampleCLz, gcnSpec.MimgOpSampleCO, gcnSpec.MimgOpSampleCLzO,
		gcnSpec.MimgOpGather4CLz, gcnSpec.MimgOpGather4CLzO:
		return true
	default:
		return false
	}
}

// logBufferBindings logs the buffer accesses paired with a binding.
func (t *GpuTranslator) logBufferBindings(scratch *resourceBindingScratch) {
	var text strings.Builder
	fmt.Fprintf(&text, "[Frame %d] Bound buffer slot", t.currentGuestFrame)
	for i, access := range scratch.buffers {
		binding := scratch.bufferBindings[i]
		if binding.Type != spirvCommon.SpirvShaderResourceTypeBuffer || access.Descriptor.BaseAddress == 0 {
			continue
		}
		fmt.Fprintf(&text, " %s %d (0x%X/%d)", binding.Kind, binding.BindingIndex, access.Descriptor.BaseAddress, access.Descriptor.NumRecords)
	}
	logger.Print(text.String() + ".\n")
}
