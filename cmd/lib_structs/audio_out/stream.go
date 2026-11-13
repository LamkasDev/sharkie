package audio_out

import (
	"sync"
	"time"

	"github.com/ebitengine/oto/v3"
)

// Output pacing, in milliseconds of host-side buffered audio (S16 stereo, 48 kHz).
// The guest's audio thread is released one buffer per port period, like real hardware,
// instead of in bursts whenever the host device pulls a chunk. Bursty release lets game
// mixers run ahead of their own decoder/voice threads and emit gaps at buffer edges.
const (
	audioOutBytesPerMs    = 48 * 4 // 48 frames/ms * 2 channels * 2 bytes.
	audioOutTargetLevelMs = 150    // Prefill level; must exceed the host device's pull size.
	audioOutLowLevelMs    = 20     // Below this, refill to the target without pacing.
	audioOutHighLevelMs   = 400    // Above this, hold the guest an extra period (clock drift).
)

// AudioOutStream paces guest output buffers into an oto player.
// The guest submits into a single pending slot (blocking while it is occupied), and a pacer
// goroutine moves it into a FIFO that the player reads without ever blocking, so one idle
// port can't stall oto's shared mixing goroutine.
type AudioOutStream struct {
	lock    sync.Mutex
	cond    *sync.Cond
	pending []byte
	fifo    []byte
	closed  bool
	period  time.Duration

	player  *oto.Player
	started bool
}

// NewAudioOutStream creates a stream with a pacing period of frames/sampleRate.
func NewAudioOutStream(ctx *oto.Context, frames uint32, sampleRate uint32) *AudioOutStream {
	if sampleRate == 0 {
		sampleRate = 48000
	}
	s := &AudioOutStream{
		period: time.Duration(frames) * time.Second / time.Duration(sampleRate),
	}
	s.cond = sync.NewCond(&s.lock)
	if ctx != nil {
		s.player = ctx.NewPlayer(s)
		s.player.SetBufferSize(audioOutTargetLevelMs * audioOutBytesPerMs)
	}
	go s.pace()

	return s
}

// Read implements io.Reader for the oto player and never blocks.
func (s *AudioOutStream) Read(p []byte) (int, error) {
	s.lock.Lock()
	defer s.lock.Unlock()
	n := copy(p, s.fifo)
	s.fifo = s.fifo[n:]
	if len(s.fifo) == 0 {
		s.fifo = nil
	}

	return n, nil
}

// Submit copies data into the pending slot, waiting until the previous buffer was released.
// A nil data only waits. Returns false if the stream was closed.
func (s *AudioOutStream) Submit(data []byte) bool {
	s.lock.Lock()
	defer s.lock.Unlock()
	for s.pending != nil && !s.closed {
		s.cond.Wait()
	}
	if s.closed {
		return false
	}
	if data != nil {
		s.pending = append([]byte(nil), data...)
		s.cond.Broadcast()
	}

	return true
}

// Close stops pacing, releases waiting guest threads and closes the player.
func (s *AudioOutStream) Close() {
	s.lock.Lock()
	s.closed = true
	s.cond.Broadcast()
	s.lock.Unlock()
	if s.player != nil {
		s.player.Close()
	}
}

// levelBytes returns the bytes queued on the host side. Must not hold s.lock (player reads take it).
func (s *AudioOutStream) levelBytes() int {
	s.lock.Lock()
	level := len(s.fifo)
	s.lock.Unlock()
	if s.player != nil {
		level += s.player.BufferedSize()
	}

	return level
}

// pace releases pending buffers into the FIFO, prefilling first and then one buffer per period.
func (s *AudioOutStream) pace() {
	refilling := true
	next := time.Now()
	for {
		s.lock.Lock()
		for s.pending == nil && !s.closed {
			s.cond.Wait()
		}
		if s.closed {
			s.lock.Unlock()
			return
		}
		s.lock.Unlock()

		level := s.levelBytes()
		if level < audioOutLowLevelMs*audioOutBytesPerMs {
			refilling = true
		}
		if refilling && level >= audioOutTargetLevelMs*audioOutBytesPerMs {
			refilling = false
			next = time.Now().Add(s.period)
		}
		if !refilling {
			if wait := time.Until(next); wait > 0 {
				time.Sleep(wait)
			}
			next = next.Add(s.period)
			if now := time.Now(); next.Before(now) {
				next = now // Fell behind (stall); don't release a burst to catch up.
			}
			if s.levelBytes() > audioOutHighLevelMs*audioOutBytesPerMs {
				continue
			}
		}

		s.lock.Lock()
		if s.player != nil {
			s.fifo = append(s.fifo, s.pending...)
		}
		s.pending = nil
		start := !s.started && s.player != nil && len(s.fifo) >= audioOutTargetLevelMs*audioOutBytesPerMs
		if start {
			s.started = true
		}
		s.cond.Broadcast()
		s.lock.Unlock()

		// Start playback once prefilled; oto's Play fills its buffer synchronously on some platforms.
		if start {
			s.player.Play()
		}
	}
}
