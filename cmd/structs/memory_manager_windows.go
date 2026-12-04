//go:build windows

package structs

/*
#include <windows.h>
#include <stdint.h>

#define HASH_MAP_CAPACITY 524288
#define EMPTY_SLOT 0
#define TOMBSTONE_SLOT 1

typedef struct {
    uintptr_t addr;
    int prot_state; // 0 = PAGE_NOACCESS, 1 = PAGE_READONLY, 2 = PAGE_READWRITE
} TrackedPage;

static TrackedPage tracked_pages[HASH_MAP_CAPACITY];
static int num_tracked_pages = 0;

// Mirrors the Linux SIGSEGV handler; a fault owns the single request slot
// (request_lock) until its page protection is restored, and hands the request
// to the Go sync worker through sync_lock + the two condition variables.
static CRITICAL_SECTION request_lock;
static CRITICAL_SECTION sync_lock;
static CONDITION_VARIABLE sync_cond;
static CONDITION_VARIABLE worker_cond;
static volatile uintptr_t pending_sync_addr = 0;
static int pending_sync_is_write = 0;
static int sync_done = 0;

// Faults waiting on the Go sync worker; the cooperative GC must not stop the
// world while one is in flight (see asm.TrackedFaultsInFlight).
static volatile LONG faults_in_flight = 0;

static inline int hash_addr(uintptr_t addr) {
    uintptr_t key = addr >> 12;
    key ^= key >> 16;
    key *= 0x85ebca6b;
    key ^= key >> 13;
    key *= 0xc2b2ae35;
    key ^= key >> 16;
    return key & (HASH_MAP_CAPACITY - 1);
}

static int find_tracked_page(uintptr_t aligned_addr) {
    if (aligned_addr == EMPTY_SLOT || aligned_addr == TOMBSTONE_SLOT) {
        return -1;
    }
    int idx = hash_addr(aligned_addr);
    for (int i = 0; i < HASH_MAP_CAPACITY; i++) {
        uintptr_t slot_addr = tracked_pages[idx].addr;
        if (slot_addr == aligned_addr) {
            return idx;
        }
        if (slot_addr == EMPTY_SLOT) {
            return -1;
        }
        idx = (idx + 1) & (HASH_MAP_CAPACITY - 1);
    }
    return -1;
}

// The exception this thread's handler serviced last. Windows runs the
// vectored continue handlers even after a vectored handler resumes execution,
// and Go's last continue handler treats any fault outside Go code as fatal, so
// mm_continue_handler ends the chain for exceptions handled here.
static __thread PEXCEPTION_RECORD mm_handled_record = NULL;

static LONG CALLBACK mm_exception_handler(PEXCEPTION_POINTERS info) {
    PEXCEPTION_RECORD rec = info->ExceptionRecord;
    if (rec->ExceptionCode != EXCEPTION_ACCESS_VIOLATION || rec->NumberParameters < 2) {
        return EXCEPTION_CONTINUE_SEARCH;
    }

    // ExceptionInformation[0]; 0 = read, 1 = write, 8 = DEP (execute).
    ULONG_PTR access = rec->ExceptionInformation[0];
    if (access == 8) {
        return EXCEPTION_CONTINUE_SEARCH;
    }
    uintptr_t fault_addr = (uintptr_t)rec->ExceptionInformation[1];
    uintptr_t aligned_addr = fault_addr & ~(uintptr_t)(4096 - 1);
    if (find_tracked_page(aligned_addr) < 0) {
        return EXCEPTION_CONTINUE_SEARCH;
    }
    int is_write = access == 1;

    InterlockedIncrement(&faults_in_flight);
    EnterCriticalSection(&request_lock);
    EnterCriticalSection(&sync_lock);
    pending_sync_addr = aligned_addr;
    pending_sync_is_write = is_write;
    sync_done = 0;
    WakeConditionVariable(&worker_cond);
    while (!sync_done) {
        SleepConditionVariableCS(&sync_cond, &sync_lock, INFINITE);
    }
    LeaveCriticalSection(&sync_lock);

    // Re-lookup; the Go worker may have untracked this page (CPU invalidate).
    int page_idx = find_tracked_page(aligned_addr);
    DWORD old_prot;
    if (is_write || page_idx < 0) {
        VirtualProtect((void*)aligned_addr, 4096, PAGE_READWRITE, &old_prot);
        if (page_idx >= 0) {
            tracked_pages[page_idx].prot_state = 2;
        }
    } else {
        VirtualProtect((void*)aligned_addr, 4096, PAGE_READONLY, &old_prot);
        tracked_pages[page_idx].prot_state = 1;
    }
    LeaveCriticalSection(&request_lock);
    InterlockedDecrement(&faults_in_flight);
    mm_handled_record = rec;

    return EXCEPTION_CONTINUE_EXECUTION;
}

static LONG CALLBACK mm_continue_handler(PEXCEPTION_POINTERS info) {
    if (mm_handled_record != NULL && mm_handled_record == info->ExceptionRecord) {
        mm_handled_record = NULL;
        return EXCEPTION_CONTINUE_EXECUTION;
    }

    return EXCEPTION_CONTINUE_SEARCH;
}

static int c_faults_in_flight(void) {
    return InterlockedCompareExchange(&faults_in_flight, 0, 0);
}

static int install_mm_exception_handler() {
    // First = 1; registered after the emulator's handler, so this one runs
    // first and passes untracked faults on, like the chained Linux sigaction.
    // First = 1; runs before the Go runtime's continue handlers.
    InitializeCriticalSection(&request_lock);
    InitializeCriticalSection(&sync_lock);
    InitializeConditionVariable(&sync_cond);
    InitializeConditionVariable(&worker_cond);
    if (AddVectoredContinueHandler(1, mm_continue_handler) == NULL) {
        return 0;
    }

    return AddVectoredExceptionHandler(1, mm_exception_handler) != NULL;
}

static void c_track_page(uintptr_t addr, int prot_state) {
    int idx = hash_addr(addr);
    int first_tombstone = -1;
    for (int i = 0; i < HASH_MAP_CAPACITY; i++) {
        uintptr_t slot_addr = tracked_pages[idx].addr;
        if (slot_addr == addr) {
            tracked_pages[idx].prot_state = prot_state;
            return;
        }
        if (slot_addr == TOMBSTONE_SLOT && first_tombstone == -1) {
            first_tombstone = idx;
        }
        if (slot_addr == EMPTY_SLOT) {
            int insert_idx = (first_tombstone != -1) ? first_tombstone : idx;
            tracked_pages[insert_idx].addr = addr;
            tracked_pages[insert_idx].prot_state = prot_state;
            num_tracked_pages++;
            return;
        }
        idx = (idx + 1) & (HASH_MAP_CAPACITY - 1);
    }
}

static void c_set_prot_state(uintptr_t addr, int prot_state) {
    int idx = hash_addr(addr);
    for (int i = 0; i < HASH_MAP_CAPACITY; i++) {
        uintptr_t slot_addr = tracked_pages[idx].addr;
        if (slot_addr == addr) {
            tracked_pages[idx].prot_state = prot_state;
            return;
        }
        if (slot_addr == EMPTY_SLOT) {
            return;
        }
        idx = (idx + 1) & (HASH_MAP_CAPACITY - 1);
    }
}

static void c_set_prot_state_range(uintptr_t addr, uintptr_t page_size, uintptr_t count, int prot_state) {
    for (uintptr_t i = 0; i < count; i++) {
        c_set_prot_state(addr + i * page_size, prot_state);
    }
}

static void c_untrack_page(uintptr_t addr) {
    int idx = hash_addr(addr);
    for (int i = 0; i < HASH_MAP_CAPACITY; i++) {
        uintptr_t slot_addr = tracked_pages[idx].addr;
        if (slot_addr == addr) {
            tracked_pages[idx].addr = TOMBSTONE_SLOT;
            num_tracked_pages--;
            return;
        }
        if (slot_addr == EMPTY_SLOT) {
            return;
        }
        idx = (idx + 1) & (HASH_MAP_CAPACITY - 1);
    }
}

static uintptr_t c_wait_for_sync_request(int* is_write_out) {
    EnterCriticalSection(&sync_lock);
    while (pending_sync_addr == 0) {
        SleepConditionVariableCS(&worker_cond, &sync_lock, INFINITE);
    }
    uintptr_t addr = pending_sync_addr;
    if (is_write_out) {
        *is_write_out = pending_sync_is_write;
    }
    LeaveCriticalSection(&sync_lock);
    return addr;
}

static void c_complete_sync_request() {
    EnterCriticalSection(&sync_lock);
    pending_sync_addr = 0;
    sync_done = 1;
    WakeConditionVariable(&sync_cond);
    LeaveCriticalSection(&sync_lock);
}

// Applies protection across [addr, addr+size), splitting at allocation
// boundaries; unlike mprotect, VirtualProtect fails on ranges spanning
// multiple VirtualAlloc/MapViewOfFile regions.
static DWORD c_host_protect(uintptr_t addr, uintptr_t size, DWORD prot) {
    uintptr_t end = addr + size;
    while (addr < end) {
        MEMORY_BASIC_INFORMATION mbi;
        if (VirtualQuery((void*)addr, &mbi, sizeof(mbi)) == 0) {
            return GetLastError();
        }
        uintptr_t region_end = (uintptr_t)mbi.BaseAddress + mbi.RegionSize;
        uintptr_t chunk_end = region_end < end ? region_end : end;
        DWORD old_prot;
        if (!VirtualProtect((void*)addr, chunk_end - addr, prot, &old_prot)) {
            return GetLastError();
        }
        addr = chunk_end;
    }
    return 0;
}
*/
import "C"

