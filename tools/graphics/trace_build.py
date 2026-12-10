"""Build an isolated overlay that traces one vertex shader on the GPU and a CPU GCN interpreter."""
import argparse
import json
from pathlib import Path
import subprocess

REPO = Path(__file__).resolve().parents[2]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--out", type=Path, default=REPO / "build/investigations/trace-build")
args = parser.parse_args()
root = args.out.resolve()
root.mkdir(parents=True, exist_ok=True)
replacements = {}


def replace_source(relative, changes):
    source = REPO / relative
    code = source.read_text()
    for before, after in changes:
        if code.count(before) != 1:
            raise RuntimeError(f"expected one hook location in {relative}: {before}")
        code = code.replace(before, after)
    target = root / Path(relative).name
    target.write_text(code)
    replacements[str(source)] = str(target)


def add_source(relative, hook):
    target = root / Path(hook).name.replace(".go.txt", ".go")
    target.write_text((Path(__file__).parent / hook).read_text())
    replacements[str(REPO / relative)] = str(target)


replace_source("cmd/spirv/spirv_emitter_block.go", [
    ("\t\t\t\t\temitInstruction(b, instr, ctx)\n",
     "\t\t\t\t\temitInstruction(b, instr, ctx)\n\t\t\t\t\ttraceInstruction(b, instr, ctx, true)\n"),
    ("\t\temitInstruction(b, &block.Instructions[i], ctx)\n",
     "\t\temitInstruction(b, &block.Instructions[i], ctx)\n\t\ttraceInstruction(b, &block.Instructions[i], ctx, false)\n"),
])
replace_source("cmd/vulkan/translation/gpu_translator_bind_resources.go", [
    ("\t\tbind.VertexContext.MubufFormats = resolvedMubufFormats(resolved.stageBuffers(resolveStageVertex))\n",
     "\t\ttraceAccesses := resolved.stageBuffers(resolveStageVertex)\n"
     "\t\tbind.VertexContext.MubufFormats = resolvedMubufFormats(traceAccesses)\n"
     "\t\tif traceUserData, ok := gpu.GetUserDataSnapshot(bind.UserDataHash); ok {\n"
     "\t\t\tt.traceBind(shader, bind.VertexContext.FetchShaderInstructions, traceAccesses, traceUserData[:])\n"
     "\t\t}\n"),
])
add_source("cmd/spirv/zz_trace_hook.go", "trace-hook-spirv.go.txt")
add_source("cmd/vulkan/translation/zz_trace_hook.go", "trace-hook-translator.go.txt")

overlay = root / "overlay.json"
overlay.write_text(json.dumps({"Replace": replacements}, indent=2))
binary = root / "sharkie"
subprocess.run(["go", "build", "-tags", "enable_mmap", f"-overlay={overlay}", "-o", str(binary), "./cmd"], cwd=REPO, check=True)
print(binary)
