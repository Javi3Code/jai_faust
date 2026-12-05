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
generator), v3 (`suite plan|apply|check|lock`), v4 (`grant`, `mcp`). The S11
batch adds the `setup:`/`verification:` manifest sections, `init --pack <lang>`,
`registry_signature:` integrity verification, and the `check_input`
output-liveness gate. No release yet.

The committed A/B contract experiment lives under `e2e/` (see
[`e2e/README.md`](e2e/README.md)); the end-to-end smoke over it is in
[`e2e/smoke/`](e2e/smoke/).

Local agent scaffolding — `.agents/` (skills) and `odd/` (task tracking) — is
gitignored on purpose: it is harness state, not project content.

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
