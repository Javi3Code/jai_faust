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
6. Repo requests, machine grants: `jai_faust.yml` and `faust.lock` are committed requests; `grants.yml` is machine-owned, uncommitted, mode `0600`. The sole exception to machine-owned grants is `migrate apply --confirm` (§5, §9): an explicit human authorization act that re-keys existing grants across a canonicalization change; it never grants a new capability.
7. Never auto-enable a capability from a cloned repo: no trust-on-first-use, no grant write triggered by reading a manifest; a mismatch means exit 5 and no spawn. The sole exception to the no-grant-write rule is `migrate apply --confirm` (§5, §9): an explicit human authorization act, never an automatic one; it never grants a new capability.
8. Non-interactive core: no prompts, no TUI; flags in, JSON or text out.
9. Reads never execute: `validate`, `ls`, `show`, `scan`, `plan`, `detect`, `suite plan`, `suite check` spawn nothing and make no network call from the manifest; `launch` and `job` spawn only under a matching machine grant.
10. The index is a cache: `index.json` is rebuilt by `scan`, never committed, never the source of truth.
11. No daemon, no runtime interpreter: nothing stays resident beyond a foreground invocation — `mcp --serve` runs in the foreground, bounded by its invocations, holding no supervisor, watcher or scheduler — and the binary needs no `yq`, `jq`, `python3`, `7z`, `fzf` or zsh.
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
| `migrate check` | read | yes | no-op | 0, 2 |
| `migrate plan` | read | yes | no-op | 0, 2 |
| `migrate apply` | write | yes | yes | 0, 1, 2, 4 |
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

The sole exception to "never writes grants implicitly" is `migrate apply --confirm`: an explicit human authorization act equivalent to `grant --allow --confirm`. It carries an existing authorization decision across a canonicalization change; it never grants a new capability.

**Live revocation.** The `mcp --serve` verdict surface re-reads `grants.yml` on every call (a cheap stat; a fail-closed reload when mtime or size changed). A revocation or expiry performed by another process is refused on the next call, naming the capability — no restart, no daemon, no watcher. An unusable or vanished grants file denies everything; a revoked capability is served an exit-5-shaped error result, never an allow and never a method-not-found.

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
is ever returned. The composed result is ALWAYS a defensive deep copy — the
identity path (no `composition.refs`) included: it never aliases the inputs,
so mutating it never changes an input. Resolution is
deterministic: the canonical encoding has stable key order and no timestamps,
so the composed fingerprint is stable across re-encodes. Composition is
declarative knowledge: it never grants, never activates. Profiles (§8) apply
OVER the composed result: when a manifest declares both `composition.refs`
and `profiles` and a profile is selected, the refs compose first into the
effective document under the nearest-wins semantics above, and only then is
the selected profile applied over that composed result — the composed
boundaries and members survive profile selection. The resolution order is
deterministic: `composition.refs` → effective document → profile selection
→ final document.

## 8. Profiles

`profiles` is the optional top-level list of named faust-yaml fragments
nested INLINE within the manifest — full manifest fragments declared in the
same file, combinable ("combinatoria"), with optional multiple inheritance
and no "current"/default marker. It follows the same additive recipe as
`composition`: optional and `omitempty`, so a manifest without the section
decodes and encodes byte-identically. Profiles never grant, never activate —
no capability, no new exit code, no spawn — and resolution is a pure function
of the decoded manifest (invariant 9).

**Declaration shape.** Each profile carries every base manifest field inline
(the same types and YAML keys as the manifest members they mirror) plus the
one profile-only member `inherits` (an optional list of profile names).
`name` is required and unique within the section: it is the profile's
identity, its `--profile` selector and its effective manifest name when
active (missing → `missing_field`; duplicate → `profile_name_dup`).
`version` is not overridable: it stays the base `1`, and a profile declaring
any other version is `decode_error`. The strict decoder applies at profile
depth: an unknown member under a profile is `unknown_field`, a non-list
`profiles` is `decode_error` — all exit 2, fail closed. An empty `inherits`
entry is `decode_error`; an entry naming an undeclared profile is
`profile_inherit_unknown` (forward references resolve: the whole list is in
memory when the chain is judged).

**Selection.** `--profile <name>` selects profiles on `show`, `session` and
`validate`; `--profile a,b` (or repeated flags) combines selections in
selection order. An empty selection is the identity: the effective document
(the composed document when `composition.refs` are present, otherwise the
base manifest), byte-identical — returned as a defensive deep copy, never
the caller's own object. An unknown selection is `profile_not_found`. There is no
"current" profile — selection is explicit.

