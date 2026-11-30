package translation

import (
	"math"
	"math/bits"
	"sync"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
	"go101.org/nstd"
)

// applyScalar simulates the scalar ALU instructions that build resource
// descriptors and addresses, reporting whether instr was one of them.
func applyScalar(shader *gcn.GcnShader, instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) bool {
	switch instr.Encoding {
	case gcnSpec.EncSOP1:
		applySOP1(shader, instr, registers)
	case gcnSpec.EncSOP2:
		applySOP2(instr, registers)
	case gcnSpec.EncSOPC:
		applySOPC(instr, registers)
	case gcnSpec.EncSOPK:
		applySOPK(instr, registers)
	default:
		return false
	}

	return true
}

// applySOP1 simulates the SOP1 moves, GETPC and AND_SAVEEXEC.
func applySOP1(shader *gcn.GcnShader, instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	if details.Dst >= uint32(len(registers)) {
		return
	}
	dst := int(details.Dst - gcnSpec.OpSgpr0)

	switch details.Op {
	case gcnSpec.Sop1OpMovB32:
		registers[dst] = readScalarOperand(details.Src0, instr, registers)
	case gcnSpec.Sop1OpGetpcB64:
		pc := uint64(shader.Address) + uint64(instr.DwordOffset+uintptr(instr.DwordLen))*4
		registers[dst], registers[dst+1] = uint32(pc), uint32(pc>>32)
	case gcnSpec.Sop1OpAndSaveexecB64:
		// Read the source before saving EXEC, since they may overlap.
		src0Lo := readScalarOperand(details.Src0, instr, registers)
		src0Hi := readScalarOperand(details.Src0+1, instr, registers)
		execLo, execHi := registers[gcnSpec.OpExecLo], registers[gcnSpec.OpExecHi]
		registers[dst], registers[dst+1] = execLo, execHi
		resLo, resHi := src0Lo&execLo, src0Hi&execHi
		registers[gcnSpec.OpExecLo], registers[gcnSpec.OpExecHi] = resLo, resHi
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi((resLo | resHi) != 0))
	}
}

// applySOP2 simulates the SOP2 adds, selects, shifts, ANDs and bitfield extracts.
func applySOP2(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	if details.Dst >= uint32(len(registers)) {
		return
	}
	dst := int(details.Dst - gcnSpec.OpSgpr0)
	src0 := readScalarOperand(details.Src0, instr, registers)
	src1 := readScalarOperand(details.Src1, instr, registers)

	switch details.Op {
	case gcnSpec.Sop2OpAddU32, gcnSpec.Sop2OpAddcU32:
		carry := uint32(0)
		if details.Op == gcnSpec.Sop2OpAddcU32 {
			carry = registers[gcnSpec.OpScc] & 1
		}
		registers[dst], registers[gcnSpec.OpScc] = bits.Add32(src0, src1, carry)
	case gcnSpec.Sop2OpCselectB32:
		registers[dst] = src0
		if registers[gcnSpec.OpScc] != 0 {
			registers[dst] = src1
		}
	case gcnSpec.Sop2OpLshlB32:
		res := src0 << (src1 & 31)
		registers[dst] = res
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(res != 0))
	case gcnSpec.Sop2OpAndB32:
		res := src0 & src1
		registers[dst] = res
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(res != 0))
	case gcnSpec.Sop2OpAndB64:
		src0Hi := readScalarOperand(details.Src0+1, instr, registers)
		src1Hi := readScalarOperand(details.Src1+1, instr, registers)
		resLo := src0 & src1
		resHi := src0Hi & src1Hi
		registers[dst] = resLo
		registers[dst+1] = resHi
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi((resLo | resHi) != 0))
	case gcnSpec.Sop2OpBfeU32:
		offset := src1 & 0x7F
		width := (src1 >> 16) & 0x7F
		var res uint32
		if width == 0 {
			res = 0
		} else if width+offset <= 32 {
			// Extract bits [offset : offset+width-1].
			res = (src0 >> offset) & ((1 << width) - 1)
		} else {
			// Shift right by offset.
			res = src0 >> offset
		}
		registers[dst] = res
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(res != 0))
	}
}

// applySOPC simulates SOPC compares into SCC.
func applySOPC(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	src0 := readScalarOperand(details.Src0, instr, registers)
	src1 := readScalarOperand(details.Src1, instr, registers)

	switch details.Op {
	case gcnSpec.SopcOpCmpEqI32, gcnSpec.SopcOpCmpEqU32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(src0 == src1))
	case gcnSpec.SopcOpCmpLgI32, gcnSpec.SopcOpCmpLgU32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(src0 != src1))
	case gcnSpec.SopcOpCmpLtI32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(int32(src0) < int32(src1)))
	case gcnSpec.SopcOpCmpLeI32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(int32(src0) <= int32(src1)))
	case gcnSpec.SopcOpCmpGtI32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(int32(src0) > int32(src1)))
	case gcnSpec.SopcOpCmpGeI32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(int32(src0) >= int32(src1)))
	case gcnSpec.SopcOpCmpLtU32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(src0 < src1))
	case gcnSpec.SopcOpCmpLeU32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(src0 <= src1))
	case gcnSpec.SopcOpCmpGtU32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(src0 > src1))
	case gcnSpec.SopcOpCmpGeU32:
		registers[gcnSpec.OpScc] = uint32(nstd.Btoi(src0 >= src1))
	}
}

