package gcn

import (
	"fmt"
	"math"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	vk "github.com/goki/vulkan"
	"github.com/x448/float16"
)

func TranslateLogicOp(rop3 uint32) vk.LogicOp {
	switch rop3 {
	case 0x00: // BLACKNESS
		return vk.LogicOpClear
	case 0x05:
		return vk.LogicOpAndReverse
	case 0x0A:
		return vk.LogicOpAndInverted
	case 0x0F:
		return vk.LogicOpNoOp // Not exactly, but close to some ROPs
	case 0x11: // NOTSRCERASE
		return vk.LogicOpNor
	case 0x22:
		return vk.LogicOpAndReverse
	case 0x33: // NOTSRCCOPY
		return vk.LogicOpCopyInverted
	case 0x44: // SRCERASE
		return vk.LogicOpAndInverted
	case 0x50:
		return vk.LogicOpNoOp
	case 0x55: // DSTINVERT
		return vk.LogicOpInvert
	case 0x5A: // PATINVERT
		return vk.LogicOpXor
	case 0x5F:
		return vk.LogicOpNoOp
	case 0x66: // SRCINVERT
		return vk.LogicOpXor
	case 0x77:
		return vk.LogicOpNand
	case 0x88: // SRCAND
		return vk.LogicOpAnd
	case 0x99:
		return vk.LogicOpEquivalent
	case 0xA0:
		return vk.LogicOpAnd
	case 0xA5:
		return vk.LogicOpXor
	case 0xAA:
		return vk.LogicOpNoOp
	case 0xAF:
		return vk.LogicOpNoOp
	case 0xBB: // MERGEPAINT
		return vk.LogicOpOrReverse
	case 0xCC: // SRCCOPY
		return vk.LogicOpCopy
	case 0xDD:
		return vk.LogicOpOrInverted
	case 0xEE: // SRCPAINT
		return vk.LogicOpOr
	case 0xF0: // PATCOPY
		return vk.LogicOpCopy
	case 0xF5:
		return vk.LogicOpNoOp
	case 0xFA:
		return vk.LogicOpNoOp
	case 0xFF: // WHITENESS
		return vk.LogicOpSet
	default:
		return vk.LogicOpCopy
	}
}

func ColorBufferPitch(pitch reg.CbColorPitch) uint32 {
	return (pitch.TileMax() + 1) * 8
}

func ColorBufferHeight(pitch reg.CbColorPitch, sliceReg uint32) uint32 {
	sliceTileMax := sliceReg & 0x3FFFFF // TILE_MAX for slice
	totalTiles := sliceTileMax + 1
	p := ColorBufferPitch(pitch)
	if p == 0 {
		return 1080
	}

	return (totalTiles * 64) / p
}

