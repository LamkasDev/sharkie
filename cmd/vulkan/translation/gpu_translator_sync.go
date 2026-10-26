package translation

import (
	"runtime"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/gookit/color"
)

func (t *GpuTranslator) memorySyncWorker() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	logger.Printf("memory sync worker started.\n")
	for {
		req := structs.WaitForSyncRequest()
		if req.Addr == 0 {
			continue
		}
		if req.IsWrite {
			// logger.Printf("write at 0x%X.\n", req.Addr)
			t.InvalidateMemory(req.Addr, SystemPageSize)
		} else {
			// logger.Printf("read at 0x%X.\n", req.Addr)
			t.ReadMemory(req.Addr, SystemPageSize)
		}
		structs.CompleteSyncRequest()
	}
}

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

func (t *GpuTranslator) WaitRegMemory(command *gpu.LiverpoolWaitRegMemory) {
	// Earlier recorded writes have not been published yet. Test the wait at
	// submission time after those command buffers complete, even if guest
	// memory currently happens to satisfy it.
	t.EndCommandBuffer()
	t.StartCommandBuffer()
	t.commandBuffer.Dependencies = append(t.commandBuffer.Dependencies, command)
}
