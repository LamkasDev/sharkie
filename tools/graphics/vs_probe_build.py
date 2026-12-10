"""Build an isolated overlay that records one vertex of a vertex shader's registers for chosen draws on the GPU."""
import argparse
import json
from pathlib import Path
import subprocess

REPO = Path(__file__).resolve().parents[2]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--out", type=Path, default=REPO / "build/investigations/vs-probe-build")
args = parser.parse_args()
root = args.out.resolve()
root.mkdir(parents=True, exist_ok=True)
replacements = {}


def replace_source(relative, changes):
    """Copy a source file with each hook inserted once and register it in the overlay."""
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
    """Register a probe source file under a new name in a package."""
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
    ("\t\tt.activeVertexShader = t.bindShader(shader, bind.VertexContext)\n",
     "\t\tt.vsProbeBind(shader, bind.VertexContext.FetchShaderInstructions)\n"
     "\t\tt.activeVertexShader = t.bindShader(shader, bind.VertexContext)\n"),
])
replace_source("cmd/vulkan/translation/gpu_translator_draw.go", [
    ("\tpushVs.ClipControl = clipControl\n",
     "\tpushVs.ClipControl = clipControl | t.vsProbeDraw(draw)\n"),
])
add_source("cmd/spirv/zz_vs_probe.go", "vs-probe-spirv.go.txt")
add_source("cmd/vulkan/translation/zz_vs_probe.go", "vs-probe-translator.go.txt")

overlay = root / "overlay.json"
overlay.write_text(json.dumps({"Replace": replacements}, indent=2))
binary = root / "sharkie"
subprocess.run(["go", "build", "-tags", "enable_mmap", f"-overlay={overlay}", "-o", str(binary), "./cmd"], cwd=REPO, check=True)
print(binary)
