package gcn

import "slices"

// maxExitTailInstructions bounds the exit tails copied per branch.
const maxExitTailInstructions = 32

// duplicateExitTails gives each conditional branch into a shared exit tail,
// a short block chain ending the program, its own copy of the tail. Early
// outs from nested constructs then end in returns, which structured control
// flow allows anywhere, instead of jumping past their enclosing merges.
// Branches inside loops keep the shared tail. It reports whether the graph
// changed; copies share their original's instructions.
func (cfg *GcnShaderCfg) duplicateExitTails(immDom []int) bool {
	changed := false
	blockCount := len(cfg.Blocks)
	for tailId := range blockCount {
		chain := cfg.exitTailChain(tailId)
		predecessors := cfg.Blocks[tailId].Predecessors
		if chain == nil || len(predecessors) < 2 {
			continue
		}

		// Keep the original tail for one predecessor, preferring a
		// predecessor that is not copied anyway.
		var copied []int
		for _, predId := range predecessors {
			if cfg.Blocks[predId].Term == TermCBranch && !cfg.inLoop(immDom, predId) {
				copied = append(copied, predId)
			}
		}
		if len(copied) == len(predecessors) {
			copied = copied[1:]
		}
		for _, predId := range copied {
			copyId := cfg.copyBlockChain(chain)
			successors := cfg.Blocks[predId].Successors
			for i, succId := range successors {
				if succId == tailId {
					successors[i] = copyId
				}
			}
			changed = true
		}
	}
	if changed {
		cfg.rebuildPredecessors()
	}

	return changed
}

// exitTailChain returns the linear block chain from a block to a program
// end, or nil when the chain branches, merges or is too long to copy.
func (cfg *GcnShaderCfg) exitTailChain(blockId int) []int {
	var chain []int
	instructions := 0
	for {
		block := &cfg.Blocks[blockId]
		chain = append(chain, blockId)
		instructions += len(block.Instructions)
		if instructions > maxExitTailInstructions {
			return nil
		}

		switch block.Term {
		case TermEndpgm, TermExpDone:
			return chain
		case TermBranch, TermFallthrough:
			if len(block.Successors) != 1 {
				return nil
			}
			next := block.Successors[0]
			if slices.Contains(chain, next) || len(cfg.Blocks[next].Predecessors) != 1 {
				return nil
			}
			blockId = next
		default:
			return nil
		}
	}
}

// copyBlockChain appends a copy of a linear block chain and returns the
// copy of its first block.
func (cfg *GcnShaderCfg) copyBlockChain(chain []int) int {
	first := len(cfg.Blocks)
	for i, blockId := range chain {
		block := cfg.Blocks[blockId]
		block.Id = first + i
		block.Predecessors = nil
		block.Successors = nil
		if i+1 < len(chain) {
			block.Successors = []int{first + i + 1}
		}
		cfg.Blocks = append(cfg.Blocks, block)
	}

	return first
}

// inLoop reports whether a block lies in a loop: a loop header dominates
// it and it can reach that header again.
func (cfg *GcnShaderCfg) inLoop(immDom []int, blockId int) bool {
	for headerId := range cfg.Blocks {
		header := &cfg.Blocks[headerId]
		if header.IsLoopHeader && headerId < len(immDom) && cfg.dominates(immDom, headerId, blockId) && cfg.isReachable(blockId, headerId) {
			return true
		}
	}

	return false
}

// rebuildPredecessors recomputes every block's predecessors from the edges.
func (cfg *GcnShaderCfg) rebuildPredecessors() {
	for i := range cfg.Blocks {
		cfg.Blocks[i].Predecessors = nil
	}
	for i := range cfg.Blocks {
		for _, succId := range cfg.Blocks[i].Successors {
			cfg.Blocks[succId].Predecessors = append(cfg.Blocks[succId].Predecessors, i)
		}
	}
}

// resetLoopAnnotations clears loop detection results before re-analysis.
func (cfg *GcnShaderCfg) resetLoopAnnotations() {
	for i := range cfg.Blocks {
		cfg.Blocks[i].IsLoopHeader = false
		cfg.Blocks[i].ContinueBlockId = -1
	}
}
