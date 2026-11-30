package vulkan

import (
	gcn2 "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
)

// MipLayout locates one mip level in guest memory. A level stores its array
// layers back to back, LayerSize bytes apart, so Size spans all of them.
type MipLayout struct {
	Offset    int
	Size      int
	LayerSize int
	Layers    int
	Pitch     int
	Height    int
	Width     int
	Depth     int
}

// arrayLayerCount returns the array layers of a descriptor's image type;
// cube faces count as layers. Depth is already decoded from the hardware's
// count minus one, and overcounting would track neighboring guest memory.
func arrayLayerCount(descriptor spirvStructs.ImageDescriptor) uint32 {
	switch descriptor.InferredType() {
	case gcn2.GcnImageTypeCubeOrArray:
		return max(uint32(descriptor.Depth), 1) * 6
	case gcn2.GcnImageTypeColor1DArray, gcn2.GcnImageTypeColor2DArray, gcn2.GcnImageTypeColor2DMsaaArray:
		return max(uint32(descriptor.Depth), 1)
	default:
		return 1
	}
}

func bitCeil(v uint32) uint32 {
	if v <= 1 {
		return 1
	}
	v--
	v |= v >> 1
	v |= v >> 2
	v |= v >> 4
	v |= v >> 8
	v |= v >> 16
	return v + 1
}

func imageSizeLinearAligned(pitch, height, bpp, numSamples uint32) (pitchAligned, heightAligned uint32, size int) {
	pitchAlign := max(uint32(8), 64/((bpp+7)/8))
	pitchAligned = (pitch + pitchAlign - 1) &^ (pitchAlign - 1)
	heightAligned = height
	logSz := pitchAligned * heightAligned * numSamples
	sliceAlign := max(uint32(64), 256/((bpp+7)/8))
	for logSz%sliceAlign != 0 {
		pitchAligned += pitchAlign
		logSz = pitchAligned * heightAligned * numSamples
	}

	return pitchAligned, heightAligned, int((logSz*bpp + 7) / 8)
}

func imageSizeMicroTiled(pitch, height, thickness, bpp, numSamples uint32) (pitchAligned, heightAligned uint32, size int) {
	const pitchAlign, heightAlign uint32 = 8, 8
	pitchAligned = (pitch + pitchAlign - 1) &^ (pitchAlign - 1)
	heightAligned = (height + heightAlign - 1) &^ (heightAlign - 1)
	logSz := (pitchAligned * heightAligned * bpp * numSamples) / 8
	for (logSz*thickness)%256 != 0 {
		pitchAligned += pitchAlign
		logSz = (pitchAligned * heightAligned * bpp * numSamples) / 8
	}

	return pitchAligned, heightAligned, int(logSz)
}

// macroTileAlignment returns the texel pitch and height a macro-tiled level
// pads to, for a texel size in bits.
func macroTileAlignment(bpp uint32, tilingIndex uint8) (pitchAlign, heightAlign uint32) {
	switch bpp {
	case 8: // 1 byte
		pitchAlign, heightAlign = 256, 128
	case 16: // 2 bytes
		pitchAlign, heightAlign = 128, 128
	case 32: // 4 bytes
		pitchAlign, heightAlign = 128, 64
	default:
		pitchAlign, heightAlign = 64, 64
	}
	if tilingIndex == 14 && bpp == 64 {
		pitchAlign = 128 // Thin2DThin mode 3 (16 banks, aspect 2).
	}

	return pitchAlign, heightAlign
}

func imageSizeMacroTiled(pitch, height, thickness, bpp, numSamples uint32, tilingIndex uint8) (pitchAligned, heightAligned uint32, size int) {
	pitchAlign, heightAlign := macroTileAlignment(bpp, tilingIndex)
	pitchAligned = (pitch + pitchAlign - 1) &^ (pitchAlign - 1)
	heightAligned = (height + heightAlign - 1) &^ (heightAlign - 1)
	logSz := (pitchAligned * heightAligned * bpp * numSamples) / 8

	return pitchAligned, heightAligned, int(logSz)
}

// tileModeForMip downgrades mip levels of Thin2DThin textures smaller than a
// macro tile to 1D thin tiles. The threshold must match the macro padding, or
// small levels of 1- and 2-byte formats pad to whole macro tiles and the
// chain overruns the guest allocation.
func tileModeForMip(descriptor spirvStructs.ImageDescriptor, mip, bytesPerPixel uint32) uint8 {
	if descriptor.TilingIndex != 14 || mip == 0 {
		return descriptor.TilingIndex
	}
	w, h := mipTexelSize(descriptor.Width, descriptor.Height, descriptor.Pitch, uint8(mip), descriptor.Pow2Pad)
	if descriptor.DataFormat >= gcn2.GcnDataFormatBC1 && descriptor.DataFormat <= gcn2.GcnDataFormatBC7 {
		w, h = max((w+3)/4, 1), max((h+3)/4, 1)
	}
	pitchAlign, heightAlign := macroTileAlignment(bytesPerPixel*8, descriptor.TilingIndex)
	if w < pitchAlign || h < heightAlign {
		return 13
	}

	return descriptor.TilingIndex
}

