package net

import (
	"github.com/LamkasDev/sharkie/cmd/elf"
	"github.com/LamkasDev/sharkie/cmd/emu"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/gookit/color"
)

func RegisterNetStubs() {
	// Setup functions.
	elf.RegisterStub("libSceNet", "sceNetErrnoLoc", libSceNet_sceNetErrnoLoc)
	elf.RegisterStub("libSceNet", "sceNetGetMacAddress", libSceNet_sceNetGetMacAddress)
	elf.RegisterStub("libSceNet", "sceNetPoolCreate", libSceNet_sceNetPoolCreate)
	elf.RegisterStub("libSceNet", "sceNetInetPton", libSceNet_sceNetInetPton)
	elf.RegisterStub("libSceNet", "sceNetInetNtop_0", libSceNet_sceNetInetNtop_0)
	elf.RegisterStub("libSceNet", "sceNetInetNtop", libSceNet_sceNetInetNtop)

	// Epoll functions.
	elf.RegisterStub("libSceNet", "sceNetEpollWait_0", libSceNet_stub2)
	elf.RegisterStub("libSceNet", "sceNetEpollWait", libSceNet_stub2)

	// Recv functions.
	elf.RegisterStub("libSceNet", "sceNetRecvfrom", libSceNet_sceNetRecvfrom)

	elf.RegisterStub("libSceNet", "sceNetTerm", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetInit", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetPoolDestroy", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetSocketClose", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetBind", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetSetsockopt", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetSocket", libSceNet_stub)
	elf.RegisterStub("libSceNet", "sceNetHtons", libSceNet_stub)
}

func libSceNet_stub2() uintptr {
	return 0
}

func libSceNet_stub() uintptr {
	logger.Printf(
		"%-132s hi from %s :3\n",
		emu.GlobalModuleManager.GetCallSiteText(),
		color.Magenta.Sprintf("generic stub"),
	)

	return 0
}
