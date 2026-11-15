package net_ctl

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/net"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000001F00
// __int64 __fastcall sceNetCtlRegisterCallbackForNpToolkit(__int64, __int64, unsigned int *)
func libSceNetCtl_sceNetCtlRegisterCallbackForNpToolkit(callback uintptr, arg uintptr, cidPtr *int32) uintptr {
	if callback == 0 || cidPtr == nil {
		logger.Printf("%-132s %s failed due to invalid callback or id pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNetCtlRegisterCallbackForNpToolkit"),
		)
		return SCE_NET_CTL_ERROR_INVALID_ADDR
	}
	*cidPtr = 0

	return 0
}
