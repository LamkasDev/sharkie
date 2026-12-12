package posix

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/libc"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/rwlock"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func Pthread_rwlock_destroy(rwlockHandlePtr *uintptr) uintptr {
	return libScePosix_pthread_rwlock_destroy(rwlockHandlePtr)
}

func libScePosix_pthread_rwlock_destroy(rwlockHandlePtr *uintptr) uintptr {
	if rwlockHandlePtr == nil {
		logger.Printf("%-132s %s failed due to invalid rwlock pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("pthread_rwlock_destroy"),
		)
		return EINVAL
	}

	// A static rwlock that was never used owns no record.
	rwlockAddr := *rwlockHandlePtr
	if rwlockAddr <= ThrRwlockDestroyed {
		*rwlockHandlePtr = ThrRwlockDestroyed
		return 0
	}

	// Free the record before dropping the host lock, so a reused address
	// always starts with a fresh lock.
	rwLock := (*PthreadRwlock)(unsafe.Pointer(rwlockAddr))
	name := GetRwlockNameText(rwLock, rwlockAddr)
	if !GlobalGoAllocator.Free(rwlockAddr) {
		logger.Printf("%-132s %s failed freeing untracked pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("pthread_rwlock_destroy"),
		)
		return EFAULT
	}
	RwlockRepo.Delete(rwlockAddr)
	*rwlockHandlePtr = ThrRwlockDestroyed

	if logger.LogSyncing {
		logger.Printf("%-132s %s destroyed rwlock %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("pthread_rwlock_destroy"),
			name,
		)
	}
	return 0
}
