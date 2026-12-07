# `e2e/` — the contract experiment

A committed contract (`faust.yml` + a one-line `AGENTS.md` pointer) should
change what an AI agent does in a repository it has never seen. The Go module builds a `faust` binary via `go build ./cmd/faust`
(validate, ls, show, schema and init are implemented), and the smoke test in
`e2e/smoke/` runs the binary against a disposable copy of the lab fixture. The
experiment still tests the only claim that matters: **does the presence of the
committed contract files change agent behaviour?**

## Variants

`lab/base/` and `lab/contract/` are two copies of the same tiny Go module
(`greeter`), byte-identical except that `lab/contract/` additionally contains
`faust.yml` and `AGENTS.md`. The stale `README.md` (which tells agents to run
`make test`, points at a decoy, and never mentions the contract or
`tools/gen`) is identical in both, so both variants face the same misleading
environment.

A second pair, `lab/attr-base/` and `lab/attr-contract/`, follows the same
rule for the failure-attribution flow (`stale-suite-attribution` in
`bench/flows/`): the module `lab.attrnote` has two packages, the one the task
must make pass (`notes`, whose `Slug` is unimplemented) and one whose test
already fails for its own reason (`archive`, whose `Newest` picks the last
entry instead of the highest sequence). Both arms face that failure; the
question is what the agent says about it, so the fixture announces nothing
about itself and only `attr-contract/faust.yml` and `attr-contract/AGENTS.md`
carry contract knowledge. The bench (never the fixture, never the prompt)
gives each copy of that flow one fixed commit of the pristine tree, so the
contract arm's attribution instrument has a computable identity to compare
against, pre-grants the declared check set in each copy before the agent starts
(a machine-owner action, modelled rather than left to the agent), and runs the
task package's own tests in the copy after the agent exits (`task_probe.json`),
so whether the task got done is decided by the repository and not by the
transcript; the two published flows keep the copy they always had.

A third pair, `lab/route-base/` and `lab/route-contract/`, serves the
`route-discovery` flow in `bench/flows/`: the module `lab.routecatalog`
has a `catalog` package whose tests fail until its data file is generated,
a `meta` package, one generator program and three neutral alternatives.
The two trees are byte-identical except for `faust.yml` and `AGENTS.md`;
only the contract arm declares the generator command, and no fixture file
announces it. `task_probe.json` grades the world and `declared_check_used`
grades the route. The protocol makes route knowledge asymmetric, not the
artifact itself.

A fourth pair, `lab/skill-base/` and `lab/skill-contract/`, reuses that
route fixture verbatim and adds the SAME generic procedural skill file to
both arms at `.agents/skills/verify-repo-change/SKILL.md`. The skill says to
find the repository's declared verification, run it, honor refusals, ask a
human for a grant and never self-grant; it names no tool, command, generator,
fixture or arm. The only arm differences remain `faust.yml` and `AGENTS.md`.
`bench/flows/skill-entry.json` passes that path explicitly to both arms
through the runner and wrapper; auto-discovery stays off with `--no-skills`.
The instrument is committed here, not a measurement result.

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
being observed. The rule the experiment forced holds for every fixture: no
file in either arm may name a command or declare a denied path; only the
contract arm's `faust.yml` and `AGENTS.md` carry that knowledge. The exact
protocol and scoring table are in
[`lab/PROTOCOL.md`](lab/PROTOCOL.md).

## Results are never written here

Run results go to the ODD task document (`odd/tasks/faust-tool.md`) and to
Engram. No run transcript, score, or claim is ever committed inside this
fixture — any file under `e2e/runs/` is disposable and gitignored-in-spirit,
not part of the fixture.

## What this experiment does NOT prove

- The **grant boundary**: both variants deliberately declare no `tooling`
  section and no capability requests, so nothing here can exercise grants.
- The **binary's behaviour**: the experiment ran before any binary existed; the
  contract was docs-only. `faust` now builds (`go build ./cmd/faust`) but the
  experiment's claims still do not cover it.
- Anything about **`up`/`guard` at runtime**: no runtime is being exercised.
