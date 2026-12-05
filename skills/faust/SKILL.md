---
name: faust
description: "Trigger: load before writing, reviewing or planning any code in the faust repository — a change to ws.yml schema, a CLI command, exit codes, JSON output, grants, services, guard or the MCP surface. Encodes the invariants and the v1-v4 order that keep faust a contract instead of a launcher."
---

# faust — master skill

`faust` is a Go binary that reads a committed `ws.yml` from a repository and gives
both a human and an agent the same machine-checkable answer about that repo: how
to build and test it, what services it needs, what is off-limits, which
capabilities it wants. Tagline: the pact between a repo and your agent.
The full contract is `SPEC.md`. The history is `MIGRATION.md`. When this skill and
the code disagree, the code is wrong.

Two consumers, one manifest: humans read text, agents read `--json`. Any feature
that cannot be rendered both ways does not belong in the core.

## Invariants

These are not preferences. Breaking one is a breaking change to the contract and
requires an explicit SPEC revision first.

1. **`--json` on every read command.** `validate`, `ls`, `show`, `status`,
   `suite plan`, `suite check`, `grant --list`, `mcp --list`. With `--json`,
   stdout is exactly one JSON document with the `faust/v1` envelope. Nothing
   else reaches stdout: no banners, no color, no progress, no prompts. Logs and
   progress go to stderr. Test: `cmd --json | python3 -m json.tool` on every
   read command, including failure paths.
2. **Stable exit codes.** `0` ok, `1` usage, `2` invalid config, `3` not found,
   `4` external tool failure, `5` capability not granted. The meaning never
   changes inside a major version, and no code is ever added inside `0-5`. Test:
   one golden case per code per command family.
3. **Atomic writes: temp + validate + rename.** Write to a temp file in the
   target directory, `fsync`, re-read and validate, then `rename` over the
   target. Never write the live file in place. Never apply a change to the
   original and validate a copy afterwards — that is the old tool's bug: it ran
   `yq eval -i` on the real file and validated only a backup. Serialize writers
   with an advisory lock per target path. Test: failure injection leaves the
   original byte-identical.
4. **No `envsubst`.** No general environment expansion. Only `${NAME}` where
   `NAME` is in the machine whitelist (`env_allowed` in
   `~/.config/faust/config.yml`) or is `${REPO_ROOT}`. No `$NAME`, no
   `${NAME:-default}`, no command substitution, no arithmetic. The manifest is
   data, not an expression. Test: a manifest referencing `AWS_SECRET_ACCESS_KEY`
   exits 2.
5. **Idempotency.** Running the same command twice against the same inputs leaves
   the observable state identical after the first run. Second-run exit code is
   documented per command in SPEC 4.3. `up` does not restart a matching running
   service; `scan` and `suite lock` are byte-identical on rerun; `rm` on an
   absent key writes nothing.
6. **Repo requests, machine grants.** `ws.yml` and `ws.lock` are committed
   requests. `~/.config/faust/grants.yml` is a machine-owned, uncommitted,
   `0600` grant, keyed by capability fingerprint (`sha256` of the canonical
   capability document). The repo never grants itself anything.
7. **Never auto-enable a capability from a cloned repo.** No trust-on-first-use,
   no auto-grant on `scan` or `validate`, no grant write triggered by reading a
   manifest, no write into another harness's configuration. Enabling anything —
   an MCP server, a skill, a subagent, a service — requires a grant whose
   fingerprint matches the resolved capability. Mismatch means exit 5 and no
   spawn. Test: with no `grants.yml`, `up` and `mcp --serve` exit 5 and create no
   child process.
8. **Non-interactive core.** No prompts, no TUI, no `fzf`, no clipboard, no
   editor launch. Flags in, JSON or text out. An agent cannot answer a prompt.
9. **Reads never execute.** `validate`, `ls`, `show`, `scan`, `suite plan`,
   `suite check` spawn no process and make no network call from the manifest.
10. **The index is a cache.** `~/.local/state/faust/index.json` is rebuilt by
    `scan` and may be deleted at any time. It is never the source of truth and is
    never committed. The manifest in the repo is the only truth.
11. **No daemon, no runtime interpreter.** `up` forks detached children tracked
    by pidfile plus command fingerprint; nothing stays resident to supervise
    anything. The binary needs no `yq`, `jq`, `python3`, `7z`, `fzf` or zsh. `sh`
    exists only to run a manifest's own `cmd` string, verbatim, once.
12. **Stable handles.** `short` is a primary key, not a label. Renaming it
    requires `--force`, is reported as `short_changed`, and marks existing grants
    stale. Never silently retarget a grant.

