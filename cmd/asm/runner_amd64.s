//go:build amd64

#include "reg_amd64.s"
#include "thread_context_amd64.s"
#include "funcdata.h"

// Run switches to the game's stack and jumps to specified entry point.
// It does not return.
// func Run(entry,   stackPtr, argsPtr, arg2 uintptr)
//          +0(FP)   +8(FP)    +16(FP)  +24(FP)
TEXT ·Run(SB), NOSPLIT, $0-32
    NO_LOCAL_POINTERS

    // We fake call site for stub.
    BYTE $0xEB; BYTE $0x05  // JMP +5 bytes
    CALL ·stubAsm(SB)

    // Setup fake call frame.
    LEAQ ·Run(SB), CX
    ADDQ $7, CX // 2 (JMP) + 5 (CALL)
    PUSHQ CX

    // Save Thread Context Pointer into DX.
    CALL ·GetTLSContext(SB)
    MOVQ AX, DX

    // Save the current Go stack so we can restore it later.
    MOVQ SP, CTX_GO_SP(DX)
    MOVQ BP, CTX_GO_BP(DX)
    MOVQ R14, CTX_SAVED_G(DX)

    // Load arguments.
    MOVQ entry+0(FP), AX    // entry = AX
    MOVQ stackPtr+8(FP), BX // stackPtr = BX
    MOVQ argsPtr+16(FP), DI // argsPtr = DI

    // Switch to the playstation stack.
    BYTE $0x48; BYTE $0x89; BYTE $0xDC  // MOVQ BX, SP

    // Clear our registers, including the callee-saved ones.
    XORQ CX, CX
    XORQ DX, DX
    XORQ SI, SI
    XORQ R8, R8
    XORQ R9, R9
    XORQ R10, R10
    XORQ R11, R11
    XORQ BX, BX
    XORQ BP, BP
    XORQ R12, R12
    XORQ R13, R13
    XORQ R14, R14
    XORQ R15, R15

    // Call entry function.
    CALL AX

    // Clean up fake call frame (not really, just for balance).
    POPQ CX

    RET

// Call switches to the game's stack, calls a function at specified entry point and returns.
// We can't expand the caller's stack afterward or there will be trouble (split-stack overflow).
// func Call(entry,   stackPtr, arg1,    arg2,    arg3 uintptr) uintptr
//          +0(FP)   +8(FP)    +16(FP)  +24(FP)  +32(FP)        +40(FP)
TEXT ·Call(SB), NOSPLIT|NOFRAME, $0-48
    NO_LOCAL_POINTERS

    // We fake call site for stub.
    BYTE $0xEB; BYTE $0x05  // JMP +5 bytes
    CALL ·stubAsm(SB)

    // Setup fake call frame.
    LEAQ ·Call(SB), CX
    ADDQ $7, CX // 2 (JMP) + 5 (CALL)
    PUSHQ CX

    // Save Thread Context Pointer into DX.
    CALL ·GetTLSContext(SB)
    MOVQ AX, DX

    // Save callee-saved registers.
    MOVQ BX, CTX_CALL_SAVED_BX(DX)
    MOVQ R12, CTX_CALL_SAVED_R12(DX)
    MOVQ R13, CTX_CALL_SAVED_R13(DX)
    MOVQ R14, CTX_CALL_SAVED_R14(DX)
    MOVQ R15, CTX_CALL_SAVED_R15(DX)

    // Save the current Go stack so we can restore it later.
    MOVQ SP, CTX_GO_SP(DX)
    MOVQ BP, CTX_GO_BP(DX)
    MOVQ R14, CTX_SAVED_G(DX)

    // Load arguments.
    MOVQ entry+0(FP), AX    // entry = AX
    MOVQ stackPtr+8(FP), BX // stackPtr = BX
    MOVQ arg1+16(FP), DI    // arg1 = DI
    MOVQ arg2+24(FP), SI    // arg2 = SI
    MOVQ arg3+32(FP), DX    // arg3 = DX

    // Switch to the playstation stack.
    BYTE $0x48; BYTE $0x89; BYTE $0xDC  // MOVQ BX, SP

    // Clear registers; the callee-saved ones were saved above and are
    // restored on return.
    XORQ CX, CX
    // DX is arg3!
    XORQ R8, R8
    XORQ R9, R9
    XORQ R10, R10
    XORQ R11, R11
    XORQ BX, BX
    XORQ BP, BP
    XORQ R12, R12
    XORQ R13, R13
    XORQ R14, R14
    XORQ R15, R15

    // Call function.
    CALL AX

    // Save return value to R9
    MOVQ AX, R9

    // Save Thread Context Pointer into DX.
    CALL ·GetTLSContext(SB)
    MOVQ AX, DX

    // Restore Go stack.
    MOVQ CTX_GO_SP(DX), BX
    BYTE $0x48; BYTE $0x89; BYTE $0xDC  // MOVQ BX, SP

    // Clean up fake call frame.
    POPQ R8

    // Save return value
    MOVQ R9, ret+40(FP)

    // Restore callee-saved registers.
    MOVQ CTX_CALL_SAVED_R15(DX), R15
    MOVQ CTX_CALL_SAVED_R14(DX), R14
    MOVQ CTX_CALL_SAVED_R13(DX), R13
    MOVQ CTX_CALL_SAVED_R12(DX), R12
    MOVQ CTX_CALL_SAVED_BX(DX), BX
    MOVQ CTX_GO_BP(DX), BP

    RET
