package kernel

import (
	"encoding/binary"
	"time"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/time"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x00000000000231C0
// __int64 __fastcall sceKernelCreateEventFlag(_QWORD *, __int64, unsigned int, __int64, __int64)
func libKernel_sceKernelCreateEventFlag(handlePtr uintptr, namePtr Cstring, attr, initPattern, optParamPtr uintptr) uintptr {
	// This is correct, btw.
	if handlePtr == 0 || optParamPtr != 0 {
		logger.Printf("%-132s %s failed due to invalid handle pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceKernelCreateEventFlag"),
		)
		return SCE_KERNEL_ERROR_EINVAL
	}

	handle := libKernel_sys_evf_create(namePtr, uint32(attr), uint64(initPattern))
	if handle == ERR_PTR {
		return emu.GetErrno() - SonyErrorOffset
	}

	efHandleSlice := unsafe.Slice((*byte)(unsafe.Pointer(handlePtr)), 8)
	binary.LittleEndian.PutUint64(efHandleSlice, uint64(handle))

	return 0
}

func libKernel_sys_evf_create(namePtr Cstring, attr uint32, initPattern uint64) uintptr {
	name := "unnamed"
	if namePtr != nil {
		name = GoString(namePtr)
	}
	if len(name) >= EVF_NAME_MAX {
		logger.Printf("%-132s %s failed due to too long name.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_create"),
		)
		emu.SetErrno(ENAMETOOLONG)
		return ERR_PTR
	}

	queueMode := attr & 0xF
	if queueMode != EVF_ATTR_TH_FIFO && queueMode != 0 {
		logger.Printf("%-132s %s requesting unknown queue mode %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_create"),
			color.Yellow.Sprintf("0x%X", queueMode),
		)
	}

	eventFlag := CreateEventFlag(name, attr, initPattern, initPattern)

	logger.Printf("%-132s %s created an event flag %s (name=%s, attr=%s, initPattern=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sys_evf_create"),
		color.Yellow.Sprintf("0x%X", eventFlag.Handle),
		color.Blue.Sprint(name),
		color.Yellow.Sprintf("0x%X", attr),
		color.Yellow.Sprintf("0x%X", initPattern),
	)
	return eventFlag.Handle
}

// 0x0000000000023370
// __int64 __fastcall sceKernelOpenEventFlag(_QWORD *, __int64)
func libKernel_sceKernelOpenEventFlag(handlePtr uintptr, namePtr Cstring) uintptr {
	if handlePtr == 0 || namePtr == nil {
		logger.Printf("%-132s %s failed due to invalid handle pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceKernelOpenEventFlag"),
		)
		return SCE_KERNEL_ERROR_EINVAL
	}
	name := GoString(namePtr)

	var foundEventFlag *EventFlag
	EventFlagLock.RLock()
	for _, eventFlag := range EventFlagRepo {
		if eventFlag.Name == name {
			foundEventFlag = eventFlag
			break
		}
	}
	EventFlagLock.RUnlock()

	if foundEventFlag == nil {
		logger.Printf("%-132s %s failed due to unknown event flag %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceKernelOpenEventFlag"),
			color.Blue.Sprint(name),
		)
		return SCE_KERNEL_ERROR_ENOENT
	}

	handleSlice := unsafe.Slice((*byte)(unsafe.Pointer(handlePtr)), 8)
	binary.LittleEndian.PutUint64(handleSlice, uint64(foundEventFlag.Handle))

	logger.Printf("%-132s %s opened event flag %s (name=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelOpenEventFlag"),
		color.Yellow.Sprintf("0x%X", foundEventFlag.Handle),
		color.Blue.Sprint(name),
	)
	return 0
}

// 0x0000000000023240
// __int64 __fastcall sceKernelWaitEventFlag(unsigned int, __int64, unsigned int, __int64, __int64)
func libKernel_sceKernelWaitEventFlag(handle uintptr, waitPattern uint64, waitMode uint32, outPatternPtr uintptr, timeout *Timeout) uintptr {
	err := libKernel_sys_evf_wait(handle, waitPattern, waitMode, outPatternPtr, timeout)
	if err == ERR_PTR {
		return emu.GetErrno() - SonyErrorOffset
	}

	return err
}

