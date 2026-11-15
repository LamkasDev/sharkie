package translation

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/LamkasDev/cimgui-go-vulkan/backend"
	glfwvulkanbackend "github.com/LamkasDev/cimgui-go-vulkan/backend/glfwvulkan-backend"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/reg"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/irq"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	"github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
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

	// Descriptor sets.
	globalDescriptorPool *vulkan.VulkanDescriptorPool2
	imageDescriptorPool  *vulkan.VulkanDescriptorPool2

	// Reused only while WorkMutex serializes resource binding. Store targets
	// retained for a later dispatch have separate storage.
	resourceBinding resourceBindingScratch

	// Recompiled SPIR-V shaders mirroring Liverpool.LoadedShaders.
	shadersMutex sync.Mutex
	shaders      map[common.SpirvShaderKey]*spirv.SpirvShader

	// VkShaderModules created from SPIR-V shaders.
	shaderModulesMutex       sync.Mutex
	shaderModules            map[common.SpirvShaderKey]vk.ShaderModule
	rectlistTescShaderModule vk.ShaderModule
	rectlistTeseShaderModule vk.ShaderModule
	quadlistTescShaderModule vk.ShaderModule

	// Per-draw compiled pipelines.
	pipelinesMutex sync.Mutex
	pipelines      map[vulkan.GraphicsPipelineKey]vk.Pipeline

	// Per-dispatch compiled compute pipelines.
	computePipelinesMutex sync.Mutex
	computePipelines      map[vulkan.ComputePipelineKey]vk.Pipeline

	// Per-draw framebuffers.
	framebuffersMutex sync.Mutex
	framebuffers      map[vulkan.FramebufferRequest]*vulkan.VulkanFramebuffer

	// Caches for images, image views and samplers.
	imageGroupsMutex sync.Mutex
	imageGroups      map[uintptr]*vulkan.VulkanImageGroup

	imageViewsMutex sync.Mutex
	imageViews      map[uint64]*vulkan.VulkanImageView

	samplersMutex  sync.Mutex
	samplers       map[samplerKey]vk.Sampler
	defaultSampler vk.Sampler

	// Physical buffers for User Data snapshots.
	userDataBuffersMutex  sync.Mutex
	userDataBuffer        vk.Buffer
	userDataBufferMem     vk.DeviceMemory
	userDataBufferData    []byte
	userDataBufferAddress uint64
	userDataWriteOffset   uint32
	userDataOffsets       map[uint32]uint32

	// Command pool/buffer for this frame's GPU work.
	pool                  vk.CommandPool
	commandBuffer         *vulkan.VulkanCommandBuffer
	pendingCommandBuffers []*vulkan.VulkanCommandBuffer

	// Fence for signaling kernel.
	fenceChan    chan struct{}
	fenceMutex   sync.Mutex
	fencePending uint64

	// Active state for chronological stream processing.
	activeSurface                   *vulkan.VulkanSurface
	activeColorSurfaces             [8]*vulkan.VulkanSurface
	activeDepthSurface              *vulkan.VulkanSurface
	insideRenderPass                bool
	activeRenderingKey              renderingKey
	activePipeline                  vk.Pipeline
	activeFragmentShader            *spirv.SpirvShader
	activeGeometryShader            *spirv.SpirvShader
	activeComputeShader             *spirv.SpirvShader
	activeComputeStoreTargets       []*vulkan.VulkanImage
	activeComputeStoreBufferTargets []*vulkan.VulkanImage
	activeVertexShader              *spirv.SpirvShader
	activeVteControl                uint32
	activeClipControl               uint32
	activePrimType                  uint32
	activeCbMode                    uint32
	activeColorExportSwapMask       uint32
	activeColorExportAlphaMask      uint32
	activeColorTargetMask           reg.CbTargetMask
	activeClearWord0                uint32
	activeClearWord1                uint32
	activeCbFormat                  uint32
	activeCbNumFormat               uint32
	activeCbCompSwap                uint32
	activeDynamicState              *gpu.LiverpoolSetDynamicState
	recordedDynamicState            dynamicStateCache

	activeVertexShaderKey   common.SpirvShaderKey
	activeFragmentShaderKey common.SpirvShaderKey
	activeGeometryShaderKey common.SpirvShaderKey
	activeComputeShaderKey  common.SpirvShaderKey

	// Direct allocations for Option A translation.
	directAllocationsMutex   sync.Mutex
	directAllocations        map[uintptr]DirectAllocation
	directAllocationLookup   directAllocationLookup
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
}

