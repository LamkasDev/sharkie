//go:build linux

package emu

import (
	"fmt"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/asm"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/kernel"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/patcher"
	"github.com/LamkasDev/sharkie/cmd/sys_struct"
	"github.com/gookit/color"
)

/*
	#include <signal.h>
	#include <ucontext.h>
	#include <string.h>
	#include <stdlib.h>
	#include <stddef.h>
	#include <stdint.h>
	#include <errno.h>

	_Static_assert(offsetof(ucontext_t, uc_mcontext.gregs) + 15 * sizeof(greg_t) == 160,
		"update the amd64 signal trampoline's interrupted RSP offset");

	static struct sigaction previous_signal_handlers[NSIG];

	static void forward_host_signal(int sig, siginfo_t *info, void *ctx) {
		int saved_errno = errno;
		const struct sigaction *previous = &previous_signal_handlers[sig];
		if (previous->sa_handler == SIG_DFL) {
			sigaction(sig, previous, NULL);
			raise(sig);
		} else if (previous->sa_handler != SIG_IGN) {
			if (previous->sa_flags & SA_SIGINFO) {
				previous->sa_sigaction(sig, info, ctx);
			} else {
				previous->sa_handler(sig);
			}
		}
		errno = saved_errno;
	}

	static uintptr_t host_signal_handler_address() {
		return (uintptr_t)forward_host_signal;
	}

	static int setup_signal_stack() {
		stack_t ss;
		ss.ss_sp = malloc(SIGSTKSZ);
		if (ss.ss_sp == NULL) {
			return -1;
		}
		ss.ss_size = SIGSTKSZ;
		ss.ss_flags = 0;
		if (sigaltstack(&ss, NULL) == -1) {
			free(ss.ss_sp);
			return -1;
		}

		return 0;
	}

	static int add_signal_handlers(void* handler_address) {
		struct sigaction sa;
		memset(&sa, 0, sizeof(sa));

		sa.sa_sigaction = (void (*)(int sig, siginfo_t* info, void* ctx))handler_address;
		sa.sa_flags = SA_SIGINFO | SA_ONSTACK | SA_NODEFER;
		sigemptyset(&sa.sa_mask);

		const int signals[] = {SIGSEGV, SIGBUS, SIGILL, SIGTRAP, SIGFPE, SIGABRT, SIGSYS};
		for (int i = 0; i < sizeof(signals) / sizeof(signals[0]); ++i) {
			int sig = signals[i];
			if (sigaction(sig, &sa, &previous_signal_handlers[sig]) != 0) return -(i + 1);
		}

		return 0;
	}
*/
import "C"

// ExceptionHandlerGo is the actual exception handler written in Go.
// It's called directly by the assembly trampoline on the restored Go stack.
// We take a uintptr to avoid any potential pointer checks by the runtime during the call.
func ExceptionHandlerGo() uintptr {
	thread := GetCurrentThread()
	threadContext := asm.GetCurrentThreadContext()

	signalContext := (*sys_struct.SIGNAL_CONTEXT)(unsafe.Pointer(threadContext.GlobalExceptionInfo))
	code := signalContext.GetCode()
	rip := signalContext.GetRegister(sys_struct.REG_RIP)

	// Pass control to guest exception handlers.
	orbisSignum := PlatformToOrbisSignal(int(code))
	if handlerAddr, ok := kernel.GetExceptionHandler(orbisSignum); ok {
		if logger.LogExceptions {
			logger.Printf(
				"[%s] Jumping to guest exception handler for signal %s at %s (%s)...\n",
				color.Green.Sprint(thread.Name),
				color.Green.Sprint(orbisSignum),
				color.Yellow.Sprintf("0x%X", handlerAddr),
				GlobalModuleManager.GetCallSiteTextShort(),
			)
		}
		uctx := &kernel.Ucontext{}
		signalContext.CopyTo(uctx)
		thread.CallAndWaitFromStub(handlerAddr, uintptr(orbisSignum), uintptr(unsafe.Pointer(uctx)))
		signalContext.CopyFrom(uctx)

		return sys_struct.EXCEPTION_CONTINUE_EXECUTION
	}

	switch code {
	case sys_struct.SIGNAL_SIGSEGV, sys_struct.SIGNAL_SIGBUS:
		if patcher.GlobalPatcherRuntime.IsTcbAccess(uint64(rip)) {
			if patcher.EmulateTcbAccess(signalContext, uint64(rip)) {
				return sys_struct.EXCEPTION_CONTINUE_EXECUTION
			}
		}

		result := fmt.Sprintf(
			"[%s] Trapped %s at %s (%s)...\nAttempted to access address: %s\n",
			color.Green.Sprint(thread.Name),
			color.Red.Sprint("EXCEPTION_ACCESS_VIOLATION"),
			color.Yellow.Sprintf("0x%X", rip),
			GlobalModuleManager.GetCallSiteTextShort(),
			color.Yellow.Sprintf("0x%X", signalContext.GetFaultAddress()),
		)
		result += SprintException(signalContext)
		logger.Print(result)
		logger.CleanupAndExit()
		break
	case sys_struct.SIGNAL_SIGTRAP:
		result := fmt.Sprintf(
			"[%s] Trapped %s at %s (%s)...\n",
			color.Green.Sprint(thread.Name),
			color.Red.Sprint("EXCEPTION_SINGLE_STEP"),
			color.Yellow.Sprintf("0x%X", rip),
			GlobalModuleManager.GetCallSiteTextShort(),
		)
		result += SprintException(signalContext)
		logger.Print(result)
		// TODO: clear debug register?

		return sys_struct.EXCEPTION_CONTINUE_EXECUTION
	default:
		result := fmt.Sprintf(
			"[%s] Trapped exception %s at %s (%s)...\n",
			color.Green.Sprint(thread.Name),
			color.Red.Sprintf("%s (0x%X)", signalContext.GetName(), signalContext.GetCode()),
			color.Yellow.Sprintf("0x%X", rip),
			GlobalModuleManager.GetCallSiteTextShort(),
		)
		result += SprintException(signalContext)
		logger.Print(result)
		logger.CleanupAndExit()
		break
	}

	return sys_struct.EXCEPTION_CONTINUE_SEARCH
}

func SprintException(ctx *sys_struct.SIGNAL_CONTEXT) (result string) {
	result += sys_struct.SprintContext(ctx)
	threadContext := asm.GetCurrentThreadContext()
	result += sys_struct.SprintRegister("TCB", uint64(uintptr(unsafe.Pointer(threadContext))))
	result += SprintExceptionStackTrace(ctx)

	return result
}

// SetupSignalHandler registers the assembly trampoline for specified signals.
func SetupSignalHandler() {
	if C.setup_signal_stack() != 0 {
		panic("failed to setup signal stack")
	}
	asm.HostExceptionHandlerAddr = uintptr(C.host_signal_handler_address())
	ret := C.add_signal_handlers(unsafe.Pointer(asm.ExceptionHandlerAddr))
	if ret != 0 {
		panic(fmt.Sprintf("failed to add signal handlers: %v", ret))
	}

	logger.Printf("Signal Handlers registered.\n")
}