func TranslateClearColor(word0 uint32, word1 uint32, dataFormat uint32, numFormat uint32, compSwap uint32) []float32 {
	if compSwap != 0 && dataFormat != gcn.GcnDataFormat2_10_10_10 &&
		dataFormat != gcn.GcnDataFormat8_8_8_8 && dataFormat != gcn.GcnDataFormat16_16_16_16 &&
		dataFormat != gcn.GcnDataFormat4_4_4_4 && !ColorExportAlphaToRed(dataFormat, compSwap) {
		panic(fmt.Sprintf("unhandled comp swap %d for format %d", compSwap, dataFormat))
	}

	var r, g, b, a float32 = 0.0, 0.0, 0.0, 1.0
	switch dataFormat {
	case gcn.GcnDataFormat8, gcn.GcnDataFormat8_8:
		if !isNormFormat(numFormat) {
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
		r = normChannel(word0, 8, numFormat)
		if dataFormat == gcn.GcnDataFormat8_8 {
			g = normChannel(word0>>8, 8, numFormat)
		}
	case gcn.GcnDataFormat16:
		switch {
		case numFormat == gcn.GcnNumFormatSfloat:
			r = float16.Frombits(uint16(word0)).Float32()
		case isNormFormat(numFormat):
			r = normChannel(word0, 16, numFormat)
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat32:
		switch numFormat {
		case gcn.GcnNumFormatSfloat:
			r = math.Float32frombits(word0)
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat32_32:
		switch numFormat {
		case gcn.GcnNumFormatSfloat:
			r = math.Float32frombits(word0)
			g = math.Float32frombits(word1)
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat16_16:
		switch {
		case numFormat == gcn.GcnNumFormatSfloat:
			r = float16.Frombits(uint16(word0)).Float32()
			g = float16.Frombits(uint16(word0 >> 16)).Float32()
		case isNormFormat(numFormat):
			r = normChannel(word0, 16, numFormat)
			g = normChannel(word0>>16, 16, numFormat)
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat10_11_11:
		switch numFormat {
		case gcn.GcnNumFormatSfloat:
			// TODO: fix this.
			_ = "todo"
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat11_11_10:
		switch numFormat {
		case gcn.GcnNumFormatSfloat:
			// TODO: fix this.
			_ = "todo"
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat2_10_10_10:
		switch numFormat {
		case gcn.GcnNumFormatUnorm:
			r = float32(word0&0x3) / 255.0
			g = float32((word0>>2)&0x3FF) / 255.0
			b = float32((word0>>12)&0x3FF) / 255.0
			a = float32((word0>>22)&0x3FF) / 255.0
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
		if compSwap == 1 {
			r, b = b, r
		}
	case gcn.GcnDataFormat8_8_8_8:
		switch numFormat {
		case gcn.GcnNumFormatUnorm, gcn.GcnNumFormatSnormOgl, gcn.GcnNumFormatSrgb:
			r = float32(word0&0xFF) / 255.0
			g = float32((word0>>8)&0xFF) / 255.0
			b = float32((word0>>16)&0xFF) / 255.0
			a = float32((word0>>24)&0xFF) / 255.0
		case gcn.GcnNumFormatUint, gcn.GcnNumFormatSint:
			r = float32(word0 & 0xFF)
			g = float32((word0 >> 8) & 0xFF)
			b = float32((word0 >> 16) & 0xFF)
			a = float32((word0 >> 24) & 0xFF)
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
		if compSwap == 1 {
			r, b = b, r
		}
		if numFormat == gcn.GcnNumFormatSnormOgl || numFormat == gcn.GcnNumFormatSrgb {
			r, g, b = srgbToLinear(r), srgbToLinear(g), srgbToLinear(b)
		}
	case gcn.GcnDataFormat4_4_4_4:
		// The clear word is in memory order; R4G4B4A4 holds A, B, G, R
		// from the lowest nibble, independent of the target's swap mode.
		if numFormat != gcn.GcnNumFormatUnorm {
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
		a = float32(word0&0xF) / 15.0
		b = float32((word0>>4)&0xF) / 15.0
		g = float32((word0>>8)&0xF) / 15.0
		r = float32((word0>>12)&0xF) / 15.0
	case gcn.GcnDataFormat16_16_16_16:
		switch numFormat {
		case gcn.GcnNumFormatSfloat:
			r = float16.Frombits(uint16(word0)).Float32()
			g = float16.Frombits(uint16(word0 >> 16)).Float32()
			b = float16.Frombits(uint16(word1)).Float32()
			a = float16.Frombits(uint16(word1 >> 16)).Float32()
		case gcn.GcnNumFormatUnorm:
			r = float32(word0&0xFFFF) / 65535.0
			g = float32(word0>>16) / 65535.0
			b = float32(word1&0xFFFF) / 65535.0
			a = float32(word1>>16) / 65535.0
		case gcn.GcnNumFormatSnorm:
			r = max(float32(int16(word0))/32767.0, -1)
			g = max(float32(int16(word0>>16))/32767.0, -1)
			b = max(float32(int16(word1))/32767.0, -1)
			a = max(float32(int16(word1>>16))/32767.0, -1)
		default:
			panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
		}
	case gcn.GcnDataFormat32_32_32_32:
		// The two clear words cannot hold a 128-bit texel, so start such surfaces
		// at zero, which has the same bits for float and integer formats.
		a = 0
	default:
		panic(fmt.Sprintf("unhandled clear color format %d (number type %d)", dataFormat, numFormat))
	}

	return []float32{r, g, b, a}
}

// isNormFormat reports whether clear words of this number type decode as unorm or snorm.
func isNormFormat(numFormat uint32) bool {
	return numFormat == gcn.GcnNumFormatUnorm || numFormat == gcn.GcnNumFormatSnorm
}

// normChannel decodes the low bits of word as a unorm or snorm channel.
func normChannel(word uint32, bits uint, numFormat uint32) float32 {
	mask := uint32(1)<<bits - 1
	if numFormat == gcn.GcnNumFormatSnorm {
		// Sign-extend; the most negative code clamps to -1.
		value := int32(word<<(32-bits)) >> (32 - bits)
		return max(float32(value)/float32(mask>>1), -1)
	}

	return float32(word&mask) / float32(mask)
}

func srgbToLinear(value float32) float32 {
	if value <= 0.04045 {
		return value / 12.92
	}
	return float32(math.Pow((float64(value)+0.055)/1.055, 2.4))
}