func mipTexelSize(baseWidth, baseHeight, basePitch uint16, level uint8, pow2Pad bool) (uint32, uint32) {
	mipW := uint32(basePitch) >> level
	mipH := uint32(baseHeight) >> level
	if mipW < 1 {
		mipW = 1
	}
	if mipH < 1 {
		mipH = 1
	}
	if pow2Pad {
		mipW = bitCeil(mipW)
		mipH = bitCeil(mipH)
	}

	return mipW, mipH
}

func computeMipLayouts(descriptor spirvStructs.ImageDescriptor, numLevels uint8) []MipLayout {
	if numLevels < 1 {
		numLevels = 1
	}
	if numLevels > 16 {
		numLevels = 16
	}

	_, bpp := gcn.TranslateGcnFormat(descriptor.DataFormat, descriptor.NumFormat, 0)
	bpp *= 8
	isBlock := descriptor.DataFormat >= gcn2.GcnDataFormatBC1 && descriptor.DataFormat <= gcn2.GcnDataFormatBC7

	layers := arrayLayerCount(descriptor)
	layouts := make([]MipLayout, numLevels)
	guestSize := 0
	for mip := range numLevels {
		tilingIndex := tileModeForMip(descriptor, uint32(mip), bpp/8)
		mipW, mipH := mipTexelSize(descriptor.Width, descriptor.Height, descriptor.Pitch, uint8(mip), descriptor.Pow2Pad)
		if isBlock {
			mipW = (mipW + 3) / 4
			mipH = (mipH + 3) / 4
		}
		if mipW < 1 {
			mipW = 1
		}
		if mipH < 1 {
			mipH = 1
		}

		var pitchAligned, heightAligned uint32
		var size int
		thickness := uint32(1)
		if usesThickMicroTiling(tilingIndex) {
			thickness = 4
		}
		depth := mipDepth(descriptor, uint32(mip))
		if descriptor.Pow2Pad {
			depth = bitCeil(depth)
		}
		depth = (depth + thickness - 1) &^ (thickness - 1)
		if isLinearTileMode(tilingIndex) {
			pitchAligned, heightAligned, size = imageSizeLinearAligned(mipW, mipH, bpp, 1)
		} else if is1DTiledMode(tilingIndex) {
			pitchAligned, heightAligned, size = imageSizeMicroTiled(mipW, mipH, thickness, bpp, 1)
		} else if isMacroTiledMode(tilingIndex) {
			pitchAligned, heightAligned, size = imageSizeMacroTiled(mipW, mipH, 1, bpp, 1, tilingIndex)
		} else {
			pitchAligned, heightAligned, size = imageSizeMicroTiled(mipW, mipH, 1, bpp, 1)
		}

		if isBlock {
			pitchAligned = max(pitchAligned*4, 32)
			heightAligned = max(heightAligned*4, 32)
		}

		texW := max(uint32(descriptor.Width)>>uint(mip), 1)
		texH := max(uint32(descriptor.Height)>>uint(mip), 1)
		texHeight := int(heightAligned)
		if int(texH) < texHeight {
			texHeight = int(texH)
		}
		layouts[mip] = MipLayout{
			Offset: guestSize,
			Size:   size,
			Pitch:  int(pitchAligned),
			Height: texHeight,
			Width:  int(texW),
			Depth:  int(depth),
		}
		layouts[mip].LayerSize = layouts[mip].Size * int(depth)
		layouts[mip].Layers = int(layers)
		layouts[mip].Size = layouts[mip].LayerSize * int(layers)
		guestSize += layouts[mip].Size
	}

	return layouts
}

func mipLevelCount(descriptor spirvStructs.ImageDescriptor) uint8 {
	if descriptor.InferredType() == gcn2.GcnImageTypeColor3D {
		// The descriptor already contains the last allocated mip level.
		return min(descriptor.LastLevel+1, 16)
	}
	maxDim := max(descriptor.Width, descriptor.Height)
	computed := 1
	for maxDim > 1 {
		maxDim /= 2
		computed++
	}
	fromDesc := int(descriptor.LastLevel) + 1
	count := max(computed, fromDesc)
	if count > 16 {
		count = 16
	}

	return uint8(count)
}

func mipDepth(descriptor spirvStructs.ImageDescriptor, mip uint32) uint32 {
	if descriptor.InferredType() == gcn2.GcnImageTypeColor3D {
		// NewImageDescriptor has already decoded the hardware's depth-minus-one.
		return max(uint32(descriptor.Depth)>>mip, 1)
	}

	return 1
}
