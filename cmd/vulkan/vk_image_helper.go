package vulkan

const (
	tileModeDisplayLinearAligned = 8
	tileModeDisplayLinearGeneral = 31
)

func isLinearTileMode(tilingIndex uint8) bool {
	return tilingIndex == tileModeDisplayLinearAligned || tilingIndex == tileModeDisplayLinearGeneral
}

func is1DTiledMode(tilingIndex uint8) bool {
	switch tilingIndex {
	case 5, 9, 13, 19: // Depth1DThin, Display1DThin, Thin1DThin, Thick1DThick
		return true
	default:
		return false
	}
}

func isMacroTiledMode(tilingIndex uint8) bool {
	return !isLinearTileMode(tilingIndex) && !is1DTiledMode(tilingIndex)
}

func usesDisplayMicroTiling(tilingIndex uint8) bool {
	switch tilingIndex {
	case 6, 7, 8, 9, 10, 11, 12, 31:
		return true
	default:
		return false
	}
}

func usesThickMicroTiling(tilingIndex uint8) bool {
	return tilingIndex == 19 // Thick1DThick (8x8x4 micro-tiles).
}

// Buffer slices include the padded rows used by the detiler.
func (image *VulkanImage) bufferCopyHeight(height uint32) uint32 {
	if isLinearTileMode(image.Descriptor.TilingIndex) {
		return height
	}
	height = (height + 7) &^ uint32(7)
	if image.GetLinearDimensions().IsBlock {
		height *= 4 // Vulkan strides are in texels, not compressed blocks.
	}

	return height
}
