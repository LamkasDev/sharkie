package vulkan

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	gcn2 "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

type ImageSyncFlags uint8

const (
	ImageSyncGpuModified      ImageSyncFlags = 1 << 0
	ImageSyncCpuModified      ImageSyncFlags = 1 << 1
	ImageSyncNeedsReadBarrier ImageSyncFlags = 1 << 3
)

func (image *VulkanImage) HasSync(flag ImageSyncFlags) bool {
	return image.SyncFlags&flag != 0
}

func (image *VulkanImage) SetSync(flag ImageSyncFlags) {
	image.SyncFlags |= flag
}

func (image *VulkanImage) ClearSync(flag ImageSyncFlags) {
	image.SyncFlags &^= flag
}

func (image *VulkanImage) MarkCpuModified(frame uint64) {
	if image.HasSync(ImageSyncCpuModified) {
		return
	}
	image.SetSync(ImageSyncCpuModified)
	image.ClearSync(ImageSyncGpuModified)
}

func (image *VulkanImage) MarkGpuModified(frame uint64) {
	image.SetSync(ImageSyncNeedsReadBarrier)
	if image.HasSync(ImageSyncGpuModified) {
		return
	}
	image.SetSync(ImageSyncGpuModified)
	image.ClearSync(ImageSyncCpuModified)
	if !image.IsSurface {
		structs.GlobalMemoryManager.UpdateTraps(image.Address, image.GuestSize, 0) // PROT_NONE
	}
}

func (image *VulkanImage) MarkSynced(frame uint64) {
	if !image.HasSync(ImageSyncCpuModified) && !image.HasSync(ImageSyncGpuModified) {
		return
	}
	image.ClearSync(ImageSyncCpuModified | ImageSyncGpuModified)
	if !image.IsSurface {
		structs.GlobalMemoryManager.UpdateTraps(image.Address, image.GuestSize, 1) // PROT_READ
	}
}

type VulkanImage struct {
	Address  uintptr
	Image    vk.Image
	ImageMem vk.DeviceMemory

	FirstDescriptor spirvStructs.ImageDescriptor
	ImageFormat     vk.Format
	ImageAspect     vk.ImageAspectFlags
	ImageUsage      vk.ImageUsageFlags

	ImageLayout vk.ImageLayout
	ImageAccess vk.AccessFlags
	ImageStage  vk.PipelineStageFlags

	IsSurface bool
	Layouts   []MipLayout
	GuestSize uintptr

	// The Vulkan image's mip levels and array layers.
	MipLevels   uint32
	ArrayLayers uint32

	SyncFlags ImageSyncFlags
	SyncLock  sync.Mutex
}

type VulkanImageRequest struct {
	Descriptor spirvStructs.ImageDescriptor
	CompSwap   uint32
	IsSurface  bool
}

// CreateImage creates a device-local Vulkan image for a guest descriptor
// with the usage its format supports, and transitions it to its working layout.
func CreateImage(handles *VulkanHandles, request VulkanImageRequest, commandBuffer *VulkanCommandBuffer, frame uint64) (*VulkanImage, error) {
	format, _ := gcn.TranslateGcnFormat(request.Descriptor.DataFormat, request.Descriptor.NumFormat, request.CompSwap)
	usage := initialImageUsage(request.Descriptor, format)
	usage.flags = filterSupportedImageUsage(handles, format, usage.flags)
	image := &VulkanImage{
		Address:         request.Descriptor.BaseAddress,
		FirstDescriptor: request.Descriptor,
		ImageFormat:     format,
		ImageLayout:     vk.ImageLayoutUndefined,
		ImageAspect:     usage.aspect,
		ImageUsage:      usage.flags,
		ImageAccess:     vk.AccessFlags(vk.AccessNone),
		ImageStage:      vk.PipelineStageFlags(vk.PipelineStageTopOfPipeBit),
		IsSurface:       request.IsSurface,
		Layouts:         computeMipLayouts(request.Descriptor, mipLevelCount(request.Descriptor)),
		GuestSize:       DescriptorGuestSize(request.Descriptor),
	}
	pinner := runtime.Pinner{}
	pinner.Pin(image)
	if len(image.Layouts) > 0 {
		pinner.Pin(&image.Layouts[0])
	}
	defer pinner.Unpin()

	createInfo := imageCreateInfo(request.Descriptor, format, usage.flags, uint32(len(image.Layouts)))
	image.MipLevels, image.ArrayLayers = createInfo.MipLevels, createInfo.ArrayLayers
	if err := NewError(vk.CreateImage(handles.Device, createInfo, nil, &image.Image)); err != nil {
		return nil, err
	}
	priority := MemoryPriorityTexture
	if request.IsSurface {
		priority = MemoryPriorityGpuWritten
	}
	if err := image.allocateMemory(handles, priority); err != nil {
		return nil, err
	}
	err := RunWithCommandBuffer(handles.GraphicsQueue, handles, func(commandBuffer *VulkanCommandBuffer) {
		ImageBarrier(commandBuffer, image, usage.layout, usage.access, vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit), usage.aspect)
	}, frame)
	if err != nil {
		return nil, err
	}

	return image, nil
}

