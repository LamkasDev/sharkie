//go:build windows

package emu

import (
	"github.com/LamkasDev/sharkie/cmd/sys_struct"
	"golang.org/x/sys/windows"
)

func GetOsThreadId() uint32 {
	return windows.GetCurrentThreadId()
}

// Tgkill has no Windows equivalent: there are no POSIX signals to deliver to
// a specific thread, and nothing in the emulator currently depends on it.
func Tgkill(tgid int, tid int, sig int) error {
	return windows.ERROR_NOT_SUPPORTED
}

// PlatformToOrbisSignal maps a Windows exception code to the equivalent Orbis (FreeBSD) signal.
func PlatformToOrbisSignal(platformSignum int) int {
	switch uint32(platformSignum) {
	case sys_struct.EXCEPTION_ACCESS_VIOLATION, sys_struct.EXCEPTION_IN_PAGE_ERROR, sys_struct.EXCEPTION_STACK_OVERFLOW:
		return 11 // SIGSEGV
	case sys_struct.EXCEPTION_DATATYPE_MISALIGNMENT:
		return 10 // SIGBUS
	case sys_struct.EXCEPTION_ILLEGAL_INSTRUCTION, sys_struct.EXCEPTION_PRIV_INSTRUCTION:
		return 4 // SIGILL
	case sys_struct.EXCEPTION_BREAKPOINT, sys_struct.EXCEPTION_SINGLE_STEP:
		return 5 // SIGTRAP
	case sys_struct.EXCEPTION_INT_DIVIDE_BY_ZERO, sys_struct.EXCEPTION_INT_OVERFLOW,
		sys_struct.EXCEPTION_FLT_DENORMAL_OPERAND, sys_struct.EXCEPTION_FLT_DIVIDE_BY_ZERO,
		sys_struct.EXCEPTION_FLT_INEXACT_RESULT, sys_struct.EXCEPTION_FLT_INVALID_OPERATION,
		sys_struct.EXCEPTION_FLT_OVERFLOW, sys_struct.EXCEPTION_FLT_STACK_CHECK,
		sys_struct.EXCEPTION_FLT_UNDERFLOW, sys_struct.STATUS_FLOAT_MULTIPLE_FAULTS,
		sys_struct.STATUS_FLOAT_MULTIPLE_TRAPS:
		return 8 // SIGFPE
	default:
		return 0 // No Orbis equivalent.
	}
}

// OrbisToPlatformSignal maps an Orbis signal to a representative Windows exception code.
func OrbisToPlatformSignal(orbisSignum int) int {
	switch orbisSignum {
	case 11:
		return sys_struct.EXCEPTION_ACCESS_VIOLATION
	case 10:
		return sys_struct.EXCEPTION_DATATYPE_MISALIGNMENT
	case 4:
		return sys_struct.EXCEPTION_ILLEGAL_INSTRUCTION
	case 5:
		return sys_struct.EXCEPTION_BREAKPOINT
	case 8:
		return sys_struct.EXCEPTION_INT_DIVIDE_BY_ZERO
	default:
		return orbisSignum
	}
}
