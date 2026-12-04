//go:build windows

package translation

// cacheAffinity keeps the scheduler's placement on Windows.
type cacheAffinity struct{}

// currentCpu reports no CPU; Windows prefetch threads are not pinned.
func currentCpu() int {
	return -1
}

// follow leaves the thread's affinity unchanged.
func (a *cacheAffinity) follow(cpu int) {}
