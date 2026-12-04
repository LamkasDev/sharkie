//go:build linux

package translation

import (
	"os"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// cacheAffinity pins the calling locked thread to the CPUs sharing a last-
// level cache with a followed CPU, caching each CPU's set.
type cacheAffinity struct {
	sets    map[int]unix.CPUSet
	current int
	pinned  bool
}

// currentCpu returns the CPU the calling thread runs on or -1.
func currentCpu() int {
	var cpu uint32
	if _, _, errno := unix.RawSyscall(unix.SYS_GETCPU, uintptr(unsafe.Pointer(&cpu)), 0, 0); errno != 0 {
		return -1
	}

	return int(cpu)
}

// follow restricts the calling thread to cpu's last-level cache group,
// skipping the syscall when already there. Unknown CPUs leave it unpinned.
func (a *cacheAffinity) follow(cpu int) {
	if cpu < 0 {
		return
	}
	if a.sets == nil {
		a.sets = map[int]unix.CPUSet{}
	}
	set, ok := a.sets[cpu]
	if !ok {
		set, ok = lastLevelCacheSet(cpu)
		if !ok {
			return
		}
		a.sets[cpu] = set
	}
	if a.pinned && a.sets[a.current] == set {
		return
	}
	if unix.SchedSetaffinity(0, &set) == nil {
		a.current, a.pinned = cpu, true
	}
}

// lastLevelCacheSet reads the CPUs sharing cpu's L3 cache from sysfs.
func lastLevelCacheSet(cpu int) (unix.CPUSet, bool) {
	var set unix.CPUSet
	data, err := os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(cpu) + "/cache/index3/shared_cpu_list")
	if err != nil {
		return set, false
	}

	// The list holds comma-separated CPUs and inclusive ranges.
	for _, part := range strings.Split(strings.TrimSpace(string(data)), ",") {
		low, high, isRange := strings.Cut(part, "-")
		first, err := strconv.Atoi(low)
		if err != nil {
			return set, false
		}
		last := first
		if isRange {
			if last, err = strconv.Atoi(high); err != nil {
				return set, false
			}
		}
		for i := first; i <= last; i++ {
			set.Set(i)
		}
	}

	return set, set.Count() != 0
}
