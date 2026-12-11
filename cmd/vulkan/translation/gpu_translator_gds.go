package translation

import (
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// GdsBytes is the size of Liverpool's global data share.
const GdsBytes = 64 * 1024

// createGdsBuffer allocates the zeroed GDS backing that shaders reach through
// GdsMemoryBaseAddress and DMA_DATA copies through the transfer path.
func (t *GpuTranslator) createGdsBuffer() error {
	hostVisible := vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit | vk.MemoryPropertyHostCoherentBit)
	usage := vk.BufferUsageFlags(vk.BufferUsageShaderDeviceAddressBit | vk.BufferUsageTransferSrcBit | vk.BufferUsageTransferDstBit)
	buffer, memory, err := vulkan.AllocateBuffer(t.handles, GdsBytes, usage, hostVisible, vulkan.MemoryPriorityGpuWritten)
	if err != nil {
		return fmt.Errorf("GpuTranslator: gds buffer: %w", err)
	}
	clear(t.handles.MapMemory(memory, GdsBytes))
	vk.UnmapMemory(t.handles.Device, memory)
	t.gdsBuffer, t.gdsBufferMem = buffer, memory
	t.gdsBufferAddress = t.GetBufferAddress(buffer)

	return nil
}

// destroyGdsBuffer frees the GDS backing.
func (t *GpuTranslator) destroyGdsBuffer() {
	if t.gdsBuffer == vk.NullBuffer {
		return
	}
	vk.DestroyBuffer(t.handles.Device, t.gdsBuffer, nil)
	vk.FreeMemory(t.handles.Device, t.gdsBufferMem, nil)
	t.gdsBuffer = vk.NullBuffer
}

// dmaGdsSide resolves one side of a DMA to the GDS buffer when it addresses GDS,
// rejecting ranges past its end.
func (t *GpuTranslator) dmaGdsSide(offset uintptr, size uintptr) (vk.Buffer, uintptr, bool) {
	if offset+size > GdsBytes || offset+size < offset {
		return vk.NullBuffer, 0, false
	}

	return t.gdsBuffer, offset, true
}

// dmaGdsCopy records a DMA copy or fill where at least one side is GDS; memory
// sides follow the direct-memory rules of DmaCopy.
func (t *GpuTranslator) dmaGdsCopy(dmaCopy *gpu.LiverpoolDmaCopy) error {
	size := uintptr(dmaCopy.Count)
	if dmaCopy.IsFill {
		dst, dstOffset, ok := t.dmaGdsSide(dmaCopy.DstAddress, size&^3)
		if !ok || size&^3 == 0 || dstOffset%4 != 0 {
			return fmt.Errorf("gds fill at 0x%X (0x%X bytes) out of range or unaligned", dmaCopy.DstAddress, size)
		}
		vk.CmdFillBuffer(t.commandBuffer.CommandBuffer, dst, vk.DeviceSize(dstOffset), vk.DeviceSize(size&^3), dmaCopy.FillValue)
		return nil
	}

	// Each side is either the GDS buffer or a direct-memory buffer.
	var src, dst vk.Buffer
	var srcOffset, dstOffset uintptr
	var ok bool
	if dmaCopy.SrcGds {
		if src, srcOffset, ok = t.dmaGdsSide(dmaCopy.SrcAddress, size); !ok {
			return fmt.Errorf("gds copy source 0x%X (0x%X bytes) out of range", dmaCopy.SrcAddress, size)
		}
	} else {
		if err := t.downloadImagesInRange(dmaCopy.SrcAddress, size, t.commandBuffer); err != nil {
			return err
		}
		var err error
		if src, srcOffset, err = t.GetLinearBuffer(dmaCopy.SrcAddress); err != nil {
			return err
		}
	}
	if dmaCopy.DstGds {
		if dst, dstOffset, ok = t.dmaGdsSide(dmaCopy.DstAddress, size); !ok {
			return fmt.Errorf("gds copy destination 0x%X (0x%X bytes) out of range", dmaCopy.DstAddress, size)
		}
	} else {
		var err error
		if dst, dstOffset, err = t.GetLinearBuffer(dmaCopy.DstAddress); err != nil {
			return err
		}
	}
	vk.CmdCopyBuffer(t.commandBuffer.CommandBuffer, src, dst, 1, []vk.BufferCopy{{
		SrcOffset: vk.DeviceSize(srcOffset),
		DstOffset: vk.DeviceSize(dstOffset),
		Size:      vk.DeviceSize(size),
	}})
	if !dmaCopy.DstGds {
		t.markImagesCpuModified(dmaCopy.DstAddress, size)
	}

	return nil
}
