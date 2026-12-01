//go:build windows

package app

import (
	"syscall"
	"unsafe"

	"github.com/elokore/glfw/v3.4/glfw"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// dwmwaUseImmersiveDarkModeLegacy is the attribute's id before Windows 10 20H1.
const dwmwaUseImmersiveDarkModeLegacy = 19

const (
	wmSettingChange = 0x001A
	wmNcDestroy     = 0x0082
)

var (
	comctl32              = windows.NewLazySystemDLL("comctl32.dll")
	procSetWindowSubclass = comctl32.NewProc("SetWindowSubclass")
	procRemoveSubclass    = comctl32.NewProc("RemoveWindowSubclass")
	procDefSubclassProc   = comctl32.NewProc("DefSubclassProc")
)

var (
	titleBarSubclassId   = 1
	titleBarSubclassProc uintptr
)

func init() {
	titleBarSubclassProc = syscall.NewCallback(titleBarWndProc)
}

// applyPlatformWindowStyle matches the title bar to the system light/dark
// app theme and follows later theme changes.
func applyPlatformWindowStyle(window *glfw.Window) {
	hwnd := windows.HWND(unsafe.Pointer(window.GetWin32Window()))
	applyTitleBarTheme(hwnd)
	procSetWindowSubclass.Call(uintptr(hwnd), titleBarSubclassProc, titleBarSubclassId, 0)
}

// applyTitleBarTheme switches the DWM-drawn caption between light and dark.
func applyTitleBarTheme(hwnd windows.HWND) {
	dark := uint32(0)
	if systemUsesDarkTheme() {
		dark = 1
	}
	if windows.DwmSetWindowAttribute(hwnd, windows.DWMWA_USE_IMMERSIVE_DARK_MODE, unsafe.Pointer(&dark), 4) != nil {
		_ = windows.DwmSetWindowAttribute(hwnd, dwmwaUseImmersiveDarkModeLegacy, unsafe.Pointer(&dark), 4)
	}
}

// systemUsesDarkTheme reports the "Choose your default app mode" setting.
func systemUsesDarkTheme() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	light, _, err := key.GetIntegerValue("AppsUseLightTheme")

	return err == nil && light == 0
}

// titleBarWndProc re-applies the caption theme when the user switches it.
func titleBarWndProc(hwnd windows.HWND, msg uint32, wParam, lParam, subclassId, refData uintptr) uintptr {
	switch msg {
	case wmSettingChange:
		if lParam != 0 && windows.UTF16PtrToString((*uint16)(unsafe.Pointer(lParam))) == "ImmersiveColorSet" {
			applyTitleBarTheme(hwnd)
		}
	case wmNcDestroy:
		procRemoveSubclass.Call(uintptr(hwnd), titleBarSubclassProc, titleBarSubclassId)
	}
	ret, _, _ := procDefSubclassProc.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)

	return ret
}
