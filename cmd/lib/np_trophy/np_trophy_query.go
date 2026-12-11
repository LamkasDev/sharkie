package np_trophy

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/np_trophy"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/user"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000001DC0
// __int64 __fastcall sceNpTrophyGetGameInfo(unsigned int, unsigned int, _QWORD *, _QWORD *, double)
func libSceNpTrophy_sceNpTrophyGetGameInfo(contextId, handleId uint32, userId UserId, details *TrophyGameDetails, data *TrophyGameData) uintptr {
	context := GlobalTrophyManager.GetContext(contextId)
	if context == nil {
		logger.Printf("%-132s %s failed due to invalid context id.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpTrophyGetGameInfo"),
		)
		return 0x80551609
	}
	handle := GlobalTrophyManager.GetHandle(handleId)
	if handle == nil {
		logger.Printf("%-132s %s failed due to invalid handle id.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpTrophyGetGameInfo"),
		)
		return 0x80551608
	}
	*details = TrophyGameDetails{}
	*data = TrophyGameData{}

	logger.Printf("%-132s %s returned trophy game info (contextId=%s, handleId=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceNpTrophyGetGameInfo"),
		color.Yellow.Sprintf("0x%X", context.Id),
		color.Yellow.Sprintf("0x%X", handle.Id),
	)
	return 0
}

// 0x0000000000002530
// __int64 __fastcall sceNpTrophyGetTrophyInfo(unsigned int, unsigned int, unsigned int, _QWORD *, _QWORD *, double)
func libSceNpTrophy_sceNpTrophyGetTrophyInfo(contextId, handleId, trophyId uint32, userId UserId, details *TrophyDetails, data *TrophyData) uintptr {
	context := GlobalTrophyManager.GetContext(contextId)
	if context == nil {
		logger.Printf("%-132s %s failed due to invalid context id.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpTrophyGetTrophyInfo"),
		)
		return 0x80551609
	}
	handle := GlobalTrophyManager.GetHandle(handleId)
	if handle == nil {
		logger.Printf("%-132s %s failed due to invalid handle id.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpTrophyGetTrophyInfo"),
		)
		return 0x80551608
	}
	*details = TrophyDetails{}
	*data = TrophyData{}

	logger.Printf("%-132s %s returned trophy info for %s (contextId=%s, handleId=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceNpTrophyGetTrophyInfo"),
		color.Yellow.Sprintf("0x%X", trophyId),
		color.Yellow.Sprintf("0x%X", context.Id),
		color.Yellow.Sprintf("0x%X", handle.Id),
	)
	return 0
}

// 0x0000000000001DC0
// __int64 __fastcall sceNpTrophyGetGameInfo(unsigned int a1, unsigned int a2, _QWORD *a3, _QWORD *a4, double a5)
func libSceNpTrophy_sceNpTrophyGetGameInfoPlaceholder(contextId, handleId uint32, details *TrophyGameDetails, data *TrophyGameData) uintptr {
	if details != nil {
		size := details.Size
		*details = TrophyGameDetails{Size: size, NumTrophies: PlaceholderNumThrophies, NumBronze: PlaceholderNumThrophies}
	}
	if data != nil {
		size := data.Size
		*data = TrophyGameData{Size: size}
	}

	logger.Printf("%-132s %s returned placeholder trophy game info (contextId=%s, handleId=%s, trophies=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceNpTrophyGetGameInfo"),
		color.Yellow.Sprintf("0x%X", contextId),
		color.Yellow.Sprintf("0x%X", handleId),
		color.Yellow.Sprintf("%d", PlaceholderNumThrophies),
	)
	return 0
}
