package video

type VideoOutPixelFormat uint32

const (
	VideoOutPixelFormat_A8R8G8B8_SRGB         = VideoOutPixelFormat(0x80000000)
	VideoOutPixelFormat_A8B8G8R8_SRGB         = VideoOutPixelFormat(0x80002200)
	VideoOutPixelFormat_A2R10G10B10           = VideoOutPixelFormat(0x88060000)
	VideoOutPixelFormat_A2R10G10B10_SRGB      = VideoOutPixelFormat(0x88000000)
	VideoOutPixelFormat_A2R10G10B10_BT2020_PQ = VideoOutPixelFormat(0x88740000)
	VideoOutPixelFormat_A16R16G16B16A16_FLOAT = VideoOutPixelFormat(0xC1060000)
)

type VideoOutTilingMode uint32

const (
	VideoOutTilingModeTile   = VideoOutTilingMode(0)
	VideoOutTilingModeLinear = VideoOutTilingMode(1)
)

type VideoOutAspectRatio uint32

const VideoOutAspectRatio_16_9 = VideoOutAspectRatio(0)

const (
	SCE_VIDEO_OUT_ERROR_INVALID_VALUE       = uintptr(0x80A20002)
	SCE_VIDEO_OUT_ERROR_INVALID_INDEX       = uintptr(0x8029000A)
	SCE_VIDEO_OUT_ERROR_INVALID_HANDLE      = uintptr(0x80A2000B)
	SCE_VIDEO_OUT_ERROR_INVALID_EVENT_QUEUE = uintptr(0x80A2000C)
	SCE_VIDEO_OUT_ERROR_INVALID_POINTER     = uintptr(0x80A20011)
	SCE_VIDEO_OUT_ERROR_UNSUPPORTED_MODE    = uintptr(0x80A2001B)
	SCE_VIDEO_OUT_ERROR_FLIP_QUEUE_FULL     = uintptr(0x80A20032)
	SCE_VIDEO_OUT_ERROR_NOT_IMPLEMENTED     = uintptr(0x80A200FF)
)
