package pad

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/pad"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/user"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

var wasF11Pressed bool

// 0x0000000000000220
// __int64 __fastcall scePadInit(__m128)
func libScePad_scePadInit() uintptr {
	logger.Printf("scePadInit called\n")
	return 0
}

// 0x0000000000000580
// __int64 __fastcall scePadOpen(unsigned int, unsigned int, unsigned int, __m128)
func libScePad_scePadOpen(userId UserId, padType, index, param uintptr) uintptr {
	// Each user's pad is its player slot; unknown users get player 1's.
	user := GlobalUserManager.GetUser(userId)
	if user == nil {
		user = GlobalUserManager.GetInitialUser()
	}
	handle := GlobalPadEngine.CreateHandle()
	handle.Device = &PlayerDevice{Slot: user.Slot()}

	logger.Printf("%-132s %s opened %s for user %s (player %d).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("scePadOpen"),
		color.Yellow.Sprintf("0x%X", handle.Id),
		color.Green.Sprint(userId),
		user.PlayerIndex,
	)
	return uintptr(handle.Id)
}

// 0x0000000000000980
// __int64 __fastcall scePadClose(unsigned int, __m128)
func libScePad_scePadClose(handleId uint32) uintptr {
	handle := GlobalPadEngine.GetHandle(handleId)
	if handle == nil {
		logger.Printf("%-132s %s failed due to invalid handle.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("scePadClose"),
		)
		return 0x80920003
	}
	GlobalPadEngine.DeleteHandle(handle.Id)

	logger.Printf("%-132s %s closed %s.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("scePadClose"),
		color.Yellow.Sprintf("0x%X", handle.Id),
	)
	return 0
}
