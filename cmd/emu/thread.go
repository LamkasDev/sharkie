package emu

import (
	"context"
	"fmt"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/elf"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/tcb"
	"github.com/LamkasDev/sharkie/cmd/linker"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/sys_struct"
	"github.com/gookit/color"
)

func init() {
	asm.GuestEnterCallback = func() {
		ctx := asm.GetCurrentThreadContext()
		if ctx != nil && !ctx.IsException {
			if t := GetCurrentThread(); t != nil {
				t.enterGuest()
			}
		}
	}
	asm.GuestLeaveCallback = func() {
		ctx := asm.GetCurrentThreadContext()
		if ctx != nil && !ctx.IsException {
			if t := GetCurrentThread(); t != nil {
				t.InGuest.Store(false)
			}
		}
	}
}

var (
	// ThreadRepo maps thread IDs to host threads.
	ThreadRepo = map[uint64]*Thread{}

	// ThreadLock protects ThreadRepo, so multiple threads can look up threads safely.
	ThreadLock sync.RWMutex

	MainThreadId = NextThreadId
	NextThreadId = uint64(1001)
)

type Thread struct {
	Id        uint64
	Name      string
	Stack     *Stack
	Tcb       *Tcb
	KeyValues map[uint32]uintptr
	Lock      sync.RWMutex

	IsMain   bool
	Exited   bool
	ExitCode uintptr
	JoinCond *sync.Cond

	SignalMask   ThreadSignalMask
	AffinityMask ThreadAffinityMask

	OsThreadId uint32

	SuspendedByGC bool
	SuspendCond   *sync.Cond
	InGuest       atomic.Bool
	ExceptionLock sync.Mutex

	CancelEnable  bool
	CancelPending bool

	Errno    uint32
	NetErrno int32
}

func NewThread(name string, stackSize uint64) *Thread {
	thread := &Thread{
		Id:           NextThreadId,
		Stack:        NewStack(stackSize),
		KeyValues:    map[uint32]uintptr{},
		Lock:         sync.RWMutex{},
		CancelEnable: true,
	}
	if thread.Id == MainThreadId {
		thread.IsMain = true
	}
	if name == "" {
		thread.Name = fmt.Sprintf("Thread-%d", thread.Id)
	} else {
		thread.Name = strings.ReplaceAll(name, "\n", "")
	}
	thread.Tcb = NewTcb(thread)
	thread.JoinCond = sync.NewCond(&thread.Lock)
	thread.SuspendCond = sync.NewCond(&thread.Lock)

	return thread
}

func CreateThread(name string, stackSize uint64) *Thread {
	thread := NewThread(name, stackSize)
	logger.Printf(
		"[%s] Stack of %s bytes allocated at %s (top %s).\n",
		color.Green.Sprint(thread.Name),
		color.Yellow.Sprintf("0x%X", stackSize),
		color.Yellow.Sprintf("0x%X", thread.Stack.Address),
		color.Yellow.Sprintf("0x%X", thread.Stack.Top),
	)
	logger.Printf(
		"[%s] TCB allocated at %s (TLS at %s, %s bytes).\n",
		color.Green.Sprint(thread.Name),
		color.Yellow.Sprintf("0x%X", uintptr(unsafe.Pointer(thread.Tcb))),
		color.Yellow.Sprintf("0x%X", uint64(uintptr(unsafe.Pointer(thread.Tcb)))-linker.GlobalLinker.StaticTlsSize),
		color.Gray.Sprint(linker.GlobalLinker.StaticTlsSize),
	)

	ThreadLock.Lock()
	ThreadRepo[thread.Id] = thread
	NextThreadId++
	ThreadLock.Unlock()
	return thread
}

func GetCurrentThread() *Thread {
	threadContext := asm.GetCurrentThreadContext()
	if threadContext == nil {
		return nil
	}
	return (*Thread)(unsafe.Pointer(threadContext.ThreadPtr))
}

func GetThreadForPtr(threadPtr uintptr) *Thread {
	ThreadLock.RLock()
	defer ThreadLock.RUnlock()
	for _, thread := range ThreadRepo {
		if thread.Tcb.Thread.Self == threadPtr {
			return thread
		}
	}

	return nil
}

