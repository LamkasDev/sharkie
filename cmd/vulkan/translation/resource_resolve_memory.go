package translation

import (
	"math"
	"unsafe"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	spirvGcn "github.com/LamkasDev/sharkie/cmd/spirv/gcn"
)

// ResolvedMemoryAccess is an SMRD instruction with the address it loads from.
type ResolvedMemoryAccess struct {
	Instruction *gcnSpec.Instruction
	BaseAddress uintptr
}

// applyAndResolveSMRD performs a scalar memory load into registers when its
// address lies in direct memory, and returns the base address it loads from.
func (t *GpuTranslator) applyAndResolveSMRD(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) ResolvedMemoryAccess {
	details := instr.Details.(*gcnSpec.SmrdDetails)
	if details.Dst >= uint32(len(registers)) {
		return ResolvedMemoryAccess{Instruction: instr}
	}

	// Buffer loads take the base from a V#, plain loads from an address
	// pair; both keep the low 40 bits.
	base := details.Base * 2
	address := (uintptr(registers[base]) | uintptr(registers[base+1])<<32) & 0xFFFFFFFFFF
	access := ResolvedMemoryAccess{Instruction: instr, BaseAddress: address}
	translated := t.TranslateToHostAddress(address)
	if translated == 0 {
		return access
	}
	offset := smrdOffset(instr, details, registers)
	dwords := unsafe.Slice((*uint32)(unsafe.Pointer(translated+offset)), spirvGcn.SmrdLoadDwordCount(details.Op))
	copy(registers[details.Dst:], dwords)
	t.applyConstRamShadow(translated+offset, registers[details.Dst:details.Dst+uint32(len(dwords))])

	if t.IsDebugDumpEnabled() {
		values := make([]float32, len(dwords))
		for i, word := range dwords {
			values[i] = math.Float32frombits(word)
		}
		t.LogDebug("  Scalar load: Addr=0x%X+0x%X, Dest=s%d, Words=%08X, Floats=%v", address, offset, details.Dst, dwords, values)
	}

	return access
}

// smrdOffset returns an SMRD instruction's byte offset from its literal,
// immediate or offset register.
func smrdOffset(instr *gcnSpec.Instruction, details *gcnSpec.SmrdDetails, registers *gcnSpec.GcnRegisters) uintptr {
	switch {
	case instr.HasLiteral:
		// Extended SMRD literals use dword offsets, like IMM offsets.
		return uintptr(instr.Literal * 4)
	case details.ImmOff:
		return uintptr(details.Offset * 4)
	case details.Offset < uint32(len(registers)):
		return uintptr(registers[details.Offset])
	default:
		return 0
	}
}
