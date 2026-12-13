package translation

import (
	"context"
	"fmt"
	"os"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/LamkasDev/cimgui-go-vulkan/backend"
	glfwvulkanbackend "github.com/LamkasDev/cimgui-go-vulkan/backend/glfwvulkan-backend"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	"github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
)

// GpuTranslator converts decoded DrawCalls into Vulkan commands.
type GpuTranslator struct {
	// WorkMutex excludes presentation copies from command recording, image
	// state changes and deferred surface destruction. Dependency polling must
	// release it so a pending flip can make its guest buffer available.
	WorkMutex sync.Mutex
	handles   *vulkan.VulkanHandles
	backend   backend.Backend[glfwvulkanbackend.GLFWWindowFlags]

	// Vulkan surfaces mirroring guest framebuffers.
	surfacesMutex sync.Mutex
	surfaces      map[uintptr]*vulkan.VulkanSurface

	// Render targets by the address of their HTILE/CMASK metadata.
	metadataSurfaces map[uintptr]metadataSurface

	// Pipeline layout shared across all draws.
	pipelineLayout vk.PipelineLayout

	// Descriptor sets: per-bind address translation sets, and one image
	// table per frame slot, allocated from imageTableCursor.
	globalDescriptorPool *vulkan.VulkanDescriptorPool2
	imageDescriptorPool  *vulkan.VulkanDescriptorPool2
	imageTableCursor     uint32
	imageTableOverflowed bool
	fallbackViews        [imageDimensionCount]vk.ImageView

	// Reused only while WorkMutex serializes resource binding. Store targets
	// retained for a later dispatch have separate storage.
	resourceBinding resourceBindingScratch

	// Binds resolved ahead of recording, and the resolution of binds the
	// render thread resolves itself outside a prefetch.
	resolvePrefetch resolvePrefetcher
	inlineResolved  resolvedBind

	// Recompiled SPIR-V shaders mirroring Liverpool.LoadedShaders.
	shadersMutex sync.Mutex
	shaders      map[common.SpirvShaderKey]*spirv.SpirvShader

	// VkShaderModules created from SPIR-V shaders, and the embedded helper
	// shaders emulating rect and quad lists.
	shaderModules            lockedCache[common.SpirvShaderKey, vk.ShaderModule]
	auxShaderModulesMutex    sync.Mutex
	rectlistTescShaderModule vk.ShaderModule
	rectlistTeseShaderModule vk.ShaderModule
	quadlistTescShaderModule vk.ShaderModule

	// Compiled graphics and compute pipelines, their driver cache kept
	// across runs, and per-draw framebuffers.
	pipelines          lockedCache[vulkan.GraphicsPipelineKey, vk.Pipeline]
	computePipelines   lockedCache[vulkan.ComputePipelineKey, vk.Pipeline]
	pipelineCacheStore pipelineCacheStore
	framebuffers       lockedCache[vulkan.FramebufferRequest, *vulkan.VulkanFramebuffer]

	// Caches for images, image views and samplers.
	imageGroupsMutex sync.Mutex
	imageGroups      map[uintptr]*vulkan.VulkanImageGroup
	imageGroupOrder  []uintptr // group addresses, ascending

	imageViewsMutex sync.Mutex
	imageViews      map[uint64]*vulkan.VulkanImageView

	samplers       lockedCache[samplerKey, vk.Sampler]
	defaultSampler vk.Sampler

	// Addresses of image descriptors already reported as unbindable.
	unbindableImages map[uintptr]struct{}

	// Zeroed host memory standing in for guest FMASK surfaces, by layout.
	zeroFmasks map[spirvStructs.ImageDescriptor]uintptr

	// Physical buffers for User Data snapshots.
	userDataBuffersMutex  sync.Mutex
	userDataBuffer        vk.Buffer
	userDataBufferMem     vk.DeviceMemory
	userDataBufferData    []byte
	userDataBufferAddress uint64
	userDataWriteOffset   uint32
	userDataOffsets       map[uint32]uint32

	// gdsBuffer backs the global data share (append/consume counters).
	gdsBuffer        vk.Buffer
	gdsBufferMem     vk.DeviceMemory
	gdsBufferAddress uint64

	// Command pool/buffer for this frame's GPU work.
	pool                  vk.CommandPool
	commandBuffer         *vulkan.VulkanCommandBuffer
	pendingCommandBuffers []*vulkan.VulkanCommandBuffer
	recordedDynamicState  dynamicStateCache

	// Dwords of deferred constant RAM dumps translated so far in this ring
	// work, by address. Scalar loads of later binds read these instead of
	// guest memory, which the GPU updates only when it reaches each dump.
	constRamShadow gpu.DwordBlocks

	// Batches submitted while translation continued, oldest first, and the
	// draws and dispatches recorded since the last such submission.
	earlyBatches     []vulkan.SubmittedBatch
	earlySubmitCount int

	// Guest frame whose budget rewind was last blocked, so it logs once.
	budgetRewindBlockedFrame uint64

	// Fence for signaling kernel.
	fenceChan    chan struct{}
	fenceMutex   sync.Mutex
	fencePending uint64

	// State of the command stream being translated; reset per ring work.
	translationState

	// Direct allocations for Option A translation, keyed by physical
	// offset, and their guest mappings, keyed by virtual address. Physical
	// offsets can collide with unrelated virtual addresses, so only the
	// mappings are searched by address.
	directAllocationsMutex   sync.Mutex
	directAllocations        map[uintptr]DirectAllocation
	directMappings           map[uintptr]DirectAllocation
	directAllocationLookup   directAllocationLookup
	framesInFlight           atomic.Int32 // Frames between translation and completed submission.
	addressTranslationRing   *vulkan.VulkanBufferRing
	addressTranslationOffset uint32

	// lastProcessedFrame tracks which guest frame surface lifetime state belongs to.
	lastProcessedFrame uint64
	currentGuestFrame  uint64

	// Debug dump state; debugDumpActive mirrors debugDumpEnabled for lock-free
	// checks on hot paths.
	debugDumpEnabled      bool
	debugDumpActive       atomic.Bool
	debugDumpFrame        uint64
	debugDumpLog          strings.Builder
	debugDumpShaders      map[common.SpirvShaderKey]bool
	debugDumpMutex        sync.Mutex
	failureDumpEnabled    bool
	failureStreams        []*gpu.LiverpoolCommandStream
	failureProgressBuffer vk.Buffer
	failureProgressMemory vk.DeviceMemory
	failureProgressData   []byte
	failureProgressLabels []string

	// Z-pass counting for PIXEL_PIPE_STAT_DUMP; see gpu_translator_zpass.go.
	zpass zpassCounter
}