// NewGpuTranslator creates a GpuTranslator, loads stub shaders and builds the stub pipeline layout.
func NewGpuTranslator(handles *vulkan.VulkanHandles, bknd backend.Backend[glfwvulkanbackend.GLFWWindowFlags]) (*GpuTranslator, error) {
	t := &GpuTranslator{
		failureDumpEnabled: os.Getenv("SHARKIE_GPU_FAILURE_DUMP") == "1",
		handles:            handles,
		backend:            bknd,

		surfacesMutex:    sync.Mutex{},
		surfaces:         map[uintptr]*vulkan.VulkanSurface{},
		metadataSurfaces: map[uintptr]metadataSurface{},

		shadersMutex:       sync.Mutex{},
		shaders:            map[common.SpirvShaderKey]*spirv.SpirvShader{},
		shaderModulesMutex: sync.Mutex{},
		shaderModules:      map[common.SpirvShaderKey]vk.ShaderModule{},

		pipelinesMutex: sync.Mutex{},
		pipelines:      map[vulkan.GraphicsPipelineKey]vk.Pipeline{},

		computePipelinesMutex: sync.Mutex{},
		computePipelines:      map[vulkan.ComputePipelineKey]vk.Pipeline{},

		framebuffersMutex: sync.Mutex{},
		framebuffers:      map[vulkan.FramebufferRequest]*vulkan.VulkanFramebuffer{},

		imageGroupsMutex: sync.Mutex{},
		imageGroups:      map[uintptr]*vulkan.VulkanImageGroup{},
		imageViewsMutex:  sync.Mutex{},
		imageViews:       map[uint64]*vulkan.VulkanImageView{},

		samplersMutex: sync.Mutex{},
		samplers:      map[samplerKey]vk.Sampler{},

		userDataBuffersMutex: sync.Mutex{},
		userDataOffsets:      map[uint32]uint32{},

		directAllocationsMutex: sync.Mutex{},
		directAllocations:      map[uintptr]DirectAllocation{},

		pendingCommandBuffers: []*vulkan.VulkanCommandBuffer{},

		fenceChan:  make(chan struct{}),
		fenceMutex: sync.Mutex{},
	}
	close(t.fenceChan)

	var err error
	t.pool, err = vulkan.CreateCommandPool(t.handles)
	if err != nil {
		return nil, fmt.Errorf("GpuTranslator: command pool: %w", err)
	}

	// Allocate user data buffer.
	userDataBuffer, userDataBufferMem, err := vulkan.AllocateBuffer(t.handles, vk.DeviceSize(spirvStructs.UserDataBufferSize),
		vk.BufferUsageFlags(vk.BufferUsageShaderDeviceAddressBit|vk.BufferUsageUniformBufferBit),
		vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit))
	if err != nil {
		return nil, fmt.Errorf("GpuTranslator: user data buffer: %w", err)
	}
	t.userDataBuffer = userDataBuffer
	t.userDataBufferMem = userDataBufferMem
	t.userDataBufferData = t.handles.MapMemory(t.userDataBufferMem, vk.DeviceSize(spirvStructs.UserDataBufferSize))
	t.userDataBufferAddress = t.GetBufferAddress(userDataBuffer)
	if t.failureDumpEnabled && os.Getenv("SHARKIE_GPU_PROGRESS") == "1" {
		t.failureProgressBuffer, t.failureProgressMemory, err = vulkan.AllocateBuffer(t.handles, 4,
			vk.BufferUsageFlags(vk.BufferUsageTransferDstBit),
			vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit))
		if err != nil {
			return nil, fmt.Errorf("GpuTranslator: failure progress buffer: %w", err)
		}
		t.failureProgressData = t.handles.MapMemory(t.failureProgressMemory, 4)
	}

	// Allocate SSBO for address translation.
	t.addressTranslationRing, err = vulkan.CreateBufferRing(
		t.handles, 6,
		vk.DeviceSize(spirvStructs.AddressTranslationBufferSize),
		vk.BufferUsageFlags(vk.BufferUsageStorageBufferBit),
		vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit),
	)
	if err != nil {
		return nil, err
	}

	// Setup hooks for dynamically allocating direct memory.
	HookAllocateMemoryVulkan = func(offset uintptr, length uint64) {
		t.directAllocationsMutex.Lock()
		defer t.directAllocationsMutex.Unlock()

		buffer, mem, err := vulkan.AllocateExternalBuffer(t.handles, vk.DeviceSize(length),
			vk.BufferUsageFlags(vk.BufferUsageShaderDeviceAddressBit|vk.BufferUsageStorageBufferBit|vk.BufferUsageVertexBufferBit|vk.BufferUsageIndexBufferBit|vk.BufferUsageTransferSrcBit|vk.BufferUsageTransferDstBit),
			vk.MemoryPropertyFlags(vk.MemoryPropertyHostVisibleBit|vk.MemoryPropertyHostCoherentBit|vk.MemoryPropertyHostCachedBit))
		if err != nil {
			panic(fmt.Errorf("GpuTranslator: allocate external buffer: %w", err))
		}

		t.setDirectAllocation(offset, DirectAllocation{
			Buffer:        buffer,
			Memory:        mem,
			DeviceAddress: t.GetBufferAddress(buffer),
			Length:        length,
		})
	}

	HookMapMemoryVulkan = func(addr uintptr, length uint64, offset uintptr) {
		t.directAllocationsMutex.Lock()
		defer t.directAllocationsMutex.Unlock()

		if alloc, ok := t.directAllocations[offset]; ok {
			var err error
			if runtime.GOOS == "windows" {
				err = MapVulkanMemory(addr, length, vulkan.GetMemoryWin32Handle(t.handles.Instance, t.handles.Device, alloc.Memory), 0)
			} else {
				err = MapVulkanMemory(addr, length, uintptr(vulkan.GetMemoryFd(t.handles.Instance, t.handles.Device, alloc.Memory)), 0)
			}
			if err != nil {
				panic(fmt.Errorf("GpuTranslator: map external buffer: %w", err))
			}
			if addr != offset {
				t.setDirectAllocation(addr, alloc)
				// Alias support (do not delete the original offset).
			}
		} else {
			fmt.Printf("GpuTranslator: HookMapMemoryVulkan failed to find direct allocation for offset 0x%X\n", offset)
		}
	}

	HookUnmapMemoryVulkan = func(addr uintptr) {
		t.directAllocationsMutex.Lock()
		defer t.directAllocationsMutex.Unlock()

		t.removeDirectAllocation(addr)
	}

	HookFreeMemoryVulkan = func(offset uintptr) {
		t.directAllocationsMutex.Lock()
		defer t.directAllocationsMutex.Unlock()

		if alloc, ok := t.directAllocations[offset]; ok {
			vk.DestroyBuffer(t.handles.Device, alloc.Buffer, nil)
			vk.FreeMemory(t.handles.Device, alloc.Memory, nil)
			t.removeDirectAllocation(offset)
		}
	}

	var globalDescriptorSetLayout, imageDescriptorSetLayout vk.DescriptorSetLayout
	t.pipelineLayout, globalDescriptorSetLayout, imageDescriptorSetLayout, err = vulkan.CreateStubPipelineLayout(t.handles)
	if err != nil {
		return nil, fmt.Errorf("GpuTranslator: pipeline layout: %w", err)
	}

	t.globalDescriptorPool, err = vulkan.CreateDescriptorPool2(t.handles, globalDescriptorSetLayout, []vk.DescriptorPoolSize{
		{
			Type:            vk.DescriptorTypeStorageBuffer,
			DescriptorCount: spirvStructs.MaxCommandsPerFrame,
		},
	}, spirvStructs.MaxCommandsPerFrame)
	if err != nil {
		return nil, fmt.Errorf("GpuTranslator: global descriptor pool: %w", err)
	}
	t.globalDescriptorPool.SetCopyTemplate([]vk.CopyDescriptorSet{
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.GlobalBindingAddressTranslation,
			DstBinding:      spirvStructs.GlobalBindingAddressTranslation,
			DescriptorCount: 1,
		},
	})

	t.imageDescriptorPool, err = vulkan.CreateDescriptorPool2(t.handles, imageDescriptorSetLayout, []vk.DescriptorPoolSize{
		{
			Type:            vk.DescriptorTypeCombinedImageSampler,
			DescriptorCount: spirvStructs.MaxSampleImageBindingsPerFrame,
		},
		{
			Type:            vk.DescriptorTypeStorageImage,
			DescriptorCount: spirvStructs.MaxStorageImageBindingsPerFrame,
		},
	}, spirvStructs.MaxSampleImageBindingsPerFrame)
	if err != nil {
		return nil, fmt.Errorf("GpuTranslator: image descriptor pool: %w", err)
	}
	t.imageDescriptorPool.SetCopyTemplate([]vk.CopyDescriptorSet{
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingSampledImages1D,
			DstBinding:      spirvStructs.ImageBindingSampledImages1D,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingStorageImages1D,
			DstBinding:      spirvStructs.ImageBindingStorageImages1D,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingSampledImages2D,
			DstBinding:      spirvStructs.ImageBindingSampledImages2D,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingStorageImages2D,
			DstBinding:      spirvStructs.ImageBindingStorageImages2D,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingSampledImages3D,
			DstBinding:      spirvStructs.ImageBindingSampledImages3D,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingStorageImages3D,
			DstBinding:      spirvStructs.ImageBindingStorageImages3D,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingSampledImages2DArray,
			DstBinding:      spirvStructs.ImageBindingSampledImages2DArray,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
		{
			SType:           vk.StructureTypeCopyDescriptorSet,
			SrcBinding:      spirvStructs.ImageBindingStorageImages2DArray,
			DstBinding:      spirvStructs.ImageBindingStorageImages2DArray,
			DescriptorCount: spirvStructs.MaxStaticBindings,
		},
	})

	t.activePipeline = vk.NullPipeline

	go pprof.Do(context.Background(), pprof.Labels("name", "MemorySyncWorker"), func(ctx context.Context) {
		t.memorySyncWorker()
	})

	return t, nil
}