// imageUsage is an image's usage, aspect and the layout and access it is
// kept in.
type imageUsage struct {
	flags  vk.ImageUsageFlags
	aspect vk.ImageAspectFlags
	layout vk.ImageLayout
	access vk.AccessFlags
}

// initialImageUsage returns the usage a color or depth image of a format
// wants before device support is checked.
func initialImageUsage(descriptor spirvStructs.ImageDescriptor, format vk.Format) imageUsage {
	if IsDepthFormat(format) {
		return imageUsage{
			flags:  vk.ImageUsageFlags(vk.ImageUsageDepthStencilAttachmentBit | vk.ImageUsageSampledBit | vk.ImageUsageTransferSrcBit | vk.ImageUsageTransferDstBit),
			aspect: vk.ImageAspectFlags(vk.ImageAspectDepthBit | vk.ImageAspectStencilBit),
			layout: vk.ImageLayoutDepthStencilAttachmentOptimal,
			access: vk.AccessFlags(vk.AccessDepthStencilAttachmentReadBit | vk.AccessDepthStencilAttachmentWriteBit),
		}
	}

	// Block-compressed images cannot be storage images.
	flags := vk.ImageUsageFlags(vk.ImageUsageColorAttachmentBit | vk.ImageUsageSampledBit | vk.ImageUsageTransferSrcBit | vk.ImageUsageTransferDstBit)
	isBlock := descriptor.DataFormat >= gcn2.GcnDataFormatBC1 && descriptor.DataFormat <= gcn2.GcnDataFormatBC7
	if !isBlock {
		flags |= vk.ImageUsageFlags(vk.ImageUsageStorageBit)
	}

	return imageUsage{
		flags:  flags,
		aspect: vk.ImageAspectFlags(vk.ImageAspectColorBit),
		layout: vk.ImageLayoutGeneral,
		access: vk.AccessFlags(vk.AccessShaderReadBit | vk.AccessShaderWriteBit | vk.AccessColorAttachmentReadBit | vk.AccessColorAttachmentWriteBit),
	}
}

// filterSupportedImageUsage drops the storage and attachment usages the
// device does not support for a format, logging each dropped one.
func filterSupportedImageUsage(handles *VulkanHandles, format vk.Format, usage vk.ImageUsageFlags) vk.ImageUsageFlags {
	var formatProps vk.FormatProperties
	vk.GetPhysicalDeviceFormatProperties(handles.PhysicalDevice, format, &formatProps)
	formatProps.Deref()

	// Storage views use the linear equivalent of sRGB formats.
	storageProps := formatProps
	if storageFormat := StorageImageFormat(format); storageFormat != format {
		vk.GetPhysicalDeviceFormatProperties(handles.PhysicalDevice, storageFormat, &storageProps)
		storageProps.Deref()
	}

	checks := []struct {
		usage    vk.ImageUsageFlagBits
		features vk.FormatFeatureFlags
		feature  vk.FormatFeatureFlagBits
		name     string
	}{
		{vk.ImageUsageStorageBit, storageProps.OptimalTilingFeatures, vk.FormatFeatureStorageImageBit, "storage"},
		{vk.ImageUsageColorAttachmentBit, formatProps.OptimalTilingFeatures, vk.FormatFeatureColorAttachmentBit, "color attachment"},
		{vk.ImageUsageDepthStencilAttachmentBit, formatProps.OptimalTilingFeatures, vk.FormatFeatureDepthStencilAttachmentBit, "depth stencil attachment"},
	}
	for _, check := range checks {
		if check.features&vk.FormatFeatureFlags(check.feature) != 0 {
			continue
		}
		if usage&vk.ImageUsageFlags(check.usage) != 0 {
			logger.Printf("Failed assigning %s bit to format %d.\n", check.name, format)
		}
		usage &^= vk.ImageUsageFlags(check.usage)
	}

	return usage
}

