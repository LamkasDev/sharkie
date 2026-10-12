package gpu

import (
	"hash/maphash"

	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
)

type userDataSnapshots struct {
	seed    maphash.Seed
	heads   map[uint64]uint32
	entries []userDataSnapshot
}

type userDataSnapshot struct {
	data spirvStructs.UserData
	next uint32
}

func newUserDataSnapshots() userDataSnapshots {
	return userDataSnapshots{seed: maphash.MakeSeed(), heads: make(map[uint64]uint32)}
}

func (s *userDataSnapshots) snapshot(data spirvStructs.UserData) uint32 {
	return s.intern(data, maphash.Comparable(s.seed, data))
}

func (s *userDataSnapshots) intern(data spirvStructs.UserData, hash uint64) uint32 {
	head := s.heads[hash]
	for id := head; id != 0; id = s.entries[id-1].next {
		if s.entries[id-1].data == data {
			return id
		}
	}

	// ID zero is reserved, just as in the previous snapshot maps. Store values,
	// not references to registers, so later packets cannot change earlier draws.
	s.entries = append(s.entries, userDataSnapshot{data: data, next: head})
	id := uint32(len(s.entries))
	s.heads[hash] = id

	return id
}

func (s *userDataSnapshots) get(id uint32) (spirvStructs.UserData, bool) {
	if id == 0 || uint64(id) > uint64(len(s.entries)) {
		return spirvStructs.UserData{}, false
	}
	return s.entries[id-1].data, true
}

func (s *userDataSnapshots) reset() {
	clear(s.heads)
	s.entries = s.entries[:0]
}

var globalUserDataSnapshots = newUserDataSnapshots()

func resetUserDataSnapshots() {
	globalUserDataSnapshots.reset()
}

func GetUserDataSnapshot(id uint32) (spirvStructs.UserData, bool) {
	return globalUserDataSnapshots.get(id)
}
