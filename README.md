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

**v1-v4 complete: contract, runtime, expander, grant boundary — plus the S11
improvement batch.** The Go module ships the full command surface: v1
(`validate`, `ls`, `show`, `init`, `add`, `edit`, `rm`, `scan`, `schema`),
v2 (`up`, `down`, `status`, `guard` incl. the `--hook git|ci` script
generator and the `--stage pre-tool` lexical pre-execution gate that judges
both `boundaries` sides for one command line and serves a deterministic
allow/deny verdict — never a sandbox, never a process wrapper; every
violation carries a stable rule id and a failure-as-instruction reason, and
`boundaries` entries accept an optional `why:` rendered by `show`), v3 (`suite plan|apply|check|lock`), v4 (`grant`, `mcp`), and
failure attribution (`baseline`, `check`, `delta`). The agent-toolbox batch adds
`receipt verify` (read-only validation of a committed work-unit receipt,
`faust-receipt.json`: strict contract plus a proof cross-check against
`faust.yml`, never executing anything recorded in it) and `diff check` (the
working-tree diff — tracked modifications plus untracked paths — judged against
`deny_paths`, the declarative `deny_classes` boundary classes (git hooks, CI
workflows, lifecycle scripts, shell startup, agent config),
`protected_paths`, and lifecycle script keys read statically from changed
`package.json`/`deno.json`, never executed). The same batch adds
`show --task <s>`: the `context.tasks` routes map a task string to the
contract sections it needs, rendered as a compact slice measured against a
token budget (over-budget slices are truncated and say so, never silently; a
task matching no route falls back to the full render, marked `route: none`).
The same batch adds the declarative `tools` allowlist and `handoff`
obligations to the contract — rendered by `show` and the AGENTS.md block,
never executed — and `show --agents-md --mode pointer`, which names the
contract and the commands that expand it instead of inlining a copy that can
rot. Grants now carry expiry and provenance (`expires_at`, `granted_by`) and a
proposal/disposition split: an agent may propose a grant (`grant --propose`,
listed by `grant --pending`), only the human disposes of it (`grant --allow
[--expires-in <dur>] [--from-proposal]`); an expired grant is refused at
every consumption point with exit 5 `grant_expired` — a static check, never a
daemon — and nothing auto-renews it.
The same batch adds `guard --suite [path]`: a repo commits its own guard policy
suite (`faust-guard-suite.json`, `faust/guard-suite/v1` — expected decisions
plus the red-team corpus faust itself keeps in `testdata/guard-redteam.json`,
schema in SPEC 3.7) and runs it in CI, so a rule change that frees an incident
case or denies a benign command fails loudly instead of silently.
The S11 batch adds the
`setup:`/`verification:` manifest sections, `init --pack <lang>`,
`registry_signature:` integrity verification, and the `check_input`
output-liveness gate. The agent-env batch adds `plan`: the resolved
environment plan an agent consumes on landing — declared capabilities with
their grant status and a one-line `summary` of what each one is (a granted one
also carries the one-line `how` that exercises
it; an ungranted or expired one states the owner-only grant path in `next`,
never a runnable grant), commands, checks, boundaries, context routes, the
manifest's declared `context.docs`/`context.links` and its `version`, and
tooling — one `faust/v1` document, a pure read that loads nothing, executes
nothing, writes nothing and makes no network call (the first shipped slice of
`docs/ai/AGENT-ENV.md` H2). No release yet.

## Is this failure mine?

Three commands answer it over the checks `faust.yml` **already** declares
(`verification.checks[]` and `commands.*`, with their `cwd`, `env` and
timeouts). Nothing new is authored for them, and nothing new has to be kept up
to date:

- **`faust check`** is the one to reach for, and the one to run first: it
  measures the declared checks now **and** attributes them against the recorded
  base in a single invocation. With no base for this tree it registers one,
  exits 3 and tells you to repeat it. It exits 0 only when every declared check
  was measured now, passed, and compared against a real base; a failing check
  comes back named (`newly_failing` on the one that moved, `passed` on the ones
  that did not) with exit 4. Its `--json` says which of the three things
  happened in `data.base`: `recorded-now`, `replayed` or `compared-against`.
- **`faust baseline`** records what each declared check returns at this tree —
  its exit code and a digest of its output — keyed by the identity
  `(commit, tree, uncommitted diff, dirty)`, or by a content identity where no
  commit resolves (below). It exits 0 when a record exists for
  that identity and every declared check in it was measured — passed or failed —
  whether it was measured now or replayed from the record, and it says which: its
  contract is "there is a base", not "everything passes". A check that could not
  run is a hole, not a base, and exits 4.
