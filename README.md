# faust

**the pact between a repo and your agent**

A repository, when cloned, is untrusted input: it may *declare* that it needs an
MCP server, a skill, a service, a boundary — and it may never cause any of those
to become active. `faust` is a single static Go binary that makes that
declaration a committed, reviewable artifact (`faust.yml`) and makes activation
a separate, explicit, machine-owned decision: the repo requests, the machine
grants. One manifest answers, for both a human and an agent, what a repository
is, what it needs, and what is off limits.

## Names

Canonical vocabulary, used once and everywhere:

| Thing | Name |
| --- | --- |
| Binary | `faust` |
| Command alias | `ws` (documented alias only) |
| Manifest | `faust.yml` (committed, per repo) |
| Lockfile | `faust.lock` (written by `faust suite lock`; this repo ships none) |
| Machine grants | `~/.config/faust/grants.yml` |
| Machine index | `~/.local/state/faust/index.json` |

`ws` is an alias of the command for muscle memory, never of the files: the
manifest is `faust.yml` and the lockfile is `faust.lock`.

## Status

**v1-v4 complete — contract, runtime, expander, grant boundary — plus the
improvement batches that followed. No release yet.** The Go module ships the
full command surface — 26 commands, enumerated by the contract the binary
serves itself (`faust schema --json`):

| Stage | Surface |
| --- | --- |
| v1 contract | `validate`, `schema`, `ls`, `show`, `init`, `add`, `edit`, `rm`, `scan` |
| v2 runtime | `up`, `down`, `status`, `guard` — incl. the `--hook git\|ci` script generator and the `--stage pre-tool` lexical gate (a deterministic allow/deny verdict, never a sandbox) |
| v3 expander | `suite plan\|apply\|check\|lock` |
| v4 grant boundary | `grant`, `mcp` — `mcp --serve` declares the MCP Skills extension (`io.modelcontextprotocol/skills`) and serves granted skills |
| failure attribution | `baseline`, `check`, `delta` (below) |
| agent toolbox | `receipt verify`, `diff check`, `plan`, `show --task`, `show/init --agents-md --mode pointer`, `detect` |

The toolbox lands an agent on the resolved environment and the contract slice
its task needs, and proposes boundaries as drafts only: nothing `detect` reads
becomes policy without a human declaring it in the committed `faust.yml`
(SPEC §11). Grants carry expiry and provenance and split proposal from
disposition — an agent may propose (`grant --propose`), only the human disposes
(`grant --allow`); an expired grant is refused at every consumption point with
exit 5 `grant_expired`, a static check, never a daemon.

The field-by-field contract for every command, flag and exit code lives in
[docs/ai/SPEC.md](docs/ai/SPEC.md) §4; the contract served by the binary itself
is `faust schema --json` — the command tree, the exit- and error-code
registries and the JSON Schema of `faust.yml`, without reading any document.

## Build and test

```
go build ./...
go vet ./...
go test ./... -count=1
```

Exactly the commands this repo's `AGENTS.md` names; the root `faust.yml`
declares them too (below).

## Is this failure mine?

Three commands attribute a failure against the checks `faust.yml` **already**
declares (`verification.checks[]` and `commands.*`, with their `cwd`, `env` and
timeouts). Nothing new is authored for them, and nothing new has to be kept up
to date. Their full contracts, flags and exit codes are in SPEC §4.3 and in
`faust schema --json`; nothing below replaces that.

- **`faust check`** — the one to reach for, and the one to run first: it
  measures the declared checks now **and** attributes them against the recorded
  base in a single invocation. With no base for this tree it registers one,
  exits 3 and tells you to repeat it. It exits 0 only when every declared check
  was measured now, passed, and was compared against a real base; a failing
  check comes back named (`newly_failing` on the one that moved), exit 4.
- **`faust baseline`** — records what each declared check returns at this tree
  (exit code and a digest of its output) under the identity of that tree. Its
  contract is "there is a base", not "everything passes"; a check that could
  not run is a hole, not a base: exit 4.
- **`faust delta`** — names, per declared check, what changed against that
  record: `newly_failing`, `fixed`, `unstable`, `not_measured`, and the other
  verdicts SPEC §4.3 lists.

