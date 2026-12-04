package translation

import (
	"math"
	"unsafe"

	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	spirvGcn "github.com/LamkasDev/sharkie/cmd/spirv/gcn"
)

// ResolvedMemoryAccess is an SMRD instruction with the address it loads from.
type ResolvedMemoryAccess struct {
	Instruction *gcnSpec.Instruction
	BaseAddress uintptr
}

// applyAndResolveSMRD performs a scalar memory load into registers when its
// address lies in direct memory, overlaid with the const RAM dumps in
// shadow and returns the base address it loads from.
func (t *GpuTranslator) applyAndResolveSMRD(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters, shadow *gpu.DwordBlocks) ResolvedMemoryAccess {
	details := instr.Details.(*gcnSpec.SmrdDetails)
	if details.Dst >= uint32(len(registers)) {
		return ResolvedMemoryAccess{Instruction: instr}
	}

	// Buffer loads take the base from a V#, plain loads from an address
	// pair; both keep the low 40 bits.
	base := details.Base * 2
	address := (uintptr(registers[base]) | uintptr(registers[base+1])<<32) & 0xFFFFFFFFFF
	access := ResolvedMemoryAccess{Instruction: instr, BaseAddress: address}
	count := spirvGcn.SmrdLoadDwordCount(details.Op)
	offset := smrdOffset(instr, details, registers) &^ 3
	dst := registers[details.Dst:min(details.Dst+count, uint32(len(registers)))]

	// Buffer loads past the V#'s records read zero, as on hardware.
	if details.Op >= gcnSpec.SmrdOpBufferLoadDword && smrdBufferOutOfRange(registers[base+1], registers[base+2], offset) {
		clear(dst)

		return access
	}

	// Only simulate loads that lie wholly in direct memory; the offset may
	// come from registers this resolver cannot know.
	if !t.isDirectRange(address, address+offset+uintptr(count)*4-1) {
		return access
	}
	dwords := unsafe.Slice((*uint32)(unsafe.Pointer(address+offset)), len(dst))
	copy(dst, dwords)
	applyConstRamShadow(shadow, address+offset, dst)

	if t.IsDebugDumpEnabled() {
		values := make([]float32, len(dwords))
		for i, word := range dwords {
			values[i] = math.Float32frombits(word)
		}
		t.LogDebug("  Scalar load: Addr=0x%X+0x%X, Dest=s%d, Words=%08X, Floats=%v", address, offset, details.Dst, dwords, values)
	}

	return access
}

// smrdBufferOutOfRange reports whether an S_BUFFER_LOAD byte offset lies past
// its V#'s records: num_records bytes without a stride, else that many strides.
func smrdBufferOutOfRange(dw1, numRecords uint32, offset uintptr) bool {
	stride := (dw1 >> 16) & 0x3FFF
	limit := uint64(numRecords)
	if stride != 0 {
		limit *= uint64(stride)
	}

	return uint64(offset) >= limit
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
