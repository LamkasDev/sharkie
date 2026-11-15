package gnm_driver

import (
	"sync/atomic"
	"unsafe"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gpu/pm4"
)

// gnmFrameInitSequence is the default state the system submits ahead of a
// frame's first command buffer (SDK 3.50+ base-mode sequence).
var gnmFrameInitSequence = [...]uint32{
	0xC0001200, 0, // IT_CLEAR_STATE

	0xC0017600, 0x216, 0xFFFFFFFF,
	0xC0017600, 0x217, 0xFFFFFFFF,
	0xC0017600, 0x215, 0,
	0xC0016900, 0x2F9, 0x2D,
	0xC0016900, 0x282, 8,
	0xC0016900, 0x280, 0x80008,
	0xC0016900, 0x281, 0xFFFF0000,
	0xC0016900, 0x204, 0, // PA_CL_CLIP_CNTL
	0xC0016900, 0x206, 0x43F, // PA_CL_VTE_CNTL
	0xC0016900, 0x83, 0xFFFF,
	0xC0016900, 0x317, 0x10,
	0xC0016900, 0x2FA, 0x3F800000,
	0xC0016900, 0x2FC, 0x3F800000,
	0xC0016900, 0x2FB, 0x3F800000,
	0xC0016900, 0x2FD, 0x3F800000,
	0xC0016900, 0x202, 0xCC0010,
	0xC0016900, 0x30E, 0xFFFFFFFF,
	0xC0016900, 0x30F, 0xFFFFFFFF,
	0xC0002F00, 1,
	0xC0017600, 7, 0x1701FF,
	0xC0017600, 0x46, 0x1701FD,
	0xC0017600, 0x87, 0x1701FF,
	0xC0017600, 0xC7, 0x1701FD,
	0xC0017600, 0x107, 0x17,
	0xC0017600, 0x147, 0x1701FD,
	0xC0017600, 0x47, 0x1C,
	0xC0016900, 0x1B1, 2,
	0xC0016900, 0x101, 0,
	0xC0016900, 0x100, 0xFFFFFFFF,
	0xC0016900, 0x103, 0,
	0xC0016900, 0x284, 0,
	0xC0016900, 0x290, 0,
	0xC0016900, 0x2AE, 0,
	0xC0016900, 0x102, 0,
	0xC0016900, 0x292, 0,
	0xC0016900, 0x293, 0x6020000,
	0xC0016900, 0x2F8, 0,
	0xC0016900, 0x2DE, 0x1E9,
	0xC0036900, 0x295, 0x100, 0x100, 4,
	0xC0017900, 0x200, 0xE0000000,
	0xC0016900, 0x2AA, 0xFF,
}

// gnmFrameInitPending is set until the current frame's first submission.
var gnmFrameInitPending atomic.Bool

func init() {
	gnmFrameInitPending.Store(true)
}

// withFrameInitSequence prepends the default state to a frame's first submission.
func withFrameInitSequence(buffers []PM4IndirectBuffer) []PM4IndirectBuffer {
	if !gnmFrameInitPending.Swap(false) {
		return buffers
	}
	address := uintptr(unsafe.Pointer(&gnmFrameInitSequence[0]))
	initBuffer := NewPM4IndirectBuffer(address, uint32(len(gnmFrameInitSequence)*4), false)

	return append([]PM4IndirectBuffer{initBuffer}, buffers...)
}

// markFrameInitPending makes the next submission start with the default state.
func markFrameInitPending() {
	gnmFrameInitPending.Store(true)
}
