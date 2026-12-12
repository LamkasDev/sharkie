// Package app handles GLFW, Vulkan and application setup.
package app

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"time"
	"unsafe"

	"github.com/LamkasDev/cimgui-go-vulkan/backend"
	"github.com/LamkasDev/cimgui-go-vulkan/imgui"
	"github.com/LamkasDev/sharkie"
	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/input"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/renderer"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	"github.com/elokore/glfw/v3.4/glfw"
	vk "github.com/goki/vulkan"
	"github.com/xlab/closer"
)

var GlobalApplication *Application

type Application struct {
	VulkanContext       *vulkan.VulkanContext
	Renderer            *renderer.Renderer
	SwapchainDimensions *backend.SwapchainDimensions
	Config              Config

	Monitor *glfw.Monitor
	Window  *glfw.Window

	IsFullscreen bool
	WindowedX    int
	WindowedY    int
	WindowedW    int
	WindowedH    int
}

func (a *Application) ToggleFullscreen() {
	if a.IsFullscreen {
		a.Window.SetMonitor(nil, a.WindowedX, a.WindowedY, a.WindowedW, a.WindowedH, glfw.DontCare)
		a.IsFullscreen = false
	} else {
		a.WindowedX, a.WindowedY = a.Window.GetPos()
		a.WindowedW, a.WindowedH = a.Window.GetSize()
		monitor := glfw.GetPrimaryMonitor()
		mode := monitor.GetVideoMode()
		a.Window.SetMonitor(monitor, 0, 0, mode.Width, mode.Height, mode.RefreshRate)
		a.IsFullscreen = true
	}
}

func SetupApplication() error {
	// Initialize GLFW and Vulkan.
	if err := glfw.Init(); err != nil {
		return fmt.Errorf("glfw init: %w", err)
	}
	gameControllerDb, err := sharkie.Assets.ReadFile("data/gamecontrollerdb.txt") // embed.FS paths always use forward slashes
	if err != nil {
		return fmt.Errorf("failed reading gamecontrollerdb.txt: %w", err)
	}
	if !glfw.UpdateGamepadMappings(string(gameControllerDb)) {
		return fmt.Errorf("failed mapping gamecontrollerdb.txt: %w", err)
	}
	input.SetupGamepadMappings()
	vk.SetGetInstanceProcAddr(glfw.GetVulkanGetInstanceProcAddress())
	if err := vk.Init(); err != nil {
		return fmt.Errorf("vulkan init: %w", err)
	}
	GlobalApplication = &Application{
		Config:        DefaultConfig(),
		VulkanContext: vulkan.NewVulkanContext(),
	}

	// Set up window and monitor.
	var videoMode *glfw.VidMode
	GlobalApplication.Monitor, videoMode = setupMonitor(0)
	GlobalApplication.SwapchainDimensions = getSwapchainDimensions(GlobalApplication.Monitor, videoMode)
	GlobalApplication.Window = createWindow(GlobalApplication.Monitor, videoMode, GlobalApplication.SwapchainDimensions)

	// Setup context.
	cfg := vulkan.ContextConfig{
		ApiVersion:         uint32(GlobalApplication.VulkanAPIVersion()),
		AppVersion:         uint32(GlobalApplication.VulkanAPIVersion()), // Uses same for app right now
		AppName:            "base",
		InstanceExtensions: GlobalApplication.VulkanInstanceExtensions(),
		DeviceExtensions:   GlobalApplication.VulkanDeviceExtensions(),
		ValidationLayers:   GlobalApplication.VulkanLayers(),
		Debug:              GlobalApplication.Config.DebugMode,
		DeviceCreateNext:   GlobalApplication.VulkanDeviceCreateNext(),
		SurfaceFunc:        GlobalApplication.VulkanSurface,
		Dimensions:         GlobalApplication.SwapchainDimensions,
	}

	if err := GlobalApplication.VulkanContext.Init(cfg); err != nil {
		return fmt.Errorf("vulkan context init: %w", err)
	}

	// Setup renderer.
	GlobalApplication.Config = DefaultConfig()
	GlobalApplication.Renderer = renderer.NewRenderer(GlobalApplication.VulkanContext, GlobalApplication.SwapchainDimensions)
	GlobalApplication.Renderer.Backend.AttachToExistingWindow(
		GlobalApplication.Window,
		GlobalApplication.Renderer.Handles.Instance,
		GlobalApplication.Renderer.Handles.Device,
		GlobalApplication.Renderer.Handles.PhysicalDevice,
		GlobalApplication.Renderer.Handles.GraphicsQueue.Queue,
		GlobalApplication.Renderer.PipelineCache,
		GlobalApplication.Renderer.Handles.GraphicsQueueFamilyIndex,
		GlobalApplication.Renderer.Handles.Context.SwapchainImageResources,
		GlobalApplication.Renderer.SwapchainDimensions,
	)

	// Setup overlay.
	GlobalApplication.Renderer.Overlay = renderer.NewImguiOverlay(GlobalApplication.Renderer.Backend)

	return nil
}