// applySOPK simulates the SOPK moves, arithmetic and compares into SCC.
func applySOPK(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) {
	details := instr.Details.(*gcnSpec.ScalarDetails)
	if details.Dst >= uint32(len(registers)) {
		return
	}
	dst := int(details.Dst - gcnSpec.OpSgpr0)
	simm := uint32(int32(int16(instr.Literal)))

	switch details.Op {
	case gcnSpec.SopkOpMovkI32:
		registers[dst] = simm
	case gcnSpec.SopkOpCmovkI32:
		if registers[gcnSpec.OpScc] != 0 {
			registers[dst] = simm
		}
	case gcnSpec.SopkOpAddkI32:
		registers[dst] += simm
	case gcnSpec.SopkOpMulkI32:
		registers[dst] *= simm
	default:
		if details.Op >= gcnSpec.SopkOpCmpkEqI32 && details.Op <= gcnSpec.SopkOpCmpkLeU32 {
			registers[gcnSpec.OpScc] = uint32(nstd.Btoi(sopkCompare(details.Op, registers[dst], uint16(instr.Literal))))
		}
	}
}

// sopkCompare evaluates S_CMPK_*: signed compares sign-extend the
// immediate and unsigned ones zero-extend it.
func sopkCompare(op, value uint32, imm uint16) bool {
	signedImm, unsignedImm := int32(int16(imm)), uint32(imm)
	switch op {
	case gcnSpec.SopkOpCmpkEqI32:
		return int32(value) == signedImm
	case gcnSpec.SopkOpCmpkLgI32:
		return int32(value) != signedImm
	case gcnSpec.SopkOpCmpkGtI32:
		return int32(value) > signedImm
	case gcnSpec.SopkOpCmpkGeI32:
		return int32(value) >= signedImm
	case gcnSpec.SopkOpCmpkLtI32:
		return int32(value) < signedImm
	case gcnSpec.SopkOpCmpkLeI32:
		return int32(value) <= signedImm
	case gcnSpec.SopkOpCmpkEqU32:
		return value == unsignedImm
	case gcnSpec.SopkOpCmpkLgU32:
		return value != unsignedImm
	case gcnSpec.SopkOpCmpkGtU32:
		return value > unsignedImm
	case gcnSpec.SopkOpCmpkGeU32:
		return value >= unsignedImm
	case gcnSpec.SopkOpCmpkLtU32:
		return value < unsignedImm
	}

	return value <= unsignedImm
}

// readScalarOperand returns the value of a scalar source operand: a
// register, inline constant or literal.
func readScalarOperand(op uint32, instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters) uint32 {
	switch {
	case op <= gcnSpec.OpExecHi:
		return registers[op]
	case op >= gcnSpec.OpInt0 && op <= gcnSpec.OpPosInt64:
		return op - gcnSpec.OpInt0
	case op >= gcnSpec.OpNegInt1 && op <= gcnSpec.OpNegInt16:
		return uint32(int32(-1 - int32(op-gcnSpec.OpNegInt1)))
	case op >= gcnSpec.OpFloat05 && op <= gcnSpec.OpFloatNeg40:
		switch op {
		case gcnSpec.OpFloat05:
			return math.Float32bits(0.5)
		case gcnSpec.OpFloatNeg05:
			return math.Float32bits(-0.5)
		case gcnSpec.OpFloat10:
			return math.Float32bits(1.0)
		case gcnSpec.OpFloatNeg10:
			return math.Float32bits(-1.0)
		case gcnSpec.OpFloat20:
			return math.Float32bits(2.0)
		case gcnSpec.OpFloatNeg20:
			return math.Float32bits(-2.0)
		case gcnSpec.OpFloat40:
			return math.Float32bits(4.0)
		case gcnSpec.OpFloatNeg40:
			return math.Float32bits(-4.0)
		default:
			panic("unhandled")
		}
	case op >= gcnSpec.OpVccz && op <= gcnSpec.OpScc:
		return registers[op]
	case op == gcnSpec.OpLiteral && instr.HasLiteral:
		return instr.Literal
	case op >= gcnSpec.OpVgpr0:
		// The scalar walk cannot know vector registers; like unwritten lanes, they read as zero.
		logVectorScalarOperand(instr)
	}

	return 0
}

var loggedVectorScalarOperands sync.Map

// logVectorScalarOperand reports, once per instruction text, a VGPR read where the resolver needs a scalar.
func logVectorScalarOperand(instr *gcnSpec.Instruction) {
	text := instr.String()
	if _, seen := loggedVectorScalarOperands.LoadOrStore(text, true); !seen {
		logger.Printf("[%s] resolver read a VGPR as a scalar operand, using 0: %s\n", color.Blue.Sprint("SHADER"), text)
	}
}
