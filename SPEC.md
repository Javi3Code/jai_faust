# jai_faust — normative contract

The concise, versioned statement of the contract the `jai_faust` binary
implements, shipped with every release. The detailed local spec is
`docs/ai/SPEC.md` (unversioned scaffolding, not shipped); the
machine-checkable contract is `jai_faust schema --json`.

## 1. What jai_faust is

A single static Go binary that turns a repository's AI-capability declarations
(`jai_faust.yml`) into a committed, reviewable artifact and makes activation a
separate, explicit, machine-owned decision: the repo requests, the machine
grants.

Two consumers, one manifest: a human reads the text render; an agent reads
`--json` — exactly one `faust/v1` envelope on stdout for every read command,
success or failure.

## 2. Invariants

Breaking one is a breaking change to the contract and requires an explicit
SPEC revision first.

1. `--json` on every read command: stdout is exactly one `faust/v1` JSON document; logs and progress go to stderr.
2. Stable exit codes 0–5: meaning never changes inside a major version; no code is ever added inside 0–5.
3. Atomic writes: temp file + `fsync` + re-read + validate + `rename`, serialized by a per-path advisory lock; the live file is never written in place.
4. No `envsubst`: only `${NAME}` where `NAME` is in the machine whitelist or is `${REPO_ROOT}`; the manifest is data, not an expression.
5. Idempotency: the same command twice against the same inputs leaves the observable state identical after the first run.
6. Repo requests, machine grants: `jai_faust.yml` and `faust.lock` are committed requests; `grants.yml` is machine-owned, uncommitted, mode `0600`.
7. Never auto-enable a capability from a cloned repo: no trust-on-first-use, no grant write triggered by reading a manifest; a mismatch means exit 5 and no spawn.
8. Non-interactive core: no prompts, no TUI; flags in, JSON or text out.
9. Reads never execute: `validate`, `ls`, `show`, `scan`, `plan`, `detect`, `suite plan`, `suite check` spawn nothing and make no network call from the manifest; `launch` and `job` spawn only under a matching machine grant.
10. The index is a cache: `index.json` is rebuilt by `scan`, never committed, never the source of truth.
11. No daemon, no runtime interpreter: nothing stays resident; the binary needs no `yq`, `jq`, `python3`, `7z`, `fzf` or zsh.
12. Stable handles: `short` is a primary key, not a label; renaming it requires `--force`, is reported as `short_changed`, and marks existing grants stale.
13. The always-blocked tier is hardcoded in the guard's code: no manifest, grant or flag lifts it.
14. The gate fails closed: anything the lexical gate cannot judge is denied with a named `unjudgeable_*` rule; no shell parser was added, the dependency count stays at two.

## 3. Command surface

Class is read or write. Every read command has `--json`; every write command
accepts `--dry-run` (under it: no filesystem write, no spawn, no network call,
while printing the effect it would have applied); on read-only commands
`--dry-run` is a documented no-op. Exit codes are the subset each command can
produce. The authoritative tree is `jai_faust schema --json`.

