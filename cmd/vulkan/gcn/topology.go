package gcn

import (
	"fmt"

	vk "github.com/goki/vulkan"
)

// VGT_PRIMITIVE_TYPE values.
const (
	PrimTypeNone          = 0
	PrimTypePointList     = 1
	PrimTypeLineList      = 2
	PrimTypeLineStrip     = 3
	PrimTypeTriList       = 4
	PrimTypeTriFan        = 5
	PrimTypeTriStrip      = 6
	PrimTypePatch         = 9
	PrimTypeLineListAdj   = 10
	PrimTypeLineStripAdj  = 11
	PrimTypeTriListAdj    = 12
	PrimTypeTriStripAdj   = 13
	PrimTypeTriWithWFlags = 16
	PrimTypeRectList      = 17
	PrimTypeLineLoop      = 18
	PrimTypeQuadList      = 19
)

var primTypeNames = map[uint32]string{
	PrimTypePointList:     "POINTLIST",
	PrimTypeLineList:      "LINELIST",
	PrimTypeLineStrip:     "LINESTRIP",
	PrimTypeTriList:       "TRILIST",
	PrimTypeTriFan:        "TRIFAN",
	PrimTypeTriStrip:      "TRISTRIP",
	PrimTypePatch:         "PATCH",
	PrimTypeLineListAdj:   "LINELIST_ADJ",
	PrimTypeLineStripAdj:  "LINESTRIP_ADJ",
	PrimTypeTriListAdj:    "TRILIST_ADJ",
	PrimTypeTriStripAdj:   "TRISTRIP_ADJ",
	PrimTypeTriWithWFlags: "TRI_WITH_WFLAGS",
	PrimTypeRectList:      "RECTLIST",
	PrimTypeLineLoop:      "LINELOOP",
	PrimTypeQuadList:      "QUADLIST",
}

// PrimTypeName returns the register name of a primitive type for logs.
func PrimTypeName(primType uint32) string {
	if name, ok := primTypeNames[primType]; ok {
		return name
	}

	return fmt.Sprintf("UNKNOWN(%d)", primType)
}

// TranslateTopology maps a primitive type to the Vulkan topology that draws
// it, panicking on types with no emulation.
func TranslateTopology(primType uint32) vk.PrimitiveTopology {
	switch primType {
	case PrimTypePointList:
		return vk.PrimitiveTopologyPointList
	case PrimTypeLineList:
		return vk.PrimitiveTopologyLineList
	case PrimTypeLineStrip:
		return vk.PrimitiveTopologyLineStrip
	case PrimTypeTriList, PrimTypeTriWithWFlags:
		return vk.PrimitiveTopologyTriangleList
	case PrimTypeTriFan:
		return vk.PrimitiveTopologyTriangleFan
	case PrimTypeTriStrip:
		return vk.PrimitiveTopologyTriangleStrip
	case PrimTypePatch, PrimTypeRectList, PrimTypeQuadList:
		// Rect and quad lists are emulated via tessellation.
		return vk.PrimitiveTopologyPatchList
	case PrimTypeLineListAdj:
		return vk.PrimitiveTopologyLineListWithAdjacency
	case PrimTypeLineStripAdj:
		return vk.PrimitiveTopologyLineStripWithAdjacency
	case PrimTypeTriListAdj:
		return vk.PrimitiveTopologyTriangleListWithAdjacency
	case PrimTypeTriStripAdj:
		return vk.PrimitiveTopologyTriangleStripWithAdjacency
	default:
		// NONE, LINELOOP, QUADSTRIP, POLYGON and the 2D types.
		panic(fmt.Sprintf("unsupported primitive type %s", PrimTypeName(primType)))
	}
}

// TessellationPatchPoints returns the patch size of a primitive type emulated
// through tessellation, or zero when it needs none.
func TessellationPatchPoints(primType uint32) uint32 {
	switch primType {
	case PrimTypeRectList:
		return 3
	case PrimTypeQuadList:
		return 4
	default:
		return 0
	}
}
