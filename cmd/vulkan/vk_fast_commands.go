package vulkan

/*
#include <stdint.h>

typedef void* VkInstance;
typedef void* VkDevice;
typedef void* VkCommandBuffer;

typedef struct {
    float x, y, width, height, minDepth, maxDepth;
} FastViewport;

typedef struct {
    int32_t x, y;
    uint32_t width, height;
} FastRect2D;

typedef void* (*fast_vkGetInstanceProcAddr)(VkInstance instance, const char* pName);
typedef void* (*fast_vkGetDeviceProcAddr)(VkDevice device, const char* pName);
typedef void (*fast_vkCmdSetViewport)(VkCommandBuffer, uint32_t, uint32_t, const FastViewport*);
typedef void (*fast_vkCmdSetScissor)(VkCommandBuffer, uint32_t, uint32_t, const FastRect2D*);
typedef void (*fast_vkCmdBindDescriptorSets)(VkCommandBuffer, uint32_t, uint64_t, uint32_t, uint32_t, const uint64_t*, uint32_t, const uint32_t*);

static fast_vkCmdSetViewport fastSetViewport;
static fast_vkCmdSetScissor fastSetScissor;
static fast_vkCmdBindDescriptorSets fastBindDescriptorSets;

// Resolves the per-draw commands through vkGetDeviceProcAddr, so calls skip
// the loader trampoline but still pass through the device's layers.
static int fastInit(void* address, VkInstance instance, VkDevice device) {
    fast_vkGetInstanceProcAddr getProc = (fast_vkGetInstanceProcAddr)address;
    fast_vkGetDeviceProcAddr getDeviceProc = (fast_vkGetDeviceProcAddr)getProc(instance, "vkGetDeviceProcAddr");
    if (!getDeviceProc) { return 0; }
    fastSetViewport = (fast_vkCmdSetViewport)getDeviceProc(device, "vkCmdSetViewport");
    fastSetScissor = (fast_vkCmdSetScissor)getDeviceProc(device, "vkCmdSetScissor");
    fastBindDescriptorSets = (fast_vkCmdBindDescriptorSets)getDeviceProc(device, "vkCmdBindDescriptorSets");

    return fastSetViewport && fastSetScissor && fastBindDescriptorSets;
}

static void fastCmdSetViewport(VkCommandBuffer cb, float x, float y, float width, float height, float minDepth, float maxDepth) {
    FastViewport viewport = {x, y, width, height, minDepth, maxDepth};
    fastSetViewport(cb, 0, 1, &viewport);
}

static void fastCmdSetScissor(VkCommandBuffer cb, int32_t x, int32_t y, uint32_t width, uint32_t height) {
    FastRect2D rect = {x, y, width, height};
    fastSetScissor(cb, 0, 1, &rect);
}

static void fastCmdBindDescriptorSets2(VkCommandBuffer cb, uint32_t bindPoint, uint64_t layout, uint32_t firstSet, uint64_t set0, uint64_t set1) {
    uint64_t sets[2] = {set0, set1};
    fastBindDescriptorSets(cb, bindPoint, layout, firstSet, 2, sets, 0, 0);
}
*/
import "C"

import (
	"unsafe"

	"github.com/elokore/glfw/v3.4/glfw"
	vk "github.com/goki/vulkan"
)

// fastCommandsReady reports whether the direct command pointers resolved.
var fastCommandsReady bool

// InitFastCommands resolves the direct per-draw command pointers for a device.
func InitFastCommands(instance vk.Instance, device vk.Device) {
	fastCommandsReady = C.fastInit(
		unsafe.Pointer(glfw.GetVulkanGetInstanceProcAddress()),
		(C.VkInstance)(unsafe.Pointer(instance)),
		(C.VkDevice)(unsafe.Pointer(device)),
	) != 0
}

// CmdSetViewport records one viewport without goki's per-call marshalling.
func CmdSetViewport(commandBuffer vk.CommandBuffer, viewport vk.Viewport) {
	if !fastCommandsReady {
		vk.CmdSetViewport(commandBuffer, 0, 1, []vk.Viewport{viewport})
		return
	}
	C.fastCmdSetViewport((C.VkCommandBuffer)(unsafe.Pointer(commandBuffer)),
		C.float(viewport.X), C.float(viewport.Y), C.float(viewport.Width), C.float(viewport.Height),
		C.float(viewport.MinDepth), C.float(viewport.MaxDepth))
}

// CmdSetScissor records one scissor without goki's per-call marshalling.
func CmdSetScissor(commandBuffer vk.CommandBuffer, rect vk.Rect2D) {
	if !fastCommandsReady {
		vk.CmdSetScissor(commandBuffer, 0, 1, []vk.Rect2D{rect})
		return
	}
	C.fastCmdSetScissor((C.VkCommandBuffer)(unsafe.Pointer(commandBuffer)),
		C.int32_t(rect.Offset.X), C.int32_t(rect.Offset.Y), C.uint32_t(rect.Extent.Width), C.uint32_t(rect.Extent.Height))
}

// CmdBindDescriptorSets2 binds two consecutive descriptor sets without
// dynamic offsets or goki's per-call marshalling.
func CmdBindDescriptorSets2(commandBuffer vk.CommandBuffer, bindPoint vk.PipelineBindPoint, layout vk.PipelineLayout, firstSet uint32, set0, set1 vk.DescriptorSet) {
	if !fastCommandsReady {
		vk.CmdBindDescriptorSets(commandBuffer, bindPoint, layout, firstSet, 2, []vk.DescriptorSet{set0, set1}, 0, nil)
		return
	}
	C.fastCmdBindDescriptorSets2((C.VkCommandBuffer)(unsafe.Pointer(commandBuffer)), C.uint32_t(bindPoint),
		C.uint64_t(uintptr(unsafe.Pointer(layout))), C.uint32_t(firstSet),
		C.uint64_t(uintptr(unsafe.Pointer(set0))), C.uint64_t(uintptr(unsafe.Pointer(set1))))
}
