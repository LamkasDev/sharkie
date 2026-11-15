package translation

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// fallbackTextureTypes holds the image type of each dimension's fallback texture.
var fallbackTextureTypes = [imageDimensionCount]uint8{
	imageDimension1D:      gcn.GcnImageTypeColor1D,
	imageDimension2D:      gcn.GcnImageTypeColor2D,
	imageDimension3D:      gcn.GcnImageTypeColor3D,
	imageDimension2DArray: gcn.GcnImageTypeCubeOrArray,
}

// createFallbackTextures creates a magenta 1x1 texture per image dimension
// and fills the default descriptor sets with them.
func (t *GpuTranslator) createFallbackTextures() error {
	var views [imageDimensionCount]vk.ImageView
	var sampler vk.Sampler
	for dimension, imageType := range fallbackTextureTypes {
		surface, err := t.createFallbackTexture(imageType)
		if err != nil {
			return fmt.Errorf("initialize fallback texture type %d: %w", imageType, err)
		}
		views[dimension] = surface.ImageView.ImageView
		if dimension == int(imageDimension2D) {
			sampler = surface.Sampler
		}
	}
	t.defaultSampler = sampler
	t.initDescriptorSets(views, sampler)

	return nil
}

// createFallbackTexture creates a magenta 1x1 surface of an image type,
// backed by anonymous host memory.
func (t *GpuTranslator) createFallbackTexture(imageType uint8) (*vulkan.VulkanSurface, error) {
	descriptor := spirvStructs.ImageDescriptor{
		Width: 1, Height: 1,
		DataFormat: gcn.GcnDataFormat8_8_8_8, NumFormat: gcn.GcnNumFormatUnorm,
		DstSelX: 4, DstSelY: 5, DstSelZ: 6, DstSelW: 7,
		Depth: 1, Pitch: 1,
		Type: imageType,
	}
	size := vulkan.DescriptorGuestSize(descriptor)
	data, err := syscall.Mmap(-1, 0, int(size), syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, fmt.Errorf("map fallback texture memory: %w", err)
	}
	descriptor.BaseAddress = uintptr(unsafe.Pointer(&data[0]))
	*(*uint32)(unsafe.Pointer(&data[0])) = 0xFFFF00FF

	// The host-only backing lies outside the guest's direct allocations, so
	// skip the guest attachment synchronization performed by GetSurface.
	image, err, _ := t.GetImage(descriptor, 0, true)
	if err != nil {
		return nil, fmt.Errorf("create fallback image: %w", err)
	}
	surface, err := vulkan.CreateSurface(t.handles, vulkan.VulkanSurfaceRequest{Descriptor: descriptor, Image: image})
	if err != nil {
		return nil, fmt.Errorf("create fallback surface: %w", err)
	}
	surface.Address = descriptor.BaseAddress
	t.surfacesMutex.Lock()
	t.surfaces[descriptor.BaseAddress] = surface
	t.surfacesMutex.Unlock()

	return surface, nil
}