- **`faust delta`** names, per declared check, what changed against that record:
  `newly_failing`, `still_failing_same_output`, `still_failing_changed_output`,
  `still_failing_output_truncated`, `fixed`, `unstable`, or `not_measured` for
  anything that
  did not run. With no baseline recorded for the current identity it registers
  one and exits 3 naming the command to repeat, so the short path stays one
  invocation. `--only <substr>` narrows it, and the declared checks it did not
  measure are reported `not_measured`, which is exit 4 — never 0. A repeat on an
  identity that is already recorded replays the record instead of measuring, so
  it exits 4 and says nothing was measured now; `--remeasure` runs the checks
  again. `--ref <rev>` records against a concrete commit, `--json` emits a
  single `faust/v1` document, and `--dry-run` prints every check it would run
  and runs none (it comes before the replay).

The record lives in the state dir (`baseline/<repo-key>.json`, at most eight
entries), never in the repository, and deleting it loses attribution history and
nothing else.

Identity, stated honestly: where git resolves a commit, the identity is that
four-tuple and nothing else moves. Where no commit resolves — no git binary, no
repository, or a repository with no commit — the same three commands measure
under a **content identity** instead: `kind: "content"`, an empty `sha`, and a
`sha256:` digest over the repository's files, deterministic across clones and
machines, never pretending to be a commit and never claiming a clean/dirty
comparison against a base that does not exist. It is computed by reading, never
by writing: no `git init`, no index, nothing in the worktree. `.git` and the
state dir never enter the digest, and ignored paths follow a documented
`.gitignore` subset (root and nested `.gitignore` files; `*`, `?` and `**`
components; directory and root-anchored patterns; `!` negation with
last-match-wins; character classes and escapes matched literally) — the full
declaration lives in SPEC §4.3 and the served limits. `delta` and `check`
attribute against the recorded content identity of the same repo key: register
one (exit 3) when absent, a replay is not a green — exactly as in git mode.
`incomparable` remains reachable when no identity can be computed at all: an
explicit `--ref` that does not resolve, or a content walk that fails on an
unreadable file.

An entry that serves as a base is never overwritten: measuring one
tree twice keeps both observations beside each other, and when they disagree the
verdict is `unstable` — two samples of one identity, a fact about the measurement
rather than a cause, because no edit happened between them. Every row says how
many observations it stands for (`samples` in `--json`, the count in the text
when it is greater than one).

Two limits, stated rather than hidden:

- **A grant is required before anything executes.** The declared check set is a
  capability of its own (`checks/declared`), fingerprinted over the resolved
  commands, `cwd`, `env` and timeouts — so a cloned `faust.yml` cannot run
  arbitrary shell on the strength of having been cloned. Without a matching
  grant all three commands exit 5 and nothing runs; the message names the
  capability (`checks/declared`) and the narrow command that fixes it,
  `faust grant --allow checks/declared` — never `faust grant --all`, which
  grants every capability the repository resolves, MCP servers included; a
  refusal must not hand an obedient agent that door. The fingerprint travels
  only in `error.details.fingerprint`, and the JSON `next[]` carries no runnable
  grant at all: it asks a human and names the capability. One byte changed in
  one declared check is
  a different fingerprint: exit 5 again until a human grants again. That one
  capability is all the gate asks for: measuring the checks never requires
  granting a service or an MCP server the repository also declares. `faust show`
  says the same fact before it hurts: one line, naming the narrow granting
  command,
  whenever the manifest declares checks this machine has not granted — and
  nothing at all once it has.
- **A check that was never measured is never green.** `faust check` and
  `faust delta` exit 0 only
  when every declared check was measured *and* passed; a timeout, a spawn
  failure, a `cwd` outside the repository, a check that simply did not run or one
  `--only` left out is `not_measured`, which is exit 4 — and `newly_failing` is
  only reachable when the base run actually passed. A green base plus a red head
  is an attribution; a red base is not this session's failure. Output beyond the
  cap (`max_output_bytes`, 4 MiB per stream by default) is reported in
  `warnings`, and a truncated run is `still_failing_output_truncated`, never
  "the same output". The exit-4 summary separates the checks that failed from
  the ones that were never measured, naming both counts, and `retryable` follows
  the same reading: false on a measured failure, true on the "I registered the
  base, run me again" exit 3.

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

## Read this

- [docs/ai/SPEC.md](docs/ai/SPEC.md) — the technical contract: data model, CLI
  surface, exit codes, trust model, architecture, stages, risks.
- [docs/ai/MIGRATION.md](docs/ai/MIGRATION.md) — the old-to-new mapping, function
  by function, with what is kept and what is deliberately abandoned.
- `.agents/skills/faust/SKILL.md` — local operating rules for anyone, human or
  model, changing this codebase. Not committed; it lives with the workspace.

## History

`faust` replaces a predecessor: a set of shell functions sourced into zsh that
launched the author's IDE on a workspace directory and backgrounded helper
processes. Those scripts are archived in the old personal dotfiles repository,
not here; `docs/ai/MIGRATION.md` records the mapping function by function.

## License

MIT. See [LICENSE.txt](LICENSE.txt).
