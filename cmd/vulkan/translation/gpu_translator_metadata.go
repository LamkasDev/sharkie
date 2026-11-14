package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
	. "github.com/LamkasDev/sharkie/cmd/spirv/common"
	"github.com/LamkasDev/sharkie/cmd/vulkan"
)

// Guests fast-clear render targets by filling their metadata (HTILE for
// depth, CMASK for color) with a compute shader or a DMA fill, leaving the
// pixels untouched. Vulkan images have no such metadata, so a fill of a
// tracked metadata buffer becomes a clear on the target's next use.

// metadataSurface is the render target that owns a metadata buffer.
type metadataSurface struct {
	surface *vulkan.VulkanSurface
	depth   bool
}

// trackDepthHtile records the depth surface that owns the bound HTILE buffer.
func (t *GpuTranslator) trackDepthHtile(bind *gpu.LiverpoolBindPipeline, surface *vulkan.VulkanSurface) {
	address := bind.DbHtileDataBase.Address()
	if surface == nil || address == 0 || !bind.DbZInfo.TileSurfaceEnable() {
		return
	}
	t.metadataSurfaces[address] = metadataSurface{surface: surface, depth: true}
}

// trackColorCmasks records the color surfaces that own the bound fast-clear CMASK buffers.
func (t *GpuTranslator) trackColorCmasks(bind *gpu.LiverpoolBindPipeline) {
	for slot, surface := range t.activeColorSurfaces {
		target := bind.ColorTargets[slot]
		address := target.Cmask.Address()
		if surface == nil || address == 0 || !target.Info.FastClear() {
			continue
		}
		t.metadataSurfaces[address] = metadataSurface{surface: surface}
	}
}

// handleMetadataClears invalidates targets whose metadata a compute shader overwrites.
func (t *GpuTranslator) handleMetadataClears(shader *gcn.GcnShader, accesses []ResolvedBufferAccess) {
	if len(t.metadataSurfaces) == 0 {
		return
	}

	// A shader that reads metadata is copying or decoding it, not clearing it.
	var cleared []metadataSurface
	for _, access := range accesses {
		owner, ok := t.metadataSurfaces[access.Descriptor.BaseAddress]
		if !ok {
			continue
		}
		if access.Kind != BufferAccessStore {
			return
		}
		cleared = append(cleared, owner)
	}

	// Encoding real metadata needs tiled addressing, which uses XOR; fills do not.
	if len(cleared) == 0 || shaderUsesXor(shader) {
		return
	}
	for _, owner := range cleared {
		owner.invalidate()
	}
}

// handleMetadataFill invalidates the target whose metadata a DMA fill starts at.
func (t *GpuTranslator) handleMetadataFill(address uintptr) {
	if owner, ok := t.metadataSurfaces[address]; ok {
		owner.invalidate()
	}
}

// invalidate makes the owner's next attachment load clear to its clear value.
func (owner metadataSurface) invalidate() {
	if owner.depth {
		owner.surface.DepthContentValid = false
		return
	}
	owner.surface.ContentValid = false
}

// shaderUsesXor reports whether a shader contains any bitwise XOR instruction.
func shaderUsesXor(shader *gcn.GcnShader) bool {
	for _, block := range shader.Cfg.Blocks {
		for i := range block.Instructions {
			instr := &block.Instructions[i]
			switch details := instr.Details.(type) {
			case *gcnSpec.ScalarDetails:
				if instr.Encoding == gcnSpec.EncSOP2 && (details.Op == gcnSpec.Sop2OpXorB32 || details.Op == gcnSpec.Sop2OpXorB64) {
					return true
				}
			case *gcnSpec.VectorDetails:
				// VOP3-encoded VOP2 operations may keep either opcode numbering.
				if details.Op == gcnSpec.Vop2OpXorB32 && (instr.Encoding == gcnSpec.EncVOP2 || instr.Encoding == gcnSpec.EncVOP3) ||
					details.Op == gcnSpec.Vop3OpXorB32 && instr.Encoding == gcnSpec.EncVOP3 {
					return true
				}
			case *gcnSpec.Vop3Details:
				if details.Op == gcnSpec.Vop3OpXorB32 {
					return true
				}
			}
		}
	}

	return false
}
