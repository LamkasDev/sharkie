"""Build an isolated binary that reports VK_EXT_device_fault data on a device loss."""
import argparse
import json
from pathlib import Path
import subprocess

REPO = Path(__file__).resolve().parents[2]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--out", type=Path, default=REPO / "build/investigations/device-fault-build")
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


replace_source("cmd/app/app.go", [
    ("\t\t\"VK_KHR_dynamic_rendering\",\n", "\t\t\"VK_KHR_dynamic_rendering\",\n\t\t\"VK_EXT_device_fault\",\n"),
    ("\treturn unsafe.Pointer(memoryPriorityFeatures)\n",
     "\treturn vulkan.ProbeFaultFeatures(unsafe.Pointer(memoryPriorityFeatures))\n"),
])
replace_source("cmd/vulkan/translation/gpu_translator_failure_dump.go", [
    ("func (t *GpuTranslator) dumpFailedSubmission(err error) {\n",
     "func (t *GpuTranslator) dumpFailedSubmission(err error) {\n\tt.probeFaultReport()\n"),
])
add_source("cmd/vulkan/zz_device_fault.go", "device-fault-vulkan.go.txt")
add_source("cmd/vulkan/translation/zz_device_fault_report.go", "device-fault-report-translation.go.txt")

overlay = root / "overlay.json"
overlay.write_text(json.dumps({"Replace": replacements}, indent=2))
binary = root / "sharkie"
subprocess.run(["go", "build", "-tags", "enable_mmap", f"-overlay={overlay}", "-o", str(binary), "./cmd"], cwd=REPO, check=True)
print(binary)
