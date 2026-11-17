package gpu

// constRamDumpTracker records which dwords constant RAM dumps wrote during
// one walk. Translation resolves every draw after the walk, so a later dump
// over the same memory (the CE ring wrapping) would otherwise replace the
// descriptors earlier draws were given.
type constRamDumpTracker struct {
	stream  *LiverpoolCommandStream
	written map[uintptr]struct{}
}

// reset forgets the previous walk's dumps and targets deferred dumps at stream.
func (t *constRamDumpTracker) reset(stream *LiverpoolCommandStream) {
	t.stream = stream
	if t.written == nil {
		t.written = map[uintptr]struct{}{}
	}
	clear(t.written)
}

// queueIfOverlapping marks data's destination written and, when it overlaps
// an earlier dump, queues it as a draw-stream command and reports true.
func (t *constRamDumpTracker) queueIfOverlapping(address uintptr, data []uint32) bool {
	overlaps := false
	for i := range data {
		dword := address + uintptr(i)*4
		if _, ok := t.written[dword]; ok {
			overlaps = true
		}
		t.written[dword] = struct{}{}
	}
	if !overlaps || t.stream == nil {
		return false
	}

	// Constant RAM changes after this packet, so the command keeps a copy.
	dump := LiverpoolConstRamDump{Address: address, Data: append([]uint32(nil), data...)}
	t.stream.ConstRamDumps = append(t.stream.ConstRamDumps, dump)
	t.stream.Commands = append(t.stream.Commands, LiverpoolCommand{
		Type:  LiverpoolCommandTypeConstRamDump,
		Index: uint32(len(t.stream.ConstRamDumps) - 1),
	})

	return true
}
