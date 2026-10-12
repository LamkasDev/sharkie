package translation

import (
	"fmt"
	"sort"

	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// DirectAllocation represents a chunk of direct memory mapped to a Vulkan buffer.
type DirectAllocation struct {
	Buffer        vk.Buffer
	Memory        vk.DeviceMemory
	DeviceAddress uint64
	Length        uint64
}

type directAllocationRange struct {
	base       uintptr
	last       uintptr
	prefixLast uintptr
	allocation DirectAllocation
}

type directAllocationLookup struct {
	ranges     []directAllocationRange
	indexed    bool
	cached     bool
	cacheBase  uintptr
	cacheFirst uintptr
	cacheLast  uintptr
	cacheAlloc DirectAllocation
}

// All lookup and mutation helpers require directAllocationsMutex.
func (t *GpuTranslator) setDirectAllocation(base uintptr, alloc DirectAllocation) {
	t.directAllocations[base] = alloc
	t.directAllocationLookup.indexed = false
	t.directAllocationLookup.cached = false
}

func (t *GpuTranslator) removeDirectAllocation(base uintptr) {
	delete(t.directAllocations, base)
	t.directAllocationLookup.indexed = false
	t.directAllocationLookup.cached = false
}

func (t *GpuTranslator) findDirectAllocation(address uintptr) (DirectAllocation, uintptr, bool) {
	lookup := &t.directAllocationLookup
	if lookup.cached && address >= lookup.cacheFirst && address <= lookup.cacheLast {
		return lookup.cacheAlloc, address - lookup.cacheBase, true
	}
	if !lookup.indexed {
		lookup.ranges = lookup.ranges[:0]
		for base, alloc := range t.directAllocations {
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

	// Find the last start at or below address. If ranges overlap, prefer the
	// highest containing base, falling back to an enclosing earlier range.
	ranges := lookup.ranges
	low, high := 0, len(ranges)
	for low < high {
		mid := low + (high-low)/2
		if ranges[mid].base <= address {
			low = mid + 1
		} else {
			high = mid
		}
	}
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

func (t *GpuTranslator) GetBufferAddress(buffer vk.Buffer) uint64 {
	return vulkan.GetBufferDeviceAddress(t.handles.Instance, t.handles.Device, buffer)
}

func (t *GpuTranslator) GetLinearBuffer(address uintptr) (vk.Buffer, uintptr, error) {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()
	if alloc, offset, ok := t.findDirectAllocation(address); ok {
		return alloc.Buffer, offset, nil
	}

	return vk.NullBuffer, 0, fmt.Errorf("address 0x%X not in any known allocator", address)
}

func (t *GpuTranslator) TranslateToHostAddress(address uintptr) uintptr {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()
	if _, _, ok := t.findDirectAllocation(address); ok {
		return address
	}

	return 0
}

func (t *GpuTranslator) TranslateToDeviceAddress(address uintptr) uint64 {
	t.directAllocationsMutex.Lock()
	defer t.directAllocationsMutex.Unlock()

	return t.translateToDeviceAddress(address)
}

func (t *GpuTranslator) translateToDeviceAddress(address uintptr) uint64 {
	if alloc, offset, ok := t.findDirectAllocation(address); ok {
		return alloc.DeviceAddress + uint64(offset)
	}

	return 0
}

type deviceAddressTranslation struct {
	slot    uint32
	address uintptr
}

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
