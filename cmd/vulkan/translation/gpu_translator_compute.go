package translation

import (
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vk "github.com/goki/vulkan"
	"github.com/gookit/color"
)

// maxWorkgroupThreadsX is the widest workgroup X size dispatched as is.
const maxWorkgroupThreadsX = 1024

// Dispatch records a compute dispatch between full memory barriers and
// marks the images it stores to as modified.
func (t *GpuTranslator) Dispatch(frame uint64, dispatch *gpu.LiverpoolDispatch) {
	// Wait for all prior draw work before compute reads rendered attachments.
	// Directly after another dispatch, its closing barrier already did.
	t.EndRenderPass()
	if t.pendingRawCopy != nil {
		t.recordRawImageCopy(t.pendingRawCopy)
		return
	}
	if !t.computeWritesVisible {
		t.commandBuffer.MemoryBarrier(vk.PipelineStageAllCommandsBit, vk.PipelineStageComputeShaderBit,
			vk.AccessColorAttachmentWriteBit|vk.AccessDepthStencilAttachmentWriteBit|vk.AccessShaderWriteBit|vk.AccessTransferWriteBit,
			vk.AccessShaderReadBit|vk.AccessShaderWriteBit)
	}

	pushData := t.basePushConstants(dispatch.UserDataHash, dispatch.ComputeShRsrc2, t.activeImageBases[imageTableRangeCompute])
	pushData.AddressTranslationBase = t.activeTranslationBases[imageTableRangeCompute]
	vk.CmdPushConstants(t.commandBuffer.CommandBuffer, t.pipelineLayout,
		vk.ShaderStageFlags(vk.ShaderStageVertexBit|vk.ShaderStageComputeBit),
		0, spirvStructs.PushConstantsSize, unsafe.Pointer(&pushData))
	var fragmentData spirvStructs.PushConstants
	vk.CmdPushConstants(t.commandBuffer.CommandBuffer, t.pipelineLayout,
		vk.ShaderStageFlags(vk.ShaderStageFragmentBit),
		spirvStructs.PushConstantsSize, spirvStructs.PushConstantsSize, unsafe.Pointer(&fragmentData))

	// Workgroups wider than Vulkan allows are split along X.
	dimX := dispatch.DimX
	if dispatch.ThreadX > maxWorkgroupThreadsX {
		dimX *= (dispatch.ThreadX + maxWorkgroupThreadsX - 1) / maxWorkgroupThreadsX
	}
	if logger.LogRenderer {
		logger.Printf("[%s] Dispatching %s/%s/%s (compute=%s, userData=%s, userReg=%s).\n",
			color.Blue.Sprintf("Frame %d", frame),
			color.Yellow.Sprintf("0x%X", dispatch.DimX),
			color.Yellow.Sprintf("0x%X", dispatch.DimY),
			color.Yellow.Sprintf("0x%X", dispatch.DimZ),
			color.Yellow.Sprintf("0x%X", t.activeComputeShader.shader.GcnShader.Address),
			color.Yellow.Sprintf("0x%X", dispatch.UserDataHash),
			color.Green.Sprint(pushData.UserSgprCount),
		)
	}
	vk.CmdDispatch(t.commandBuffer.CommandBuffer, dimX, dispatch.DimY, dispatch.DimZ)

	// Make compute writes visible to every later use.
	t.commandBuffer.MemoryBarrier(vk.PipelineStageComputeShaderBit, vk.PipelineStageAllCommandsBit|vk.PipelineStageHostBit,
		vk.AccessShaderWriteBit,
		vk.AccessColorAttachmentWriteBit|vk.AccessShaderReadBit|vk.AccessShaderWriteBit|vk.AccessIndirectCommandReadBit|
			vk.AccessIndexReadBit|vk.AccessVertexAttributeReadBit|vk.AccessTransferReadBit|vk.AccessHostReadBit)
	t.computeWritesVisible = true

	// Image stores leave the image newer than guest memory; buffer stores
	// leave guest memory newer than the image.
	// The closing barrier already made the stores visible to later commands.
	for _, view := range t.activeComputeStoreTargets {
		view.Image.MarkGpuModified(t.currentGuestFrame, view.Mips())
		view.Image.ClearSync(view.Mips(), vulkan.ImageSyncNeedsReadBarrier)
	}
	for _, image := range t.activeComputeStoreBufferTargets {
		image.MarkCpuModified(t.currentGuestFrame, image.AllMips())
	}
}
