package gpu

import (
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	"github.com/cespare/xxhash"
	"unsafe"
)

type LiverpoolCommandType int

const (
	LiverpoolCommandTypeDraw LiverpoolCommandType = iota
	LiverpoolCommandTypeDispatch
	LiverpoolCommandTypeDmaCopy
	LiverpoolCommandTypeBindPipeline
	LiverpoolCommandTypeBindComputePipeline
	LiverpoolCommandTypeBindResources
	LiverpoolCommandTypeSetDynamicState
	LiverpoolCommandTypeWriteData
	LiverpoolCommandTypeWaitRegMemory
	LiverpoolCommandTypeFlip
	LiverpoolCommandTypeConstRamDump
	LiverpoolCommandTypeZpassDump
)

type LiverpoolCommand struct {
	Type  LiverpoolCommandType
	Index uint32
}

type LiverpoolCommandStream struct {
	Name         string
	CommandIndex int

	Commands         []LiverpoolCommand
	Pipelines        []LiverpoolBindPipeline
	ComputePipelines []LiverpoolBindComputePipeline
	BindResources    []LiverpoolBindResources
	DynamicStates    []LiverpoolSetDynamicState
	Draws            []LiverpoolDraw
	Dispatches       []LiverpoolDispatch
	DmaCopies        []LiverpoolDmaCopy
	WriteDatas       []LiverpoolWriteData
	WaitRegMems      []LiverpoolWaitRegMemory
	ConstRamDumps    []LiverpoolConstRamDump
	ZpassDumps       []LiverpoolZpassDump

	PipelinesMap        map[uint64]uint32
	ComputePipelinesMap map[uint64]uint32
	BindResourcesMap    map[uint64]uint32
	DynamicStatesMap    map[uint64]uint32
	DrawsMap            map[uint64]uint32
	DispatchesMap       map[uint64]uint32
	DmaCopiesMap        map[uint64]uint32
	WriteDatasMap       map[uint64]uint32
	WaitRegMemsMap      map[uint64]uint32
}

func NewLiverpoolCommandStream(name string) *LiverpoolCommandStream {
	return &LiverpoolCommandStream{
		Name: name,

		Commands:         []LiverpoolCommand{},
		Pipelines:        []LiverpoolBindPipeline{},
		ComputePipelines: []LiverpoolBindComputePipeline{},
		BindResources:    []LiverpoolBindResources{},
		DynamicStates:    []LiverpoolSetDynamicState{},
		Draws:            []LiverpoolDraw{},
		Dispatches:       []LiverpoolDispatch{},
		DmaCopies:        []LiverpoolDmaCopy{},
		WriteDatas:       []LiverpoolWriteData{},
		WaitRegMems:      []LiverpoolWaitRegMemory{},
		ConstRamDumps:    []LiverpoolConstRamDump{},
		ZpassDumps:       []LiverpoolZpassDump{},

		PipelinesMap:        map[uint64]uint32{},
		ComputePipelinesMap: map[uint64]uint32{},
		BindResourcesMap:    map[uint64]uint32{},
		DynamicStatesMap:    map[uint64]uint32{},
		DrawsMap:            map[uint64]uint32{},
		DispatchesMap:       map[uint64]uint32{},
		DmaCopiesMap:        map[uint64]uint32{},
		WriteDatasMap:       map[uint64]uint32{},
		WaitRegMemsMap:      map[uint64]uint32{},
	}
}

func (s *LiverpoolCommandStream) Reset() {
	s.CommandIndex = 0
	clear(s.BindResources)
	clear(s.WriteDatas)
	clear(s.ConstRamDumps)
	s.Commands = s.Commands[:0]
	s.Pipelines = s.Pipelines[:0]
	s.ComputePipelines = s.ComputePipelines[:0]
	s.BindResources = s.BindResources[:0]
	s.DynamicStates = s.DynamicStates[:0]
	s.Draws = s.Draws[:0]
	s.Dispatches = s.Dispatches[:0]
	s.DmaCopies = s.DmaCopies[:0]
	s.WriteDatas = s.WriteDatas[:0]
	s.WaitRegMems = s.WaitRegMems[:0]
	s.ConstRamDumps = s.ConstRamDumps[:0]
	s.ZpassDumps = s.ZpassDumps[:0]

	clear(s.PipelinesMap)
	clear(s.ComputePipelinesMap)
	clear(s.BindResourcesMap)
	clear(s.DynamicStatesMap)
	clear(s.DrawsMap)
	clear(s.DispatchesMap)
	clear(s.DmaCopiesMap)
	clear(s.WriteDatasMap)
	clear(s.WaitRegMemsMap)
}