**Composition over the effective document.** Resolution reuses the §7
composition merge. The bottom layer is the effective document: when the
manifest declares `composition.refs`, the refs compose first into the
effective document under the §7 nearest-wins semantics, and the selected
profile is applied OVER that composed result — profile members override the
composed document's members, and the composed boundaries and members survive
profile selection. When there are no refs, the base manifest is the bottom
layer (the "standard") — every member a selected profile does not declare
falls through to it, and a manifest without `composition.refs` renders
byte-identically to the profile-over-base behavior. The selected profiles
compose in selection order (combinatoria: later selections override earlier
ones, last wins). Each selected profile is first resolved against its
`inherits` chain (multiple inheritance) — profile-to-profile `inherits`
resolution is unchanged and happens before the profile is applied over the
composed document: the inherited profiles compose in declaration order, last
wins, each resolved recursively, and the profile's own members override all
of them (nearest wins). LIST members are
REPLACED wholesale by the nearest layer that declares them, never
concatenated. A cycle in the inheritance chain is `composition_cycle`; a
chain beyond the depth limit of 8 is `composition_depth` — both reuse the §7
codes, exit 2. Every failure fails closed: no partial effective manifest is
ever returned alongside issues.

**Result.** The composed effective manifest does not carry the `profiles`
member (the selection is consumed) nor the `composition` member; the active
profile's name is the effective manifest name. The composed result is ALWAYS
a defensive deep copy — the empty-selection identity path included: it never
aliases the inputs, so mutating it never changes an input.

**Provenance and fingerprint.** Provenance and fingerprint reflect the
final chain. The resolver's provenance variant returns,
alongside the effective manifest, one record per selected profile in
selection order (the additive `composition.profiles` face): each records the
profile's name, its declared `inherits`, and the sorted top-level member
names its fragment contributed — a member a later selected profile overrode
is credited to that later profile. The profile's contribution is visible in
the composition provenance/sources (`composition.sources[]`): selecting a
profile on a manifest with `composition.refs` no longer drops the composed
sources to zero. The result fingerprint is `sha256:` +
lowercase hex SHA-256 of the canonical Faust YAML encoding of the FINAL
(composed + profiled) effective manifest — the same composed-document
identity as §6 (`ComposedFingerprint`): the resolver encodes the final
document once and the fingerprint is the digest of those exact bytes,
stable across re-encodes and re-parse round-trips.

**Relationship with `composition.refs`.** The two compose into one
deterministic chain: `composition.refs` composes file layers first (§7) into
the effective document, and THEN the selected profile is applied over the
composed result — profile members override the composed document's members,
and the composed boundaries and members survive profile selection. The
profile-composed effective manifest does not carry the `composition` member
(the composition is consumed by the chain) — a
profile's `composition` member decodes and round-trips but is not consumed
by profile resolution. Backward compatibility: a manifest without
`composition.refs` renders byte-identically (profile over base is today's
behavior), and a manifest with refs but no `--profile` renders
byte-identically; only the combination of refs plus a selected profile
changes.

## 9. Compatibility rules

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

Assisted migration: `migrate check` reports drift (exit 2, additive
grant_drift/lock_drift naming old→new fingerprints); `migrate plan` prints the
re-key mapping and the writes; `migrate apply --confirm` performs the re-key as
an explicit human authorization act — grants re-keyed preserving
granted_at/expires_at/granted_by, faust.lock regenerated, atomic 0600 writes
with a grants.yml.bak backup; key collisions fail closed. Drift is never
migrated without --confirm. A stale pending proposal is reported as
grant_drift and never rewritten by apply — it pins the request the agent made;
it fails closed at disposition and the agent re-proposes. Idempotency: check
and plan are pure reads — a second run against the same state is
byte-identical with the same exit code (0 clean / 2 drift); apply converges —
a second apply after a successful apply writes nothing (no grants change, no
backup rewrite, lock up to date) and exits 0. apply never grants a new
capability, so exit 5 is unreachable for it.

**Agent activation re-keying.** The extended `agents/<name>` capability
document (OQ4: the effective `id`, `capabilities`, `references` and
`constraints` ride the canonical document, and inheritance is resolved
before fingerprinting) changes the `agents/*` fingerprints of every
manifest that declares agents. That is a declared-capability-field change
under the migration boundary above: existing `agents/*` grants go stale,
drift fails closed, and re-keying goes through `migrate apply --confirm` —
never automatic, never on `launch`.

