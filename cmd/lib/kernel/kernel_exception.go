package kernel

import (
	"runtime"
	"time"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/kernel"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x00000000000211D0
// __int64 __fastcall sceKernelInstallExceptionHandler(unsigned int a1, __int64 a2)
func libKernel_sceKernelInstallExceptionHandler(signum int, handler uintptr) uintptr {
	kernel.ExceptionHandlerLock.Lock()
	kernel.ExceptionHandlers[signum] = handler
	kernel.ExceptionHandlerLock.Unlock()

	logger.Printf("%-132s %s added exception handler for signal %s (handler=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelInstallExceptionHandler"),
		color.Green.Sprint(signum),
		color.Yellow.Sprintf("0x%X", handler),
	)
	return 0
}

// 0x00000000000212F0
// __int64 __fastcall sceKernelRemoveExceptionHandler(unsigned int a1)
func libKernel_sceKernelRemoveExceptionHandler(signum int) uintptr {
	kernel.ExceptionHandlerLock.Lock()
	delete(kernel.ExceptionHandlers, signum)
	kernel.ExceptionHandlerLock.Unlock()

	logger.Printf("%-132s %s removed exception handler for signal %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelRemoveExceptionHandler"),
		color.Green.Sprint(signum),
	)
	return 0
}

// 0x0000000000021430
// __int64 __fastcall sceKernelRaiseException(__int64, int)
func libKernel_sceKernelRaiseException(threadPtr uintptr, signum int) uintptr {
	thread := emu.GetThreadForPtr(threadPtr)
	if thread == nil {
		logger.Printf("%-132s %s failed due to invalid thread %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceKernelRaiseException"),
			color.Yellow.Sprintf("0x%X", threadPtr),
		)
		return 0x80020003
	}
	currentThread := emu.GetCurrentThread()
	if thread.Id == currentThread.Id {
		return 0x80020003
	}

	go func() {
		// A previous GC cycle can acknowledge resumption just before its
		// handler returns. Never run two helpers over the same guest stack.
		thread.ExceptionLock.Lock()
		defer thread.ExceptionLock.Unlock()

		// Ensure thread is suspended in Go code.
		thread.Lock.Lock()
		thread.SuspendedByGC = true
		thread.Lock.Unlock()
		defer func() {
			thread.Lock.Lock()
			thread.SuspendedByGC = false
			thread.SuspendCond.Broadcast()
			thread.Lock.Unlock()
		}()
		pending := time.AfterFunc(2*time.Second, func() {
			if logger.LogExceptions {
				logger.Printf(
					"[exception] signal %s waiting for %s (pthread=%s) to park; inGuest=%t.\n",
					color.Green.Sprint(signum), color.Blue.Sprint(thread.Name),
					color.Yellow.Sprintf("0x%X", threadPtr), thread.InGuest.Load(),
				)
			}
		})
		var threadContext *asm.ThreadContext
		for {
			threadContext = asm.GetThreadContext(uintptr(unsafe.Pointer(thread)))
			if threadContext != nil && !thread.InGuest.Load() {
				break
			}
			runtime.Gosched()
		}
		pending.Stop()

		// Populate context.
		uctx := &kernel.Ucontext{}
		stackPtr := thread.Stack.CurrentPointer
		if threadContext.GlobalStubContext != 0 {
			// Keep both the saved register frame and the guest's live frames
			// intact, including the red zone beneath the parked context.
			stackPtr = threadContext.GlobalStubContext - 128
			stubCtx := (*asm.RegContext)(unsafe.Pointer(threadContext.GlobalStubContext))
			uctx.Mcontext.Rax = uint64(stubCtx.AX)
			uctx.Mcontext.Rcx = uint64(stubCtx.CX)
			uctx.Mcontext.Rdx = uint64(stubCtx.DX)
			uctx.Mcontext.Rbx = uint64(stubCtx.BX)
			uctx.Mcontext.Rbp = uint64(stubCtx.BP)
			uctx.Mcontext.Rsi = uint64(stubCtx.SI)
			uctx.Mcontext.Rdi = uint64(stubCtx.DI)
			uctx.Mcontext.R8 = uint64(stubCtx.R8)
			uctx.Mcontext.R9 = uint64(stubCtx.R9)
			uctx.Mcontext.R10 = uint64(stubCtx.R10)
			uctx.Mcontext.R11 = uint64(stubCtx.R11)
			uctx.Mcontext.R12 = uint64(stubCtx.R12)
			uctx.Mcontext.R13 = uint64(stubCtx.R13)
			uctx.Mcontext.R14 = uint64(stubCtx.R14)
			uctx.Mcontext.R15 = uint64(stubCtx.R15)
			uctx.Mcontext.Rip = *(*uint64)(unsafe.Pointer(threadContext.GlobalStubContext + asm.RegContextSize))
			uctx.Mcontext.Rsp = uint64(threadContext.GlobalStubContext + asm.RegContextSize + 8)
		} else {
			// Thread might not have executed any stubs yet. Provide initial stack pointer.
			uctx.Mcontext.Rsp = uint64(thread.Stack.CurrentPointer)
			uctx.Mcontext.Rip = 0
		}
		uctx.Mcontext.Len = uint64(unsafe.Sizeof(uctx.Mcontext))

		// Dispatch exception handler.
		if handlerAddr, ok := kernel.GetExceptionHandler(signum); ok {
			if logger.LogExceptions {
				logger.Printf(
					"[exception] dispatch signal %s to %s (pthread=%s, rip=%s, rsp=%s, handlerStack=%s).\n",
					color.Green.Sprint(signum), color.Blue.Sprint(thread.Name),
					color.Yellow.Sprintf("0x%X", threadPtr),
					color.Yellow.Sprintf("0x%X", uctx.Mcontext.Rip),
					color.Yellow.Sprintf("0x%X", uctx.Mcontext.Rsp),
					color.Yellow.Sprintf("0x%X", stackPtr&^15),
				)
			}
			pending = time.AfterFunc(2*time.Second, func() {
				if logger.LogExceptions {
					logger.Printf(
						"[exception] signal %s handler for %s (pthread=%s) has not returned.\n",
						color.Green.Sprint(signum), color.Blue.Sprint(thread.Name),
						color.Yellow.Sprintf("0x%X", threadPtr),
					)
				}
			})
			thread.CallException(handlerAddr, stackPtr, uintptr(signum), uintptr(unsafe.Pointer(uctx)))
			runtime.KeepAlive(uctx)
			pending.Stop()
			if logger.LogExceptions {
				logger.Printf(
					"[exception] signal %s handler returned for %s (pthread=%s).\n",
					color.Green.Sprint(signum), color.Blue.Sprint(thread.Name),
					color.Yellow.Sprintf("0x%X", threadPtr),
				)
			}
		}
	}()

	logger.Printf("%-132s %s raised signal %s for %s (pthread=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelRaiseException"),
		color.Green.Sprint(signum), color.Blue.Sprint(thread.Name),
		color.Yellow.Sprintf("0x%X", threadPtr),
	)
	return 0
}

// 0x0000000000022D40
// __int64 __fastcall sceKernelDebugRaiseException(__int64, __int64)
func libKernel_sceKernelDebugRaiseException(err, argsPtr uintptr) uintptr {
	logger.Printf("%-132s %s called with %s, exiting...\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelDebugRaiseException"),
		color.Red.Sprintf("0x%X", err),
	)
	logger.CleanupAndExit()

	return 0
}

// 0x0000000000022D60
// __int64 __fastcall sceKernelDebugRaiseExceptionOnReleaseMode(int, __int64)
func libKernel_sceKernelDebugRaiseExceptionOnReleaseMode(err, argsPtr uintptr) uintptr {
	logger.Printf("%-132s %s called with %s, exiting...\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceKernelDebugRaiseExceptionOnReleaseMode"),
		color.Red.Sprintf("0x%X", err),
	)
	logger.CleanupAndExit()

	return 0
}
