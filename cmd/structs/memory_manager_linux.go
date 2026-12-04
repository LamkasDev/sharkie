//go:build linux

package structs

/*
#define _GNU_SOURCE
#include <ucontext.h>
#include <signal.h>
#include <string.h>
#include <stdint.h>
#include <sys/mman.h>
#include <stdio.h>
#include <pthread.h>

#define MAX_TRACKED_PAGES 262144
#define HASH_MAP_CAPACITY 524288
#define EMPTY_SLOT 0
#define TOMBSTONE_SLOT 1

typedef struct {
    uintptr_t addr;
    int prot_state; // 0 = PROT_NONE, 1 = PROT_READ, 2 = PROT_READ|PROT_WRITE
} TrackedPage;

static TrackedPage tracked_pages[HASH_MAP_CAPACITY];
static int num_tracked_pages = 0;

// A fault owns the single request slot until its page protection is restored.
// sync_mutex alone cannot provide that ownership: cond_wait releases it while
// the worker runs, allowing a concurrent fault to overwrite the pending request.
static pthread_mutex_t request_mutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_mutex_t sync_mutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t sync_cond = PTHREAD_COND_INITIALIZER;
static pthread_cond_t worker_cond = PTHREAD_COND_INITIALIZER;
static uintptr_t pending_sync_addr = 0;
static int pending_sync_is_write = 0;
static int sync_done = 0;

// Faults waiting on the Go worker. A stop-the-world cannot finish while a
// thread blocks in this handler, so the GC checks this before collecting.
static int faults_in_flight = 0;

static struct sigaction old_segv_sa;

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

static void segv_handler(int sig, siginfo_t* info, void* ctx) {
    uintptr_t fault_addr = (uintptr_t)info->si_addr;
    uintptr_t aligned_addr = fault_addr & ~(4096 - 1);

    int page_idx = find_tracked_page(aligned_addr);
    if (page_idx < 0) {
        if (old_segv_sa.sa_sigaction != NULL) {
            old_segv_sa.sa_sigaction(sig, info, ctx);
        } else if (old_segv_sa.sa_handler != NULL) {
            old_segv_sa.sa_handler(sig);
        }
        return;
    }

    __atomic_add_fetch(&faults_in_flight, 1, __ATOMIC_SEQ_CST);
    int is_write = 0;
    ucontext_t *uctx = (ucontext_t *)ctx;
	if (uctx->uc_mcontext.gregs[REG_ERR] & 2) {
		is_write = 1;
	}

    pthread_mutex_lock(&request_mutex);
    pthread_mutex_lock(&sync_mutex);
    pending_sync_addr = aligned_addr;
    pending_sync_is_write = is_write;
    sync_done = 0;
    pthread_cond_signal(&worker_cond);

    while (!sync_done) {
        pthread_cond_wait(&sync_cond, &sync_mutex);
    }
    pthread_mutex_unlock(&sync_mutex);

    // Re-lookup: the Go worker may have untracked this page (CPU invalidate).
    page_idx = find_tracked_page(aligned_addr);
    if (is_write || page_idx < 0) {
        mprotect((void*)aligned_addr, 4096, PROT_READ | PROT_WRITE);
        if (page_idx >= 0) {
            tracked_pages[page_idx].prot_state = 2;
        }
    } else {
        mprotect((void*)aligned_addr, 4096, PROT_READ);
        tracked_pages[page_idx].prot_state = 1;
    }
    pthread_mutex_unlock(&request_mutex);
    __atomic_sub_fetch(&faults_in_flight, 1, __ATOMIC_SEQ_CST);
}

static int c_faults_in_flight(void) {
    return __atomic_load_n(&faults_in_flight, __ATOMIC_SEQ_CST);
}

static void install_segv_handler() {
    struct sigaction sa;
    memset(&sa, 0, sizeof(sa));
    sa.sa_sigaction = segv_handler;
    sa.sa_flags = SA_SIGINFO | SA_NODEFER | SA_ONSTACK;
    sigemptyset(&sa.sa_mask);
    sigaction(SIGSEGV, &sa, &old_segv_sa);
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
    pthread_mutex_lock(&sync_mutex);
    while (pending_sync_addr == 0) {
        pthread_cond_wait(&worker_cond, &sync_mutex);
    }
    uintptr_t addr = pending_sync_addr;
    if (is_write_out) {
        *is_write_out = pending_sync_is_write;
    }
    pthread_mutex_unlock(&sync_mutex);
    return addr;
}

static void c_complete_sync_request() {
    pthread_mutex_lock(&sync_mutex);
    pending_sync_addr = 0;
    sync_done = 1;
    pthread_cond_signal(&sync_cond);
    pthread_mutex_unlock(&sync_mutex);
}
*/
import "C"

import (
	"syscall"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
)

// SetupMemoryManagerSignalHandler installs the tracked-page fault handler and
// lets the cooperative GC see faults in flight.
func SetupMemoryManagerSignalHandler() {
	C.install_segv_handler()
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
	return syscall.Mprotect(unsafe.Slice((*byte)(unsafe.Pointer(addr)), size), prot)
}

// SyncRequest is delivered by the SIGSEGV handler to the memory sync worker.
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
