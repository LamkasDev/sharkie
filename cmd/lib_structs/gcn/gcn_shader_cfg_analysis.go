package gcn

import "slices"

// Analyze computes dominators, detects loops and annotates each block.
// Annotations are SPIR-V merge and continue targets.
func (cfg *GcnShaderCfg) Analyze() {
	if len(cfg.Blocks) == 0 {
		return
	}

	rpo := cfg.ReversePostOrder()
	idom := cfg.computeDominators(rpo)
	cfg.detectLoops(rpo, idom)

	// Copying exit tails changes the graph, so analyze it again.
	if cfg.duplicateExitTails(idom) {
		cfg.resetLoopAnnotations()
		rpo = cfg.ReversePostOrder()
		idom = cfg.computeDominators(rpo)
		cfg.detectLoops(rpo, idom)
	}
	cfg.computeMergeBlocks(idom)
}

// ReversePostOrder returns block IDs in reverse post-order starting from the entry.
func (cfg *GcnShaderCfg) ReversePostOrder() []int {
	return cfg.ReversePostOrderInto(make([]bool, len(cfg.Blocks)), make([]int, 0, len(cfg.Blocks)))
}

// ReversePostOrderInto reuses caller-owned traversal storage. visited must have
// one entry per block. The returned order remains valid until storage is reused.
func (cfg *GcnShaderCfg) ReversePostOrderInto(visitedBlockIds []bool, poBlockIds []int) []int {
	n := len(cfg.Blocks)
	clear(visitedBlockIds[:n])
	poBlockIds = poBlockIds[:0]

	// Perform a depth first search to collect block IDs.
	var dfs func(blockId int)
	dfs = func(blockId int) {
		if blockId < 0 || blockId >= n || visitedBlockIds[blockId] {
			return
		}
		visitedBlockIds[blockId] = true
		for _, succ := range cfg.Blocks[blockId].Successors {
			dfs(succ)
		}
		poBlockIds = append(poBlockIds, blockId)
	}
	dfs(0)

	// Reverse to get reverse-post-order.
	slices.Reverse(poBlockIds)
	return poBlockIds
}

// TODO: split into another function to reduce shared code.
// computeDominators returns immediate dominators for each block.
func (cfg *GcnShaderCfg) computeDominators(rpoBlockIds []int) []int {
	n := len(cfg.Blocks)

	// Create initial slice.
	immDom := make([]int, n)
	for i := range immDom {
		immDom[i] = -1
	}
	immDom[0] = 0

	// rpoIndex[id] = position of block id in the RPO slice.
	rpoIndex := make([]int, n)
	for pos, id := range rpoBlockIds {
		rpoIndex[id] = pos
	}

	// Walk in RPO order, skipping the entry.
	changed := true
	for changed {
		changed = false
		for _, blockId := range rpoBlockIds[1:] {
			// Find the first processed predecessor (any pred with immDom already set).
			newImmDom := -1
			for _, predBlockId := range cfg.Blocks[blockId].Predecessors {
				if immDom[predBlockId] != -1 {
					newImmDom = predBlockId
					break
				}
			}
			if newImmDom == -1 {
				continue // block not yet reachable.
			}

			// Intersect with all other processed predecessors.
			for _, predBlockId := range cfg.Blocks[blockId].Predecessors {
				if predBlockId == newImmDom || immDom[predBlockId] == -1 {
					continue
				}
				newImmDom = intersectDom(immDom, rpoIndex, predBlockId, newImmDom)
			}
			if immDom[blockId] != newImmDom {
				immDom[blockId] = newImmDom
				changed = true
			}
		}
	}

	return immDom
}

// intersectDom walks up the dominator tree from B1 and B2 until it finds their common ancestor.
func intersectDom(immDom, rpoIndex []int, b1, b2 int) int {
	for b1 != b2 {
		for rpoIndex[b1] > rpoIndex[b2] {
			b1 = immDom[b1]
		}
		for rpoIndex[b2] > rpoIndex[b1] {
			b2 = immDom[b2]
		}
	}

	return b1
}

// dominates returns true when block A dominates block B.
func (cfg *GcnShaderCfg) dominates(immDom []int, a, b int) bool {
	for b != -1 {
		if b == a {
			return true
		}
		if b == immDom[b] {
			return b == a // entry dominates itself; avoid infinite loop
		}
		b = immDom[b]
	}

	return false
}

