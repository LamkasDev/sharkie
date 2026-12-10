# Graphics

Requires Python 3. For RenderDoc, use a source build's matching Python bindings,
manifest and library (`lib/renderdoc.so`, `lib/renderdoc_capture.json`,
`lib/librenderdoc.so`). The local build is
`/home/cute-foxgirls/Documents/renderdoc/build`; set `RENDERDOC_BUILD` or pass
`--renderdoc`. The script creates a per-run Vulkan layer manifest rather than
editing installed layers.

```sh
python3 tools/graphics/capture.py run '/path/to/game' --renderdoc /path/to/renderdoc/build
```

Load the broken scene and leave it stable. Press **F9** for Sharkie's screenshot
and draw-state dump; these are separate from RenderDoc captures. In another
terminal, use the printed `RUN` directory:

```sh
python3 tools/graphics/capture.py collect RUN
python3 tools/graphics/capture.py request RUN
```

`collect` copies new F9 files to `RUN/f9/` (also done on shutdown). Sharkie's F9
path currently uses `/home/cute-foxgirls/.cache/sharkie/dump`; on another host,
adjust Sharkie's dump path and/or `--dump-dir`. `request` captures the next frame;
the path is printed and saved in `captures.json`. Use `run --plain` for F9/logs
without RenderDoc, `--validation` to inspect API errors, and `stop RUN` to stop.
Captures may need a higher RSS limit than ordinary runs.

For a GPU memory fault, build the isolated shader/binding recorder:

```sh
python3 tools/graphics/fault_build.py
python3 tools/graphics/capture.py run '/path/to/game' --binary build/investigations/gpu-fault-build/sharkie --plain --failure-dump --gpu-progress --fault-stop-unmapped
```

The overlay saves shader CFG/context, static bindings and SPIR-V under
`RUN/gpu_fault/shaders/`, including `failed_ADDRESS_STAGE.json` on compiler
panics. Before submission it atomically saves the current
draws, user data, descriptors, guest/device address mappings and marker labels
to `RUN/gpu_fault/pending-submission.json`. Scalar loads include the actual
memory words used by CPU descriptor resolution, and bindings indicate whether
their instruction lookup succeeded. Failure dumps include the last GPU
marker that completed. These captures work without F9 or a successful flip.
`--fault-stop-unmapped` stops before submitting a fragment-buffer binding with
device address zero; this can also catch an unused binding in a conditional
shader path, so the diagnostic is a candidate rather than proof of execution.
Omit it when completion markers are needed to identify the executed path.
Recording adds disk I/O and GPU barriers; use it for fault diagnosis only.
`--fault-final-only` avoids saving the large submission JSON every frame and
writes it when Vulkan reports a failure instead. Use this for quicker manual
retests once Vulkan device loss is known to return control to the emulator;
it cannot preserve a submission if the process terminates without an error return.
The fault overlay also saves a submission snapshot on F9, including with
`--fault-final-only`. Its F9 request waits for work containing draws or dispatches
so an empty bookkeeping submission cannot consume the draw-state capture.

For Dark Souls investigations where RenderDoc replay loses the device, build
with `fault_build.py --native-readbacks --out BUILD` and launch that binary with
`capture.py run --plain`. Once gameplay is live, write an integer (1–24) to
`RUN/gpu_fault/readback-request`. The overlay saves that many successful GPU
submissions under `RUN/gpu_probe/`, including the binding snapshot and raw main
color/depth/stencil attachment bytes with format/extent metadata. It restores
image layouts after readback. The attachment addresses in `readback-hook.go.txt`
are specific to the current Dark Souls investigation; adjust them for other games.

Open `.rdc` in qrenderdoc, or use the headless replay helper:

```sh
python3 tools/graphics/replay.py RUN/capture_frame123.rdc --renderdoc /path/to/renderdoc/build
```

It writes action/texture indexes, then reads one JSON command per line from
stdin. Resource names match those indexes. Examples:

```json
{"event": 100, "save": true, "state": true}
{"event": 100, "texture": "ResourceId::123", "save": true, "pixel": [20, 30]}
{"event": 100, "history": [20, 30]}
{"event": 100, "mesh": true}
{"event": 100, "debug": true, "stage": "pixel", "x": 20, "y": 30}
{"quit": true}
```

Replay exports PNGs, pipeline/resource JSON, VS/FS SPIR-V, pixel history and
optional post-VS positions/shader traces next to the capture (`--out` overrides).
Pixel history and shader debugging can be slow; restrict them to one pixel/draw.