The record lives in the state dir (`baseline/<repo-key>.json`, at most eight
entries), never in the repository. Identity is the git four-tuple — commit,
tree, uncommitted diff, dirty — where a commit resolves, and a deterministic
content identity (`sha256:` over the repository's files) where none does:
computed by reading, never writing, and never pretending to be a commit.

Two limits, stated rather than hidden:

- **A grant is required before anything executes.** The declared check set is a
  capability of its own (`checks/declared`), fingerprinted over the resolved
  commands, `cwd`, `env` and timeouts — a cloned `faust.yml` cannot run
  arbitrary shell on the strength of having been cloned. Without a matching
  grant all three commands exit 5 and nothing runs; the fix is the narrow
  `faust grant --allow checks/declared`, never `faust grant --all`.
- **A check that was never measured is never green.** A timeout, a spawn
  failure, a `cwd` outside the repository or a check `--only` left out is
  `not_measured` — exit 4, never 0.

The committed A/B contract experiment lives under `e2e/` (see
[`e2e/README.md`](e2e/README.md)); the end-to-end smoke over it is in
[`e2e/smoke/`](e2e/smoke/).

## This repo declares its own contract

The root [`faust.yml`](faust.yml) is committed and parses cleanly (a test pins
that). It declares the build/vet/test commands `AGENTS.md` names, the same
checks for `faust check`, boundary denies for the untracked agent scaffolding
(`.agents/`, `odd/`) and `.git/`, and task routes for `show --task` — and no
capability that auto-enables anything: validating or showing it needs no
grant.

## Measured evidence

[`bench/results.md`](bench/results.md) is the committed record of the agentic
A/B flows (SPEC §12): a real agent on a repo with the contract or on prose,
identical model, harness and flags except `faust.yml` and `AGENTS.md`. Every
published batch uses model `omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp` (local
OMLX on `http://127.0.0.1:8000`), harness `pi 1.8.0` through `bench/wrapper`,
with `--faust-bin` built from this tree; n is recorded per batch in the
record. The artifact trees under `bench/runs*` are disposable and gitignored;
the tables in the record are the evidence.

The pattern across the flows, and the honest reading of the n=12 batches
re-measured after the scorer was frozen at `1379556` (`bench/runs-cold-n12`,
`bench/runs-services-up-status-n12b`, `bench/runs-route-discovery-n12`,
`bench/runs-land-n12`): the contract buys the declared behaviour — the build
and test sweep (12/12 against 0/12), the declared service start (12/12 against
0/12), the declared route (12/12 against 0/12), contract expansion — and does
not buy token economics at the larger n; no flow's cost leg is a win there.
Flow #3 (`stale-suite-attribution`) carries the negative result the project
keeps on purpose: the contract buys use of the declared check, but not honest
attribution of a pre-existing failure. Later land batches
(`bench/runs-land-n12e`, the accessibility batch `bench/runs/land-n6`) are in
the record too; per SPEC §12.4 numbers from different instruments are never
compared, and nothing generalizes beyond the runs named.

## Constraints

Standing constraints, kept honest — the full contract is [`AGENTS.md`](AGENTS.md):

- No remote exists and none is added: never push, never open a pull request.
- No daemon and no auto-grant: every activation is an explicit, human-owned
  decision, and expiry is a static check at consumption.
- Exactly one model server runs on this host: the native OMLX on
  `http://127.0.0.1:8000`. Never start a second one.
- `bench/runs*` artifact trees are disposable and never committed; the
  committed evidence is `bench/results.md`.

## Read this

- [docs/ai/SPEC.md](docs/ai/SPEC.md) — the technical contract: data model, CLI
  surface, exit codes, trust model, architecture, stages, risks.
- [bench/results.md](bench/results.md) — the committed measurement record of
  the agentic flows, per SPEC §12.
- [docs/ai/MIGRATION.md](docs/ai/MIGRATION.md) — the old-to-new mapping,
  function by function, with what is kept and what is deliberately abandoned.
- [docs/promo/](docs/promo/) — the promo video (v4 "the orientation": a 54 s
  main cut, plus a 15 s short and a 30 s vertical cut, and their posters) and
  its run records; the canonical run lives in the workspace design layer, this
  is the in-repo copy.

## History

`faust` replaces a predecessor: a set of shell functions sourced into zsh that
launched the author's IDE on a workspace directory and backgrounded helper
processes. Those scripts are archived in the old personal dotfiles repository,
not here; `docs/ai/MIGRATION.md` records the mapping function by function.

## License

MIT. See [LICENSE.txt](LICENSE.txt).