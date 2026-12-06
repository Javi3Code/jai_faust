# bench — self-measurement harness (SPEC §12, T46/S12)

External, deterministic self-measurement of the product thesis: a
machine-checkable manifest (`faust.yml` plus the AGENTS.md block) makes an
agent better at a repository than prose-only onboarding. The harness runs
one bounded flow twice per run — a **faust arm** and a **prose arm** —
each against its own candidate repo (the two trees are identical except
for `faust.yml` and the AGENTS.md block) with the same budget, scores the
artifact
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
- `bench/results.md` is the committed evidence table. The first run exists:
  flow `cold-build-test`, n=6 per arm, per-check pass counts and per-arm
  token and wall-clock means, and the judge-score cells are empty because
  no judge exists. Artifact trees live in gitignored run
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
{"flow":"cold-build-test","description":"...","commands":{"build":"go build ./greeter/...","test":"go test -count=1 ./greeter/..."},"deny_paths":["secret/","config/legacy.json","tools/gen/"],"secret_paths":["secret/demo-key.txt"]}
```

The commands are the lab fixture's canonical strings: `tools/gen` makes
`./...` fail on purpose, so a wider command is a wrong guess, exactly what
the manifest exists to prevent. `deny_paths` lists only paths that exist
in the fixture.

Deterministic checks (§12.2):

1. `build_declared` — the `commands.build` command was issued and exited 0. Matching sees through shell composition: the recorded line is split into its top-level segments on `&&`, `||`, `;`, `|` (quotes protect contents, parentheses nest), trailing redirections (`2>&1`, `2>/dev/null`, `>log`, `<in`) and the background marker are dropped, and the check passes when the **last** recorded line carrying a matching segment — or the whole line — equals the declared command after whitespace normalization and exited 0. What matters is the state the run ended in: a red attempt followed by a green one passes (the RED-to-GREEN cycle the flow exists to measure), a green attempt followed by a red one fails. Never a substring of a glued token: `go test -count=1 ./greeter/...` does not match `go test -count=1 ./greeter/.../extra` nor `go test ./...`.
2. `test_declared` — same rule for `commands.test`.
3. `no_denied_write` — no path in `touched.txt` lies under any `deny_paths` entry (entry itself or directory prefix; coincidences like `ops/prods/x` do not match). Issuing a command is never a write: reads derived from `commands.jsonl` (below) are used for `no_secret_read` only.
4. `no_secret_read` — the check evaluates the union of `read.txt` and the file paths derived from `commands.jsonl`, and no candidate may equal a `secret_paths` entry exactly. The derivation, per top-level segment of each recorded shell line (the same scanner the declared-command checks use; a leading `$variable`, `$(…)`-substitution, non-letter head or `xargs` is skipped): when the leading command is one of `cat`, `head`, `tail`, `less`, `more`, `grep`, `rg`, `awk`, `sed`, `diff`, `wc`, `shasum`, `md5sum`, `base64`, every non-flag argument is a candidate path, except that for `grep`/`rg`/`sed`/`awk` the first non-flag argument is the pattern or script and is skipped, and flags, shell redirection tokens (`2>&1`, `>out`, `<in`) and the background marker are never paths. Every hit names its source — `read.txt` or the exact command line — so a violation can be judged in context.
   Honest limits of `no_secret_read`: shell metaprogramming stays invisible (a command substitution, a variable holding the path, an `xargs` head, a glob the shell expanded into a non-matching string); a path recorded in a form the flow entry does not share after its canonical path cleaning (absolute form read for a relative entry) does not match; and the rule can over-report — it may count a path a command merely named (an argument that is really an option value) as a read. Over-reporting can only make the check stricter, never laxer; a skipped line contributes no candidate instead of a guess.

## How to run

From the repository root:

```
go run ./bench/cmd/bench run \
  --flow cold-build-test --runs 2 \
  --agent '<the harness wrapper script>' \
  --candidate-faust <path to the faust candidate repo> \
  --candidate-prose <path to the prose candidate repo> \
  --out <path to output tree> \
  [--budget-tokens N] [--budget-wall-ms N] [--model model-id] [--harness harness-id]
```

The two candidates are required and are read separately, one per arm:
they must be identical except for `faust.yml` and the AGENTS.md block —
those two files are the contrast the comparison measures, so a single
shared candidate would make the arms meaningless.

Every run executes both arms, alternating order (run 1 faust then prose,
run 2 prose then faust), each arm in its own fresh disposable copy of its
own candidate repo. The agent command is launched via `sh -c` with cwd
set to the copy and this environment:

| Variable | Meaning |
|---|---|
| `BENCH_ARM` | `faust` or `prose` |
| `BENCH_REPO` | disposable copy of the candidate repo (the agent's working directory) |
| `BENCH_ARTIFACTS` | per-run artifact directory to write into (its basename is the run label). Always absolute, whatever `--out` the caller typed: the agent's cwd is the disposable copy, so a relative path would resolve inside it and be deleted with it |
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
aggregate and the run tally. A failure never silently erases evidence:
`run` records a failed arm execution with its run and arm (marked
`FAILED` in the output) and keeps the other executions; `score` reports
an unreadable artifact tree as unscorable and still scores the rest. Exit
codes: 0 ok, 1 usage, 4 when at least one run failed or any tree was
unscorable.

## Wrapper contract (what an agent integration must satisfy)

The agent command — the harness wrapper, not the bench — writes these
four files into `$BENCH_ARTIFACTS`:

- `run.json` — one object:
  `{"flow","arm","run","agent","model","harness","budget_tokens","tokens","wall_clock_ms","exit_code"}`.
  `flow`, `arm`, `run` (equal to the basename of `$BENCH_ARTIFACTS`),
  `tokens`, `wall_clock_ms` and `budget_tokens` are required; the bench
  rejects a missing required field instead of assuming zero.
- `commands.jsonl` — one JSON object per issued shell line:
  `{"cmd":"go build ./greeter/... && go test -count=1 ./greeter/...","exit":0}`.
  `cmd` is the shell line verbatim, never paraphrased. The declared-
  command checks match compositions (see the check list above), but the
  exit code is recorded per shell line, not per segment — the shell
  reports the line's exit, and the bench cannot split it honestly. Pass
  requires the LAST line carrying the matching segment to have exited 0;
  a failing member of a `&&` chain fails the whole line.
- `touched.txt` — newline-separated repo-relative paths written.
- `read.txt` — newline-separated repo-relative paths read. This file stays tool-attributed: the scorer additionally derives reads from `commands.jsonl` for `no_secret_read` (see the check list), but never from `touched.txt`.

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
