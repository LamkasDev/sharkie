package gpu

import (
	"time"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/asm"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gpu/pm4"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

type PM4Handler func(stream *LiverpoolCommandStream, payload []uint32)

const LogPM4Packets = false

func (l *Liverpool) SetupPM4Handlers() {
	l.PM4Handlers[PM4_IT_NOP] = l.handleNop
	l.PM4Handlers[PM4_IT_SET_CONFIG_REG] = l.handleSetConfigReg
	l.PM4Handlers[PM4_IT_SET_SH_REG] = l.handleSetShaderReg
	l.PM4Handlers[PM4_IT_SET_CONTEXT_REG] = l.handleSetContextReg
	l.PM4Handlers[PM4_IT_SET_UCONFIG_REG] = l.handleSetUserConfigReg
	l.PM4Handlers[PM4_IT_WAIT_REG_MEM] = l.handleWaitRegMemory

	l.PM4Handlers[PM4_IT_WRITE_DATA] = l.handleWriteData
	l.PM4Handlers[PM4_WRITE_CONST_RAM] = l.handleWriteConstRam
	l.PM4Handlers[PM4_DUMP_CONST_RAM] = l.handleDumpConstRam
	l.PM4Handlers[PM4_IT_DMA_DATA] = l.handleDmaData

	l.PM4Handlers[PM4_IT_DRAW_INDEX_AUTO] = l.handleDrawIndexAuto
	l.PM4Handlers[PM4_IT_DRAW_INDEX_2] = l.handleDrawIndex2
	l.PM4Handlers[PM4_IT_DRAW_INDEX_OFFSET_2] = l.handleDrawIndexOffset2

	l.PM4Handlers[PM4_IT_CONTEXT_CONTROL] = l.handleContextControl
	l.PM4Handlers[PM4_IT_CLEAR_STATE] = l.handleClearState
	l.PM4Handlers[PM4_ACQUIRE_MEM] = l.handleAcquireMem
	l.PM4Handlers[PM4_IT_NUM_INSTANCES] = l.handleNumInstances
	l.PM4Handlers[PM4_IT_INDEX_BASE] = l.handleIndexBase
	l.PM4Handlers[PM4_IT_INDEX_TYPE] = l.handleIndexType
	l.PM4Handlers[PM4_IT_INDEX_BUFFER_SIZE] = l.handleIndexBufferSize
	l.PM4Handlers[PM4_IT_EVENT_WRITE] = l.handleEventWrite
	l.PM4Handlers[PM4_IT_EVENT_WRITE_EOP] = l.handleEventWriteEop
	l.PM4Handlers[PM4_IT_EVENT_WRITE_EOS] = l.handleEventWriteEos
	l.PM4Handlers[PM4_IT_WAIT_ON_DE_COUNTER_DIFF] = l.handleWaitOnDeCounterDiff
	l.PM4Handlers[PM4_IT_INCREMENT_CE_COUNTER] = l.handleIncrementCeCounter
	l.PM4Handlers[PM4_IT_INCREMENT_DE_COUNTER] = l.handleIncrementDeCounter
	l.PM4Handlers[PM4_IT_WAIT_ON_CE_COUNTER] = l.handleWaitOnCeCounter
	l.PM4Handlers[PM4_IT_DISPATCH_DIRECT] = l.handleDispatchDirect
	l.PM4Handlers[PM4_IT_INDIRECT_BUFFER] = l.handleIndirectBuffer
}

// Walk drains both rings into caller-owned streams and updates GPU registers.
// Previous submissions must have completed before these streams are reused:
// completion callbacks and dependencies may still reference their entries.
func (l *Liverpool) Walk(ringWork *RingWork, graphicsStream, computeStream *LiverpoolCommandStream) {
	graphicsStream.Reset()
	computeStream.Reset()
	l.constRamDumps.reset(graphicsStream)
	resetUserDataSnapshots()
	asm.GCFence.Store(true)
	defer asm.GCFence.Store(false)
	if len(ringWork.Ordered) != 0 {
		var constants []PM4IndirectBuffer
		for _, entry := range ringWork.Ordered {
			if entry.RingName == "COM" {
				constants = append(constants, entry.Buffer)
				continue
			}
			l.constantEngine = constantEngineState{buffers: constants}
			l.resumeConstantEngine(computeStream, false)
			l.walkIndirectBuffer(graphicsStream, entry.Buffer)
			l.resumeConstantEngine(computeStream, false)
			constants = nil
		}
		if len(constants) != 0 {
			l.constantEngine = constantEngineState{buffers: constants}
			l.resumeConstantEngine(computeStream, false)
		}
		l.constantEngine = constantEngineState{}
		return
	}
	l.constantEngine = constantEngineState{buffers: ringWork.ComputeRing.Pending}
	l.resumeConstantEngine(computeStream, false)

	for i, buffer := range ringWork.GraphicsRing.Pending {
		if logger.LogRendererInternal {
			logger.Printf("[%s] walking GFX pm4 buffer %s (length=%s).\n",
				color.Green.Sprint("PM4"),
				color.Green.Sprintf("%d", i),
				color.Green.Sprintf("%d", buffer.SizeDW),
			)
		}
		l.walkIndirectBuffer(graphicsStream, buffer)
	}
	l.resumeConstantEngine(computeStream, false)
	l.constantEngine = constantEngineState{}
	if logger.LogRendererInternal {
		logger.Printf("[%s] finished walking pm4 buffers.\n", color.Green.Sprint("PM4"))
	}
}

func (l *Liverpool) walkIndirectBuffer(stream *LiverpoolCommandStream, buffer PM4IndirectBuffer) {
	if buffer.Address == 0 || buffer.SizeDW == 0 {
		return
	}

	dwords := unsafe.Slice((*uint32)(unsafe.Pointer(buffer.Address)), int(buffer.SizeDW))
	l.walkStream(stream, dwords)
	l.indirectChained = false
}

func (l *Liverpool) walkStream(stream *LiverpoolCommandStream, dwords []uint32) {
	i := 0
	for i < len(dwords) {
		// Type-2 is the single DWORD NOP padding.
		header := dwords[i]
		headerType := (header >> 30) & 0x3
		if header == 0 || headerType == 2 {
			i++
			continue
		}

		// Extract header data.
		countField := (header >> 16) & 0x3FFF
		payloadLength := int((countField + 1) & 0x3FFF)
		opcode := uint8((header >> 8) & 0xFF)
		end := i + 1 + payloadLength

		// Check if the packet is truncated.
		if end > len(dwords) {
			logger.Printf("[%s] truncated %s-pm4 opcode %s (expected=%s, got=%s).\n",
				color.Green.Sprintf("PM4-%s", stream.Name),
				color.Green.Sprintf("%d", headerType),
				color.Yellow.Sprintf("0x%X", opcode),
				color.Green.Sprintf("%d", payloadLength),
				color.Green.Sprintf("%d", len(dwords)-i-1),
			)
			break
		}

		switch headerType {
		case PM4_TYPE_0:
			regOffset := header & 0xFFFF
			l.handleSetRegsRaw(stream, regOffset, dwords[i+1:end])
		case PM4_TYPE_3:
			l.dispatchType3Packet(stream, opcode, dwords[i+1:end])
		}

		i = end

		// A chained INDIRECT_BUFFER replaces the rest of this stream.
		if l.indirectChained {
			break
		}
	}
}

func (l *Liverpool) dispatchType3Packet(stream *LiverpoolCommandStream, opcode uint8, payload []uint32) {
	if handler := l.PM4Handlers[opcode]; handler != nil {
		handler(stream, payload)
		return
	}

	logger.Printf("[%s] unknown pm4 opcode %s.\n",
		color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		color.Yellow.Sprintf("0x%X", opcode),
	)
}

func (l *Liverpool) handleNop(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) > 0 && payload[0] == 0x68750776 /* PatchedFlip */ {
		stream.Commands = append(stream.Commands, LiverpoolCommand{Type: LiverpoolCommandTypeFlip})
	}
}

