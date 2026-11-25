package libc

import (
	"encoding/binary"
	"sync"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/elf"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// TODO: review
// Offsets used by libc's _malloc_init to find a title's replacement allocator.
const (
	procParamMinSize          = 0x40
	procParamLibcParamOffset  = 0x38
	libcParamMinSize          = 0x40
	libcParamEntryCountOffset = 0x08
	libcParamReplaceFlag      = 0x0C
	libcParamMallocReplace    = 0x30
	libcParamNewReplace       = 0x38
	mallocReplaceMinSize      = 0x70
	mallocReplaceInitOffset   = 0x10
	newReplaceMinSize         = 0x50
)

// userNewTable holds the title's replacement operator new/delete entry points.
// Each entry receives the same arguments as the C++ operator it replaces.
type userNewTable struct {
	New                uintptr // +0x10
	NewNothrow         uintptr // +0x18
	NewArray           uintptr // +0x20
	NewArrayNothrow    uintptr // +0x28
	Delete             uintptr // +0x30
	DeleteNothrow      uintptr // +0x38
	DeleteArray        uintptr // +0x40
	DeleteArrayNothrow uintptr // +0x48
}

// userMallocTable holds the title's replacement allocator entry points.
type userMallocTable struct {
	Init         uintptr // +0x10
	Malloc       uintptr // +0x20
	Free         uintptr // +0x28
	Calloc       uintptr // +0x30
	Realloc      uintptr // +0x38
	Memalign     uintptr // +0x40
	Reallocalign uintptr // +0x48

	// PosixMemalign is optional; libc falls back to Memalign without it.
	PosixMemalign uintptr // +0x50
}

var (
	userMallocInitOnce sync.Once
	userMalloc         *userMallocTable
	userNew            *userNewTable
)

// findLibcParam returns the title's libc param when it may carry replacement
// tables, or 0 when the title keeps libc's own allocator and operators.
func findLibcParam() uintptr {
	module := processParamModule()
	if module == nil {
		return 0
	}
	procParam := module.BaseAddress + uintptr(module.ProcessParamSection.PVaddr)
	if readGuest64(procParam) < procParamMinSize {
		return 0
	}
	libcParam := uintptr(readGuest64(procParam + procParamLibcParamOffset))
	if libcParam == 0 || readGuest64(libcParam) < libcParamMinSize {
		return 0
	}

	// Entries past the first require a newer libc param with the replace flag set.
	entryCount := *(*uint32)(unsafe.Pointer(libcParam + libcParamEntryCountOffset))
	replaceFlag := *(*uint32)(unsafe.Pointer(libcParam + libcParamReplaceFlag))
	if entryCount < 2 || replaceFlag != 1 {
		return 0
	}

	return libcParam
}

// findUserMallocTable reads the title's replacement allocator from its libc
// param, or returns nil when the title keeps libc's own allocator.
func findUserMallocTable(libcParam uintptr) *userMallocTable {
	table := uintptr(readGuest64(libcParam + libcParamMallocReplace))
	if table == 0 || readGuest64(table) < mallocReplaceMinSize {
		return nil
	}
	entry := func(offset uintptr) uintptr { return uintptr(readGuest64(table + offset)) }
	replace := &userMallocTable{
		Init:         entry(mallocReplaceInitOffset),
		Malloc:       entry(0x20),
		Free:         entry(0x28),
		Calloc:       entry(0x30),
		Realloc:      entry(0x38),
		Memalign:     entry(0x40),
		Reallocalign: entry(0x48),

		PosixMemalign: entry(0x50),
	}

	// libc only installs a complete table.
	if replace.Init == 0 || replace.Malloc == 0 || replace.Free == 0 || replace.Calloc == 0 ||
		replace.Realloc == 0 || replace.Memalign == 0 || replace.Reallocalign == 0 {
		return nil
	}

	return replace
}

// findUserNewTable reads the title's replacement operator new/delete from its
// libc param, or returns nil when the title keeps libc's default operators.
func findUserNewTable(libcParam uintptr) *userNewTable {
	table := uintptr(readGuest64(libcParam + libcParamNewReplace))
	if table == 0 || readGuest64(table) < newReplaceMinSize {
		return nil
	}
	entry := func(offset uintptr) uintptr { return uintptr(readGuest64(table + offset)) }
	replace := &userNewTable{
		New:                entry(0x10),
		NewNothrow:         entry(0x18),
		NewArray:           entry(0x20),
		NewArrayNothrow:    entry(0x28),
		Delete:             entry(0x30),
		DeleteNothrow:      entry(0x38),
		DeleteArray:        entry(0x40),
		DeleteArrayNothrow: entry(0x48),
	}

	// libc only installs a complete table.
	if replace.New == 0 || replace.NewNothrow == 0 || replace.NewArray == 0 ||
		replace.NewArrayNothrow == 0 || replace.Delete == 0 || replace.DeleteNothrow == 0 ||
		replace.DeleteArray == 0 || replace.DeleteArrayNothrow == 0 {
		return nil
	}

	return replace
}

// processParamModule returns the title executable, the module carrying the
// process param; libc initializes before it becomes the current module.
func processParamModule() *elf.Elf {
	manager := emu.GlobalModuleManager
	manager.ModulesLock.RLock()
	defer manager.ModulesLock.RUnlock()
	for _, module := range manager.Modules {
		if module.ProcessParamSection != nil {
			return module
		}
	}

	return nil
}

// readGuest64 reads a 64-bit value from guest memory.
func readGuest64(address uintptr) uint64 {
	return *(*uint64)(unsafe.Pointer(address))
}

// runUserMallocInit installs the title's allocator and operator new/delete, then
// calls its user_malloc_init once, as libc's _malloc_init does.
func runUserMallocInit() {
	userMallocInitOnce.Do(func() {
		libcParam := findLibcParam()
		if libcParam == 0 {
			return
		}

		// libc installs operator new/delete before running user_malloc_init.
		userNew = findUserNewTable(libcParam)
		defer bindUserAllocatorImports()
		replace := findUserMallocTable(libcParam)
		if replace == nil {
			return
		}
		userMalloc = replace
		initFunc := replace.Init
		result := emu.GetCurrentThread().CallAndWaitFromStub(initFunc)
		logger.Printf("%-132s %s called user_malloc_init at %s (result=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("_malloc_init"),
			color.Yellow.Sprintf("0x%X", initFunc),
			color.Yellow.Sprintf("0x%X", result),
		)
	})
}

// callUserMalloc invokes a replacement allocator entry on the calling guest thread.
func callUserMalloc(function uintptr, args ...uintptr) uintptr {
	return emu.GetCurrentThread().CallAndWaitFromStub(function, args...)
}

// bindUserAllocatorImports points every resolved import of libc's allocation
// functions straight at the title's replacements, as calls through real libc
// reach them natively. The HLE stubs stay registered for later bindings, but
// their per-call guest round trip is far too slow for allocation-heavy titles.
func bindUserAllocatorImports() {
	redirects := map[uint64]uintptr{}
	redirect := func(symbol string, target uintptr) {
		stub, ok := asm.Stubs[elf.GetSymbolHashIndex("libc", symbol)]
		if ok && target != 0 {
			redirects[uint64(stub.Address)] = target
		}
	}
	if replace := userMalloc; replace != nil {
		redirect("malloc", replace.Malloc)
		redirect("free", replace.Free)
		redirect("calloc", replace.Calloc)
		redirect("realloc", replace.Realloc)
		redirect("memalign", replace.Memalign)
		redirect("aligned_alloc", replace.Memalign)
		redirect("reallocalign", replace.Reallocalign)
		redirect("posix_memalign", replace.PosixMemalign)
	}
	if replace := userNew; replace != nil {
		redirect("_Znwm", replace.New)
		redirect("_ZnwmRKSt9nothrow_t", replace.NewNothrow)
		redirect("_Znam", replace.NewArray)
		redirect("_ZnamRKSt9nothrow_t", replace.NewArrayNothrow)
		redirect("_ZdlPv", replace.Delete)
		redirect("_ZdlPvm", replace.Delete)
		redirect("_ZdlPvRKSt9nothrow_t", replace.DeleteNothrow)
		redirect("_ZdaPv", replace.DeleteArray)
		redirect("_ZdaPvm", replace.DeleteArray)
		redirect("_ZdaPvRKSt9nothrow_t", replace.DeleteArrayNothrow)
	}
	if len(redirects) == 0 {
		return
	}

	// Rewrite import slots that currently resolve to one of those stubs.
	manager := emu.GlobalModuleManager
	manager.ModulesLock.RLock()
	defer manager.ModulesLock.RUnlock()
	rebound := 0
	for _, module := range manager.Modules {
		for offset := range module.CallerToFunctionName {
			if offset+8 > uintptr(len(module.Memory)) {
				continue
			}
			slot := module.Memory[offset : offset+8]
			if target, ok := redirects[binary.LittleEndian.Uint64(slot)]; ok {
				binary.LittleEndian.PutUint64(slot, uint64(target))
				rebound++
			}
		}
	}
	logger.Printf("%-132s %s bound %s allocator imports to the title's replacements.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("_malloc_init"),
		color.Yellow.Sprintf("%d", rebound),
	)
}
