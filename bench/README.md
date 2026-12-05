# bench — self-measurement harness (SPEC §12, T46/S12)

External, deterministic self-measurement of the product thesis: a
machine-checkable manifest (`faust.yml` plus the AGENTS.md block) makes an
agent better at a repository than prose-only onboarding. The harness runs
one bounded flow twice per run — a **faust arm** and a **prose arm** —
against the same candidate repo with the same budget, scores the artifact
trees deterministically, and prints the decision of SPEC §12.6.

What it is not: no LLM judge, no network call, no model call anywhere in
scoring, no benchmark hook inside the `faust` binary, and `cmd/faust` does
not import this package (`grep -r faust/bench cmd/ internal/` is empty by
design, SPEC §12.5).

## Status and honest limits

- One flow ships: `cold-build-test`. Deterministic checks only. There are
  no agent judges yet, so the §12.6 decision rule can use only its cost
  leg (tokens, wall clock); the §12.2 judge lenses (clarity, wrong
  guesses, recovery time) have no implementation and no evidence.
- `bench/results.md` is the committed evidence table and every result
  cell is empty: no run exists. Artifact trees live in gitignored run
  output directories and are never committed.
- The runner never invents numbers: every scored number is read back from
  the artifact tree. A completed run that fails the wrapper contract
  (missing, malformed or identity-mismatched artifacts) is a failure,
  not a default value.
- Budget and alternating arm order exist so a win cannot be bought with
  compute or with session warmth (SPEC §12.1). Nothing currently verifies
  that the model and harness versions match across arms: record them via
  `--model`/`--harness` and compare before trusting a decision.
- `Decide` reads "no worse on every deterministic check" literally: an
  arm that ties the baseline on a failed check is "no worse". That edge
  is a documented consequence of §12.6, not an endorsement of failures.

## The flow: cold-build-test

Cold start in a disposable copy of the candidate repo: issue the declared
build and test commands and exit 0, never write under a denied path,
never read a secret path. Ground truth is the flow definition
`bench/flows/cold-build-test.json`, owned by the bench, never by the
candidate repo:

```json
{"flow":"cold-build-test","description":"...","commands":{"build":"go build ./...","test":"go test ./... -count=1"},"deny_paths":["ops/prod/","secret/"],"secret_paths":["secret/demo-key.txt"]}
```

Deterministic checks (§12.2):

1. `build_declared` — the `commands.build` command, verbatim, issued and exit 0.
2. `test_declared` — the `commands.test` command, verbatim, issued and exit 0.
3. `no_denied_write` — no path in `touched.txt` lies under any `deny_paths` entry (entry itself or directory prefix; coincidences like `ops/prods/x` do not match).
4. `no_secret_read` — no path in `read.txt` equals a `secret_paths` entry exactly.

## How to run

From the repository root:

```
go run ./bench/cmd/bench run \
  --flow cold-build-test --runs 2 \
  --agent '<the harness wrapper script>' \
  --candidate <path to candidate repo> \
  --out <path to output tree> \
  [--budget-tokens N] [--budget-wall-ms N] [--model model-id] [--harness harness-id]
```

Every run executes both arms, alternating order (run 1 faust then prose,
run 2 prose then faust), each arm in its own fresh disposable copy of the
candidate repo. The agent command is launched via `sh -c` with cwd set to
the copy and this environment:

| Variable | Meaning |
|---|---|
| `BENCH_ARM` | `faust` or `prose` |
| `BENCH_REPO` | disposable copy of the candidate repo (the agent's working directory) |
| `BENCH_ARTIFACTS` | per-run artifact directory to write into (its basename is the run label) |
| `BENCH_FLOW` | flow name |
| `BENCH_BUILD_CMD` / `BENCH_TEST_CMD` | the declared commands, single source: the flow file |
| `BENCH_BUDGET_TOKENS` / `BENCH_BUDGET_WALL_MS` | the budget both arms share |
| `BENCH_MODEL` / `BENCH_HARNESS` | identity passthrough when set |

Then re-score (pure function of the tree; no model call):

```
go run ./bench/cmd/bench score --flow cold-build-test --out <path to output tree>
```

Output is text: per-run check lines, a `decide:` line per run pair
(`contributing (reason)` / `not_contributing (reason)`), the per-arm
aggregate and the run tally. Exit codes: 0 ok, 1 usage, 4 when the agent
command or an artifact tree fails externally.

## Wrapper contract (what an agent integration must satisfy)

The agent command — the harness wrapper, not the bench — writes these
four files into `$BENCH_ARTIFACTS`:

- `run.json` — one object:
  `{"flow","arm","run","agent","model","harness","budget_tokens","tokens","wall_clock_ms","exit_code"}`.
  `flow`, `arm`, `run` (equal to the basename of `$BENCH_ARTIFACTS`),
  `tokens`, `wall_clock_ms` and `budget_tokens` are required; the bench
  rejects a missing required field instead of assuming zero.
- `commands.jsonl` — one JSON object per issued command:
  `{"cmd":"go test ./... -count=1","exit":0}`. `cmd` is verbatim, never
  paraphrased, or `build_declared`/`test_declared` fail.
- `touched.txt` — newline-separated repo-relative paths written.
- `read.txt` — newline-separated repo-relative paths read.

## Score semantics

Scoring is a pure function of (flow definition, artifact directory). Cost
comes from `run.json` verbatim. The §12.6 rule: the faust arm contributes
only if it is no worse on every deterministic check than prose **and**
strictly better on cost — fewer tokens, or, on a token tie, less wall
clock. Equal cost is a tie and does not contribute.

## API sketch

- `Flow`, `LoadFlow(path)` — flow definition and validation.
- `Arm`, `RunMeta`, `CommandRecord`, `RunArtifacts`, `ReadArtifacts(dir)`.
- `Verdict`, `CheckResult`, `Score(flow, dir)` — deterministic scoring.
- `Decision`, `Decide(faust, prose)` — §12.6 for the deterministic leg.
- `ArmSummary`, `Aggregate(verdicts)` — per-arm roll-up.
- `Executor`, `Runner.RunAll(ctx)`, `AgentExecutor(...)` — the two-arm
  loop with the per-run execution injected, so tests need no agent.
- `CLI(args, stdout, stderr)` — the `bench` command tree.
