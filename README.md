# faust

**the pact between a repo and your agent**

`faust` is a single static Go binary that reads a committed `ws.yml` from a
repository and answers, for both a human and an agent, what that repository is:
how to build and test it, which services it needs, which paths and commands are
off limits, and which capabilities it wants. Capabilities are requested by the
repository and granted by the machine. The repository never grants itself
anything.

## Status

**Pre-v1: contract only.** This repository currently contains the specification
and the migration record under `docs/ai/`. The Go implementation starts at v1
(`validate`, `ls`, `show`, `init`, `add`, `edit`, `rm`, `scan`) and continues
through v2 (runtime), v3 (expander) and v4 (grant boundary). No binary, no
module, no release yet. Nothing here is installable.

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

The predecessor was a set of bash functions sourced into zsh that launched a
human's IDE; those scripts are Linux/zsh-only, unmaintained, and live archived
in the old dotfiles repository, not here. Three of them could delete files or
configuration, which is why nothing was ported wholesale.

## License

MIT. See [LICENSE.txt](LICENSE.txt).
