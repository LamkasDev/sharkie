// Package atrac9 wraps LibAtrac9 (MIT, https://github.com/Thealexbarney/LibAtrac9,
// commit efca2e3af35562a09a9bb6deed90e45b4b824dc4) for decoding ATRAC9 audio.
// The C sources in this directory are vendored unmodified except for sharkie_shim.*.
package atrac9

/*
#cgo CFLAGS: -O2 -w
#cgo !windows LDFLAGS: -lm
#include <stdlib.h>
#include <string.h>
#include "libatrac9.h"
#include "sharkie_shim.h"
*/
import "C"

import (
	"fmt"
	"unsafe"
)

// ConfigDataSize is the size of ATRAC9 config data.
const ConfigDataSize = 4

// inputPadding is extra zeroed space after a frame, since the bit reader can peek past its end.
const inputPadding = 16

// CodecInfo describes a stream's configuration.
type CodecInfo struct {
	Channels           int
	SamplingRate       int
	SuperframeSize     int
	FramesInSuperframe int
	FrameSamples       int
}

// Decoder decodes a single ATRAC9 stream. It isn't safe for concurrent use.
type Decoder struct {
	handle unsafe.Pointer
	Info   CodecInfo

	input  *C.uchar
	pcm    *C.float
	output []float32
}

// NewDecoder creates a decoder for the given config data.
func NewDecoder(config [ConfigDataSize]byte) (*Decoder, error) {
	handle := C.Atrac9GetHandle()
	if handle == nil {
		return nil, fmt.Errorf("atrac9: out of memory")
	}
	cfg := (*C.uchar)(C.malloc(ConfigDataSize))
	defer C.free(unsafe.Pointer(cfg))
	C.memcpy(unsafe.Pointer(cfg), unsafe.Pointer(&config[0]), ConfigDataSize)
	if status := C.Atrac9InitDecoder(handle, cfg); status != 0 {
		C.Atrac9ReleaseHandle(handle)
		return nil, fmt.Errorf("atrac9: init failed (0x%X)", uint32(status))
	}
	var info C.Atrac9CodecInfo
	C.Atrac9GetCodecInfo(handle, &info)

	d := &Decoder{
		handle: handle,
		Info: CodecInfo{
			Channels:           int(info.channels),
			SamplingRate:       int(info.samplingRate),
			SuperframeSize:     int(info.superframeSize),
			FramesInSuperframe: int(info.framesInSuperframe),
			FrameSamples:       int(info.frameSamples),
		},
	}
	d.input = (*C.uchar)(C.calloc(C.size_t(d.Info.SuperframeSize+inputPadding), 1))
	d.pcm = (*C.float)(C.calloc(C.size_t(d.Info.FrameSamples*d.Info.Channels), 4))
	d.output = make([]float32, d.Info.FrameSamples*d.Info.Channels)

	return d, nil
}

// Close releases the decoder.
func (d *Decoder) Close() {
	if d.handle != nil {
		C.Atrac9ReleaseHandle(d.handle)
		C.free(unsafe.Pointer(d.input))
		C.free(unsafe.Pointer(d.pcm))
		d.handle = nil
	}
}

// DecodeFrame decodes one frame from the start of in, which should hold at least the rest of the
// current superframe. It returns interleaved samples on a 16-bit scale (valid until the next call)
// and the number of input bytes consumed.
func (d *Decoder) DecodeFrame(in []byte) ([]float32, int, error) {
	n := min(len(in), d.Info.SuperframeSize)
	C.memset(unsafe.Pointer(d.input), 0, C.size_t(d.Info.SuperframeSize+inputPadding))
	if n > 0 {
		C.memcpy(unsafe.Pointer(d.input), unsafe.Pointer(&in[0]), C.size_t(n))
	}
	var used C.int
	if status := C.SharkieAtrac9DecodeFloat(d.handle, d.input, d.pcm, &used); status != 0 {
		return nil, 0, fmt.Errorf("atrac9: decode failed (0x%X)", uint32(status))
	}
	copy(d.output, unsafe.Slice((*float32)(unsafe.Pointer(d.pcm)), len(d.output)))

	return d.output, min(int(used), n), nil
}
