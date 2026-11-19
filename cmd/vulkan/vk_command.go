package vulkan

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

type VulkanCommandBuffer struct {
	CommandBuffer vk.CommandBuffer
	Pool          vk.CommandPool
	Dependencies  []*gpu.LiverpoolWaitRegMemory
	OnComplete    []func()
	Submitted     bool
	HostOnly      bool

	// BeforeOutsideRenderPass lets the recorder close an open render pass
	// before helpers record commands that are invalid inside one.
	BeforeOutsideRenderPass func()
}

// LeaveRenderPass closes the recorder's open render pass, if any, before a
// transfer, compute or barrier command is recorded.
func (commandBuffer *VulkanCommandBuffer) LeaveRenderPass() {
	if commandBuffer.BeforeOutsideRenderPass != nil {
		commandBuffer.BeforeOutsideRenderPass()
	}
}

// CreateCommandBufferFromPool allocates a primary command buffer, locking
// the shared upload pool when it is the one used.
func CreateCommandBufferFromPool(handles *VulkanHandles, pool vk.CommandPool) (*VulkanCommandBuffer, error) {
	if pool == handles.UploadPool {
		handles.UploadPoolMutex.Lock()
		defer handles.UploadPoolMutex.Unlock()
	}
	return createCommandBufferFromPool(handles, pool)
}

// createCommandBufferFromPool allocates a primary command buffer from pool.
func createCommandBufferFromPool(handles *VulkanHandles, pool vk.CommandPool) (*VulkanCommandBuffer, error) {
	buffers := make([]vk.CommandBuffer, 1)
	result := vk.AllocateCommandBuffers(handles.Device, &vk.CommandBufferAllocateInfo{
		SType:              vk.StructureTypeCommandBufferAllocateInfo,
		CommandPool:        pool,
		Level:              vk.CommandBufferLevelPrimary,
		CommandBufferCount: 1,
	}, buffers)
	if err := NewError(result); err != nil {
		return nil, err
	}

	return &VulkanCommandBuffer{
		CommandBuffer: buffers[0],
		Pool:          pool,
		Dependencies:  []*gpu.LiverpoolWaitRegMemory{},
	}, nil
}

// End finishes recording, locking the shared upload pool when it owns the buffer.
func (commandBuffer *VulkanCommandBuffer) End(handles *VulkanHandles) {
	if commandBuffer.Pool == handles.UploadPool {
		handles.UploadPoolMutex.Lock()
	}
	vk.EndCommandBuffer(commandBuffer.CommandBuffer)
	if commandBuffer.Pool == handles.UploadPool {
		handles.UploadPoolMutex.Unlock()
	}
}

// Destroy frees the command buffer back to its pool.
func (commandBuffer *VulkanCommandBuffer) Destroy(handles *VulkanHandles) {
	if commandBuffer.CommandBuffer == nil {
		return
	}
	pool := commandBuffer.Pool
	if pool == vk.NullCommandPool {
		pool = handles.UploadPool
	}
	if pool == handles.UploadPool {
		handles.UploadPoolMutex.Lock()
	}
	vk.FreeCommandBuffers(handles.Device, pool, 1, []vk.CommandBuffer{commandBuffer.CommandBuffer})
	if pool == handles.UploadPool {
		handles.UploadPoolMutex.Unlock()
	}
}

// CanSubmit reports whether every register-memory wait the buffer depends on holds.
func (commandBuffer *VulkanCommandBuffer) CanSubmit(frame uint64) bool {
	for _, dependency := range commandBuffer.Dependencies {
		if logger.LogRendererInternal {
			logger.Printf("[%s] waiting on reg memory (address=%s, function=%s, reference=%s).\n",
				color.Blue.Sprintf("Frame %d", frame),
				color.Yellow.Sprintf("0x%X", dependency.Address),
				color.Yellow.Sprintf("0x%X", dependency.Function),
				color.Yellow.Sprintf("0x%X", dependency.Reference),
			)
		}
		if !dependency.Satisfied() {
			return false
		}
		if logger.LogRendererInternal {
			logger.Printf("[%s] finished waiting on reg memory.\n",
				color.Blue.Sprintf("Frame %d", frame),
			)
		}
	}

	return true
}

// RunWithCommandBuffer records GPU work into a one-off command buffer and waits (image creation / readback).
func RunWithCommandBuffer(queue *VulkanQueue, handles *VulkanHandles, fn func(buffer *VulkanCommandBuffer), frame uint64) error {
	commandBuffer, err := recordUploadCommands(handles, fn)
	if err != nil {
		return err
	}
	defer commandBuffer.Destroy(handles)
	return commandBuffer.SubmitAndWait(queue, handles, frame)
}

