package np_web_api

import (
	"github.com/LamkasDev/sharkie/cmd/elf"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func RegisterNpWebApi2Stubs() {
	elf.RegisterStub("libSceNpWebApi2", "sceNpWebApi2SendRequest", libSceNpWebApi2_sceNpWebApi2SendRequest)
}

// 0x00000000000056A0
// __int64 __fastcall sceNpWebApi2SendRequest(__int64, __int64, __int64, __int64)
func libSceNpWebApi2_sceNpWebApi2SendRequest() uintptr {
	logger.Printf("%-132s %s failed: user not signed in.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceNpWebApi2SendRequest"),
	)

	return 0x80553407
}