**Compatibility matrix (frozen for v2.0.0).** One row per surface. "Breaking"
means it requires a new major version and a SPEC revision first. The
product-version vs document-version separation is the migration boundary
above — referenced, not restated.

| Surface | Commitment within a major version | Breaking |
|---|---|---|
| Faust YAML (manifest) | Additive members only, `omitempty`; existing member names, types and meanings never change; strict unknown-field rejection stays | Removing or renaming a member, changing its type or meaning, weakening unknown-field rejection |
| JSON envelope (`faust/v1`) | Exactly one envelope per read command; additive members only, `omitempty` | Changing the envelope version, a member name/type/meaning, or the one-document guarantee |
| Exit codes | Codes 0–5 keep their meaning; no code added inside 0–5 | Any re-meaning, removal, or new code inside 0–5 |
| Error codes | Additive registry served by `schema --json`; existing codes never re-meaned | Removing or re-meaning a code; the registry stops being served |
| CLI (commands, flags) | Additive commands and flags only; existing flags keep their meaning | Removing or renaming a command or flag, changing its behavior |
| Schema (served contract) | Additive members; `manifest_version` bumps only for a breaking change; consumers program against the served schema | Changing a served member name/type/meaning without a version bump |
| Go API (`pkg/faust`) | Additive-only surface pinned by the API contract test; type aliases preserve core identity | Removing or reinterpreting an exported member |
| Fingerprints | The four identities (§6) and their canonicalization never change within a major | Any canonicalization or covered-field change — it invalidates grants (migration boundary above) |
| Grants | `grants.yml` machine-owned, `0600`, keyed by capability fingerprint; drift fails closed; `migrate apply --confirm` re-keys values across canonicalization changes without changing the key scheme (still capability fingerprint), so it is not a key-scheme change (§9 migration boundary) | Changing the key scheme, ownership, or drift semantics |
| Composition | §7 semantics frozen: nearest-wins, list replacement, `composition_cycle` / `composition_depth` (exit 2) | Changing merge order, the replacement rule, or the cycle/depth codes |

**Per-surface validation depth.** Surfaces read the manifest at different
depths, and the split is contractual (Q5, odd/tasks/faust-v2.0.0.md):

- **Verdict surfaces** — the CLI `guard` (every stage) and the MCP
  `guard_verdict` tool — run `validate.Run` (strict decode plus the §3.5
  semantic checks) before compiling boundaries. A manifest that decodes but
  fails validation is refused fail-closed: the CLI exits 2 with no verdict,
  the MCP tool returns an error result with no verdict. Verdict surfaces
  must agree. The MCP verdict surface now requires a valid manifest
  (including existence of manifest-declared paths and machine config),
  matching the CLI guard; a manifest that decodes but does not validate
  yields an error, not a verdict.
- **Composition surfaces** — `session/` — are decode-only (`manifest.Parse`):
  a semantically-dirty-but-decodable manifest still composes a session
  document. Semantic validity is validate's job, never the composition
  face's.
- `pkg/faust` exposes both faces: `faust.Validate` at verdict depth, the
  composition API at decode depth.

Pinned differentially by `cmd/jai_faust/surface_depth_test.go` and by
`internal/mcpserver/guard_verdict_test.go` (valid-manifest verdict bytes stay
byte-identical across the alignment).

## 10. Agent Spec

A Faust agent is a declarative entry of `tooling.agents[]` — identity,
capabilities, references, a restrict-only constraint set and inheritance in
one composable declaration. It is data, never executed (invariant 9), and
never grants, activates or spawns (invariants 6-7). Only `name` is required;
every other member is optional and `omitempty` — a manifest whose agents
declare only the legacy members decodes and encodes byte-identically.

**Open-question resolutions (from `odd/tasks/faust-agent-spec.md`, frozen
for v2.0.0):**

- OQ1 (handle): the shipped `id` is the agent's stable machine-readable
  identifier, distinct from the section-unique `name`; no new `short`-like
  primary key is introduced — grants stay keyed by capability fingerprint
  (§6) and the repo `short` remains the index/grant key.
- OQ2 (location): an agent is an entry of `tooling.agents[]` inside
  `jai_faust.yml`. A standalone agent file is out of scope for v2.0.0.
