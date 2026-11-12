"""Build an isolated overlay that preserves shader/binding data for GPU faults."""
import argparse
import json
from pathlib import Path
import subprocess

REPO = Path(__file__).resolve().parents[2]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--out",type=Path,default=REPO/"build/investigations/gpu-fault-build")
parser.add_argument("--native-readbacks",action="store_true",help="add bounded, file-triggered native attachment readbacks")
args = parser.parse_args()
root = args.out.resolve()
root.mkdir(parents=True,exist_ok=True)
replacements = {}
def replace_source(relative, changes):
    source = REPO/relative
    code = source.read_text()
    for before,after in changes:
        if code.count(before) != 1:
            raise RuntimeError(f"expected one hook location in {relative}: {before}")
        code = code.replace(before,after)
    target = root/Path(relative).name
    target.write_text(code)
    replacements[str(source)] = str(target)

replace_source("cmd/vulkan/translation/gpu_translator_shader.go",[
    ("spirv.NewSpirvShader(gcnShader, context)", "compileFaultShader(gcnShader, context)"),
    ("\tif err = t.DumpShaderOnce(shader, context); err != nil {", "\tt.recordFaultShader(shader, key, context)\n\tif err = t.DumpShaderOnce(shader, context); err != nil {")])
replace_source("cmd/vulkan/translation/gpu_translator_bind_resources.go",[
    ("\tt.writeAddressTranslations(slice, scratch)","\tt.writeAddressTranslations(slice, scratch)\n\tt.recordFaultBindings(scratch, slice)")])
replace_source("cmd/vulkan/translation/resource_resolve_memory.go",[
    ("\tif t.IsDebugDumpEnabled() {", "\tt.recordFaultScalar(instr, address, offset, dwords)\n\tif t.IsDebugDumpEnabled() {")])
replace_source("cmd/lib/pad/pad_setup.go",[
    ('\tlogger.Printf("%-132s %s opened %s.\\n",', '\tlogger.Printf("Investigation input device: %T\\n", handle.Device)\n\tlogger.Printf("%-132s %s opened %s.\\n",')])
replace_source("cmd/renderer/renderer.go",[
    ("\t\tif IsDumpRequested() {", "\t\tif IsDumpRequested() && (len(graphicsStream.Draws)+len(computeStream.Draws)+len(graphicsStream.Dispatches)+len(computeStream.Dispatches) != 0) {")])
replace_source("cmd/vulkan/translation/gpu_translator_debug_dump.go",[
    ("func (t *GpuTranslator) DisableDebugDump() {", "func (t *GpuTranslator) DisableDebugDump() {\n\tif t.IsDebugDumpEnabled() {\n\t\tt.recordRequestedFaultSubmission()\n\t}")])
replace_source("cmd/vulkan/translation/gpu_translator.go",[
    ("\t\tif err := commandBuffer.SubmitAndWait", "\t\tt.recordFaultSubmission(commandBuffer)\n\t\tif err := commandBuffer.SubmitAndWait"),
    ("\t\t\tt.dumpFailedSubmission(err)","\t\t\tt.recordFaultResult(err)\n\t\t\tt.dumpFailedSubmission(err)")] + ([
    ("\t\tcommandBuffer.Submitted = true", "\t\tcommandBuffer.Submitted = true\n\t\tif !commandBuffer.HostOnly { t.recordNativeReadbacks() }")
] if args.native_readbacks else []))
if args.native_readbacks:
    probe = root/"readback_hook.go"
    probe.write_text((Path(__file__).parent/"readback-hook.go.txt").read_text())
    replacements[str(REPO/"cmd/vulkan/translation/investigation_readback.go")] = str(probe)
hook = root/"fault_hook.go"
hook.write_text((Path(__file__).parent/"fault-hook.go.txt").read_text())
replacements[str(REPO/"cmd/vulkan/translation/investigation_fault.go")] = str(hook)
overlay = root/"overlay.json"
overlay.write_text(json.dumps({"Replace":replacements},indent=2))
binary = root/"sharkie"
subprocess.run(["go","build","-overlay="+str(overlay),"-o",str(binary),"./cmd"],cwd=REPO,check=True)
print(binary)