// Destroy frees all Vulkan resources.
func (t *GpuTranslator) Destroy() {
	if t.failureProgressBuffer != vk.NullBuffer {
		vk.UnmapMemory(t.handles.Device, t.failureProgressMemory)
		vk.DestroyBuffer(t.handles.Device, t.failureProgressBuffer, nil)
		vk.FreeMemory(t.handles.Device, t.failureProgressMemory, nil)
	}
	vk.DeviceWaitIdle(t.handles.Device)
	t.globalDescriptorPool.Destroy(t.handles)
	t.imageDescriptorPool.Destroy(t.handles)
	t.handles.FlushDeferredDestruction()
	t.surfacesMutex.Lock()
	for _, s := range t.surfaces {
		s.Destroy(t.handles.Device)
	}
	t.surfacesMutex.Unlock()
	t.imageViewsMutex.Lock()
	for _, view := range t.imageViews {
		view.Destroy(t.handles.Device)
	}
	t.imageViewsMutex.Unlock()
	t.imageGroupsMutex.Lock()
	for _, group := range t.imageGroups {
		for _, image := range group.Images {
			image.Destroy(t.handles.Device)
		}
	}
	t.imageGroupsMutex.Unlock()
	t.pipelinesMutex.Lock()
	for _, p := range t.pipelines {
		vk.DestroyPipeline(t.handles.Device, p, nil)
	}
	t.pipelinesMutex.Unlock()
	t.computePipelinesMutex.Lock()
	for _, p := range t.computePipelines {
		vk.DestroyPipeline(t.handles.Device, p, nil)
	}
	t.computePipelinesMutex.Unlock()
	t.userDataBuffersMutex.Lock()
	if t.userDataBuffer != vk.NullBuffer {
		vk.DestroyBuffer(t.handles.Device, t.userDataBuffer, nil)
		vk.FreeMemory(t.handles.Device, t.userDataBufferMem, nil)
	}
	t.userDataBuffersMutex.Unlock()
	if t.rectlistTescShaderModule != vk.NullShaderModule {
		vk.DestroyShaderModule(t.handles.Device, t.rectlistTescShaderModule, nil)
		t.rectlistTescShaderModule = vk.NullShaderModule
	}
	if t.rectlistTeseShaderModule != vk.NullShaderModule {
		vk.DestroyShaderModule(t.handles.Device, t.rectlistTeseShaderModule, nil)
		t.rectlistTeseShaderModule = vk.NullShaderModule
	}
	if t.quadlistTescShaderModule != vk.NullShaderModule {
		vk.DestroyShaderModule(t.handles.Device, t.quadlistTescShaderModule, nil)
		t.quadlistTescShaderModule = vk.NullShaderModule
	}
	t.shaderModulesMutex.Lock()
	for _, m := range t.shaderModules {
		vk.DestroyShaderModule(t.handles.Device, m, nil)
	}
	t.shaderModulesMutex.Unlock()
	if t.pipelineLayout != vk.NullPipelineLayout {
		vk.DestroyPipelineLayout(t.handles.Device, t.pipelineLayout, nil)
	}
	if t.pool != vk.NullCommandPool {
		vk.DestroyCommandPool(t.handles.Device, t.pool, nil)
	}
	if t.addressTranslationRing != nil {
		t.addressTranslationRing.Destroy(t.handles.Device)
		t.addressTranslationRing = nil
	}
	t.directAllocationsMutex.Lock()
	for _, alloc := range t.directAllocations {
		vk.DestroyBuffer(t.handles.Device, alloc.Buffer, nil)
		vk.FreeMemory(t.handles.Device, alloc.Memory, nil)
	}
	t.directAllocationsMutex.Unlock()
	t.handles.FencePool.Destroy(t.handles)
}

