package ajm

import (
	"bytes"
	"encoding/binary"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/ajm/atrac9"
	"github.com/LamkasDev/sharkie/cmd/logger"
)

// ATRAC9 codec flags (high 32 bits of the instance flags).
const (
	at9FlagParseRiffHeader      = 1 << 0
	at9FlagNonInterleavedOutput = 1 << 8
)

type at9Codec struct {
	encoding uint32
	flags    uint32
	config   [atrac9.ConfigDataSize]byte
	decoder  *atrac9.Decoder

	framesDecoded       int // Frames decoded in the current superframe.
	superframeRemaining int // Bytes left in the current superframe.

	writer  pcmWriter
	ordered []float32
}

// newAt9Codec creates an uninitialized ATRAC9 codec.
func newAt9Codec(encoding uint32, flags uint32) *at9Codec {
	return &at9Codec{encoding: encoding, flags: flags, writer: pcmWriter{encoding: encoding}}
}

// initialize stores new config data and recreates the decoder.
func (c *at9Codec) initialize(params []byte) {
	copy(c.config[:], params)
	c.reset()
}

// reset recreates the decoder from the stored config, restarting at a superframe boundary.
func (c *at9Codec) reset() {
	if c.decoder != nil {
		c.decoder.Close()
		c.decoder = nil
	}
	c.framesDecoded, c.superframeRemaining = 0, 0
	if c.config == [atrac9.ConfigDataSize]byte{} {
		return
	}
	decoder, err := atrac9.NewDecoder(c.config)
	if err != nil {
		logger.Printf("ajm: at9 initialize failed (config=% X): %v\n", c.config, err)
		return
	}
	c.decoder = decoder
	c.superframeRemaining = decoder.Info.SuperframeSize
}

// close releases the decoder.
func (c *at9Codec) close() {
	if c.decoder != nil {
		c.decoder.Close()
		c.decoder = nil
	}
}

// writeCodecInfo writes the ATRAC9 codec info sideband.
func (c *at9Codec) writeCodecInfo(addr uintptr) {
	if c.decoder == nil {
		return
	}
	info := c.decoder.Info
	store32(addr, uint32(info.SuperframeSize))
	store32(addr+4, uint32(info.FramesInSuperframe))
	store32(addr+8, uint32(c.superframeRemaining))
	store32(addr+12, uint32(info.FrameSamples))
}

// format returns the channel count, sample rate and bitrate of the stream.
func (c *at9Codec) format() (uint32, uint32, uint32) {
	if c.decoder == nil {
		return 0, 0, 0
	}
	info := c.decoder.Info
	bitrate := info.SamplingRate * info.SuperframeSize * 8 / (info.FramesInSuperframe * info.FrameSamples)

	return uint32(info.Channels), uint32(info.SamplingRate), uint32(bitrate)
}

// minimumInputSize returns the bytes needed to decode the next frame (the rest of the superframe).
func (c *at9Codec) minimumInputSize() int {
	return c.superframeRemaining
}

// frameOutputSamples returns how many samples per channel the next frame produces, after skipping.
func (c *at9Codec) frameOutputSamples(g *gapless) (skip, samples int) {
	frameSamples := c.decoder.Info.FrameSamples
	skip = min(int(g.current.skip), frameSamples)
	samples = frameSamples - skip
	if g.init.total != 0 {
		samples = min(samples, int(g.current.total))
	}

	return skip, samples
}

// nextFrameSize returns the output bytes the next frame produces.
func (c *at9Codec) nextFrameSize(g *gapless) int {
	if c.decoder == nil {
		return 0
	}
	_, samples := c.frameOutputSamples(g)

	return samples * c.decoder.Info.Channels * pcmSize(c.encoding)
}

