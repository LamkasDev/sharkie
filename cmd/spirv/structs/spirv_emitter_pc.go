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

	// StorageSwapMask has a bit per image binding whose storage view can't
	// carry the R/B exchange its T# asks for; stores to it swap X and Z.
	StorageSwapMask uint32
}

// TODO: review
// The low bits of VteControl retain the guest viewport enables. Fragment
// exports use its reserved high byte for per-target red/blue exchanges.
const FragmentColorSwapShift = uint32(24)

// TODO: review
// FragmentColorAlphaToRedShift marks targets, one bit each in the byte below
// the swap mask, whose single stored channel takes the shader's alpha export.
const FragmentColorAlphaToRedShift = uint32(16)

// PushConstantStage holds the PushConstants fields that differ between the
// vertex/compute and fragment stages of one bind.
type PushConstantStage struct {
	UserSgprCount          uint32
	ShaderRsrc2            uint32
	VteControl             uint32
	ImageTableBase         uint32
	AddressTranslationBase uint32
	StorageSwapMask        uint32
}

// PushConstantBlock is the push constant memory every stage shares. Fields
// equal across stages are stored once, so vertex and fragment fit in the
// 128-byte Vulkan minimum (AMD Windows drivers expose no more).
type PushConstantBlock struct {
	UserDataAddress         uint64
	OnionMemoryBaseAddress  uint64
	GarlicMemoryBaseAddress uint64
	GdsMemoryBaseAddress    uint64

	ClipControl uint32
	VpXScale    float32
	VpXOffset   float32
	VpYScale    float32
	VpYOffset   float32
	VpZScale    float32
	VpZOffset   float32

	// Stages holds the vertex/compute (PushConstantStageVertex) and
	// fragment (PushConstantStageFragment) fields.
	Stages [2]PushConstantStage
}

const (
	PushConstantStageVertex   = 0
	PushConstantStageFragment = 1
)

// PushConstantsSize is the byte size of PushConstantBlock without its tail padding.
const PushConstantsSize = uint32(unsafe.Offsetof(PushConstantBlock{}.Stages) + 2*unsafe.Sizeof(PushConstantStage{}))

// MaxPushConstantsSize is the push constant space Vulkan guarantees.
const MaxPushConstantsSize = 128

func init() {
	if PushConstantsSize > MaxPushConstantsSize {
		panic("PushConstantBlock exceeds the push constant space")
	}
}

// PackPushConstants stores the vertex/compute and fragment views in one
// block. Shared fields come from vs; fragment shaders read the same values.
func PackPushConstants(vs, fs *PushConstants) PushConstantBlock {
	block := PushConstantBlock{
		UserDataAddress:         vs.UserDataAddress,
		OnionMemoryBaseAddress:  vs.OnionMemoryBaseAddress,
		GarlicMemoryBaseAddress: vs.GarlicMemoryBaseAddress,
		GdsMemoryBaseAddress:    vs.GdsMemoryBaseAddress,
		ClipControl:             vs.ClipControl,
		VpXScale:                vs.VpXScale,
		VpXOffset:               vs.VpXOffset,
		VpYScale:                vs.VpYScale,
		VpYOffset:               vs.VpYOffset,
		VpZScale:                vs.VpZScale,
		VpZOffset:               vs.VpZOffset,
	}
	block.Stages[PushConstantStageVertex] = vs.stage()
	if fs != nil {
		block.Stages[PushConstantStageFragment] = fs.stage()
	}

	return block
}

func (p *PushConstants) stage() PushConstantStage {
	return PushConstantStage{
		UserSgprCount:          p.UserSgprCount,
		ShaderRsrc2:            p.ShaderRsrc2,
		VteControl:             p.VteControl,
		ImageTableBase:         p.ImageTableBase,
		AddressTranslationBase: p.AddressTranslationBase,
		StorageSwapMask:        p.StorageSwapMask,
	}
}

// PushConstantMemberOffsets returns the PushConstantBlock byte offset of each
// PushConstants member in declaration order for a stage's shader.
func PushConstantMemberOffsets(stage int) [17]uint32 {
	var b PushConstantBlock
	s := uint32(unsafe.Offsetof(b.Stages)) + uint32(stage)*uint32(unsafe.Sizeof(PushConstantStage{}))
	var st PushConstantStage

	return [17]uint32{
		uint32(unsafe.Offsetof(b.UserDataAddress)),
		uint32(unsafe.Offsetof(b.OnionMemoryBaseAddress)),
		uint32(unsafe.Offsetof(b.GarlicMemoryBaseAddress)),
		uint32(unsafe.Offsetof(b.GdsMemoryBaseAddress)),
		s + uint32(unsafe.Offsetof(st.UserSgprCount)),
		s + uint32(unsafe.Offsetof(st.ShaderRsrc2)),
		s + uint32(unsafe.Offsetof(st.VteControl)),
		uint32(unsafe.Offsetof(b.ClipControl)),
		uint32(unsafe.Offsetof(b.VpXScale)),
		uint32(unsafe.Offsetof(b.VpXOffset)),
		uint32(unsafe.Offsetof(b.VpYScale)),
		uint32(unsafe.Offsetof(b.VpYOffset)),
		s + uint32(unsafe.Offsetof(st.ImageTableBase)),
		s + uint32(unsafe.Offsetof(st.AddressTranslationBase)),
		uint32(unsafe.Offsetof(b.VpZScale)),
		uint32(unsafe.Offsetof(b.VpZOffset)),
		s + uint32(unsafe.Offsetof(st.StorageSwapMask)),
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
