package gcn

import (
	"fmt"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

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
	Stage       GcnShaderStage
	Address     uintptr
	DwordLength uint64
	Cfg         GcnShaderCfg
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

	return shader, nil
}

func readShaderInstructions(stage GcnShaderStage, read func(uintptr) uint32) ([]spec.Instruction, bool, error) {
	// Retain the existing 16 KiB shader scan limit.
	const limit = uintptr(GcnShaderMaxDwords / 4)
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
			return instructions, false, err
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
