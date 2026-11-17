package translation

import (
	"runtime"

	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// StartCommandBuffer begins a host-only command buffer; it becomes a GPU
// command buffer once a command records Vulkan work.
func (t *GpuTranslator) StartCommandBuffer() {
	t.recordedDynamicState = dynamicStateCache{}
	t.commandBuffer = &vulkan.VulkanCommandBuffer{Pool: t.pool, HostOnly: true}
}

// ensureGpuCommandBuffer replaces a host-only command buffer with a begun
// GPU one, carrying over its dependencies and completion callbacks.
func (t *GpuTranslator) ensureGpuCommandBuffer() {
	if !t.commandBuffer.HostOnly {
		return
	}
	previous := t.commandBuffer
	var err error
	t.commandBuffer, err = vulkan.CreateCommandBufferFromPool(t.handles, t.pool)
	if err != nil {
		panic(err)
	}
	t.commandBuffer.Dependencies = previous.Dependencies
	t.commandBuffer.OnComplete = previous.OnComplete
	t.commandBuffer.BeforeOutsideRenderPass = t.EndRenderPass
	vk.BeginCommandBuffer(t.commandBuffer.CommandBuffer, &vk.CommandBufferBeginInfo{
		SType: vk.StructureTypeCommandBufferBeginInfo,
		Flags: vk.CommandBufferUsageFlags(vk.CommandBufferUsageOneTimeSubmitBit),
	})
	t.resumeZpassCounting()
}

// EndRenderPass closes the open render pass, if any, which also unbinds the
// graphics pipeline.
func (t *GpuTranslator) EndRenderPass() {
	if !t.insideRenderPass {
		return
	}
	vulkan.CmdEndRendering(t.handles.Instance, t.commandBuffer.CommandBuffer)
	t.insideRenderPass = false
	t.activePipeline = vk.NullPipeline
}

// EndCommandBuffer finishes the current command buffer and queues it for submission.
func (t *GpuTranslator) EndCommandBuffer() {
	if t.commandBuffer == nil {
		return
	}
	t.EndRenderPass()
	if !t.commandBuffer.HostOnly {
		t.endZpassSegment()
		t.commandBuffer.End(t.handles)
	}
	t.pendingCommandBuffers = append(t.pendingCommandBuffers, t.commandBuffer)
	t.commandBuffer = nil
}

// SubmitCommandBuffers submits the queued command buffers in order, waiting
// for each one's register-memory dependencies, and then frees them.
func (t *GpuTranslator) SubmitCommandBuffers() {
	for !t.flushCommandBuffers() {
		runtime.Gosched()
	}
	t.pendingCommandBuffers = []*vulkan.VulkanCommandBuffer{}
}

// flushCommandBuffers submits and waits for queued command buffers until one
// has an unsatisfied dependency. It frees them all and returns true once
// every one has run.
func (t *GpuTranslator) flushCommandBuffers() bool {
	t.WorkMutex.Lock()
	defer t.WorkMutex.Unlock()

	// Consecutive buffers share a submission until one has completion
	// callbacks, which must run before the next dependency is tested, or
	// until a dependency only the batch's completion can satisfy.
	var batch []*vulkan.VulkanCommandBuffer
	for i := 0; i < len(t.pendingCommandBuffers); i++ {
		commandBuffer := t.pendingCommandBuffers[i]
		if commandBuffer.Submitted {
			continue
		}
		if !commandBuffer.CanSubmit(t.currentGuestFrame) {
			if len(batch) == 0 {
				return false
			}
			t.submitBatch(batch)
			batch = batch[:0]
			i--

			continue
		}
		batch = append(batch, commandBuffer)
		if len(commandBuffer.OnComplete) != 0 {
			t.submitBatch(batch)
			batch = batch[:0]
		}
	}
	t.submitBatch(batch)
	for _, commandBuffer := range t.pendingCommandBuffers {
		commandBuffer.Destroy(t.handles)
	}

	return true
}

// submitBatch submits a batch of command buffers, waits for it and marks
// them submitted, dumping and panicking on failure.
func (t *GpuTranslator) submitBatch(batch []*vulkan.VulkanCommandBuffer) {
	if len(batch) == 0 {
		return
	}
	if err := vulkan.SubmitBatchAndWait(t.handles.GraphicsQueue, t.handles, batch, t.currentGuestFrame); err != nil {
		t.dumpFailedSubmission(err)
		panic(err)
	}
	for _, commandBuffer := range batch {
		commandBuffer.Submitted = true
	}
}
