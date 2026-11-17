package translation

import (
	"encoding/binary"
	"fmt"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// zpassQueryCount is the number of occlusion query slots. Slots are reused
// round-robin, which assumes a ring work records fewer segments than this,
// since results are read only once its submission completes.
const zpassQueryCount = 4096

// zpassDbCount is the number of depth blocks that each dump a counter.
const zpassDbCount = 8

// zpassValidBit marks a dumped z-pass counter as written.
const zpassValidBit = 1 << 63

// zpassCounter emulates the DBs' running z-pass sample counters with
// occlusion queries. Every dump ends the current query segment and starts
// the next, and the counter is the sum of all completed segments.
type zpassCounter struct {
	pool          vk.QueryPool
	results       vk.Buffer
	resultsMemory vk.DeviceMemory
	resultsData   []byte

	// next is the next free slot and active the slot being counted into, or
	// -1. counting is set once the guest first dumps the counters.
	next     uint32
	active   int32
	counting bool

	// total is the counter value, updated by completion callbacks in order.
	total uint64
}

// create allocates the query pool and the host buffer its results land in.
func (z *zpassCounter) create(handles *vulkan.VulkanHandles) error {
	// cgo rejects a pointer into the translator, so create into a local.
	z.active = -1
	var pool vk.QueryPool
	result := vk.CreateQueryPool(handles.Device, &vk.QueryPoolCreateInfo{
		SType:      vk.StructureTypeQueryPoolCreateInfo,
		QueryType:  vk.QueryTypeOcclusion,
		QueryCount: zpassQueryCount,
	}, nil, &pool)
	if result != vk.Success {
		return fmt.Errorf("query pool: %d", result)
	}
	z.pool = pool

	size := vk.DeviceSize(zpassQueryCount * 8)
	hostVisible := vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit | vk.MemoryPropertyHostCoherentBit)
	var err error
	z.results, z.resultsMemory, err = vulkan.AllocateBuffer(handles, size,
		vk.BufferUsageFlags(vk.BufferUsageTransferDstBit), hostVisible, vulkan.MemoryPriorityHostStaging)
	if err != nil {
		return err
	}
	z.resultsData = handles.MapMemory(z.resultsMemory, size)

	return nil
}

// destroy frees the query pool and the results buffer.
func (z *zpassCounter) destroy(device vk.Device) {
	if z.results != vk.NullBuffer {
		vk.UnmapMemory(device, z.resultsMemory)
		vk.DestroyBuffer(device, z.results, nil)
		vk.FreeMemory(device, z.resultsMemory, nil)
	}
	if z.pool != vk.NullQueryPool {
		vk.DestroyQueryPool(device, z.pool, nil)
	}
}

// ZpassDump records a PIXEL_PIPE_STAT_DUMP: the counter value at this point
// of the GPU timeline is written to guest memory once the work completes.
func (t *GpuTranslator) ZpassDump(dump *gpu.LiverpoolZpassDump) {
	t.EndRenderPass()
	t.endZpassSegment()
	address := dump.Address
	t.commandBuffer.OnComplete = append(t.commandBuffer.OnComplete, func() {
		t.zpass.writeCounters(address)
	})
	t.zpass.counting = true
	t.beginZpassSegment()
}

// resumeZpassCounting starts a query segment in a new GPU command buffer,
// since queries cannot span command buffers.
func (t *GpuTranslator) resumeZpassCounting() {
	if t.zpass.counting {
		t.beginZpassSegment()
	}
}

// beginZpassSegment resets the next query slot and starts counting into it.
// It must be recorded outside a render pass.
func (t *GpuTranslator) beginZpassSegment() {
	z := &t.zpass
	slot := z.next
	z.next = (z.next + 1) % zpassQueryCount
	commandBuffer := t.commandBuffer.CommandBuffer
	vk.CmdResetQueryPool(commandBuffer, z.pool, slot, 1)
	vk.CmdBeginQuery(commandBuffer, z.pool, slot, vk.QueryControlFlags(vk.QueryControlPreciseBit))
	z.active = int32(slot)
}

// endZpassSegment ends the active query segment, if any, and adds its sample
// count to the counter once the command buffer completes. It must be
// recorded outside a render pass.
func (t *GpuTranslator) endZpassSegment() {
	z := &t.zpass
	if z.active < 0 {
		return
	}
	slot := uint32(z.active)
	z.active = -1
	commandBuffer := t.commandBuffer.CommandBuffer
	vk.CmdEndQuery(commandBuffer, z.pool, slot)
	vk.CmdCopyQueryPoolResults(commandBuffer, z.pool, slot, 1, z.results, vk.DeviceSize(slot*8), 8,
		vk.QueryResultFlags(vk.QueryResult64Bit|vk.QueryResultWaitBit))
	t.commandBuffer.MemoryBarrier(vk.PipelineStageTransferBit, vk.PipelineStageHostBit, vk.AccessTransferWriteBit, vk.AccessHostReadBit)
	t.commandBuffer.OnComplete = append(t.commandBuffer.OnComplete, func() {
		z.total += binary.LittleEndian.Uint64(z.resultsData[slot*8:])
	})
}

// writeCounters writes the counter for every DB at address, 16 bytes apart:
// DB 0 carries the whole count and the others zero, all marked valid.
func (z *zpassCounter) writeCounters(address uintptr) {
	counters := unsafe.Slice((*uint64)(unsafe.Pointer(address)), zpassDbCount*2)
	for db := range zpassDbCount {
		counters[db*2] = zpassValidBit
	}
	counters[0] = zpassValidBit | z.total
}
