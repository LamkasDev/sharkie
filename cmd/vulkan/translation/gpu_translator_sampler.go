package translation

import (
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

// samplerKey identifies a sampler by its S# and comparison mode.
type samplerKey struct {
	descriptor uint64
	comparison bool
}

// GetSampler returns the cached sampler for an S#, creating it on first use.
func (t *GpuTranslator) GetSampler(descriptor spirvStructs.SamplerDescriptor, comparison bool) (vk.Sampler, error) {
	key := samplerKey{descriptor: descriptor.Hash(), comparison: comparison}

	if sampler, ok := t.samplers.get(key); ok {
		return sampler, nil
	}
	info := samplerCreateInfo(descriptor, comparison)
	var sampler vk.Sampler
	if err := vulkan.NewError(vk.CreateSampler(t.handles.Device, &info, nil, &sampler)); err != nil {
		return vk.NullSampler, err
	}
	t.samplers.put(key, sampler)

	return sampler, nil
}

// samplerCreateInfo translates an S# into sampler parameters; comparison
// enables its depth compare function.
func samplerCreateInfo(descriptor spirvStructs.SamplerDescriptor, comparison bool) vk.SamplerCreateInfo {
	// The aniso ratio only applies to aniso XY filters; games set it on
	// bilinear samplers too, where it must not widen the footprint (UE3's
	// unwrapped color-grading LUT then bled across slices). The field is
	// log2 of the ratio.
	anisotropyEnable := vk.Bool32(vk.False)
	maxAnisotropy := float32(1)
	if descriptor.MaxAnisoRatio > 0 && (vkGcn.IsAnisoFilter(descriptor.XyMagFilter) || vkGcn.IsAnisoFilter(descriptor.XyMinFilter)) {
		anisotropyEnable = vk.True
		maxAnisotropy = float32(uint32(1) << min(descriptor.MaxAnisoRatio, 4))
	}

	compareEnable := vk.Bool32(vk.False)
	if comparison {
		compareEnable = vk.True
	}

	return vk.SamplerCreateInfo{
		SType:            vk.StructureTypeSamplerCreateInfo,
		MagFilter:        vkGcn.TranslateFilter(descriptor.XyMagFilter),
		MinFilter:        vkGcn.TranslateFilter(descriptor.XyMinFilter),
		MipmapMode:       vkGcn.TranslateMipmapMode(descriptor.MipFilter),
		AddressModeU:     vkGcn.TranslateClampMode(descriptor.ClampX),
		AddressModeV:     vkGcn.TranslateClampMode(descriptor.ClampY),
		AddressModeW:     vkGcn.TranslateClampMode(descriptor.ClampZ),
		MipLodBias:       descriptor.LodBias,
		AnisotropyEnable: anisotropyEnable,
		MaxAnisotropy:    maxAnisotropy,
		CompareEnable:    compareEnable,
		CompareOp:        vkGcn.TranslateCompareOp(uint32(descriptor.DepthCompareFunc)),
		MinLod:           descriptor.MinLod,
		MaxLod:           descriptor.MaxLod,
		BorderColor:      vkGcn.TranslateBorderColorType(descriptor.BorderColorType),
	}
}
