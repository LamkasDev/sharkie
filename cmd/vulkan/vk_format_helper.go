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
