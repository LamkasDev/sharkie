package gpu

import "math/bits"

// dwordBlockShift sizes a block at 256 bytes: 64 dwords, one valid bit each.
const dwordBlockShift = 8

// dwordBlock holds the dwords of one block and which of them are set.
type dwordBlock struct {
	valid uint64
	data  [1 << (dwordBlockShift - 2)]uint32
}

// DwordBlocks is a sparse map from dword-aligned guest addresses to dwords.
// Grouping dwords in blocks needs one map lookup per 64 dwords instead of
// one per dword, and blocks are reused across resets.
type DwordBlocks struct {
	blocks map[uintptr]*dwordBlock
	free   []*dwordBlock
}

// Reset removes every dword, keeping the blocks for reuse.
func (b *DwordBlocks) Reset() {
	for key, block := range b.blocks {
		block.valid = 0
		b.free = append(b.free, block)
		delete(b.blocks, key)
	}
}

// Empty reports whether no dword is set.
func (b *DwordBlocks) Empty() bool {
	return len(b.blocks) == 0
}

// Store sets the dwords starting at a dword-aligned address and reports
// whether any of them was already set.
func (b *DwordBlocks) Store(address uintptr, data []uint32) bool {
	if b.blocks == nil {
		b.blocks = map[uintptr]*dwordBlock{}
	}
	overlapped := false
	for len(data) != 0 {
		block := b.block(address >> dwordBlockShift)
		first := int(address>>2) & (len(block.data) - 1)
		count := min(len(data), len(block.data)-first)
		mask := spanMask(first, count)
		overlapped = overlapped || block.valid&mask != 0
		block.valid |= mask
		copy(block.data[first:first+count], data[:count])
		address += uintptr(count) * 4
		data = data[count:]
	}

	return overlapped
}

// Apply overwrites the dwords of dwords, read from a dword-aligned address,
// that are set.
func (b *DwordBlocks) Apply(address uintptr, dwords []uint32) {
	for len(dwords) != 0 {
		first := int(address>>2) & (1<<(dwordBlockShift-2) - 1)
		count := min(len(dwords), 1<<(dwordBlockShift-2)-first)
		if block, ok := b.blocks[address>>dwordBlockShift]; ok {
			valid := block.valid & spanMask(first, count)
			for valid != 0 {
				i := bits.TrailingZeros64(valid)
				dwords[i-first] = block.data[i]
				valid &= valid - 1
			}
		}
		address += uintptr(count) * 4
		dwords = dwords[count:]
	}
}

// block returns the block with a key, taking a free one when it is new.
func (b *DwordBlocks) block(key uintptr) *dwordBlock {
	if block, ok := b.blocks[key]; ok {
		return block
	}
	var block *dwordBlock
	if n := len(b.free); n != 0 {
		block = b.free[n-1]
		b.free = b.free[:n-1]
	} else {
		block = &dwordBlock{}
	}
	b.blocks[key] = block

	return block
}

// spanMask returns count bits set from bit first.
func spanMask(first, count int) uint64 {
	if count >= 64 {
		return ^uint64(0)
	}

	return (uint64(1)<<count - 1) << first
}
