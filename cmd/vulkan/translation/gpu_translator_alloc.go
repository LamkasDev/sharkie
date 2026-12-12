package translation

import (
	"fmt"
	"sort"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// DirectAllocation represents a chunk of direct memory mapped to a Vulkan buffer.
type DirectAllocation struct {
	Buffer        vk.Buffer
	Memory        vk.DeviceMemory
	DeviceAddress uint64
	Length        uint64
	Backing       directBacking // Platform-specific memory ownership.
}

// directAllocationRange is one allocation's inclusive address range.
// prefixLast is the highest end among it and every lower-based range.
type directAllocationRange struct {
	base       uintptr
	last       uintptr
	prefixLast uintptr
	allocation DirectAllocation
}

// directAllocationLookup indexes direct allocations by address and caches
// the interval of the last hit.
type directAllocationLookup struct {
	ranges     []directAllocationRange
	indexed    bool
	cached     bool
	cacheBase  uintptr
	cacheFirst uintptr
	cacheLast  uintptr
	cacheAlloc DirectAllocation
}

// directAllocationUsage covers every way shaders, draws and DMA use direct memory.
const directAllocationUsage = vk.BufferUsageShaderDeviceAddressBit | vk.BufferUsageStorageBufferBit |
	vk.BufferUsageVertexBufferBit | vk.BufferUsageIndexBufferBit |
	vk.BufferUsageTransferSrcBit | vk.BufferUsageTransferDstBit

// installDirectMemoryHooks backs guest direct memory with exportable Vulkan
// buffers and keeps the address index in step with its mappings.
func (t *GpuTranslator) installDirectMemoryHooks() {
	HookAllocateMemoryVulkan = t.allocateDirectMemory
	HookMapMemoryVulkan = t.mapDirectMemory
	HookUnmapMemoryVulkan = func(addr uintptr) {
		t.directAllocationsMutex.Lock()
		defer t.directAllocationsMutex.Unlock()
		t.removeDirectMapping(addr)
	}
	HookFreeMemoryVulkan = t.freeDirectMemory
}

// freeDirectMemory drops the allocations based inside a released physical
// range. Their memory is destroyed now when no GPU work can reference it,
// otherwise once in-flight GPU work has finished.
func (t *GpuTranslator) freeDirectMemory(start uintptr, length uint64) {
	freed := t.unindexDirectAllocations(start, start+uintptr(length))
	if len(freed) == 0 {
		return
	}

	// Lookups happen under WorkMutex after a frame is marked active, so an
	// idle renderer cannot still hold these unindexed allocations. Games that
	// stream assets before their first submit would otherwise pile them up.
	if t.WorkMutex.TryLock() {
		if t.framesInFlight.Load() == 0 {
			for _, alloc := range freed {
				t.releaseDirectAllocation(alloc)
			}
			t.WorkMutex.Unlock()

			return
		}
		t.WorkMutex.Unlock()
	}
	for _, alloc := range freed {
		t.handles.DeferDestroyFunction(func() {
			t.releaseDirectAllocation(alloc)
		})
	}
}

// unindexDirectAllocations removes and returns the allocations based in [start, end).
func (t *GpuTranslator) unindexDirectAllocations(start, end uintptr) []DirectAllocation {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()
	var freed []DirectAllocation
	for offset, alloc := range t.directAllocations {
		if offset < start || offset >= end {
			continue
		}
		delete(t.directAllocations, offset)
		t.removeDirectMappingsOf(alloc.Buffer)
		freed = append(freed, alloc)
	}

	return freed
}

// BeginFrameWork marks a guest frame as translating or executing on the GPU.
func (t *GpuTranslator) BeginFrameWork() {
	t.framesInFlight.Add(1)
}

// EndFrameWork marks a frame's GPU work as complete.
func (t *GpuTranslator) EndFrameWork() {
	t.framesInFlight.Add(-1)
}

// removeDirectMappingsOf drops the mappings of a buffer that are still
// indexed when its memory is freed.
func (t *GpuTranslator) removeDirectMappingsOf(buffer vk.Buffer) {
	for base, alloc := range t.directMappings {
		if alloc.Buffer == buffer {
			delete(t.directMappings, base)
		}
	}
	t.directAllocationLookup.invalidate()
}

// allocateDirectMemory creates the external buffer backing a direct memory
// allocation at a physical offset.
func (t *GpuTranslator) allocateDirectMemory(offset uintptr, length uint64) {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()

	alloc, err := t.newDirectAllocation(length)
	if err != nil {
		panic(fmt.Errorf("GpuTranslator: allocate external buffer: %w", err))
	}
	alloc.DeviceAddress = t.GetBufferAddress(alloc.Buffer)
	t.directAllocations[offset] = alloc
}

// mapDirectMemory maps the external memory of the allocation at offset into
// guest address space at addr and indexes that alias too.
func (t *GpuTranslator) mapDirectMemory(addr uintptr, length uint64, offset uintptr) {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()

	alloc, ok := t.directAllocations[offset]
	if !ok {
		fmt.Printf("GpuTranslator: HookMapMemoryVulkan failed to find direct allocation for offset 0x%X\n", offset)
		return
	}
	if err := t.mapDirectAllocation(alloc, addr, length); err != nil {
		panic(fmt.Errorf("GpuTranslator: map external buffer: %w", err))
	}

	t.setDirectMapping(addr, alloc)
}

// setDirectMapping indexes an allocation mapped at guest address base. Like
// every lookup and mutation helper, it requires directAllocationsMutex.
func (t *GpuTranslator) setDirectMapping(base uintptr, alloc DirectAllocation) {
	t.directMappings[base] = alloc
	t.directAllocationLookup.invalidate()
}

// removeDirectMapping drops the mapping indexed at guest address base.
func (t *GpuTranslator) removeDirectMapping(base uintptr) {
	delete(t.directMappings, base)
	t.directAllocationLookup.invalidate()
}

// invalidate forces the next lookup to rebuild the index.
func (lookup *directAllocationLookup) invalidate() {
	lookup.indexed = false
	lookup.cached = false
}

// rebuild sorts the allocations into ranges and computes their prefix ends.
func (lookup *directAllocationLookup) rebuild(allocations map[uintptr]DirectAllocation) {
	lookup.ranges = lookup.ranges[:0]
	for base, alloc := range allocations {
		if alloc.Length == 0 {
			continue
		}

		// Inclusive ends avoid overflow at the top of the address space.
		last := ^uintptr(0)
		if alloc.Length-1 <= uint64(last-base) {
			last = base + uintptr(alloc.Length-1)
		}
		lookup.ranges = append(lookup.ranges, directAllocationRange{base: base, last: last, allocation: alloc})
	}
	sort.Slice(lookup.ranges, func(i, j int) bool { return lookup.ranges[i].base < lookup.ranges[j].base })

	var last uintptr
	for i := range lookup.ranges {
		last = max(last, lookup.ranges[i].last)
		lookup.ranges[i].prefixLast = last
	}
	lookup.indexed = true
}

// findDirectAllocation returns the allocation containing address and the
// offset into it.
func (t *GpuTranslator) findDirectAllocation(address uintptr) (DirectAllocation, uintptr, bool) {
	lookup := &t.directAllocationLookup
	if lookup.cached && address >= lookup.cacheFirst && address <= lookup.cacheLast {
		return lookup.cacheAlloc, address - lookup.cacheBase, true
	}
	if !lookup.indexed {
		lookup.rebuild(t.directMappings)
	}

	// Find the last start at or below address. If ranges overlap, prefer the
	// highest containing base, falling back to an enclosing earlier range.
	ranges := lookup.ranges
	low := sort.Search(len(ranges), func(i int) bool { return ranges[i].base > address })
	last := ^uintptr(0)
	if low < len(ranges) {
		last = ranges[low].base - 1
	}
	var first uintptr
	for i := low - 1; i >= 0 && ranges[i].prefixLast >= address; i-- {
		r := &ranges[i]
		if address <= r.last {
			// Cache only the interval where this range remains the winner.
			// Higher-base ranges already examined end before `first`; the
			// next unexamined range starts after `last`.
			lookup.cached = true
			lookup.cacheBase = r.base
			lookup.cacheFirst = max(first, r.base)
			lookup.cacheLast = min(last, r.last)
			lookup.cacheAlloc = r.allocation

			return r.allocation, address - r.base, true
		}
		first = max(first, r.last+1)
	}

	return DirectAllocation{}, 0, false
}

// GetBufferAddress returns a buffer's device address.
func (t *GpuTranslator) GetBufferAddress(buffer vk.Buffer) uint64 {
	return vulkan.GetBufferDeviceAddress(t.handles.Instance, t.handles.Device, buffer)
}

// GetLinearBuffer returns the direct allocation buffer holding a guest
// address and the offset of the address inside it.
func (t *GpuTranslator) GetLinearBuffer(address uintptr) (vk.Buffer, uintptr, error) {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()
	if alloc, offset, ok := t.findDirectAllocation(address); ok {
		return alloc.Buffer, offset, nil
	}

	return vk.NullBuffer, 0, fmt.Errorf("address 0x%X not in any known allocator", address)
}

// TranslateToHostAddress returns address when it lies in direct memory,
// which is mapped at the same host address, and zero otherwise.
func (t *GpuTranslator) TranslateToHostAddress(address uintptr) uintptr {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()
	if _, _, ok := t.findDirectAllocation(address); ok {
		return address
	}

	return 0
}

// isDirectRange reports whether both ends of a range lie in direct memory,
// under one lock.
func (t *GpuTranslator) isDirectRange(first, last uintptr) bool {
	t.directAllocationsMutex.Lock()
	_, _, firstOk := t.findDirectAllocation(first)
	_, _, lastOk := t.findDirectAllocation(last)
	t.directAllocationsMutex.Unlock()

	return firstOk && lastOk
}

// translateToDeviceAddress returns the device address of a guest address in
// direct memory, or zero.
func (t *GpuTranslator) translateToDeviceAddress(address uintptr) uint64 {
	if alloc, offset, ok := t.findDirectAllocation(address); ok {
		return alloc.DeviceAddress + uint64(offset)
	}

	return 0
}

// deviceAddressTranslation asks for the device address of a guest address
// to be written to an address translation slot.
type deviceAddressTranslation struct {
	slot    uint32
	address uintptr
}

// translateDeviceAddresses fills the requested slots of addresses under one lock.
func (t *GpuTranslator) translateDeviceAddresses(translations []deviceAddressTranslation, addresses []uint64) {
	if len(translations) == 0 {
		return
	}
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()
	for _, translation := range translations {
		addresses[translation.slot] = t.translateToDeviceAddress(translation.address)
	}
}
