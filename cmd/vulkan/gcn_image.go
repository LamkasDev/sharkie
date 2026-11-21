package vulkan

import (
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
)

// DescriptorGuestSize returns the guest bytes of a descriptor's declared mip
// levels. The Vulkan image keeps a full chain, but tracking memory past
// LastLevel would treat neighboring guest data as texels and re-upload the
// image on every write to it.
func DescriptorGuestSize(descriptor spirvStructs.ImageDescriptor) uintptr {
	_, bpp := gcn.TranslateGcnFormat(descriptor.DataFormat, descriptor.NumFormat, 0)
	levels := min(descriptor.LastLevel+1, mipLevelCount(descriptor))
	layouts := computeMipLayouts(descriptor, levels)
	if len(layouts) > 0 {
		last := layouts[len(layouts)-1]
		return uintptr(last.Offset + last.Size)
	}

	return uintptr(descriptor.Pitch) * uintptr(descriptor.Height) * uintptr(bpp)
}
