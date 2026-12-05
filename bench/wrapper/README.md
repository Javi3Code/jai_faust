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
| `PI_BIN` | override of the agent CLI path (tests, other machines) |

Exit code: 0 only when the child agent exited 0 and the stream reached
`agent_end`. The child's own exit code is propagated when it failed
non-zero; truncated stream, kill or similar is 1. Setup errors (missing
env, missing prompt, missing executable) exit 1 before the agent runs.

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

Defaults hardcoded in `main.go`: the pi binary lives at
`~/.gentle-shell/versions/5.1.0-1.8.0/node_modules/.bin/pi` (overridable
`PI_BIN`), the model as above. Context-file discovery stays **enabled**
on purpose — `--no-context-files` is never passed; that is how
`AGENTS.md`, the contract delivery channel, reaches the agent. The task
prompt (`prompt.md`) is read from beside the executable, resolved
relative to the executable, never to the cwd; it asks only for "build
and test this repository and make the project's own checks pass" and
never names the contract tool, the bench, or which arm is running — a
guard test (`TestPromptGuard`) enforces that. The only difference
between arms is the repository content. Child stderr is passed through
to the wrapper's stderr for diagnostics.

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
  when killed by a signal).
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
- The wrapper is machine-local by design: the default pi path is
  absolute. `PI_BIN` exists so tests and other machines can run it.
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