// SubmitAndWait publishes guest-visible completion events only after the GPU
// has finished using this command buffer's resources.
func (commandBuffer *VulkanCommandBuffer) SubmitAndWait(queue *VulkanQueue, handles *VulkanHandles, frame uint64) error {
	return SubmitBatchAndWait(queue, handles, []*VulkanCommandBuffer{commandBuffer}, frame)
}

// SubmitBatchAndWait submits the GPU command buffers of a batch in one
// submission, waits for it, and then runs every buffer's completion
// callbacks in order. A batch of host-only buffers only runs callbacks.
func SubmitBatchAndWait(queue *VulkanQueue, handles *VulkanHandles, batch []*VulkanCommandBuffer, frame uint64) error {
	submitted, err := SubmitBatch(queue, handles, batch, frame)
	if err != nil {
		return err
	}

	return submitted.Wait(handles)
}

// SubmittedBatch is a batch submitted to the GPU whose completion has not
// been waited for, so its completion callbacks have not run yet.
type SubmittedBatch struct {
	fence   vk.Fence
	frame   uint64
	buffers []*VulkanCommandBuffer
}

// SubmitBatch submits the GPU command buffers of a batch in one submission
// without waiting for it.
func SubmitBatch(queue *VulkanQueue, handles *VulkanHandles, batch []*VulkanCommandBuffer, frame uint64) (SubmittedBatch, error) {
	submitted := SubmittedBatch{frame: frame, buffers: batch}
	var commandBuffers []vk.CommandBuffer
	for _, commandBuffer := range batch {
		if !commandBuffer.HostOnly {
			commandBuffers = append(commandBuffers, commandBuffer.CommandBuffer)
		}
	}
	if len(commandBuffers) == 0 {
		return submitted, nil
	}
	fence, err := handles.FencePool.Get(handles, frame)
	if err != nil {
		return submitted, err
	}
	err = NewError(queue.Submit([]vk.SubmitInfo{{
		SType:              vk.StructureTypeSubmitInfo,
		CommandBufferCount: uint32(len(commandBuffers)),
		PCommandBuffers:    commandBuffers,
	}}, fence))
	if err != nil {
		handles.FencePool.Put(handles, fence, frame)

		return submitted, err
	}
	submitted.fence = fence

	return submitted, nil
}

// Wait waits for a submitted batch, returns its fence to the pool and then
// runs every buffer's completion callbacks in order.
func (submitted SubmittedBatch) Wait(handles *VulkanHandles) error {
	if submitted.fence != vk.NullFence {
		err := NewError(vk.WaitForFences(handles.Device, 1, []vk.Fence{submitted.fence}, vk.True, vk.MaxUint64))
		handles.FencePool.Put(handles, submitted.fence, submitted.frame)
		if err != nil {
			return err
		}
	}
	for _, commandBuffer := range submitted.buffers {
		callbacks := commandBuffer.OnComplete
		commandBuffer.OnComplete = nil
		for _, callback := range callbacks {
			callback()
		}
	}

	return nil
}

// recordUploadCommands records fn into a new upload pool command buffer.
func recordUploadCommands(handles *VulkanHandles, fn func(buffer *VulkanCommandBuffer)) (*VulkanCommandBuffer, error) {
	// Recording also accesses the pool. Serialize it with allocations, frees
	// and other recordings, then release the lock before queue/fence waits.
	handles.UploadPoolMutex.Lock()
	defer handles.UploadPoolMutex.Unlock()
	commandBuffer, err := createCommandBufferFromPool(handles, handles.UploadPool)
	if err != nil {
		return nil, err
	}
	if err = NewError(vk.BeginCommandBuffer(commandBuffer.CommandBuffer, &vk.CommandBufferBeginInfo{
		SType: vk.StructureTypeCommandBufferBeginInfo,
		Flags: vk.CommandBufferUsageFlags(vk.CommandBufferUsageOneTimeSubmitBit),
	})); err != nil {
		vk.FreeCommandBuffers(handles.Device, handles.UploadPool, 1, []vk.CommandBuffer{commandBuffer.CommandBuffer})
		return nil, err
	}
	fn(commandBuffer)
	if err = NewError(vk.EndCommandBuffer(commandBuffer.CommandBuffer)); err != nil {
		vk.FreeCommandBuffers(handles.Device, handles.UploadPool, 1, []vk.CommandBuffer{commandBuffer.CommandBuffer})
		return nil, err
	}

	return commandBuffer, nil
}
