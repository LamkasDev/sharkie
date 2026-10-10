package video_out

import (
	"sync"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
)

// One patched-flip interrupt completes one submitted flip. RegisterOnce would
// run every pending request on the first interrupt, including buffers whose
// rendering has not completed yet.
type eopFlipQueue struct {
	mutex   sync.Mutex
	pending []func()
}

func newEopFlipQueue(handler *irq.InterruptHandler) *eopFlipQueue {
	queue := &eopFlipQueue{}
	handler.Register(irq.InterruptIdGraphicsFlip, func(irq.InterruptId) {
		queue.mutex.Lock()
		if len(queue.pending) == 0 {
			queue.mutex.Unlock()
			return
		}
		callback := queue.pending[0]
		queue.pending[0] = nil
		queue.pending = queue.pending[1:]
		queue.mutex.Unlock()
		callback()
	})

	return queue
}

func (queue *eopFlipQueue) submit(callback func()) {
	queue.mutex.Lock()
	queue.pending = append(queue.pending, callback)
	queue.mutex.Unlock()
}

var pendingEopFlips = newEopFlipQueue(irq.GlobalInterruptHandler)
