package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	"github.com/gookit/color"
)

// ResetFrameState clears the translation state left by the previous ring
// work and, on a new guest frame, the surfaces' per-frame use markers.
func (t *GpuTranslator) ResetFrameState(frame uint64) {
	clear(t.failureProgressLabels)
	t.failureProgressLabels = t.failureProgressLabels[:0]
	clear(t.failureProgressData)
	clear(t.failureStreams)
	t.failureStreams = t.failureStreams[:0]
	t.currentGuestFrame = frame
	t.translationState = translationState{}
	t.constRamShadow.Reset()
	if frame == t.lastProcessedFrame {
		return
	}

	t.surfacesMutex.Lock()
	for _, surface := range t.surfaces {
		surface.FrameUsed = 0
		surface.DepthFrameUsed = 0
		surface.StencilFrameUsed = 0
	}
	t.surfacesMutex.Unlock()
	t.lastProcessedFrame = frame
}

// BeforeTranslate rewinds the per-ring-work descriptor pools, detile
// pipelines and upload offsets; the first call also creates fallback textures.
func (t *GpuTranslator) BeforeTranslate() {
	if t.currentGuestFrame == 0 {
		t.ensureGpuCommandBuffer()
		if err := t.createFallbackTextures(); err != nil {
			panic(err)
		}
	}
	t.globalDescriptorPool.Reset(t.currentGuestFrame)
	vulkan.ResetDetilePipelines(t.currentGuestFrame)
	t.addressTranslationOffset = 0
	t.resetImageTable()
	t.resetUserData()
}

// Translate records the stream's remaining Liverpool commands into the
// current command buffer.
func (t *GpuTranslator) Translate(frame uint64, stream *gpu.LiverpoolCommandStream) {
	if t.failureDumpEnabled {
		t.failureStreams = append(t.failureStreams, stream)
	}
	remaining := len(stream.Commands) - stream.CommandIndex
	if remaining == 0 {
		return
	}

	if logger.LogRenderer {
		logger.Printf("[%s] processing %s remaining commands in %s stream.\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Green.Sprint(remaining),
			color.Blue.Sprint(stream.Name),
		)
	}
	for ; stream.CommandIndex < len(stream.Commands); stream.CommandIndex++ {
		t.translateCommand(frame, stream, stream.Commands[stream.CommandIndex])
	}
}

// translateCommand records one command, switching to a GPU command buffer
// first unless the command only adds dependencies or completion callbacks.
func (t *GpuTranslator) translateCommand(frame uint64, stream *gpu.LiverpoolCommandStream, command gpu.LiverpoolCommand) {
	switch command.Type {
	case gpu.LiverpoolCommandTypeWriteData:
		t.WriteData(&stream.WriteDatas[command.Index])

		return
	case gpu.LiverpoolCommandTypeWaitRegMemory:
		t.WaitRegMemory(&stream.WaitRegMems[command.Index])

		return
	case gpu.LiverpoolCommandTypeFlip:
		t.commandBuffer.OnComplete = append(t.commandBuffer.OnComplete, func() {
			irq.GlobalInterruptHandler.Signal(irq.InterruptIdGraphicsFlip)
		})

		return
	}

	// Every draw and dispatch starts by binding resources, so submitting
	// early there loses no bindings.
	if command.Type == gpu.LiverpoolCommandTypeBindResources {
		t.maybeSubmitEarly()
	}

	// Resource binds and state changes leave the last dispatch's barrier
	// in effect: their uploads and downloads end in barriers of their own.
	t.ensureGpuCommandBuffer()
	switch command.Type {
	case gpu.LiverpoolCommandTypeDispatch, gpu.LiverpoolCommandTypeBindResources,
		gpu.LiverpoolCommandTypeBindComputePipeline, gpu.LiverpoolCommandTypeSetDynamicState:
	default:
		t.computeWritesVisible = false
	}
	switch command.Type {
	case gpu.LiverpoolCommandTypeDraw:
		t.Draw(frame, &stream.Draws[command.Index])
		t.countEarlySubmitCommand()
	case gpu.LiverpoolCommandTypeDispatch:
		t.Dispatch(frame, &stream.Dispatches[command.Index])
		t.countEarlySubmitCommand()
	case gpu.LiverpoolCommandTypeDmaCopy:
		t.DmaCopy(frame, &stream.DmaCopies[command.Index])
	case gpu.LiverpoolCommandTypeConstRamDump:
		t.ConstRamDump(&stream.ConstRamDumps[command.Index])
	case gpu.LiverpoolCommandTypeZpassDump:
		t.ZpassDump(&stream.ZpassDumps[command.Index])
	case gpu.LiverpoolCommandTypeBindPipeline:
		t.RecordBindPipelineDebug(&stream.Pipelines[command.Index])
		t.BindPipeline(frame, &stream.Pipelines[command.Index])
	case gpu.LiverpoolCommandTypeBindResources:
		t.BindResources(frame, &stream.BindResources[command.Index])
	case gpu.LiverpoolCommandTypeBindComputePipeline:
		t.BindComputePipeline(frame, &stream.ComputePipelines[command.Index])
	case gpu.LiverpoolCommandTypeSetDynamicState:
		t.RecordDynamicStateDebug(&stream.DynamicStates[command.Index])
		t.SetDynamicState(&stream.DynamicStates[command.Index])
	}
}
