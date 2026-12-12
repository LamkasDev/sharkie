package video

import (
	"unsafe"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/libc"
)

const (
	VideoOutMaxHandles    = 3
	VideoOutMaxBuffers    = 16
	VideoOutMaxAttributes = 16
)

const (
	VideoOutInternalEventIdFlip           = 0x6
	VideoOutInternalEventIdVblank         = 0x7
	VideoOutInternalEventIdSetMode        = 0x51
	VideoOutInternalEventIdPosition       = 0x58
	VideoOutInternalEventIdPreVblankStart = 0x59
	VideoOutInternalEventIdSysVblank      = 0x63
)

const (
	VideoOutEventIdFlip           = 0
	VideoOutEventIdVblank         = 1
	VideoOutEventIdPreVblankStart = 2
	VideoOutEventIdSetMode        = 8
	VideoOutEventIdPosition       = 12
)

type VideoOutHandle struct {
	Id                 uint32
	Buffers            [VideoOutMaxBuffers]VideoOutBuffer
	Attributes         [VideoOutMaxAttributes]VideoOutBufferAttribute
	LabelBufferAddress uintptr
	Resolution         VideoOutResolutionStatus
	Capability         VideoOutCapabilityInfo

	CurrentFlip *VideoOutFlip
	NextFlip    chan *VideoOutFlip
	FlipStatus  VideoOutFlipStatus
	FlipEvents  []VideoOutEvent
	FlipRate    uint32

	VblankStatus VideoOutVblankStatus
	VblankEvents []VideoOutEvent
}

func NewVideoOutHandle(id uint32) *VideoOutHandle {
	labelBuffer := GlobalGoAllocator.Malloc(uintptr(VideoOutMaxBuffers) * 8)
	clear(unsafe.Slice((*uint64)(unsafe.Pointer(labelBuffer)), VideoOutMaxBuffers))
	return &VideoOutHandle{
		Id:                 id,
		LabelBufferAddress: labelBuffer,
		Resolution: VideoOutResolutionStatus{
			FullWidth:          1920,
			FullHeight:         1080,
			PaneWidth:          1920,
			PaneHeight:         1080,
			RefreshRate:        3,
			ScreenSizeInInches: 50,
		},
		Capability: VideoOutCapabilityInfo{},
		NextFlip:   make(chan *VideoOutFlip, VideoOutMaxBuffers),
		FlipStatus: VideoOutFlipStatus{CurrentBuffer: -1},
	}
}

// SubmitFlip counts a flip as pending and queues it for the next vblank.
func (vh *VideoOutHandle) SubmitFlip(flip *VideoOutFlip) {
	vh.ReserveFlip()
	vh.SubmitReservedFlip(flip)
}

// ReserveFlip counts a flip as pending before its rendering has completed.
// Games pace buffer reuse on the pending count, so an EOP flip must be
// counted when it is submitted, not once the GPU reaches it.
func (vh *VideoOutHandle) ReserveFlip() {
	vh.FlipStatus.GcQueueNumber++
	vh.FlipStatus.FlipPendingNumber++
	vh.FlipStatus.SubmitTsc = uint64(ReadTsc())
}

// SubmitReservedFlip queues a flip already counted by ReserveFlip.
func (vh *VideoOutHandle) SubmitReservedFlip(flip *VideoOutFlip) {
	vh.NextFlip <- flip
}

type VideoOutEvent struct {
	EqueueHandle uintptr
	UserData     uintptr
}

type VideoOutFlip struct {
	BufferIndex int32
	FlipArg     int64
	GpuAddress  uintptr
}

type VideoOutFlipStatus struct {
	Count             uint64
	ProcessTime       uint64
	Tsc               uint64
	FlipArg           int64
	SubmitTsc         uint64
	Reserved0         uint64
	GcQueueNumber     int32
	FlipPendingNumber int32
	CurrentBuffer     int32
	Reserved1         uint32
}

type VideoOutVblankStatus struct {
	Count       uint64
	ProcessTime uint64
	Tsc         uint64
	Reserved    uint64
	Flags       uint8
	_           [7]uint8
}

type VideoOutResolutionStatus struct {
	FullWidth          int32
	FullHeight         int32
	PaneWidth          int32
	PaneHeight         int32
	RefreshRate        uint64
	ScreenSizeInInches float32
	Flags              uint16
	Reserved0          uint16
	Reserved1          [3]uint32
}

type VideoOutCapabilityInfo struct {
	Capability uint64
}
