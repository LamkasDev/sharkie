package ajm

import (
	"encoding/binary"
	"math"
)

// gaplessState mirrors the sideband gapless decode structure.
type gaplessState struct {
	total   uint32 // Samples left to output (0 = unlimited when the initial value is 0).
	skip    uint16 // Samples left to skip.
	skipped uint16
}

type gapless struct {
	init, current gaplessState
}

// isEnd reports whether a limited stream has output all of its samples.
func (g *gapless) isEnd() bool { return g.init.total != 0 && g.current.total == 0 }

// reset restarts progress from the initial gapless parameters.
func (g *gapless) reset() {
	g.current = gaplessState{total: g.init.total, skip: g.init.skip}
}

// apply updates the gapless parameters mid-stream, keeping the progress already made.
func (g *gapless) apply(total uint32, skip uint16) bool {
	ok := true
	if total != 0 || skip == 0 {
		processed := int64(g.init.total) - int64(g.current.total)
		if int64(total) >= processed {
			g.current.total = uint32(int64(total) - processed)
			g.init.total = total
		} else {
			ok = false
		}
	}
	if skip != 0 || total == 0 {
		skipped := int32(g.init.skip) - int32(g.current.skip)
		if int32(skip) >= skipped {
			g.current.skip = uint16(int32(skip) - skipped)
			g.init.skip = skip
		} else {
			ok = false
		}
	}

	return ok
}

// outputBuffer writes sequentially across several guest output buffers.
type outputBuffer struct{ chunks [][]byte }

// size returns the remaining output capacity in bytes.
func (o *outputBuffer) size() int {
	n := 0
	for _, c := range o.chunks {
		n += len(c)
	}

	return n
}

// write copies bytes into the remaining output buffers and returns the count written.
func (o *outputBuffer) write(b []byte) int {
	written := 0
	for len(b) > 0 && len(o.chunks) > 0 {
		n := copy(o.chunks[0], b)
		b = b[n:]
		written += n
		o.chunks[0] = o.chunks[0][n:]
		if len(o.chunks[0]) == 0 {
			o.chunks = o.chunks[1:]
		}
	}

	return written
}

// pcmWriter converts decoded samples (16-bit scale floats) to an output encoding.
type pcmWriter struct {
	encoding uint32
	scratch  []byte
}

// encode converts samples (in order) and returns the encoded bytes (valid until the next call).
func (w *pcmWriter) encode(samples []float32) []byte {
	size := pcmSize(w.encoding)
	if cap(w.scratch) < len(samples)*size {
		w.scratch = make([]byte, len(samples)*size)
	}
	out := w.scratch[:len(samples)*size]
	for i, s := range samples {
		switch w.encoding {
		case EncodingS32:
			v := math.Floor(float64(s)*65536 + 0.5)
			binary.LittleEndian.PutUint32(out[i*4:], uint32(int32(max(min(v, math.MaxInt32), math.MinInt32))))
		case EncodingFloat:
			binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(s/32768))
		default:
			v := math.Floor(float64(s) + 0.5)
			binary.LittleEndian.PutUint16(out[i*2:], uint16(int16(max(min(v, math.MaxInt16), math.MinInt16))))
		}
	}

	return out
}

type decodeResult struct {
	result         uint32
	internalResult int32
	frames         uint32
	samples        uint32 // Samples per channel written.
	isReset        bool
}

// codec is a decoder backing an instance.
type codec interface {
	initialize(params []byte)
	reset()
	writeCodecInfo(addr uintptr)
	format() (channels, sampleRate, bitrate uint32)
	minimumInputSize() int
	nextFrameSize(g *gapless) int
	process(in *[]byte, out *outputBuffer, g *gapless) decodeResult
	close()
}

// Instance is a decoder instance created with sceAjmInstanceCreate.
type Instance struct {
	codecType    uint32
	encoding     uint32
	gaplessLoop  bool
	gapless      gapless
	totalSamples uint64
	codec        codec
}

