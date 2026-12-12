package posix

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/rwlock"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func Pthread_rwlock_tryrdlock(rwlockHandlePtr *uintptr) uintptr {
	return libScePosix_pthread_rwlock_tryrdlock(rwlockHandlePtr)
}

func libScePosix_pthread_rwlock_tryrdlock(rwlockHandlePtr *uintptr) uintptr {
	rwlockAddr, err := resolveRwlock(rwlockHandlePtr, "pthread_rwlock_tryrdlock")
	if err != 0 {
		return err
	}

	// Lock the rwlock, unless a writer holds it.
	rwLock := (*PthreadRwlock)(unsafe.Pointer(rwlockAddr))
	hostRwlock := GetRwlock(rwlockAddr)
	if !hostRwlock.Mu.TryRLock() {
		if logger.LogSyncing {
			logger.Printf("%-132s %s tried to lock rwlock %s for reading.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("pthread_rwlock_tryrdlock"),
				GetRwlockNameText(rwLock, rwlockAddr),
			)
		}
		return EBUSY
	}
	if logger.LogSyncing {
		logger.Printf("%-132s %s locked rwlock %s for reading.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("pthread_rwlock_tryrdlock"),
			GetRwlockNameText(rwLock, rwlockAddr),
		)
	}

	return 0
}

func Pthread_rwlock_trywrlock(rwlockHandlePtr *uintptr) uintptr {
	return libScePosix_pthread_rwlock_trywrlock(rwlockHandlePtr)
}

func libScePosix_pthread_rwlock_trywrlock(rwlockHandlePtr *uintptr) uintptr {
	rwlockAddr, err := resolveRwlock(rwlockHandlePtr, "pthread_rwlock_trywrlock")
	if err != 0 {
		return err
	}

	// Lock the rwlock, unless anyone holds it.
	thread := emu.GetCurrentThread()
	threadPtr := (uintptr)(unsafe.Pointer(thread.Tcb.Thread))
	rwLock := (*PthreadRwlock)(unsafe.Pointer(rwlockAddr))
	hostRwlock := GetRwlock(rwlockAddr)
	if !hostRwlock.Mu.TryLock() {
		if logger.LogSyncing {
			logger.Printf("%-132s %s tried to lock rwlock %s for writing.\n",
				emu.GlobalModuleManager.GetCallSiteText(),
				color.Magenta.Sprint("pthread_rwlock_trywrlock"),
				GetRwlockNameText(rwLock, rwlockAddr),
			)
		}
		return EBUSY
	}
	hostRwlock.Owner = threadPtr
	if logger.LogSyncing {
		logger.Printf("%-132s %s locked rwlock %s for writing.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("pthread_rwlock_trywrlock"),
			GetRwlockNameText(rwLock, rwlockAddr),
		)
	}

	return 0
}

// resolveRwlock returns a rwlock's address, initializing a statically initialized one first.
func resolveRwlock(rwlockHandlePtr *uintptr, function string) (uintptr, uintptr) {
	if rwlockHandlePtr == nil {
		logger.Printf("%-132s %s failed due to invalid rwlock pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint(function),
		)
		return 0, EINVAL
	}
	rwlockAddr := *rwlockHandlePtr
	if rwlockAddr <= ThrRwlockDestroyed {
		return ensureStaticRwlock(rwlockHandlePtr, function)
	}

	return rwlockAddr, 0
}
