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
| Lockfile | `faust.lock` (committed, per repo) |
| Machine grants | `~/.config/faust/grants.yml` |
| Machine index | `~/.local/state/faust/index.json` |

`ws` is an alias of the command for muscle memory, never of the files: the
manifest is `faust.yml` and the lockfile is `faust.lock`.

## Status

**v1-v4 complete — contract, runtime, expander, grant boundary — plus the
improvement batches that followed. No release yet.** The Go module ships the
full command surface:

| Stage | Surface |
| --- | --- |
| v1 contract | `validate`, `schema`, `ls`, `show`, `init`, `add`, `edit`, `rm`, `scan` |
| v2 runtime | `up`, `down`, `status`, `guard` — incl. the `--hook git\|ci` script generator and the `--stage pre-tool` lexical gate that judges both `boundaries` sides for one command line (a deterministic allow/deny verdict, never a sandbox; every violation carries a stable rule id and a failure-as-instruction reason) |
| v3 expander | `suite plan\|apply\|check\|lock` |
| v4 grant boundary | `grant`, `mcp` — `mcp --serve` declares the MCP Skills extension (`io.modelcontextprotocol/skills`) and, when at least one skill is granted, serves granted skills via `skills/list`/`skills/get` (frontmatter name/description, digest-verified content) and registers a `skill://` resource per granted skill |
| failure attribution | `baseline`, `check`, `delta` (below) |
| agent toolbox | `receipt verify`, `diff check`, `plan`, `show --task`, `show --agents-md --mode pointer`, `init --agents-md --mode pointer`, `detect` |

The toolbox, briefly: `receipt verify` validates a committed work-unit receipt
(`faust-receipt.json`) against the manifest, executing nothing it records;
`diff check` judges the working-tree diff against `deny_paths`, `deny_classes`,
`protected_paths` and lifecycle script keys read statically — never executed;
`plan` is the resolved environment an agent lands on (capabilities with their
grant status, commands, checks, boundaries, context routes, tooling, plus the
additive `orientation` object — the self-orientation prompt, the exit-code
vocabulary, the limiting invariants and an envelope fingerprint binding the
machine facts to the manifest and grants state they were computed from — one
`faust/v1` document that loads, executes and writes nothing; the first shipped
slice of `docs/ai/AGENT-ENV.md` H2); `show --task` returns only the contract
sections a task needs, never silently truncated, with an additive compact
`digest` member (routed sections, declared commands, declared boundaries and
capability/grant status in a few hundred tokens); `plan --task` embeds that
same slice under the additive `data.task_slice` key for a one-call landing —
same route selection, budget, truncation and `route: none` fallback, and the
flagless `plan --json` stays byte-identical; `show --agents-md --mode
pointer` names the contract and the commands that expand it, the compact
digest included, instead of inlining a copy that can rot, and `init
--agents-md --mode pointer` installs that same block byte-identically into
`AGENTS.md` (compiled stays the default and byte-identical to before);
`detect` is the draft-only read verb — `faust detect --json [path]` prints an
inferred `boundaries` candidate list with the evidence that produced each row,
every row marked `provenance: "inferred"`, and it never writes, grants or
locks anything: no code path from it reaches manifest edit/save, `faust.lock`
or `grants.yml`, so extracted knowledge never becomes authoritative policy
(SPEC §11).

Grants carry expiry and provenance (`expires_at`, `granted_by`) and a
proposal/disposition split: an agent may propose (`grant --propose`, listed by
`grant --pending`), only the human disposes (`grant --allow [--expires-in
<dur>] [--from-proposal]`); an expired grant is refused at every consumption
point with exit 5 `grant_expired` — a static check, never a daemon.
`guard --suite [path]` runs a repo's own committed guard policy suite
(`faust-guard-suite.json`, schema in SPEC §3.7 — plus the red-team corpus in
`testdata/guard-redteam.json`) in CI, so a rule change that frees an incident
case or denies a benign command fails loudly instead of silently. The S11 batch
adds the `setup:`/`verification:` manifest sections, `init --pack <lang>`,
`registry_signature:` integrity verification and the `check_input` output-
liveness gate.

