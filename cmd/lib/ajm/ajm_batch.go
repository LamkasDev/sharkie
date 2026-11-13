package ajm

import (
	"unsafe"

	. "github.com/LamkasDev/sharkie/cmd/lib_structs/ajm"
)

// void* sceAjmBatchJobControlBufferRa(void* buffer, uint32_t instance, uint64_t flags, void* sidebandIn, size_t sidebandInSize,
// void* sidebandOut, size_t sidebandOutSize, void* returnAddress)
func libSceAjm_sceAjmBatchJobControlBufferRa(buffer uintptr, instanceId uint32, flags uint64, sidebandIn uintptr, sidebandInSize uint64, sidebandOut uintptr, sidebandOutSize uint64, returnAddress uintptr) uintptr {
	return WriteControlJob(buffer, instanceId, flags, sidebandIn, sidebandInSize, sidebandOut, sidebandOutSize, returnAddress)
}

// void* sceAjmBatchJobRunBufferRa(void* buffer, uint32_t instance, uint64_t flags, void* in, size_t inSize,
// void* out, size_t outSize, void* sidebandOut, size_t sidebandOutSize, void* returnAddress)
func libSceAjm_sceAjmBatchJobRunBufferRa(buffer uintptr, instanceId uint32, flags uint64, in uintptr, inSize uint64, out uintptr, outSize uint64, sidebandOut uintptr, sidebandOutSize uint64, returnAddress uintptr) uintptr {
	return WriteRunJob(buffer, instanceId, flags,
		[]Buffer{{Address: in, Size: inSize}},
		[]Buffer{{Address: out, Size: outSize}},
		sidebandOut, sidebandOutSize, returnAddress)
}

// void* sceAjmBatchJobRunSplitBufferRa(void* buffer, uint32_t instance, uint64_t flags, const SceAjmBuffer* in, size_t inCount,
// const SceAjmBuffer* out, size_t outCount, void* sidebandOut, size_t sidebandOutSize, void* returnAddress)
func libSceAjm_sceAjmBatchJobRunSplitBufferRa(buffer uintptr, instanceId uint32, flags uint64, in uintptr, inCount uint64, out uintptr, outCount uint64, sidebandOut uintptr, sidebandOutSize uint64, returnAddress uintptr) uintptr {
	var inputs, outputs []Buffer
	if in != 0 && inCount != 0 {
		inputs = unsafe.Slice((*Buffer)(unsafe.Pointer(in)), inCount)
	}
	if out != 0 && outCount != 0 {
		outputs = unsafe.Slice((*Buffer)(unsafe.Pointer(out)), outCount)
	}

	return WriteRunJob(buffer, instanceId, flags, inputs, outputs, sidebandOut, sidebandOutSize, returnAddress)
}

// void* sceAjmBatchJobInlineBuffer(void* buffer, const void* data, size_t size, const void** batchAddress)
func libSceAjm_sceAjmBatchJobInlineBuffer(buffer uintptr, data uintptr, size uint64, batchAddressOut uintptr) uintptr {
	return WriteInlineBuffer(buffer, data, size, batchAddressOut)
}

// int sceAjmBatchStartBuffer(uint32_t context, const void* batch, uint32_t size, int priority, SceAjmBatchError* error, uint32_t* batchId)
func libSceAjm_sceAjmBatchStartBuffer(contextId uint32, batch uintptr, size uint32, priority int32, batchError uintptr, batchIdOut *uint32) uintptr {
	ctx := GetContext(contextId)
	if ctx == nil {
		return ErrorInvalidContext
	}
	if batchIdOut == nil {
		return ErrorInvalidParameter
	}
	id, err := ctx.BatchStart(batch, size)
	if err != 0 {
		return uintptr(err)
	}
	*batchIdOut = id

	return 0
}

// int sceAjmBatchWait(uint32_t context, uint32_t batch, uint32_t timeout, SceAjmBatchError* error)
func libSceAjm_sceAjmBatchWait(contextId uint32, batchId uint32, timeout uint32, batchError uintptr) uintptr {
	ctx := GetContext(contextId)
	if ctx == nil {
		return ErrorInvalidContext
	}

	return uintptr(ctx.BatchWait(batchId))
}

// int sceAjmBatchCancel(uint32_t context, uint32_t batch)
func libSceAjm_sceAjmBatchCancel(contextId uint32, batchId uint32) uintptr {
	ctx := GetContext(contextId)
	if ctx == nil {
		return ErrorInvalidContext
	}

	return uintptr(ctx.BatchCancel(batchId))
}
