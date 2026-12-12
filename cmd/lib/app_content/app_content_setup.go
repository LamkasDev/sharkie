package app_content

import (
	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/app_content"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/posix"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/system_service"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000001610
// __int64 __fastcall sceAppContentInitialize(__int64, __int64)
func libSceAppContent_sceAppContentInitialize(initParamPtr, bootParamPtr uintptr) uintptr {
	if GlobalAppContentInstance.IsInitialized {
		logger.Printf("%-132s %s failed (already initialized).\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentInitialize"),
		)
		return 0x809E0003
	}
	GlobalAppContentInstance.IsInitialized = true

	// Expose the DLC found next to the game; license-only DLC has no data to mount.
	for _, addon := range config.GameAddons {
		addcont := &AppContentAddcont{Addon: addon}
		addcont.Info.Status = AppContentAddcontDownloadStatusInstalled
		if !addon.HasData {
			addcont.Info.Status = AppContentAddcontDownloadStatusNoExtraData
		}
		CStringFixed(addcont.Info.EntitlementLabel.Data[:], addon.Source.EntitlementLabel())
		GlobalAppContentInstance.Addcont = append(GlobalAppContentInstance.Addcont, addcont)
	}

	// Send event.
	if len(GlobalAppContentInstance.Addcont) > 0 {
		event := system_service.SystemServiceEvent{
			Type: system_service.SystemServiceEventTypeEntitlementUpdate,
		}
		system_service.GlobalSystemService.EventQueue.Add(event)
	}

	logger.Printf("%-132s %s initialized app content.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceAppContentInitialize"),
	)
	return 0
}

// 0x0000000000001630
// __int64 __fastcall sceAppContentAppParamGetInt(unsigned int, __int64)
func libSceAppContent_sceAppContentAppParamGetInt(paramId AppContentAppParamId, outValuePtr uintptr) uintptr {
	if outValuePtr == 0 {
		logger.Printf("%-132s %s failed due to invalid pointer.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAppParamGetInt"),
		)
		return 0x809E0000
	}
	if GlobalAppContentInstance.ParamSfo == nil {
		logger.Printf("%-132s %s failed due to missing param.sfo.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAppParamGetInt"),
		)
		return 0x809E0000
	}

	// Read parameter.
	var value int32
	var ok bool
	switch paramId {
	case AppContentAppParamIdSkuFlag:
		value = AppContentAppParamSkuFlagFull
		ok = true
	case AppContentAppParamIdUserDefinedParam1:
		value, ok = GlobalAppContentInstance.ParamSfo.MapIntegers["USER_DEFINED_PARAM_1"]
	case AppContentAppParamIdUserDefinedParam2:
		value, ok = GlobalAppContentInstance.ParamSfo.MapIntegers["USER_DEFINED_PARAM_2"]
	case AppContentAppParamIdUserDefinedParam3:
		value, ok = GlobalAppContentInstance.ParamSfo.MapIntegers["USER_DEFINED_PARAM_3"]
	case AppContentAppParamIdUserDefinedParam4:
		value, ok = GlobalAppContentInstance.ParamSfo.MapIntegers["USER_DEFINED_PARAM_4"]
	default:
		logger.Printf("%-132s %s failed due to invalid parameter id %d.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceAppContentAppParamGetInt"),
			paramId,
		)
		return 0x809E0000
	}
	if !ok {
		value = 0
	}
	WriteResult(outValuePtr, uint32(value))

	logger.Printf("%-132s %s read parameter %d as %d.\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprint("sceAppContentAppParamGetInt"),
		paramId, value,
	)
	return 0
}
