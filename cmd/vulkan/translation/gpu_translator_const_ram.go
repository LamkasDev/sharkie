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
	buffer, offset, ok := t.constRamDumpTarget(dump)
	if !ok {
		return
	}
	t.constRamShadow.Store(dump.Address, dump.Data)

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

// constRamDumpTarget returns the buffer and offset a dump writes and
// whether it is written (and shadowed) at all; only dword-aligned dumps into
// direct memory are.
func (t *GpuTranslator) constRamDumpTarget(dump *gpu.LiverpoolConstRamDump) (vk.Buffer, uintptr, bool) {
	buffer, offset, err := t.GetLinearBuffer(dump.Address)
	if err != nil || offset%4 != 0 || dump.Address%4 != 0 {
		return vk.NullBuffer, 0, false
	}

	return buffer, offset, true
}

// applyConstRamShadow replaces dwords loaded from address with the deferred
// constant RAM dumps in shadow. Dumps are dword aligned, so an unaligned
// load overlaps none.
func applyConstRamShadow(shadow *gpu.DwordBlocks, address uintptr, dwords []uint32) {
	if shadow.Empty() || address%4 != 0 {
		return
	}
	shadow.Apply(address, dwords)
}
