package gpu

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func (l *Liverpool) handleWriteData(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 4 {
		logger.Printf("[%s] write data payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}

	// Check if we support the write destination.
	destSelection := (payload[0] >> 8) & 0x7
	switch destSelection {
	case 2, 5:
	default:
		logger.Printf("[%s] failed write data on non-memory destination %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", destSelection),
		)
		return
	}

	// Get address of destination.
	addressLow := uint64(payload[1])
	addressHigh := uint64(payload[2] & 0xFFFF)
	address := uintptr(addressLow | (addressHigh << 32))
	if address == 0 {
		logger.Printf("[%s] failed write data invalid address.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}

	// Construct write data.
	data := payload[3:]
	writeData := LiverpoolWriteData{
		LiverpoolWriteDataInternal: LiverpoolWriteDataInternal{
			Address: address,
			Data:    data,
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
		logger.Printf("[%s] deferred writing %s bytes to %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Green.Sprintf("%d", len(data)),
			color.Yellow.Sprintf("0x%X", address),
		)
	}
}

func (l *Liverpool) handleDmaData(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 6 {
		logger.Printf("[%s] dma data payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}

	// Get address of source.
	srcAddrLow := uint64(payload[1])
	srcAddrHigh := uint64(payload[2])
	srcAddr := uintptr(srcAddrLow | (srcAddrHigh << 32))

	// Get address of destination.
	dstAddrLow := uint64(payload[3])
	dstAddrHigh := uint64(payload[4])
	dstAddr := uintptr(dstAddrLow | (dstAddrHigh << 32))

	// Validate.
	count := payload[5] & 0x1FFFFF
	if count == 0 {
		return
	}
	if dstAddrLow == 0x3022C { // Not sure what this is, shadps4 skips it too.
		return
	}

	// SRC_SEL: 0/3 memory, 1 GDS, 2 fill with the source dword. DST_SEL: 0 memory,
	// 1 GDS. GDS sides use the low address dword as a byte offset (games keep
	// append/consume counters there).
	srcSel := (payload[0] >> 29) & 0x3
	dstSel := (payload[0] >> 20) & 0x3
	if dstSel > 1 {
		logger.Printf("[%s] unsupported dma data selects (src=%d, dst=%d).\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)), srcSel, dstSel,
		)
		return
	}

	dmaCopy := LiverpoolDmaCopyInternal{SrcAddress: srcAddr, DstAddress: dstAddr, Count: count, SrcGds: srcSel == 1, DstGds: dstSel == 1}
	if dmaCopy.SrcGds {
		dmaCopy.SrcAddress = uintptr(srcAddrLow)
	}
	if dmaCopy.DstGds {
		dmaCopy.DstAddress = uintptr(dstAddrLow)
	}
	if srcSel == 2 {
		dmaCopy.SrcAddress, dmaCopy.IsFill, dmaCopy.FillValue = 0, true, payload[1]
	}
	if (!dmaCopy.DstGds && dstAddr == 0) || (!dmaCopy.SrcGds && !dmaCopy.IsFill && srcAddr == 0) {
		logger.Printf("[%s] failed dma data invalid address.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	l.recordDmaCopy(stream, dmaCopy)

	if LogPM4Packets {
		logger.Printf("[%s] copied %s bytes from %s to %s\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Green.Sprintf("%d", count),
			color.Yellow.Sprintf("0x%X", srcAddr),
			color.Yellow.Sprintf("0x%X", dstAddr),
		)
	}
}

// recordDmaCopy appends a DMA copy or fill to the command stream.
func (l *Liverpool) recordDmaCopy(stream *LiverpoolCommandStream, dmaCopy LiverpoolDmaCopyInternal) {
	stream.DmaCopies = append(stream.DmaCopies, LiverpoolDmaCopy{LiverpoolDmaCopyInternal: dmaCopy})
	stream.Commands = append(stream.Commands, LiverpoolCommand{Type: LiverpoolCommandTypeDmaCopy, Index: uint32(len(stream.DmaCopies) - 1)})
}

func (l *Liverpool) handleWriteConstRam(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 1 {
		logger.Printf("[%s] write const ram payload too short.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
		)
		return
	}
	offsetBytes := int(payload[0] & 0xFFFF)
	if offsetBytes&3 != 0 {
		logger.Printf("[PM4-%s] unaligned constant RAM write offset 0x%X.\n", stream.Name, offsetBytes)
		return
	}
	offset := offsetBytes / 4
	data := payload[1:]
	if offset+len(data) > LiverpoolConstRamSize {
		logger.Printf("[%s] failed write const ram outside bounds (offset=%s, size=%s).\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Yellow.Sprintf("0x%X", offset),
			color.Green.Sprintf("%d", len(data)),
		)
		return
	}

	// Write data.
	l.StateMutex.Lock()
	copy(l.ConstRam[offset:], data)
	l.StateMutex.Unlock()

	if LogPM4Packets {
		logger.Printf("[%s] wrote %s bytes to const ram at %s.\n",
			color.Green.Sprintf("PM4-%s/%d", stream.Name, len(payload)),
			color.Green.Sprintf("%d", len(data)),
			color.Yellow.Sprintf("0x%X", offset),
		)
	}
}

func (l *Liverpool) handleDumpConstRam(stream *LiverpoolCommandStream, payload []uint32) {
	if len(payload) < 4 {
		logger.Printf("[PM4-%s] constant RAM dump payload too short.\n", stream.Name)
		return
	}
	offsetBytes := payload[0] & 0xFFFF
	count := payload[1] & 0x7FFF
	offset := offsetBytes / 4
	address := uintptr(uint64(payload[2]) | uint64(payload[3])<<32)
	if offsetBytes&3 != 0 || uint64(offset)+uint64(count) > uint64(len(l.ConstRam)) || address&3 != 0 || (count != 0 && address == 0) {
		logger.Printf("[PM4-%s] invalid constant RAM dump offset=0x%X count=%d destination=0x%X.\n", stream.Name, offsetBytes, count, address)
		return
	}
	if count == 0 {
		return
	}

	// CE publication must precede descriptor resolution for the matching draw.
	// Guest writes also go through the existing tracked-page invalidation path.
	// A dump over memory that an earlier draw of this walk reads (a wrapped CE
	// ring) is deferred into the draw stream, since translation runs later.
	data := l.ConstRam[offset : offset+count]
	if l.constRamDumps.queueIfOverlapping(address, data) {
		return
	}
	destination := unsafe.Slice((*uint32)(unsafe.Pointer(address)), int(count))
	copy(destination, data)
}
