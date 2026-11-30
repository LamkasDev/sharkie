package gcn

import (
	"fmt"
	"hash/fnv"
	"sync/atomic"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

const GcnShaderPrefixDwords = 8

type GcnShaderStage uint8

const (
	GcnShaderStageFetch GcnShaderStage = iota
	GcnShaderStageVertex
	GcnShaderStageHull
	GcnShaderStageEvaluation
	GcnShaderStageGeometry
	GcnShaderStageFragment
	GcnShaderStageCompute
)

var GcnShaderStages = []GcnShaderStage{
	GcnShaderStageVertex,
	GcnShaderStageHull,
	GcnShaderStageEvaluation,
	GcnShaderStageGeometry,
	GcnShaderStageFragment,
	GcnShaderStageCompute,
}

var GcnShaderStageNames = map[GcnShaderStage]string{
	GcnShaderStageFetch:      "FVS",
	GcnShaderStageVertex:     "VS",
	GcnShaderStageHull:       "HS",
	GcnShaderStageEvaluation: "ES",
	GcnShaderStageGeometry:   "GS",
	GcnShaderStageFragment:   "FS",
	GcnShaderStageCompute:    "CS",
}

func (stage GcnShaderStage) String() string {
	return GcnShaderStageNames[stage]
}

type GcnShader struct {
	Stage    GcnShaderStage
	Address  uintptr
	CodeHash uint64
	Prefix   [GcnShaderPrefixDwords]uint32

	DwordLength uint64
	Cfg         GcnShaderCfg

	// ResolvePlan caches consumer-derived data for the immutable Cfg; the GPU
	// translator stores its resource-resolution plan here on first use.
	ResolvePlan atomic.Value
}

func NewGcnShader(stage GcnShaderStage, address uintptr) (*GcnShader, error) {
	shader := &GcnShader{
		Stage:   stage,
		Address: address,
	}

	// Decode complete instructions and retain branch targets past an early
	// S_ENDPGM. Alpha-test shaders put their discard epilogue after the main exit.
	instructions, foundEndProgram, err := readShaderInstructions(stage, func(offset uintptr) uint32 {
		return *(*uint32)(unsafe.Pointer(address + offset*4))
	})
	if decodeErr, ok := err.(*ShaderDecodeError); ok {
		decodeErr.Address = address
	}
	if err != nil {
		return shader, err
	}
	if !foundEndProgram {
		logger.Printf("[%s] Hit cap on shader %s, skipping rest...",
			color.Blue.Sprint("SHADER"),
			color.Yellow.Sprintf("0x%X", address),
		)
	}
	if len(instructions) != 0 {
		last := instructions[len(instructions)-1]
		shader.DwordLength = uint64(last.DwordOffset) + uint64(last.DwordLen)
	}

	// Build a control flow graph.
	if shader.Cfg, err = NewGcnShaderCfg(instructions); err != nil {
		return shader, err
	}
	shader.CodeHash, shader.Prefix = readShaderIdentity(address, shader.DwordLength)

	return shader, nil
}

// readShaderIdentity hashes a shader's code and copies its leading dwords.
func readShaderIdentity(address uintptr, dwordLength uint64) (uint64, [GcnShaderPrefixDwords]uint32) {
	var prefix [GcnShaderPrefixDwords]uint32
	code := unsafe.Slice((*uint32)(unsafe.Pointer(address)), dwordLength)
	copy(prefix[:], code)
	hash := fnv.New64a()
	hash.Write(unsafe.Slice((*byte)(unsafe.Pointer(address)), dwordLength*4))

	return hash.Sum64(), prefix
}

// MatchesMemory reports whether the guest still holds this shader's code at its address.
func (shader *GcnShader) MatchesMemory(stage GcnShaderStage) bool {
	if shader.Stage != stage {
		return false
	}
	count := min(uint64(GcnShaderPrefixDwords), shader.DwordLength)
	code := unsafe.Slice((*uint32)(unsafe.Pointer(shader.Address)), count)
	for i, word := range code {
		if word != shader.Prefix[i] {
			return false
		}
	}

	return true
}

func readShaderInstructions(stage GcnShaderStage, read func(uintptr) uint32) ([]spec.Instruction, bool, error) {
	// Scan at most GcnShaderMaxDwords; large uber shaders branch past 16 KiB.
	const limit = uintptr(GcnShaderMaxDwords)
	var instructions []spec.Instruction
	var furthestTarget uintptr
	for offset := uintptr(0); offset < limit; {
		word := read(offset)
		if word == GcnShaderEndProgramRaw {
			word = GcnShaderEndProgramStandard
		}
		length := GetEncodingDwordLen(word)
		if offset+uintptr(length) > limit {
			return instructions, false, fmt.Errorf("shader instruction exceeds scan limit at dword %#x", offset)
		}
		words := []uint32{word}
		for i := 1; i < length; i++ {
			words = append(words, read(offset+uintptr(i)))
		}
		instruction, err := NewInstruction(offset, NewEncoding(word), words)
		if err != nil {
			return instructions, false, newShaderDecodeError(stage, offset, word, instructions, read, err)
		}
		instructions = append(instructions, instruction)
		if instruction.IsBranchTerminator() && word != GcnShaderEndProgramStandard {
			target := instruction.BranchTargetDwordOffset()
			if target >= limit {
				return instructions, false, fmt.Errorf("shader branch target %#x exceeds scan limit", target)
			}
			furthestTarget = max(furthestTarget, target)
		}
		if stage == GcnShaderStageFetch && word == GcnShaderSetPcB64 {
			return instructions, true, nil
		}
		if word == GcnShaderEndProgramStandard && offset >= furthestTarget {
			return instructions, true, nil
		}
		offset += uintptr(length)
	}

	return instructions, false, nil
}
