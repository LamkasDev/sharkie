//go:build windows

package sys_struct

import "github.com/LamkasDev/sharkie/cmd/lib_structs/kernel"

// SIGNAL_CONTEXT contains processor state, used for exception handling.
// https://learn.microsoft.com/en-us/windows/win32/api/winnt/ns-winnt-context
type CONTEXT struct {
	P1Home               uint64
	P2Home               uint64
	P3Home               uint64
	P4Home               uint64
	P5Home               uint64
	P6Home               uint64
	ContextFlags         uint32
	MxCsr                uint32
	SegCs                uint16
	SegDs                uint16
	SegEs                uint16
	SegFs                uint16
	SegGs                uint16
	SegSs                uint16
	EFlags               uint32
	Dr0                  uint64
	Dr1                  uint64
	Dr2                  uint64
	Dr3                  uint64
	Dr6                  uint64
	Dr7                  uint64
	Rax                  uint64
	Rcx                  uint64
	Rdx                  uint64
	Rbx                  uint64
	Rsp                  uint64
	Rbp                  uint64
	Rsi                  uint64
	Rdi                  uint64
	R8                   uint64
	R9                   uint64
	R10                  uint64
	R11                  uint64
	R12                  uint64
	R13                  uint64
	R14                  uint64
	R15                  uint64
	Rip                  uint64
	FltSave              [512]byte
	VectorRegister       [26]uint64
	VectorControl        uint64
	DebugControl         uint64
	LastBranchToRip      uint64
	LastBranchFromRip    uint64
	LastExceptionToRip   uint64
	LastExceptionFromRip uint64
}

// EXCEPTION_RECORD defines a single exception.
// https://learn.microsoft.com/en-us/windows/win32/api/winnt/ns-winnt-exception_record
type EXCEPTION_RECORD struct {
	ExceptionCode        uint32
	ExceptionFlags       uint32
	ExceptionRecord      *EXCEPTION_RECORD
	ExceptionAddress     uintptr
	NumberParameters     uint32
	ExceptionInformation [15]uintptr
}

// EXCEPTION_POINTERS contains pointers to the exception and context records.
// https://learn.microsoft.com/en-us/windows/win32/api/winnt/ns-winnt-exception_pointers
type EXCEPTION_POINTERS struct {
	ExceptionRecord *EXCEPTION_RECORD
	ContextRecord   *CONTEXT
}

const (
	EXCEPTION_ACCESS_VIOLATION         = 0xC0000005
	EXCEPTION_DATATYPE_MISALIGNMENT    = 0x80000002
	EXCEPTION_BREAKPOINT               = 0x80000003
	EXCEPTION_SINGLE_STEP              = 0x80000004
	EXCEPTION_IN_PAGE_ERROR            = 0xC0000006
	EXCEPTION_ILLEGAL_INSTRUCTION      = 0xC000001D
	EXCEPTION_PRIV_INSTRUCTION         = 0xC0000096
	EXCEPTION_INT_DIVIDE_BY_ZERO       = 0xC0000094
	EXCEPTION_INT_OVERFLOW             = 0xC0000095
	EXCEPTION_FLT_DENORMAL_OPERAND     = 0xC000008D
	EXCEPTION_FLT_DIVIDE_BY_ZERO       = 0xC000008E
	EXCEPTION_FLT_INEXACT_RESULT       = 0xC000008F
	EXCEPTION_FLT_INVALID_OPERATION    = 0xC0000090
	EXCEPTION_FLT_OVERFLOW             = 0xC0000091
	EXCEPTION_FLT_STACK_CHECK          = 0xC0000092
	EXCEPTION_FLT_UNDERFLOW            = 0xC0000093
	STATUS_FLOAT_MULTIPLE_FAULTS       = 0xC00002B4
	STATUS_FLOAT_MULTIPLE_TRAPS        = 0xC00002B5
	EXCEPTION_STACK_OVERFLOW           = 0xC00000FD
	EXCEPTION_NONCONTINUABLE_EXCEPTION = 0xC0000025
)

// GetFaultAddress returns the faulting data address for access violations, or the exception address otherwise.
func (info *EXCEPTION_POINTERS) GetFaultAddress() uintptr {
	rec := info.ExceptionRecord
	switch rec.ExceptionCode {
	case EXCEPTION_ACCESS_VIOLATION, EXCEPTION_IN_PAGE_ERROR:
		if rec.NumberParameters >= 2 {
			return rec.ExceptionInformation[1]
		}
	}

	return rec.ExceptionAddress
}

// CopyTo fills a guest ucontext from the host exception context.
func (info *EXCEPTION_POINTERS) CopyTo(uctx *kernel.Ucontext) {
	ctx := info.ContextRecord
	uctx.Mcontext.Rdi = ctx.Rdi
	uctx.Mcontext.Rsi = ctx.Rsi
	uctx.Mcontext.Rdx = ctx.Rdx
	uctx.Mcontext.Rcx = ctx.Rcx
	uctx.Mcontext.R8 = ctx.R8
	uctx.Mcontext.R9 = ctx.R9
	uctx.Mcontext.Rax = ctx.Rax
	uctx.Mcontext.Rbx = ctx.Rbx
	uctx.Mcontext.Rbp = ctx.Rbp
	uctx.Mcontext.R10 = ctx.R10
	uctx.Mcontext.R11 = ctx.R11
	uctx.Mcontext.R12 = ctx.R12
	uctx.Mcontext.R13 = ctx.R13
	uctx.Mcontext.R14 = ctx.R14
	uctx.Mcontext.R15 = ctx.R15
	uctx.Mcontext.Rip = ctx.Rip
	uctx.Mcontext.Rsp = ctx.Rsp
	uctx.Mcontext.Rflags = uint64(ctx.EFlags)
	uctx.Mcontext.Addr = uint64(info.GetFaultAddress())
}

// CopyFrom writes guest ucontext registers back into the host exception context.
func (info *EXCEPTION_POINTERS) CopyFrom(uctx *kernel.Ucontext) {
	ctx := info.ContextRecord
	ctx.Rdi = uctx.Mcontext.Rdi
	ctx.Rsi = uctx.Mcontext.Rsi
	ctx.Rdx = uctx.Mcontext.Rdx
	ctx.Rcx = uctx.Mcontext.Rcx
	ctx.R8 = uctx.Mcontext.R8
	ctx.R9 = uctx.Mcontext.R9
	ctx.Rax = uctx.Mcontext.Rax
	ctx.Rbx = uctx.Mcontext.Rbx
	ctx.Rbp = uctx.Mcontext.Rbp
	ctx.R10 = uctx.Mcontext.R10
	ctx.R11 = uctx.Mcontext.R11
	ctx.R12 = uctx.Mcontext.R12
	ctx.R13 = uctx.Mcontext.R13
	ctx.R14 = uctx.Mcontext.R14
	ctx.R15 = uctx.Mcontext.R15
	ctx.Rip = uctx.Mcontext.Rip
	ctx.Rsp = uctx.Mcontext.Rsp
	ctx.EFlags = uint32(uctx.Mcontext.Rflags)
}
