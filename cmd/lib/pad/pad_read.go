package pad

import (
	"time"

	"github.com/LamkasDev/sharkie/cmd/app"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/pad"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/elokore/glfw/v3.4/glfw"
	"github.com/gookit/color"
)

// 0x00000000000020A0
// __int64 __fastcall scePadReadState(__int64, __int64)
func libScePad_scePadReadState(handleId uint32, data *PadData) uintptr {
	err := libScePad_scePadRead(handleId, data, 1)
	if int32(err) < 0 {
		return err
	}

	return 0
}

// 0x00000000000020B0
// __int64 __fastcall scePadRead(__int64, __int64, __int64)
func libScePad_scePadRead(handleId uint32, data *PadData, count uintptr) uintptr {
	if data == nil || count < 1 || count > 64 {
		logger.Printf("%-132s %s failed due to invalid data pointer or count.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("scePadRead"),
		)
		return 0x80920001
	}
	handle := GlobalPadEngine.GetHandle(handleId)
	if handle == nil {
		logger.Printf("%-132s %s failed due to invalid handle.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("scePadRead"),
		)
		return 0x80920003
	}
	readPadSample(handle, data)

	// Global F11 fullscreen logic.
	if app.GlobalApplication != nil && app.GlobalApplication.Window != nil {
		window := app.GlobalApplication.Window
		isF11Pressed := window.GetKey(glfw.KeyF11) == glfw.Press
		if isF11Pressed && !wasF11Pressed {
			logger.Printf("pressed F11 (toggling fullscreen)\n")
			app.GlobalApplication.ToggleFullscreen()
		}
		wasF11Pressed = isF11Pressed
	}

	return 1
}

func readPadSample(handle *PadHandle, data *PadData) {
	*data = PadData{
		LeftStick:   PadAnalogStick{X: 128, Y: 128},
		RightStick:  PadAnalogStick{X: 128, Y: 128},
		Orientation: FQuaternion{W: 1},
	}
	handle.Device.Read(data)
	data.Timestamp = uint64(time.Since(lib_structs.TscStartTime).Microseconds())
}
