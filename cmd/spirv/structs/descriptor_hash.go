package structs

import (
	"encoding/binary"
	"math"
	"unsafe"

	"github.com/cespare/xxhash"
)

// Changing either descriptor's size breaks the build here: add any new field
// to its packer below, then update the expected size.
var (
	_ = [1]struct{}{}[unsafe.Sizeof(ImageDescriptor{})-40]
	_ = [1]struct{}{}[unsafe.Sizeof(SamplerDescriptor{})-52]
)

// descriptorPacker packs fields into a fixed buffer for cheap hashing.
type descriptorPacker struct {
	buffer [64]byte
	length int
}

// u8 appends one byte.
func (p *descriptorPacker) u8(value uint8) {
	p.buffer[p.length] = value
	p.length++
}

// flag appends a boolean as one byte.
func (p *descriptorPacker) flag(value bool) {
	if value {
		p.u8(1)
	} else {
		p.u8(0)
	}
}

// u16 appends a little-endian 16-bit value.
func (p *descriptorPacker) u16(value uint16) {
	binary.LittleEndian.PutUint16(p.buffer[p.length:], value)
	p.length += 2
}

// u64 appends a little-endian 64-bit value.
func (p *descriptorPacker) u64(value uint64) {
	binary.LittleEndian.PutUint64(p.buffer[p.length:], value)
	p.length += 8
}

// f32 appends a float's bit pattern.
func (p *descriptorPacker) f32(value float32) {
	binary.LittleEndian.PutUint32(p.buffer[p.length:], math.Float32bits(value))
	p.length += 4
}

// sum hashes the packed bytes.
func (p *descriptorPacker) sum() uint64 {
	return xxhash.Sum64(p.buffer[:p.length])
}

// Hash identifies an image descriptor for in-memory caches.
func (z *ImageDescriptor) Hash() uint64 {
	var p descriptorPacker
	p.u64(uint64(z.BaseAddress))
	p.u16(z.MinLod)
	p.u8(z.DataFormat)
	p.u8(z.NumFormat)
	p.u8(z.MType)
	p.u16(z.Width)
	p.u16(z.Height)
	p.u8(z.PerfModulation)
	p.flag(z.Interlaced)
	p.u8(z.DstSelX)
	p.u8(z.DstSelY)
	p.u8(z.DstSelZ)
	p.u8(z.DstSelW)
	p.u8(z.BaseLevel)
	p.u8(z.LastLevel)
	p.u8(z.TilingIndex)
	p.flag(z.Pow2Pad)
	p.flag(z.Atc)
	p.u8(z.Type)
	p.u16(z.Depth)
	p.u16(z.Pitch)
	p.u16(z.BaseArray)
	p.u16(z.LastArray)
	p.u16(z.MinLodWarn)

	return p.sum()
}

// Hash identifies a sampler descriptor for in-memory caches.
func (z *SamplerDescriptor) Hash() uint64 {
	var p descriptorPacker
	p.u8(z.ClampX)
	p.u8(z.ClampY)
	p.u8(z.ClampZ)
	p.u8(z.MaxAnisoRatio)
	p.u8(z.DepthCompareFunc)
	p.flag(z.ForceUnnormalized)
	p.u8(z.AnisoThreshold)
	p.flag(z.McCoordTrunc)
	p.flag(z.ForceDegamma)
	p.f32(z.AnisoBias)
	p.flag(z.TruncCoord)
	p.flag(z.DisableCubeWrap)
	p.u8(z.FilterMode)
	p.f32(z.MinLod)
	p.f32(z.MaxLod)
	p.u8(z.PerfMip)
	p.u8(z.PerfZ)
	p.f32(z.LodBias)
	p.f32(z.LodBiasSec)
	p.u8(z.XyMagFilter)
	p.u8(z.XyMinFilter)
	p.u8(z.ZFilter)
	p.u8(z.MipFilter)
	p.flag(z.MipPointPreclamp)
	p.flag(z.DisableLsbCeil)
	p.u16(z.BorderColorPtr)
	p.u8(z.BorderColorType)

	return p.sum()
}
