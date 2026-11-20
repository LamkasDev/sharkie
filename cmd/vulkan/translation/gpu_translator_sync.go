package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// WriteData defers a guest memory write (and its EOP interrupt) until the
// current command buffer completes.
func (t *GpuTranslator) WriteData(command *gpu.LiverpoolWriteData) {
	frame := t.currentGuestFrame
	if t.pendingWrites == nil {
		t.pendingWrites = map[uintptr]uint32{}
	}
	for i, word := range command.Data {
		t.pendingWrites[command.Address+uintptr(i)*4] = word
	}
	t.commandBuffer.OnComplete = append(t.commandBuffer.OnComplete, func() {
		if len(command.Data) != 0 {
			dstSlice := unsafe.Slice((*uint32)(unsafe.Pointer(command.Address)), len(command.Data))
			copy(dstSlice, command.Data)
		}
		if logger.LogRendererInternal {
			logger.Printf("[%s] wrote %s bytes to %s.\n",
				color.Blue.Sprintf("Frame %d", frame),
				color.Green.Sprintf("%+v", command.Data),
				color.Yellow.Sprintf("0x%X", command.Address),
			)
		}
		if command.Eop {
			irq.GlobalInterruptHandler.Signal(irq.InterruptIdGraphicsEop)
		}
	})
}

// WaitRegMemory orders following work after the guest memory condition.
// A wait released by this ring work's own latest write to the address
// orders later work after the earlier work that write follows. Barriers
// recorded with dispatches, transfers and image transitions already order
// everything but graphics shader stores, so only those need a full barrier
// here. Other waits start a new command buffer, submitted only once the
// condition holds.
func (t *GpuTranslator) WaitRegMemory(command *gpu.LiverpoolWaitRegMemory) {
	if value, ok := t.pendingWrites[command.Address]; ok && gpu.WaitRegMemCompare(command.Function, value&command.Mask, command.Reference) {
		if !t.graphicsWritesPending {
			return
		}
		t.graphicsWritesPending = false
		t.ensureGpuCommandBuffer()
		t.EndRenderPass()
		t.commandBuffer.MemoryBarrier(vk.PipelineStageAllCommandsBit, vk.PipelineStageAllCommandsBit,
			vk.AccessMemoryWriteBit, vk.AccessMemoryReadBit|vk.AccessMemoryWriteBit)
		t.computeWritesVisible = true

		return
	}

	// Earlier recorded writes have not been published yet. Test the wait at
	// submission time after those command buffers complete, even if guest
	// memory currently happens to satisfy it.
	t.EndCommandBuffer()
	t.StartCommandBuffer()
	t.commandBuffer.Dependencies = append(t.commandBuffer.Dependencies, command)
}
