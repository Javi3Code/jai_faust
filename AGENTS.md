# faust

faust is a Go CLI that gives a repository a machine-checkable agent contract:
`docs/ai/SPEC.md` is the contract; read it before changing behavior.

## Build and test

```
go build ./...
go vet ./...
go test ./... -count=1
```

## Agentic e2e and benchmark runs

Every agentic e2e/benchmark run in this project uses the local model
`omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (Qwen4, served by OMLX on
loopback, no API key, zero cost). Reasons: a result without its model and
harness is not a result (SPEC 12.4), and a local model lets the sample size
grow at no cost. The agent-side reviewer models of receipt-driven development
are a different thing and are not what this note governs.

Every measurement run also needs `--faust-bin` pointing at the `faust`
binary built from this tree: the agent runs inside a disposable copy with
no `faust` on its `PATH`, so without the flag the faust arm's contract
names a supervisor the agent cannot reach. The flag makes the binary
available under that exact name on the agent's `PATH`, identically for
both arms, and the run records the resolved path (SPEC 12.4). Build the
binary first, then:

```
go build -o bench/faust-bin ./cmd/faust
go build -o bench/wrapper/wrapper ./bench/wrapper
go run ./bench/cmd/bench run --flow cold-build-test --runs 6 \
  --agent "$PWD/bench/wrapper/wrapper" \
  --candidate-faust e2e/lab/contract --candidate-prose e2e/lab/base \
  --model omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp --faust-bin "$PWD/bench/faust-bin" --out bench/runs
go run ./bench/cmd/bench score --flow cold-build-test --out bench/runs
```

- The wrapper must be built inside `bench/wrapper/` because it resolves
  `prompt.md` beside the executable.
- `--faust-bin` must be a binary built from this tree (the measured tool
  version); the run records which path it used.
- Artifact trees land under the gitignored `bench/runs/` and are disposable.
- The committed evidence is `bench/results.md`.
- The arms differ only in `faust.yml` and `AGENTS.md`; both arms get identical
  flags.

## Do not

- Do not change the model for a run without recording it.
- Do not commit `bench/runs/`.
- Do not present a result without its model and harness.
- Do not run an agentic flow against a candidate that is not a disposable copy.

The measured table lives in `bench/results.md`; see bench/README.md for the
harness details.

<!-- faust:begin -->
## faust

Commands:
- build: `go build ./...`
- test: `go test ./... -count=1`

Attribution:
- baseline: `faust baseline` records what each declared check returned at this tree.
- delta: `faust delta` names the declared checks that newly fail against that record.
- check: `faust check` measures the declared checks and attributes them against that record in one invocation.

Denied paths:
- `odd/**`
- `.agents/**`
- `.git/**`

Degraded mode: the committed `faust.yml` at the repository root is the contract to read directly when `faust` is unavailable or reports `unknown_field`; machine grants are not in it. `faust show --task "<task>"` with a task matching no route renders the whole contract.
<!-- faust:end -->
