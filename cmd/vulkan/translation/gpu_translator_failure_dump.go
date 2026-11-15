package translation

import (
	"encoding/binary"
	"fmt"
	"os"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
)

// recordFailureProgress records a GPU marker counting the resource binds
// reached, so a failed submission shows how far the GPU got.
func (t *GpuTranslator) recordFailureProgress(bind *gpu.LiverpoolBindResources) {
	t.EndRenderPass()
	t.failureProgressLabels = append(t.failureProgressLabels, fmt.Sprintf("VS=0x%X FS=0x%X GS=0x%X CS=0x%X UserData=%d", bind.VertexShaderAddress, bind.FragmentShaderAddress, bind.GeometryShaderAddress, bind.ComputeShaderAddress, bind.UserDataHash))

	// This marker executes only after earlier draws/dispatches have finished.
	// Coherent host memory remains readable when waiting returns DEVICE_LOST.
	vk.CmdPipelineBarrier(t.commandBuffer.CommandBuffer, vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit), vk.PipelineStageFlags(vk.PipelineStageTransferBit), 0, 0, nil, 0, nil, 0, nil)
	vk.CmdFillBuffer(t.commandBuffer.CommandBuffer, t.failureProgressBuffer, 0, 4, uint32(len(t.failureProgressLabels)))
	vk.CmdPipelineBarrier(t.commandBuffer.CommandBuffer, vk.PipelineStageFlags(vk.PipelineStageTransferBit), vk.PipelineStageFlags(vk.PipelineStageAllCommandsBit|vk.PipelineStageHostBit), 0, 1, []vk.MemoryBarrier{{
		SType: vk.StructureTypeMemoryBarrier, SrcAccessMask: vk.AccessFlags(vk.AccessTransferWriteBit), DstAccessMask: vk.AccessFlags(vk.AccessHostReadBit),
	}}, 0, nil, 0, nil)
}

// dumpFailedSubmission writes a debug dump of the failed batch's streams,
// progress markers and shaders to the working directory.
func (t *GpuTranslator) dumpFailedSubmission(err error) {
	// A failed submission may never reach video-out, so F9 cannot save its
	// frame. Only the current batch is referenced, and serialized once.
	if !t.failureDumpEnabled {
		return
	}
	t.EnableDebugDump(t.currentGuestFrame)
	t.LogDebug("SUBMISSION FAILED: %v", err)
	if len(t.failureProgressData) == 4 {
		progress := binary.LittleEndian.Uint32(t.failureProgressData)
		t.LogDebug("GPU PROGRESS: %d/%d resource bindings reached", progress, len(t.failureProgressLabels))
		for index, label := range t.failureProgressLabels {
			t.LogDebug("GPU marker %d: %s", index+1, label)
		}
	}
	addresses := make(map[uintptr]bool)
	for _, stream := range t.failureStreams {
		t.logFailedStream(stream, addresses)
	}
	t.shadersMutex.Lock()
	for key, shader := range t.shaders {
		if addresses[key.Address] {
			t.RecordShaderDebug(key, shader)
		}
	}
	t.shadersMutex.Unlock()
	report, frame := t.GetAndClearDebugDump()
	path := fmt.Sprintf("gpu_failure_frame_%d.txt", frame)
	if writeErr := os.WriteFile(path, []byte(report), 0600); writeErr != nil {
		logger.Printf("Failed saving GPU failure dump: %v\n", writeErr)
	} else {
		logger.Printf("Saved GPU failure dump to %s\n", path)
	}
}

// logFailedStream dumps every command of a failed stream and collects the
// addresses of the shaders it binds.
func (t *GpuTranslator) logFailedStream(stream *gpu.LiverpoolCommandStream, shaderAddresses map[uintptr]bool) {
	t.LogDebug("--- COMMAND STREAM %s ---", stream.Name)
	for _, command := range stream.Commands {
		t.LogDebug("Command: Type=%d Index=%d", command.Type, command.Index)
		switch command.Type {
		case gpu.LiverpoolCommandTypeBindResources:
			bind := &stream.BindResources[command.Index]
			t.LogDebug("Resources: %+v", bind.LiverpoolBindResourcesInternal)
			userData, _ := gpu.GetUserDataSnapshot(bind.UserDataHash)
			t.LogDebug("UserData snapshot %d: %08X", bind.UserDataHash, userData)
			for _, address := range []uintptr{bind.VertexShaderAddress, bind.FragmentShaderAddress, bind.GeometryShaderAddress, bind.ComputeShaderAddress, bind.HullShaderAddress, bind.EvalShaderAddress} {
				shaderAddresses[address] = true
			}
		case gpu.LiverpoolCommandTypeBindPipeline:
			t.RecordBindPipelineDebug(&stream.Pipelines[command.Index])
		case gpu.LiverpoolCommandTypeSetDynamicState:
			t.RecordDynamicStateDebug(&stream.DynamicStates[command.Index])
		case gpu.LiverpoolCommandTypeDraw:
			t.LogDebug("Draw: %+v", stream.Draws[command.Index])
		case gpu.LiverpoolCommandTypeDispatch:
			t.LogDebug("Dispatch: %+v", stream.Dispatches[command.Index])
		}
	}
}
