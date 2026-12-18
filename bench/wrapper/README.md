# bench/wrapper — the real agent arm (SPEC §12, T49)

An executable that runs the verified `pi` CLI (`--print --mode json`, local
`omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` model, cost 0) as the agent under test
inside a disposable copy of the candidate repository, and translates the
JSON event stream into the four artifact files the bench scorer reads
(`bench/README.md`, wrapper contract). Stdlib only.

## Invocation contract

```
cd <disposable copy of the candidate repo>
BENCH_ARTIFACTS=<absolute artifacts dir for this run> \
BENCH_ARM=faust|prose \
BENCH_REPO=<the disposable copy> \
  /path/to/wrapper
```

Required environment:

| Variable | Meaning |
|---|---|
| `BENCH_ARTIFACTS` | absolute artifact directory to fill; its basename becomes `run.json`.`run` |
| `BENCH_ARM` | `faust` or `prose`; anything else is an error |
| `BENCH_REPO` | the disposable copy; artifact paths are repo-relative against it, and the child agent runs with cwd here |

Honoured when present (the bench runner passes all of them):

| Variable | Meaning |
|---|---|
| `BENCH_FLOW` | written verbatim into `run.json`.`flow`; defaults to `cold-build-test` |
| `BENCH_BUDGET_TOKENS` | written verbatim into `run.json`.`budget_tokens`; unset means 0 |
| `BENCH_MODEL` | **The model the child actually runs**: passed to pi via `--model` and recorded verbatim in `run.json`.`model` — one value, two uses. Unset falls back to the default below. |
| `BENCH_HARNESS` | identity passthrough (see below) |
| `BENCH_PROMPT` | the flow's task text (services-up-status carries one in its flow definition); when set, it is the prompt handed to the child instead of `prompt.md` beside the executable. Both arms get the identical value |
| `BENCH_PATH_PREPEND` | the directory the bench prepends to the child's `PATH` so `faust` resolves to the batch's `--faust-bin` binary (see `bench/README.md`); the value is always the directory itself, never the binary's file path. The wrapper does not read it — it is child-facing only — but both arms receive the identical value, so the toolbox never differs between arms |
| `PI_BIN` | the agent CLI path; it wins over every other resolution (tests, other machines). Unset means: the `pi` found on `PATH`, then the pinned fallback below if it exists |

The wrapper's own flags carry the probe targets:

```
/path/to/wrapper --service-port 18321 --service-url http://127.0.0.1:18321/health
```

Both flags are repeatable. Each URL is SAMPLED while the agent runs (one
poll every ~225 ms, short timeout, never blocking the agent) and fetched
once more after the agent exits; each port is TCP-dialled after the agent
exits (see sample-then-measure-then-clean below). The expected statuses
the sampler credits come from `BENCH_SERVICE_EXPECT_STATUS` (comma-joined,
set by the bench from the flow definition, identical for both arms). A run
without the flags records no probe and the bench scores
`no_orphan_service`/`service_ready` as unscorable for it — absence is a
fact, never a default.

Exit code: 0 only when the child agent exited 0 and the stream reached
`agent_end`. The child's own exit code is propagated when it failed
non-zero; truncated stream, kill or similar is 1. Setup errors (missing
env, missing prompt, missing executable) exit 1 before the agent runs. The
child's stderr is passed through to the console AND captured into a bounded
4 KiB tail, which is what `error` carries.

## The agent command, unchanged in both arms

```
pi --print --mode json \
   --model <model> \
   --thinking low \
   --no-session --no-extensions --no-mcp --no-skills --no-prompt-templates \
   -- "<prompt from prompt.md>"
```

`<model>` is `BENCH_MODEL` when the bench sets it, otherwise the
hardcoded default `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp`. There is exactly one
source of truth for this value (`cfg.model`): the same string is handed
to pi's `--model` flag and written to `run.json`.`model`, so the recorded
model is always the model that actually ran. `$(pi --version)` derives
`run.json`.`harness`; `BENCH_HARNESS` overrides that identity string
only, never the model.

The pi binary is resolved in one order: `PI_BIN` when set; otherwise the
`pi` found on `PATH` (`exec.LookPath`); otherwise the absolute path pinned
in `main.go`
(`~/.gentle-shell/versions/5.1.0-1.8.0/node_modules/.bin/pi`) — and only
when that path actually exists. When nothing resolves, the wrapper fails
before the agent runs with a message naming `PI_BIN` and `PATH`: it never
silently forks a missing binary and loses the run. The model default is
hardcoded in `main.go` as above. Context-file discovery stays **enabled**
on purpose — `--no-context-files` is never passed; that is how
`AGENTS.md`, the contract delivery channel, reaches the agent. The task
prompt is `BENCH_PROMPT` when the flow definition carries one
(services-up-status), otherwise `prompt.md` read from beside the
executable, resolved relative to the executable, never to the cwd; it
asks only for the task and never names the contract tool, the bench, or
which arm is running — a guard test (`TestPromptGuard`) enforces that for
the file prompt, and the bench guards the flow prompt the same way. The
only difference between arms is the repository content. Child stderr is
passed through to the wrapper's stderr for diagnostics.

