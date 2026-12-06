# Self-measurement flows: cold-build-test and services-up-status (SPEC §12)

Committed evidence per SPEC §12.3. The artifact trees for these runs
live under `bench/runs/`, gitignored and disposable; these tables are the
committed record.

Both tables below come from one batch collected with the current tool
revision (block 9246286, sampler 7314d6b, ground-truth fix mxbmwe60):
the AGENTS.md block is now the summary, readiness is sampled while the
run happens, and the flow's ground truth follows the manifest. The tool
changed between the earlier published table and this one, so the earlier
numbers are superseded: the same flow re-measured with the corrected
instrument gives different aggregates (faust mean 4090 tokens against
the previously published 2513), and both tables cannot stand at once.
The earlier table is replaced, not kept alongside.

- Model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local): identical
  in every `run.json` of both arms of both flows.
- Harness `pi 1.8.0`: identical in every `run.json` of both arms of both flows.
- n=6 per arm, run order alternating; arms identical except `faust.yml`
  and `AGENTS.md`.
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

The honest reading of the two flows together, and they are not averaged
into one number: a contract pays when the task requires the repository's
own declared way of doing something — cold-build-test forces the declared
build and test commands, and the contract wins on every check and on
cost — and costs tokens when instinct would have sufficed, as on
services-up-status where both arms reach a ready service without the
declared start.

Limits, stated per §12.4 because none of the above generalizes beyond
what was run: one model, one harness, two fixtures; n=6 per arm per
flow; the §12.2 judge leg is not implemented, so no judge scores exist;
reads for `no_secret_read` are the union of tool attribution and the
file paths named by reading verbs in the recorded commands — the check
sees a `cat` inside a shell line, but it cannot see a path reached
through a variable, command substitution, `xargs`, a shell-expanded
glob, an absolute/relative form mismatch, a reading verb outside the
recognized set, or anything the harness trimmed from the record, and
since it matches paths by name it may report a path an option merely
named: it errs stricter, never laxer; the token budget was not capped;
the local model costs no money, so the cost leg is tokens and wall
clock, not money.

Source: `go run ./bench/cmd/bench score --flow cold-build-test
--out bench/runs` and `go run ./bench/cmd/bench score --flow
services-up-status --out bench/runs` (never edited by hand: every
number here is output of those commands over the artifact trees).