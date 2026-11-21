package structs

import "unsafe"

type PushConstants struct {
	UserDataAddress         uint64
	OnionMemoryBaseAddress  uint64
	GarlicMemoryBaseAddress uint64
	GdsMemoryBaseAddress    uint64

	UserSgprCount uint32
	ShaderRsrc2   uint32
	VteControl    uint32
	ClipControl   uint32

	VpXScale  float32
	VpXOffset float32
	VpYScale  float32
	VpYOffset float32

	// ImageTableBase is the first image table slot of the stage's images.
	ImageTableBase uint32

	// AddressTranslationBase is the first slot of the stage's memory
	// bindings in the bind's address translation block.
	AddressTranslationBase uint32

	// VpZScale and VpZOffset are the enabled viewport Z transform, applied
	// in the vertex shader for [-W, W] clip space.
	VpZScale  float32
	VpZOffset float32
}

// TODO: review
// The low bits of VteControl retain the guest viewport enables. Fragment
// exports use its reserved high byte for per-target red/blue exchanges.
const FragmentColorSwapShift = uint32(24)

// TODO: review
// FragmentColorAlphaToRedShift marks targets, one bit each in the byte below
// the swap mask, whose single stored channel takes the shader's alpha export.
const FragmentColorAlphaToRedShift = uint32(16)

const PushConstantsSize = uint32(unsafe.Sizeof(PushConstants{}))

// MaxPushConstantsSize is the push constant space desktop GPUs provide.
// Vertex and fragment each get a copy, which exceeds the 128-byte Vulkan
// minimum; pipeline layout creation checks the device limit.
const MaxPushConstantsSize = 256

func init() {
	if PushConstantsSize*2 > MaxPushConstantsSize {
		panic("PushConstants exceed the push constant space")
	}
}

const (
	MaxCommandsPerFrame = 6144
)

const (
	UserDataBufferSize = MaxCommandsPerFrame * UserDataSize
)

const (
	// Each bind packs the slots its stages use into one block, aligned to
	// the largest storage buffer offset alignment Vulkan allows. The buffer
	// budgets 768 slots per command on average.
	AddressTranslationBlockEntrySize = 8
	AddressTranslationBlockAlignment = 256
	AddressTranslationBufferSize     = 768 * AddressTranslationBlockEntrySize * MaxCommandsPerFrame
)
