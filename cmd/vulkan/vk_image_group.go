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

type VulkanImageGroup struct {
	Address      uintptr
	GuestSize    uintptr
	Images       map[uint64]*VulkanImage
	LeadingImage *VulkanImage

	SyncLock sync.Mutex
}

func NewVulkanImageGroup(address uintptr, guestSize uintptr) *VulkanImageGroup {
	return &VulkanImageGroup{
		Address:   address,
		GuestSize: guestSize,
		Images:    make(map[uint64]*VulkanImage),
	}
}

func (g *VulkanImageGroup) GetImage(handles *VulkanHandles, descriptor spirvStructs.ImageDescriptor, compSwap uint32, isSurface bool, commandBuffer *VulkanCommandBuffer, frame uint64, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) (*VulkanImage, error, bool) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()

	// Check if we have existing fitting image.
	hash := descriptor.ViewHash()
	image, ok := g.Images[hash]
	if ok {
		if isSurface {
			image.IsSurface = true
		}
		g.syncImageFromLeading(handles, image, commandBuffer, frame, getLinearBuffer)
		g.setLeadingImage(image)

		return image, nil, false
	}

	// Create new image.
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
	g.syncImageFromLeading(handles, image, commandBuffer, frame, getLinearBuffer)
	g.setLeadingImage(image)

	// Expand guest size (we update memory tracking in gpu_translator_image.go).
	if image.GuestSize > g.GuestSize {
		g.GuestSize = image.GuestSize
	}

	return image, nil, true
}

func (g *VulkanImageGroup) syncImageFromLeading(handles *VulkanHandles, image *VulkanImage, commandBuffer *VulkanCommandBuffer, frame uint64, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error)) {
	// Check if we need to copy.
	if g.LeadingImage == nil || g.LeadingImage == image {
		// First time upload.
		if g.LeadingImage == nil {
			image.MarkCpuModified(frame)
			if image.ShouldUploadToVkImage(frame) {
				if err := image.UploadToVkImage(handles, commandBuffer, getLinearBuffer, frame); err != nil {
					logger.Printf("failed to upload image: %v\n", err)
				}
			}
		}
		return
	}

	// CPU writes may reuse this address for a different texture layout. Decode
	// the backing with the requested descriptor, not the previous image's pitch
	// or tiling, before considering a copy of cached GPU contents. Each image
	// syncs only its base level, so a leading image of another level without
	// GPU writes holds no uploaded copy of this level either.
	stale := g.LeadingImage.FirstDescriptor.BaseLevel != image.FirstDescriptor.BaseLevel && !g.LeadingImage.HasSync(ImageSyncGpuModified)
	if stale || g.LeadingImage.HasSync(ImageSyncCpuModified) {
		image.MarkCpuModified(frame)
		if image.ShouldUploadToVkImage(frame) {
			if err := image.UploadToVkImage(handles, commandBuffer, getLinearBuffer, frame); err != nil {
				logger.Printf("failed to upload image: %v\n", err)
			}
		}
		return
	}

	// Equal guest byte sizes do not make color and depth/stencil images
	// compatible. Resolve incompatible aliases through the guest backing path.
	if g.LeadingImage.CanCopyToImage(image) {
		// Fast GPU copy.
		err := g.LeadingImage.CopyToImage(handles, commandBuffer, image, frame)
		if err != nil {
			logger.Printf("failed to copy image on GPU: %v\n", err)
		}
	} else {
		// Incompatible formats/extents; do CPU roundtrip (evict basically).
		if g.LeadingImage.ShouldDownloadFromVkImage() {
			if err := g.LeadingImage.DownloadFromVkImage(handles, commandBuffer, getLinearBuffer, frame); err != nil {
				logger.Printf("failed to download leading image: %v\n", err)
			}
		}

		image.MarkCpuModified(frame)
		if image.ShouldUploadToVkImage(frame) {
			if err := image.UploadToVkImage(handles, commandBuffer, getLinearBuffer, frame); err != nil {
				logger.Printf("failed to upload image: %v\n", err)
			}
		}
	}
}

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

func (g *VulkanImageGroup) ShouldUploadToVkImage(frame uint64) bool {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	return g.LeadingImage.ShouldUploadToVkImage(frame)
}

// MarkCpuModified marks the group's images whose own guest range overlaps a
// CPU-written range. The group spans its largest image ever seen, and the
// guest may reuse the rest for unrelated data written every frame.
func (g *VulkanImageGroup) MarkCpuModified(frame uint64, address, size uintptr) {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	for _, image := range g.Images {
		if address < image.Address+image.GuestSize && image.Address < address+size {
			image.MarkCpuModified(frame)
		}
	}
}

func (g *VulkanImageGroup) UploadToVkImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, getLinearBuffer func(uintptr) (vk.Buffer, uintptr, error), frame uint64) error {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	return g.LeadingImage.UploadToVkImage(handles, commandBuffer, getLinearBuffer, frame)
}

func (g *VulkanImageGroup) ShouldDownloadFromVkImage() bool {
	g.SyncLock.Lock()
	defer g.SyncLock.Unlock()
	return g.LeadingImage.ShouldDownloadFromVkImage()
}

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
