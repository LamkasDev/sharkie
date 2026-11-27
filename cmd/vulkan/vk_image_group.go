package vulkan

import (
	"sync"
	"sync/atomic"

	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	vk "github.com/goki/vulkan"
)

// ImageBindingGeneration counts changes that can make a cached image binding
// stale: a group switching its leading image, or a view being replaced.
var ImageBindingGeneration atomic.Uint64

// VulkanImageGroup holds the images aliasing one guest address; one per
// format and layout the guest views it as. The leading image is the one last
// requested; it holds the newest contents of every level the GPU wrote.
type VulkanImageGroup struct {
	Address      uintptr
	GuestSize    uintptr
	Images       map[uint64]*VulkanImage
	LeadingImage *VulkanImage

	SyncLock sync.Mutex
}

// NewVulkanImageGroup returns an empty group tracking a guest range.
func NewVulkanImageGroup(address uintptr, guestSize uintptr) *VulkanImageGroup {
	return &VulkanImageGroup{
		Address:   address,
		GuestSize: guestSize,
		Images:    make(map[uint64]*VulkanImage),
	}
}

// GetImage returns the group's image for a descriptor, creating it on first
// use and makes it the leading image. The image takes over the levels the
// previous leading image held; the descriptor's level is then uploaded if
// guest memory is newer. It also reports whether the image was created.
func (g *VulkanImageGroup) GetImage(handles *VulkanHandles, descriptor spirvStructs.ImageDescriptor, compSwap uint32, isSurface bool, commandBuffer *VulkanCommandBuffer, frame uint64, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) (*VulkanImage, error, bool) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()

	hash := descriptor.ImageHash()
	image, ok := g.Images[hash]
	if !ok {
		var err error
		image, err = CreateImage(handles, VulkanImageRequest{
			Descriptor: descriptor,
			CompSwap:   compSwap,
			IsSurface:  isSurface,
		}, commandBuffer, frame)
		if err != nil {
			return nil, err, false
		}
		g.Images[hash] = image
	}

	// The translator expands memory tracking to the group's new size.
	image.coverLevels(descriptor)
	g.GuestSize = max(g.GuestSize, image.GuestSize)
	mips := DescriptorMips(descriptor)
	if isSurface {
		image.MarkSurface(mips)
	}
	if g.LeadingImage != nil && g.LeadingImage != image {
		g.syncFromLeading(handles, image, commandBuffer, frame, getLinearBuffer)
	}
	g.setLeadingImage(image)
	if image.ShouldUploadToVkImage(mips) {
		if err := image.UploadToVkImage(handles, commandBuffer, getLinearBuffer, frame, mips); err != nil {
			logger.Printf("failed to upload image: %v\n", err)
		}
	}

	return image, nil, !ok
}

// syncFromLeading brings an image up to date with the leading image of
// another format or layout. Compatible formats copy on the GPU; otherwise
// the leading image's GPU writes go through guest memory, from which the
// image's levels then upload as views need them.
func (g *VulkanImageGroup) syncFromLeading(handles *VulkanHandles, image *VulkanImage, commandBuffer *VulkanCommandBuffer, frame uint64, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) {
	leading := g.LeadingImage
	if leading.CanCopyToImage(image) {
		if err := leading.CopyToImage(handles, commandBuffer, image, frame, leading.GuestMips()); err != nil {
			logger.Printf("failed to copy image on GPU: %v\n", err)
		}

		return
	}

	// Equal guest byte sizes do not make color and depth/stencil images
	// compatible, nor do different block layouts.
	if leading.ShouldDownloadFromVkImage() {
		if err := leading.DownloadFromVkImage(handles, commandBuffer, getLinearBuffer, frame); err != nil {
			logger.Printf("failed to download leading image: %v\n", err)
		}
	}
	image.MarkCpuModified(frame, image.AllMips())
}

// Destroy writes the leading image's GPU-only levels back to guest memory
// and defers destroying every image.
func (g *VulkanImageGroup) Destroy(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()

	if g.LeadingImage.ShouldDownloadFromVkImage() {
		if err := g.LeadingImage.DownloadFromVkImage(handles, commandBuffer, getLinearBuffer, frame); err != nil {
			logger.Printf("failed to download leading image: %v\n", err)
		}
	}

	for _, image := range g.Images {
		handles.DeferDestroyImage(image)
	}
	g.Images = nil
	g.setLeadingImage(nil)
}

// MarkCpuModified marks the levels of the group's images whose guest memory
// overlaps a CPU-written range. The group spans its largest image ever seen
// and the guest may reuse the rest for unrelated data written every frame.
func (g *VulkanImageGroup) MarkCpuModified(frame uint64, address, size uintptr) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	for _, image := range g.Images {
		image.MarkCpuModifiedRange(frame, address, size)
	}
}

// ShouldDownloadFromVkImage reports whether CPU reads need the leading image's GPU writes.
func (g *VulkanImageGroup) ShouldDownloadFromVkImage() bool {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	return g.LeadingImage.ShouldDownloadFromVkImage()
}

// DownloadFromVkImage writes the leading image's GPU-modified levels back to guest memory.
func (g *VulkanImageGroup) DownloadFromVkImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64) error {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	return g.LeadingImage.DownloadFromVkImage(handles, commandBuffer, getLinearBuffer, frame)
}

// setLeadingImage makes image the group's leading image, invalidating cached
// bindings when it changes.
func (g *VulkanImageGroup) setLeadingImage(image *VulkanImage) {
	if g.LeadingImage != image {
		ImageBindingGeneration.Add(1)
	}
	g.LeadingImage = image
}
