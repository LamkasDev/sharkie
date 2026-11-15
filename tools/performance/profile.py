"""Build an overlay-only profiling binary; capture native stacks and telemetry."""
import argparse
import datetime
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time
import urllib.request

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from investigation import REPO, OUTPUT, create_run, live_pid, positive, proc_stats, run_arguments, run_plain

HERE = Path(__file__).resolve().parent
BUILD = OUTPUT / "profile-build"


def fetch(url, path):
    try:
        with urllib.request.urlopen(url, timeout=3) as response:
            path.write_bytes(response.read())
    except (OSError, TimeoutError) as error:
        print(f"{path.name}: {error}", file=sys.stderr)


def build(args):
    root = args.out.resolve()
    root.mkdir(parents=True, exist_ok=True)
    hook = root / "profile_hook.go"
    shutil.copyfile(HERE / "profile-hook.go.txt", hook)
    overlay = root / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(REPO / "cmd" / "profile_hook.go"): str(hook)}}))
    binary = root / "sharkie-profile"
    subprocess.run(["go", "build", "-overlay=" + str(overlay), "-o", str(binary), "./cmd"], cwd=REPO, check=True)
    print(binary)


def capture(args):
    root = args.run.resolve()
    pid = live_pid(root)
    meta = json.loads((root / "run.json").read_text())
    endpoint = "http://127.0.0.1:" + str(meta.get("port", args.port))
    out = root / ("profile-" + datetime.datetime.now().strftime("%Y%m%d-%H%M%S-%f"))
    out.mkdir()
    # Preserve the exact binary; cache its build ID for perf before rebuilding.
    shutil.copyfile(meta["binary"], out / "sharkie")
    (out / "maps.txt").write_text(Path(f"/proc/{pid}/maps").read_text())
    fetch(endpoint + "/debug/pprof/heap", out / "heap-start.pb.gz")
    fetch(endpoint + "/debug/pprof/goroutine?debug=2", out / "goroutines.txt")
    perf = None
    with (out / "perf.log").open("wb") as perf_log, (out / "telemetry.jsonl").open("w") as log:
        if args.perf_seconds:
            perf = subprocess.Popen(["perf", "record", "-B", "-F", "99", "-e", "cycles:u", "--call-graph", "fp", "--user-callchains",
                                     "-p", str(pid), "-o", str(out / "cpu.data"), "--", "sleep", str(args.perf_seconds)],
                                    stdout=perf_log, stderr=subprocess.STDOUT)
        samples = []
        try:
            start = time.monotonic()
            while time.monotonic() - start < args.seconds:
                try:
                    sample = {"time": time.time(), **proc_stats(live_pid(root))}
                except (OSError, ValueError, StopIteration):
                    break
                try:
                    with urllib.request.urlopen(endpoint + "/metrics", timeout=2) as response:
                        sample.update(json.load(response))
                except OSError as error:
                    sample["metrics_error"] = str(error)
                if shutil.which("nvidia-smi"):
                    try:
                        sample["gpu"] = subprocess.check_output([
                            "nvidia-smi", "--query-gpu=utilization.gpu,utilization.memory,memory.used,pstate",
                            "--format=csv,noheader,nounits"], text=True, timeout=3).strip()
                    except (OSError, subprocess.SubprocessError):
                        pass
                samples.append(sample)
                log.write(json.dumps(sample) + "\n")
                log.flush()
                time.sleep(1)
        finally:
            if perf is not None:
                if perf.poll() is None:
                    perf.send_signal(2)
                perf.wait(timeout=10)
                if perf.returncode:
                    print(f"perf exited {perf.returncode}; see {out / 'perf.log'}", file=sys.stderr)
    fetch(endpoint + "/debug/pprof/heap", out / "heap-end.pb.gz")
    valid = [s for s in samples if "frames" in s]
    if len(valid) > 1:
        first, last = valid[0], valid[-1]
        elapsed = last["time"] - first["time"]
        summary = {"seconds": elapsed, "fps": (last["frames"] - first["frames"]) / elapsed,
                   "cpu_cores": (last["cpu_ticks"] - first["cpu_ticks"]) / os.sysconf("SC_CLK_TCK") / elapsed}
        (out / "summary.json").write_text(json.dumps(summary, indent=2))
        print(json.dumps(summary))
    print(out)


def report(args):
    data = args.data.resolve()
    with data.with_suffix(".top.txt").open("w") as log:
        subprocess.run(["perf", "report", "--stdio", "-i", str(data), "-g", "none", "--no-children", "--percent-limit", "0.5"], stdout=log, check=True)
    stacks, folded, svg = [data.with_suffix(s) for s in [".stacks", ".folded", ".svg"]]
    with stacks.open("w") as log:
        subprocess.run(["perf", "script", "-i", str(data)], stdout=log, check=True)
    with folded.open("w") as log:
        subprocess.run(["perl", str(HERE / "flamegraph" / "stackcollapse-perf.pl"), str(stacks)], stdout=log, check=True)
    with svg.open("w") as log:
        subprocess.run(["perl", str(HERE / "flamegraph" / "flamegraph.pl"), "--title", args.title, str(folded)], stdout=log, check=True)
    print(svg)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    p = commands.add_parser("build")
    p.add_argument("--out", type=Path, default=BUILD)
    p = commands.add_parser("run")
    run_arguments(p)
    p.set_defaults(binary=BUILD / "sharkie-profile")
    p.add_argument("--port", type=int, default=6067)
    p = commands.add_parser("capture")
    p.add_argument("run", type=Path)
    p.add_argument("--seconds", type=positive, default=60)
    p.add_argument("--perf-seconds", type=positive, default=15)
    p.add_argument("--port", type=int, default=6067, help="fallback for runs made outside this tool")
    p = commands.add_parser("report")
    p.add_argument("data", type=Path)
    p.add_argument("--title", default="Sharkie CPU profile")
    args = parser.parse_args()
    if args.command == "run":
        root = create_run(args, "performance")
        meta = json.loads((root / "run.json").read_text())
        meta["port"] = args.port
        (root / "run.json").write_text(json.dumps(meta, indent=2))
        run_plain(args, root, {"SHARKIE_PROFILE_PORT": str(args.port)})
    else:
        {"build": build, "capture": capture, "report": report}[args.command](args)


if __name__ == "__main__":
    main()
