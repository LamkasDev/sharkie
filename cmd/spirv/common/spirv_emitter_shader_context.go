package common

import (
	"github.com/cespare/xxhash"
)

func (z *SpirvVertexShaderContext) Hash() uint64 {
	var scratch [1024]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

func (z *SpirvFragmentShaderContext) Hash() uint64 {
	var scratch [1024]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}

func (z *SpirvComputeShaderContext) Hash() uint64 {
	var scratch [1024]byte
	data, _ := z.AppendHash(scratch[:0])
	return xxhash.Sum64(data)
}
