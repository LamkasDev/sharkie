# Investigation tools

Linux tools for any Sharkie game directory. Run from the repository root.
Scripts, the profiling overlay and FlameGraph scripts live here; binaries and
captures default to `build/investigations/`, which is ignored by Git and survives
a reboot. Each launch gets its own working directory, console log, `sharkie.log`
(when file logging is enabled), PID and memory samples. No normal-build
diagnostics are enabled by these tools.

- [Performance profiling](performance/README.md): native CPU stacks, frame rate,
  CPU/GPU usage, allocation profiles and flame graphs.
- [Graphics debugging](graphics/README.md): F9 dumps, RenderDoc captures, pipeline
  state, textures, pixel history and shader debugging.
- [Loading diagnostics](loading/README.md): F8 state snapshots, save/dialog API
  traces and F10 restarts into separately logged attempts.

Runs default to 15 minutes, a 14 GiB process RSS limit and at least 8 GiB free
system memory. Adjust `--seconds`, `--max-rss-gib`, `--min-available-gib` for the
host. Limits stop the test game, and the reason is printed. Create
`RUN/stop-request` to stop a run early. Vulkan validation is off by default;
enable `--validation` for graphics/API investigations.