func libKernel_sys_evf_wait(handle uintptr, waitPattern uint64, waitMode uint32, outPatternPtr uintptr, timeout *Timeout) uintptr {
	eventFlag := GetEventFlag(handle)
	if eventFlag == nil {
		logger.Printf("%-132s %s failed due to unknown event flag handle %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_wait"),
			color.Yellow.Sprintf("0x%X", handle),
		)
		emu.SetErrno(ESRCH)
		return ERR_PTR
	}

	// A wait the pattern already satisfies consumes it right away.
	eventFlag.Cond.Mutex.Lock()
	if CheckEventFlagCondition(eventFlag.CurrentPattern, waitPattern, waitMode) {
		observed := eventFlag.ConsumeLocked(waitPattern, waitMode)
		eventFlag.Cond.Mutex.Unlock()
		finishEventFlagWait(eventFlag, observed, outPatternPtr)

		return 0
	}

	// Otherwise queue behind earlier waits until a set releases it.
	waiter := &EventFlagWaiter{Pattern: waitPattern, Mode: waitMode, Done: make(chan struct{})}
	eventFlag.Waiters = append(eventFlag.Waiters, waiter)
	eventFlag.Cond.Mutex.Unlock()
	if !waitEventFlagReleased(eventFlag, waiter, timeout) {
		storeEventFlagPattern(outPatternPtr, waiter.Result)
		emu.SetErrno(ETIMEDOUT)
		return ERR_PTR
	}
	finishEventFlagWait(eventFlag, waiter.Result, outPatternPtr)

	return 0
}

// waitEventFlagReleased blocks until a set releases the queued waiter or the
// timeout passes, and reports whether it was released. On timeout it stores
// the current pattern in the waiter's Result and zeroes the timeout.
func waitEventFlagReleased(eventFlag *EventFlag, waiter *EventFlagWaiter, timeout *Timeout) bool {
	if logger.LogSyncing {
		logger.Printf("%-132s %s waiting on event flag %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_wait"),
			GetEventFlagName(eventFlag),
		)
	}
	if timeout == nil {
		<-waiter.Done
		return true
	}

	timer := time.NewTimer(time.Duration(timeout.Microseconds) * time.Microsecond)
	defer timer.Stop()
	select {
	case <-waiter.Done:
		return true
	case <-timer.C:
	}

	// A set may have released the waiter while the timer fired.
	eventFlag.Cond.Mutex.Lock()
	defer eventFlag.Cond.Mutex.Unlock()
	if !eventFlag.RemoveWaiterLocked(waiter) {
		return true
	}
	waiter.Result = eventFlag.CurrentPattern
	timeout.Microseconds = 0
	if logger.LogSyncingFail {
		logger.Printf("%-132s %s timed out event flag %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_wait"),
			GetEventFlagName(eventFlag),
		)
	}

	return false
}

// storeEventFlagPattern writes a wait's observed pattern to the guest's
// optional result pointer.
func storeEventFlagPattern(outPatternPtr uintptr, pattern uint64) {
	if outPatternPtr == 0 {
		return
	}
	outPatternSlice := unsafe.Slice((*byte)(unsafe.Pointer(outPatternPtr)), 8)
	binary.LittleEndian.PutUint64(outPatternSlice, pattern)
}

// finishEventFlagWait stores the pattern a successful wait observed.
func finishEventFlagWait(eventFlag *EventFlag, observed uint64, outPatternPtr uintptr) {
	storeEventFlagPattern(outPatternPtr, observed)
	if logger.LogSyncing {
		logger.Printf("%-132s %s finished waiting on event flag %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_wait"),
			GetEventFlagName(eventFlag),
		)
	}
}

// 0x00000000000232B0
// __int64 sceKernelPollEventFlag()
func libKernel_sceKernelPollEventFlag(handle uintptr, waitPattern uint64, waitMode uint32, outPatternPtr uintptr) uintptr {
	err := libKernel_sys_evf_trywait(handle, waitPattern, waitMode, outPatternPtr)
	if err != 0 {
		return emu.GetErrno() - SonyErrorOffset
	}

	return 0
}