// detectLoops identifies loop headers by finding back-edges (pred => succ) where succ dominates pred.
func (cfg *GcnShaderCfg) detectLoops(rpoBlockIds []int, immDom []int) {
	n := len(cfg.Blocks)
	onStack := make([]bool, n)
	visited := make([]bool, n)

	// Perform a depth first search to identify loop headers.
	var dfs func(blockId int)
	dfs = func(blockId int) {
		if visited[blockId] {
			return
		}
		visited[blockId] = true
		onStack[blockId] = true
		for _, succBlockId := range cfg.Blocks[blockId].Successors {
			if onStack[succBlockId] {
				// Back-edge => succ (succ is a loop header).
				cfg.Blocks[succBlockId].IsLoopHeader = true

				// The continue block (loop latch) is the block that owns the back-edge.
				if cfg.Blocks[succBlockId].ContinueBlockId == -1 {
					cfg.Blocks[succBlockId].ContinueBlockId = blockId
				}
			} else {
				dfs(succBlockId)
			}
		}
		onStack[blockId] = false
	}
	dfs(0)
}

// isReachable returns true if there is a path from start to end in the CFG.
func (cfg *GcnShaderCfg) isReachable(start, end int) bool {
	if start == end {
		return true
	}
	visited := make([]bool, len(cfg.Blocks))
	var dfs func(int) bool
	dfs = func(node int) bool {
		if node == end {
			return true
		}
		if visited[node] {
			return false
		}
		visited[node] = true
		for _, succ := range cfg.Blocks[node].Successors {
			if dfs(succ) {
				return true
			}
		}
		return false
	}
	return dfs(start)
}

// isContinueOfEnclosingLoop reports whether candidate is the continue target of any loop header that dominates blockId.
func (cfg *GcnShaderCfg) isContinueOfEnclosingLoop(immDom []int, blockId, candidate int) bool {
	for b := blockId; b != -1; b = immDom[b] {
		if cfg.Blocks[b].IsLoopHeader && cfg.Blocks[b].ContinueBlockId == candidate {
			return true
		}
		if b == immDom[b] { // entry.
			break
		}
	}

	return false
}

