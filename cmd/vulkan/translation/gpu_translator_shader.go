package translation

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/logger"
	"github.com/LamkasDev/sharkie/cmd/spirv"
	"github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
	"github.com/cespare/xxhash"
	vk "github.com/goki/vulkan"
)

// fetchCodeHash hashes the code of inlined fetch shader instructions.
func fetchCodeHash(fetch []*gcnSpec.Instruction) uint64 {
	digest := xxhash.New()
	var buffer [8]byte
	for _, instr := range fetch {
		binary.LittleEndian.PutUint32(buffer[0:], instr.Dwords[0])
		binary.LittleEndian.PutUint32(buffer[4:], instr.Dwords[1])
		_, _ = digest.Write(buffer[:4*instr.DwordLen])
	}

	return digest.Sum64()
}

// GetShaderWithContext returns the translated SPIR-V variant of a GCN
// shader for a context, translating and optionally dumping it on first use.
func (t *GpuTranslator) GetShaderWithContext(gcnShader *gcn.GcnShader, context common.SpirvShaderContext) (*spirv.SpirvShader, common.SpirvShaderKey) {
	key := common.SpirvShaderKey{
		Address:  gcnShader.Address,
		CodeHash: gcnShader.CodeHash,
	}
	switch c := context.(type) {
	case common.SpirvComputeShaderContext:
		key.ContextHash = c.Hash()
	case common.SpirvFragmentShaderContext:
		key.ContextHash = c.Hash()
	case common.SpirvVertexShaderContext:
		// The context hash covers the fetch shader's address, not its code.
		key.ContextHash = c.Hash() ^ fetchCodeHash(c.FetchShaderInstructions)
	}

	// Translation stays under the lock so each variant is translated once.
	// A cached variant translated from an earlier parse of the same code is
	// rebound to this parse's instructions.
	t.shadersMutex.Lock()
	defer t.shadersMutex.Unlock()
	if shader, ok := t.shaders[key]; ok {
		var fetch []*gcnSpec.Instruction
		if vertex, isVertex := context.(common.SpirvVertexShaderContext); isVertex {
			fetch = vertex.FetchShaderInstructions
		}
		if rebound := shader.Rebind(gcnShader, fetch); rebound != nil {
			t.shaders[key] = rebound
			return rebound, key
		}
		panic(fmt.Sprintf("shader 0x%X: cached translation does not match its re-parsed code", gcnShader.Address))
	}
	shader, err := spirv.NewSpirvShader(gcnShader, context)
	if err != nil {
		panic(err)
	}
	if err = t.DumpShaderOnce(shader, context); err != nil {
		panic(err)
	}
	t.shaders[key] = shader

	return shader, key
}

// bindShader translates a GCN shader for a context into a shader binding.
func (t *GpuTranslator) bindShader(gcnShader *gcn.GcnShader, context common.SpirvShaderContext) boundShader {
	shader, key := t.GetShaderWithContext(gcnShader, context)

	return boundShader{shader: shader, key: key}
}

// boundShaderModule returns the module of a bound shader, or a null module
// when none is bound.
func (t *GpuTranslator) boundShaderModule(bound boundShader) (vk.ShaderModule, error) {
	if bound.shader == nil {
		return vk.NullShaderModule, nil
	}

	return t.GetShaderModule(bound.key, bound.shader)
}

// GetShaderModule returns the cached module of a translated shader, creating it on first use.
func (t *GpuTranslator) GetShaderModule(key common.SpirvShaderKey, spirvShader *spirv.SpirvShader) (vk.ShaderModule, error) {
	if module, ok := t.shaderModules.get(key); ok {
		return module, nil
	}
	address := spirvShader.GcnShader.Address
	module, err := t.createShaderModule(spirvShader.Code, fmt.Sprintf("Shader 0x%X", address))
	if err != nil {
		return vk.NullShaderModule, fmt.Errorf("vkCreateShaderModule 0x%X: %w", address, err)
	}
	t.shaderModules.put(key, module)

	return module, nil
}

// createShaderModule creates a shader module from SPIR-V words and names it
// for debuggers.
func (t *GpuTranslator) createShaderModule(code []uint32, name string) (vk.ShaderModule, error) {
	var module vk.ShaderModule
	result := vk.CreateShaderModule(t.handles.Device, &vk.ShaderModuleCreateInfo{
		SType:    vk.StructureTypeShaderModuleCreateInfo,
		CodeSize: uint64(len(code) * 4),
		PCode:    code,
	}, nil, &module)
	if err := vulkan.NewError(result); err != nil {
		return vk.NullShaderModule, err
	}
	vulkan.SetDebugUtilsObjectName(t.handles.Instance, t.handles.Device, vk.ObjectTypeShaderModule, uint64(uintptr(unsafe.Pointer(module))), name)

	return module, nil
}

// DumpShaderOnce writes a translated shader to the game's shader cache
// directory and validates it with spirv-val, when shader logging is on and
// spirv-val is installed.
func (t *GpuTranslator) DumpShaderOnce(spirvShader *spirv.SpirvShader, context common.SpirvShaderContext) error {
	if !logger.LogShaders {
		return nil
	}

	// Check if tools available, otherwise skip.
	spirvValCheckCmd := exec.Command("spirv-val", "--help")
	if err := spirvValCheckCmd.Run(); err != nil {
		return nil
	}

	// Derive filename.
	shaderDir := filepath.Join(config.GetGameCacheDir(), "shaders")
	if err := os.MkdirAll(shaderDir, 0755); err != nil {
		return err
	}
	var textFilename string
	switch c := context.(type) {
	case common.SpirvVertexShaderContext:
		textFilename = filepath.Join(shaderDir, fmt.Sprintf("shader_0x%X_0x%X_%s.spv", spirvShader.GcnShader.Address, c.FetchShaderAddress, spirvShader.GcnShader.Stage))
	default:
		textFilename = filepath.Join(shaderDir, fmt.Sprintf("shader_0x%X_%s.spv", spirvShader.GcnShader.Address, spirvShader.GcnShader.Stage))
	}

	// Dump the recompiled shader.
	if err := os.WriteFile(textFilename, common.SpvWordsToBytes(spirvShader.Code), 0777); err != nil {
		return err
	}

	// Validate it.
	spirvValCmd := exec.Command("spirv-val", textFilename, "--relax-block-layout", "--scalar-block-layout", "--target-env", "vulkan1.2")
	spirvValCmd.Stderr = os.Stderr
	if err := spirvValCmd.Run(); err != nil {
		return fmt.Errorf("SPIR-V validation failed for %s shader 0x%X (dump: %s): %w", spirvShader.GcnShader.Stage, spirvShader.GcnShader.Address, textFilename, err)
	}

	// TODO: run spirv-opt.

	return nil
}