The field-by-field contract for every command, flag and exit code lives in
[docs/ai/SPEC.md](docs/ai/SPEC.md) §4; the contract served by the binary itself
is `faust schema --json` — the command tree, the exit- and error-code registries
and the JSON Schema of `faust.yml`, without reading any document.

## Build and test

```
go build ./...
go vet ./...
go test ./... -count=1
```

Exactly the commands this repo's `AGENTS.md` names; the root `faust.yml`
declares them too (below).

## Is this failure mine?

Three commands answer it over the checks `faust.yml` **already** declares
(`verification.checks[]` and `commands.*`, with their `cwd`, `env` and timeouts).
Nothing new is authored for them, and nothing new has to be kept up to date.
Their full contracts, flags and exit codes are in SPEC §4.3; nothing below
replaces that.

- **`faust check`** — the one to reach for, and the one to run first: it
  measures the declared checks now **and** attributes them against the recorded
  base in a single invocation. With no base for this tree it registers one,
  exits 3 and tells you to repeat it. It exits 0 only when every declared check
  was measured now, passed, and was compared against a real base; a failing
  check comes back named (`newly_failing` on the one that moved), exit 4.
- **`faust baseline`** — records what each declared check returns at this tree
  (exit code and a digest of its output) under the identity of that tree. It
  exits 0 when a record exists for that identity and every declared check in it
  was measured — passed or failed, now or replayed — and it says which: its
  contract is "there is a base", not "everything passes". A check that could
  not run is a hole, not a base: exit 4.
- **`faust delta`** — names, per declared check, what changed against that
  record: `newly_failing`, `still_failing_same_output`,
  `still_failing_changed_output`, `still_failing_output_truncated`, `fixed`,
  `unstable`, or `not_measured` for anything that did not run. With no baseline
  recorded for the current identity it registers one and exits 3 naming the
  command to repeat. `--only <substr>` narrows it; `--remeasure` runs the
  checks again instead of replaying the record; `--ref <rev>` records against a
  concrete commit.

The record lives in the state dir (`baseline/<repo-key>.json`, at most eight
entries), never in the repository; deleting it loses attribution history and
nothing else.

Identity, stated honestly: where git resolves a commit, the identity is that
four-tuple — commit, tree, uncommitted diff, dirty — and nothing else moves.
Where no commit resolves — no git binary, no repository, or a repository with
no commit — the same three commands measure under a **content identity**
instead: `kind: "content"`, an empty `sha`, and a `sha256:` digest over the
repository's files, deterministic across clones and machines, never pretending
to be a commit and never claiming a clean/dirty comparison against a base that
does not exist. It is computed by reading, never by writing: no `git init`, no
index, nothing in the worktree. `.git` and the state dir never enter the
digest, and ignored paths follow a documented `.gitignore` subset — the full
declaration lives in SPEC §4.3 and the served limits. `delta` and `check`
attribute against the recorded content identity of the same repo key: register
one (exit 3) when absent, a replay is not a green — exactly as in git mode.
`incomparable` remains reachable when no identity can be computed at all: an
explicit `--ref` that does not resolve, or a content walk that fails.

An entry that serves as a base is never overwritten: measuring one tree twice
keeps both observations beside each other, and when they disagree the verdict
is `unstable` — a fact about the measurement rather than a cause, because no
edit happened between them. Every row says how many observations it stands
for.

Two limits, stated rather than hidden:

- **A grant is required before anything executes.** The declared check set is a
  capability of its own (`checks/declared`), fingerprinted over the resolved
  commands, `cwd`, `env` and timeouts — a cloned `faust.yml` cannot run
  arbitrary shell on the strength of having been cloned. Without a matching
  grant all three commands exit 5 and nothing runs; the message names the
  narrow command that fixes it, `faust grant --allow checks/declared` — never
  `faust grant --all`, which grants every capability the repository resolves,
  MCP servers included. One byte changed in one declared check is a different
  fingerprint: exit 5 again until a human grants again. The refusal carries no
  runnable grant — it asks a human and names the capability — and measuring the
  checks never requires granting a service or an MCP server too.
