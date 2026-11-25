package np_party

import "github.com/LamkasDev/sharkie/cmd/elf"

func RegisterNpPartyStubs() {
	// Setup functions.
	elf.RegisterStub("libSceNpParty", "sceNpPartyInitialize", libSceNpParty_sceNpPartyInitialize)
	elf.RegisterStub("libSceNpParty", "sceNpPartyTerminate", libSceNpParty_sceNpPartyTerminate)
}
