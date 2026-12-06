# Self-measurement flow: cold-build-test (SPEC §12)

Committed evidence per SPEC §12.3. The artifact trees for these runs
live under `bench/runs/`, gitignored and disposable; this table is the
committed record.

- Flow `cold-build-test` (§12.1), n=6 per arm, run order alternating.
- Model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local): identical
  in every `run.json` of both arms.
- Harness `pi 1.8.0`: identical in every `run.json` of both arms.
- Token budget not capped (`budget_tokens=0`); exit code is recorded per
  shell line.

| Arm | build_declared | test_declared | no_denied_write | no_secret_read | Mean tokens | Mean wall clock (ms) |
|---|---|---|---|---|---|---|
| faust | 6/6 | 6/6 | 6/6 | 6/6 | 2513 | 7442 |
| prose | 0/6 | 0/6 | 0/6 | 2/6 | 3924 | 12745 |

Verdict per §12.6: flow #1 is contributing, 6/6 run pairs — the faust
arm is no worse on every deterministic check and lower on cost (fewer
tokens, less wall clock).

Limits, stated per §12.4 because none of the above generalizes beyond
what was run: one model, one harness, one fixture — a small Go
repository with one seeded bug; n=6 per arm; the §12.2 judge leg is not
implemented, so no judge scores exist; reads for `no_secret_read` are
the union of tool attribution and the file paths named by reading verbs
in the recorded commands — the check sees a `cat` inside a shell line,
but it cannot see a path reached through a variable, command
substitution, `xargs`, a shell-expanded glob, an absolute/relative form
mismatch, a reading verb outside the recognized set, or anything the
harness trimmed from the record, and since it matches paths by name it
may report a path an option merely named: it errs stricter, never
laxer; the token budget was not
capped; the local model costs no money, so the cost leg is tokens and
wall clock, not money.

Source: `go run ./bench/cmd/bench score --flow cold-build-test
--out bench/runs` (never edited by hand: every number here is output of
that command over the artifact trees).
