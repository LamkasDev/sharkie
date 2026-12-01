package app

import (
	"bytes"
	"fmt"
	"image"
	_ "image/png"
	"log"
	"time"

	"github.com/LamkasDev/cimgui-go-vulkan/backend"
	"github.com/LamkasDev/sharkie"
	"github.com/elokore/glfw/v3.4/glfw"
	vk "github.com/goki/vulkan"
)

func setupMonitor(monitorNum int) (*glfw.Monitor, *glfw.VidMode) {
	if monitorNum <= 0 {
		return nil, nil
	}
	monitors := glfw.GetMonitors()
	if monitorNum > len(monitors) {
		return nil, nil
	}

	monitor := monitors[monitorNum-1]
	return monitor, monitor.GetVideoMode()
}

func getRefreshRate(monitor *glfw.Monitor) (time.Duration, int) {
	var refreshRate int
	var videoMode *glfw.VidMode
	if monitor != nil {
		videoMode = monitor.GetVideoMode()
	} else {
		videoMode = glfw.GetPrimaryMonitor().GetVideoMode()
	}
	if videoMode != nil {
		refreshRate = videoMode.RefreshRate
	}
	if refreshRate <= 0 {
		log.Println("unable to parse monitor refresh rate. falling back to 60fps.")
		refreshRate = 60
	}

	return time.Second / time.Duration(refreshRate), refreshRate
}

func getSwapchainDimensions(monitor *glfw.Monitor, videoMode *glfw.VidMode) *backend.SwapchainDimensions {
	// Exclusive fullscreen.
	if monitor != nil {
		return &backend.SwapchainDimensions{
			Width: uint32(videoMode.Width), Height: uint32(videoMode.Height), Format: vk.FormatB8g8r8a8Unorm,
		}
	}

	// Windowed mode.
	return &backend.SwapchainDimensions{
		Width: 800, Height: 600, Format: vk.FormatB8g8r8a8Unorm,
	}
}

func createWindow(monitor *glfw.Monitor, videoMode *glfw.VidMode, dimensions *backend.SwapchainDimensions) *glfw.Window {
	glfw.WindowHint(glfw.ClientAPI, glfw.NoAPI)
	glfw.WindowHint(glfw.Resizable, glfw.False)
	// Shown once styled, so the caption never flashes in the wrong theme.
	glfw.WindowHint(glfw.Visible, glfw.False)

	if monitor != nil {
		// Additional hints for exclusive fullscreen.
		glfw.WindowHint(glfw.RedBits, videoMode.RedBits)
		glfw.WindowHint(glfw.GreenBits, videoMode.GreenBits)
		glfw.WindowHint(glfw.BlueBits, videoMode.BlueBits)
		glfw.WindowHint(glfw.RefreshRate, videoMode.RefreshRate)

		// Ensure no decorations.
		glfw.WindowHint(glfw.Decorated, glfw.False)
		glfw.WindowHint(glfw.Floating, glfw.True)
	} else {
		// Normal window decorations.
		glfw.WindowHint(glfw.Decorated, glfw.True)
		glfw.WindowHint(glfw.Floating, glfw.False)
	}

	window, err := glfw.CreateWindow(int(dimensions.Width), int(dimensions.Height), "sharkie", monitor, nil)
	if err != nil {
		panic(fmt.Errorf("glfw.CreateWindow: %w", err))
	}
	setWindowIcons(window)
	applyPlatformWindowStyle(window)
	window.Show()

	// Additional fullscreen setup.
	if monitor != nil {
		// Force window to front and focus.
		window.Focus()

		// Disable cursor in fullscreen.
		window.SetInputMode(glfw.CursorMode, glfw.CursorDisabled)
	}

	return window
}

// setWindowIcons gives the window the embedded app icons; the executable's
// resource icon only covers Explorer and shortcuts.
func setWindowIcons(window *glfw.Window) {
	var icons []image.Image
	for _, name := range []string{"winres/icon.png", "winres/icon16.png"} {
		data, err := sharkie.Assets.ReadFile(name)
		if err != nil {
			log.Printf("window icon %s: %v", name, err)
			continue
		}
		icon, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			log.Printf("window icon %s: %v", name, err)
			continue
		}
		icons = append(icons, icon)
	}
	if len(icons) != 0 {
		window.SetIcon(icons)
	}
}
