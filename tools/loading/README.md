# Loading diagnostics

Build an isolated Go overlay and launch a session from the repository root:

```sh
python3 tools/loading/trace.py build
python3 tools/loading/trace.py run '/path/to/game' --out build/investigations/loading-session
```

**F10** exits the current emulator process and starts a fresh attempt with its
own console/API logs. **F8** saves API counters, recent save/dialog calls, thread
state, blocked mutex owners, sampled mutex/thread-ID calls, maps, and Go goroutines.
The first 64 PM4 submissions and their decode buffers are retained in memory
and written with the F8 snapshot, avoiding per-submission file writes.
GPU consumer panics also save command buffers and API state under `crashes/`
before the original panic is re-raised. Unhandled guest faults also save native
registers, guest frame locals, and readable resource-context memory before the
normal exception exit. Early GNM submit calls include caller
addresses, saved registers, and readable context memory for comparing startup
transitions. **F9** retains the usual graphics dump.
Closing the window ends the session. Runs use the shared time and memory guards.
`SESSION/current-run` identifies the active attempt; creating its `stop-request`
stops the attempt without restarting. At most 100 attempts are launched; `--attempts N` lowers that limit.
`--auto-restart-seconds 8` saves a snapshot and restarts each attempt after eight
seconds. A crash still stops the session.

The overlay traces guest-to-host calls without changing their results. Shared
generic stubs can have an ambiguous symbol label, so consult their guest call
site for the actual import. Selected save/dialog argument buffers are recorded
only when mapped; save contents are not changed by diagnostics.

The build also includes the localhost metrics/pprof hook used by performance
tools, so `tools/performance/profile.py capture ATTEMPT` can collect native perf
samples. Avoid Go CPU pprof with native guest execution.

## Isaac unlock-order experiment

`--isaac-unlock-fix` enables an isolated diagnostic patch to the loaded
`isaac-ngPS4.sprx` image. The original wrapper releases a mutex before clearing
its cached owner ID, allowing it to overwrite the ID of a newly awakened owner.
The experiment moves that clear before release. It checks the exact instruction
fingerprint, preserves the unlock call target, and fails if the fingerprint is
absent. It does not modify game files or the normal emulator build.

For a bounded comparison:

```sh
python3 tools/loading/trace.py run '/path/to/Isaac' --out build/investigations/isaac-unlock-trials --attempts 12 --auto-restart-seconds 8 --isaac-unlock-fix
```

`--isaac-binding-fix` independently enables a second experiment: retain the
binding object checked at entry across a renderer helper's begin/finish calls.
The original helper reloads the shared binding for finish, which can become
null while another thread changes renderer state. The experiment fingerprints
the complete function, reserves an aligned stack slot, and uses a checked
relative trampoline. Both flags are optional and affect loaded code only.
