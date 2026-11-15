package translation

import (
	"math"

	vk "github.com/goki/vulkan"
)

// dynamicStateCache holds the dynamic state recorded into the current
// command buffer, so unchanged values are not recorded again.
type dynamicStateCache struct {
	viewport recordedValue[[6]uint32]
	scissor  recordedValue[[4]uint32]
	blend    recordedValue[[4]uint32]
}

// recordedValue is one recorded dynamic state value.
type recordedValue[T comparable] struct {
	value T
	valid bool
}

// update stores value and reports whether it differs from the recorded one.
func (s *recordedValue[T]) update(value T) bool {
	if s.valid && s.value == value {
		return false
	}
	s.value, s.valid = value, true

	return true
}

// viewportKey returns a viewport's comparable bit pattern.
func viewportKey(v vk.Viewport) [6]uint32 {
	// Bit comparisons preserve signed zero and make equal NaN payloads stable.
	return [6]uint32{
		math.Float32bits(v.X), math.Float32bits(v.Y),
		math.Float32bits(v.Width), math.Float32bits(v.Height),
		math.Float32bits(v.MinDepth), math.Float32bits(v.MaxDepth),
	}
}

// scissorKey returns a scissor's comparable value.
func scissorKey(s vk.Rect2D) [4]uint32 {
	return [4]uint32{uint32(s.Offset.X), uint32(s.Offset.Y), s.Extent.Width, s.Extent.Height}
}
