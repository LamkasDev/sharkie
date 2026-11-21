package common

import "math/bits"

// maxCombinedDistances is the clip and cull distance count Vulkan
// guarantees (maxCombinedClipAndCullDistances).
const maxCombinedDistances = 8

// NearClipDistanceIndex returns the clip distance slot after the guest's
// own that emulates the hardware near-plane clip, and whether the shader
// has room for it. Pipelines enable depth clamp, which also disables
// Vulkan's near-plane clipping.
func (c SpirvVertexShaderContext) NearClipDistanceIndex() (uint32, bool) {
	clip := uint32(bits.OnesCount8(c.ClipDistEnable))
	cull := uint32(bits.OnesCount8(c.CullDistEnable))

	return clip, clip+cull < maxCombinedDistances
}

// ClipDistanceCount returns the clip distances the shader declares: the
// guest's enabled ones plus the emulated near plane when it fits.
func (c SpirvVertexShaderContext) ClipDistanceCount() uint32 {
	count, ok := c.NearClipDistanceIndex()
	if ok {
		count++
	}

	return count
}