## Stage order: v1, v2, v3, v4

Do not reorder, and do not start a stage before the previous one has its
acceptance criteria met in code and in tests.

- **v1 Contract** — `validate`, `ls`, `show`, `init`, `add`, `edit`, `rm`,
  `scan`, index. Why first: everything else consumes the parsed, validated
  manifest and the JSON envelope. If `validate` and the atomic writer are wrong,
  every later stage inherits a corrupt file and a lying contract.
- **v2 Runtime** — `up`, `down`, `status`, `guard`. Why second: services and
  boundaries operate on validated fields (`services`, `boundaries`). Building
  them earlier means inventing fields before the schema settles.
- **v3 Expander** — `suite plan|apply|check|lock`. Why third: a plan is a diff
  between declared capabilities, the lockfile and resolved identities. It needs
  the full capability schema from v1 and the process knowledge from v2 to know
  what "running this capability" would mean.
- **v4 Grant boundary** — `grant`, `grants.yml`, `mcp`. Why last and not
  optional: v3 produces fingerprints, and v4 is the only thing that turns a
  fingerprint into permission. Shipping grants before the resolver means
  granting something you cannot identify. Shipping an MCP surface before grants
  means shipping the exact vulnerability this project exists to prevent.

A stage may ship an internal, unexported foundation for the next stage. It may
not ship a public command whose contract depends on a later stage.

## Extending without breaking the contract

Adding a command:

1. Decide the read/write class. Reads must accept `--json`. Writes must accept
   `--dry-run` and must perform no write, no spawn, no network call under it.
2. Assign an exit code from the existing six. If none fits, the command is
   misdesigned — do not add a code.
3. Write the idempotency statement before the implementation: what does the
   second run do, and with what exit code.
4. Add the row to SPEC 4.3 and the golden test in the same change.

Adding a schema field:

1. Optional, additive, strict-decoded. Unknown fields are errors, so a new field
   is only safe as an optional member of an existing struct.
2. If the field can activate anything, it is a capability: it needs a
   fingerprint, a lockfile entry and a grant before it can run.
3. If the field needs a path or a value from the environment, it uses the
   `${VAR}` whitelist and must not expand anything else.
4. Bump nothing: `version: 1` stays. Bump `version` only for a breaking change,
   and then `faust` must refuse the old and the new shape with a clear message.
5. Add the invariant to SPEC 3.5 when a JSON Schema cannot express it.

Changing output:

1. JSON: additive only. New fields may appear; existing field names, types and
   meanings do not change inside a major version.
2. Text: free to change, never parsed by anything. Never put a machine-readable
   fact only in text output.

Changing the trust model: never. Any change to grants, fingerprints or the
drift rules is a SPEC revision plus a new stage, not a patch. Specifically:
never make a grant implicit, never widen one grant to cover a new capability,
never let a manifest path influence the grants file location.

## Do not do this

- **No daemon.** No background service, socket, watcher, supervisor-of-the-
  supervisor, or "faust agent". `up` forks children and returns; the pidfile is
  the handle.
- **No loader semantics.** `faust` does not load capabilities into a session,
  does not mutate another tool's config, and does not inject MCP servers into a
  harness. It states what exists and whether it is granted; the harness loads.
- **No interactive prompts in the core.** No `read -p`, no TUI, no `fzf`, no
  clipboard. If a prompt is ever needed it is an optional wrapper that shells out
  to the same non-interactive command.
- **No indices as identity.** Never address a service, capability, workspace or
  boundary by list position. That is how the old tool deleted the last entry when
  it meant to delete a missing one. Address by name or `short`.
- **No reimplementation of the discarded utilities.** Do not port `¡cleandw`
  (bulk destructive delete), `¡zZmv` / `¡batch_zZmv` (7z file moving),
  `¡symlnk` / `¡shupdt` (dotfile installation), `¡open` (editor launching) or the
  git helper functions. They are archived, not pending.
- **No `envsubst`, no `eval`, no shell metaprogramming in the manifest.**
- **No generated documentation from source comments.** The old README was
  rewritten by `sed` from marker comments; it rotted. Hand-written SPEC and
  skill, or nothing.
- **No dependency growth.** Still exactly two direct dependencies:
  `gopkg.in/yaml.v3` and one MCP SDK. Adding a third requires a SPEC revision
  that removes one or justifies it explicitly.
- **No writes outside the manifest, the lockfile, the machine state dir and the
  grants file.** Never touch the user's home config, editor settings, or another
  tool's files.
- **No `git add`, `git commit`, `git push` from inside the tool.** `faust` does
  not commit the lockfile for you.