func (t *GpuTranslator) ResetFrameState(frame uint64) {
	clear(t.failureProgressLabels)
	t.failureProgressLabels = t.failureProgressLabels[:0]
	clear(t.failureProgressData)
	clear(t.failureStreams)
	t.failureStreams = t.failureStreams[:0]
	t.currentGuestFrame = frame
	t.activeSurface = nil
	clear(t.activeColorSurfaces[:])
	t.activeDepthSurface = nil
	t.insideRenderPass = false
	t.activePipeline = vk.NullPipeline
	t.activeVteControl = 0
	t.activeClipControl = 0
	t.activePrimType = 0
	t.activeCbMode = 0
	t.activeColorExportSwapMask = 0
	t.activeColorExportAlphaMask = 0
	t.activeDynamicState = nil
	t.activeVertexShader = nil
	t.activeFragmentShader = nil
	t.activeGeometryShader = nil
	t.activeComputeShader = nil

	if frame != t.lastProcessedFrame {
		t.surfacesMutex.Lock()
		for _, surface := range t.surfaces {
			surface.FrameUsed = 0
			surface.DepthFrameUsed = 0
			surface.StencilFrameUsed = 0
		}
		t.surfacesMutex.Unlock()
		t.lastProcessedFrame = frame
	}
}

// Translate translates Liverpool draw/compute commands into Vulkan commands and returns the command buffer.
func (t *GpuTranslator) Translate(frame uint64, stream *gpu.LiverpoolCommandStream) {
	if t.failureDumpEnabled {
		t.failureStreams = append(t.failureStreams, stream)
	}
	remaining := len(stream.Commands) - stream.CommandIndex
	if remaining == 0 {
		return
	}

	// Process command stream.
	if logger.LogRenderer {
		logger.Printf("[%s] processing %s remaining commands in %s stream.\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Green.Sprint(remaining),
			color.Blue.Sprint(stream.Name),
		)
	}
	for stream.CommandIndex < len(stream.Commands) {
		command := stream.Commands[stream.CommandIndex]
		switch command.Type {
		case gpu.LiverpoolCommandTypeWriteData, gpu.LiverpoolCommandTypeWaitRegMemory, gpu.LiverpoolCommandTypeFlip:
			// These only add dependencies or completion callbacks.
		default:
			t.ensureGpuCommandBuffer()
		}
		switch command.Type {
		case gpu.LiverpoolCommandTypeDraw:
			t.Draw(frame, &stream.Draws[command.Index])
		case gpu.LiverpoolCommandTypeDispatch:
			t.Dispatch(frame, &stream.Dispatches[command.Index])
		case gpu.LiverpoolCommandTypeDmaCopy:
			t.DmaCopy(frame, &stream.DmaCopies[command.Index])
		case gpu.LiverpoolCommandTypeBindPipeline:
			t.RecordBindPipelineDebug(&stream.Pipelines[command.Index])
			t.BindPipeline(frame, &stream.Pipelines[command.Index])
		case gpu.LiverpoolCommandTypeBindResources:
			t.BindResources(frame, &stream.BindResources[command.Index])
		case gpu.LiverpoolCommandTypeBindComputePipeline:
			t.BindComputePipeline(frame, &stream.ComputePipelines[command.Index])
		case gpu.LiverpoolCommandTypeSetDynamicState:
			t.RecordDynamicStateDebug(&stream.DynamicStates[command.Index])
			t.SetDynamicState(&stream.DynamicStates[command.Index])
		case gpu.LiverpoolCommandTypeWriteData:
			t.WriteData(&stream.WriteDatas[command.Index])
		case gpu.LiverpoolCommandTypeWaitRegMemory:
			t.WaitRegMemory(&stream.WaitRegMems[command.Index])
		case gpu.LiverpoolCommandTypeFlip:
			t.commandBuffer.OnComplete = append(t.commandBuffer.OnComplete, func() {
				irq.GlobalInterruptHandler.Signal(irq.InterruptIdGraphicsFlip)
			})
		}
		stream.CommandIndex++
	}
}

