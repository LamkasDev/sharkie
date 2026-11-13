package ajm

import (
	"github.com/LamkasDev/sharkie/cmd/elf"
)

// RegisterAjmStubs registers the libSceAjm audio decoder functions.
func RegisterAjmStubs() {
	// Setup functions.
	elf.RegisterStub("libSceAjm", "sceAjmInitialize", libSceAjm_sceAjmInitialize)
	elf.RegisterStub("libSceAjm", "sceAjmFinalize", libSceAjm_sceAjmFinalize)
	elf.RegisterStub("libSceAjm", "sceAjmModuleRegister", libSceAjm_sceAjmModuleRegister)
	elf.RegisterStub("libSceAjm", "sceAjmModuleUnregister", libSceAjm_sceAjmModuleUnregister)
	elf.RegisterStub("libSceAjm", "sceAjmMemoryRegister", libSceAjm_sceAjmMemoryRegister)
	elf.RegisterStub("libSceAjm", "sceAjmMemoryUnregister", libSceAjm_sceAjmMemoryUnregister)

	// Instance functions.
	elf.RegisterStub("libSceAjm", "sceAjmInstanceCreate", libSceAjm_sceAjmInstanceCreate)
	elf.RegisterStub("libSceAjm", "sceAjmInstanceDestroy", libSceAjm_sceAjmInstanceDestroy)
	elf.RegisterStub("libSceAjm", "sceAjmInstanceCodecType", libSceAjm_sceAjmInstanceCodecType)

	// Batch functions.
	elf.RegisterStub("libSceAjm", "sceAjmBatchJobControlBufferRa", libSceAjm_sceAjmBatchJobControlBufferRa)
	elf.RegisterStub("libSceAjm", "sceAjmBatchJobRunBufferRa", libSceAjm_sceAjmBatchJobRunBufferRa)
	elf.RegisterStub("libSceAjm", "sceAjmBatchJobRunSplitBufferRa", libSceAjm_sceAjmBatchJobRunSplitBufferRa)
	elf.RegisterStub("libSceAjm", "sceAjmBatchJobInlineBuffer", libSceAjm_sceAjmBatchJobInlineBuffer)
	elf.RegisterStub("libSceAjm", "sceAjmBatchStartBuffer", libSceAjm_sceAjmBatchStartBuffer)
	elf.RegisterStub("libSceAjm", "sceAjmBatchWait", libSceAjm_sceAjmBatchWait)
	elf.RegisterStub("libSceAjm", "sceAjmBatchCancel", libSceAjm_sceAjmBatchCancel)
}