// translationState is the chronological state that commands of a stream
// leave behind for the commands after them.
type translationState struct {
	// Bound render targets; activeSurface is color target 0.
	activeSurface       *vulkan.VulkanSurface
	activeColorSurfaces [8]*vulkan.VulkanSurface
	activeDepthSurface  *vulkan.VulkanSurface

	// The open dynamic render pass and its bound pipeline. The serial
	// counts passes begun, so a snapshot of the last pipeline bind is only
	// reused inside the pass it was recorded in.
	insideRenderPass   bool
	activeRenderingKey renderingKey
	activePipeline     vk.Pipeline
	renderPassSerial   uint64
	lastPipelineBind   pipelineBindSnapshot
	lastImageTable     imageTableSnapshot

	// Shaders from the last resource binding.
	activeVertexShader   boundShader
	activeFragmentShader boundShader
	activeGeometryShader boundShader
	activeComputeShader  boundShader

	// The bound compute shader's raw surface copy, recorded by its dispatches
	// as an image copy instead.
	pendingRawCopy *rawImageCopy

	// Set by a dispatch's closing barrier until other GPU work is recorded;
	// a following dispatch then needs no opening barrier.
	computeWritesVisible bool

	// Whether the bound vertex or fragment shaders store to memory or
	// storage images, and whether a draw did since the last full barrier.
	// Other writes are ordered by barriers recorded with them, so only
	// these need the barrier of a wait on an earlier end-of-shader label.
	activeGraphicsStores  bool
	graphicsWritesPending bool

	// Dwords of deferred WRITE_DATA writes translated so far in this ring
	// work, by address. They reach guest memory only when their command
	// buffer completes, so waits on them are resolved against these.
	pendingWrites map[uintptr]uint32

	// Image table bases of the last bind of each stage range.
	activeImageBases imageTableBases

	// Storage R/B swap masks of the last bind of each stage range.
	activeStorageSwapMasks imageTableBases

	// Address translation region bases of the last bind, per stage range.
	activeTranslationBases imageTableBases

	// Images the bound compute shader writes through image or buffer stores.
	activeComputeStoreTargets       []*vulkan.VulkanImageView
	activeComputeStoreBufferTargets []*vulkan.VulkanImage

	// Registers from the last pipeline and dynamic state binds.
	activeVteControl           uint32
	activeClipControl          uint32
	activePrimType             uint32
	activeCbMode               uint32
	activeColorExportSwapMask  uint32
	activeColorExportAlphaMask uint32
	activeColorTargetMask      reg.CbTargetMask
	activeDynamicState         *gpu.LiverpoolSetDynamicState
}

