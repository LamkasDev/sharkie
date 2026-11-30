package gcn

import (
	"fmt"
	"strings"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
)

// shaderDecodeContextInstructions is how many decoded instructions precede a
// decode failure in its report; a wrong length there misaligns the stream.
const shaderDecodeContextInstructions = 12

// ShaderDecodeError describes an undecodable shader dword with enough context
// to tell a missing encoding from a misaligned instruction stream.
type ShaderDecodeError struct {
	Stage   GcnShaderStage
	Address uintptr
	Offset  uintptr
	Word    uint32
	Window  []uint32
	Start   uintptr
	Recent  []spec.Instruction
	Err     error
}

// newShaderDecodeError captures the failing dword, the raw words around it and the last decoded instructions.
func newShaderDecodeError(stage GcnShaderStage, offset uintptr, word uint32, instructions []spec.Instruction, read func(uintptr) uint32, err error) *ShaderDecodeError {
	start := offset - min(offset, 16)
	window := make([]uint32, 0, offset-start+4)
	for at := start; at < offset+4; at++ {
		window = append(window, read(at))
	}
	recent := instructions[len(instructions)-min(len(instructions), shaderDecodeContextInstructions):]

	return &ShaderDecodeError{
		Stage:  stage,
		Offset: offset,
		Word:   word,
		Window: window,
		Start:  start,
		Recent: append([]spec.Instruction(nil), recent...),
		Err:    err,
	}
}

// Error formats the failure with the preceding instructions and a raw dword window.
func (e *ShaderDecodeError) Error() string {
	var text strings.Builder
	fmt.Fprintf(&text, "%s shader 0x%X: %v at dword 0x%X (0x%08X)\n", e.Stage, e.Address, e.Err, e.Offset, e.Word)
	text.WriteString("  preceding instructions:\n")
	for i := range e.Recent {
		instr := &e.Recent[i]
		fmt.Fprintf(&text, "    0x%04X: %-8s %08X", instr.DwordOffset, instr.Encoding, instr.Dwords[0])
		if instr.DwordLen > 1 {
			fmt.Fprintf(&text, " %08X", instr.Dwords[1])
		}
		fmt.Fprintf(&text, "  %s\n", instr.String())
	}

	// Raw words; the failing dword is marked.
	text.WriteString("  raw dwords:\n")
	for i, word := range e.Window {
		at := e.Start + uintptr(i)
		marker := " "
		if at == e.Offset {
			marker = ">"
		}
		fmt.Fprintf(&text, "   %s0x%04X: %08X %s\n", marker, at, word, NewEncoding(word))
	}

	return text.String()
}

// Unwrap returns the underlying decode error.
func (e *ShaderDecodeError) Unwrap() error {
	return e.Err
}