- OQ3 (monorepo axis): `--parent` never composes agent documents;
  `inherits` names only agents declared in the same `tooling.agents`
  section. The §7 nearest-only rule stays absolute.
- OQ4 (activation): activation is `launch` itself. `launch` resolves the
  effective agent declaration (`manifest.ResolveAgentSpecs` — `inherits`
  applied) and gates it under the `agents/<name>` machine grant before any
  effect; the grant keys on the extended composed agent fingerprint — the
  canonical `agents/<name>` capability document now carries the effective
  `id`, `capabilities`, `references` and `constraints` alongside the spawn
  declaration. Editing any of them stales the grant: fail closed, exit 5, no
  spawn. A missing cmd stays exit 2, but only after resolution.
  Capabilities remain declared knowledge: never individually gated, never
  grants (invariants 6-7); constraints are data in the provisioning
  document, never runtime enforcement (invariant 9).
- OQ5 (provenance): the composition provenance and fingerprint machinery
  shipped in 1.7.0 (`composition.fingerprint`, `composition.sources[]`).
  The agent fingerprint added by the OQ4 resolution rides the
  `agents/<name>` capability fingerprint (§6): no fifth identity is
  introduced.
- OQ6 (doc sync): the root SPEC documents composition in §7; syncing the
  `docs/ai/SPEC.md` field table is out of scope for this revision
  (unversioned scaffolding, separate file).

**Fields.** `name` (required, unique within `tooling.agents`; missing →
`missing_field`, duplicate → `agent_name_dup`), `why`, `when`, `cmd`, `cwd`
(repo-relative, containment enforced), `env` (the launch declaration, judged
by the `${VAR}` whitelist), plus the agent-spec members `id`, `version`,
`description`, `capabilities`, `references`, `constraints`, `inherits`.

**Capabilities and references are declared knowledge.** `capabilities` lists
the tools/capabilities the agent works with — never a grant, never resolved
to a binary path. `references` lists repo-relative paths in the
`composition.refs` grammar or agent names declared in the same section;
jai_faust never resolves them (unlike `composition.refs`, which the resolver
consumes). `references` is declarative information, not resolved
dependencies: jai_faust never resolves, fetches or materializes them as a
dependency graph — they are knowledge the agent may read. Agent inheritance
is same-section only: `inherits` names only agents declared in the same
`tooling.agents` section (OQ3) — it never crosses manifests, sections or the
`--parent` axis.

**Constraints** reuse the `agent_profile` deny model verbatim — `deny_paths`,
`deny_commands`, `deny_classes` (existing class ids only; an unknown id is
`unknown_class`), `why`. Restrict-only: they can only ADD restrictions on
top of the manifest's `boundaries`, never remove or widen one.

**Inheritance.** `inherits` names a parent agent in the same section.
Resolution is deterministic: the parent's effective declaration resolves
first, the child's declared fields override it; LIST members (`capabilities`,
`references`, `env`) are REPLACED by the nearest layer that declares them,
never concatenated; constraints compose monotonically — a child can add
restrictions, never lift one its parent declared. The `inherits` member is
consumed by the resolution. Fail-closed at decode: unknown parent →
`agent_inherit_unknown`, cycle → `agent_inherit_cycle`, chain beyond depth 8
→ `agent_inherit_depth` — all exit 2.

**Strict decode.** An unknown member under an agent entry or its
`constraints` is `unknown_field`; the new members are strictly typed (a
non-string scalar is `decode_error`), while the legacy members (`name`,
`why`, `when`, `cmd`, `cwd`, `env`) keep the baseline lenient scalar
acceptance. All fail closed, exit 2, at every reader.

**Three distinct composition levels.** `composition.refs` composes documents
(manifest layers, §7); `agent_profile` restricts a configuration variant on
top of `boundaries`; `agents[].inherits` inherits agent definitions within
`tooling.agents`. One mechanism per level; none crosses into another.

**Absent fields.** Absent means absent: for lists, a declared empty sequence
is a declared member (it wins in inheritance with an empty result) while an
absent member inherits the parent's. A manifest without the agent-spec
members is byte-identical to before the section existed.

## 11. Pointers

- Detailed local spec: `docs/ai/SPEC.md` — unversioned scaffolding, gitignored, not shipped with releases.
- Machine-checkable contract: `jai_faust schema --json` — command tree, exit/error registries, manifest and receipt schemas, `contract_generation`.
- Red-team corpus: `testdata/guard-redteam.json`, enforced by `go test ./...`.