package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvCommon "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/gookit/color"
)

// Every bind's images live in the frame's image table: one descriptor set
// whose arrays hold every image bound this frame. A bind takes a contiguous
// range per push constant range and pushes its base, which shaders add to
// their stage-relative binding indices.

// imageTableRange identifies the push constant range a stage reads its
// image table base from.
type imageTableRange int

const (
	// imageTableRangeVertex is shared by vertex and geometry shaders.
	imageTableRangeVertex imageTableRange = iota
	imageTableRangeFragment
	imageTableRangeCompute
	imageTableRangeCount
)

// imageTableBases holds a bind's first table slot per range.
type imageTableBases [imageTableRangeCount]uint32

// stageImageTableRange returns the range a shader stage's images use.
func stageImageTableRange(stage gcn.GcnShaderStage) imageTableRange {
	switch stage {
	case gcn.GcnShaderStageFragment:
		return imageTableRangeFragment
	case gcn.GcnShaderStageCompute:
		return imageTableRangeCompute
	default:
		return imageTableRangeVertex
	}
}

// resetImageTable starts a ring work's allocations after the fallback slot.
func (t *GpuTranslator) resetImageTable() {
	t.imageTableCursor = imageTableFallbackSlot + 1
	t.imageTableOverflowed = false
}

// allocateImageTable reserves the table slots a bind's image bindings need
// in each range. When the table is full it reports false; the bind then
// writes nothing and samples whatever this frame's first slots hold.
func (t *GpuTranslator) allocateImageTable(scratch *resourceBindingScratch) (imageTableBases, bool) {
	var needed imageTableBases
	for i, binding := range scratch.imageBindings {
		if binding.Type == spirvCommon.SpirvShaderResourceTypeImage {
			r := scratch.imageRanges[i]
			needed[r] = max(needed[r], binding.BindingIndex+1)
		}
	}
	total := needed[imageTableRangeVertex] + needed[imageTableRangeFragment] + needed[imageTableRangeCompute]
	if total == 0 {
		return imageTableBases{}, true
	}
	if t.imageTableCursor+total > spirvStructs.ImageTableSize {
		if !t.imageTableOverflowed {
			logger.Printf("[%s] Image table overflow in frame %d (%d slots)!\n", color.Red.Sprint("GPU"), t.currentGuestFrame, spirvStructs.ImageTableSize)
			t.imageTableOverflowed = true
		}

		return imageTableBases{}, false
	}

	var bases imageTableBases
	for r, count := range needed {
		if count != 0 {
			bases[r] = t.imageTableCursor
			t.imageTableCursor += count
		}
	}

	return bases, true
}
