package app_content

import (
	"github.com/LamkasDev/sharkie/cmd/elf"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func RegisterAppContentStubs() {
	// Additional content (DLC) functions.
	elf.RegisterStub("libSceAppContent", "sceAppContentGetAddcontInfoList", libSceAppContent_sceAppContentGetAddcontInfoList)
	elf.RegisterStub("libSceAppContent", "sceAppContentGetAddcontInfo", libSceAppContent_sceAppContentGetAddcontInfo)
	elf.RegisterStub("libSceAppContent", "sceAppContentAddcontMount", libSceAppContent_sceAppContentAddcontMount)
	elf.RegisterStub("libSceAppContent", "sceAppContentAddcontUnmount", libSceAppContent_sceAppContentAddcontUnmount)
	elf.RegisterStub("libSceAppContent", "sceAppContentGetEntitlementKey", libSceAppContent_sceAppContentGetEntitlementKey)
	elf.RegisterStub("libSceAppContent", "sceAppContentAddcontEnqueueDownload", libSceAppContent_sceAppContentAddcontEnqueueDownload)

	// Setup functions.
	elf.RegisterStub("libSceAppContent", "sceAppContentInitialize", libSceAppContent_sceAppContentInitialize)
	elf.RegisterStub("libSceAppContent", "sceAppContentAppParamGetInt", libSceAppContent_sceAppContentAppParamGetInt)

	// Mount functions.
	elf.RegisterStub("libSceAppContent", "sceAppContentTemporaryDataMount2", libSceAppContent_sceAppContentTemporaryDataMount2)
}

func libSceAppContent_stub() uintptr {
	logger.Printf(
		"%-132s hi from %s :3\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprintf("generic stub"),
	)

	return 0
}
