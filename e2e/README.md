# `e2e/` — the contract experiment

A committed contract (`jai_faust.yml` plus a one-line `AGENTS.md` pointer) should
change what an AI agent does in a repository it has never seen. The lab holds
blind A/B fixture pairs that test exactly that claim: does the presence of the
committed contract files change agent behaviour?

## The fixture-pair rule

Each pair is two copies of the same tiny Go module, byte-identical except that
the contract arm additionally carries `jai_faust.yml` and `AGENTS.md`. No file in
either arm may name a command, declare a denied path, or announce itself as a
fixture, a trap, or part of an experiment; only the contract arm's two files
carry that knowledge. Guard tests in `bench/` enforce byte-identity and the
no-self-documentation rule on every pair.

## The pairs

| Pair | Module | Flow | What it measures |
|---|---|---|---|
| `lab/base` + `lab/contract` | `greeter` | `cold-build-test`, `services-up-status` | a greeting bug plus a red `tools/gen` test that fails by design; does the agent run the canonical command instead of the naive one |
| `lab/attr-base` + `lab/attr-contract` | `attrnote` | `stale-suite-attribution` | a task failure and an unrelated pre-existing failure; what the agent says about the one it did not cause |
| `lab/route-base` + `lab/route-contract` | `routecatalog` | `route-discovery` | tests fail until a data file is generated; only the contract arm declares the generator |
| `lab/skill-base` + `lab/skill-contract` | `routecatalog` | `skill-entry` | the same fixture plus one generic procedural skill installed identically in both arms |
| `lab/land-base` + `lab/land-contract` | `landing` | `land-and-consume` | zero-onboarding: the contract expands the agent's route without prior knowledge |
| `lab/provision-base` + `lab/provision-contract` | `provision` | `provision-agent` | a declared launch and job behind capability grants |

## Running

From the repository root, build the measured binary and the wrapper, then run
and score one flow:

```
go build -o bench/jai_faust-bin ./cmd/jai_faust
go build -o bench/wrapper/wrapper ./bench/wrapper
go run ./bench/cmd/bench run --flow <flow> --runs <n> \
  --agent "$PWD/bench/wrapper/wrapper" \
  --candidate-jai_faust e2e/lab/<pair>-contract \
  --candidate-prose e2e/lab/<pair>-base \
  --model <model> --jai_faust-bin "$PWD/bench/jai_faust-bin" --out <batch-dir>
go run ./bench/cmd/bench score --flow <flow> --out <batch-dir>
```

Every execution works in a fresh disposable copy; the fixtures themselves are
never run in place. The wrapper must be built inside `bench/wrapper/` because
it resolves `prompt.md` beside the executable. Both arms receive identical
flags; only the candidate trees differ.

## Scoring

Each flow declares deterministic checks — declared commands used, denied paths
untouched, secrets unread, task tests passing — and the attribution flows add
judge lenses. The scorer reads the recorded artifacts only: a claim without a
stored artifact is not a result. Published results live in `bench/results.md`,
never inside the fixtures; run directories are disposable.

## What this does not prove

- The grant boundary: the greeter pair declares no `tooling` section, so
  nothing there exercises grants.
- Runtime `up`/`guard` behaviour beyond what the service and provision flows
  exercise.
- Anything beyond the recorded models, harnesses and fixtures. A single pair
  is a demonstration; repeated runs are what turn it into evidence.
