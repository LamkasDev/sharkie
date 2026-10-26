package patcher

import (
	"bytes"
	"fmt"

	"github.com/LamkasDev/sharkie/cmd/elf"
	"github.com/LamkasDev/sharkie/cmd/logger"
)

func PatchWorkarounds(e *elf.Elf) error {
	switch e.Name {
	case "isaac-ngPS4.sprx":
		return ApplyIsaacMutexFix(e)
	}

	return nil
}

// Diagnostic experiment only; the game clears its cached owner after waking a
// mutex waiter. Move that clear before the release, preserving the call target.
func ApplyIsaacMutexFix(e *elf.Elf) error {
	const offset = 0x1ac5e8
	before := []byte{0x48, 0x8d, 0x7b, 0x10, 0xe8, 0x2f, 0xbc, 0x08, 0x00, 0xc7, 0x43, 0x18, 0xff, 0xff, 0xff, 0xff, 0x5b, 0x41, 0x5e, 0x5d, 0xc3}
	after := []byte{0x48, 0x8d, 0x7b, 0x10, 0xc7, 0x43, 0x18, 0xff, 0xff, 0xff, 0xff, 0xe8, 0x28, 0xbc, 0x08, 0x00, 0x5b, 0x41, 0x5e, 0x5d, 0xc3}
	if len(e.Memory) < offset+len(before) || !bytes.Equal(e.Memory[offset:offset+len(before)], before) {
		return fmt.Errorf("failed to fix Isaac cached-owner unlock ordering; expected instruction fingerprint is absent")
	}
	copy(e.Memory[offset:offset+len(after)], after)
	logger.Println("Applied Isaac cached-owner unlock ordering fix.")

	return nil
}
