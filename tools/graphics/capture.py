"""Launch any game for F9 dumps and optional RenderDoc capture."""
import argparse
import json
import os
from pathlib import Path
import shlex
import shutil
import signal
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from investigation import create_run, guard, live_pid, record_pid, run_arguments, run_plain
from renderdoc_setup import load_renderdoc


def collect(root, source):
    meta = json.loads((root / "run.json").read_text())
    destination = root / "f9"
    destination.mkdir(exist_ok=True)
    count = 0
    for path in source.glob("frame_*.*"):
        if path.suffix in (".txt", ".png") and path.stat().st_mtime >= meta["started"]:
            shutil.copy2(path, destination / path.name)
            count += 1
    print(f"Saved {count} F9 files to {destination}", flush=True)


def injected_run(args, root):
    # Use the manifest belonging to these bindings, with its library path
    # redirected to this build. No global Vulkan/RenderDoc installation edits.
    build = args.renderdoc or os.environ.get("RENDERDOC_BUILD")
    if not build:
        raise ValueError("specify --renderdoc BUILD or RENDERDOC_BUILD; use --plain for F9 only")
    build = Path(build).resolve()
    manifest = json.loads((build / "lib" / "renderdoc_capture.json").read_text())
    manifest["layer"]["library_path"] = str(build / "lib" / "librenderdoc.so")
    layer = root / "layer"
    layer.mkdir()
    (layer / "renderdoc_capture.json").write_text(json.dumps(manifest, indent=2))
    environment = {
        "VK_LAYER_PATH": str(layer) + os.pathsep + os.environ.get(
            "VK_LAYER_PATH", "/usr/share/vulkan/explicit_layer.d:/etc/vulkan/explicit_layer.d"),
        "VK_INSTANCE_LAYERS": ":".join(filter(None, [os.environ.get("VK_INSTANCE_LAYERS"), "VK_LAYER_RENDERDOC_Capture"])),
        "ENABLE_VULKAN_RENDERDOC_CAPTURE": "1",
        "LD_LIBRARY_PATH": str(build / "lib") + os.pathsep + os.environ.get("LD_LIBRARY_PATH", ""),
        "SHARKIE_VULKAN_VALIDATION": "1" if args.validation else "0",
    }
    environment.update(fault_environment(args))
    for variable in manifest["layer"].get("disable_environment", {}):
        environment[variable] = "0"
    rd = load_renderdoc(build)
    modifications = []
    for name, value in environment.items():
        modification = rd.EnvironmentModification()
        modification.name, modification.value = name, value
        modification.mod, modification.sep = rd.EnvMod.Set, rd.EnvSep.NoSep
        modifications.append(modification)
    # InitialiseReplay probes GPUs on a background thread. Capture-layer
    # variables belong only to the child, or that probe captures itself.
    rd.InitialiseReplay(rd.GlobalEnvironment(), [])
    target = None
    pid = None
    try:
        opts = rd.CaptureOptions()
        opts.softMemoryLimit = 2048
        # ExecuteAndInject launches native code; redirect native stdout/stderr.
        with (root / "console.log").open("wb") as log:
            saved = [os.dup(1), os.dup(2)]
            try:
                os.dup2(log.fileno(), 1)
                os.dup2(log.fileno(), 2)
                result = rd.ExecuteAndInject(str(args.binary.resolve()), str(root),
                                             shlex.quote(str(args.game.resolve())), modifications,
                                             str(root / "capture"), opts, False)
            finally:
                os.dup2(saved[0], 1)
                os.dup2(saved[1], 2)
                for fd in saved:
                    os.close(fd)
        if result.result != rd.ResultCode.Succeeded:
            raise RuntimeError(f"RenderDoc launch: {result.result}")
        target = rd.CreateTargetControl("", result.ident, "Sharkie investigation", True)
        if target is None:
            raise RuntimeError("RenderDoc target control unavailable")
        pid = target.GetPID()
        record_pid(root, pid)
        captures = []

        def tick():
            request = root / "capture-request"
            if request.exists():
                request.unlink()
                target.TriggerCapture(1)
                print("TRIGGER CAPTURE", flush=True)
            msg = target.ReceiveMessage(None)
            if msg.type == rd.TargetControlMessageType.NewCapture:
                capture = msg.newCapture
                item = {"path": capture.path, "frame": capture.frameNumber, "id": capture.captureId}
                captures.append(item)
                (root / "captures.json").write_text(json.dumps(captures, indent=2))
                print("CAPTURE", item, flush=True)
            elif msg.type == rd.TargetControlMessageType.Disconnected:
                (root / "stop-request").touch()

        reason = guard(root, pid, args, tick)
        (root / "exit.json").write_text(json.dumps({"reason": reason, "captures": len(captures)}))
        print("STOP", reason, flush=True)
    finally:
        if target is not None:
            target.Shutdown()
        if pid is not None:
            try:
                if live_pid(root) == pid:
                    os.kill(pid, signal.SIGTERM)
            except (OSError, ValueError, StopIteration):
                pass
        rd.ShutdownReplay()


def fault_environment(args):
    environment = {}
    if args.failure_dump or args.gpu_progress:
        environment["SHARKIE_GPU_FAILURE_DUMP"] = "1"
    if args.gpu_progress:
        environment["SHARKIE_GPU_PROGRESS"] = "1"
    if args.fault_stop_unmapped:
        environment["SHARKIE_GPU_FAULT_STOP_UNMAPPED"] = "1"
    if args.fault_final_only:
        environment["SHARKIE_GPU_FAULT_FINAL_ONLY"] = "1"
    return environment


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    p = commands.add_parser("run")
    run_arguments(p)
    p.add_argument("--renderdoc", type=Path, help="matching RenderDoc build containing lib/renderdoc.so")
    p.add_argument("--plain", action="store_true", help="no RenderDoc, just F9 and log capture")
    p.add_argument("--failure-dump", action="store_true", help="save the failed GPU submission")
    p.add_argument("--gpu-progress", action="store_true", help="record GPU completion markers; enables failure dumps")
    p.add_argument("--fault-stop-unmapped", action="store_true", help="fault overlay: stop on unmapped fragment-buffer bindings")
    p.add_argument("--fault-final-only", action="store_true", help="fault overlay: save submission data only after a Vulkan failure, reducing disk overhead")
    p.add_argument("--dump-dir", type=Path, default=Path.home() / ".cache/sharkie/dump")
    for command in ("request", "stop", "collect"):
        p = commands.add_parser(command)
        p.add_argument("run", type=Path)
        if command == "collect":
            p.add_argument("--dump-dir", type=Path, default=Path.home() / ".cache/sharkie/dump")
    args = parser.parse_args()
    if args.command == "run":
        root = create_run(args, "graphics")
        try:
            if args.plain:
                run_plain(args, root, fault_environment(args))
            else:
                injected_run(args, root)
        finally:
            collect(root, args.dump_dir)
    elif args.command == "collect":
        collect(args.run.resolve(), args.dump_dir)
    else:
        live_pid(args.run)
        (args.run / ("capture-request" if args.command == "request" else "stop-request")).touch()


if __name__ == "__main__":
    main()
