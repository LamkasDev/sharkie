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