// imageCreateInfo describes the Vulkan image for a descriptor's type,
// extent and array layers, with at most the extent's full mip chain.
func imageCreateInfo(descriptor spirvStructs.ImageDescriptor, format vk.Format, usage vk.ImageUsageFlags, mipLevels uint32) *vk.ImageCreateInfo {
	imageType := vk.ImageType2d
	depth, layers := uint32(1), arrayLayerCount(descriptor)
	switch descriptor.InferredType() {
	case gcn2.GcnImageTypeBuffer, gcn2.GcnImageTypeColor1D, gcn2.GcnImageTypeColor1DArray:
		imageType = vk.ImageType1d
	case gcn2.GcnImageTypeColor3D:
		imageType = vk.ImageType3d
		depth = mipDepth(descriptor, 0)
	}

	// Views may reinterpret the format; the linear storage view of an sRGB
	// image supports usage absent from the sRGB format.
	flags := vk.ImageCreateFlags(vk.ImageCreateMutableFormatBit)
	if StorageImageFormat(format) != format && usage&vk.ImageUsageFlags(vk.ImageUsageStorageBit) != 0 {
		flags |= vk.ImageCreateFlags(vk.ImageCreateExtendedUsageBit)
	}
	if descriptor.InferredType() == gcn2.GcnImageTypeCubeOrArray {
		flags |= vk.ImageCreateFlags(vk.ImageCreateCubeCompatibleBit)
	}

	// Guest chains can be longer than Vulkan allows for the extent.
	mipLevels = min(mipLevels, fullMipChain(uint32(descriptor.Width), uint32(descriptor.Height), depth))

	return &vk.ImageCreateInfo{
		SType:         vk.StructureTypeImageCreateInfo,
		Flags:         flags,
		ImageType:     imageType,
		Format:        format,
		Extent:        vk.Extent3D{Width: uint32(descriptor.Width), Height: uint32(descriptor.Height), Depth: depth},
		MipLevels:     mipLevels,
		ArrayLayers:   layers,
		Samples:       vk.SampleCount1Bit,
		Tiling:        vk.ImageTilingOptimal,
		Usage:         usage,
		InitialLayout: vk.ImageLayoutUndefined,
	}
}

// fullMipChain returns the mip levels of a complete chain for an extent.
func fullMipChain(width, height, depth uint32) uint32 {
	levels := uint32(1)
	for size := max(width, height, depth); size > 1; size /= 2 {
		levels++
	}

	return levels
}

// allocateMemory allocates and binds device-local memory of a priority for the image.
func (image *VulkanImage) allocateMemory(handles *VulkanHandles, priority float32) error {
	var requirements vk.MemoryRequirements
	vk.GetImageMemoryRequirements(handles.Device, image.Image, &requirements)
	requirements.Deref()

	priorityInfo := NewPriorityInfo(0, priority)
	result := vk.AllocateMemory(handles.Device, &vk.MemoryAllocateInfo{
		SType:           vk.StructureTypeMemoryAllocateInfo,
		PNext:           unsafe.Pointer(&priorityInfo),
		AllocationSize:  requirements.Size,
		MemoryTypeIndex: handles.FindMemoryType(requirements.MemoryTypeBits, vk.MemoryPropertyDeviceLocalBit),
	}, nil, &image.ImageMem)
	if err := NewError(result); err != nil {
		return err
	}
	SetDeviceMemoryPriority(handles.Instance, handles.Device, image.ImageMem, priority)
	vk.BindImageMemory(handles.Device, image.Image, image.ImageMem, 0)

	return nil
}

