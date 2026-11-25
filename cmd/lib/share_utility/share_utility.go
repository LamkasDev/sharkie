package share_utility

import (
	"github.com/LamkasDev/sharkie/cmd/elf"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func RegisterShareUtilityStubs() {
	elf.RegisterStub("libSceShareUtility", "sceShareUtilityAdvanceInitialize", libSceShareUtility_sceShareUtilityAdvanceInitialize)
	elf.RegisterStub("libSceShareUtility", "sceShareUtilityAdvanceTerminate", libSceShareUtility_sceShareUtilityAdvanceTerminate)
	elf.RegisterStub("libSceShareUtility", "sceShareUtilityAdvanceWakeUpShareMenuDefault", libSceShareUtility_sceShareUtilityAdvanceWakeUpShareMenuDefault)
}

// 0x00000000000014D0
// __int64 __fastcall sceShareUtilityAdvanceInitialize(__int64, __int64, unsigned int, __int64)
func libSceShareUtility_sceShareUtilityAdvanceInitialize(contentType, poolSize, priority, affinity uintptr) uintptr {
	if logger.LogMisc {
		logger.Printf("%-132s %s initialized (contentType=%s).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceShareUtilityAdvanceInitialize"),
			color.Yellow.Sprintf("0x%X", contentType),
		)
	}

	return 0
}

// 0x0000000000000B90
// __int64 sceShareUtilityAdvanceTerminate()
func libSceShareUtility_sceShareUtilityAdvanceTerminate() uintptr {
	return 0
}

// 0x0000000000002000
// __int64 sceShareUtilityAdvanceWakeUpShareMenuDefault()
func libSceShareUtility_sceShareUtilityAdvanceWakeUpShareMenuDefault() uintptr {
	logger.Printf("%-132s %s ignored (no share menu).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceShareUtilityAdvanceWakeUpShareMenuDefault"),
	)

	return 0
}
