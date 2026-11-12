# Performance

Requires Python 3, Go, Linux `perf` with permission to attach, and Perl. GPU
telemetry uses `nvidia-smi` when available. FlameGraph's two vendored scripts
retain their upstream licenses; see [flamegraph/README.md](flamegraph/README.md).

```sh
python3 tools/performance/profile.py build
python3 tools/performance/profile.py run '/path/to/game'
```

The first command builds an isolated Go overlay with a localhost metrics/pprof
server (port 6067; change with `run --port`). It does not alter `cmd/` or the normal
binary. The launcher prints `PID` and `RUN`. Load a repeatable scene, leave the
camera unchanged and wait for loading/shader compilation to settle. In another
terminal:

```sh
python3 tools/performance/profile.py capture RUN --seconds 60 --perf-seconds 15
python3 tools/performance/profile.py report RUN/profile-TIMESTAMP/cpu.data
```

Capture saves the exact binary, maps, goroutines, heap snapshots, telemetry and
`summary.json` with frame-count-derived fps and CPU cores used. Report produces
leaf costs, folded stacks and an interactive SVG. Use `--binary` to launch a
different profiling build, and `--out` to choose a new run directory.
Before replacing that build, cache the saved binary for later perf reports:
`perf buildid-cache --add RUN/profile-TIMESTAMP/sharkie`.

General process: compare the **same scene and settings** before/after, without
RenderDoc or validation. Check CPU cores and GPU activity before choosing a CPU
or GPU investigation. Native `perf` captures Go, guest and driver execution;
wide guest address frames need mapping/disassembly or IDA to interpret. Do not
use Go CPU pprof while running guest code: an earlier run exited when it was
requested, with a native SIGPROF interaction still suspected. Frame-pointer
stacks may omit callers, so interpret attribution
alongside the leaf report. DWARF captures can become enormous; start with this
short `cycles:u` frame-pointer capture.

For allocation growth, use the saved heap delta:

```sh
go tool pprof -top -sample_index=alloc_space -base=RUN/profile-TIMESTAMP/heap-start.pb.gz RUN/profile-TIMESTAMP/sharkie RUN/profile-TIMESTAMP/heap-end.pb.gz
```

`inuse_space` measures retained Go heap; RSS also includes Vulkan/native/guest
allocations. Change one measured bottleneck, run relevant checks, rebuild and
repeat the same scene. If GPU execution dominates, capture with Nsight and use
its replay/timing tools; ordinary RenderDoc replay is primarily for correctness.
