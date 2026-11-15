package renderer

import (
	"sync"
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

	// closeLock keeps Close from closing Channel while a submitter sends on it;
	// submitMutex keeps numbering and queue order consistent across threads.
	closeLock   sync.RWMutex
	submitMutex sync.Mutex
}

func NewRingWorkSource() *RingWorkSource {
	return &RingWorkSource{Channel: make(chan *RingWork, 2)}
}

// Submit queues guest ring work, blocking while the queue is full so no
// submission is lost; the guest thread waits as it would on a full GPU queue.
func (s *RingWorkSource) Submit(ringWork *gpu.RingWork) {
	s.closeLock.RLock()
	defer s.closeLock.RUnlock()
	s.submitMutex.Lock()
	defer s.submitMutex.Unlock()
	if s.IsClosing.Load() {
		return
	}

	work := &RingWork{Number: s.Count, RingWork: ringWork, ready: make(chan struct{})}
	s.Count++
	if s.OnSubmit != nil {
		s.OnSubmit()
	}
	s.Channel <- work
	close(work.ready)
	if logger.LogRendererInternal {
		logger.Printf("[%s] submitted ring work to channel.\n",
			color.Blue.Sprintf("Frame %d", work.Number),
		)
	}
}

// Close stops accepting ring work and closes the channel once in-progress
// submissions, which the consumer keeps draining, have been queued.
func (s *RingWorkSource) Close() {
	s.IsClosing.Store(true)
	s.closeLock.Lock()
	close(s.Channel)
	s.closeLock.Unlock()
}
