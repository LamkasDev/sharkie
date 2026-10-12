package translation

import (
	"math"

	vk "github.com/goki/vulkan"
)

type dynamicStateCache struct {
	viewport recordedValue[[6]uint32]
	scissor  recordedValue[[4]uint32]
	blend    recordedValue[[4]uint32]
}

type recordedValue[T comparable] struct {
	value T
	valid bool
}

func (s *recordedValue[T]) update(value T) bool {
	if s.valid && s.value == value {
		return false
	}
	s.value, s.valid = value, true
	return true
}

func viewportKey(v vk.Viewport) [6]uint32 {
	// Bit comparisons preserve signed zero and make equal NaN payloads stable.
	return [6]uint32{
		math.Float32bits(v.X), math.Float32bits(v.Y),
		math.Float32bits(v.Width), math.Float32bits(v.Height),
		math.Float32bits(v.MinDepth), math.Float32bits(v.MaxDepth),
	}
}

func scissorKey(s vk.Rect2D) [4]uint32 {
	return [4]uint32{uint32(s.Offset.X), uint32(s.Offset.Y), s.Extent.Width, s.Extent.Height}
}