// process decodes one frame into out, consuming input and updating gapless state.
func (c *at9Codec) process(in *[]byte, out *outputBuffer, g *gapless) decodeResult {
	var r decodeResult
	if c.flags&at9FlagParseRiffHeader != 0 && bytes.HasPrefix(*in, []byte("RIFF")) {
		if !c.parseRiffHeader(in, g) {
			r.result = ResultInvalidData | ResultFatal
			return r
		}
		r.isReset = true
	}
	if c.decoder == nil {
		r.result = ResultNotInitialized
		return r
	}
	if len(*in) < c.superframeRemaining {
		r.result = ResultPartialInput
		return r
	}

	info := c.decoder.Info
	skip, samples := c.frameOutputSamples(g)
	pcm, used, err := c.decoder.DecodeFrame(*in)
	if err != nil {
		r.result = ResultCodecError | ResultFatal
		r.internalResult = -1
		return r
	}
	r.frames = 1
	*in = (*in)[used:]
	c.superframeRemaining -= used
	g.current.skip -= uint16(skip)

	// Write whole samples only.
	samples = min(samples, out.size()/(info.Channels*pcmSize(c.encoding)))
	out.write(c.writer.encode(c.order(pcm, skip, samples)))
	r.samples = uint32(samples)
	g.current.skipped += uint16(info.FrameSamples - samples)
	if g.init.total != 0 {
		g.current.total -= uint32(samples)
	}

	c.framesDecoded++
	if c.framesDecoded == info.FramesInSuperframe {
		c.skipSuperframeRest(in)
	} else if g.isEnd() {
		// Discard the rest of the superframe so the next job starts on a superframe boundary.
		for c.framesDecoded < info.FramesInSuperframe {
			if _, used, err := c.decoder.DecodeFrame(*in); err == nil {
				*in = (*in)[used:]
				c.superframeRemaining -= used
			}
			c.framesDecoded++
			r.frames++
		}
		c.skipSuperframeRest(in)
	}

	return r
}

// skipSuperframeRest drops the unused tail of the current superframe and starts the next one.
func (c *at9Codec) skipSuperframeRest(in *[]byte) {
	*in = (*in)[min(max(c.superframeRemaining, 0), len(*in)):]
	c.superframeRemaining = c.decoder.Info.SuperframeSize
	c.framesDecoded = 0
}

// order selects samples [skip, skip+count) of an interleaved frame, as interleaved or planar output.
func (c *at9Codec) order(pcm []float32, skip, count int) []float32 {
	channels := c.decoder.Info.Channels
	if c.flags&at9FlagNonInterleavedOutput == 0 {
		return pcm[skip*channels : (skip+count)*channels]
	}
	c.ordered = c.ordered[:0]
	for ch := range channels {
		for s := skip; s < skip+count; s++ {
			c.ordered = append(c.ordered, pcm[s*channels+ch])
		}
	}

	return c.ordered
}

var at9Guid = []byte{0xD2, 0x42, 0xE1, 0x47, 0xBA, 0x36, 0x8D, 0x4D, 0x88, 0xFC, 0x61, 0x65, 0x4F, 0x8C, 0x83, 0x6C}

// parseRiffHeader consumes a RIFF/WAVE AT9 header up to the data chunk, initializing the
// decoder from the fmt chunk and gapless parameters from the fact chunk.
func (c *at9Codec) parseRiffHeader(in *[]byte, g *gapless) bool {
	data := *in
	if len(data) < 12 || string(data[8:12]) != "WAVE" {
		return false
	}
	data = data[12:]
	for len(data) >= 8 {
		tag, length := string(data[:4]), int(binary.LittleEndian.Uint32(data[4:]))
		data = data[8:]
		if tag == "data" {
			*in = data
			return true
		}
		if length > len(data) {
			return false
		}
		chunk := data[:length]
		switch tag {
		case "fmt ":
			if length < 48 || binary.LittleEndian.Uint16(chunk) != 0xFFFE || !bytes.Equal(chunk[24:40], at9Guid) {
				return false
			}
			c.initialize(chunk[44:48])
		case "fact":
			if length < 8 {
				return false
			}
			g.init.total = binary.LittleEndian.Uint32(chunk)
			g.init.skip = uint16(binary.LittleEndian.Uint32(chunk[4:]))
			g.reset()
		}
		data = data[length:]
	}

	return false
}
