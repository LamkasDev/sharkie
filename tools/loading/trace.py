"""Build and launch isolated loading diagnostics with F8 snapshots/F10 restarts."""
import argparse
import json
from pathlib import Path
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from investigation import OUTPUT, REPO, create_run, run_arguments, run_plain

HERE = Path(__file__).resolve().parent
BUILD = OUTPUT / "loading-build"


def build(args):
    root = args.out.resolve()
    root.mkdir(parents=True, exist_ok=True)
    replacements = {}

    def overlay(relative, source, filename):
        path = root / filename
        path.write_text(source)
        replacements[str(REPO / relative)] = str(path)

    source = (REPO / "cmd/asm/stub.go").read_text()
    needle = "ctx.AX = stubInfo.Dispatcher(ctx)"
    assert source.count(needle) == 1
    source = source.replace(needle, """if InvestigationTrace != nil {
        InvestigationTrace(stubInfo, ctx, false)
    }
    ctx.AX = stubInfo.Dispatcher(ctx)
    if InvestigationTrace != nil {
        InvestigationTrace(stubInfo, ctx, true)
    }""")
    overlay("cmd/asm/stub.go", source, "stub.go")
    overlay("cmd/asm/investigation_hook.go", "package asm\nvar InvestigationTrace func(*StubInfo, *RegContext, bool)\n", "asm_hook.go")

    source = (REPO / "cmd/lib_structs/gpu/liverpool.go").read_text()
    needle = "l.UnfinishedSubmits.Add(1)"
    assert source.count(needle) == 1
    source = source.replace(needle, """if InvestigationPM4Trace != nil {
        InvestigationPM4Trace("submit", 0, indirectBuffers, -1)
    }
    """ + needle)
    overlay("cmd/lib_structs/gpu/liverpool.go", source, "liverpool.go")
    source = (REPO / "cmd/lib_structs/gpu/pm4_walker.go").read_text()
    needle = "graphicsStream.Reset()"
    source = source.replace(needle, """if InvestigationPM4Trace != nil {
        InvestigationPM4Trace("decode-before", l.FrameNumber, ringWork.GraphicsRing.Pending, -1)
    }
    """ + needle, 1)
    needle = "asm.GCFence.Store(false)"
    source = source.replace(needle, """if InvestigationPM4Trace != nil {
        flips := 0
        for _, command := range graphicsStream.Commands {
            if command.Type == LiverpoolCommandTypeFlip { flips++ }
        }
        InvestigationPM4Trace("decode-after", l.FrameNumber, ringWork.GraphicsRing.Pending, flips)
    }
    """ + needle, 1)
    overlay("cmd/lib_structs/gpu/pm4_walker.go", source, "pm4_walker.go")
    overlay("cmd/lib_structs/gpu/investigation_hook.go", 'package gpu\nimport . "github.com/LamkasDev/sharkie/cmd/lib_structs/gpu/pm4"\nvar InvestigationPM4Trace func(string, uint64, []PM4IndirectBuffer, int)\nvar InvestigationCrash func(any)\n', "gpu_hook.go")

    source = (REPO / "cmd/renderer/renderer.go").read_text()
    needle = "func (r *Renderer) ConsumeRingWork(done chan struct{}) {"
    assert source.count(needle) == 1
    source = source.replace(needle, needle + """
    defer func() {
        if failure := recover(); failure != nil {
            if gpu.InvestigationCrash != nil { gpu.InvestigationCrash(failure) }
            panic(failure)
        }
    }()
""", 1)
    overlay("cmd/renderer/renderer.go", source, "renderer.go")

    source = (REPO / "cmd/emu/signals_linux.go").read_text()
    needle = "logger.CleanupAndExit()"
    assert source.count(needle) == 2
    source = source.replace(needle, """if InvestigationGuestFault != nil { InvestigationGuestFault(signalContext) }
        """ + needle)
    overlay("cmd/emu/signals_linux.go", source, "signals_linux.go")
    overlay("cmd/emu/investigation_hook_linux.go", 'package emu\nimport "github.com/LamkasDev/sharkie/cmd/sys_struct"\nvar InvestigationGuestFault func(*sys_struct.SIGNAL_CONTEXT)\n', "emu_hook.go")

    source = (REPO / "cmd/patcher/patcher.go").read_text()
    needle = "func (p *Patcher) Patch(e *elf.Elf) error {"
    assert source.count(needle) == 1
    source = source.replace(needle, needle + """
    if err := investigationPatchGuest(e); err != nil { return err }
""", 1)
    overlay("cmd/patcher/patcher.go", source, "patcher.go")
    overlay("cmd/patcher/investigation_guest_patch.go", (HERE / "guest-patch.go.txt").read_text(), "guest_patch.go")

    source = (REPO / "cmd/app/app.go").read_text()
    source = source.replace('import (', 'import (\n"os"', 1)
    needle = "wasF9Down := false"
    assert source.count(needle) == 1
    source = source.replace(needle, needle + "\nwasF8Down := false")
    needle = "glfw.PollEvents()"
    assert source.count(needle) == 1
    source = source.replace(needle, needle + """
        if GlobalApplication.Window.GetKey(glfw.KeyF10) == glfw.Press {
            logger.Println("[loading] Restart requested with F10")
            os.Exit(75)
        }
        f8Down := GlobalApplication.Window.GetKey(glfw.KeyF8) == glfw.Press
        if f8Down && !wasF8Down && InvestigationSnapshot != nil {
            InvestigationSnapshot()
        }
        wasF8Down = f8Down
""")
    overlay("cmd/app/app.go", source, "app.go")
    overlay("cmd/app/investigation_hook.go", "package app\nvar InvestigationSnapshot func()\n", "app_hook.go")
    overlay("cmd/loading_hook.go", (HERE / "trace-hook.go.txt").read_text(), "loading_hook.go")
    overlay("cmd/profile_hook.go", (HERE.parent / "performance/profile-hook.go.txt").read_text(), "profile_hook.go")

    for filename in replacements.values():
        subprocess.run(["gofmt", "-w", filename], check=True)
    manifest = root / "overlay.json"
    manifest.write_text(json.dumps({"Replace": replacements}, indent=2))
    subprocess.run(["go", "build", "-overlay=" + str(manifest), "-o", str(root / "sharkie-loading"), "./cmd"], cwd=REPO, check=True)
    print(root / "sharkie-loading")


