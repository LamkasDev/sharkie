package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/gookit/color"
)

// UpdateUserDataBuffers uploads the user data snapshots a stream's draws
// and dispatches use, after those earlier streams of the ring work uploaded.
func (t *GpuTranslator) UpdateUserDataBuffers(stream *gpu.LiverpoolCommandStream) {
	t.userDataBuffersMutex.Lock()
	defer t.userDataBuffersMutex.Unlock()
	for i := range stream.Draws {
		if !t.uploadUserData(stream.Draws[i].UserDataHash) {
			return
		}
	}
	for i := range stream.Dispatches {
		if !t.uploadUserData(stream.Dispatches[i].UserDataHash) {
			return
		}
	}
}

// uploadUserData appends a snapshot to the user data buffer unless it is
// already there, and returns false when the buffer is full.
func (t *GpuTranslator) uploadUserData(hash uint32) bool {
	if _, ok := t.userDataOffsets[hash]; ok {
		return true
	}
	contents, ok := gpu.GetUserDataSnapshot(hash)
	if !ok {
		return true
	}

	// The compute and graphics streams share one command buffer, so every
	// stream's snapshots stay in the buffer until the ring work runs.
	offset := t.userDataWriteOffset
	size := uint32(len(contents) * 4)
	if offset+size > uint32(structs.UserDataBufferSize) {
		logger.Printf("[%s] User data buffer overflow!\n", color.Red.Sprint("GPU"))
		return false
	}
	copy(t.userDataBufferData[offset:], unsafe.Slice((*byte)(unsafe.Pointer(&contents[0])), size))
	t.userDataOffsets[hash] = offset
	t.userDataWriteOffset = offset + size

	return true
}

// resetUserData starts a ring work's user data uploads at the buffer start.
func (t *GpuTranslator) resetUserData() {
	t.userDataBuffersMutex.Lock()
	defer t.userDataBuffersMutex.Unlock()
	t.userDataWriteOffset = 0
	clear(t.userDataOffsets)
}
