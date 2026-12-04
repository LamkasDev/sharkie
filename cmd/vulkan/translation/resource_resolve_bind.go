package translation

import (
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gcn"
	gcnSpec "github.com/LamkasDev/sharkie/cmd/lib_structs/gcn/spec"
	"github.com/LamkasDev/sharkie/cmd/lib_structs/gpu"
)

// resolveStage indexes a bind's shaders in the order they are resolved.
type resolveStage int

const (
	resolveStageVertex resolveStage = iota
	resolveStageFragment
	resolveStageGeometry
	resolveStageCompute
	resolveStageCount
)

// resolvedBind holds one bind's resolved accesses in stage order, where each
// stage's accesses end (cumulatively) and the fetch shader its vertex shader
// calls. Resolution reads only user data and guest memory, so it can run
// ahead of recording on another goroutine.
type resolvedBind struct {
	resolvedAccesses
	ends              [resolveStageCount]resourceAccessCounts
	fetchAddress      uintptr
	fetchInstructions []*gcnSpec.Instruction
}

// counts returns how many accesses of each kind were resolved so far.
func (r *resolvedAccesses) counts() resourceAccessCounts {
	return resourceAccessCounts{len(r.images), len(r.buffers), len(r.memory)}
}

// stageBuffers returns the buffer accesses one stage resolved.
func (r *resolvedBind) stageBuffers(stage resolveStage) []ResolvedBufferAccess {
	start := 0
	if stage > 0 {
		start = r.ends[stage-1].buffers
	}

	return r.buffers[start:r.ends[stage].buffers]
}

// resolveBind resolves a bind's shaders in stage order into out, overlaying
// scalar loads with the const RAM dumps in shadow. Safe off the render
// thread; it touches no Vulkan or translation state.
func (t *GpuTranslator) resolveBind(bind *gpu.LiverpoolBindResources, shadow *gpu.DwordBlocks, out *resolvedBind) {
	t.userDataBuffersMutex.Lock()
	userData, _ := gpu.GetUserDataSnapshot(bind.UserDataHash)
	t.userDataBuffersMutex.Unlock()
	out.images, out.buffers, out.memory = out.images[:0], out.buffers[:0], out.memory[:0]

	// The fetch shader is found before resolving, as its accesses resolve
	// in place of the vertex shader's call.
	out.fetchAddress, out.fetchInstructions = 0, nil
	if shader := bind.VertexShader; shader != nil {
		out.fetchAddress = t.GetFetchShaderPC(shader, userData[:], shadow)
		out.fetchInstructions = fetchShaderInstructions(out.fetchAddress)
	}

	shaders := [resolveStageCount]*gcn.GcnShader{bind.VertexShader, bind.FragmentShader, bind.GeometryShader, bind.ComputeShader}
	for stage, shader := range shaders {
		if shader != nil {
			t.resolveResourcesInto(shader, userData[:], shadow, &out.resolvedAccesses)
		}
		out.ends[stage] = out.counts()
	}
}