// newInstance creates an instance from sceAjmInstanceCreate flags.
func newInstance(codecType uint32, flags uint64) *Instance {
	inst := &Instance{
		codecType:   codecType,
		encoding:    uint32(flags>>instanceFlagsFormatShift) & 0x7,
		gaplessLoop: flags&(1<<instanceFlagsGaplessLoopBit) != 0,
	}
	if inst.encoding > EncodingFloat {
		inst.encoding = EncodingS16
	}
	codecFlags := uint32(flags >> instanceFlagsCodecShift)
	switch codecType {
	case CodecAt9Dec:
		inst.codec = newAt9Codec(inst.encoding, codecFlags)
	default:
		inst.codec = &unsupportedCodec{}
	}

	return inst
}

// reset clears decode progress and the codec state.
func (inst *Instance) reset() {
	inst.totalSamples = 0
	inst.gapless.reset()
	inst.codec.reset()
}

// execute runs a job on the instance, writing output samples and sideband results to guest memory.
func (inst *Instance) execute(j *job) {
	in := sidebandReader{data: j.inputControl}
	out := sidebandWriter{p: j.outputControl, end: j.outputControl + j.outputControlSize}
	control := jobControlFlags(j.flags)
	run := jobRunFlags(j.flags)
	sideband := jobSidebandFlags(j.flags)

	// Sideband inputs are laid out as: format, gapless, resample, initialize.
	var gaplessIn, initIn []byte
	if sideband&sidebandFormat != 0 {
		in.next(sidebandFormatSize)
	}
	if sideband&sidebandGaplessDecode != 0 {
		gaplessIn = in.next(sidebandGaplessSize)
	}
	if control&controlResample != 0 {
		in.next(sidebandResampleSize)
	}
	if control&controlInitialize != 0 {
		initIn = in.next(sidebandInitSize)
	}

	// Sideband outputs are laid out as: result, stream, format, gapless, multiple frames, codec info.
	resultAddr := out.next(sidebandResultSize)
	var streamAddr, formatAddr, gaplessAddr, mframeAddr, infoAddr uintptr
	if sideband&sidebandStream != 0 {
		streamAddr = out.next(sidebandStreamSize)
	}
	if sideband&sidebandFormat != 0 {
		formatAddr = out.next(sidebandFormatSize)
	}
	if sideband&sidebandGaplessDecode != 0 {
		gaplessAddr = out.next(sidebandGaplessSize)
	}
	if run&runMultipleFrames != 0 {
		mframeAddr = out.next(sidebandMFrameSize)
	}
	if run&runGetCodecInfo != 0 {
		infoAddr = out.next(sidebandAt9CodecInfoSize)
	}

	var result uint32
	var internalResult int32
	if control&controlReset != 0 {
		inst.reset()
	}
	if initIn != nil {
		inst.codec.initialize(initIn)
	}
	if gaplessIn != nil {
		total := binary.LittleEndian.Uint32(gaplessIn)
		skip := binary.LittleEndian.Uint16(gaplessIn[4:])
		if !inst.gapless.apply(total, skip) {
			result |= ResultInvalidParameter
		}
	}

	input := j.input
	output := outputBuffer{chunks: j.outputs}
	inputSize, outputSize := len(input), output.size()
	var frames uint32
	for len(input) > 0 {
		if inst.gaplessLoop && inst.gapless.isEnd() {
			inst.gapless.reset()
			inst.totalSamples = 0
		}
		if !inst.gapless.isEnd() && output.size() < inst.codec.nextFrameSize(&inst.gapless) {
			result |= ResultNotEnoughRoom
		}
		if len(input) < inst.codec.minimumInputSize() {
			result |= ResultPartialInput
		}
		if result != 0 {
			break
		}
		before := len(input)
		r := inst.codec.process(&input, &output, &inst.gapless)
		if r.isReset {
			inst.totalSamples = 0
		} else {
			inst.totalSamples += uint64(r.samples)
		}
		frames += r.frames
		if r.result != 0 {
			result |= r.result
			internalResult = r.internalResult
			break
		}
		if run&runMultipleFrames == 0 || (len(input) == before && r.samples == 0) {
			break
		}
	}

	if resultAddr != 0 {
		store32(resultAddr, result)
		store32(resultAddr+4, uint32(internalResult))
	}
	if streamAddr != 0 {
		store32(streamAddr, uint32(inputSize-len(input)))
		store32(streamAddr+4, uint32(outputSize-output.size()))
		store64(streamAddr+8, inst.totalSamples)
	}
	if formatAddr != 0 {
		channels, rate, bitrate := inst.codec.format()
		store32(formatAddr, channels)
		store32(formatAddr+4, ChannelMask(channels))
		store32(formatAddr+8, rate)
		store32(formatAddr+12, inst.encoding)
		store32(formatAddr+16, bitrate)
	}
	if gaplessAddr != 0 {
		store32(gaplessAddr, inst.gapless.current.total)
		store16(gaplessAddr+4, inst.gapless.current.skip)
		store16(gaplessAddr+6, inst.gapless.current.skipped)
	}
	if mframeAddr != 0 {
		store32(mframeAddr, frames)
	}
	if infoAddr != 0 {
		inst.codec.writeCodecInfo(infoAddr)
	}
}

