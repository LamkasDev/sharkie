package translation

import (
	"github.com/LamkasDev/sharkie"
	"github.com/LamkasDev/sharkie/cmd/spirv/common"
	vk "github.com/goki/vulkan"
)

//go:generate glslc --target-env=vulkan1.2 ../../../data/shaders/rectlist.tesc -o ../../../data/shaders/rectlist_tesc.spv
//go:generate glslc --target-env=vulkan1.2 ../../../data/shaders/rectlist.tese -o ../../../data/shaders/rectlist_tese.spv
//go:generate glslc --target-env=vulkan1.2 ../../../data/shaders/quadlist.tesc -o ../../../data/shaders/quadlist_tesc.spv

// getAuxShaderModule returns an embedded helper shader's module, creating
// it into cache on first use.
func (t *GpuTranslator) getAuxShaderModule(path, name string, cache *vk.ShaderModule) (vk.ShaderModule, error) {
	t.auxShaderModulesMutex.Lock()
	defer t.auxShaderModulesMutex.Unlock()
	if *cache != vk.NullShaderModule {
		return *cache, nil
	}

	bytes, err := sharkie.Assets.ReadFile(path)
	if err != nil {
		return vk.NullShaderModule, err
	}
	module, err := t.createShaderModule(common.SpvBytesToWords(bytes), name)
	if err != nil {
		return vk.NullShaderModule, err
	}
	*cache = module

	return module, nil
}

// GetRectlistTescShader returns the control shader expanding rect list patches.
func (t *GpuTranslator) GetRectlistTescShader() (vk.ShaderModule, error) {
	return t.getAuxShaderModule("data/shaders/rectlist_tesc.spv", "Rectlist TESC", &t.rectlistTescShaderModule)
}

// GetRectlistTeseShader returns the evaluation shader shared by rect and quad lists.
func (t *GpuTranslator) GetRectlistTeseShader() (vk.ShaderModule, error) {
	return t.getAuxShaderModule("data/shaders/rectlist_tese.spv", "Rectlist TESE", &t.rectlistTeseShaderModule)
}

// GetQuadlistTescShader returns the control shader expanding quad list patches.
func (t *GpuTranslator) GetQuadlistTescShader() (vk.ShaderModule, error) {
	return t.getAuxShaderModule("data/shaders/quadlist_tesc.spv", "Quadlist TESC", &t.quadlistTescShaderModule)
}
