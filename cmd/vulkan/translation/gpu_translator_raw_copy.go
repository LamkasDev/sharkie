package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// rawImageCopy is a compute dispatch that copies a whole color surface's
// guest memory to another address, recorded as a GPU image copy instead.
// Rocket League resolves its scene and bloom targets this way.
type rawImageCopy struct {
	source      *vulkan.VulkanImage
	destination uintptr
}

// detectRawImageCopy returns the raw surface copy a compute-only bind
// performs, or nil when the bind does anything else.
func (t *GpuTranslator) detectRawImageCopy(bind *gpu.LiverpoolBindResources, scratch *resourceBindingScratch) *rawImageCopy {
	if bind.ComputeShader == nil || bind.VertexShader != nil || bind.FragmentShader != nil || bind.GeometryShader != nil {
		return nil
	}
	if len(scratch.images) != 0 || len(scratch.buffers) != 2 {
		return nil
	}

	// Scalar reads of the copy's parameters are fine; other memory isn't.
	for _, access := range scratch.memory {
		if access.Instruction.Encoding != gcnSpec.EncSMRD {
			return nil
		}
	}
	load, store := scratch.buffers[0], scratch.buffers[1]
	if load.Kind == spirvCommon.BufferAccessStore {
		load, store = store, load
	}
	if load.Kind != spirvCommon.BufferAccessLoad || store.Kind != spirvCommon.BufferAccessStore {
		return nil
	}
	vdata, ok := copiedRegister(load.Instruction, store.Instruction)
	if !ok || !isPureCopyShader(bind.ComputeShader, vdata) {
		return nil
	}

	// Both buffers must view the memory identically and cover the whole
	// source surface, which must hold the newest contents on the GPU.
	src, dst := load.Descriptor, store.Descriptor
	if src.Stride == 0 || src.Stride != dst.Stride || src.NumRecords != dst.NumRecords ||
		src.DataFormat != dst.DataFormat || src.NumFormat != dst.NumFormat {
		return nil
	}
	group := t.GetImageByAddress(src.BaseAddress)
	if group == nil {
		return nil
	}
	source := group.LeadingImage
	size := uintptr(src.NumRecords) * uintptr(src.Stride)
	if source == nil || !source.IsSurface(source.GuestMips()) || vulkan.IsDepthFormat(source.ImageFormat) ||
		source.HasSync(source.GuestMips(), vulkan.ImageSyncCpuModified) || size != source.GuestSize {
		return nil
	}
	if dst.BaseAddress < src.BaseAddress+size && src.BaseAddress < dst.BaseAddress+size {
		return nil
	}

	return &rawImageCopy{source: source, destination: dst.BaseAddress}
}

// copiedRegister returns the VGPR a load fills and a store writes back when
// both move one equally sized dword per index.
func copiedRegister(loadInstr, storeInstr *gcnSpec.Instruction) (uint32, bool) {
	load, okLoad := loadInstr.Details.(*gcnSpec.MubufDetails)
	store, okStore := storeInstr.Details.(*gcnSpec.MubufDetails)
	if !okLoad || !okStore || !load.Idxen || !store.Idxen || load.Vdata != store.Vdata || load.Lds {
		return 0, false
	}
	formatCopy := load.Op == gcnSpec.MubufOpLoadFormatX && store.Op == gcnSpec.MubufOpStoreFormatX
	dwordCopy := load.Op == gcnSpec.MubufOpLoadDword && store.Op == gcnSpec.MubufOpStoreDword

	return load.Vdata, formatCopy || dwordCopy
}

// isPureCopyShader reports whether a shader only does scalar and index
// arithmetic besides its two buffer accesses, never overwriting the copied
// register in between.
func isPureCopyShader(shader *gcn.GcnShader, vdata uint32) bool {
	for _, block := range shader.Cfg.Blocks {
		for i := range block.Instructions {
			instr := &block.Instructions[i]
			switch instr.Encoding {
			case gcnSpec.EncSOP1, gcnSpec.EncSOP2, gcnSpec.EncSOPK, gcnSpec.EncSOPC, gcnSpec.EncSOPP,
				gcnSpec.EncSMRD, gcnSpec.EncVOPC, gcnSpec.EncMUBUF:
			case gcnSpec.EncVOP1, gcnSpec.EncVOP2:
				if details, ok := instr.Details.(*gcnSpec.VectorDetails); !ok || details.Vdst == vdata {
					return false
				}
			case gcnSpec.EncVOP3:
				if details, ok := instr.Details.(*gcnSpec.Vop3Details); !ok || details.Vdst == vdata {
					return false
				}
			default:
				return false
			}
		}
	}

	return true
}

// recordRawImageCopy copies the source surface into an image of the same
// layout at the destination, leaving the destination's guest memory to be
// downloaded on CPU access.
func (t *GpuTranslator) recordRawImageCopy(copy *rawImageCopy) {
	descriptor := copy.source.Descriptor
	descriptor.BaseAddress = copy.destination
	image, err, _ := t.GetImage(descriptor, 0, false)
	if err != nil {
		panic(err)
	}
	mips := copy.source.GuestMips()
	if err = copy.source.CopyToImage(t.handles, t.commandBuffer, image, t.currentGuestFrame, mips); err != nil {
		panic(err)
	}

	// The copy's closing barrier already made it visible to later reads.
	image.MarkGpuModified(t.currentGuestFrame, mips)
	image.ClearSync(mips, vulkan.ImageSyncNeedsReadBarrier)
	t.computeWritesVisible = false
}