func (t *GpuTranslator) BeforeTranslate() {
	if t.currentGuestFrame == 0 {
		t.ensureGpuCommandBuffer()
		if err := t.createDummyTextures(); err != nil {
			panic(err)
		}
	}
	t.globalDescriptorPool.Reset(t.currentGuestFrame)
	t.imageDescriptorPool.Reset(t.currentGuestFrame)
	vulkan.ResetDetilePipelines(t.currentGuestFrame)
	t.addressTranslationOffset = 0
	t.resetUserData()
}

func (t *GpuTranslator) StartCommandBuffer() {
	t.recordedDynamicState = dynamicStateCache{}
	t.commandBuffer = &vulkan.VulkanCommandBuffer{Pool: t.pool, HostOnly: true}
}

func (t *GpuTranslator) ensureGpuCommandBuffer() {
	if !t.commandBuffer.HostOnly {
		return
	}
	previous := t.commandBuffer
	var err error
	t.commandBuffer, err = vulkan.CreateCommandBufferFromPool(t.handles, t.pool)
	if err != nil {
		panic(err)
	}
	t.commandBuffer.Dependencies = previous.Dependencies
	t.commandBuffer.OnComplete = previous.OnComplete
	t.commandBuffer.BeforeOutsideRenderPass = t.EndRenderPass
	vk.BeginCommandBuffer(t.commandBuffer.CommandBuffer, &vk.CommandBufferBeginInfo{
		SType: vk.StructureTypeCommandBufferBeginInfo,
		Flags: vk.CommandBufferUsageFlags(vk.CommandBufferUsageOneTimeSubmitBit),
	})
}