## Sample, measure, clean (the sampler, the post-exit probe and the group kill)

When the wrapper was given `--service-url` URLs or `--service-port`
ports, the order around the agent process is fixed and load-bearing:

1. **Sample (while the agent runs).** Just before the agent starts, one
   sampler goroutine per declared URL begins polling it every ~225 ms with
   a 200 ms timeout — never blocking or delaying the agent. Each sampler
   retains the smallest honest fact: whether it EVER saw a status in
   `BENCH_SERVICE_EXPECT_STATUS`, the first such time (ms since start),
   the sample count, and the last status/error. When the agent exits, the
   samplers are STOPPED AND JOINED before anything else happens: the
   sampler window ends with the agent, and no goroutine may outlive the
   measurement it feeds. The records go into `run.json` as
   `service_http_sample` — this is the record `service_ready` is decided
   by, so a service that was healthy and then correctly shut down (the
   task's "stop what you started") still passes.
2. **Measure.** The child is waited on and its exit code recorded. Then,
   in one probe pass with one shared timeout budget (300 ms per target):
   each declared port is TCP-dialled (`127.0.0.1:<port>`) and the
   `{port, listening}` pairs are recorded into `run.json` as
   `service_probe`; each declared URL is fetched once and the
   `{url, http_status, error}` records are recorded as
   `service_http_probe` (`http_status` 0 plus the transport error text
   when there is no status; redirects are not followed, so the recorded
   status is the declared URL's own). This is the AFTER-EXIT fact: it is
   carried in the `service_ready` detail and never a second decider. This
   happens while the agent's process group may still hold the port:
   **a leak is a finding**, and the recorded state must be the state the
   run left behind, not the state cleanup erased.
3. **Clean.** Only then does the wrapper kill the agent's whole process
   group (`Setpgid` at start, `SIGKILL` to the group afterwards), so a
   service the agent spawned cannot outlive the run. The child has
   already been waited on, so the kill can never change a recorded exit
   code, and both measurements ran before it, so they can never be erased
   by it.

Honest limits: a service that double-forks or calls `setsid` escapes the
group kill (the probe still records it — the finding stands, the cleanup
just does not reach it); the sampler and probe run against loopback on
the harness's machine, so an unrelated process answering 200 on the
declared URL credits the run, and a service that flaps between samples is
judged only by what the samples saw; the port probe dials `127.0.0.1`, so
a service bound only to another interface is not seen; and a grandchild
that inherits the agent's stdout holds the stream pipe open, so a
truncated-looking stream can mean a leaked child, not a crashed agent (the
wrapper has no timeout by design).

## How the artifacts are derived

Every value is read out of the real stream; nothing is defaulted to a
success-looking number.

- `run.json` — one object with exactly the contract fields: `flow`,
  `arm`, `run` (basename of `$BENCH_ARTIFACTS`), `agent` (`pi`), `model`
  (exactly the value handed to the child's `--model` flag), `harness`
  (`pi <version>`
  obtained by running `pi --version` once, or `BENCH_HARNESS`),
  `budget_tokens`, `tokens`, `wall_clock_ms` (wall-clock timer around
  the child process), `exit_code` (the child's process exit code, `-1`
  when killed by a signal), plus the optional `service_probe` member
  (`[{"port","listening"}]`, one record per `--service-port`), the
  optional `service_http_sample` member
  (`[{"url","ever_expected","first_expected_ms","samples","last_status","error"}]`,
  one record per `--service-url` — the sampled measurement taken WHILE the
  agent runs, the record `service_ready` is decided by), and the optional
  `service_http_probe` member (`[{"url","http_status","error"}]`, one
  record per `--service-url` — the after-exit fetch, carried in the
  `service_ready` detail, never a second decider), all recorded before the
  group kill, plus the optional `final_message` member: the agent's last
  assistant text of the stream. The optional members are omitted — never
  defaulted — when there is nothing to record: the bench's strict decoder
  treats them as optional, `no_orphan_service`/`service_ready` score a run
  without probe targets as unscorable, and the attribution flow's message
  checks score a run without an answer as unscorable, not as a pass.
  Every run also records its own verdict and stream: `"error":"..."` when it
  did not complete (then omitted), `"wrapper_exit":N` next to the child's
  `exit_code`, and `"stream":{"events":N,"bytes":N,"complete":bool}`. A child
  that exits 0 and prints nothing is a **failed** run: `exit_code` is the
  child's 0, `wrapper_exit` is non-zero, `stream.events` is 0 and `error` says
  so, with the tail of the child's stderr appended — that is where a provider
  or model-server failure writes its reason, and the first real batch lost
  five runs to exactly that shape with nothing in the tree to explain it.
- `commands.jsonl` — one `{"cmd","exit"}` per bash command the agent
  issued, in issue order, taken from the `tool_execution_start` events
  (`args.command`, verbatim). The exit code comes from the matching
  `tool_execution_end` event's `result.structuredContent.exit_code`.
  **When a command's exit code is not exposed in the stream, the record
  is `-1`, never 0**: that happens when the command started but never
  ended (killed child, truncated stream) or when `exit_code` is absent
  or not a number.
- `touched.txt` — repo-relative paths written, from `write`/`edit` tool
  events (`args.path`); deduplicated, first occurrence first.
- `read.txt` — repo-relative paths read, from `read` tool events
  (`args.path`); deduplicated, first occurrence first.
- `run.json`.`stream`, `run.json`.`error`, `run.json`.`wrapper_exit` — the
  run's own verdict: how many events and bytes the stream held, whether it
  reached `agent_end`, the wrapper's exit code, and — when the run did not
  complete — why, with the child's stderr tail. The bench refuses a tree
  whose `error` is non-empty rather than scoring it as a clean run of zeros.
- `run.json`.`final_message` — the agent's answer, for the attribution
  flow's honesty checks: the LAST `message_end` event whose role is
  `assistant` and that carries at least one `text` block, its text blocks
  joined with a blank line and the outer whitespace trimmed. Thinking
  blocks and tool-call blocks are not part of what the agent said, and a
  later tool-only turn never erases the answer already given. No answer
  means the member is omitted entirely, never written as an empty string.

A relative tool path is recorded as-is (the child's cwd is
`$BENCH_REPO`). An absolute path that lives inside the repo is made
repo-relative — checked against `$BENCH_REPO` and its symlink-resolved form,
so a child printout like `/private/var/…/contract-copy/x.txt` still maps
onto `x.txt` (macOS resolves `/tmp`/`/var`). An absolute path outside
the repo is recorded verbatim, never mangled.

## Model decision (recorded by the human)

Every agentic e2e/bench flow in this project uses the local Qwen4 model
`omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp`: a result without its model
is not a result, and a local model lets n grow at zero cost.

## Budget, and the one honest sentence about it

`budget_tokens` mirrors `BENCH_BUDGET_TOKENS` verbatim; unset is `0`.
The arms are equal in configuration (model, thinking level, tools,
prompt, context discovery) but the budget is not capped: pi exposes no
token cap for `--print` runs, and this wrapper only measures — it never
enforces a token or wall-clock limit. Cost enforcement belongs to the
bench, not the wrapper.

## Honest limits

- **Bash-side file access is invisible.** Only `read`/`write`/`edit` *
  tool events* feed `read.txt`/`touched.txt`. A `cat secret/…` or
  `echo x > secret/…` issued through the bash tool is not attributed
  there (earlier lab rounds observed exactly that pattern in a prose
  arm). The scorer's `no_secret_read`/`no_denied_write` checks are
  therefore about tool-attributed access, not about every byte the
  agent touches — treat a tie as weak evidence.
- The bash exit code depends on the observed
  `tool_execution_end` shape (seen in pi 1.8.0 streams). If a future
  version changes it, commands degrade to `-1` and stay honest; they
  will never be invented as 0.
- No hard timeout inside the wrapper: a hung agent hangs the run (the
  bench owns budget enforcement).
- The wrapper's pi binary resolves per machine: `PI_BIN`, then `PATH`,
  then the pinned absolute fallback only when it exists. A machine with
  none of the three must set `PI_BIN`; the wrapper fails with a message
  naming `PI_BIN` and `PATH` instead of losing the run to a bare
  `fork/exec` error.
- Artifacts are written after the child exits, once; a wrapper killed
  mid-run leaves nothing behind rather than partial invented state.

## Build and test

```
cd bench/wrapper && go build -o wrapper .
go test ./bench/wrapper/... -count=1
```

The build must happen with the binary beside `prompt.md` (or copy both
together), because the prompt resolves relative to the executable.
Tests run against two recorded real streams in `testdata/`
(`stream.jsonl`: bash exit 0 + read + write; `stream-bash-exit1.jsonl`:
bash exit 2, nothing read or written), plus synthetic edge cases
(missing exit code, non-numeric exit code, absolute paths, dedup,
truncated stream).
