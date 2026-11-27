package translation

import (
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
)

// laneSpill is one VGPR lane written by V_WRITELANE during a resolution.
type laneSpill struct {
	vgpr  uint32
	lane  uint32
	value uint32
}

// laneSpills holds the VGPR lanes a shader spills SGPRs into, so a later
// V_READLANE restores the descriptor words it saved. Shaders that run out of
// SGPRs park T#s and V#s there. The table is flow-insensitive; a resolution
// keeps the last write per lane in reverse post-order, which matches the
// spill-then-reload pattern compilers emit.
type laneSpills []laneSpill

// laneOperation is a decoded V_READLANE or V_WRITELANE in either encoding.
type laneOperation struct {
	write bool
	vgpr  uint32
	sgpr  uint32
	value uint32
	lane  uint32
}

// isLaneInstruction reports whether instr is a VOP2 or VOP3 lane move.
func isLaneInstruction(instr *gcnSpec.Instruction) bool {
	_, ok := decodeLaneOperation(instr)
	return ok
}

// decodeLaneOperation returns instr's lane move operands, if it is one.
// READLANE's Vdst names its scalar destination; WRITELANE's names the VGPR.
func decodeLaneOperation(instr *gcnSpec.Instruction) (laneOperation, bool) {
	var op, vdst, src0, src1 uint32
	switch details := instr.Details.(type) {
	case *gcnSpec.VectorDetails:
		if instr.Encoding != gcnSpec.EncVOP2 {
			return laneOperation{}, false
		}
		op, vdst, src0, src1 = details.Op, details.Vdst, details.Src0, details.Src1
	case *gcnSpec.Vop3Details:
		if details.Op != gcnSpec.Vop3OpReadlaneB32 && details.Op != gcnSpec.Vop3OpWritelaneB32 {
			return laneOperation{}, false
		}
		op, vdst, src0, src1 = details.Op-gcnSpec.Vop3OpCndmaskB32, details.Vdst, details.Src0, details.Src1
	default:
		return laneOperation{}, false
	}
	switch op {
	case gcnSpec.Vop2OpReadlaneB32:
		if src0 < gcnSpec.OpVgpr0 {
			return laneOperation{}, false
		}
		return laneOperation{vgpr: src0 - gcnSpec.OpVgpr0, sgpr: vdst, lane: src1}, true
	case gcnSpec.Vop2OpWritelaneB32:
		return laneOperation{write: true, vgpr: vdst, value: src0, lane: src1}, true
	}

	return laneOperation{}, false
}

// applyLane simulates a lane move against the spill table, reporting whether
// instr was one. A read of a lane never written yields zero, like the
// zeroed registers the walk starts from.
func applyLane(instr *gcnSpec.Instruction, registers *gcnSpec.GcnRegisters, spills *laneSpills) bool {
	operation, ok := decodeLaneOperation(instr)
	if !ok {
		return false
	}

	// Wave64 lane selectors use only their low six bits.
	lane := readScalarOperand(operation.lane, instr, registers) & 63
	if operation.write {
		spills.store(operation.vgpr, lane, readScalarOperand(operation.value, instr, registers))
		return true
	}
	if operation.sgpr < uint32(len(registers)) {
		registers[operation.sgpr] = spills.load(operation.vgpr, lane)
	}

	return true
}

// store records value as the contents of one VGPR lane.
func (spills *laneSpills) store(vgpr, lane, value uint32) {
	for i := range *spills {
		if (*spills)[i].vgpr == vgpr && (*spills)[i].lane == lane {
			(*spills)[i].value = value
			return
		}
	}
	*spills = append(*spills, laneSpill{vgpr: vgpr, lane: lane, value: value})
}

// load returns one VGPR lane's recorded contents or zero.
func (spills laneSpills) load(vgpr, lane uint32) uint32 {
	for _, spill := range spills {
		if spill.vgpr == vgpr && spill.lane == lane {
			return spill.value
		}
	}

	return 0
}