func (t *GpuTranslator) EndRenderPass() {
	if t.insideRenderPass {
		vulkan.CmdEndRendering(t.handles.Instance, t.commandBuffer.CommandBuffer)
		t.insideRenderPass = false
		t.activePipeline = vk.NullPipeline
	}
}

func (t *GpuTranslator) EndCommandBuffer() {
	if t.commandBuffer == nil {
		return
	}
	t.EndRenderPass()
	if !t.commandBuffer.HostOnly {
		t.commandBuffer.End(t.handles)
	}
	t.pendingCommandBuffers = append(t.pendingCommandBuffers, t.commandBuffer)
	t.commandBuffer = nil
}

func (t *GpuTranslator) FlushCommandBuffers() bool {
	t.WorkMutex.Lock()
	defer t.WorkMutex.Unlock()
	for _, commandBuffer := range t.pendingCommandBuffers {
		if commandBuffer.Submitted {
			continue
		}
		if !commandBuffer.CanSubmit(t.currentGuestFrame) {
			return false
		}
		if err := commandBuffer.SubmitAndWait(t.handles.GraphicsQueue, t.handles, t.currentGuestFrame); err != nil {
			t.dumpFailedSubmission(err)
			panic(err)
		}
		commandBuffer.Submitted = true
	}
	for _, commandBuffer := range t.pendingCommandBuffers {
		commandBuffer.Destroy(t.handles)
	}

	return true
}