func libKernel_sys_evf_trywait(handle uintptr, waitPattern uint64, waitMode uint32, outPatternPtr uintptr) uintptr {
	eventFlag := GetEventFlag(handle)
	if eventFlag == nil {
		logger.Printf("%-132s %s failed due unknown event flag handle %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_trywait"),
			color.Yellow.Sprintf("0x%X", handle),
		)
		emu.SetErrno(ESRCH)
		return ERR_PTR
	}

	eventFlag.Cond.Mutex.Lock()
	defer eventFlag.Cond.Mutex.Unlock()

	// Check condition.
	if CheckEventFlagCondition(eventFlag.CurrentPattern, waitPattern, waitMode) {
		observed := eventFlag.ConsumeLocked(waitPattern, waitMode)
		storeEventFlagPattern(outPatternPtr, observed)

		if logger.LogSyncing {
			logger.Printf("%-132s %s finished waiting on event flag %s.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("sys_evf_trywait"),
				GetEventFlagName(eventFlag),
			)
		}
		return 0
	}

	if logger.LogSyncingFail {
		logger.Printf("%-132s %s tried waiting on event flag %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_trywait"),
			GetEventFlagName(eventFlag),
		)
	}

	// A failed poll still reports the current pattern; Rsdx picks its wait's
	// clear mode from it.
	storeEventFlagPattern(outPatternPtr, eventFlag.CurrentPattern)
	emu.SetErrno(EBUSY)

	return ERR_PTR
}

// 0x00000000000232E0
// __int64 sceKernelSetEventFlag()
func libKernel_sceKernelSetEventFlag(handle uintptr, bits uint64) uintptr {
	err := libKernel_sys_evf_set(handle, bits)
	if err != 0 {
		return emu.GetErrno() - SonyErrorOffset
	}

	return 0
}

func libKernel_sys_evf_set(handle uintptr, bits uint64) uintptr {
	eventFlag := GetEventFlag(handle)
	if eventFlag == nil {
		logger.Printf("%-132s %s failed due unknown event flag handle %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_set"),
			color.Yellow.Sprintf("0x%X", handle),
		)
		emu.SetErrno(ESRCH)
		return ERR_PTR
	}

	// Queued waits are released within the set, so back-to-back sets each
	// reach a waiter instead of merging into one pattern change.
	eventFlag.Cond.Mutex.Lock()
	eventFlag.CurrentPattern |= bits
	eventFlag.ReleaseWaitersLocked()
	eventFlag.Cond.Mutex.Unlock()

	if logger.LogSyncing {
		logger.Printf("%-132s %s set event flag %s to %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_set"),
			GetEventFlagName(eventFlag),
			color.Yellow.Sprintf("0x%X", bits),
		)
	}
	return 0
}

// 00000000000023310
// __int64 sceKernelClearEventFlag()
func libKernel_sceKernelClearEventFlag(handle uintptr, bits uint64) uintptr {
	err := libKernel_sys_evf_clear(handle, bits)
	if err != 0 {
		return emu.GetErrno() - SonyErrorOffset
	}

	return 0
}

func libKernel_sys_evf_clear(handle uintptr, bits uint64) uintptr {
	eventFlag := GetEventFlag(handle)
	if eventFlag == nil {
		logger.Printf("%-132s %s failed due unknown event flag handle %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_clear"),
			color.Yellow.Sprintf("0x%X", handle),
		)
		emu.SetErrno(ESRCH)
		return ERR_PTR
	}

	eventFlag.Cond.Mutex.Lock()
	eventFlag.CurrentPattern &= bits
	eventFlag.Cond.Mutex.Unlock()

	if logger.LogSyncing {
		logger.Printf("%-132s %s cleared event flag %s to %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_clear"),
			GetEventFlagName(eventFlag),
			color.Yellow.Sprintf("0x%X", bits),
		)
	}
	return 0
}

// 0x0000000000023210
// __int64 sceKernelDeleteEventFlag()
func libKernel_sceKernelDeleteEventFlag(handle uintptr, bits uint64) uintptr {
	err := libKernel_sys_evf_delete(handle, bits)
	if err != 0 {
		return emu.GetErrno() - SonyErrorOffset
	}

	return 0
}

func libKernel_sys_evf_delete(handle uintptr, bits uint64) uintptr {
	eventFlag := GetEventFlag(handle)
	if eventFlag == nil {
		logger.Printf("%-132s %s failed due unknown event flag handle %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sys_evf_delete"),
			color.Yellow.Sprintf("0x%X", handle),
		)
		emu.SetErrno(ESRCH)
		return ERR_PTR
	}

	DeleteEventFlag(handle)

	logger.Printf("%-132s %s deleted event flag %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sys_evf_delete"),
		GetEventFlagName(eventFlag),
	)
	return 0
}