type LiverpoolBindResources struct {
	// Pointers to parsed shader programs.
	VertexShader   *GcnShader
	FragmentShader *GcnShader
	HullShader     *GcnShader
	EvalShader     *GcnShader
	GeometryShader *GcnShader
	ComputeShader  *GcnShader

	LiverpoolBindResourcesInternal
}

// Hash identifies the walk-time resource state for stream deduplication. The
// translator fills the context slices later, so they never take part.
func (z *LiverpoolBindResources) Hash() uint64 {
	state := z.LiverpoolBindResourcesInternal
	state.VertexContext.MubufFormats = nil
	state.VertexContext.FetchShaderInstructions = nil
	state.FragmentContext.MubufFormats = nil
	state.ComputeContext.MubufFormats = nil

	return hashValueBytes(&state)
}

type LiverpoolBindComputePipeline struct {
	LiverpoolBindComputePipelineInternal
}

func (z *LiverpoolBindComputePipeline) Hash() uint64 {
	var scratch [1]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

type LiverpoolBindPipeline struct {
	LiverpoolBindPipelineInternal
}

// Hash identifies the pipeline state for stream deduplication.
func (z *LiverpoolBindPipeline) Hash() uint64 {
	return hashValueBytes(&z.LiverpoolBindPipelineInternal)
}

type LiverpoolSetDynamicState struct {
	LiverpoolSetDynamicStateInternal
}

// Hash identifies the dynamic state for stream deduplication.
func (z *LiverpoolSetDynamicState) Hash() uint64 {
	return hashValueBytes(&z.LiverpoolSetDynamicStateInternal)
}

type LiverpoolDraw struct {
	LiverpoolDrawInternal
}

// Hash identifies the draw parameters for stream deduplication.
func (z *LiverpoolDraw) Hash() uint64 {
	return hashValueBytes(&z.LiverpoolDrawInternal)
}

type LiverpoolDispatch struct {
	LiverpoolDispatchInternal
}

func (z *LiverpoolDispatch) Hash() uint64 {
	var scratch [128]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

type LiverpoolDmaCopy struct {
	LiverpoolDmaCopyInternal
}

func (z *LiverpoolDmaCopy) Hash() uint64 {
	var scratch [32]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

type LiverpoolWaitRegMemory struct {
	LiverpoolWaitRegMemoryInternal
}

func (z *LiverpoolWaitRegMemory) Hash() uint64 {
	var scratch [64]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

type LiverpoolWriteData struct {
	LiverpoolWriteDataInternal
}

func (z *LiverpoolWriteData) Hash() uint64 {
	var scratch [256]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

// LiverpoolConstRamDump is a constant RAM dump over memory that an earlier
// draw of the same walk still reads, so it must be applied in draw order.
type LiverpoolConstRamDump struct {
	Address uintptr
	Data    []uint32
}

// LiverpoolZpassDump is a PIXEL_PIPE_STAT_DUMP event: every DB writes its
// running z-pass sample counter, with the valid bit set, to Address.
type LiverpoolZpassDump struct {
	Address uintptr
}

// hashValueBytes hashes a value's memory. Callers pass values built from
// zeroed literals, so padding bytes are zero and equal states hash equally;
// pointer and slice fields would hash by address and must be cleared first.
func hashValueBytes[T any](value *T) uint64 {
	return xxhash.Sum64(unsafe.Slice((*byte)(unsafe.Pointer(value)), unsafe.Sizeof(*value)))
}
