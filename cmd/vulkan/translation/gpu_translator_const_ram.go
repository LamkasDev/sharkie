package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	vk "github.com/goki/vulkan"
)

// maxUpdateBufferBytes is the largest vkCmdUpdateBuffer write.
const maxUpdateBufferBytes = 65536

// ConstRamDump writes a deferred constant RAM dump into guest memory at this
// point of the GPU timeline and shadows it for the scalar loads of later binds.
func (t *GpuTranslator) ConstRamDump(dump *gpu.LiverpoolConstRamDump) {
	buffer, offset, err := t.GetLinearBuffer(dump.Address)
	if err != nil || offset%4 != 0 {
		return
	}
	if t.constRamShadow == nil {
		t.constRamShadow = map[uintptr]uint32{}
	}
	for i, word := range dump.Data {
		t.constRamShadow[dump.Address+uintptr(i)*4] = word
	}

	// Earlier draws still read the old descriptors, and later ones must see
	// the new ones, so the update sits between two barriers.
	t.EndRenderPass()
	t.commandBuffer.MemoryBarrier(vk.PipelineStageAllCommandsBit, vk.PipelineStageTransferBit,
		vk.AccessShaderWriteBit|vk.AccessTransferWriteBit, vk.AccessTransferWriteBit)
	data := dump.Data
	for len(data) != 0 {
		chunk := min(len(data), maxUpdateBufferBytes/4)
		vk.CmdUpdateBuffer(t.commandBuffer.CommandBuffer, buffer, vk.DeviceSize(offset), vk.DeviceSize(chunk*4), &data[0])
		offset += uintptr(chunk * 4)
		data = data[chunk:]
	}
	t.commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageAllCommandsBit,
		vk.AccessTransferWriteBit, vk.AccessShaderReadBit|vk.AccessUniformReadBit|vk.AccessIndirectCommandReadBit|vk.AccessIndexReadBit|vk.AccessVertexAttributeReadBit)
}

// applyConstRamShadow replaces dwords loaded from address with the deferred
// constant RAM dumps translated so far.
func (t *GpuTranslator) applyConstRamShadow(address uintptr, dwords []uint32) {
	if len(t.constRamShadow) == 0 {
		return
	}
	for i := range dwords {
		if word, ok := t.constRamShadow[address+uintptr(i)*4]; ok {
			dwords[i] = word
		}
	}
}