| Command | Class | --json | --dry-run | Exits |
|---|---|---|---|---|
| `validate [path]` | read | yes | no-op | 0, 2, 3 |
| `schema` | read | yes | no-op | 0 (1 without `--json`) |
| `detect [path]` | read | yes (mandatory) | no-op | 0, 2, 3 (1 without `--json`) |
| `ls` | read | yes | no-op | 0, 2 |
| `show [short]` | read | yes | no-op | 0, 1, 2, 3 |
| `init` | write | yes | yes | 0, 1, 2 |
| `add <section> ...` | write | yes | yes | 0, 1, 2, 3 |
| `edit <key>` | write | yes | yes | 0, 1, 2, 3 |
| `rm <section>[.<name>]` | write | yes | yes | 0, 1, 2, 3 |
| `scan` | write (index) | yes | yes | 0, 2, 3 |
| `up [service...]` | write (runtime) | yes | yes | 0, 2, 4, 5 |
| `down [service...]` | write (runtime) | yes | yes | 0, 2, 4 |
| `status` | read | yes | no-op | 0, 2 |
| `plan` | read | yes | no-op | 0, 2 |
| `session [path]` | read | yes | no-op | 0, 1, 2, 3 |
| `hooks emit` | read | yes | no-op | 0, 1, 2, 3 |
| `agent [path]` | read | yes | no-op | 0, 1, 2, 3 |
| `baseline` / `delta` / `check` | write (state dir) | yes | yes | 0, 2, 3, 4, 5 |
| `guard` | read | yes | no-op | 0, 1, 2, 3, 4, 5 |
| `diff check` | read | yes | no-op | 0, 1, 2, 3, 5 |
| `receipt verify` | read | yes | no-op | 0, 1, 2, 3 |
| `suite plan` | read | yes | no-op | 0, 2 |
| `suite apply` | write | yes | yes | 0, 1, 2 |
| `suite check` | read | yes | no-op | 0, 2, 5 |
| `suite lock` | write | yes | yes | 0, 2 |
| `grant` | write (machine) | yes | yes | 0, 1, 2, 3, 5 |
| `launch <name>` | write | yes | yes | 0, 1, 2, 4, 5 |
| `job <id>` | write | yes | yes | 0, 1, 2, 4, 5 |
| `memory put` / `get` / `list` | write / read | yes | yes (put) | 0, 1, 2, 3, 4, 5 |
| `acp connect` | write | yes | yes | 0, 1, 2, 3, 4, 5 |
| `mcp` | read / serve | yes | no-op | 0, 2, 5 |
| `audit show` | read | yes | no-op | 0, 1, 4 |

## 4. Exit codes and the error-code registry

| Code | Name | Meaning |
|---|---|---|
| 0 | `ok` | Success, including a converged no-op. |
| 1 | `usage` | Bad invocation: unknown command or flag, missing argument, conflicting flags. |
| 2 | `config_invalid` | Manifest, machine config, index or lockfile invalid or drifted. |
| 3 | `not_found` | The addressed object does not exist. |
| 4 | `external_failure` | An invoked tool failed or timed out. |
| 5 | `capability_not_granted` | The operation requires a capability the machine has not granted. |

Envelope codes carried in `error.code`: `usage` (1), `config_invalid` (2),
`not_found` (3), `external_failure` (4), `capability_not_granted` (5),
`grant_expired` (5), `guard_suite_mismatch` (4), `diff_violations` (5),
`internal`. The full violation-code registry (decode, paths, services,
tooling, grants, guard, receipts, machine config) is served by
`jai_faust schema --json` under `error_codes.violations`; this file does not
restate it.

## 5. Trust model

`jai_faust.yml` and `faust.lock` are committed requests: what the repo wants.
`grants.yml` is a machine-owned, uncommitted, `0600` grant keyed by capability
fingerprint: what the machine permits. The repo never grants itself anything —
enabling a capability requires a grant whose fingerprint matches the resolved
capability; mismatch means exit 5 and nothing spawns. jai_faust never writes
grants implicitly (no auto-grant on `scan` or `validate`, no
trust-on-first-use) and never writes into another harness's configuration: it
exposes capabilities, it does not install them.

## 6. Fingerprints

Four distinct identities; one term never names several. Each is
`sha256:` + lowercase hex.