// executeStatistics fills statistics sideband outputs with plausible idle-engine values.
func executeStatistics(j *job) {
	in := sidebandReader{data: j.inputControl}
	out := sidebandWriter{p: j.outputControl, end: j.outputControl + j.outputControlSize}
	flags := statisticsFlags(j.flags)
	var intervals uint32
	if flags&statisticsEngine != 0 {
		if params := in.next(sidebandEngineParamsSize); params != nil {
			intervals = min(binary.LittleEndian.Uint32(params), 3)
		}
	}
	out.next(sidebandResultSize)
	if flags&statisticsEngine != 0 {
		if addr := out.next(sidebandEngineSize); addr != 0 {
			store32(addr, math.Float32bits(0.05))
			for i := range uintptr(intervals) {
				store32(addr+4+i*4, math.Float32bits(0.01))
			}
		}
	}
	if flags&statisticsEnginePerCodec != 0 {
		if addr := out.next(sidebandEnginePerCodecSize); addr != 0 {
			guestBytes(addr, 2)[0], guestBytes(addr, 2)[1] = 1, CodecAt9Dec
			store32(addr+4, math.Float32bits(0.01))
		}
	}
	if flags&statisticsMemory != 0 {
		if addr := out.next(sidebandStatisticsMemSize); addr != 0 {
			for i, v := range []uint32{0x400000, 0x400000, 0x4200, 0x2000, 0x2000, 0x400} {
				store32(addr+uintptr(i)*4, v)
			}
		}
	}
}

// unsupportedCodec consumes its input and produces no samples (as before AJM was implemented).
type unsupportedCodec struct{}

// initialize ignores codec parameters.
func (*unsupportedCodec) initialize([]byte) {}

// reset does nothing.
func (*unsupportedCodec) reset() {}

// writeCodecInfo leaves the codec info zeroed.
func (*unsupportedCodec) writeCodecInfo(uintptr) {}

// format reports a stereo 48 kHz stream.
func (*unsupportedCodec) format() (uint32, uint32, uint32) { return 2, 48000, 0 }

// minimumInputSize requires any input, so empty input reports partial input.
func (*unsupportedCodec) minimumInputSize() int { return 1 }

// nextFrameSize needs no output space.
func (*unsupportedCodec) nextFrameSize(*gapless) int { return 0 }

// close does nothing.
func (*unsupportedCodec) close() {}

// process consumes all input without producing samples.
func (*unsupportedCodec) process(in *[]byte, _ *outputBuffer, _ *gapless) decodeResult {
	*in = (*in)[len(*in):]
	return decodeResult{frames: 1}
}