func (t *Thread) enterGuest() {
	t.Lock.Lock()
	for t.SuspendedByGC {
		t.SuspendCond.Wait()
	}
	// Publish entry while holding the same lock as suspension requests. A
	// request must either see InGuest or prevent this transition altogether.
	t.InGuest.Store(true)
	t.Lock.Unlock()
}

func (t *Thread) Setup() {
	ctx := asm.NewThreadContext(uintptr(unsafe.Pointer(t)), t.Stack.CurrentPointer, true)
	ctx.GuestStackLow = t.Stack.Address
	ctx.GuestStackHigh = t.Stack.Address + uintptr(t.Stack.Size)
	asm.SetThreadContext(ctx)
	sys_struct.SetTlsSlot(asm.PlaystationTlsSlot, uintptr(unsafe.Pointer(t.Tcb)))
}

func (t *Thread) SetupFake() {
	ctx := asm.NewThreadContext(uintptr(unsafe.Pointer(t)), t.Stack.CurrentPointer, false)
	ctx.GuestStackLow = t.Stack.Address
	ctx.GuestStackHigh = t.Stack.Address + uintptr(t.Stack.Size)
	ctx.IsException = true
	asm.SetThreadContext(ctx)
	sys_struct.SetTlsSlot(asm.PlaystationTlsSlot, uintptr(unsafe.Pointer(t.Tcb)))
}

// CallAndWait calls a guest function on a new locked goroutine and returns its result.
// The stack it returns on is guaranteed to be safe even after guest execution.
func (t *Thread) CallAndWait(funcAddr uintptr, arg uintptr) uintptr {
	var ret uintptr
	var wg sync.WaitGroup
	wg.Go(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		t.OsThreadId = GetOsThreadId()
		sys_struct.GrowGoStack(64)

		t.Setup()
		asm.GuestEnter()
		ret = asm.Call(funcAddr, t.Stack.CurrentPointer, arg, 0, 0)
		asm.GuestLeave()
	})
	wg.Wait()

	return ret
}

// CallAndWaitFromStub creates a new goroutine, calls a function at specified address and waits until it finishes.
// The stack it returns on is guaranteed to be safe even after guest execution.
func (t *Thread) CallAndWaitFromStub(funcAddr uintptr, args ...uintptr) uintptr {
	threadContext := asm.GetCurrentThreadContext()
	stackPtr := t.Stack.CurrentPointer
	if threadContext != nil && threadContext.GlobalStubContext != 0 {
		stackPtr = threadContext.GlobalStubContext - 128
	}
	stackPtr &^= 15
	var arg1, arg2, arg3 uintptr
	if len(args) > 0 {
		arg1 = args[0]
	}
	if len(args) > 1 {
		arg2 = args[1]
	}
	if len(args) > 2 {
		arg3 = args[2]
	}

	var ret uintptr
	var wg sync.WaitGroup
	wg.Go(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		oldOsThreadId := t.OsThreadId
		t.OsThreadId = GetOsThreadId()
		defer func() { t.OsThreadId = oldOsThreadId }()

		// The callback temporarily owns execution of this guest thread. Restore
		// the parked caller's context when it returns, including for nested calls.
		threadPtr := uintptr(unsafe.Pointer(t))
		previous := asm.GetThreadContext(threadPtr)
		t.Setup()
		defer func() {
			asm.ThreadContextLock.Lock()
			if previous == nil {
				delete(asm.ThreadContextRepo, threadPtr)
			} else {
				asm.ThreadContextRepo[threadPtr] = previous
			}
			asm.ThreadContextLock.Unlock()
		}()
		asm.GuestEnter()
		ret = asm.Call(funcAddr, stackPtr, arg1, arg2, arg3)
		asm.GuestLeave()
	})
	wg.Wait()

	return ret
}

// CallException creates a new goroutine, calls a function at specified address and waits until it finishes.
// The stack it returns on is guaranteed to be safe even after guest execution.
// It's tailored for exception handling only.
func (t *Thread) CallException(funcAddr, stackPtr uintptr, args ...uintptr) uintptr {
	// The sender supplies a stack below the target's parked register frame.
	// This goroutine's native TLS belongs to an unrelated host thread.
	stackPtr &^= 15
	var arg1, arg2, arg3 uintptr
	if len(args) > 0 {
		arg1 = args[0]
	}
	if len(args) > 1 {
		arg2 = args[1]
	}
	if len(args) > 2 {
		arg3 = args[2]
	}

	var ret uintptr
	var wg sync.WaitGroup
	wg.Go(func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		t.SetupFake()
		asm.GuestEnter()
		ret = asm.Call(funcAddr, stackPtr, arg1, arg2, arg3)
		asm.GuestLeave()
	})
	wg.Wait()

	return ret
}

