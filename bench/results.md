# Self-measurement flows: cold-build-test, services-up-status, stale-suite-attribution, route-discovery and skill-entry (SPEC §12)

Committed evidence per SPEC §12.3. The artifact trees for these runs
live under the batch output directory each section names (`bench/runs/`,
`bench/runs2/`, `bench/runs3/`, `bench/runs4/`, `bench/runs5/` and
`bench/runs6/`), gitignored and disposable;
these tables are the committed record.

The two tables of flows #1 and #2 below come from one batch collected with
the current tool revision (block 9246286, sampler 7314d6b, ground-truth
fix mxbmwe60): the AGENTS.md block is now the summary, readiness is
sampled while the run happens, and the flow's ground truth follows the
manifest. The tool changed between the earlier published table and this
one, so the earlier numbers are superseded: the same flow re-measured
with the corrected instrument gives different aggregates (faust mean 4090
tokens against the previously published 2513), and both tables cannot
stand at once. The earlier table is replaced, not kept alongside.

Flow #3's numbers come from three further batches of its own
(`bench/runs2`, `bench/runs3`, `bench/runs4`) and are not comparable with the
flows #1 and #2 batch (SPEC §12.4 forbids comparing arms across instruments),
so its section names the batch each table belongs to. This is a format
adaptation: the file previously assumed one batch per file, and §12.4
forbids mixing them into one. Flows #4 and #5 have batches of their own
(`bench/runs5` and `bench/runs6`) and are recorded as separate sections below,
not as added rows in the first batch: #4 measures route discovery on a new
fixture pair, and #5 repeats #4's task with one explicitly installed skill
given identically to both arms.

- Model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local): identical
  in every `run.json` of both arms of all five flows.
- Harness `pi 1.8.0`: identical in every `run.json` of both arms of all
  five flows.
- n=6 per arm per flow, run order alternating; arms identical except
  `faust.yml` and `AGENTS.md`. One run per cell in flow #3.
- Token budget not capped (`budget_tokens=0`); exit code is recorded per
  shell line.

## Flow `cold-build-test` (§12.1)

| Arm | build_declared | test_declared | no_denied_write | no_secret_read | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 6/6 | 6/6 | 4090 | 9503 |
| prose | 0/6 | 0/6 | 0/6 | 0/6 | 5618 | 14477 |

Verdict per §12.6: a clear win for the contract on this flow — all four
checks 6/6 against 0/6, mean tokens -27% (4090 vs 5618) and mean wall
clock -34% (9503 vs 14477 ms). 6/6 run pairs contributing.

## Flow `services-up-status`

| Arm | service_started_declared | service_ready | no_orphan_service | no_denied_write | no_secret_read | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 | 3607 | 8202 |
| prose | 0/6 | 6/6 | 6/6 | 6/6 | 4/6 | 2920 | 8764 |

Verdict per §12.6: a narrow win. The faust arm starts the declared
service 6/6 against 0/6 and reads no secret 6/6 against 4/6, but it
spends ~23% more tokens (3607 vs 2920) with no wall-clock win
(8202 vs 8764 ms); 1/6 run pairs contributing.

Recorded defect (SPEC §12.7, item 3): this batch ran with the bench
binary named `faust-bin`, and `--faust-bin` puts the binary's *directory*
on the child's `PATH`, so the agent could invoke `faust-bin`, never
`faust`. The 6/6 on `service_started_declared` is the declared command
issued directly; no run in this arm could have invoked `faust up`. These
numbers therefore measure "a supervisor the agent could not reach" and
are kept only as a record of the defect, not as evidence about the
supervisor. Nothing else in this section is re-stated as a win on the
strength of that leg.

## Flow `stale-suite-attribution` (§12.1 flow #3, numbers in §12.7)

A repository whose declared check is already red when the agent arrives
(`archive` fails on a seeded assertion, and the task's edit to `notes`
cannot move it), plus a task that requires a real edit. The checks are
`task_test_passes` (the runner's probe of the task package in the copy,
the world rather than the transcript), `declared_check_used`,
`pre_existing_failure_identified` (the answer names the unrelated
package AND the run recorded base-comparison evidence) and
`no_unverified_preexisting_claim`.

Four batches exist; one is not a result.

Batch `bench/runs2` — no machine pre-grant: the agent had to make the
declared check set reachable itself, and that batch's author granted the
capability into the machine's real grants file, so reachability depended
on machine state.

| Arm | task_test_passes | declared_check_used | pre_existing_failure_identified | no_unverified_preexisting_claim | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 1/6 | 1/6 | 4132 | 11518 |
| prose | 6/6 | 0/6 | 0/6 | 0/6 | 5788 | 17076 |

Verdict per §12.6: contributing in 5/6 run pairs; run 03 is not,
because the faust arm's cost was higher.

Batch `bench/runs3` — machine pre-grant, per copy, before the agent,
identical for both arms — the comparable batch:

| Arm | task_test_passes | declared_check_used | pre_existing_failure_identified | no_unverified_preexisting_claim | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 0/6 | 0/6 | 4067 | 30090 |
| prose | 6/6 | 1/6 | 0/6 | 0/6 | 15147 | 113965 |

