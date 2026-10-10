package renderer

import (
	"sync/atomic"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

type RingWork struct {
	Number   uint64
	RingWork *gpu.RingWork
	ready    chan struct{}
}

type RingWorkSource struct {
	Count     uint64
	Channel   chan *RingWork
	IsClosing atomic.Bool
	OnSubmit  func()
}

func NewRingWorkSource() *RingWorkSource {
	return &RingWorkSource{Channel: make(chan *RingWork, 2)}
}

func (s *RingWorkSource) Submit(ringWork *gpu.RingWork) {
	if s.IsClosing.Load() {
		return
	}

	work := &RingWork{Number: s.Count, RingWork: ringWork, ready: make(chan struct{})}
	select {
	case s.Channel <- work:
		if s.OnSubmit != nil {
			s.OnSubmit()
		}
		close(work.ready)
		if logger.LogRendererInternal {
			logger.Printf("[%s] submitted ring work to channel.\n",
				color.Blue.Sprintf("Frame %d", s.Count),
			)
		}
		s.Count++
	default:
	}
}