// Run creates a new goroutine, pushes arguments on stack and calls the program's entry point.
// It is non-blocking (we shouldn't return from there anyway).
func (t *Thread) Run(e *elf.Elf) {
	go pprof.Do(context.Background(), pprof.Labels("name", t.Name), func(ctx context.Context) {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		t.OsThreadId = GetOsThreadId()

		t.Setup()

		// Push program arguments to the stack.
		// int main(int argc, char* argv[])
		strAddr := t.Stack.PushString(fmt.Sprintf("%s\x00", e.Name))
		argsPtr := t.Stack.PushUint32(1)
		t.Stack.PushUint64(uint64(strAddr))
		t.Stack.PushUint64(0)

		// Call the assembly trampoline and jump into game code.
		entry := e.BaseAddress + uintptr(e.EntryAddress)
		logger.Printf(
			"Jumping to %s's entry point %s (relative=%s)...\n",
			color.Blue.Sprintf("%s", e.Name),
			color.Yellow.Sprintf("0x%X", entry),
			color.Yellow.Sprintf("0x%X", e.EntryAddress),
		)
		asm.GuestEnter()
		asm.Run(entry, t.Stack.CurrentPointer, argsPtr, 0)
		asm.GuestLeave()

		// This should not be reached.
		logger.Println("Returned from run - this should not happen.")
	})
}

func (t *Thread) Exit(exitCode uintptr) {
	t.Lock.Lock()
	defer t.Lock.Unlock()
	if t.Exited {
		return
	}

	// Mark thread as done.
	t.Exited = true
	t.ExitCode = exitCode
	t.Tcb.Thread.ReturnValue = exitCode

	// Process cleanup handlers.
	cleanupHandlerPtr := t.Tcb.Thread.CleanupStack
	if cleanupHandlerPtr != 0 {
		limit := 0
		for limit < 20 {
			entry := (*PthreadCleanupEntry)(unsafe.Pointer(cleanupHandlerPtr))
			module := GetModuleAtAddress(entry.Handler)
			if module == nil {
				logger.Printf("Thread %s failed finding cleanup handler at %s...\n",
					color.Blue.Sprint(t.Name),
					color.Yellow.Sprintf("0x%X", entry.Handler),
				)
				continue
			}
			logger.Printf("Thread %s skipped cleanup handler %s/%s with %s argument...\n",
				color.Blue.Sprint(t.Name),
				color.Blue.Sprint(module.Name),
				color.Yellow.Sprintf("0x%X", entry.Handler-module.BaseAddress),
				color.Yellow.Sprintf("0x%X", entry.Arg),
			)
			cleanupHandlerPtr = entry.Next
			limit++
		}
	} else {
		logger.Printf("Thread %s skipping empty cleanup handlers...\n",
			color.Blue.Sprint(t.Name),
		)
	}
	t.Tcb.Thread.CleanupStack = 0

	// Signal waiting threads.
	t.JoinCond.Broadcast()

	logger.Printf(
		"Thread %s exited with code %s.\n",
		color.Blue.Sprint(t.Name),
		color.Yellow.Sprintf("0x%X", t.ExitCode),
	)
}

// SafeReadUint64 safely reads a uint64 value from the stack.
func (t *Thread) SafeReadUint64(address uintptr) (uint64, bool) {
	if t.Stack != nil {
		if address >= t.Stack.Address && address+8 <= t.Stack.Address+uintptr(t.Stack.Size) {
			return *(*uint64)(unsafe.Pointer(address)), true
		}
	}

	return 0, false
}

func (t *Thread) TestCancel() {
	t.Lock.RLock()
	shouldCancel := t.CancelEnable && t.CancelPending
	t.Lock.RUnlock()

	if shouldCancel {
		t.Exit(^uintptr(0))
		runtime.Goexit()
	}
}
