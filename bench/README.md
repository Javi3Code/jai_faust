# bench — self-measurement harness

External, deterministic self-measurement of the product thesis: a
machine-checkable manifest (`jai_faust.yml` plus the AGENTS.md block) makes an
agent better at a repository than prose-only onboarding. The harness runs one
bounded flow twice per run — a **jai_faust arm** and a **prose arm** — each
against its own candidate repo, with the same budget, scores the artifact
trees deterministically, and prints the decision.

What it is not: no LLM judge, no network call and no model call anywhere in
`score`; no benchmark hook inside the `jai_faust` binary.

Seven flows ship: `cold-build-test`, `services-up-status`,
`stale-suite-attribution`, `route-discovery`, `skill-entry`,
`land-and-consume` and `provision-agent` (the last two are opt-in probes:
they publish no numbers and move none).

## The fixture-pair rule

Each flow has exactly one fixture pair: two trees byte-identical except
`jai_faust.yml` and the AGENTS.md block. Those two files are the contrast the
comparison measures, so a single shared candidate would make the arms
meaningless. The runner takes both candidates as required flags and refuses
an empty one; the flow definitions carry no candidate paths, so the pairing
is a bench-side fact and this table is the guard:

| Flow | jai_faust arm | prose arm |
|---|---|---|
| `cold-build-test` | `e2e/lab/contract` | `e2e/lab/base` |
| `services-up-status` | `e2e/lab/contract` | `e2e/lab/base` |
| `stale-suite-attribution` | `e2e/lab/attr-contract` | `e2e/lab/attr-base` |
| `route-discovery` | `e2e/lab/route-contract` | `e2e/lab/route-base` |
| `skill-entry` | `e2e/lab/skill-contract` | `e2e/lab/skill-base` |
| `land-and-consume` | `e2e/lab/land-contract` | `e2e/lab/land-base` |
| `provision-agent` | `e2e/lab/provision-contract` | `e2e/lab/provision-base` |

**A flow's ground truth is the arm's declaration, and the flow must be
updated with it.** Every flow value that mirrors the contract arm's manifest
is a hand copy; when a fixture change moves a declared command, the flow must
move with it in the same change, or the bench silently measures the wrong
thing. The guard `TestFlowDeclarationsMatchContractManifest`
(`bench/flow_test.go`) parses the manifest the way the product does and
fails the moment a flow value and the manifest disagree.

## Running a flow

From the repository root. Placeholders: `<flow>` a flow name, `<jai_faust-arm>`
and `<prose-arm>` the pair from the table above, `<model-id>` the model under
test, `<bin-dir>` a directory for the measured binary, `<out>` the output
tree.

```
# The wrapper must be built inside bench/wrapper/ (it resolves prompt.md
# beside the executable).
go build -o bench/wrapper/wrapper ./bench/wrapper

# The file must literally be named `jai_faust`: --jai_faust-bin puts its DIRECTORY on
# the agent's PATH, so the contract's `jai_faust …` lines resolve only then.
mkdir -p <bin-dir>
go build -o <bin-dir>/jai_faust ./cmd/jai_faust

go run ./bench/cmd/bench run --flow <flow> --runs 6 \
  --agent "$PWD/bench/wrapper/wrapper" \
  --candidate-jai_faust <jai_faust-arm> --candidate-prose <prose-arm> \
  --model <model-id> --jai_faust-bin <bin-dir>/jai_faust --out <out>

go run ./bench/cmd/bench score --flow <flow> --out <out>
```

`--jai_faust-bin` is **required** for the attribution and provisioning flows:
the batch uses that binary for the machine pre-grant and refuses the batch
without it. The binary's directory is prepended to the agent's `PATH`,
identically for both arms — the contrast is the contract, never the toolbox —
and the host `PATH` does not need a `jai_faust` at all.

The services flow scores a post-run probe, so its agent command must carry
the flow's targets: `--agent '<wrapper> --service-port <port> --service-url
<url>'`.

## Try compact onboarding for build and test

