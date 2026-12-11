package translation

import (
	"fmt"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// isFmaskFormat reports whether a T# data format describes an FMASK surface.
func isFmaskFormat(dataFormat uint8) bool {
	return dataFormat >= gcn.GcnDataFormatFmask8S2F1 && dataFormat <= gcn.GcnDataFormatFmask64S16F8
}

// fmaskDescriptor returns a descriptor of the same FMASK layout backed by
// zeroed host memory, allocating that memory once per layout.
//
// Render targets are single-sample Vulkan images holding the expanded colour,
// and guest FMASK memory is never written. An all-zero FMASK maps every sample
// to fragment 0, so shader resolves (Unity's MSAA resolve loop skips samples
// whose FMASK entry is invalid) read that one fragment.
func (t *GpuTranslator) fmaskDescriptor(descriptor spirvStructs.ImageDescriptor) (spirvStructs.ImageDescriptor, error) {
	key := descriptor
	key.BaseAddress = 0
	if address, ok := t.zeroFmasks[key]; ok {
		descriptor.BaseAddress = address
		return descriptor, nil
	}

	size := vulkan.DescriptorGuestSize(descriptor)
	data, err := allocHostMemory(int(size))
	if err != nil {
		return descriptor, fmt.Errorf("map zero fmask memory: %w", err)
	}
	address := uintptr(unsafe.Pointer(&data[0]))
	t.zeroFmasks[key] = address
	descriptor.BaseAddress = address

	return descriptor, nil
}