func RunApplication() error {
	defer func() {
		// CloseApplication ends in closer.Close(), which exits the process with
		// code 0; running it while panicking would swallow the panic entirely.
		if r := recover(); r != nil {
			logger.Printf("renderer: main loop panicked: %v\n%s", r, debug.Stack())
			panic(r)
		}
		CloseApplication()
	}()

	// Start goroutine to consume ring work/frames.
	consumeRingWorkDone := make(chan struct{})
	go pprof.Do(context.Background(), pprof.Labels("name", "ConsumeRingWork"), func(ctx context.Context) {
		GlobalApplication.Renderer.ConsumeRingWork(consumeRingWorkDone)
	})
	consumeFlipsDone := make(chan struct{})
	go pprof.Do(context.Background(), pprof.Labels("name", "ConsumeFlips"), func(ctx context.Context) {
		GlobalApplication.Renderer.ConsumeFlips(consumeFlipsDone)
	})

	// Start the main render loop.
	exitC := make(chan struct{}, 1)

	frameDelay, _ := getRefreshRate(GlobalApplication.Monitor)
	fpsTicker := time.NewTicker(frameDelay)
	defer fpsTicker.Stop()
	wasF9Down := false
	for {
		select {
		case <-exitC:
			GlobalApplication.Renderer.RingWorkSource.Close()
			GlobalApplication.Renderer.FrameSource.IsClosing.Store(true)
			close(GlobalApplication.Renderer.FrameSource.Channel)
			<-consumeRingWorkDone
			<-consumeFlipsDone
			logger.Println("renderer: main loop exited")
			return nil
		case <-fpsTicker.C:
			if GlobalApplication.Window.ShouldClose() {
				exitC <- struct{}{}
				continue
			}
			glfw.PollEvents()

			// Check for F9 debug screenshot & state dump.
			if GlobalApplication.Window != nil {
				if GlobalApplication.Window.GetKey(glfw.KeyF9) == glfw.Press {
					if !wasF9Down {
						renderer.RequestFrameDump()
					}
					wasF9Down = true
				} else {
					wasF9Down = false
				}
			}

			// Stall until we're ready for next frame.
			if config.GlobalConfig != nil && config.GlobalConfig.SyncGuestFlips && config.GameName != "" {
				select {
				case <-GlobalApplication.Renderer.FrameReady:
				default:
					continue
				}
			} else {
				select {
				case <-GlobalApplication.Renderer.FrameReady:
				default:
				}
			}

			// Recreate swapchain if parameters changed.
			fbW, fbH := GlobalApplication.Window.GetFramebufferSize()
			if fbW == 0 || fbH == 0 {
				continue
			}
			if fbW != int(GlobalApplication.VulkanContext.SwapchainDimensions.Width) || fbH != int(GlobalApplication.VulkanContext.SwapchainDimensions.Height) {
				GlobalApplication.VulkanContext.PrepareSwapchain(&backend.SwapchainDimensions{
					Width:  uint32(fbW),
					Height: uint32(fbH),
					Format: GlobalApplication.VulkanContext.SwapchainDimensions.Format,
				})
				GlobalApplication.VulkanContext.Prepare()
				GlobalApplication.Renderer.RecreateSwapchain()
				GlobalApplication.Renderer.Backend.UpdateSwapchain(fbW, fbH, GlobalApplication.VulkanContext.SwapchainImageResources)
				continue
			}

			// Acquire next frame.
			imageIdx, outdated, err := GlobalApplication.VulkanContext.AcquireNextImage()
			if err != nil {
				panic(err)
			}
			if outdated {
				fbW, fbH := GlobalApplication.Window.GetFramebufferSize()
				GlobalApplication.Renderer.RecreateSwapchain()
				GlobalApplication.Renderer.Backend.UpdateSwapchain(fbW, fbH, GlobalApplication.VulkanContext.SwapchainImageResources)
				continue
			}
			GlobalApplication.Renderer.Backend.NewFrame(imageIdx)

			// Order this frame's swapchain work after the image is released.
			if err = GlobalApplication.VulkanContext.WaitImageAcquired(imageIdx); err != nil {
				panic(err)
			}

			// Render UI and record command buffers.
			GlobalApplication.Renderer.Render()
			// cimgui-go-vulkan backend submits to GraphicsQueue manually, we must lock manually.
			GlobalApplication.Renderer.Handles.GraphicsQueue.Lock.Lock()
			GlobalApplication.Renderer.Backend.RenderFrame(imageIdx)
			GlobalApplication.Renderer.Handles.GraphicsQueue.Lock.Unlock()

			// Present frame.
			if err = GlobalApplication.VulkanContext.Submit(imageIdx); err != nil {
				panic(err)
			}
			outdated, err = GlobalApplication.VulkanContext.PresentImage(imageIdx)
			if err != nil {
				panic(fmt.Errorf("PresentImage: %w", err))
			}
			if outdated {
				GlobalApplication.Renderer.RecreateSwapchain()
				continue
			}
			imgui.UpdatePlatformWindows()
		}
	}

	return nil
}