def run(args):
    session = args.out.resolve()
    session.mkdir(parents=True, exist_ok=False)
    print(f"SESSION {session}; F8 saves diagnostics, F10 restarts, closing the window stops.", flush=True)
    for attempt in range(1, args.attempts + 1):
        args.out = session / f"attempt-{attempt:03d}"
        root = create_run(args, "loading")
        meta = json.loads((root / "run.json").read_text())
        meta["port"] = args.port
        (root / "run.json").write_text(json.dumps(meta, indent=2))
        (session / "current-run").write_text(str(root))
        run_plain(args, root, {"SHARKIE_PROFILE_PORT": str(args.port), "SHARKIE_LOADING_AUTO_RESTART_SECONDS": str(args.auto_restart_seconds), "SHARKIE_LOADING_ISAAC_UNLOCK_FIX": "1" if args.isaac_unlock_fix else "0", "SHARKIE_LOADING_ISAAC_BINDING_FIX": "1" if args.isaac_binding_fix else "0"})
        result = json.loads((root / "exit.json").read_text())
        if result["code"] != 75 or (session / "stop-request").exists():
            return


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    p = commands.add_parser("build")
    p.add_argument("--out", type=Path, default=BUILD)
    p = commands.add_parser("run")
    run_arguments(p)
    p.set_defaults(binary=BUILD / "sharkie-loading", out=OUTPUT / "loading-session")
    p.add_argument("--port", type=int, default=6067)
    p.add_argument("--isaac-unlock-fix", action="store_true", help="Experimentally move Isaac cached-owner clear before mutex unlock in loaded code.")
    p.add_argument("--isaac-binding-fix", action="store_true", help="Experimentally keep one binding object across Isaac renderer callbacks.")
    p.add_argument("--attempts", type=int, default=100, choices=range(1, 101), metavar="1..100")
    p.add_argument("--auto-restart-seconds", type=float, default=0, help="Save a snapshot and restart after this many seconds; zero uses F10 only.")
    args = parser.parse_args()
    {"build": build, "run": run}[args.command](args)


if __name__ == "__main__":
    main()
