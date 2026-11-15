package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// WriteData defers a guest memory write (and its EOP interrupt) until the
// current command buffer completes.
func (t *GpuTranslator) WriteData(command *gpu.LiverpoolWriteData) {
	frame := t.currentGuestFrame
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

// WaitRegMemory starts a new command buffer that is submitted only once the
// guest memory condition holds.
func (t *GpuTranslator) WaitRegMemory(command *gpu.LiverpoolWaitRegMemory) {
	// Earlier recorded writes have not been published yet. Test the wait at
	// submission time after those command buffers complete, even if guest
	// memory currently happens to satisfy it.
	t.EndCommandBuffer()
	t.StartCommandBuffer()
	t.commandBuffer.Dependencies = append(t.commandBuffer.Dependencies, command)
}
