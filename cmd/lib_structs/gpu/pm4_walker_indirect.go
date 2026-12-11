package gpu

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// maxIndirectBufferDepth bounds nested INDIRECT_BUFFER calls; hardware allows
// one level below the ring, so deeper nesting means a corrupt stream.
const maxIndirectBufferDepth = 4

// IB_INFO fields of the third INDIRECT_BUFFER payload dword.
const (
	indirectBufferSizeMask = 0x000FFFFF
	indirectBufferChainBit = 1 << 20
)

// handleIndirectBuffer walks a nested DCB (Gnm callCommandBuffer/chainCommandBuffer)
// inline; a chained buffer also ends the stream that issued it.
func (l *Liverpool) handleIndirectBuffer(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 3 {
		logger.Printf("[%s] failed indirect buffer payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	address := uintptr(payload[0]&^3) | uintptr(payload[1]&0xFFFF)<<32
	sizeDW := int(payload[2] & indirectBufferSizeMask)
	if payload[2]&indirectBufferChainBit != 0 {
		l.indirectChained = true
	}
	if address == 0 || sizeDW == 0 {
		return
	}
	if l.indirectDepth >= maxIndirectBufferDepth {
		logger.Printf("[%s] indirect buffer nesting too deep at %s.\n",
			color.Green.Sprintf("PM4-%s", stream.Name),
			color.Yellow.Sprintf("0x%X", address),
		)
		return
	}

	// The nested buffer's own chain ends only itself, so save the caller's flag.
	chained := l.indirectChained
	l.indirectChained = false
	l.indirectDepth++
	l.walkStream(stream, unsafe.Slice((*uint32)(unsafe.Pointer(address)), sizeDW))
	l.indirectDepth--
	l.indirectChained = chained
}
