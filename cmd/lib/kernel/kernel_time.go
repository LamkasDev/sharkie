package kernel

import (
	"time"

	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/lib/posix"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/time"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func SceKernelGetProcessTime() uintptr {
	return libKernel_sceKernelGetProcessTime()
}

// 0x0000000000014D50
// __int64 sceKernelGetProcessTime()
func libKernel_sceKernelGetProcessTime() uintptr {
	elapsed := time.Since(TscStartTime)
	micros := uintptr(elapsed.Microseconds())

	if logger.LogMisc {
		logger.Printf("%-132s %s returned %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceKernelGetProcessTime"),
			color.Yellow.Sprintf("0x%X", micros),
		)
	}
	return micros
}

// 0x0000000000014CE0
// __int64 __fastcall sceKernelGettimeofday(__int64)
func libKernel_sceKernelGettimeofday(timevalue *Timevalue) uintptr {
	err := posix.Gettimeofday(timevalue, nil)
	if err != 0 {
		return emu.GetErrno() - SonyErrorOffset
	}

	return 0
}

func SceKernelConvertUtcToLocaltime(utcTime int64, localTimePtr *int64, timesec *Timesec, dstSecPtr *uint64) uintptr {
	return libKernel_sceKernelConvertUtcToLocaltime(utcTime, localTimePtr, timesec, dstSecPtr)
}

// 0x00000000000151D0
// __int64 __fastcall sceKernelConvertUtcToLocaltime(__int64, _QWORD *, __int64, _DWORD *)
func libKernel_sceKernelConvertUtcToLocaltime(utcTime int64, localTimePtr *int64, timesec *Timesec, dstSecPtr *uint64) uintptr {
	instant := time.Unix(utcTime, 0).In(time.Local)
	west, dst, _ := timezoneSeconds(instant)
	localTime := utcTime - int64(west) + int64(dst)
	if localTimePtr != nil {
		*localTimePtr = localTime
	}
	if timesec != nil {
		timesec.UtcTime = utcTime
		timesec.WestSec = west
		timesec.DstSec = dst
	}
	if dstSecPtr != nil {
		*dstSecPtr = uint64(int64(dst))
	}

	return 0
}

func SceKernelConvertLocaltimeToUtc(localTime int64, isDst int64, utcTimePtr *int64, timesec *Timesec, dstSecPtr *int32) uintptr {
	return libKernel_sceKernelConvertLocaltimeToUtc(localTime, isDst, utcTimePtr, timesec, dstSecPtr)
}

// 0x0000000000015290
// __int64 __fastcall sceKernelConvertLocaltimeToUtc(__int64, __int64, _QWORD *, __int64, _DWORD *)
func libKernel_sceKernelConvertLocaltimeToUtc(localTime int64, isDst int64, utcTimePtr *int64, timesec *Timesec, dstSecPtr *int32) uintptr {
	// The input encodes wall-clock fields as seconds from the Unix epoch.
	wall := time.Unix(localTime, 0).UTC()
	instant := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), 0, time.Local)
	west, dst, daylight := timezoneSeconds(instant)

	// At the autumn overlap both offsets can describe the same wall time.
	// Outside an overlap libc's mktime applies explicit tm_isdst adjustments.
	if isDst >= 0 {
		offset := -west
		if isDst > 0 {
			offset += daylight
		}
		candidate := time.Unix(localTime-int64(offset), 0).In(time.Local)
		_, actualOffset := candidate.Zone()
		if candidate.Unix()+int64(actualOffset) == localTime && candidate.IsDST() == (isDst > 0) {
			instant = candidate
			west, dst, daylight = timezoneSeconds(instant)
		}
	}
	utcTime := instant.Unix()
	if utcTimePtr != nil {
		*utcTimePtr = utcTime
	}
	if timesec != nil {
		*timesec = Timesec{UtcTime: utcTime, WestSec: west, DstSec: dst}
	}
	if dstSecPtr != nil {
		*dstSecPtr = daylight
	}

	return 0
}

// timezoneSeconds separates the standard offset from the seasonal adjustment.
// Probe adjacent zone periods rather than assuming DST always lasts one hour.
func timezoneSeconds(instant time.Time) (west, dst, daylight int32) {
	_, offset := instant.Zone()
	standard := offset
	var summer int
	haveStandard, haveSummer := !instant.IsDST(), instant.IsDST()
	if haveSummer {
		summer = offset
	}
	for _, direction := range []int{-1, 1} {
		probe := instant
		for i := 0; i < 4 && (!haveStandard || !haveSummer); i++ {
			start, end := probe.ZoneBounds()
			if direction < 0 {
				if start.IsZero() {
					break
				}
				probe = start.Add(-time.Second)
			} else {
				if end.IsZero() {
					break
				}
				probe = end
			}
			if probe.Sub(instant) > 370*24*time.Hour || instant.Sub(probe) > 370*24*time.Hour {
				break
			}
			_, candidateOffset := probe.Zone()
			if probe.IsDST() && !haveSummer {
				summer, haveSummer = candidateOffset, true
			} else if !probe.IsDST() && !haveStandard {
				standard, haveStandard = candidateOffset, true
			}
		}
	}
	if haveSummer && haveStandard {
		daylight = int32(summer - standard)
	}

	return int32(-standard), int32(offset - standard), daylight
}