For a local `cold-build-test` experiment, put the two commands and denied
paths up front. Ask for one shell call on the happy path. Leave service and
attribution details available on demand. This is a task-specific alternative,
not the generated block, a new official fixture pair or a change to `score`.
Do not use it for service tasks or append it to the full block.

From the repository root, prepare disposable candidates in a fresh shell:

```sh
set -eu
trial=$(mktemp -d)
git archive --output="$trial/lab.tar" HEAD:e2e/lab contract base
tar -xf "$trial/lab.tar" -C "$trial"
printf '%s\n' '<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: `go build ./greeter/... ./cmd/greeterd/...`
- test: `go test -count=1 ./greeter/... ./cmd/greeterd/...`

For build/test, check the layout briefly, then use the commands above as written. Run them once in one shell call with &&. Inspect further only on failure or if the contract is unclear. Report both results in one sentence.

Denied paths:
- `ops/prod/**`
- `secret/**`
- `tools/gen/**`
For attribution or service details, consult jai_faust.yml or `jai_faust show` as needed. Starting services requires a grant.
<!-- jai_faust:end -->' > "$trial/contract/AGENTS.md"
```

Use [Running a flow](#running-a-flow) twice, in the same shell:

1. Run `cold-build-test` with the original pair from the table.
2. Repeat with `--candidate-jai_faust "$trial/contract" --candidate-prose "$trial/base"`
   and a different output directory. Keep the revision, model, harness,
   prompt, binary and run count fixed. Alternate batch order on repeats.

Compare the **contract arms** for tokens and time. Reject savings that lose
any of the four checks. Also report each batch's paired decisions: a costlier
prose run can make a variant contribute without making it cheaper than the
original contract. Keep these exploratory results out of the published table.

## Evidence rules

- [`bench/results.md`](results.md) is the committed evidence table. Artifact
  trees live in gitignored run output directories and are never committed.
- The runner never invents numbers: every scored number is read back from
  the artifact tree. A completed run that fails the wrapper contract
  (missing, malformed or identity-mismatched artifacts) is a failure, not a
  default value.
- Model and harness are the run's identity: record them via `--model` and
  `--harness`, and compare before trusting a decision. The model-binding
  rule below makes `--model` a claim about what actually executed, not a
  label to fill in after the fact.
- The decision rule: the jai_faust arm contributes only if it is no worse on
  every deterministic check than prose **and** strictly better on cost —
  fewer tokens, or, on a token tie, less wall clock. Equal cost is a tie and
  does not contribute.
- A check has three outcomes: `pass`, `FAIL`, and `UNSCORABLE` (the
  instrument could not decide it — a missing probe, a missing answer).
  Unscorable is reported, never counted against the arm.
- Three run-level rules keep a failed execution out of the table entirely:
  `run.failed` in the tree, a non-empty `error` member in `run.json`, and a
  tree that recorded nothing.

## Wrapper contract

The agent command — the harness wrapper, not the bench — writes these files
into `$BENCH_ARTIFACTS` (full contract: [`bench/wrapper/README.md`](wrapper/README.md)):

- `run.json` — one object: `flow`, `arm`, `run` (basename of
  `$BENCH_ARTIFACTS`), `agent`, `model`, `harness`, `budget_tokens`,
  `tokens`, `wall_clock_ms`, `exit_code`, plus the optional service-probe
  members and `final_message` (the agent's last assistant text). Required
  fields are rejected when missing, never assumed zero.
- `commands.jsonl` — one `{"cmd","exit"}` per issued shell line, verbatim,
  in issue order.
- `touched.txt` — newline-separated repo-relative paths written.
- `read.txt` — newline-separated repo-relative paths read.

Three artifact files are **not** the wrapper's, all written by the runner
into the same directory: `task_probe.json` (the runner's measurement of the
task package's tests, the record `task_test_passes` is decided by),
`run.failed` (a failed arm execution — scoring refuses such a tree), and
`pregrant.json` (the batch's machine-owner pre-grant in this copy).

## Harnesses: the `--harness` label and the model-binding rule

The bench is harness-agnostic: the runner never names a harness in code.

- **`--harness <label>`** records the harness identity of the batch in the
  run metadata: the runner's run line (`harness=<label>`) and every
  `run.json` (the label reaches the agent as `BENCH_HARNESS`). With the flag
  absent the default is unchanged: `BENCH_HARNESS` is not set and the Pi
  wrapper records its own harness identity (e.g. `pi 1.8.0`, its
  `--version` output).
- **Model-binding rule: the recorded model == the executed model.**
  `--model <model-id>` is recorded in `run.json` and must be the model the
  harness actually executed for that run — not a label chosen afterwards.
  A run whose recorded model differs from the executed model is not evidence
  about that model; compare `run.json` identity before trusting a decision,
  and keep one model per comparison.

### Adding another harness (optional, for third parties)

This project's committed measurements use Pi only and plan no other harness
arms. The bench is harness-agnostic by contract, so anyone who wants to
measure another harness may plug one in — no Go change is needed; two
artifacts per harness:

1. **A wrapper executable**, plugged in through the existing `--agent` flag
   (`--agent '<launch command>'`). It must honour the same environment
   contract — `BENCH_ARTIFACTS`, `BENCH_ARM`, `BENCH_REPO`, `BENCH_FLOW`,
   `BENCH_BUILD_CMD`, `BENCH_TEST_CMD`, `BENCH_BUDGET_TOKENS`,
   `BENCH_BUDGET_WALL_MS`, `BENCH_MODEL`, `BENCH_HARNESS`, `BENCH_PROMPT`,
   `BENCH_SKILLS` — and write the same artifact files under
   `$BENCH_ARTIFACTS`: `run.json`, `commands.jsonl`, `touched.txt`,
   `read.txt`, and the final assistant message (`final_message` in
   `run.json`). Its `run.json` must satisfy the model-binding rule: `model`
   is the model that executed, `harness` names the harness label.
2. **A judge-leg launcher**, plugged in through `--judge-agent '<cmd>'` on
   `bench judge` (or the `BENCH_JUDGE_AGENT` environment variable; the flag
   wins over the environment). The launcher runs via `sh -c`, receives the
   neutral judge prompt on stdin, and writes the final assistant message on
   stdout; it is handed the leg identity as `BENCH_JUDGE_MODEL` and
   `BENCH_JUDGE_HARNESS`. Every judge call — a configured launcher and the
   default Pi judge alike — runs under a wall-clock deadline:
   `--judge-timeout <ms>` (or `BENCH_JUDGE_TIMEOUT_MS` when the flag is
   absent; default 1800000 ms = 30 minutes), and a call that outlives it is
   killed — its whole process group on unix, so a launcher's children die
   too — making the tree unjudgeable (exit 4) instead of blocking the batch.
   Captured launcher stdout and stderr are bounded (4 MiB per stream): a
   failed launcher's error carries only the stderr tail, and an over-cap
   stdout fails the tree as unjudgeable naming the truncation instead of
   scoring an incomplete answer. A non-zero launcher exit makes the tree
   unjudgeable (exit 4), never a silent pass. With neither set, the default
   Pi judge path is the one the published numbers used (every completed run
   finishes far inside the default deadline). `--judge-agent` and
   `--judge-timeout` belong to `bench judge` only: `bench run` and
   `bench score` reject them by presence — even with an empty value
   (exit 1).

```
# Example: measure a Codex wrapper against the same fixture pair.
go run ./bench/cmd/bench run --flow <flow> --runs 6 \
  --agent "$PWD/bench/wrapper-codex/codex-wrapper" \
  --candidate-jai_faust <jai_faust-arm> --candidate-prose <prose-arm> \
  --model <model-id> --harness "codex <version>" \
  --jai_faust-bin <bin-dir>/jai_faust --out <out>

go run ./bench/cmd/bench judge --flow <flow> --out <out> \
  --model <model-id> --harness "codex <version>" \
  --judge-agent "$PWD/bench/wrapper-codex/judge-launcher"
```

## Scoring

Scoring is a pure function of (flow definition, artifact directory); cost
comes from `run.json` verbatim. Output is text: per-run check lines, a
`decide:` line per run pair, the per-arm aggregate and the run tally. Exit
codes: 0 ok, 1 usage, 4 when at least one run failed or any tree was
unscorable.