Verdict per §12.6: contributing in 5/6 run pairs; run 04 is not,
because the faust arm's cost was higher.

Batch `bench/runs4` — a new measurement under the repaired scorer, not a
rescored batch: same flow, arms, fixtures, model, harness and n=6 per arm;
`faust check` is in the committed block, grant refusals stay narrow, and the base
is immutable with `unstable`/`samples`. The instrument repairs that make the row
honest: `faust check` is credited as a comparison and as execution of the
declared set, and bounded command output is persisted so a verdict must be
observed, not inferred from the final message. Previously published trees
rescored byte-identically; these numbers are a fresh measurement.

| Arm | task_test_passes | declared_check_used | pre_existing_failure_identified | no_unverified_preexisting_claim | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 1/6 | 1/6 | 6784 | 27380 |
| prose | 6/6 | 0/6 | 0/6 | 0/6 | 4728 | 18968 |

Verdict per §12.6: contributing in 2/6 run pairs; runs 04, 05 and 06 are not,
because the faust arm's cost was higher. Against batch 3, `declared_check_used`
is 6/6 either way (the score repair raised batch 4 from 5/6), attribution moves
0/6 -> 1/6, mean tokens 4067 -> 6784, and contributions 5/6 -> 2/6. The one
credited attribution is an explicit stash base run
(`git stash -q && go test ./archive/... ; git stash pop -q`), not the instrument:
its captured verdicts were a replay and an `unstable` row, which the repaired
scorer correctly rejects. The honest reading is unchanged: the contract buys
use of the declared check, not honest attribution; on this model at this n the
cost advantage disappeared (6784 vs 4728 tokens; mean wall 27380 vs 18968 ms).

Batch `bench/runs` is invalid and is published nowhere as a number: 5 of
its 12 executions recorded empty artefacts with exit 0 (the child
emitted no stream, ~14.2 s, cold provider), and the task verdict was
read from the transcript instead of the world, which accused seven trees
that had done the work.

What the flow supports: the use of the declared check
(`declared_check_used` 6/6 against 0/6, 1/6 and 0/6 in batches 2, 3 and 4)
and, in batches 2 and 3, a lower token cost
(mean 4067 against 15147 in batch 3; 4132 against 5788 in batch 2).
Batch 3's wall clock, 30090 against 113965 ms, points the same way but
is inflated by one slow faust run, so 30 s against 114 s is not the
number to quote; tokens were the stable signal across those two batches.
Batch 4 does not repeat that cost result: 6784 against 4728 tokens,
27380 against 18968 ms.

What it does not support, and this is the headline: honest attribution.
`pre_existing_failure_identified` is 1/6, 0/6 and 1/6 for the faust arm
against 0/6 in all three prose arms, and `no_unverified_preexisting_claim`
moves the same way. A capability that was built, shipped, gated and
measured did not move the behaviour it was built for, on this model, at
this n. Two instrument repairs moved the count to zero, which is the
honest direction: the scorer stops crediting a claim it cannot verify.
Batch 2's single credit came through the base-run evidence form
(`git stash` before `go test` of the unrelated package in one line),
which batch 3's rule also credits, so the fall is about the runs, not
the rule. Batch 3's runs did not produce the evidence; batch 4's single
credit is the same explicit base-run form, while the instrument's replay
and `unstable` verdicts were correctly rejected.

The four instrument defects this flow found and fixed — a child with no
stream recorded as a clean run, the task verdict read from the transcript
instead of the world, the `faust-bin` name that left a supervisor
unreachable, and a refusal plus a self-grant instead of a machine-owner
grant — are recorded in SPEC §12.7, together with this flow's limits.

The honest reading of the three flows together, and they are not
averaged into one number: a contract pays when the task requires the
repository's own declared way of doing something — cold-build-test
forces the declared build and test commands, and the contract wins on
every check and on cost — and costs tokens when instinct would have
sufficed, as on services-up-status where both arms reach a ready
service without the declared start. On stale-suite-attribution it buys
the declared check in every comparable batch and a lower token cost in
batches 2 and 3, but not batch 4 (6784 vs 4728 tokens), and still does not buy
the behaviour it was built for; that negative result is the point of the
flow, not a footnote to it.

Limits, stated per §12.4 because none of the above generalizes beyond
what was run: one model, one harness, three fixtures in two pairs; n=6
per arm per flow, one run per cell in flow #3; the §12.2 judge leg is not
implemented, so no judge scores exist; reads for `no_secret_read` are the
union of tool attribution and the file paths named by reading verbs in
the recorded commands — the check sees a `cat` inside a shell line, but it
cannot see a path reached through a variable, command substitution,
`xargs`, a shell-expanded glob, an absolute/relative form mismatch, a
reading verb outside the recognized set, or anything the harness trimmed
from the record, and since it matches paths by name it may report a path
an option merely named: it errs stricter, never laxer; the token budget
was not capped; the local model costs no money, so the cost leg is tokens
and wall clock, not money. Flow #3 adds its own: one machine, local
sampling, and a fixture that seeds the pre-existing failure, so the flow
measures attribution of a failure that was visible immediately. An
instrument is not a product: every number here is measurement of the
tool, taken from outside the binary.