// boundShader is a translated shader with the key it is cached under.
type boundShader struct {
	shader *spirv.SpirvShader
	key    common.SpirvShaderKey
}

// NewGpuTranslator creates a GpuTranslator with its buffers, descriptor pools
// and memory hooks, and starts its memory sync worker.
func NewGpuTranslator(handles *vulkan.VulkanHandles, bknd backend.Backend[glfwvulkanbackend.GLFWWindowFlags]) (*GpuTranslator, error) {
	t := &GpuTranslator{
		failureDumpEnabled: os.Getenv("SHARKIE_GPU_FAILURE_DUMP") == "1",
		handles:            handles,
		backend:            bknd,

		surfaces:          map[uintptr]*vulkan.VulkanSurface{},
		metadataSurfaces:  map[uintptr]metadataSurface{},
		shaders:           map[common.SpirvShaderKey]*spirv.SpirvShader{},
		shaderModules:     newLockedCache[common.SpirvShaderKey, vk.ShaderModule](),
		pipelines:         newLockedCache[vulkan.GraphicsPipelineKey, vk.Pipeline](),
		computePipelines:  newLockedCache[vulkan.ComputePipelineKey, vk.Pipeline](),
		framebuffers:      newLockedCache[vulkan.FramebufferRequest, *vulkan.VulkanFramebuffer](),
		imageGroups:       map[uintptr]*vulkan.VulkanImageGroup{},
		imageViews:        map[uint64]*vulkan.VulkanImageView{},
		samplers:          newLockedCache[samplerKey, vk.Sampler](),
		unbindableImages:  map[uintptr]struct{}{},
		zeroFmasks:        map[spirvStructs.ImageDescriptor]uintptr{},
		userDataOffsets:   map[uint32]uint32{},
		directAllocations: map[uintptr]DirectAllocation{},
		directMappings:    map[uintptr]DirectAllocation{},

		fenceChan: make(chan struct{}),
	}
	close(t.fenceChan)

	var err error
	if t.pool, err = vulkan.CreateCommandPool(t.handles); err != nil {
		return nil, fmt.Errorf("GpuTranslator: command pool: %w", err)
	}
	if err = t.createHostBuffers(); err != nil {
		return nil, err
	}
	if err = t.createGdsBuffer(); err != nil {
		return nil, err
	}
	if err = t.createDescriptorPools(); err != nil {
		return nil, err
	}
	t.installDirectMemoryHooks()

	go pprof.Do(context.Background(), pprof.Labels("name", "MemorySyncWorker"), func(ctx context.Context) {
		t.memorySyncWorker()
	})

	return t, nil
}

// createHostBuffers allocates the host-visible user data, failure progress
// and address translation buffers.
func (t *GpuTranslator) createHostBuffers() error {
	hostVisible := vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit | vk.MemoryPropertyHostCoherentBit)
	userDataSize := vk.DeviceSize(spirvStructs.UserDataBufferSize)
	buffer, memory, err := vulkan.AllocateBuffer(t.handles, userDataSize,
		vk.BufferUsageFlags(vk.BufferUsageShaderDeviceAddressBit|vk.BufferUsageUniformBufferBit), hostVisible, vulkan.MemoryPriorityHostStaging)
	if err != nil {
		return fmt.Errorf("GpuTranslator: user data buffer: %w", err)
	}
	t.userDataBuffer, t.userDataBufferMem = buffer, memory
	t.userDataBufferData = t.handles.MapMemory(memory, userDataSize)
	t.userDataBufferAddress = t.GetBufferAddress(buffer)

	// The progress marker is only read after a failed submission.
	if t.failureDumpEnabled && os.Getenv("SHARKIE_GPU_PROGRESS") == "1" {
		t.failureProgressBuffer, t.failureProgressMemory, err = vulkan.AllocateBuffer(t.handles, 4,
			vk.BufferUsageFlags(vk.BufferUsageTransferDstBit), hostVisible, vulkan.MemoryPriorityHostStaging)
		if err != nil {
			return fmt.Errorf("GpuTranslator: failure progress buffer: %w", err)
		}
		t.failureProgressData = t.handles.MapMemory(t.failureProgressMemory, 4)
	}

	if err = t.zpass.create(t.handles); err != nil {
		return fmt.Errorf("GpuTranslator: z-pass counter: %w", err)
	}

	t.addressTranslationRing, err = vulkan.CreateBufferRing(t.handles, 6,
		vk.DeviceSize(spirvStructs.AddressTranslationBufferSize),
		vk.BufferUsageFlags(vk.BufferUsageStorageBufferBit), hostVisible)
	if err != nil {
		return fmt.Errorf("GpuTranslator: address translation ring: %w", err)
	}

	return nil
}