func CloseApplication() error {
	GlobalApplication.Renderer.Overlay.Destroy(GlobalApplication.Renderer.Backend)
	GlobalApplication.Renderer.Destroy()
	GlobalApplication.VulkanContext.Destroy()
	GlobalApplication.Window.Destroy()
	glfw.Terminate()
	closer.Close()

	return nil
}

func (app *Application) VulkanSwapchainDimensions() *backend.SwapchainDimensions {
	return app.SwapchainDimensions
}

func (app *Application) SetSwapchainDimensions(dimensions *backend.SwapchainDimensions) {
	// TODO: this
	app.SwapchainDimensions = dimensions
}

func (app *Application) VulkanSurface(instance vk.Instance) (surface vk.Surface) {
	surfPtr, err := app.Window.CreateWindowSurface(instance, nil)
	if err != nil {
		log.Printf("renderer: CreateWindowSurface: %v", err)
		return vk.NullSurface
	}
	return vk.SurfaceFromPointer(surfPtr)
}

func (app *Application) VulkanAPIVersion() vk.Version {
	return vk.Version(vk.MakeVersion(1, 2, 0))
}

func (app *Application) VulkanLayers() []string {
	validationLayers := []string{}
	if app.Config.DebugMode {
		validationLayers = append(validationLayers, "VK_LAYER_KHRONOS_validation")
	} else {
		log.Println("vulkan: debug mode is off, not using validation layers")
	}

	return validationLayers
}

func (app *Application) VulkanDeviceExtensions() []string {
	extensions := []string{
		"VK_KHR_swapchain",
		"VK_KHR_shader_non_semantic_info",
		"VK_EXT_pageable_device_local_memory",
		"VK_EXT_memory_priority",
		"VK_EXT_shader_subgroup_ballot",
		"VK_EXT_subgroup_size_control",
		"VK_EXT_provoking_vertex",
		"VK_KHR_dynamic_rendering",
	}
	if runtime.GOOS == "linux" {
		extensions = append(extensions, "VK_KHR_external_memory_fd")
		extensions = append(extensions, "VK_EXT_external_memory_dma_buf")
	}
	if runtime.GOOS == "windows" {
		extensions = append(extensions, "VK_KHR_external_memory_win32")
		extensions = append(extensions, "VK_EXT_external_memory_host")
	}

	return extensions
}

