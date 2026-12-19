# jai_faust

**the pact between a repo and your agent**

A repository, when cloned, is untrusted input: it may *declare* that it needs
an MCP server, a skill, a service, a boundary — and it may never cause any of
those to become active. `jai_faust` is a single static Go binary that makes that
declaration a committed, reviewable artifact (`jai_faust.yml`) and makes
activation a separate, explicit, machine-owned decision: the repo requests,
the machine grants. One manifest answers, for both a human and an agent, what
a repository is, what it needs, and what is off limits.

## Build and test

```
go build ./...
go vet ./...
go test ./... -count=1
```

## Command surface

```
contract      validate  schema  ls  show  init  add  edit  rm  scan
runtime       up  down  status  guard
expander      suite plan | apply | check | lock
grants        grant  mcp
attribution   baseline  check  delta
toolbox       receipt verify  diff check  plan  detect
```

`jai_faust schema --json` serves the full contract — the command tree, the exit-
and error-code registries and the JSON Schema of `jai_faust.yml` — without
reading any document. Nothing `detect` reads becomes policy without a human
declaring it in the committed `jai_faust.yml`; grants carry expiry and
provenance, and an agent may propose (`grant --propose`) while only the
human disposes (`grant --allow`).

## Is this failure mine?

Three commands attribute a failure against the checks `jai_faust.yml` **already**
declares (`verification.checks[]` and `commands.*`, with their `cwd`, `env`
and timeouts). Nothing new is authored for them:

- **`jai_faust check`** — the one to reach for: it measures the declared checks
  now **and** attributes them against the recorded base in a single
  invocation. With no base for this tree it registers one, exits 3 and tells
  you to repeat it. Exit 0 only when every declared check was measured now,
  passed, and was compared against a real base; a failing check comes back
  named (`newly_failing`), exit 4.
- **`jai_faust baseline`** — records what each declared check returns at this
  tree (exit code and a digest of its output). Its contract is "there is a
  base", not "everything passes".
- **`jai_faust delta`** — names, per declared check, what changed against that
  record: `newly_failing`, `fixed`, `unstable`, `not_measured`.

Two limits, stated rather than hidden:

- **A grant is required before anything executes.** The declared check set is
  a capability of its own, fingerprinted over the resolved commands: a cloned
  `jai_faust.yml` cannot run arbitrary shell on the strength of having been
  cloned. Without a matching grant all three commands exit 5 and nothing
  runs; the fix is the narrow `jai_faust grant --allow checks/declared`.
- **A check that was never measured is never green.** A timeout, a spawn
  failure or a check `--only` left out is `not_measured` — exit 4, never 0.

The record lives in the state dir, never in the repository.

## Measured evidence

[`bench/results.md`](bench/results.md) is the committed record of the
agentic A/B flows: a real agent on a repo with the contract or on prose,
identical model, harness and flags except `jai_faust.yml` and `AGENTS.md`.

## License

MIT + NO CLAUDE License (MITNC-1.0). See [LICENSE.md](LICENSE.md).