func (image *VulkanImage) Destroy(device vk.Device) {
	if image.Image == vk.NullImage {
		return
	}
	vk.DestroyImage(device, image.Image, nil)
	image.Image = vk.NullImage
	vk.FreeMemory(device, image.ImageMem, nil)
	image.ImageMem = vk.NullDeviceMemory
}

func (image *VulkanImage) BarrierColorAttachment(commandBuffer *VulkanCommandBuffer) {
	if IsDepthFormat(image.ImageFormat) {
		return
	}
	expectedAccess := vk.AccessFlags(vk.AccessColorAttachmentReadBit | vk.AccessColorAttachmentWriteBit)
	if image.ImageLayout != vk.ImageLayoutGeneral || image.ImageAccess != expectedAccess || image.HasSync(ImageSyncNeedsReadBarrier) {
		image.ClearSync(ImageSyncNeedsReadBarrier)
		ImageBarrier(commandBuffer, image,
			vk.ImageLayoutGeneral,
			expectedAccess,
			vk.PipelineStageFlags(vk.PipelineStageColorAttachmentOutputBit),
			vk.ImageAspectFlags(vk.ImageAspectColorBit),
		)
	}
}

// BarrierSampledRead makes the image readable by graphics and compute
// shaders, unless no write happened since it last was.
func (image *VulkanImage) BarrierSampledRead(commandBuffer *VulkanCommandBuffer) {
	// Sampled-image descriptors use GENERAL for both color and depth.
	// Attachment-only depth layouts do not permit these shader reads.
	if image.ImageLayout == vk.ImageLayoutGeneral && !image.HasSync(ImageSyncNeedsReadBarrier) && image.readableByAllShaders() {
		return
	}
	image.ClearSync(ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image,
		vk.ImageLayoutGeneral,
		vk.AccessFlags(vk.AccessShaderReadBit),
		vk.PipelineStageFlags(vk.PipelineStageAllGraphicsBit|vk.PipelineStageComputeShaderBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// SampledReadReady reports whether sampling the image needs neither an
// upload nor a barrier, so a binding recorded earlier can be reused as is.
func (image *VulkanImage) SampledReadReady(frame uint64) bool {
	return !image.ShouldUploadToVkImage(frame) && image.ImageLayout == vk.ImageLayoutGeneral &&
		!image.HasSync(ImageSyncNeedsReadBarrier) && image.readableByAllShaders()
}

// readableByAllShaders reports whether the image's last barrier made its
// writes visible to shader reads in every stage: a sampled-read barrier, or
// a general barrier to all commands such as the one ending an upload.
func (image *VulkanImage) readableByAllShaders() bool {
	if image.ImageAccess == vk.AccessFlags(vk.AccessShaderReadBit) {
		return true
	}

	return image.ImageAccess&vk.AccessFlags(vk.AccessShaderReadBit) != 0 &&
		image.ImageStage == vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit)
}

func (image *VulkanImage) BarrierDepthStencilAttachment(commandBuffer *VulkanCommandBuffer) {
	expectedAccess := vk.AccessFlags(vk.AccessDepthStencilAttachmentReadBit | vk.AccessDepthStencilAttachmentWriteBit)
	if image.ImageLayout == vk.ImageLayoutDepthStencilAttachmentOptimal && image.ImageAccess == expectedAccess && !image.HasSync(ImageSyncNeedsReadBarrier) {
		return
	}
	image.ClearSync(ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image,
		vk.ImageLayoutDepthStencilAttachmentOptimal,
		expectedAccess,
		vk.PipelineStageFlags(vk.PipelineStageEarlyFragmentTestsBit|vk.PipelineStageLateFragmentTestsBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

func (image *VulkanImage) BarrierComputeStorageWrite(commandBuffer *VulkanCommandBuffer) {
	expectedAccess := vk.AccessFlags(vk.AccessShaderReadBit | vk.AccessShaderWriteBit)
	if image.ImageLayout == vk.ImageLayoutGeneral && image.ImageAccess == expectedAccess && !image.HasSync(ImageSyncNeedsReadBarrier) {
		return
	}
	image.ClearSync(ImageSyncNeedsReadBarrier)
	ImageBarrier(commandBuffer, image,
		vk.ImageLayoutGeneral,
		expectedAccess,
		vk.PipelineStageFlags(vk.PipelineStageComputeShaderBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

func (image *VulkanImage) BarrierTransferSrc(commandBuffer *VulkanCommandBuffer) {
	ImageBarrier(commandBuffer, image,
		vk.ImageLayoutTransferSrcOptimal,
		vk.AccessFlags(vk.AccessTransferReadBit),
		vk.PipelineStageFlags(vk.PipelineStageTransferBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

func (image *VulkanImage) BarrierTransferWrite(commandBuffer *VulkanCommandBuffer) {
	ImageBarrier(commandBuffer, image,
		vk.ImageLayoutGeneral,
		vk.AccessFlags(vk.AccessTransferWriteBit),
		vk.PipelineStageFlags(vk.PipelineStageTransferBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

func (image *VulkanImage) BarrierGeneralShaderAccess(commandBuffer *VulkanCommandBuffer) {
	ImageBarrier(commandBuffer, image,
		vk.ImageLayoutGeneral,
		vk.AccessFlags(vk.AccessShaderReadBit|vk.AccessShaderWriteBit),
		vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit),
		GetFormatAspectFlags(image.ImageFormat),
	)
}

// CanCopyToImage reports whether a GPU copy can carry the image's mips into dst.
func (image *VulkanImage) CanCopyToImage(dst *VulkanImage) bool {
	if GetFormatAspectFlags(image.ImageFormat) != GetFormatAspectFlags(dst.ImageFormat) {
		return false
	}
	if IsDepthFormat(image.ImageFormat) || IsDepthFormat(dst.ImageFormat) {
		return image.ImageFormat == dst.ImageFormat
	}
	srcDimensions := image.GetLinearDimensions()
	dstDimensions := dst.GetLinearDimensions()
	if srcDimensions.Bpp != dstDimensions.Bpp {
		return false
	}
	if srcDimensions.IsBlock == dstDimensions.IsBlock {
		return true
	}

	// Vulkan copies between a compressed format and an uncompressed one whose
	// texel size equals the block size, one texel per block. Only views of
	// the same block grid share a guest layout.
	return blockGrid(image) == blockGrid(dst)
}

// blockGrid returns the base level's width and height in copy units: blocks
// for compressed formats, texels otherwise.
func blockGrid(image *VulkanImage) [2]uint32 {
	width, height := uint32(image.FirstDescriptor.Width), uint32(image.FirstDescriptor.Height)
	if image.GetLinearDimensions().IsBlock {
		width, height = (width+3)/4, (height+3)/4
	}

	return [2]uint32{width, height}
}

func (image *VulkanImage) CopyToImage(handles *VulkanHandles, commandBuffer *VulkanCommandBuffer, dst *VulkanImage, frame uint64) error {
	// Everything recorded below is invalid inside a render pass.
	commandBuffer.LeaveRenderPass()

	if !image.CanCopyToImage(dst) {
		return fmt.Errorf("incompatible image copy formats: %d to %d", image.ImageFormat, dst.ImageFormat)
	}
	copies := image.copyRegions(dst)
	if len(copies) == 0 {
		return fmt.Errorf("image copy has no block-aligned overlap")
	}
	image.SyncLock.Lock()
	dst.SyncLock.Lock()
	defer image.SyncLock.Unlock()
	defer dst.SyncLock.Unlock()

	image.BarrierTransferSrc(commandBuffer)
	dst.BarrierTransferWrite(commandBuffer)

	vk.CmdCopyImage(commandBuffer.CommandBuffer,
		image.Image, vk.ImageLayoutTransferSrcOptimal,
		dst.Image, vk.ImageLayoutGeneral,
		uint32(len(copies)), copies)

	image.BarrierGeneralShaderAccess(commandBuffer)
	if IsDepthFormat(dst.ImageFormat) {
		ImageBarrier(commandBuffer, dst,
			vk.ImageLayoutDepthStencilAttachmentOptimal,
			vk.AccessFlags(vk.AccessDepthStencilAttachmentReadBit|vk.AccessDepthStencilAttachmentWriteBit),
			vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit),
			GetFormatAspectFlags(dst.ImageFormat),
		)
	} else {
		dst.BarrierGeneralShaderAccess(commandBuffer)
	}

	// A copy of GPU-only contents leaves guest memory stale. Keep the CPU
	// traps as a synced copy leaves them, but remember it on the destination
	// so a later view in another format downloads the contents first.
	dst.MarkSynced(frame)
	if image.HasSync(ImageSyncGpuModified) {
		dst.SetSync(ImageSyncGpuModified | ImageSyncNeedsReadBarrier)
	}
	if logger.LogRenderer {
		logger.Printf("[%s] copied image 0x%X (%dx%d) to 0x%X (%dx%d).\n",
			color.Blue.Sprintf("Frame %d", frame),
			image.Address, image.FirstDescriptor.Width, image.FirstDescriptor.Height,
			dst.Address, dst.FirstDescriptor.Width, dst.FirstDescriptor.Height,
		)
		logger.Printf("%+v\n", image.FirstDescriptor)
		logger.Printf("%+v\n", dst.FirstDescriptor)
	}

	return nil
}

// copyDimension allows a partial compressed block only at both image edges.
// Unequal dimensions smaller than one block have no legal overlap at offset 0.
func copyDimension(src, dst, block uint32) uint32 {
	if src == dst {
		return src
	}

	return min(src, dst) / block * block
}

// mixedCopyDimension returns the source extent copying whole blocks between
// compressed and uncompressed mips, where a texel of one is a block of the
// other. A compressed destination region may not run past its mip.
func mixedCopyDimension(src, dst, srcBlock, dstBlock uint32) uint32 {
	blocks := min((src+srcBlock-1)/srcBlock, (dst+dstBlock-1)/dstBlock)
	if blocks*dstBlock > dst {
		blocks = dst / dstBlock
	}

	return min(blocks*srcBlock, src)
}

func (image *VulkanImage) copyRegions(dst *VulkanImage) []vk.ImageCopy {
	var copies []vk.ImageCopy
	srcBlock, dstBlock := uint32(1), uint32(1)
	if image.GetLinearDimensions().IsBlock {
		srcBlock = 4
	}
	if dst.GetLinearDimensions().IsBlock {
		dstBlock = 4
	}
	mipCount := min(uint32(len(image.Layouts)), uint32(len(dst.Layouts)))
	for mip := range mipCount {
		srcWidth := max(uint32(image.FirstDescriptor.Width)>>mip, 1)
		srcHeight := max(uint32(image.FirstDescriptor.Height)>>mip, 1)
		dstWidth := max(uint32(dst.FirstDescriptor.Width)>>mip, 1)
		dstHeight := max(uint32(dst.FirstDescriptor.Height)>>mip, 1)

		extentWidth := copyDimension(srcWidth, dstWidth, srcBlock)
		extentHeight := copyDimension(srcHeight, dstHeight, srcBlock)
		if srcBlock != dstBlock {
			extentWidth = mixedCopyDimension(srcWidth, dstWidth, srcBlock, dstBlock)
			extentHeight = mixedCopyDimension(srcHeight, dstHeight, srcBlock, dstBlock)
		}
		if extentWidth == 0 || extentHeight == 0 {
			continue
		}
		extentDepth := min(mipDepth(image.FirstDescriptor, mip), mipDepth(dst.FirstDescriptor, mip))

		copies = append(copies, vk.ImageCopy{
			SrcSubresource: vk.ImageSubresourceLayers{
				AspectMask: GetFormatAspectFlags(image.ImageFormat),
				MipLevel:   mip,
				LayerCount: 1,
			},
			DstSubresource: vk.ImageSubresourceLayers{
				AspectMask: GetFormatAspectFlags(dst.ImageFormat),
				MipLevel:   mip,
				LayerCount: 1,
			},
			Extent: vk.Extent3D{
				Width:  extentWidth,
				Height: extentHeight,
				Depth:  extentDepth,
			},
		})
	}

	return copies
}

func (image *VulkanImage) GetStagingBufferSize() vk.DeviceSize {
	if image.FirstDescriptor.InferredType() == gcn2.GcnImageTypeColor3D {
		return vk.DeviceSize(image.Layouts[image.FirstDescriptor.BaseLevel].Size)
	}
	dims := image.GetTiledDimensions(int(image.FirstDescriptor.BaseLevel))

	// Detile/retile shaders process full 8x8 micro-tiles.
	// If the height is unaligned, the shader will still write to the padded rows.
	paddedHeight := (dims.Height + 7) & ^uint32(7)
	size := vk.DeviceSize(dims.Width * paddedHeight * dims.Bpp)

	// Ensure the buffer is at least as large as the dispatched threads (groups * 64 texels).
	texels := dims.Width * paddedHeight
	dispatchTexels := ((texels + 63) / 64) * 64
	dispatchSize := vk.DeviceSize(dispatchTexels * dims.Bpp)
	if dispatchSize > size {
		size = dispatchSize
	}

	// Array layers follow each other, one exact layer apart; only the last
	// needs the dispatch padding.
	return size + image.tiledLayerStride()*vk.DeviceSize(image.tiledLayerCount()-1)
}

// tiledLayerStride returns the staging bytes between detiled array layers,
// matching the buffer layer stride of the copy region.
func (image *VulkanImage) tiledLayerStride() vk.DeviceSize {
	dims := image.GetTiledDimensions(int(image.FirstDescriptor.BaseLevel))
	paddedHeight := (dims.Height + 7) &^ uint32(7)

	return vk.DeviceSize(dims.Width * paddedHeight * dims.Bpp)
}

// tiledLayerCount returns the array layers a tiled upload or download moves.
func (image *VulkanImage) tiledLayerCount() uint32 {
	if image.FirstDescriptor.InferredType() == gcn2.GcnImageTypeColor3D {
		return 1
	}

	return max(arrayLayerCount(image.FirstDescriptor), 1)
}

type ImageDimensions struct {
	Width     uint32
	Height    uint32
	Pitch     uint32
	RowPitch  uint32
	CopyBytes vk.DeviceSize
	Bpp       uint32
	IsBlock   bool
}

func (image *VulkanImage) GetLinearDimensions() ImageDimensions {
	isBlock := image.FirstDescriptor.DataFormat >= gcn2.GcnDataFormatBC1 && image.FirstDescriptor.DataFormat <= gcn2.GcnDataFormatBC7
	_, bpp := gcn.TranslateGcnFormat(image.FirstDescriptor.DataFormat, image.FirstDescriptor.NumFormat, 0)
	width := uint32(image.FirstDescriptor.Width)
	height := uint32(image.FirstDescriptor.Height)
	pitch := uint32(image.FirstDescriptor.Pitch)

	var copyBytes vk.DeviceSize
	var rowPitch uint32
	if isBlock {
		copyBytes = vk.DeviceSize(((width + 3) / 4) * ((height + 3) / 4) * bpp)
		rowPitch = (pitch + 3) / 4
	} else {
		copyBytes = vk.DeviceSize(width * height * bpp)
		rowPitch = pitch
		if rowPitch == 0 {
			rowPitch = width
		}
	}

	return ImageDimensions{
		Width:     width,
		Height:    height,
		Pitch:     pitch,
		RowPitch:  rowPitch,
		CopyBytes: copyBytes,
		Bpp:       bpp,
		IsBlock:   isBlock,
	}
}

func (image *VulkanImage) GetTiledDimensions(mipLevel int) ImageDimensions {
	isBlock := image.FirstDescriptor.DataFormat >= gcn2.GcnDataFormatBC1 && image.FirstDescriptor.DataFormat <= gcn2.GcnDataFormatBC7
	_, bpp := gcn.TranslateGcnFormat(image.FirstDescriptor.DataFormat, image.FirstDescriptor.NumFormat, 0)

	if mipLevel >= len(image.Layouts) {
		return ImageDimensions{}
	}
	layout := image.Layouts[mipLevel]
	pitch := uint32(layout.Pitch)

	width := pitch
	height := uint32(layout.Height)
	if isBlock {
		width /= 4
		height /= 4
	}

	return ImageDimensions{
		Width:   width,
		Height:  height,
		Pitch:   pitch,
		Bpp:     bpp,
		IsBlock: isBlock,
	}
}
