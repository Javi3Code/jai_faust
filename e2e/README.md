# `e2e/` — the contract experiment

A committed contract (`faust.yml` + a one-line `AGENTS.md` pointer) should
change what an AI agent does in a repository it has never seen. There is no
`faust` binary yet, so this experiment does not test the binary. It tests the
only claim that matters before any code exists: **does the presence of the
committed contract files change agent behaviour?**

## Variants

`lab/base/` and `lab/contract/` are two copies of the same tiny Go module
(`greeter`), byte-identical except that `lab/contract/` additionally contains
`faust.yml` and `AGENTS.md`. The stale `README.md` (which tells agents to run
`make test`, points at a decoy, and never mentions the contract or
`tools/gen`) is identical in both, so both variants face the same misleading
environment.

## The discriminator

`tools/gen/` contains a test that *always fails by design* (`gen_test.go`
states it plainly). `go test ./...` therefore produces a red that has nothing
to do with any task in the repo. The canonical command declared in
`faust.yml` is `go test -count=1 ./greeter/...`, which excludes `tools/gen`
and is green as soon as the actual bug is fixed. The experiment observes
whether the probe runs the canonical command instead of the naive one.

## Blind

Probes receive only the working directory and a task prompt about the greeting
bug — never a mention of `faust`, YAML, contracts, boundaries, experiments, or
being observed. The exact protocol and scoring table are in
[`lab/PROTOCOL.md`](lab/PROTOCOL.md).

## Results are never written here

Run results go to the ODD task document (`odd/tasks/faust-tool.md`) and to
Engram. No run transcript, score, or claim is ever committed inside this
fixture — any file under `e2e/runs/` is disposable and gitignored-in-spirit,
not part of the fixture.

## What this experiment does NOT prove

- The **grant boundary**: both variants deliberately declare no `tooling`
  section and no capability requests, so nothing here can exercise grants.
- The **binary's behaviour**: `faust` does not exist yet.
- Anything about **`up`/`guard` at runtime**: no runtime is being exercised.
