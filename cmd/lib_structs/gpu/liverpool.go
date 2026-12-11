// Package gpu contains structs to emulate the AMD Liverpool GPU.
package gpu

import (
	"sync"
	"sync/atomic"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gpu/pm4"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/video"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

var GlobalLiverpool *Liverpool

// Liverpool keeps state of the AMD Liverpool GPU.
type Liverpool struct {
	FrameNumber uint64

	StateMutex     sync.Mutex
	Registers      LiverpoolRegisters
	DrawState      LiverpoolDrawState
	ConstRam       LiverpoolConstRam
	constantEngine constantEngineState
	constRamDumps  constRamDumpTracker

	// indirectDepth and indirectChained track nested INDIRECT_BUFFER walks.
	indirectDepth   int
	indirectChained bool

	ShadersMutex  sync.Mutex
	LoadedShaders map[uintptr]*GcnShader

	DisplaySurfacesMutex sync.Mutex
	DisplaySurfaces      map[uintptr]*LiverpoolDisplaySurface
	PM4Handlers          [256]PM4Handler

	OnRegisterDisplaySurface func(address uintptr, attribute *VideoOutBufferAttribute)
	OnFlip                   func(flip *VideoOutFlip)

	UnfinishedSubmits    atomic.Int32
	OnRingWork           func(ringWork *RingWork)
	WaitOnFinishRingWork func()
}

type RingWork struct {
	GraphicsRing *LiverpoolCommandRing
	ComputeRing  *LiverpoolCommandRing
	Ordered      []OrderedIndirectBuffer
}

func NewLiverpool() *Liverpool {
	l := &Liverpool{
		StateMutex: sync.Mutex{},

		ShadersMutex:  sync.Mutex{},
		LoadedShaders: map[uintptr]*GcnShader{},

		DisplaySurfaces: map[uintptr]*LiverpoolDisplaySurface{},
	}
	l.Registers.SetDefaults()
	l.SetupPM4Handlers()
	irq.GlobalInterruptHandler.Register(irq.InterruptIdGpuIdle, func(id irq.InterruptId) {
		l.UnfinishedSubmits.Add(-1)
	})

	return l
}

// RegisterDisplaySurface records a video-out buffer and notifies the renderer.
func (l *Liverpool) RegisterDisplaySurface(address uintptr, attribute *VideoOutBufferAttribute, attributeIndex uint32) {
	l.DisplaySurfacesMutex.Lock()
	l.DisplaySurfaces[address] = &LiverpoolDisplaySurface{
		GpuAddress:     address,
		PixelFormat:    attribute.PixelFormat,
		TilingMode:     attribute.TilingMode,
		Width:          attribute.Width,
		Height:         attribute.Height,
		PitchPixels:    attribute.PitchInPixel,
		AttributeIndex: attributeIndex,
	}
	l.DisplaySurfacesMutex.Unlock()
	if l.OnRegisterDisplaySurface != nil {
		l.OnRegisterDisplaySurface(address, attribute)
	}
}

// GetDisplaySurface returns the video-out buffer registered at address.
func (l *Liverpool) GetDisplaySurface(address uintptr) (LiverpoolDisplaySurface, bool) {
	l.DisplaySurfacesMutex.Lock()
	defer l.DisplaySurfacesMutex.Unlock()
	surface, ok := l.DisplaySurfaces[address]
	if !ok {
		return LiverpoolDisplaySurface{}, false
	}

	return *surface, true
}

func (l *Liverpool) SubmitCommandBuffers(indirectBuffers []PM4IndirectBuffer) {
	ringWork := &RingWork{
		GraphicsRing: &LiverpoolCommandRing{},
		ComputeRing:  &LiverpoolCommandRing{},
	}
	for _, indirectBuffer := range indirectBuffers {
		opcode := (indirectBuffer.Header >> 8) & 0xFF
		switch opcode {
		case PM4_IT_INDIRECT_BUFFER:
			ringWork.GraphicsRing.Pending = append(ringWork.GraphicsRing.Pending, indirectBuffer)
			ringWork.Ordered = append(ringWork.Ordered, OrderedIndirectBuffer{RingName: "GFX", Buffer: indirectBuffer})
		case PM4_IT_INDIRECT_BUFFER_CNST:
			ringWork.ComputeRing.Pending = append(ringWork.ComputeRing.Pending, indirectBuffer)
			ringWork.Ordered = append(ringWork.Ordered, OrderedIndirectBuffer{RingName: "COM", Buffer: indirectBuffer})
		default:
			continue
		}
	}
	l.UnfinishedSubmits.Add(1)
	l.OnRingWork(ringWork)
}

// TODO: we'll need to sync multiple threads trying to submit at same time.
func (l *Liverpool) WaitIdleStart() {
	/* if l.UnfinishedSubmits >= 0 {
		l.WaitOnFinishRingWork()
	} */
}

func (l *Liverpool) WaitIdleFinish() {
	// The completion fence owns outstanding-work tracking. The submission
	// counter must never allow the guest to reuse unfinished command buffers.
	l.WaitOnFinishRingWork()
}

func (l *Liverpool) GetShader(stage GcnShaderStage, address uintptr) *GcnShader {
	// Get already loaded shader.
	l.ShadersMutex.Lock()
	shader, ok := l.LoadedShaders[address]
	l.ShadersMutex.Unlock()
	if ok && shader.MatchesMemory(stage) {
		return shader
	}

	// Load the shader.
	l.ShadersMutex.Lock()
	shader, err := NewGcnShader(stage, address)
	if err != nil {
		panic(err)
	}
	if logger.LogShaders {
		logger.Printf("[%s] Loaded %s shader %s of %s bytes...\n",
			color.Blue.Sprint("SHADER"),
			color.Blue.Sprint(stage),
			color.Yellow.Sprintf("0x%X", address),
			color.Green.Sprint(shader.DwordLength*4),
		)
	}
	if err = l.DumpShaderOnce(shader); err != nil {
		panic(err)
	}
	l.LoadedShaders[address] = shader
	l.ShadersMutex.Unlock()

	return shader
}

func SetupLiverpool() {
	GlobalLiverpool = NewLiverpool()
}
