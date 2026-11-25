package np_party

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000000F40
// __int64 __fastcall sceNpPartyInitialize(unsigned int *, __m128 _XMM0)
func libSceNpParty_sceNpPartyInitialize(paramPtr uintptr) uintptr {
	logger.Printf("%-132s %s initialized party library (param=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceNpPartyInitialize"),
		color.Yellow.Sprintf("0x%X", paramPtr),
	)

	return 0
}

// 0x0000000000001170
// __int64 sceNpPartyTerminate()
func libSceNpParty_sceNpPartyTerminate() uintptr {
	return 0
}