func (t *GpuTranslator) SubmitCommandBuffers() {
	for !t.FlushCommandBuffers() {
		runtime.Gosched()
	}
	t.pendingCommandBuffers = []*vulkan.VulkanCommandBuffer{}
}

func (t *GpuTranslator) WaitOnFence() {
	t.fenceMutex.Lock()
	fenceChan := t.fenceChan
	t.fenceMutex.Unlock()
	<-fenceChan
}

func (t *GpuTranslator) SignalFence() {
	t.fenceMutex.Lock()
	defer t.fenceMutex.Unlock()
	if t.fencePending > 0 {
		t.fencePending--
	}
	if t.fencePending != 0 {
		return
	}
	select {
	case <-t.fenceChan:
	default:
		close(t.fenceChan)
	}
}

func (t *GpuTranslator) ResetFence() {
	t.fenceMutex.Lock()
	defer t.fenceMutex.Unlock()
	t.fencePending++
	select {
	case <-t.fenceChan:
		t.fenceChan = make(chan struct{})
	default:
	}
}

func (t *GpuTranslator) CollectGpuResourcesInRange(address, size uintptr) []*vulkan.VulkanImageGroup {
	var groups []*vulkan.VulkanImageGroup
	end := address + size
	seen := map[uintptr]struct{}{}

	structs.GlobalMemoryManager.Lock.Lock()
	for addr := address >> SystemPageShift; (addr << SystemPageShift) < end; addr++ {
		if page, ok := structs.GlobalMemoryManager.Pages[addr]; ok {
			for _, resource := range page.Resources {
				if resource == nil {
					continue
				}
				group := resource.(*vulkan.VulkanImageGroup)
				if _, ok := seen[group.Address]; !ok {
					groups = append(groups, group)
					seen[group.Address] = struct{}{}
				}
			}
		}
	}
	structs.GlobalMemoryManager.Lock.Unlock()

	return groups
}

func (t *GpuTranslator) DownloadRegionVkImages(address, size uintptr, commandBuffer *vulkan.VulkanCommandBuffer) error {
	for _, group := range t.CollectGpuResourcesInRange(address, size) {
		if !group.ShouldDownloadFromVkImage() {
			continue
		}
		err := group.DownloadFromVkImage(t.handles, commandBuffer, t.GetLinearBuffer, t.currentGuestFrame)
		if err != nil {
			return err
		}
	}

	return nil
}

func (t *GpuTranslator) UploadRegionVkImages(address, size uintptr, commandBuffer *vulkan.VulkanCommandBuffer) error {
	for _, group := range t.CollectGpuResourcesInRange(address, size) {
		if !group.ShouldUploadToVkImage(t.currentGuestFrame) {
			continue
		}
		if err := group.UploadToVkImage(t.handles, commandBuffer, t.GetLinearBuffer, t.currentGuestFrame); err != nil {
			return err
		}
	}
	return nil
}