- **A check that was never measured is never green.** `faust check` and
  `faust delta` exit 0 only when every declared check was measured *and*
  passed; a timeout, a spawn failure, a `cwd` outside the repository or a check
  `--only` left out is `not_measured` — exit 4, never 0 — and `newly_failing`
  is only reachable when the base run actually passed. Output beyond the cap
  (`max_output_bytes`, 4 MiB per stream by default) is reported in `warnings`,
  and a truncated run is never "the same output".

The committed A/B contract experiment lives under `e2e/` (see
[`e2e/README.md`](e2e/README.md)); the end-to-end smoke over it is in
[`e2e/smoke/`](e2e/smoke/).

Local agent scaffolding — `.agents/` (skills) and `odd/` (task tracking) — is
gitignored on purpose: it is harness state, not project content.

This repo declares its own contract: the root [`faust.yml`](faust.yml) is
committed and `faust validate`, `faust show` and `faust plan` accept it (a test
pins that). It declares the build/vet/test commands `AGENTS.md` names, the same
checks for `faust check`, boundary denies for the untracked scaffolding above
and `.git/`, and the committed contract documents — and no capability that
auto-enables anything: validating or showing it needs no grant.

## Measured evidence

[`bench/results.md`](bench/results.md) is the committed record of the agentic
A/B flows (SPEC §12): a real agent on a repo with the contract or on prose,
identical model, harness and flags except `faust.yml` and `AGENTS.md`, local
model at zero cost, n recorded per batch. The artifact trees are disposable;
the tables are the evidence.

Four flows were re-measured at n=12 after the scorer was frozen at `1379556`.
The honest reading of the larger batches:

| Flow (batch) | faust vs prose tokens | pairs contributing | what the larger n says |
| --- | --- | --- | --- |
| cold-build-test (`bench/runs-cold-n12`) | 4860 vs 4680 | 5/12 | the declared build/test sweep replicates (12/12 against 0/12) and the wall-clock win holds (-35%: 6941 vs 10685 ms), but the n=6 token advantage did not replicate |
| services-up-status (`bench/runs-services-up-status-n12b`) | 4853 vs 2236 | 0/12 | the declared service start replicates — 12/12, and this batch measures the supervisor itself cleanly for the first time — at about 2.2x the tokens |
| route-discovery (`bench/runs-route-discovery-n12`) | 12042 vs 3932 | 1/12 | both arms solve the task (12/12): the contract changes *which route is used* (declared-command use 12/12 against 0/12), not whether the task can be done — at about 3.1x the tokens |
| land-and-consume (`bench/runs-land-n12`) | 5305 vs 2020 | 0/12 | zero-onboarding still separates the arms (contract expansion 7/12 against 0/12), but the contract arm's own compliance is not uniform — behaviour, not cost |

The pattern across the four: the contract buys the declared behaviour — the
build, the test, the declared start, the route — and does not buy token
economics at the larger n. The full record, including flow #3's negative
attribution result and the judge leg for flows #4 and #5, is in
`bench/results.md`; nothing here generalizes beyond the runs named (SPEC
§12.4).

## Read this

- [docs/ai/SPEC.md](docs/ai/SPEC.md) — the technical contract: data model, CLI
  surface, exit codes, trust model, architecture, stages, risks.
- [bench/results.md](bench/results.md) — the committed measurement record of
  the agentic flows, per SPEC §12.
- [docs/ai/MIGRATION.md](docs/ai/MIGRATION.md) — the old-to-new mapping, function
  by function, with what is kept and what is deliberately abandoned.
- `.agents/skills/faust/SKILL.md` — local operating rules for anyone, human or
  model, changing this codebase. Not committed; it lives with the workspace.
- [docs/promo/](docs/promo/) — the promo video (v4: a 54 s main cut, plus a
  15 s short and a 30 s vertical cut) and its run records; the canonical run
  lives in the workspace design layer, this is the in-repo copy.

## History

`faust` replaces a predecessor: a set of shell functions sourced into zsh that
launched the author's IDE on a workspace directory and backgrounded helper
processes. Those scripts are archived in the old personal dotfiles repository,
not here; `docs/ai/MIGRATION.md` records the mapping function by function.

## License

MIT. See [LICENSE.txt](LICENSE.txt).