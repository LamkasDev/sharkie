package translation

// WaitOnFence blocks until every ring work submitted so far has finished.
func (t *GpuTranslator) WaitOnFence() {
	t.fenceMutex.Lock()
	fenceChan := t.fenceChan
	t.fenceMutex.Unlock()
	<-fenceChan
}

// SignalFence marks one submitted ring work finished and releases waiters
// once none are pending.
func (t *GpuTranslator) SignalFence() {
	t.fenceMutex.Lock()
	defer t.fenceMutex.Unlock()
	if t.fencePending > 0 {
		t.fencePending--
	}
	if t.fencePending != 0 {
		return
	}
	select {
	case <-t.fenceChan:
	default:
		close(t.fenceChan)
	}
}

// ResetFence marks one more ring work pending, making new waiters block.
func (t *GpuTranslator) ResetFence() {
	t.fenceMutex.Lock()
	defer t.fenceMutex.Unlock()
	t.fencePending++
	select {
	case <-t.fenceChan:
		t.fenceChan = make(chan struct{})
	default:
	}
}