import (
	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"golang.org/x/sys/windows"
)

func SetupMemoryManagerSignalHandler() {
	if C.install_mm_exception_handler() == 0 {
		panic("failed to add memory manager vectored exception handler")
	}
	asm.TrackedFaultsInFlight = func() bool {
		return C.c_faults_in_flight() != 0
	}
}

func cTrackPage(addr uintptr, protState int) {
	C.c_track_page(C.uintptr_t(addr), C.int(protState))
}

func cSetProtStateRange(addr, count uintptr, protState int) {
	C.c_set_prot_state_range(C.uintptr_t(addr), C.uintptr_t(posix.SystemPageSize), C.uintptr_t(count), C.int(protState))
}

func cUntrackPage(addr uintptr) {
	C.c_untrack_page(C.uintptr_t(addr))
}

// hostProtect changes host page protection using posix PROT_* flags.
func hostProtect(addr, size uintptr, prot int) error {
	var winProt C.DWORD
	switch {
	case prot&posix.PROT_WRITE != 0:
		winProt = windows.PAGE_READWRITE
	case prot&posix.PROT_READ != 0:
		winProt = windows.PAGE_READONLY
	default:
		winProt = windows.PAGE_NOACCESS
	}
	if errno := C.c_host_protect(C.uintptr_t(addr), C.uintptr_t(size), winProt); errno != 0 {
		return windows.Errno(errno)
	}

	return nil
}

// SyncRequest is delivered by the access violation handler to the memory sync worker.
type SyncRequest struct {
	Addr    uintptr
	IsWrite bool
}

func WaitForSyncRequest() SyncRequest {
	var isWrite C.int
	addr := uintptr(C.c_wait_for_sync_request(&isWrite))
	return SyncRequest{Addr: addr, IsWrite: isWrite != 0}
}

func CompleteSyncRequest() {
	C.c_complete_sync_request()
}
