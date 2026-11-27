package vulkan

import vk "github.com/goki/vulkan"

// Storage writes access encoded bytes; only sampled/attachment views perform
// sRGB conversion. These formats are compatible mutable views of the same image.
func StorageImageFormat(format vk.Format) vk.Format {
	switch format {
	case vk.FormatR8Srgb:
		return vk.FormatR8Unorm
	case vk.FormatR8g8Srgb:
		return vk.FormatR8g8Unorm
	case vk.FormatR8g8b8Srgb:
		return vk.FormatR8g8b8Unorm
	case vk.FormatB8g8r8Srgb:
		return vk.FormatB8g8r8Unorm
	case vk.FormatR8g8b8a8Srgb:
		return vk.FormatR8g8b8a8Unorm
	case vk.FormatB8g8r8a8Srgb:
		return vk.FormatB8g8r8a8Unorm
	case vk.FormatA8b8g8r8SrgbPack32:
		return vk.FormatA8b8g8r8UnormPack32
	default:
		return format
	}
}

// ShaderViewFormat maps a 32-bit-per-channel integer format to the float
// format of the same layout. Shaders declare images as float, and float loads
// and stores of 32-bit channels carry the integer bits unchanged; a view of
// the integer format itself leaves those accesses undefined. Single-channel
// formats keep their type for image atomics.
func ShaderViewFormat(format vk.Format) vk.Format {
	switch format {
	case vk.FormatR32g32b32a32Uint, vk.FormatR32g32b32a32Sint:
		return vk.FormatR32g32b32a32Sfloat
	case vk.FormatR32g32Uint, vk.FormatR32g32Sint:
		return vk.FormatR32g32Sfloat
	default:
		return format
	}
}

// PresentationFormat maps a flipped image's format to one video-out can scan
// out. Integer formats come from the game also using the buffer as an integer
// texture; the display reads the same bits as normalized color.
func PresentationFormat(format vk.Format) vk.Format {
	switch format {
	case vk.FormatR8g8b8a8Uint, vk.FormatR8g8b8a8Sint, vk.FormatR8g8b8a8Uscaled, vk.FormatR8g8b8a8Sscaled:
		return vk.FormatR8g8b8a8Unorm
	case vk.FormatB8g8r8a8Uint, vk.FormatB8g8r8a8Sint, vk.FormatB8g8r8a8Uscaled, vk.FormatB8g8r8a8Sscaled:
		return vk.FormatB8g8r8a8Unorm
	case vk.FormatA8b8g8r8UintPack32, vk.FormatA8b8g8r8SintPack32:
		return vk.FormatA8b8g8r8UnormPack32
	case vk.FormatA2b10g10r10UintPack32, vk.FormatA2b10g10r10SintPack32:
		return vk.FormatA2b10g10r10UnormPack32
	case vk.FormatA2r10g10b10UintPack32, vk.FormatA2r10g10b10SintPack32:
		return vk.FormatA2r10g10b10UnormPack32
	case vk.FormatR16g16b16a16Uint, vk.FormatR16g16b16a16Sint:
		return vk.FormatR16g16b16a16Unorm
	default:
		return format
	}
}

func IsDepthFormat(format vk.Format) bool {
	switch format {
	case vk.FormatD16Unorm, vk.FormatD16UnormS8Uint, vk.FormatD24UnormS8Uint, vk.FormatD32Sfloat, vk.FormatD32SfloatS8Uint:
		return true
	default:
		return false
	}
}

func GetFormatAspectFlags(format vk.Format) vk.ImageAspectFlags {
	if !IsDepthFormat(format) {
		return vk.ImageAspectFlags(vk.ImageAspectColorBit)
	}
	if format == vk.FormatD32Sfloat || format == vk.FormatD16Unorm {
		return vk.ImageAspectFlags(vk.ImageAspectDepthBit)
	}

	return vk.ImageAspectFlags(vk.ImageAspectDepthBit | vk.ImageAspectStencilBit)
}

// RedBlueSwappedFormat returns the 8-bit four-channel format of the opposite
// byte order (RGBA for BGRA and back), or false for any other format.
func RedBlueSwappedFormat(format vk.Format) (vk.Format, bool) {
	pairs := [][2]vk.Format{
		{vk.FormatR8g8b8a8Unorm, vk.FormatB8g8r8a8Unorm},
		{vk.FormatR8g8b8a8Snorm, vk.FormatB8g8r8a8Snorm},
		{vk.FormatR8g8b8a8Uscaled, vk.FormatB8g8r8a8Uscaled},
		{vk.FormatR8g8b8a8Sscaled, vk.FormatB8g8r8a8Sscaled},
		{vk.FormatR8g8b8a8Uint, vk.FormatB8g8r8a8Uint},
		{vk.FormatR8g8b8a8Sint, vk.FormatB8g8r8a8Sint},
		{vk.FormatR8g8b8a8Srgb, vk.FormatB8g8r8a8Srgb},
	}
	for _, pair := range pairs {
		switch format {
		case pair[0]:
			return pair[1], true
		case pair[1]:
			return pair[0], true
		}
	}

	return format, false
}

// IsBgraFormat reports whether an 8-bit four-channel format stores blue in its first byte.
func IsBgraFormat(format vk.Format) bool {
	switch format {
	case vk.FormatB8g8r8a8Unorm, vk.FormatB8g8r8a8Snorm, vk.FormatB8g8r8a8Uscaled,
		vk.FormatB8g8r8a8Sscaled, vk.FormatB8g8r8a8Uint, vk.FormatB8g8r8a8Sint, vk.FormatB8g8r8a8Srgb:
		return true
	default:
		return false
	}
}