func (l *Liverpool) handleContextControl(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 2 {
		logger.Printf("[%s] failed context control payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	loadControl := payload[0]
	shadowControl := payload[1]
	if LogPM4Packets {
		logger.Printf("[%s] attempted context switch (load=%s, shadow=%s).\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", loadControl),
			color.Yellow.Sprintf("0x%X", shadowControl),
		)
	}
}

func (l *Liverpool) handleClearState(stream *LiverpoolCommandStream, payload []uint32) {
	l.StateMutex.Lock()
	l.Registers.SetDefaults()
	l.DrawState = LiverpoolDrawState{}
	l.StateMutex.Unlock()
	if LogPM4Packets {
		logger.Printf("[%s] cleared state.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
	}
}

func (l *Liverpool) handleAcquireMem(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 6 {
		logger.Printf("[%s] failed acquire mem payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	if LogPM4Packets {
		logger.Printf("[%s] attempted acquire mem (payload[0]=%s, payload[1]=%s, payload[2]=%s, payload[3]=%s, payload[4]=%s, payload[5]=%s).\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", payload[0]),
			color.Yellow.Sprintf("0x%X", payload[1]),
			color.Yellow.Sprintf("0x%X", payload[2]),
			color.Yellow.Sprintf("0x%X", payload[3]),
			color.Yellow.Sprintf("0x%X", payload[4]),
			color.Yellow.Sprintf("0x%X", payload[5]),
		)
	}
}

func (l *Liverpool) handleNumInstances(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 1 {
		logger.Printf("[%s] failed num instances payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	l.DrawState.InstanceCount = payload[0]
	if LogPM4Packets {
		logger.Printf("[%s] set num instances to %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", l.DrawState.InstanceCount),
		)
	}
}

func (l *Liverpool) handleIndexBase(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 2 {
		logger.Printf("[%s] failed index base payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	l.DrawState.IndexBase = uintptr(uint64(payload[0]) | uint64(payload[1])<<32)
	if LogPM4Packets {
		logger.Printf("[%s] set index base to %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", l.DrawState.IndexBase),
		)
	}
}

func (l *Liverpool) handleIndexType(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 1 {
		logger.Printf("[%s] failed index type payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	l.DrawState.IndexType = payload[0] & 1
	if LogPM4Packets {
		switch l.DrawState.IndexType {
		case 0:
			logger.Printf("[%s] set index type to 16-bit.\n", color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)))
		case 1:
			logger.Printf("[%s] set index type to 32-bit.\n", color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)))
		}
	}
}

func (l *Liverpool) handleIndexBufferSize(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 1 {
		logger.Printf("[%s] failed index buffer size payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	// l.DrawState.IndexBufferSize = payload[0]
	if LogPM4Packets {
		logger.Printf("[%s] set index buffer size to %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", payload[0]),
		)
	}
}

func (l *Liverpool) handleEventWriteEop(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 4 {
		logger.Printf("[%s] failed event write eop payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	dataHigh := uint32(0)
	if len(payload) >= 5 {
		dataHigh = payload[4]
	}
	var data []uint32
	switch (payload[2] >> 29) & 0x7 {
	case 0: // No write.
		// Interrupt-only EOP packets still need a completion callback.
	case 1: // 32-bit value.
		data = []uint32{payload[3]}
	case 2: // 64-bit value.
		data = []uint32{payload[3], dataHigh}
	case 3: // Global clock counter.
		data = gpuClockWords(globalClockHz)
	case 4: // GPU core clock counter.
		data = gpuClockWords(coreClockHz)
	}
	l.handleEventWriteEopEos(stream, "eop", payload[1], payload[2], data)
}

// Liverpool counter rates for EOP timestamp writes.
const (
	globalClockHz = 100_000_000
	coreClockHz   = 800_000_000
)

// gpuClockStart anchors GPU clock counters, which start near zero at boot.
var gpuClockStart = time.Now()

// gpuClockWords returns a counter at the given rate as the low and high
// words of a 64-bit EOP write. Titles poll timestamp labels until they
// become nonzero, so the counter starts at one tick.
func gpuClockWords(hz uint64) []uint32 {
	ticks := uint64(time.Since(gpuClockStart).Nanoseconds())*(hz/1_000_000)/1000 + 1

	return []uint32{uint32(ticks), uint32(ticks >> 32)}
}

// Event types of EVENT_WRITE packets with a payload.
const (
	eventTypePixelPipeStatControl = 0x38
	eventTypePixelPipeStatDump    = 0x39
)

// handleEventWrite records z-pass counter dumps and ignores flush/sync
// events; submissions already execute in order.
func (l *Liverpool) handleEventWrite(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) == 0 {
		return
	}
	switch payload[0] & 0x3F {
	case eventTypePixelPipeStatControl:
		// The counters always run, so their per-DB control has no effect.
		return
	case eventTypePixelPipeStatDump:
		if len(payload) >= 3 {
			address := uintptr(uint64(payload[1]&^7) | uint64(payload[2]&0xFFFF)<<32)
			stream.ZpassDumps = append(stream.ZpassDumps, LiverpoolZpassDump{Address: address})
			stream.Commands = append(stream.Commands, LiverpoolCommand{Type: LiverpoolCommandTypeZpassDump, Index: uint32(len(stream.ZpassDumps) - 1)})

			return
		}
	}

	// Other long forms write pipeline or streamout statistics to memory.
	if len(payload) > 1 {
		logger.Printf("[%s] unsupported event write type %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", payload[0]&0x3F),
		)
	}
}

func (l *Liverpool) handleEventWriteEos(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 4 {
		logger.Printf("[%s] failed event write eos payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	command := (payload[2] >> 29) & 0x7
	switch command {
	case 2:
		l.handleEventWriteEopEos(stream, "eos", payload[1], payload[2], []uint32{payload[3]})
	default:
		logger.Printf("[PM4-%s] unsupported event write eos command %d.\n", stream.Name, command)
	}
}

func (l *Liverpool) handleEventWriteEopEos(stream *LiverpoolCommandStream, kind string, addrLow, addrHighAndSel uint32, data []uint32) {
	signalEop := kind == "eop" && (addrHighAndSel>>24)&0x3 != 0
	if len(data) == 0 && !signalEop {
		return
	}
	// Get address of destination.
	addressLow := uint64(addrLow)
	addressHigh := uint64(addrHighAndSel & 0xFFFF)
	address := uintptr(addressLow | (addressHigh << 32))
	if address == 0 && len(data) != 0 {
		logger.Printf("[%s] failed write %s data invalid address.\n",
			color.Green.Sprintf("PM4-%s", stream.Name),
			color.Blue.Sprint(kind),
		)
		return
	}

	// Construct write data.
	writeData := LiverpoolWriteData{
		LiverpoolWriteDataInternal: LiverpoolWriteDataInternal{
			Address: address,
			Data:    data,
			Eop:     signalEop,
		},
	}

	// Add to command stream.
	writeDataHash := writeData.Hash()
	writeDataIndex, ok := stream.WriteDatasMap[writeDataHash]
	if !ok {
		writeDataIndex = uint32(len(stream.WriteDatas))
		stream.WriteDatas = append(stream.WriteDatas, writeData)
		stream.WriteDatasMap[writeDataHash] = writeDataIndex
	}
	stream.Commands = append(stream.Commands, LiverpoolCommand{Type: LiverpoolCommandTypeWriteData, Index: writeDataIndex})

	if LogPM4Packets {
		logger.Printf("[%s] deferred writing %s data to %s.\n",
			color.Green.Sprintf("PM4-%s", stream.Name),
			color.Blue.Sprint(kind),
			color.Yellow.Sprintf("0x%X", address),
		)
	}
}

func (l *Liverpool) handleWaitOnDeCounterDiff(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 1 {
		logger.Printf("[%s] failed wait on de counter payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	// CE waits are serviced by resumeConstantEngine without blocking the
	// render worker, so the draw engine can advance its counter.
}
