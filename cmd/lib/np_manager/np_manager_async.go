package np_manager

import (
	"github.com/LamkasDev/sharkie/cmd/emu"
	. "github.com/LamkasDev/sharkie/cmd/lib_structs/np_manager"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

// 0x0000000000018AE0
// __int64 __fastcall sceNpCreateAsyncRequest(__int64)
func libSceNpManager_sceNpCreateAsyncRequest(param uintptr) uintptr {
	GlobalNpManager.Lock.Lock()
	requestId := GlobalNpManager.NextAsyncRequestId
	GlobalNpManager.NextAsyncRequestId++
	GlobalNpManager.AsyncRequests[requestId] = struct{}{}
	GlobalNpManager.Lock.Unlock()
	if logger.LogMisc {
		logger.Printf("%-132s %s created request %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpCreateAsyncRequest"),
			color.Yellow.Sprintf("0x%X", requestId),
		)
	}

	return uintptr(requestId)
}

// 0x0000000000018B30
// __int64 __fastcall sceNpDeleteRequest(unsigned int)
func libSceNpManager_sceNpDeleteRequest(requestId uint32) uintptr {
	GlobalNpManager.Lock.Lock()
	_, ok := GlobalNpManager.AsyncRequests[requestId]
	delete(GlobalNpManager.AsyncRequests, requestId)
	GlobalNpManager.Lock.Unlock()
	if !ok {
		logger.Printf("%-132s %s failed due to unknown request %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpDeleteRequest"),
			color.Yellow.Sprintf("0x%X", requestId),
		)
		return 0x80550003
	}

	return 0
}

// 0x0000000000018D80
// __int64 __fastcall sceNpPollAsync(unsigned int, __int64)
func libSceNpManager_sceNpPollAsync(requestId uint32, resultPtr *int32) uintptr {
	GlobalNpManager.Lock.Lock()
	_, ok := GlobalNpManager.AsyncRequests[requestId]
	GlobalNpManager.Lock.Unlock()
	if !ok {
		logger.Printf("%-132s %s failed due to unknown request %s.\n",
			emu.GlobalModuleManager.GetCallSiteText(),
			color.Magenta.Sprint("sceNpPollAsync"),
			color.Yellow.Sprintf("0x%X", requestId),
		)
		return 0x80550003
	}
	if resultPtr != nil {
		*resultPtr = 0
	}

	return 0
}
