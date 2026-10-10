package translation

import (
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	vkGcn "github.com/LamkasDev/sharkie/cmd/vulkan/gcn"
	vk "github.com/goki/vulkan"
)

type samplerKey struct {
	descriptor uint64
	comparison bool
}

func (t *GpuTranslator) GetSampler(descriptor spirvStructs.SamplerDescriptor, comparison bool) (vk.Sampler, error) {
	key := samplerKey{descriptor: descriptor.Hash(), comparison: comparison}

	// Get already created sampler.
	t.samplersMutex.Lock()
	defer t.samplersMutex.Unlock()
	if sampler, ok := t.samplers[key]; ok {
		return sampler, nil
	}
	info := samplerCreateInfo(descriptor, comparison)
	var sampler vk.Sampler
	result := vk.CreateSampler(t.handles.Device, &info, nil, &sampler)
	if err := vulkan.NewError(result); err != nil {
		return vk.NullSampler, err
	}
	t.samplers[key] = sampler

	return sampler, nil
}

func samplerCreateInfo(descriptor spirvStructs.SamplerDescriptor, comparison bool) vk.SamplerCreateInfo {
	// Prepare parameters for sampler.
	anisotropyEnable := vk.Bool32(vk.False)
	if descriptor.MaxAnisoRatio > 0 {
		anisotropyEnable = vk.True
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
		MaxAnisotropy:    float32(descriptor.MaxAnisoRatio),
		CompareEnable:    compareEnable,
		CompareOp:        vkGcn.TranslateCompareOp(uint32(descriptor.DepthCompareFunc)),
		MinLod:           descriptor.MinLod,
		MaxLod:           descriptor.MaxLod,
		BorderColor:      vkGcn.TranslateBorderColorType(descriptor.BorderColorType),
	}
}
