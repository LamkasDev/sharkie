package vulkan

import (
	vk "github.com/goki/vulkan"
)

type VulkanFramebuffer struct {
	ColorViews   [8]vk.ImageView
	DepthView    vk.ImageView
	ColorFormats [8]vk.Format
	DepthFormat  vk.Format
	Width        uint32
	Height       uint32
}

type FramebufferRequest struct {
	ImageViews     [8]*VulkanImageView
	DepthImageView *VulkanImageView

	FramebufferKey
}

type FramebufferKey struct {
	GpuAddresses    [8]uintptr
	DepthGpuAddress uintptr

	ColorFormats [8]vk.Format
	DepthFormat  vk.Format
	Width        uint32
	Height       uint32
}

func CreateFramebuffer(handles *VulkanHandles, request FramebufferRequest) (*VulkanFramebuffer, error) {
	fb := &VulkanFramebuffer{
		ColorFormats: request.ColorFormats,
		DepthFormat:  request.DepthFormat,
		Width:        request.Width,
		Height:       request.Height,
	}
	for slot, view := range request.ImageViews {
		if request.ColorFormats[slot] != vk.FormatUndefined && view != nil {
			fb.ColorViews[slot] = view.ImageView
		}
	}
	if request.DepthFormat != vk.FormatUndefined && request.DepthImageView != nil {
		fb.DepthView = request.DepthImageView.ImageView
	}
	return fb, nil
}
