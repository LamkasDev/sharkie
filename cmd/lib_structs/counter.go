package lib_structs

import "time"

const TSC_FREQUENCY = uint64(1_600_000_000)
const PTC_FREQUENCY = uint64(1_600_000_000)

var TscStartTime = time.Now()

func ReadTsc() uintptr {
	return uintptr(durationTicks(time.Since(TscStartTime), TSC_FREQUENCY))
}

func ReadUptimeTsc() uintptr {
	return uintptr(durationTicks(time.Since(TscStartTime), PTC_FREQUENCY))
}

// Multiplying all nanoseconds by 1.6 GHz overflows uint64 after only
// 11.5 seconds. Scale whole seconds and the fractional remainder separately.
func durationTicks(elapsed time.Duration, frequency uint64) uint64 {
	seconds := uint64(elapsed / time.Second)
	nanoseconds := uint64(elapsed % time.Second)
	return seconds*frequency + nanoseconds*frequency/uint64(time.Second)
}
