package elf

import (
	"encoding/binary"
	"fmt"
)

// DecodeExecutable unwraps a decrypted, uncompressed SELF into an ELF file image.
func DecodeExecutable(data []byte) ([]byte, error) {
	if len(data) >= 64 && string(data[:4]) == "\x7fELF" {
		return data, nil
	}
	if len(data) < 32 || string(data[:4]) != "\x4f\x15\x3d\x1d" {
		return nil, fmt.Errorf("invalid ELF/SELF header")
	}
	if data[4] != 0 || data[5] != 1 || data[6] != 1 || data[7] != 0x12 {
		return nil, fmt.Errorf("unsupported SELF format")
	}
	entryCount := uint64(binary.LittleEndian.Uint16(data[24:]))
	elfOffset := uint64(32) + entryCount*32
	if elfOffset+64 > uint64(len(data)) {
		return nil, fmt.Errorf("truncated SELF entry table or ELF header")
	}
	header := data[elfOffset : elfOffset+64]
	if string(header[:4]) != "\x7fELF" || header[4] != 2 || header[5] != 1 {
		return nil, fmt.Errorf("SELF does not contain a little-endian ELF64 header")
	}
	phOffset := binary.LittleEndian.Uint64(header[32:])
	phSize := uint64(binary.LittleEndian.Uint16(header[54:]))
	phCount := uint64(binary.LittleEndian.Uint16(header[56:]))
	if phSize != 56 || phOffset < 64 || phOffset > uint64(len(data))-elfOffset ||
		phCount > (uint64(len(data))-elfOffset-phOffset)/phSize {
		return nil, fmt.Errorf("invalid SELF ELF program header table")
	}
	headerEnd := phOffset + phSize*phCount
	programs := data[elfOffset+phOffset : elfOffset+headerEnd]

	// Parse segments from image.
	type segment struct {
		offset uint64
		data   []byte
	}
	segments := make([]segment, 0, entryCount)
	seen := make(map[uint64]bool)
	outputSize := headerEnd
	for i := range entryCount {
		entry := data[32+i*32 : 32+(i+1)*32]
		flags := binary.LittleEndian.Uint64(entry)
		if flags&0x800 == 0 { // Only blocked entries contain program segment data.
			continue
		}
		index := (flags >> 20) & 0xFFF
		if index >= phCount || seen[index] {
			return nil, fmt.Errorf("invalid or duplicate SELF segment index %d", index)
		}
		seen[index] = true
		if flags&2 != 0 || flags&8 != 0 {
			return nil, fmt.Errorf("SELF segment %d is encrypted or compressed; a decrypted, uncompressed dump is required", index)
		}
		ph := programs[index*phSize : (index+1)*phSize]
		dest := binary.LittleEndian.Uint64(ph[8:])
		size := binary.LittleEndian.Uint64(ph[32:])
		src := binary.LittleEndian.Uint64(entry[8:])
		fileSize := binary.LittleEndian.Uint64(entry[16:])
		memorySize := binary.LittleEndian.Uint64(entry[24:])
		if src > uint64(len(data)) || fileSize > uint64(len(data))-src || size > fileSize || size > memorySize {
			return nil, fmt.Errorf("truncated SELF segment %d", index)
		}

		// Bound sparse file offsets before allocating a reconstructed file image.
		const maxELFSize = uint64(1 << 30)
		if dest > maxELFSize || size > maxELFSize-dest {
			return nil, fmt.Errorf("SELF segment %d exceeds the ELF file image limit", index)
		}
		outputSize = max(outputSize, dest+size)
		segments = append(segments, segment{dest, data[src : src+size]})
	}

	// Nested headers (PT_DYNAMIC, PT_TLS, etc.) can be backed by another segment.
	// Ensure the ranges consumed by NewElf actually have data in this SELF.
	for i := range phCount {
		ph := programs[i*phSize : (i+1)*phSize]
		kind := binary.LittleEndian.Uint32(ph)
		if kind != PT_LOAD && kind != PT_SCE_RELRO && kind != PT_SCE_DYNLIBDATA && kind != PT_DYNAMIC {
			continue
		}
		offset := binary.LittleEndian.Uint64(ph[8:])
		size := binary.LittleEndian.Uint64(ph[32:])
		covered := size == 0
		for _, s := range segments {
			if offset >= s.offset && offset-s.offset <= uint64(len(s.data)) && size <= uint64(len(s.data))-(offset-s.offset) {
				covered = true
				break
			}
		}
		if !covered {
			return nil, fmt.Errorf("SELF is missing data for ELF program header %d", i)
		}
	}
	output := make([]byte, outputSize)
	copy(output, data[elfOffset:elfOffset+headerEnd])
	for _, s := range segments {
		copy(output[s.offset:], s.data)
	}

	return output, nil
}
