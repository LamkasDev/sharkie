package translation

import "github.com/LamkasDev/sharkie/cmd/vulkan"

// GetFramebuffer returns the cached framebuffer for a request, creating it on first use.
func (t *GpuTranslator) GetFramebuffer(request vulkan.FramebufferRequest) (*vulkan.VulkanFramebuffer, error) {
	if fb, ok := t.framebuffers.get(request); ok {
		return fb, nil
	}
	fb, err := vulkan.CreateFramebuffer(t.handles, request)
	if err != nil {
		return nil, err
	}
	t.framebuffers.put(request, fb)

	return fb, nil
}

// activeFramebufferRequest describes the bound color targets and the depth
// target at depthAddress, clipped to a width and height.
func (t *GpuTranslator) activeFramebufferRequest(depthAddress uintptr, width, height uint32) vulkan.FramebufferRequest {
	request := vulkan.FramebufferRequest{
		FramebufferKey: vulkan.FramebufferKey{
			DepthGpuAddress: depthAddress,
			ColorFormats:    colorFormats(t.activeColorSurfaces),
			Width:           width,
			Height:          height,
		},
	}
	for slot, surface := range t.activeColorSurfaces {
		if surface != nil {
			request.ImageViews[slot] = surface.ImageView
			request.GpuAddresses[slot] = surface.Address
		}
	}
	if t.activeDepthSurface != nil {
		request.DepthFormat = t.activeDepthSurface.ImageView.Image.ImageFormat
		request.DepthImageView = t.activeDepthSurface.ImageView
	}

	return request
}