// computeMergeBlocks sets MergeBlockId on every block that requires one for SPIR-V structured control flow.
func (cfg *GcnShaderCfg) computeMergeBlocks(immDom []int) {
	postImmDom := cfg.computePostDominators()
	rpo := cfg.ReversePostOrder()
	rpoIndex := make([]int, len(cfg.Blocks))
	for pos, id := range rpo {
		rpoIndex[id] = pos
	}

	for blockId := range cfg.Blocks {
		block := &cfg.Blocks[blockId]
		if block.IsLoopHeader {
			for _, succBlockId := range block.Successors {
				if !cfg.dominates(immDom, block.Id, succBlockId) {
					block.MergeBlockId = succBlockId
					break
				}
			}
			if block.MergeBlockId == -1 && postImmDom[block.Id] != -1 && postImmDom[block.Id] != block.Id {
				if cfg.dominates(immDom, block.Id, postImmDom[block.Id]) {
					block.MergeBlockId = postImmDom[block.Id]
				}
			}
			continue
		}

		if block.Term == TermCBranch {
			// The post-dominator is where both paths join, even when another
			// path reaches it too; a trampoline then gives this header a merge
			// block of its own. Reachability below would follow back edges.
			bestM := -1
			if pd := postImmDom[block.Id]; pd != -1 && pd != block.Id &&
				!cfg.isContinueOfEnclosingLoop(immDom, block.Id, pd) {
				bestM = pd
			}

			if bestM == -1 {
				var children []int
				for i, dom := range immDom {
					if dom == block.Id && i != block.Id {
						children = append(children, i)
					}
				}
				bestRpo := len(cfg.Blocks)
				for _, child := range children {
					if cfg.isContinueOfEnclosingLoop(immDom, block.Id, child) {
						continue
					}
					reachableFromAll := true
					for _, succ := range block.Successors {
						if !cfg.isReachable(succ, child) {
							reachableFromAll = false
							break
						}
					}
					if reachableFromAll && rpoIndex[child] < bestRpo {
						bestM = child
						bestRpo = rpoIndex[child]
					}
				}
			}

			block.MergeBlockId = bestM
		}
	}

	// Dummy injection for shared merges, missing merges or merges that are continue targets of an enclosing loop.
	// Headers are visited outer first, and trampolineTargets maps each dummy
	// to the block it branches to, so nested trampolines can chain.
	mergeToHeader := make(map[int]int)
	trampolineTargets := make(map[int]int)
	for _, blockId := range cfg.ReversePostOrder() {
		block := &cfg.Blocks[blockId]
		m := block.MergeBlockId

		needsDummy := false
		if m == -1 {
			if block.Term == TermCBranch || block.IsLoopHeader {
				needsDummy = true
			}
		} else {
			if _, exists := mergeToHeader[m]; exists {
				needsDummy = true
			} else if !cfg.dominates(immDom, blockId, m) {
				// A merge must be dominated by its header.
				needsDummy = true
			} else if cfg.isContinueOfEnclosingLoop(immDom, blockId, m) {
				// Inner construct cannot merge to outer continue.
				needsDummy = true
			} else {
				mergeToHeader[m] = blockId
				continue
			}
		}
		if !needsDummy {
			continue
		}

		newBlockId := len(cfg.Blocks)
		dummyBlock := GcnShaderCfgBlock{
			Id:              newBlockId,
			MergeBlockId:    -1,
			ContinueBlockId: -1,
		}

		var targetToRedirect int
		if m != -1 {
			// Shared/Invalid merge trampoline.
			dummyBlock.Term = TermBranch
			dummyBlock.Successors = []int{m}
			targetToRedirect = m
		} else {
			// Fully divergent construct (find escaping targets).
			var escapingTargets []int
			seen := make(map[int]bool)
			for i := range cfg.Blocks {
				if i != blockId && !cfg.dominates(immDom, blockId, i) {
					continue
				}
				for _, succ := range cfg.Blocks[i].Successors {
					if succ != blockId && !cfg.dominates(immDom, blockId, succ) {
						if !seen[succ] {
							seen[succ] = true
							escapingTargets = append(escapingTargets, succ)
						}
					}
				}
			}

			if len(escapingTargets) == 0 {
				// True abort (returns/kills), safe to emit Unreachable.
				dummyBlock.Term = TermBranch
				dummyBlock.Successors = nil
				targetToRedirect = -1
			} else {
				// Use trampoline to safely route the escaping branch out of the inner selection.
				dummyBlock.Term = TermBranch
				dummyBlock.Successors = []int{escapingTargets[0]}
				targetToRedirect = escapingTargets[0]
			}
		}

		cfg.Blocks = append(cfg.Blocks, dummyBlock)
		immDom = append(immDom, blockId) // Dummy is strictly dominated by the header.

		// Redirect every edge that matches the target onto the dummy. An
		// enclosing header's trampoline may already have taken those edges;
		// this dummy then branches to that trampoline instead.
		if targetToRedirect != -1 {
			trampolineTargets[newBlockId] = targetToRedirect
			for i := range cfg.Blocks {
				if i >= newBlockId {
					continue
				}
				if i != blockId && !cfg.dominates(immDom, blockId, i) {
					continue
				}
				b := &cfg.Blocks[i]
				for j, succ := range b.Successors {
					if succ != targetToRedirect && trampolineTargetOf(trampolineTargets, succ) == targetToRedirect {
						b.Successors[j] = newBlockId
						cfg.Blocks[newBlockId].Successors = []int{succ}

						continue
					}
					if succ == targetToRedirect {
						b.Successors[j] = newBlockId
						// Safely intercept and update the loop's continue target if we redirected a back-edge.
						if cfg.Blocks[targetToRedirect].IsLoopHeader && cfg.Blocks[targetToRedirect].ContinueBlockId == i {
							cfg.Blocks[targetToRedirect].ContinueBlockId = newBlockId
						}
					}
				}
			}
		}

		cfg.Blocks[blockId].MergeBlockId = newBlockId
	}
}

// trampolineTargetOf follows a chain of trampolines from blockId and returns
// the block it ends at, or -1 when blockId is not a trampoline.
func trampolineTargetOf(trampolineTargets map[int]int, blockId int) int {
	target, ok := trampolineTargets[blockId]
	if !ok {
		return -1
	}
	for {
		next, ok := trampolineTargets[target]
		if !ok {
			return target
		}
		target = next
	}
}

type PostGcnShaderCfg struct {
	NumNodes     int
	Entry        int
	Predecessors func(id int) []int
	Successors   func(id int) []int
}

