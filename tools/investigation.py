"""Shared Linux run isolation and memory guards for investigation tools."""
import datetime
import json
import math
import os
from pathlib import Path
import subprocess
import time

REPO = Path(__file__).resolve().parent.parent
OUTPUT = REPO / "build" / "investigations"


def positive(value):
    value = float(value)
    if not math.isfinite(value) or value <= 0:
        raise ValueError("must be positive")
    return value


def run_arguments(parser):
    parser.add_argument("game", type=Path, help="game directory, passed to Sharkie")
    parser.add_argument("--binary", type=Path, default=REPO / "build" / "sharkie")
    parser.add_argument("--out", type=Path, help="new run directory (default: build/investigations)")
    parser.add_argument("--seconds", type=positive, default=900)
    parser.add_argument("--max-rss-gib", type=positive, default=14)
    parser.add_argument("--min-available-gib", type=float, default=8)
    parser.add_argument("--validation", action="store_true", help="enable Vulkan validation; slower")


def create_run(args, kind):
    if not args.game.is_dir():
        raise ValueError(f"game directory does not exist: {args.game}")
    if not args.binary.is_file():
        raise ValueError(f"binary does not exist: {args.binary}")
    root = (args.out or OUTPUT / (kind + "-" + datetime.datetime.now().strftime("%Y%m%d-%H%M%S-%f"))).resolve()
    root.mkdir(parents=True, exist_ok=False)
    metadata = {"started": time.time(), "binary": str(args.binary.resolve()), "game": str(args.game.resolve()),
                "validation": args.validation, "seconds": args.seconds}
    (root / "run.json").write_text(json.dumps(metadata, indent=2))
    return root


def proc_stats(pid):
    # comm can contain spaces and parentheses; split only after its closing ')'.
    fields = Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
    status = Path(f"/proc/{pid}/status").read_text().splitlines()
    return {"cpu_ticks": int(fields[11]) + int(fields[12]), "start_ticks": int(fields[19]),
            "rss_kib": int(next(x.split()[1] for x in status if x.startswith("VmRSS:"))),
            "threads": int(next(x.split()[1] for x in status if x.startswith("Threads:")))}


def available_kib():
    return int(next(x.split()[1] for x in Path("/proc/meminfo").read_text().splitlines()
                    if x.startswith("MemAvailable:")))


def record_pid(root, pid):
    (root / "pid").write_text(str(pid))
    meta = json.loads((root / "run.json").read_text())
    try:
        meta["start_ticks"] = proc_stats(pid)["start_ticks"]
    except (OSError, StopIteration):
        pass
    (root / "run.json").write_text(json.dumps(meta, indent=2))
    print(f"PID {pid} RUN {root}", flush=True)


def guard(root, pid, args, tick=lambda: None):
    start = time.monotonic()
    reason = "time limit"
    with (root / "memory.jsonl").open("w") as log:
        while time.monotonic() - start < args.seconds:
            try:
                sample = proc_stats(pid)
                sample.update(time=time.time(), available_kib=available_kib())
            except (OSError, StopIteration):
                return "process exited"
            log.write(json.dumps(sample) + "\n")
            log.flush()
            if sample["rss_kib"] > args.max_rss_gib * 1024**2:
                return "RSS limit"
            if sample["available_kib"] < args.min_available_gib * 1024**2:
                return "available-memory limit"
            if (root / "stop-request").exists():
                return "requested stop"
            tick()
            time.sleep(0.2)
    return reason


def run_plain(args, root, extra_env=None):
    env = {**os.environ, "SHARKIE_VULKAN_VALIDATION": "1" if args.validation else "0", **(extra_env or {})}
    with (root / "console.log").open("wb") as log:
        process = subprocess.Popen([str(args.binary.resolve()), str(args.game.resolve())], cwd=root,
                                   env=env, stdout=log, stderr=subprocess.STDOUT)
        record_pid(root, process.pid)
        reason = "interrupted"
        try:
            reason = guard(root, process.pid, args)
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
            process.wait()
            print(f"STOP {reason}; exit={process.returncode}", flush=True)
            (root / "exit.json").write_text(json.dumps({"reason": reason, "code": process.returncode}))


def live_pid(root):
    pid = int((root / "pid").read_text())
    meta = json.loads((root / "run.json").read_text())
    if "start_ticks" not in meta or proc_stats(pid)["start_ticks"] != meta["start_ticks"]:
        raise ValueError("run has exited or PID was reused")
    return pid