| Identity | What it identifies | How it is computed | What invalidates it |
|---|---|---|---|
| Manifest document (`registry_signature`) | The manifest document as written — its byte-level content. | SHA-256 of the canonical form of the manifest file bytes: the document bytes with every top-level `registry_signature:` line removed and rejoined with `\n` (`manifest.RegistrySignatureDigest`). | Any edit or reformatting of the manifest bytes, even one that preserves meaning — the pin is byte-exact. A wrong signature fails closed at parse time: exit 2. |
| Composed document (`ComposedFingerprint`) | The composed effective manifest — the result of composition resolution. | SHA-256 of the composed manifest's canonical Faust YAML encoding (`manifest.Encode`: stable key order, no timestamps); stable across re-encode/re-parse round-trips. | Any change to the composed document: an edit to any layer (a ref or the referring manifest) that changes the effective manifest. |
| Capability (`suite.Fingerprint`) | One declared capability — the identity of its `faust.lock` entry and of its grants-store key. | SHA-256 of the capability's canonical JSON document (`encoding/json`, map keys sorted); covers the declared forms, never machine-resolved strings; file-based capabilities (skills, subagents) carry a content hash of the referenced file. | Any change to the capability's declared fields or to the content of the files it references: the old grant or lock entry no longer matches (`grant_drift` / `lock_drift`). |
| `contract_generation` | The contract surface the binary serves: command tree, global flags, exit codes, error codes, manifest and receipt schemas. | SHA-256 of the canonical JSON of the served contract document with the marker itself excluded (`schema.ContractGeneration`); computed, never hand-maintained. | Any change to the served contract in the binary. Never changes with a manifest edit: it is a property of the binary, not of the repository. |

## 7. Composition

`composition.refs` compose the nearest manifest only; a parent manifest's own
refs are not resolved into a child (the `--parent` axis is separate). Refs
resolve relative to the referring manifest's directory; an absolute-looking
ref is joined under it, never escapes it. Merge order: refs farthest-first in
declaration order (later refs override earlier refs), then the referring
manifest's own members override all (nearest wins). LIST members — boundary
deny lists, prompts, jobs, procedures, harness stages, tooling lists,
services, stack — are REPLACED by the nearest layer that sets them, never
concatenated. A ref resolving to a path already in the chain is
`composition_cycle`; a chain beyond the depth limit of 8 is
`composition_depth`; both exit 2, fail closed — no partial effective manifest
is ever returned. The composed result is a defensive deep copy: it never
aliases the inputs, so mutating it never changes an input. Resolution is
deterministic: the canonical encoding has stable key order and no timestamps,
so the composed fingerprint is stable across re-encodes. Composition is
declarative knowledge: it never grants, never activates.

## 8. Compatibility rules

**Additive-only JSON.** Within a major version, new commands, flags, envelope
members, tools, resources, event fields and error codes may be added; existing
member names, types and meanings never change. New members carry `omitempty`
so an undeclared manifest's output stays byte-identical. Any breaking change
requires a new major version and a SPEC revision first.

**Stable exit codes.** Codes 0–5 never change meaning inside a major version
and no code is ever added inside 0–5.

**Schema versioning.** The manifest `version` field must be `1` (integer);
anything else is `unsupported_version` (exit 2). It is bumped only for a
breaking change. The served contract carries `manifest_version` and
`contract_generation`; a consumer programs against the served schema, never
against a copy.

**Product version vs document version.** The binary version (`--version`,
injected at build time) is independent of the manifest document version. A
manifest may declare fields a binary does not know because the binary may be
older than the manifest; a manifest failure carrying `unknown_field` also
names `contract_generation`, so a stale binary can be told apart from a wrong
manifest.

**Migration boundary.** Capability grants are keyed by the capability
fingerprint (§6): a change in the canonicalization of that fingerprint or in
any declared capability field — or in the content of a file it references —
invalidates existing grants and lock entries. Drift fails closed and is never
silently migrated: `suite check` exits 2 with `grant_drift` / `lock_drift`
naming the changed fields, and the runtime paths (`up`, `mcp --serve`) exit 5.
Recovery is re-authorization — a human re-grants the new fingerprint — not an
automatic upgrade. The product version (binary `--version`) and the
document/schema version (manifest `version`, served contract) evolve
independently; neither implies migration of the other.

## 9. Pointers

- Detailed local spec: `docs/ai/SPEC.md` — unversioned scaffolding, gitignored, not shipped with releases.
- Machine-checkable contract: `jai_faust schema --json` — command tree, exit/error registries, manifest and receipt schemas, `contract_generation`.
- Red-team corpus: `testdata/guard-redteam.json`, enforced by `go test ./...`.