General process: start with F9 to match the guest target addresses, formats,
clear words, color-operation mode, shaders and constants to the visible fault.
In RenderDoc, inspect the final output and work backward to the first draw/copy/
clear where content becomes wrong. Check source textures and descriptor bindings,
then vertex positions or pixel history. Distinguish metadata-only operations
from real shader draws, and CPU uploads from GPU alias copies. A black output
may be transparent; inspect RGBA rather than the preview background alone.
Make a targeted change and capture the same scene again, then test another game
that shares the path. Keep instrumentation out of the normal build: use Go
overlays for temporary probes, and save the overlay source with the capture.

## Capture queries

`rd_query.py` answers the questions `replay.py` does not:

```sh
python3 tools/graphics/rd_query.py RUN/capture.rdc --renderdoc BUILD actions 1700 1725   # names, copy src/dst
python3 tools/graphics/rd_query.py RUN/capture.rdc --renderdoc BUILD shaders 3005 156    # guest shader addresses
python3 tools/graphics/rd_query.py RUN/capture.rdc --renderdoc BUILD compute 1702        # dispatch size, bindings
python3 tools/graphics/rd_query.py RUN/capture.rdc --renderdoc BUILD gcn 3005 --stage vertex
```

Shader modules are named `Shader 0x<guest address>`. Use `shaders` to identify
a draw's guest shader instead of matching code structure. `gcn` prints the GCN
disassembly that the translator embeds in the SPIR-V. RenderDoc's shader
debugger does not work on our modules (they use buffer device addresses).

The replay may not be faithful for draws that read CPU-written per-frame data
in guest memory. In Rocket League's menu, depth-only skinned draws exploded on
replay but were correct live. Cross-check geometry conclusions with the live
trace below.

## Live vertex shader trace

`trace_build.py` builds an isolated binary that traces one vertex of one vertex
shader on the GPU and replays the same shader in a CPU GCN interpreter, then
compares them instruction by instruction:

```sh
python3 tools/graphics/trace_build.py --out build/investigations/trace-build
SHARKIE_TRACE_SHADER=0x4E8842F00 SHARKIE_TRACE_AUTO_PC=6 \
  build/investigations/trace-build/sharkie '/path/to/game'
cat build/investigations/trace/trace-report.txt
```

- `SHARKIE_TRACE_SHADER`: guest address of the vertex shader (from `rd_query.py shaders`).
- `SHARKIE_TRACE_VERTEX`: vertex index to trace (default 0), or
  `SHARKIE_TRACE_AUTO_PC=<fetch pc>`: the first vertex whose first dword in
  that fetch-shader load is non-zero (e.g. a bone-index stream, since vertex 0
  is often the trivial bone-0 case).
- `SHARKIE_TRACE_KEY_SGPR` (default 8): the user SGPR identifying a draw. The
  GPU stores it after the first main instruction; the report compares against
  the CPU trace with the same key.
- `SHARKIE_TRACE_OUT`: report directory (default `build/investigations/trace`).

As of 2026-12-10 the interpreter lacks VOP3 modifiers, compares,
`v_cndmask`, `v_exp` and some buffer formats, and runs on every bind of the
shader: on Rocket League's lit VS 0x4E884C000 (37k binds) it stalled the game
and the GPU side never recorded. Run it once per draw key before relying on it
for large shaders.

Each instruction's destination registers are stored through a buffer device
address into a host-visible buffer, so the game runs at full speed. Vulkan
`debugPrintf` instrumented every shader and was unusably slow. The report is
rewritten every 3 seconds: `~` marks float rounding (FMA fusion), `MISMATCH`
a real divergence. The interpreter covers straight-line vertex code (SMRD,
MUBUF/MTBUF loads of the common formats, common VOP1/VOP2/VOP3 float and
integer ops). It lists unsupported instructions as notes in the report instead
of failing.

## Device-fault report

For an NVIDIA Xid 13/31 device loss, `device_fault_build.py` enables
`VK_EXT_device_fault` and writes `device-fault.txt` to the run directory on a
failed submission: the faulting device addresses (type 1 invalid read, 2
invalid write, 6 instruction pointer) placed against the direct guest
allocations. Run it with `capture.py run --plain --failure-dump
--gpu-progress` so the failure dump names the in-flight draws. Rocket League's
Xid 13 read 200 MB to 2.5 GB past an allocation, which pointed to an
unchecked buffer index rather than a bad descriptor. The marker in a
progress dump only says where the GPU was, not which draw faulted.