func (app *Application) VulkanDeviceCreateNext() unsafe.Pointer {
	vulkanDynamicRenderingFeatures := &vk.PhysicalDeviceDynamicRenderingFeatures{
		SType:            vk.StructureTypePhysicalDeviceDynamicRenderingFeatures,
		DynamicRendering: vk.True,
	}
	vulkan12Features := &vk.PhysicalDeviceVulkan12Features{
		SType:                           vk.StructureTypePhysicalDeviceVulkan12Features,
		PNext:                           unsafe.Pointer(vulkanDynamicRenderingFeatures),
		SamplerMirrorClampToEdge:        vk.True,
		RuntimeDescriptorArray:          vk.True,
		DescriptorBindingPartiallyBound: vk.True,
		DescriptorBindingSampledImageUpdateAfterBind:       vk.True,
		DescriptorBindingStorageImageUpdateAfterBind:       vk.True,
		DescriptorBindingUniformTexelBufferUpdateAfterBind: vk.True,
		DescriptorBindingStorageTexelBufferUpdateAfterBind: vk.True,
		ShaderSampledImageArrayNonUniformIndexing:          vk.True,
		ScalarBlockLayout:                 vk.True,
		BufferDeviceAddress:               vk.True,
		StorageBuffer8BitAccess:           vk.True,
		UniformAndStorageBuffer8BitAccess: vk.True,
		ShaderInt8:                        vk.True,
	}
	features2 := &vk.PhysicalDeviceFeatures2{
		SType: vk.StructureTypePhysicalDeviceFeatures2,
		PNext: unsafe.Pointer(vulkan12Features),
		Features: vk.PhysicalDeviceFeatures{
			ShaderInt16:                          vk.True,
			ShaderInt64:                          vk.True,
			OcclusionQueryPrecise:                vk.True,
			ShaderClipDistance:                   vk.True,
			ShaderCullDistance:                   vk.True,
			SampleRateShading:                    vk.True,
			IndependentBlend:                     vk.True,
			GeometryShader:                       vk.True,
			TessellationShader:                   vk.True,
			FragmentStoresAndAtomics:             vk.True,
			ShaderStorageImageReadWithoutFormat:  vk.True,
			ShaderStorageImageWriteWithoutFormat: vk.True,
			DepthClamp:                           vk.True,
			TextureCompressionBC:                 vk.True,
			LogicOp:                              vk.True,
			SamplerAnisotropy:                    vk.True,
			WideLines:                            vk.True,
		},
	}
	pageableDeviceLocalMemoryFeatures := &vulkan.VkPhysicalDevicePageableDeviceLocalMemoryFeaturesEXT{
		SType:                     vulkan.StructureTypePhysicalDevicePageableDeviceLocalMemoryFeaturesExt,
		PNext:                     unsafe.Pointer(features2),
		PageableDeviceLocalMemory: uint32(vk.True),
	}
	provokingVertexFeatures := &vk.PhysicalDeviceProvokingVertexFeatures{
		SType:               vk.StructureTypePhysicalDeviceProvokingVertexFeatures,
		PNext:               unsafe.Pointer(pageableDeviceLocalMemoryFeatures),
		ProvokingVertexLast: vk.True,
	}
	subgroupSizeControlFeatures := &vulkan.VkPhysicalDeviceSubgroupSizeControlFeaturesEXT{
		SType:                vulkan.StructureTypePhysicalDeviceSubgroupSizeControlFeaturesExt,
		PNext:                unsafe.Pointer(provokingVertexFeatures),
		SubgroupSizeControl:  vk.True,
		ComputeFullSubgroups: vk.True,
	}
	memoryPriorityFeatures := &vulkan.VkPhysicalDeviceMemoryPriorityFeaturesEXT{
		SType:          vulkan.StructureTypePhysicalDeviceMemoryPriorityFeaturesExt,
		PNext:          unsafe.Pointer(subgroupSizeControlFeatures),
		MemoryPriority: vk.True,
	}

	return unsafe.Pointer(memoryPriorityFeatures)
}

func (app *Application) VulkanInstanceExtensions() []string {
	extensions := app.Window.GetRequiredInstanceExtensions()
	if app.Config.DebugMode {
		extensions = append(extensions, "VK_EXT_debug_report")
	}

	return extensions
}
