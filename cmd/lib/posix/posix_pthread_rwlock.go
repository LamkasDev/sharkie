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

// ensureStaticRwlock returns the rwlock a handle refers to, creating it when
// the handle still holds a static initializer. The handle is read again under
// RwlockLock so racing first users share one rwlock.
func ensureStaticRwlock(rwlockHandlePtr *uintptr, caller string) (uintptr, uintptr) {
	RwlockLock.Lock()
	defer RwlockLock.Unlock()
	rwlockAddr := *rwlockHandlePtr
	if rwlockAddr > ThrRwlockDestroyed {
		return rwlockAddr, 0
	}
	if rwlockAddr == ThrRwlockDestroyed {
		logger.Printf("%-132s %s failed trying to lock destroyed rwlock.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint(caller),
		)

		return 0, EINVAL
	}
	if err := InitStaticRwlock(rwlockHandlePtr); err != 0 {
		return 0, err
	}

	return *rwlockHandlePtr, 0
}

func InitStaticRwlock(rwlockHandlePtr *uintptr) uintptr {
	rwlockAddr := GlobalGoAllocator.Malloc(PthreadRwlockSize)
	if rwlockAddr == 0 {
		return ENOMEM
	}

	// Initialize to defaults.
	rwlock := (*PthreadRwlock)(unsafe.Pointer(rwlockAddr))
	rwlock.Name = ""

	// Copy the pointer back to rwlockHandlePtr.
	*rwlockHandlePtr = rwlockAddr

	logger.Printf("%-132s %s created rwlock at %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("InitStaticRwlock"),
		color.Yellow.Sprintf("0x%X", rwlockAddr),
	)
	return 0
}

func Pthread_rwlock_init(rwlockHandlePtr, attrHandlePtr *uintptr) uintptr {
	return libScePosix_pthread_rwlock_init(rwlockHandlePtr, attrHandlePtr)
}

func libScePosix_pthread_rwlock_init(rwlockHandlePtr, attrHandlePtr *uintptr) uintptr {
	rwlockAddr := GlobalGoAllocator.Malloc(PthreadRwlockSize)
	if rwlockAddr == 0 {
		return ENOMEM
	}

	// Initialize to defaults.
	rwlock := (*PthreadRwlock)(unsafe.Pointer(rwlockAddr))
	rwlock.Name = ""

	// Copy the pointer back to rwlockHandlePtr.
	*rwlockHandlePtr = rwlockAddr

	logger.Printf("%-132s %s created rwlock at %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("pthread_rwlock_init"),
		color.Yellow.Sprintf("0x%X", rwlockAddr),
	)
	return 0
}
