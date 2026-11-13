// Package ajm emulates the PS4 audio job manager (libSceAjm), which decodes compressed audio
// in batches of jobs that games build with sceAjmBatchJob* and submit with sceAjmBatchStartBuffer.
package ajm

import "unsafe"

// Error codes returned by libSceAjm functions.
const (
	ErrorInvalidContext         = 0x80930002
	ErrorInvalidInstance        = 0x80930003
	ErrorInvalidBatch           = 0x80930004
	ErrorInvalidParameter       = 0x80930005
	ErrorOutOfResources         = 0x80930007
	ErrorCodecAlreadyRegistered = 0x80930009
	ErrorCodecNotRegistered     = 0x8093000A
	ErrorWrongRevisionFlag      = 0x8093000B
	ErrorBusy                   = 0x8093000D
	ErrorMalformedBatch         = 0x80930011
	ErrorCancelled              = 0x80930017
)

// Per-job result flags written to the sideband result.
const (
	ResultNotInitialized   = 0x00000001
	ResultInvalidData      = 0x00000002
	ResultInvalidParameter = 0x00000004
	ResultPartialInput     = 0x00000008
	ResultNotEnoughRoom    = 0x00000010
	ResultCodecError       = 0x40000000
	ResultFatal            = 0x80000000
)

// Codec types.
const (
	CodecMp3Dec   = 0
	CodecAt9Dec   = 1
	CodecM4aacDec = 2
	CodecMax      = 23
)

// InstanceStatistics is the pseudo-instance ID for statistics jobs.
const InstanceStatistics = 0x80000

// Sample encodings for decoded output.
const (
	EncodingS16   = 0
	EncodingS32   = 1
	EncodingFloat = 2
)

// Batch chunk identifiers.
const (
	identJob              = 0
	identInputRunBuf      = 1
	identInputControlBuf  = 2
	identControlFlags     = 3
	identRunFlags         = 4
	identReturnAddressBuf = 6
	identInlineBuf        = 7
	identOutputRunBuf     = 17
	identOutputControlBuf = 18
)

// Chunk sizes. Every chunk starts with a 32-bit header: ident (6 bits), payload (20 bits).
const (
	chunkJobSize    = 8  // header, u32 size
	chunkFlagsSize  = 8  // header (payload = flags high bits), u32 flags low
	chunkBufferSize = 16 // header, u32 size, u64 address
)

// Job flag fields (64-bit):
// version 0-2, codec 3-10, run 11-12, control 13-15, sideband 45-47.
const (
	controlReset      = 1 << 0
	controlInitialize = 1 << 1
	controlResample   = 1 << 2

	runGetCodecInfo   = 1 << 0
	runMultipleFrames = 1 << 1

	sidebandGaplessDecode = 1 << 0
	sidebandFormat        = 1 << 1
	sidebandStream        = 1 << 2
)

// jobRunFlags extracts the run flags of a job.
func jobRunFlags(flags uint64) uint64 { return (flags >> 11) & 0x3 }

// jobControlFlags extracts the control flags of a job.
func jobControlFlags(flags uint64) uint64 { return (flags >> 13) & 0x7 }

// jobSidebandFlags extracts the sideband flags of a job.
func jobSidebandFlags(flags uint64) uint64 { return (flags >> 45) & 0x7 }

// Statistics job flags: bits 15-31 hold statistics flags.
const (
	statisticsMemory         = 1 << 0
	statisticsEnginePerCodec = 1 << 15
	statisticsEngine         = 1 << 16
)

// statisticsFlags extracts the statistics flags of a statistics job.
func statisticsFlags(flags uint64) uint64 { return (flags >> 15) & 0x1FFFF }

// Sideband structure sizes (bytes).
const (
	sidebandResultSize          = 8  // s32 result, s32 internal result
	sidebandStreamSize          = 16 // s32 input consumed, s32 output written, u64 total decoded samples
	sidebandFormatSize          = 24 // channels, channel mask, frequency, encoding, bitrate, reserved
	sidebandGaplessSize         = 8  // u32 total samples, u16 skip samples, u16 skipped samples
	sidebandMFrameSize          = 8  // u32 frames, reserved
	sidebandResampleSize        = 8  // f32 ratio, u32 flags
	sidebandInitSize            = 8  // codec init parameters
	sidebandEngineParamsSize    = 16 // u32 interval count, f32 intervals[3]
	sidebandEngineSize          = 16 // f32 usage, f32 intervals[3]
	sidebandEnginePerCodecSize  = 16 // u8 count, u8 ids[3], f32 percentages[3]
	sidebandStatisticsMemSize   = 24
	sidebandAt9CodecInfoSize    = 16 // superframe size, frames in superframe, next frame size, frame samples
	instanceFlagsChannelsShift  = 3
	instanceFlagsFormatShift    = 7
	instanceFlagsGaplessLoopBit = 10
	instanceFlagsCodecShift     = 32
	instanceIndexMask           = 0x3FFF
	instanceCodecShift          = 14
)

// Guest memory helpers. Guest addresses map directly to host memory.

// load32 reads a uint32 from guest memory.
func load32(addr uintptr) uint32 { return *(*uint32)(unsafe.Pointer(addr)) }

// load64 reads a uint64 from guest memory.
func load64(addr uintptr) uint64 { return *(*uint64)(unsafe.Pointer(addr)) }

// store32 writes a uint32 to guest memory.
func store32(addr uintptr, v uint32) { *(*uint32)(unsafe.Pointer(addr)) = v }

// store64 writes a uint64 to guest memory.
func store64(addr uintptr, v uint64) { *(*uint64)(unsafe.Pointer(addr)) = v }

// store16 writes a uint16 to guest memory.
func store16(addr uintptr, v uint16) { *(*uint16)(unsafe.Pointer(addr)) = v }

// load16 reads a uint16 from guest memory.
func load16(addr uintptr) uint16 { return *(*uint16)(unsafe.Pointer(addr)) }

// guestBytes returns a slice aliasing guest memory, or nil for an empty range.
func guestBytes(addr uintptr, size uint64) []byte {
	if addr == 0 || size == 0 {
		return nil
	}

	return unsafe.Slice((*byte)(unsafe.Pointer(addr)), size)
}

// zero clears a range of guest memory.
func zero(addr uintptr, size uintptr) {
	clear(guestBytes(addr, uint64(size)))
}

// ChannelMask returns the standard channel mask for a channel count.
func ChannelMask(channels uint32) uint32 {
	switch channels {
	case 1:
		return 0x0004
	case 2:
		return 0x0003
	case 4:
		return 0x0033
	case 6:
		return 0x060F
	case 8:
		return 0x063F
	}

	return 0
}

// pcmSize returns the bytes per sample of an encoding.
func pcmSize(encoding uint32) int {
	switch encoding {
	case EncodingS32, EncodingFloat:
		return 4
	}

	return 2
}
