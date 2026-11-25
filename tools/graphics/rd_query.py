"""Query a RenderDoc capture: action names, shader guest addresses, compute bindings, embedded GCN."""
import argparse
from pathlib import Path
import sys

from renderdoc_setup import load_renderdoc

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("capture", type=Path)
parser.add_argument("--renderdoc", type=Path)
commands = parser.add_subparsers(dest="command", required=True)
p = commands.add_parser("actions", help="list actions (draws, copies, passes) with copy source/destination")
p.add_argument("first", type=int)
p.add_argument("last", type=int)
p = commands.add_parser("shaders", help="print the guest address of each stage's shader at events")
p.add_argument("events", type=int, nargs="+")
p = commands.add_parser("compute", help="print a dispatch's size and bound compute resources")
p.add_argument("events", type=int, nargs="+")
p = commands.add_parser("gcn", help="print the GCN disassembly embedded in a stage's SPIR-V")
p.add_argument("event", type=int)
p.add_argument("--stage", choices=["vertex", "pixel", "compute"], default="vertex")
args = parser.parse_args()

rd = load_renderdoc(args.renderdoc)
rd.InitialiseReplay(rd.GlobalEnvironment(), [])
capture = rd.OpenCaptureFile()
if not capture.OpenFile(str(args.capture.resolve()), "", None).OK():
    sys.exit("cannot open capture")
result, replay = capture.OpenCapture(rd.ReplayOptions(), None)
capture.Shutdown()
if replay is None:
    sys.exit(f"cannot replay capture: {result}")
stages = {"vertex": rd.ShaderStage.Vertex, "pixel": rd.ShaderStage.Pixel, "compute": rd.ShaderStage.Compute}


def flatten(actions):
    for action in actions:
        yield action
        yield from flatten(action.children)


def module_name(resource):
    names = [r.name for r in replay.GetResources() if r.resourceId == resource]
    return names[0] if names else str(resource)


try:
    actions = {a.eventId: a for a in flatten(replay.GetRootActions())}
    structured = replay.GetStructuredFile()
    textures = {t.resourceId: t for t in replay.GetTextures()}
    if args.command == "actions":
        for event in sorted(e for e in actions if args.first <= e <= args.last):
            a = actions[event]
            print(event, a.GetName(structured), "count", a.numIndices, "copy", a.copySource, "->", a.copyDestination)
    elif args.command == "shaders":
        # Shader modules are named "Shader 0x<guest address>" by the translator.
        for event in args.events:
            replay.SetFrameEvent(event, False)
            state = replay.GetPipelineState()
            print(event, {name: module_name(state.GetShader(stage)) for name, stage in stages.items()})
    elif args.command == "compute":
        for event in args.events:
            replay.SetFrameEvent(event, True)
            state = replay.GetPipelineState()
            print("event", event, "groups", list(actions[event].dispatchDimension))
            for kind, resources in (("ro", state.GetReadOnlyResources(rd.ShaderStage.Compute)), ("rw", state.GetReadWriteResources(rd.ShaderStage.Compute))):
                for r in resources:
                    d = r.descriptor
                    if d.resource == rd.ResourceId.Null():
                        continue
                    t = textures.get(d.resource)
                    shape = (t.width, t.height, t.format.Name()) if t else "buffer"
                    print(" ", kind, r.access.index, r.access.arrayElement, d.resource, shape, "view", d.format.Name())
    elif args.command == "gcn":
        # The SPIR-V carries each GCN instruction as an OpString; print them whole.
        replay.SetFrameEvent(args.event, True)
        reflection = replay.GetPipelineState().GetShaderReflection(stages[args.stage])
        raw = bytes(reflection.rawBytes)
        words = [int.from_bytes(raw[i:i + 4], "little") for i in range(0, len(raw), 4)]
        i = 5
        while i < len(words):
            length, opcode = words[i] >> 16, words[i] & 0xFFFF
            if opcode == 7:  # OpString
                text = raw[(i + 2) * 4:(i + length) * 4].split(b"\0")[0].decode(errors="replace")
                if text[:4] in ("SOP1", "SOP2", "SOPK", "SOPC", "SOPP", "VOP1", "VOP2", "VOP3", "VOPC", "SMRD", "MUBU", "MTBU", "MIMG", "DS  ", "EXP ", "VINT"):
                    print(" ".join(text.split()))
            i += max(length, 1)
finally:
    replay.Shutdown()
    rd.ShutdownReplay()
