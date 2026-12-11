package libc

import (
	"sync"
	"unsafe"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/langhuihui/gomem"
)

// GlobalGoAllocator should be used for implicit allocations (inside init stubs, etc.)
var GlobalGoAllocator *GoAllocator

// Default alignment is 32 bytes.
// https://lists.llvm.org/pipermail/cfe-commits/Week-of-Mon-20180305/221024.html.
const (
	AllocationAlignment  = 32
	AllocationHeaderSize = 16
)

type GoAllocator struct {
	Allocator   *gomem.ScalableMemoryAllocator
	Allocations map[uintptr][]byte
	Lock        sync.Mutex
}

// NewGoAllocator creates a new instance of GoAllocator.
func NewGoAllocator() *GoAllocator {
	goAllocator := &GoAllocator{
		Allocations: map[uintptr][]byte{},
		Lock:        sync.Mutex{},
	}
	goAllocator.Allocator = gomem.NewScalableMemoryAllocator(1<<30, 0)
	goMmapHint := uintptr(0x200000000)
	goMmapHintMu := sync.Mutex{}
	goAllocator.Allocator.CustomAllocator = func(size int, hint uintptr) []byte {
		if hint == 0 {
			goMmapHintMu.Lock()
			hint = goMmapHint
			goMmapHint = (goMmapHint + uintptr(size) + 0x1FFFFF) &^ 0x1FFFFF
			goMmapHintMu.Unlock()
		}
		HookAllocateMemoryVulkan(hint, uint64(size))
		HookMapMemoryVulkan(hint, uint64(size), hint)

		return unsafe.Slice((*byte)(unsafe.Pointer(hint)), size)
	}

	return goAllocator
}

// NewGoAllocatorFromBuffer creates a new instance of GoAllocator using an already mapped buffer, and makes it non-expandable.
func NewGoAllocatorFromBuffer(base uintptr, capacity uintptr) *GoAllocator {
	goAllocator := &GoAllocator{
		Allocations: map[uintptr][]byte{},
		Lock:        sync.Mutex{},
	}
	goAllocator.Allocator = gomem.NewScalableMemoryAllocator(int(capacity), base)
	goAllocator.Allocator.Expandable = false
	goAllocator.Allocator.AddPreallocated(unsafe.Slice((*byte)(unsafe.Pointer(base)), int(capacity)))

	return goAllocator
}

func (allocator *GoAllocator) Malloc(size uintptr) uintptr {
	return allocator.MallocAligned(size, AllocationAlignment)
}

// MallocAligned allocates size bytes at the given alignment, but at least
// AllocationAlignment, tracking the block by the returned pointer.
func (allocator *GoAllocator) MallocAligned(size, alignment uintptr) uintptr {
	if size == 0 {
		size = 1
	}

	// Like dlmalloc, never align below the default; games use aligned vector
	// stores on blocks they requested with a smaller alignment.
	alignment = max(alignment, AllocationAlignment)
	allocator.Lock.Lock()
	defer allocator.Lock.Unlock()

	// We need 16-bytes for header and 15-bytes for worst case alignment.
	allocatedSize := size + AllocationHeaderSize + (alignment - 1)
	dataSlice := allocator.Allocator.Malloc(int(allocatedSize))
	if len(dataSlice) == 0 {
		return 0
	}
	address := uintptr(unsafe.Pointer(&dataSlice[0]))
	alignedAddress := (address + AllocationHeaderSize + (alignment - 1)) & ^uintptr(alignment-1)
	headerAddress := alignedAddress - AllocationHeaderSize
	allocator.Allocations[alignedAddress] = dataSlice

	// Write header (0 - original pointer, 8 - allocated size).
	*(*uintptr)(unsafe.Pointer(headerAddress)) = address
	*(*uintptr)(unsafe.Pointer(headerAddress + 8)) = uintptr(allocatedSize)

	return alignedAddress
}

// Free releases a block, reporting false for a pointer this allocator never
// returned. It never reads memory around unknown pointers.
func (allocator *GoAllocator) Free(ptr uintptr) bool {
	if ptr == 0 {
		return true
	}
	allocator.Lock.Lock()
	defer allocator.Lock.Unlock()

	dataSlice, exists := allocator.Allocations[ptr]
	if !exists {
		return false
	}
	delete(allocator.Allocations, ptr)

	return allocator.Allocator.Free(dataSlice)
}

func (allocator *GoAllocator) Realloc(ptr uintptr, newSize uintptr) uintptr {
	return allocator.ReallocAligned(ptr, newSize, AllocationAlignment)
}

// ReallocAligned moves a block into a new allocation of newSize bytes,
// returning 0 and leaving ptr untouched when ptr is not one of ours.
func (allocator *GoAllocator) ReallocAligned(ptr uintptr, newSize uintptr, alignment uintptr) uintptr {
	if ptr == 0 {
		return allocator.MallocAligned(newSize, alignment)
	}
	if newSize == 0 {
		allocator.Free(ptr)
		return 0
	}
	oldUserSize := allocator.UsableSize(ptr)
	if oldUserSize == 0 {
		return 0
	}
	newAddress := allocator.MallocAligned(newSize, alignment)
	if newAddress == 0 {
		return 0
	}

	// Copy contents.
	copySize := min(oldUserSize, newSize)
	copy(
		unsafe.Slice((*byte)(unsafe.Pointer(newAddress)), copySize),
		unsafe.Slice((*byte)(unsafe.Pointer(ptr)), copySize),
	)
	allocator.Free(ptr)

	return newAddress
}

// UsableSize returns the bytes available at ptr, or 0 for unknown pointers.
func (allocator *GoAllocator) UsableSize(ptr uintptr) uintptr {
	if ptr == 0 {
		return 0
	}
	allocator.Lock.Lock()
	defer allocator.Lock.Unlock()

	dataSlice, exists := allocator.Allocations[ptr]
	if !exists {
		return 0
	}
	address := uintptr(unsafe.Pointer(&dataSlice[0]))

	return uintptr(len(dataSlice)) - (ptr - address)
}

func SetupGoAllocator() {
	GlobalGoAllocator = NewGoAllocator()
}
