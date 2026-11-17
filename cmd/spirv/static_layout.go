package spirv

import (
	"fmt"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	spirvStructs "github.com/LamkasDev/sharkie/cmd/spirv/structs"
)

type SpirvShaderStaticLayout map[*gcnSpec.Instruction]ShaderResourceBinding

func BuildStaticLayout(resources []SpirvShaderResource, shader *gcn.GcnShader) SpirvShaderStaticLayout {
	layout := make(map[*gcnSpec.Instruction]ShaderResourceBinding)
	var sampledImageIndex, storageImageIndex uint32
	if shader.Stage < gcn.GcnShaderStageVertex || shader.Stage > gcn.GcnShaderStageCompute {
		panic(fmt.Sprintf("unsupported resource-binding shader stage %s", shader.Stage))
	}

	// Memory slots are relative to the stage's push constant range base.
	// Stages sharing the vertex range take consecutive regions of it, and a
	// dispatch binds its compute shader alone.
	var translationBufferIndex uint32
	if shader.Stage < gcn.GcnShaderStageFragment {
		translationBufferIndex = uint32(shader.Stage-gcn.GcnShaderStageVertex) * spirvStructs.MemoryBindingsPerStage
	}
	translationBufferEnd := translationBufferIndex + spirvStructs.MemoryBindingsPerStage

	// Image indices are relative to the stage's image table base. Geometry
	// shaders share the vertex push constant range, so they follow its images.
	var imageIndexStart uint32
	if shader.Stage == gcn.GcnShaderStageGeometry {
		imageIndexStart = spirvStructs.GeometryImageBindingOffset
	}
	sampledImageIndex, storageImageIndex = imageIndexStart, imageIndexStart

	for _, resource := range resources {
		var isStorage bool
		var isValid bool
		switch kind := resource.Kind.(type) {
		case ImageAccessKind:
			switch kind {
			case ImageAccessLoad, ImageAccessSample:
				isStorage = false
				isValid = true
			case ImageAccessStore, ImageAccessAtomic:
				isStorage = true
				isValid = true
			}
		case BufferAccessKind:
			switch kind {
			case BufferAccessLoad:
				isStorage = false
				isValid = true
			case BufferAccessStore:
				isStorage = true
				isValid = true
			}
		case MemoryAccessKind:
			switch kind {
			case MemoryAccessLoad:
				isStorage = false
				isValid = true
			}
		}
		if !isValid {
			continue
		}

		var bindingIndex uint32
		if resource.Type == SpirvShaderResourceTypeImage {
			if max(sampledImageIndex, storageImageIndex)-imageIndexStart >= spirvStructs.MaxImagesPerStage {
				panic(fmt.Sprintf("%s shader 0x%X exceeds %d image bindings at dword 0x%X", shader.Stage, shader.Address, spirvStructs.MaxImagesPerStage, resource.Instruction.DwordOffset))
			}
			if isStorage {
				bindingIndex = storageImageIndex
				storageImageIndex++
			} else {
				bindingIndex = sampledImageIndex
				sampledImageIndex++
			}
		} else {
			if translationBufferIndex >= translationBufferEnd {
				panic(fmt.Sprintf("%s shader 0x%X exceeds %d memory bindings at dword 0x%X", shader.Stage, shader.Address, spirvStructs.MemoryBindingsPerStage, resource.Instruction.DwordOffset))
			}
			bindingIndex = translationBufferIndex
			translationBufferIndex++
		}

		layout[resource.Instruction] = ShaderResourceBinding{
			Instruction:  resource.Instruction,
			Type:         resource.Type,
			Kind:         resource.Kind,
			BindingIndex: bindingIndex,
		}
	}

	return layout
}
