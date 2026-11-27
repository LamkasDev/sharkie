package vulkan

import (
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/structs"
	vk "github.com/goki/vulkan"
)

// ImageSyncFlags record how a mip level relates to its guest memory and
// whether its last writes still need a barrier before shaders read them.
type ImageSyncFlags uint8

const (
	ImageSyncGpuModified      ImageSyncFlags = 1 << 0
	ImageSyncCpuModified      ImageSyncFlags = 1 << 1
	ImageSyncNeedsReadBarrier ImageSyncFlags = 1 << 3
)

// imageMip is one mip level's synchronization state and its last barrier.
// Surface levels are render targets; they are never uploaded on their own
// and their GPU writes do not trap CPU access.
type imageMip struct {
	sync    ImageSyncFlags
	surface bool
	layout  vk.ImageLayout
	access  vk.AccessFlags
	stage   vk.PipelineStageFlags
}

// newImageMips returns the state of an image's levels before their first barrier.
func newImageMips(levels uint32, sync ImageSyncFlags) []imageMip {
	mips := make([]imageMip, levels)
	for i := range mips {
		mips[i] = imageMip{
			sync:   sync,
			layout: vk.ImageLayoutUndefined,
			stage:  vk.PipelineStageFlags(vk.PipelineStageTopOfPipeBit),
		}
	}

	return mips
}

// MipRange is a run of consecutive mip levels.
type MipRange struct {
	Base  uint32
	Count uint32
}

// SingleMip returns the range of one mip level.
func SingleMip(level uint32) MipRange {
	return MipRange{Base: level, Count: 1}
}

// DescriptorMips returns the levels a descriptor's view binds; only its base level.
func DescriptorMips(descriptor spirvStructs.ImageDescriptor) MipRange {
	return SingleMip(uint32(descriptor.BaseLevel))
}

// End returns the level after the range.
func (mips MipRange) End() uint32 {
	return mips.Base + mips.Count
}

// Mips returns the levels the view binds.
func (view *VulkanImageView) Mips() MipRange {
	return DescriptorMips(view.Descriptor)
}

// AllMips returns every level of the image.
func (image *VulkanImage) AllMips() MipRange {
	return MipRange{Count: uint32(len(image.Mips))}
}

// GuestMips returns the levels backed by tracked guest memory; up to the
// deepest level a view declared. Deeper levels of the Vulkan chain are
// never synchronized with the guest.
func (image *VulkanImage) GuestMips() MipRange {
	return image.clampMips(MipRange{Count: uint32(image.Descriptor.LastLevel) + 1})
}

// clampMips limits a range to the image's levels.
func (image *VulkanImage) clampMips(mips MipRange) MipRange {
	end := min(mips.End(), uint32(len(image.Mips)))
	base := min(mips.Base, end)

	return MipRange{Base: base, Count: end - base}
}

// HasSync reports whether any level of the range has a sync flag.
func (image *VulkanImage) HasSync(mips MipRange, flag ImageSyncFlags) bool {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		if image.Mips[level].sync&flag != 0 {
			return true
		}
	}

	return false
}

// SetSync sets a sync flag on the levels of the range.
func (image *VulkanImage) SetSync(mips MipRange, flag ImageSyncFlags) {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		image.Mips[level].sync |= flag
	}
}

// ClearSync clears a sync flag on the levels of the range.
func (image *VulkanImage) ClearSync(mips MipRange, flag ImageSyncFlags) {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		image.Mips[level].sync &^= flag
	}
}

// IsSurface reports whether any level of the range is a render target.
func (image *VulkanImage) IsSurface(mips MipRange) bool {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		if image.Mips[level].surface {
			return true
		}
	}

	return false
}

// MarkSurface marks the levels of the range as render targets.
func (image *VulkanImage) MarkSurface(mips MipRange) {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		image.Mips[level].surface = true
	}
}

// MarkCpuModified marks the levels of the range newer in guest memory. The
// fault handler that reports CPU writes owns the page protection meanwhile.
func (image *VulkanImage) MarkCpuModified(frame uint64, mips MipRange) {
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		image.Mips[level].sync = image.Mips[level].sync&^ImageSyncGpuModified | ImageSyncCpuModified
	}
}

// MarkCpuModifiedRange marks the guest-backed levels whose memory overlaps a
// CPU-written range.
func (image *VulkanImage) MarkCpuModifiedRange(frame uint64, address, size uintptr) {
	guest := image.GuestMips()
	for level := guest.Base; level < guest.End(); level++ {
		start, end := image.mipGuestRange(level)
		if address < end && start < address+size {
			image.MarkCpuModified(frame, SingleMip(level))
		}
	}
}

// mipGuestRange returns the guest addresses a level's layers occupy.
func (image *VulkanImage) mipGuestRange(level uint32) (uintptr, uintptr) {
	layout := image.Layouts[level]
	start := image.Address + uintptr(layout.Offset)

	return start, start + uintptr(max(layout.Size, layout.LayerSize*int(image.tiledLayerCount())))
}

// MarkGpuModified marks the levels of the range newer on the GPU, needing a
// read barrier. CPU access then traps while any non-surface level is.
func (image *VulkanImage) MarkGpuModified(frame uint64, mips MipRange) {
	trapped := image.guestStale()
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		image.Mips[level].sync = image.Mips[level].sync&^ImageSyncCpuModified | ImageSyncGpuModified | ImageSyncNeedsReadBarrier
	}
	if !trapped && image.guestStale() {
		structs.GlobalMemoryManager.UpdateTraps(image.Address, image.GuestSize, 0) // PROT_NONE
	}
}

// MarkSynced marks the levels of the range equal to guest memory. Once no
// non-surface level is newer on the GPU, CPU reads stop trapping and only
// writes do.
func (image *VulkanImage) MarkSynced(frame uint64, mips MipRange) {
	changed := false
	mips = image.clampMips(mips)
	for level := mips.Base; level < mips.End(); level++ {
		if image.Mips[level].sync&(ImageSyncCpuModified|ImageSyncGpuModified) != 0 {
			image.Mips[level].sync &^= ImageSyncCpuModified | ImageSyncGpuModified
			changed = true
		}
	}
	if changed && !image.guestStale() && image.hasTexture() {
		structs.GlobalMemoryManager.UpdateTraps(image.Address, image.GuestSize, 1) // PROT_READ
	}
}

// guestStale reports whether a non-surface level is newer on the GPU than
// in guest memory, so CPU reads must trap and download it first.
func (image *VulkanImage) guestStale() bool {
	for _, mip := range image.Mips {
		if !mip.surface && mip.sync&ImageSyncGpuModified != 0 {
			return true
		}
	}

	return false
}

// hasTexture reports whether any level is not a render target, so guest
// memory traps apply to the image.
func (image *VulkanImage) hasTexture() bool {
	for _, mip := range image.Mips {
		if !mip.surface {
			return true
		}
	}

	return false
}
