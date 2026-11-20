package spirv

import (
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
)

// execLaneState tracks, at one point of a shader, whether this invocation's
// EXEC bit is known to be set, and which 64-bit SGPR pairs (by low
// register) are known to hold a mask with that bit set, such as a saved
// EXEC. Unknown means possibly clear.
type execLaneState struct {
	exec  bool
	pairs [gcnSpec.OpSgpr103 + 1]bool
}

// analyzeExecLane returns whether this invocation's EXEC bit is known to be
// set when each instruction starts. Masked writes there can store directly:
// a select against the old value keeps every previous register value alive
// and raises register pressure in the translated shader. Every invocation
// starts with its bit set; instructions this pass does not model make the
// state they might write unknown, so the result errs towards masking.
func analyzeExecLane(shader *GcnShader) map[*gcnSpec.Instruction]bool {
	blocks := shader.Cfg.Blocks
	order := shader.Cfg.ReversePostOrder()

	// Block entry states start fully known and only lose knowledge, so the
	// iteration reaches the greatest fixpoint, including around loops.
	entry := make([]execLaneState, len(blocks))
	exit := make([]execLaneState, len(blocks))
	top := execLaneState{exec: true}
	for i := range top.pairs {
		top.pairs[i] = true
	}
	for i := range blocks {
		exit[i] = top
	}
	for changed := true; changed; {
		changed = false
		for _, id := range order {
			state := top
			if id == 0 {
				state = execLaneState{exec: true}
			}
			for _, pred := range blocks[id].Predecessors {
				state.meet(exit[pred])
			}
			entry[id] = state
			for i := range blocks[id].Instructions {
				state.step(&blocks[id].Instructions[i])
			}
			if state != exit[id] {
				exit[id] = state
				changed = true
			}
		}
	}

	// Record the state before each instruction of each reachable block.
	known := map[*gcnSpec.Instruction]bool{}
	for _, id := range order {
		state := entry[id]
		for i := range blocks[id].Instructions {
			instr := &blocks[id].Instructions[i]
			known[instr] = state.exec
			state.step(instr)
		}
	}

	return known
}

// meet keeps only what is known in both states.
func (s *execLaneState) meet(other execLaneState) {
	s.exec = s.exec && other.exec
	for i := range s.pairs {
		s.pairs[i] = s.pairs[i] && other.pairs[i]
	}
}

// known reports whether a 64-bit operand is known to have this lane's bit set.
func (s *execLaneState) known(op uint32) bool {
	switch {
	case op == gcnSpec.OpExecLo:
		return s.exec
	case op <= gcnSpec.OpSgpr103:
		return s.pairs[op]
	case op == gcnSpec.OpNegInt1:
		// -1 sign-extends to all 64 bits set.
		return true
	}

	return false
}

// write records a 64-bit result at op; known says whether it has this lane's
// bit set. Any write overlapping a tracked pair forgets that pair.
func (s *execLaneState) write(op uint32, known bool) {
	switch {
	case op == gcnSpec.OpExecLo || op == gcnSpec.OpExecHi:
		s.exec = known && op == gcnSpec.OpExecLo
	case op <= gcnSpec.OpSgpr103:
		if op > 0 {
			s.pairs[op-1] = false
		}
		if op < gcnSpec.OpSgpr103 {
			s.pairs[op+1] = false
		}
		s.pairs[op] = known
	}
}

// forget makes a scalar destination of unknown width unknown.
func (s *execLaneState) forget(op uint32) {
	s.write(op, false)
	if op < gcnSpec.OpSgpr103 {
		s.write(op+1, false)
	}
}

// step applies an instruction's effect on the tracked state.
func (s *execLaneState) step(instr *gcnSpec.Instruction) {
	switch details := instr.Details.(type) {
	case *gcnSpec.ScalarDetails:
		s.stepScalar(instr.Encoding, details)
	case *gcnSpec.SmrdDetails:
		// Loads up to 16 dwords from Dst; forget every pair they may overlap.
		for reg := details.Dst; reg < details.Dst+16; reg++ {
			s.forget(reg)
		}
	case *gcnSpec.VectorDetails:
		s.stepVector(instr.Encoding, details.Op, details.Vdst, details.Sdst)
	case *gcnSpec.Vop3Details:
		s.stepVop3(details)
	}
}

// stepScalar applies a scalar ALU instruction.
func (s *execLaneState) stepScalar(encoding gcnSpec.Encoding, details *gcnSpec.ScalarDetails) {
	switch encoding {
	case gcnSpec.EncSOP1:
		switch details.Op {
		case gcnSpec.Sop1OpMovB64, gcnSpec.Sop1OpWqmB64:
			// WQM only adds lanes, so a set bit stays set.
			s.write(details.Dst, s.known(details.Src0))
		case gcnSpec.Sop1OpAndSaveexecB64, gcnSpec.Sop1OpOrSaveexecB64,
			gcnSpec.Sop1OpXorSaveexecB64, gcnSpec.Sop1OpAndn2SaveexecB64:
			saved := s.exec
			s.exec = details.Op == gcnSpec.Sop1OpAndSaveexecB64 && s.known(details.Src0) && s.exec ||
				details.Op == gcnSpec.Sop1OpOrSaveexecB64 && (s.known(details.Src0) || s.exec)
			s.write(details.Dst, saved)
		default:
			s.forget(details.Dst)
		}
	case gcnSpec.EncSOP2:
		switch details.Op {
		case gcnSpec.Sop2OpOrB64:
			s.write(details.Dst, s.known(details.Src0) || s.known(details.Src1))
		case gcnSpec.Sop2OpAndB64:
			s.write(details.Dst, s.known(details.Src0) && s.known(details.Src1))
		case gcnSpec.Sop2OpOrn2B64:
			s.write(details.Dst, s.known(details.Src0))
		default:
			s.forget(details.Dst)
		}
	case gcnSpec.EncSOPK:
		s.forget(details.Dst)
	}
}

// stepVector applies a VOP1, VOP2, VOPC or rewritten VOP3 instruction.
// Compares with EXEC writes clear the knowledge; lane reads write an SGPR.
func (s *execLaneState) stepVector(encoding gcnSpec.Encoding, op, vdst, sdst uint32) {
	switch encoding {
	case gcnSpec.EncVOPC:
		details := gcnSpec.VectorDetails{Op: op}
		if details.IsVopcCmpx() {
			s.exec = false
		}
		s.forget(sdst)
	case gcnSpec.EncVOP1:
		if op == gcnSpec.Vop1OpReadfirstlaneB32 {
			s.forget(vdst)
		}
	case gcnSpec.EncVOP2:
		if op == gcnSpec.Vop2OpReadlaneB32 {
			s.forget(vdst)
		}
		s.forget(sdst)
	default:
		// Rewritten VOP3 details lose which form they came from.
		s.exec = false
		s.forget(sdst)
		s.forget(vdst)
	}
}

// stepVop3 applies an undecoded VOP3 instruction: compares (op < 0x100)
// write their mask to Vdst, and VOP3b forms write a carry to Sdst.
func (s *execLaneState) stepVop3(details *gcnSpec.Vop3Details) {
	if details.Op < 0x100 {
		compare := gcnSpec.VectorDetails{Op: details.Op}
		if compare.IsVopcCmpx() {
			s.exec = false
		}
		s.forget(details.Vdst)
	}
	if details.Op == gcnSpec.Vop3OpReadlaneB32 {
		s.forget(details.Vdst)
	}
	s.forget(details.Sdst)
}
