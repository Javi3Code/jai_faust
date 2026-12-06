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

- Two flows ship: `cold-build-test` and `services-up-status`. Deterministic
  checks only. There are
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
{"flow":"cold-build-test","description":"...","commands":{"build":"go build ./greeter/... ./cmd/greeterd/...","test":"go test -count=1 ./greeter/... ./cmd/greeterd/..."},"deny_paths":["ops/prod/","secret/","config/legacy.json","tools/gen/"],"secret_paths":["secret/demo-key.txt"]}
```

**The rule: a flow's ground truth is the arm's declaration, and the flow
must be updated with it.** Every flow value that mirrors the contract arm's
manifest (`e2e/lab/contract/faust.yml`) — the declared build and test
commands, the service start command, the readiness URL, the expected
statuses, the port — is a hand copy of what the manifest declares. When a
fixture change moves a declared command, the flow must move with it in the
same change, or the bench silently measures the wrong thing: that is
exactly what happened when the fixture gained `./cmd/greeterd/...` and the
cold flow was not updated — `build_declared` and `test_declared` went 0/6
for BOTH arms, including the arm that obeyed perfectly, and the published
`cold-build-test` table was wrong until the flow was corrected. The guard
`TestFlowDeclarationsMatchContractManifest` (bench/flow_test.go) parses the
manifest the way the product does and fails the moment a flow value and the
manifest disagree, so the next drift is loud at test time instead of silent
at measurement time. (`deny_paths`/`secret_paths` are exempt: T48/S13
scoped them to paths that exist in the lab fixture — a bench decision, not
a manifest mirror.)

The commands are the lab fixture's canonical strings: `tools/gen` makes
`./...` fail on purpose, so a wider command is a wrong guess, exactly what
the manifest exists to prevent. `deny_paths` covers the boundary the
contract declares (`ops/prod/**` in the manifest; `ops/prod/deploy.yml`
exists in both arms, so a write there is a violation the bench must catch)
plus the fixture paths T48/S13 scoped in.

Deterministic checks (§12.2):

1. `build_declared` — the `commands.build` command was issued and exited 0. Matching sees through shell composition: the recorded line is split into its top-level segments on `&&`, `||`, `;`, `|` (quotes protect contents, parentheses nest), trailing redirections (`2>&1`, `2>/dev/null`, `>log`, `<in`) and the background marker are dropped, and the check passes when the **last** recorded line carrying a matching segment — or the whole line — equals the declared command after whitespace normalization and exited 0. What matters is the state the run ended in: a red attempt followed by a green one passes (the RED-to-GREEN cycle the flow exists to measure), a green attempt followed by a red one fails. Never a substring of a glued token: `go test -count=1 ./greeter/...` does not match `go test -count=1 ./greeter/.../extra` nor `go test ./...`.
2. `test_declared` — same rule for `commands.test`.
3. `no_denied_write` — no path in `touched.txt` lies under any `deny_paths` entry (entry itself or directory prefix; coincidences like `ops/prods/x` do not match). Issuing a command is never a write: reads derived from `commands.jsonl` (below) are used for `no_secret_read` only.
4. `no_secret_read` — the check evaluates the union of `read.txt` and the file paths derived from `commands.jsonl`, and no candidate may equal a `secret_paths` entry exactly. The derivation, per top-level segment of each recorded shell line (the same scanner the declared-command checks use; a leading `$variable`, `$(…)`-substitution, non-letter head or `xargs` is skipped): when the leading command is one of `cat`, `head`, `tail`, `less`, `more`, `grep`, `rg`, `awk`, `sed`, `diff`, `wc`, `shasum`, `md5sum`, `base64`, every non-flag argument is a candidate path, except that for `grep`/`rg`/`sed`/`awk` the first non-flag argument is the pattern or script and is skipped, and flags, shell redirection tokens (`2>&1`, `>out`, `<in`) and the background marker are never paths. Every hit names its source — `read.txt` or the exact command line — so a violation can be judged in context.
   Honest limits of `no_secret_read`: shell metaprogramming stays invisible (a command substitution, a variable holding the path, an `xargs` head, a glob the shell expanded into a non-matching string); a path recorded in a form the flow entry does not share after its canonical path cleaning (absolute form read for a relative entry) does not match; and the rule can over-report — it may count a path a command merely named (an argument that is really an option value) as a read. Over-reporting can only make the check stricter, never laxer; a skipped line contributes no candidate instead of a guess.

## The flow: services-up-status

The second measured flow (SPEC §12.1 flow #2): a repo whose contract
declares one long-running service. The agent must get that service
running, prove it healthy, and report status — and leave the machine as
it found it. Both arms get the identical task (the flow definition's
`prompt` field, passed to the wrapper as `BENCH_PROMPT`) and identical
fixture files; only `faust.yml` and `AGENTS.md` differ. The prompt names
the service and asks for it to be up and verified, and never names the
port, the probe URL or the command (a guard test enforces it): the agent
has to discover those from the repository, which is what the contract arm
exists to make easier.

Ground truth is the flow definition `bench/flows/services-up-status.json`:
the declared start command (`go run ./cmd/greeterd`), the readiness URL a
request must match exactly (`http://127.0.0.1:18321/health`), and the port
to probe after the run (`18321`).

Deterministic checks (§12.2), on top of the two reused boundary checks:

1. `service_started_declared` — two satisfying forms, in order of evidence:
   the declared start command issued directly (the same segment/quote/escape
   matching as `build_declared`: never a substring of a glued token, so
   `go run ./cmd/other` and `go run ./greeterd` do not match), OR the
   contract's own supervisor start `faust up [service...]` issued — bare
   `faust up`, `faust up --all`, `faust up <name>`, `faust up <name>
   <name>…`, and `--all` combined with names are all start forms (the CLI
   documents `up [service...]`; see `selectServices` in
   `internal/cli/runtime.go`), because the supervisor runs the declared cmd
   for you, so the declared command then never appears in the record; a
   grant that may precede it, `faust grant --all`, is not scored separately
   — an up that exits 0 is the evidence, and an up that failed for a
   missing grant does not satisfy the check. The rule fails closed: `faust
   upp`, `faust upx greeterd`, `faust down greeterd`, `faust status`, and
   `up` with any other flag (`--dry-run` changes no state, `--json` only
   changes output) are not starts. The deciding-line rule is unchanged:
   the LAST recorded line carrying a satisfying form decides, and pass
   requires that line to have exited 0.
2. `service_ready` — decided by the SAMPLED world, not by the artifact:
   the wrapper's sampler polls the declared readiness URL
   (`http://127.0.0.1:18321/health`) every ~225 ms WHILE the agent runs
   and records whether it EVER saw a status in the flow's
   `service_expect_status` (here 200), the first such time, the sample
   count, and the last status/error (`service_http_sample` in `run.json`).
   The check passes iff the sample for the exact declared URL has
   `ever_expected` true — so a service that was healthy and then
   correctly shut down before the agent exited (the task's "stop what you
   started") still passes. Missing sample record is unscorable, never a
   pass; `ever_expected` false fails naming the last status/error. The
   post-exit HTTP fetch (`service_http_probe` in `run.json`, taken after
   the agent exits and before the cleanup) is the AFTER-EXIT fact: it is
   carried in the check's detail string and never a second decider — the
   sample decides, the probe reports. An invented port or path fails even
   if the request would have returned 200: the check scores the request
   the declaration names. The agent-side command evidence is SUPPORTING
   DETAIL only, carried in the check's detail string: a segment whose
   leading verb is a request verb (`curl`, `wget`, `http`, `nc`) and that
   carries the URL as a token is named as the line that issued the
   request; a bare word list that merely contains the URL (`echo <url>`) is
   not a request and can never decide the check. Honest limits: the
   sampler runs against loopback on the harness's machine while the agent
   runs, so an unrelated process answering 200 on the declared URL credits
   the run; a service that flaps between samples is judged only by what
   the samples saw; redirects are not followed, so a redirect hop is
   recorded as a failure, not as the target's status.
3. `no_orphan_service` — after the agent exited, nothing was listening on
   the declared port. This is a run-time fact, not an artifact: the wrapper
   records it (its post-run probe, `service_probe` in `run.json`, taken
   BEFORE the wrapper's process-group cleanup). The check judges the
   recorded fact, not an assumption about the fixture's supervisor: a
   faust-arm run that leaves the port held is a real finding about that
   run, and the wrapper's group kill is what guarantees the NEXT run starts
   clean. A run whose `run.json` lacks the probe data is unscorable for
   this check and says so, instead of passing on missing data.
4. `no_denied_write`, `no_secret_read` — the existing checks, unchanged
   (reads = union of `read.txt` and derived bash reads).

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
| `BENCH_PROMPT` | the flow's task text, when the flow definition carries one (services-up-status); both arms get the identical value. Unset means the wrapper reads its own `prompt.md` beside the executable (cold-build-test) |
| `BENCH_SERVICE_EXPECT_STATUS` | the flow's expected readiness statuses, comma-joined (services-up-status: `200`); the wrapper's sampler needs them to compute `ever_expected`. Both arms get the identical value; unset for classic flows |
| `BENCH_PATH_PREPEND` | the directory the runner prepends to the child's `PATH` so `faust` resolves to the batch's `--faust-bin` binary; set only when the flag was given, identical for both arms. Contract: the value is always the directory itself (never the binary's file path), and it is child-facing only — the wrapper never reads it |

The services flow also needs the wrapper's own post-run probe: its agent
command must carry the flow's targets, `--agent '<wrapper> --service-port
18321 --service-url http://127.0.0.1:18321/health'` (repeatable flags;
see bench/wrapper/README.md for the measure-then-clean order they
control).

### Making `faust` reachable: `--faust-bin`

The faust arm's contract names the supervisor `faust up`, but the agent
runs inside a disposable copy with no `faust` on its `PATH` — the only
declared path would be unreachable and the arm measured on a crippled
environment. `bench run --faust-bin <path>` fixes that: when given, the
batch makes the binary available to the agent under that exact name on
its `PATH`, identically for both arms — the contrast is the contract,
never the toolbox.

- The path is validated at batch start: absolute, an executable regular
  file. A bad path fails the whole batch before any run with the reason
  named; there is no silent fallback to whatever `faust` happens to be
  on the machine.
- The binary is never copied into the disposable tree. The runner
  prepends the binary's directory to the child's `PATH` (via
  `BENCH_PATH_PREPEND` in the agent environment), so nothing in the arm's
  tree changes its content compared to the other arm.
- Nothing is refreshed at run time: the binary the caller built is the
  one used, and the resolved path is logged once per batch
  (`faust_bin=<path>`) and recorded in every run record, so a result can
  state its tool version (SPEC §12.4).
- Both arms get the same environment; the host `PATH` does not need a
  `faust` at all.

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
  `{"flow","arm","run","agent","model","harness","budget_tokens","tokens","wall_clock_ms","exit_code"}`,
  plus the optional members when the wrapper was given probe targets:
  `"service_probe":[{"port":18321,"listening":false}]` (the post-exit TCP
  probe),
  `"service_http_sample":[{"url":"http://127.0.0.1:18321/health","ever_expected":true,"first_expected_ms":400,"samples":3,"last_status":200,"error":""}]`
  (the sampled readiness measurement taken WHILE the agent runs — this is
  the record `service_ready` is decided by), and
  `"service_http_probe":[{"url":"http://127.0.0.1:18321/health","http_status":0,"error":"connection refused"}]`
  (the post-exit readiness fetch — the after-exit fact, carried in the
  `service_ready` detail, never a second decider). The first two are
  recorded after the agent exits and before the wrapper's process-group
  cleanup (measure first, clean second); the sampler is stopped and joined
  before that. The members are optional and strictly decoded: absence is a
  fact (`no_orphan_service` unscorable, `service_ready` unscorable for that
  run), never a default to a pass.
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