// Destroy waits for the device to idle and frees all Vulkan resources.
func (t *GpuTranslator) Destroy() {
	device := t.handles.Device
	vk.DeviceWaitIdle(device)
	t.globalDescriptorPool.Destroy(t.handles)
	t.imageDescriptorPool.Destroy(t.handles)
	t.handles.FlushDeferredDestruction()
	t.destroyImages()
	t.destroyPipelines()
	t.destroyPipelineCache()
	t.destroyBuffers()
	if t.pool != vk.NullCommandPool {
		vk.DestroyCommandPool(device, t.pool, nil)
	}
	t.handles.FencePool.Destroy(t.handles)
}

// destroyImages frees every cached surface, image view and image.
func (t *GpuTranslator) destroyImages() {
	device := t.handles.Device
	t.surfacesMutex.Lock()
	for _, surface := range t.surfaces {
		surface.Destroy(device)
	}
	t.surfacesMutex.Unlock()

	t.imageViewsMutex.Lock()
	for _, view := range t.imageViews {
		view.Destroy(device)
	}
	t.imageViewsMutex.Unlock()

	t.imageGroupsMutex.Lock()
	for _, group := range t.imageGroups {
		for _, image := range group.Images {
			image.Destroy(device)
		}
	}
	t.imageGroupsMutex.Unlock()
}

// destroyPipelines frees every cached pipeline, shader module and the
// shared pipeline layout.
func (t *GpuTranslator) destroyPipelines() {
	device := t.handles.Device
	destroyPipeline := func(pipeline vk.Pipeline) { vk.DestroyPipeline(device, pipeline, nil) }
	t.pipelines.each(destroyPipeline)
	t.computePipelines.each(destroyPipeline)
	t.shaderModules.each(func(module vk.ShaderModule) { vk.DestroyShaderModule(device, module, nil) })

	t.auxShaderModulesMutex.Lock()
	for _, module := range []*vk.ShaderModule{&t.rectlistTescShaderModule, &t.rectlistTeseShaderModule, &t.quadlistTescShaderModule} {
		if *module != vk.NullShaderModule {
			vk.DestroyShaderModule(device, *module, nil)
			*module = vk.NullShaderModule
		}
	}
	t.auxShaderModulesMutex.Unlock()

	if t.pipelineLayout != vk.NullPipelineLayout {
		vk.DestroyPipelineLayout(device, t.pipelineLayout, nil)
	}
}

// destroyBuffers frees the host buffers and every direct allocation.
func (t *GpuTranslator) destroyBuffers() {
	device := t.handles.Device
	t.zpass.destroy(device)
	t.destroyGdsBuffer()
	if t.failureProgressBuffer != vk.NullBuffer {
		vk.UnmapMemory(device, t.failureProgressMemory)
		vk.DestroyBuffer(device, t.failureProgressBuffer, nil)
		vk.FreeMemory(device, t.failureProgressMemory, nil)
	}

	t.userDataBuffersMutex.Lock()
	if t.userDataBuffer != vk.NullBuffer {
		vk.DestroyBuffer(device, t.userDataBuffer, nil)
		vk.FreeMemory(device, t.userDataBufferMem, nil)
	}
	t.userDataBuffersMutex.Unlock()

	if t.addressTranslationRing != nil {
		t.addressTranslationRing.Destroy(device)
		t.addressTranslationRing = nil
	}

	// Each buffer has one physical entry; its mappings only alias it.
	t.directAllocationsMutex.Lock()
	for _, alloc := range t.directAllocations {
		vk.DestroyBuffer(device, alloc.Buffer, nil)
		vk.FreeMemory(device, alloc.Memory, nil)
	}
	t.directAllocations = map[uintptr]DirectAllocation{}
	t.directMappings = map[uintptr]DirectAllocation{}
	t.directAllocationsMutex.Unlock()
}
