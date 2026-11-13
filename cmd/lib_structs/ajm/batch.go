package ajm

// Batch layout: a sequence of job chunks ([identJob, instance] + size) each followed by `size`
// bytes of sub-chunks (buffers and flags), or inline chunks holding opaque sideband data.

// chunkHeader encodes a chunk header word.
func chunkHeader(ident uint32, payload uint32) uint32 {
	return (ident & 0x3F) | (payload&0xFFFFF)<<6
}

// writeBufferChunk writes an address/size chunk and returns the address after it.
func writeBufferChunk(p uintptr, ident uint32, size uint64, addr uintptr) uintptr {
	store32(p, chunkHeader(ident, 0))
	store32(p+4, uint32(size))
	store64(p+8, uint64(addr))

	return p + chunkBufferSize
}

// writeFlagsChunk writes a job flags chunk and returns the address after it.
func writeFlagsChunk(p uintptr, ident uint32, flags uint64) uintptr {
	store32(p, chunkHeader(ident, uint32(flags>>32)))
	store32(p+4, uint32(flags))
	return p + chunkFlagsSize
}

// finishJob writes the job header once the job body is complete and returns the job end.
func finishJob(buffer uintptr, instance uint32, end uintptr) uintptr {
	store32(buffer, chunkHeader(identJob, instance))
	store32(buffer+4, uint32(end-buffer-chunkJobSize))
	return end
}

// Buffer is an address/size pair as passed to split-buffer jobs.
type Buffer struct {
	Address uintptr
	Size    uint64
}

// WriteControlJob appends a control job to a batch buffer and returns the end of the job.
func WriteControlJob(buffer uintptr, instance uint32, flags uint64, sidebandIn uintptr, sidebandInSize uint64, sidebandOut uintptr, sidebandOutSize uint64, returnAddress uintptr) uintptr {
	p := buffer + chunkJobSize
	if returnAddress != 0 {
		p = writeBufferChunk(p, identReturnAddressBuf, 0, returnAddress)
	}
	p = writeBufferChunk(p, identInputControlBuf, sidebandInSize, sidebandIn)
	if instance == InstanceStatistics {
		flags &= 0x0000_0000_C001_8007
	} else {
		flags &= 0x0000_6000_0000_E7FF
	}
	p = writeFlagsChunk(p, identControlFlags, flags)
	p = writeBufferChunk(p, identOutputControlBuf, sidebandOutSize, sidebandOut)

	return finishJob(buffer, instance, p)
}

// WriteRunJob appends a run (decode) job to a batch buffer and returns the end of the job.
func WriteRunJob(buffer uintptr, instance uint32, flags uint64, inputs []Buffer, outputs []Buffer, sidebandOut uintptr, sidebandOutSize uint64, returnAddress uintptr) uintptr {
	p := buffer + chunkJobSize
	if returnAddress != 0 {
		p = writeBufferChunk(p, identReturnAddressBuf, 0, returnAddress)
	}
	for _, in := range inputs {
		p = writeBufferChunk(p, identInputRunBuf, in.Size, in.Address)
	}
	p = writeFlagsChunk(p, identRunFlags, flags&0x0000_E000_0000_1FFF)
	for _, out := range outputs {
		p = writeBufferChunk(p, identOutputRunBuf, out.Size, out.Address)
	}
	p = writeBufferChunk(p, identOutputControlBuf, sidebandOutSize, sidebandOut)

	return finishJob(buffer, instance, p)
}

// WriteInlineBuffer copies data into the batch and returns the end of the chunk.
// The address of the copy is stored to batchAddressOut.
func WriteInlineBuffer(buffer uintptr, data uintptr, size uint64, batchAddressOut uintptr) uintptr {
	aligned := (size + 7) &^ 7
	store32(buffer, chunkHeader(identInlineBuf, 0))
	store32(buffer+4, uint32(aligned))
	dst := buffer + chunkJobSize
	copy(guestBytes(dst, size), guestBytes(data, size))
	if batchAddressOut != 0 {
		store64(batchAddressOut, uint64(dst))
	}

	return dst + uintptr(aligned)
}

// job is a parsed batch job.
type job struct {
	instance uint32
	flags    uint64
	hasFlags bool

	input   []byte
	outputs [][]byte

	inputControl      []byte
	outputControl     uintptr
	outputControlSize uintptr
}

// parseBatch parses a batch buffer into jobs. It returns false if the batch is malformed.
func parseBatch(addr uintptr, size uint32) ([]*job, bool) {
	var jobs []*job
	end := addr + uintptr(size)
	p := addr
	for p < end {
		if p+chunkJobSize > end {
			return nil, false
		}
		header := load32(p)
		jobSize := uintptr(load32(p + 4))
		p += chunkJobSize
		if p+jobSize > end {
			return nil, false
		}
		switch header & 0x3F {
		case identInlineBuf:
			p += jobSize
			continue
		case identJob:
		default:
			return nil, false
		}

		j := &job{instance: (header >> 6) & 0xFFFFF}
		jobEnd := p + jobSize
		for p < jobEnd {
			ident := load32(p) & 0x3F
			switch ident {
			case identControlFlags, identRunFlags:
				if p+chunkFlagsSize > jobEnd || j.hasFlags {
					return nil, false
				}
				j.flags = uint64(load32(p)>>6&0xFFFFF)<<32 | uint64(load32(p+4))
				j.hasFlags = true
				p += chunkFlagsSize
			case identInputRunBuf, identInputControlBuf, identOutputRunBuf, identOutputControlBuf, identReturnAddressBuf:
				if p+chunkBufferSize > jobEnd {
					return nil, false
				}
				bufSize := uint64(load32(p + 4))
				bufAddr := uintptr(load64(p + 8))
				p += chunkBufferSize
				if bufAddr == 0 || bufSize == 0 {
					continue
				}
				switch ident {
				case identInputRunBuf:
					j.input = append(j.input, guestBytes(bufAddr, bufSize)...)
				case identInputControlBuf:
					j.inputControl = guestBytes(bufAddr, bufSize)
				case identOutputRunBuf:
					j.outputs = append(j.outputs, guestBytes(bufAddr, bufSize))
				case identOutputControlBuf:
					j.outputControl, j.outputControlSize = bufAddr, uintptr(bufSize)
				}
			default:
				return nil, false
			}
		}
		if !j.hasFlags {
			return nil, false
		}
		jobs = append(jobs, j)
	}

	return jobs, true
}

// sidebandReader consumes sideband input structures in order.
type sidebandReader struct{ data []byte }

// next consumes a sideband input structure, or returns nil if too little data remains.
func (r *sidebandReader) next(size int) []byte {
	if len(r.data) < size {
		return nil
	}
	b := r.data[:size]
	r.data = r.data[size:]

	return b
}

// sidebandWriter hands out zeroed sideband output structures in order.
type sidebandWriter struct{ p, end uintptr }

// next zeroes and returns the address of a sideband output structure, or 0 if it does not fit.
func (w *sidebandWriter) next(size uintptr) uintptr {
	if w.p == 0 || w.p+size > w.end {
		return 0
	}
	addr := w.p
	zero(addr, size)
	w.p += size

	return addr
}