// TODO: split into another function to reduce shared code.
// computePostDominators builds the post-dominator tree.
// Post-dominators are dominators in the reversed GcnShaderCfg with all exit nodes
// (TermEndpgm, TermExpDone, blocks with no successors) treated as a single virtual entry.
func (cfg *GcnShaderCfg) computePostDominators() []int {
	n := len(cfg.Blocks)
	postImmDom := make([]int, n)
	for i := range postImmDom {
		postImmDom[i] = -1
	}

	// Find all exit blocks (no successors or explicit ENDPGM/EXPDONE).
	var exits []int
	for blockId := range cfg.Blocks {
		block := &cfg.Blocks[blockId]
		if len(block.Successors) == 0 || block.Term == TermEndpgm || block.Term == TermExpDone {
			exits = append(exits, block.Id)
		}
	}
	if len(exits) == 0 {
		return postImmDom
	}

	// Build reverse-GcnShaderCfg adjacency (predecessors in original = successors in reverse).
	revSuccessors := make([][]int, n)
	for i := range cfg.Blocks {
		for _, s := range cfg.Blocks[i].Successors {
			revSuccessors[s] = append(revSuccessors[s], i)
		}
	}

	// When multiple exits exist, introduce a virtual exit node (ID = n).
	// When single exit, use it directly.
	var postGcnShaderCfg PostGcnShaderCfg
	if len(exits) == 1 {
		postGcnShaderCfg = PostGcnShaderCfg{
			Successors:   func(id int) []int { return revSuccessors[id] },
			Predecessors: func(id int) []int { return cfg.Blocks[id].Successors },
			NumNodes:     n,
			Entry:        exits[0],
		}
	} else {
		// Virtual exit n (edges from each exit to virtual and reverse).
		revSuccsWithVirtual := make([][]int, n+1)
		for i := range n {
			revSuccsWithVirtual[i] = revSuccessors[i]
		}
		predsWithVirtual := make([][]int, n+1)
		for i := range n {
			predsWithVirtual[i] = cfg.Blocks[i].Successors
		}
		for _, exitBlockId := range exits {
			revSuccsWithVirtual[n] = append(revSuccsWithVirtual[n], exitBlockId)
			predsWithVirtual[exitBlockId] = append(predsWithVirtual[exitBlockId], n)
		}
		predsWithVirtual[n] = []int{} // virtual exit has no predecessors in reverse.

		postGcnShaderCfg = PostGcnShaderCfg{
			Successors:   func(id int) []int { return revSuccsWithVirtual[id] },
			Predecessors: func(id int) []int { return predsWithVirtual[id] },
			NumNodes:     n + 1,
			Entry:        n,
		}
		postImmDom = append(postImmDom, -1) // slot for virtual node.
	}

	// Perform a depth first search to collect block IDs.
	visitedBlockIds := make([]bool, postGcnShaderCfg.NumNodes)
	rpoBlockIds := make([]int, 0, postGcnShaderCfg.NumNodes)
	var dfs2 func(blockId int)
	dfs2 = func(blockId int) {
		if blockId < 0 || blockId >= postGcnShaderCfg.NumNodes || visitedBlockIds[blockId] {
			return
		}
		visitedBlockIds[blockId] = true
		for _, s := range postGcnShaderCfg.Successors(blockId) {
			dfs2(s)
		}
		rpoBlockIds = append(rpoBlockIds, blockId)
	}
	dfs2(postGcnShaderCfg.Entry)

	// Reverse to get reverse-post-order.
	for l, r := 0, len(rpoBlockIds)-1; l < r; l, r = l+1, r-1 {
		rpoBlockIds[l], rpoBlockIds[r] = rpoBlockIds[r], rpoBlockIds[l]
	}

	// rpoIndex[id] = position of block id in the RPO slice.
	rpoIndex := make([]int, postGcnShaderCfg.NumNodes)
	for pos, id := range rpoBlockIds {
		rpoIndex[id] = pos
	}

	// Walk in RPO order, skipping the entry.
	postImmDom[postGcnShaderCfg.Entry] = postGcnShaderCfg.Entry
	changed := true
	for changed {
		changed = false
		for _, blockId := range rpoBlockIds[1:] {
			if blockId >= len(postImmDom) {
				postImmDom = append(postImmDom, -1)
			}

			// Find the first processed predecessor (any pred with immDom already set).
			newImmDom := -1
			for _, predBlockId := range postGcnShaderCfg.Predecessors(blockId) {
				if predBlockId < len(postImmDom) && postImmDom[predBlockId] != -1 {
					newImmDom = predBlockId
					break
				}
			}
			if newImmDom == -1 {
				continue // block not yet reachable.
			}

			// Intersect with all other processed predecessors.
			for _, predBlockId := range postGcnShaderCfg.Predecessors(blockId) {
				if predBlockId >= len(postImmDom) || predBlockId == newImmDom || postImmDom[predBlockId] == -1 {
					continue
				}
				newImmDom = intersectDom(postImmDom, rpoIndex, predBlockId, newImmDom)
			}
			if blockId < len(postImmDom) && postImmDom[blockId] != newImmDom {
				postImmDom[blockId] = newImmDom
				changed = true
			}
		}
	}

	// Strip the virtual-exit entry if we added one.
	// Map virtual post-dominator back to -1 for real nodes that post-dom = virtual.
	if len(exits) > 1 {
		virtual := n
		for i := range n {
			if i < len(postImmDom) && postImmDom[i] == virtual {
				postImmDom[i] = -1 // post-dominated only by virtual exit
			}
		}
		postImmDom = postImmDom[:n]
	}

	return postImmDom
}