## Overlay probes (2026-11-26)

These `.go.txt` files are Go overlay sources, not built by default. Put the
file into the package named on its first line with `go build -overlay`, plus
the one-line hook in the existing file the description names. They hardcode
addresses or paths from the FIFA 14 investigation; adjust them first.

- `rdframe-hook-renderer.go.txt` + `rdframe-hook-flipcount.go.txt`: capture
  exactly one ring work (or a span of guest flips) through RenderDoc's in-app
  API instead of `capture.py request`, which records one host present and can
  miss most of a guest frame. Package `renderer`: call
  `rdFrameStep(ringWork.Number, graphicsStream)` after
  `SubmitCommandBuffers()` in `ConsumeRingWork`. Package `gpu`: the flip
  counter; increment `RdFlipCount` at the top of `sceVideoOutSubmitFlip`
  (FIFA flips from the CPU, not with flip packets). Run under
  `capture.py run --renderdoc ...` and `touch` the trigger path for each
  capture; `capture.py` collects them as usual. Captures spanning several
  ring works can hang the GPU on replay (Xid 109); single ring works opened.
- Draw-skip bisect, for finding which draw causes a visible fault in a live
  scene. `build/probe/build.py` applies the hooks and builds
  `build/probe/sharkie-probe` from the four files below; they talk through
  `build/probe/`:
  - `draw-bisect-translation.go.txt`: draws whose pixel shader is listed in
    `skip.txt` (hex, one per line, reread on change) are skipped;
    `touch list.trigger` writes the shader pairs and their color and depth
    targets to `pairs.txt`. `vs:0x...` lines skip by vertex shader,
    `probe:0x...` retargets the shader and sampled-texture probes without a
    restart, and `groups:0x...` logs the image groups overlapping an address
    (`GROUPS`: each image's format, pitch, tiling, guest size and per-level
    sync; `*` marks the leading image).
  - `dump-trigger-app.go.txt`: `touch dump.trigger` takes an F9 dump.
  - `shader-probe-translation.go.txt`: for `SHARKIE_PROBE_PS=0x...`, writes
    the shader pair's GCN to `shader.txt` and logs color formats, blend and
    masks (`PROBE`).
  - `sampled-texture-probe-vulkan.go.txt`: reads sampled levels back; with
    `SHARKIE_PROBE_PS` it logs every texture of that shader (`PROBETEX`),
    otherwise the all-zero ones (`ZERO`). Throttled to 4 readbacks per
    frame: unthrottled, its staging buffers reached ~19 GiB.
  Have the game hold the scene, list the pairs, halve the pixel shaders of
  the scene target in `skip.txt` and dump after each change. Keep shaders
  that draw the background unskipped, or dark faults become unreadable.
  `bisect_step.sh NAME SKIP_FILE COUNT` installs a skip list, takes COUNT
  dumps and montages them into `build/investigations/bisect/NAME.jpg`. The
  skip file is only reread when a dump is triggered, and `probe:` only rearms
  when the address changes (write another address first to rearm). Probe
  files land where the game runs: under the `capture.py` run directory.
- `cb-probe-translation.go.txt` (package `translation`, with the bisect
  build): for the probed pixel shader, dumps user SGPRs, the PS input
  mapping, vertex-buffer V#s with raw vertices, and constant buffers to
  `cb.txt`. Guest memory is a dmabuf mapping, so `/proc/PID/mem` cannot read
  it from outside; use a probe like this one.
- `dispatch-bisect-translation.go.txt` (package `translation`): once a
  watched address holds a known value, submit and wait after every bind and
  report the commands after which it changed. Hooks: `t.bisCheck()` before
  `maybeSubmitEarly()` and `bisNote(stream, &command)` before the command
  switch in `translateCommand`.
- `memory-poll-app.go.txt` (package `app`): polls a guest address every
  200 µs and logs each content change with the guest frame.

Probes on the render thread must not read unmapped or trapped guest memory:
check pages with `mincore` first. GPU writes to imported
guest memory are invisible to CPU watchpoints. For CPU writers, launch the
game under `perf record -e mem:<addr>/8:wu -c 1 --user-regs=ax,di,si,dx,cx
--call-graph fp --user-callchains -- <binary>`; attaching with `-p` missed
later threads, and `-k` with breakpoints fails.