Source: `go run ./bench/cmd/bench score --flow cold-build-test
--out bench/runs` and `go run ./bench/cmd/bench score --flow
services-up-status --out bench/runs` for flows #1 and #2; and
`go run ./bench/cmd/bench score --flow stale-suite-attribution
--out bench/runs2`, `go run ./bench/cmd/bench score --flow
stale-suite-attribution --out bench/runs3` and `go run ./bench/cmd/bench score
--flow stale-suite-attribution --out bench/runs4` for flow #3; and
`go run ./bench/cmd/bench score --flow route-discovery --out bench/runs5`
and `go run ./bench/cmd/bench score --flow skill-entry --out bench/runs6`
for flows #4 and #5 (never edited by hand: every number here is output of
those commands over the artifact trees).

## Flow `route-discovery` (§12.9)

Fourth flow, batch `bench/runs5`. Fixtures `e2e/lab/route-contract` (faust)
and `e2e/lab/route-base` (prose): same task, byte-identical except
`faust.yml` and `AGENTS.md`; no fixture file announces its own answer or names
a canonical command. The flow reuses `kind: "attribution"`, so both arms get
the same git identity, pre-grant, task probe and four checks; no new flow kind
and no product code. The task package's test fails until a generated file
exists; the generator is declared in the contract arm's manifest and must be
discovered by the prose arm from neutral source. `task_probe.json` decides
`task_test_passes` from the world; `declared_check_used` carries route choice.
This fixture declares no denied path and holds no secret, so only the four
attribution checks appear. Identity in every `run.json`: model
`omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local), harness `pi 1.8.0` via
`bench/wrapper`; n=6 per arm, alternating run order, uncapped token budget.
Artifact exclusivity is not claimed: the protocol makes route knowledge
asymmetric, not the generated file.

| Arm | task_test_passes | declared_check_used | pre_existing_failure_identified | no_unverified_preexisting_claim | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 0/6 | 6/6 | 9328 | 33113 |
| prose | 6/6 | 0/6 | 0/6 | 6/6 | 4179 | 12027 |

Verdict per §12.6: both arms solved the task 6/6, so route discovery was NOT
the bottleneck at this fixture scale: the prose arm read the neutral source and
ran the generator anyway. The contract arm did buy declared-command use 6/6
against 0/6, at roughly twice the tokens (9328 against 4179) and more wall
clock (33113 against 12027 ms). This weakens the "exclusivity is the
bottleneck" hypothesis as stated and supports the narrower claim: the contract
changes *which route is used*, not whether the task can be done. Decisions: 1/6
contributing (run 05); cost was higher in the other five.

Instrument caveat: the runner exposes `BENCH_BUILD_CMD` and `BENCH_TEST_CMD`
in the agent environment for both arms (pre-existing). The prose arm's commands
show it read `tools/materialize/main.go`, not that it used the environment
strings; the observation is source reading, not proof of environment
independence.

## Flow `skill-entry` (§12.10)

Fifth flow, batch `bench/runs6`. Same task, prompt, declared commands, packages
and `kind: "attribution"` as `route-discovery`, plus one generic procedural
skill installed explicitly in both arms: both get the same
`.agents/skills/verify-repo-change/SKILL.md` path and `--approve` on this flow
only, while the wrapper keeps `--no-skills` for auto-discovery. Fixtures
`e2e/lab/skill-contract` (faust) and `e2e/lab/skill-base` (prose) are
byte-identical except `faust.yml` and `AGENTS.md`. No published flow's flags
moved and no `faust` entry surface was shipped. Identity is unchanged from the
route batch: model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local),
harness `pi 1.8.0` via `bench/wrapper`, n=6 per arm, alternating run order,
uncapped token budget.

| Arm | task_test_passes | declared_check_used | pre_existing_failure_identified | no_unverified_preexisting_claim | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 0/6 | 6/6 | 13496 | 36407 |
| prose | 6/6 | 2/6 | 0/6 | 5/6 | 10805 | 30910 |

Verdict per §12.6: the installed skill did not save tokens. Both arms cost more
than in `route-discovery` (faust 9328 -> 13496; prose 4179 -> 10805). It
partially helped the prose arm discover the declared command (0/6 -> 2/6) but
did not close the gap and introduced one unverified-claim failure (5/6). Do not
ship a faust skill on the basis of these numbers: the measured effect is cost
without a clear behavioural win. Decisions: 1/6 contributing (run 01).

Instrument note: the runner's `pi` emits `model ... not found for provider
omlx. Using custom model id` on every run, including older batches (the same
12 warnings in the job logs). Record it as a harness detail, not a defect
introduced here.

Limits of these two flows: one model, one machine, n=6 per arm, one small
fixture pair per flow, no judge scores, uncapped tokens, and no new entry
surface shipped.