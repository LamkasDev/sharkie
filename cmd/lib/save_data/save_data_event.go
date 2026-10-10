package save_data

import (
	"bytes"

	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/save_data"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x000000000002CE00
// __int64 __fastcall sceSaveDataGetEventResult(int, int)
func libSceSaveData_sceSaveDataGetEventResult(_ uintptr, result *SaveDataEvent) uintptr {
	if result == nil {
		return SaveDataErrorParameter
	}
	event, ok := GlobalSaveDataManager.PopEvent()
	if !ok {
		return SaveDataErrorNotFound
	}
	*result = event

	logger.Printf("%-132s %s returned event %s (code=%s, user=%s, dir=%s).\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceSaveDataGetEventResult"),
		color.Yellow.Sprintf("0x%X", event.Type),
		color.Yellow.Sprintf("0x%X", event.ErrorCode),
		color.Green.Sprint(event.UserId),
		color.Blue.Sprint(bytes.TrimRight(event.DirName.Data[:], "\x00")),
	)
	return 0
}
