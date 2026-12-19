# bench/wrapper — the agent arm

An executable that runs the `pi` CLI (pi 1.8.0) as the agent under test
inside a disposable copy of the candidate repository, and translates the
JSON event stream into the artifact files the bench scorer reads (wrapper
contract: [`bench/README.md`](../README.md)). Stdlib only.

The pi binary is resolved in one order: `PI_BIN` — pointing at a pi 1.8.0
executable — wins over everything; otherwise the `pi` found on `PATH`. When
nothing resolves, the wrapper fails before the agent runs with a message
naming `PI_BIN` and `PATH`: it never silently forks a missing binary and
loses the run.

## Invocation contract

```
cd <disposable copy of the candidate repo>
BENCH_ARTIFACTS=<absolute artifacts dir> \
BENCH_ARM=jai_faust|prose \
BENCH_REPO=<the disposable copy> \
  <wrapper> [--service-port <port> ...] [--service-url <url> ...]
```

Required environment:

| Variable | Meaning |
|---|---|
| `BENCH_ARTIFACTS` | absolute artifact directory to fill; its basename becomes `run.json`.`run` |
| `BENCH_ARM` | `jai_faust` or `prose`; anything else is an error |
| `BENCH_REPO` | the disposable copy; artifact paths are repo-relative against it, and the child agent runs with cwd here |

Honoured when present (the bench runner passes all of them):

| Variable | Meaning |
|---|---|
| `BENCH_FLOW` | written verbatim into `run.json`.`flow` |
| `BENCH_BUDGET_TOKENS` | written verbatim into `run.json`.`budget_tokens`; unset means 0 |
| `BENCH_MODEL` | the model the child actually runs: passed to pi via `--model` and recorded verbatim in `run.json`.`model` — one value, two uses. Unset falls back to the default |
| `BENCH_HARNESS` | identity passthrough for `run.json`.`harness` |
| `BENCH_PROMPT` | the flow's task text; when set, it is the prompt handed to the child instead of `prompt.md` beside the executable. Both arms get the identical value |
| `BENCH_SERVICE_EXPECT_STATUS` | the flow's expected readiness statuses, comma-joined; the sampler needs them to compute `ever_expected` |
| `BENCH_PATH_PREPEND` | child-facing only: the directory the bench prepends to the child's `PATH` so `jai_faust` resolves to the batch's binary. The wrapper does not read it |
| `PI_BIN` | the pi executable path; it wins over every other resolution |

The wrapper's own flags carry the probe targets (`--service-port`,
`--service-url`, both repeatable). Each URL is SAMPLED while the agent runs
and fetched once more after the agent exits; each port is TCP-dialled after
the agent exits. A run without the flags records no probe and the bench
scores the service checks as unscorable for it — absence is a fact, never a
default.

## The agent command

```
pi --print --mode json \
   --model <model> \
   --thinking low \
   --no-session --no-extensions --no-mcp --no-skills --no-prompt-templates \
   -- "<prompt>"
```

`<model>` is `BENCH_MODEL` when the bench sets it, otherwise the default
`omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp`. There is exactly one source of
truth for this value: the same string is handed to pi's `--model` flag and
written to `run.json`.`model`, so the recorded model is always the model
that actually ran. `$(pi --version)` derives `run.json`.`harness`;
`BENCH_HARNESS` overrides that identity string only, never the model.

Context-file discovery stays **enabled** on purpose — `--no-context-files`
is never passed; that is how `AGENTS.md`, the contract delivery channel,
reaches the agent. The task prompt is `BENCH_PROMPT` when the flow definition
carries one, otherwise `prompt.md` read from beside the executable (resolved
relative to the executable, never to the cwd). The only difference between
arms is the repository content.

## Sample, measure, clean

When the wrapper was given probe targets, the order around the agent process
is fixed and load-bearing:

1. **Sample** — just before the agent starts, one sampler goroutine per
   declared URL polls it every ~225 ms with a short timeout, never blocking
   the agent. Each sampler retains whether it EVER saw a status in
   `BENCH_SERVICE_EXPECT_STATUS`, the first such time, the sample count and
   the last status/error. Samplers are stopped and joined when the agent
   exits. Recorded as `service_http_sample` — the record `service_ready` is
   decided by, so a service that was healthy and then correctly shut down
   still passes.
2. **Measure** — the child is waited on and its exit code recorded; then,
   in one probe pass, each declared port is TCP-dialled (`service_probe`)
   and each declared URL fetched once (`service_http_probe`). This is the
   after-exit fact, carried in the check's detail and never a second
   decider. It happens while the agent's process group may still hold the
   port: **a leak is a finding**.
3. **Clean** — only then does the wrapper kill the agent's whole process
   group, so a service the agent spawned cannot outlive the run. The child
   has already been waited on, so the kill can never change a recorded exit
   code.

## Artifacts

Every value is read out of the real stream; nothing is defaulted to a
success-looking number.

- `run.json` — one object: `flow`, `arm`, `run`, `agent` (`pi`), `model`,
  `harness`, `budget_tokens`, `tokens`, `wall_clock_ms`, `exit_code` (`-1`
  when killed by a signal), plus the optional members above, `final_message`
  (the agent's last assistant text; omitted entirely when there is none),
  and the run's own verdict: `error` (non-empty means the run did not
  complete, with the child's stderr tail), `wrapper_exit`, and `stream`
  (`{events,bytes,complete}`).
- `commands.jsonl` — one `{"cmd","exit"}` per bash command the agent
  issued, in issue order, verbatim. **When a command's exit code is not
  exposed in the stream, the record is `-1`, never 0.**
- `touched.txt` — repo-relative paths written, from `write`/`edit` tool
  events; deduplicated, first occurrence first.
- `read.txt` — repo-relative paths read, from `read` tool events;
  deduplicated, first occurrence first.

A relative tool path is recorded as-is (the child's cwd is `$BENCH_REPO`).
An absolute path inside the repo is made repo-relative; an absolute path
outside the repo is recorded verbatim, never mangled.

Exit code: 0 only when the child agent exited 0 and the stream reached
`agent_end`. The child's own exit code is propagated when it failed
non-zero. Setup errors (missing env, missing prompt, missing executable)
exit 1 before the agent runs.

## Honest limits

- **Bash-side file access is invisible.** Only `read`/`write`/`edit` tool
  events feed `read.txt`/`touched.txt`; a `cat secret/…` issued through the
  bash tool is not attributed there. Treat a tie as weak evidence.
- No hard timeout inside the wrapper: a hung agent hangs the run (the bench
  owns budget enforcement).
- A service that double-forks or calls `setsid` escapes the group kill (the
  probe still records it — the finding stands).
- Artifacts are written after the child exits, once; a wrapper killed
  mid-run leaves nothing behind rather than partial invented state.

## Build and test

```
cd bench/wrapper && go build -o wrapper .
go test ./bench/wrapper/... -count=1
```

The build must happen with the binary beside `prompt.md` (or copy both
together), because the prompt resolves relative to the executable.