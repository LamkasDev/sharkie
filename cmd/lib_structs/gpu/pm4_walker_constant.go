package gpu

import (
	"unsafe"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gpu/pm4"
	"github.com/LamkasDev/sharkie/cmd/logger"
)

// Constant buffers are CCBs, not asynchronous compute queues. Resume their
// packet cursor when a DCB waits for constants, and yield when CE waits for DE.
type constantEngineState struct {
	buffers          []PM4IndirectBuffer
	words            []uint32
	stream           *LiverpoolCommandStream
	ceCount, deCount uint32
}

// TODO: review
func (l *Liverpool) resumeConstantEngine(stream *LiverpoolCommandStream, waitForCe bool) {
	c := &l.constantEngine
	c.stream = stream
	for !waitForCe || c.ceCount <= c.deCount {
		if len(c.words) == 0 {
			if len(c.buffers) == 0 {
				return
			}
			buffer := c.buffers[0]
			c.buffers = c.buffers[1:]
			if buffer.Address == 0 || buffer.SizeDW == 0 {
				continue
			}
			c.words = unsafe.Slice((*uint32)(unsafe.Pointer(buffer.Address)), int(buffer.SizeDW))
		}
		header := c.words[0]
		if header == 0 || header>>30 == PM4_TYPE_2 {
			c.words = c.words[1:]
			continue
		}
		length := int((((header>>16)&0x3FFF)+1)&0x3FFF) + 1
		if length > len(c.words) {
			logger.Printf("[PM4-%s] truncated constant-engine packet 0x%08X.\n", stream.Name, header)
			c.words = nil
			continue
		}
		opcode := uint8(header >> 8)
		if header>>30 == PM4_TYPE_3 && opcode == PM4_IT_WAIT_ON_DE_COUNTER_DIFF && length >= 2 {
			if c.deCount-c.ceCount >= c.words[1] {
				return // Keep the wait packet pending until DE advances.
			}
		}
		packet := c.words[:length]
		c.words = c.words[length:]
		l.walkStream(stream, packet)
	}
}

func (l *Liverpool) handleIncrementCeCounter(_ *LiverpoolCommandStream, _ []uint32) {
	l.constantEngine.ceCount++
}

func (l *Liverpool) handleIncrementDeCounter(_ *LiverpoolCommandStream, _ []uint32) {
	l.constantEngine.deCount++
}

func (l *Liverpool) handleWaitOnCeCounter(_ *LiverpoolCommandStream, _ []uint32) {
	if stream := l.constantEngine.stream; stream != nil {
		l.resumeConstantEngine(stream, true)
	}
}
