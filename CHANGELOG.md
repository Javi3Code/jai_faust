# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

> Note on dates: every tag from v1.0.0 through v1.2.3 carries the same
> release date (2026-12-20) in git history. The dates below are reported as
> recorded, not reconstructed.

## Contents

| Release | Date | One-liner |
| --- | --- | --- |
| [Unreleased](#unreleased) | — | — |
| [2.1.8](#218---2026-12-31) | 2026-12-31 | Review the four updated official-document references so the scheduled doc-refs refresh passes again. |
| [2.1.7](#217---2026-12-28) | 2026-12-28 | Try compact build and test instructions in an isolated benchmark. |
| [2.1.6](#216---2026-12-28) | 2026-12-28 | Discover existing guard and grant options and resolve layered profiles with less allocation. |
| [2.1.5](#215---2026-12-26) | 2026-12-26 | Move the module path to the /v2 major-version path so the go command resolves v2.x tags, commit faust.lock pinning the declared suite fingerprint, and finish the test vocabulary and hermeticity cleanup. |
| [2.1.4](#214---2026-12-26) | 2026-12-26 | Make the stability contract visible: README stability tiers separating the frozen LTS 2.x surfaces from the newer/evolving ones. |
| [2.1.3](#213---2026-12-25) | 2026-12-25 | Land the composition→profiles resolution chain — `composition.refs` compose first, then the selected profile applies over the composed result — with the additive `ResolveCompositionProfiles` facade family, chain-backed `show`/`session --profile` faces, and fail-closed hardening. |
| [2.1.2](#212---2026-12-25) | 2026-12-25 | Resolve the LTS policy contradiction in SUPPORT.md and make `pkg/faust` resolution always return a defensive deep copy. |
| [2.1.1](#211---2026-12-25) | 2026-12-25 | Clarify the Go API documentation and improve parity checks. |
| [2.1.0](#210---2026-12-25) | 2026-12-25 | Complete the additive `pkg/faust` public API (profiles resolution, full pinned type surface, CLI↔API parity tests), SPEC §8 Profiles normative + section renumbering, README/SUPPORT stability and LTS clarifications, and the advisory follow-ups; release published with verified artifacts. |
| [2.0.0](#200---2026-12-24) | 2026-12-24 | LTS release: SPEC.md frozen (§8 compatibility matrix + per-surface validation depth, §9 Agent Spec), `pkg/faust` declared stable public API, CLI↔API parity, MCP `guard_verdict` aligned to CLI validation depth, single-encode composition, and the 24-month LTS commitment in force. |
| [1.9.0](#190---2026-12-24) | 2026-12-24 | Add the root SPEC.md normative contract, historical v1.0–v1.8 compatibility fixtures, composition and agent-spec defensive-copy fixes, and the composition property / non-aliasing tests. |
| [1.8.0](#180---2026-12-23) | 2026-12-23 | Add inline profiles — named faust-yaml fragments in the manifest, `--profile` selection with combinatoria (last wins) and `show` discovery. |
| [1.7.1](#171---2026-12-23) | 2026-12-23 | Correct grant-gate load-error routing, drain both log streams, group-kill readiness failures, harden Agent Spec list decoding and session task copies, and pin the §14 lifecycle vocabulary. |
| [1.7.0](#170---2026-12-23) | 2026-12-23 | Add the Faust Agent Spec on tooling.agents, composition provenance with a sha256 fingerprint and show --composed-yaml, §14 lifecycle-state tagging, and the experimental pkg/faust library facade. |
| [1.6.1](#161---2026-12-22) | 2026-12-22 | Treat the whole docs/ tree as local-only scaffolding; untrack docs/ai and docs/promo. |
| [1.6.0](#160---2026-12-22) | 2026-12-22 | Add the guard observe mode, the read-only MCP guard_verdict tool, the harness invocation plan, stdio containment, Faust→Faust composition, audit show/policy, benchmarks and the standard-positioning docs. |
| [1.5.0](#150---2026-12-22) | 2026-12-22 | Add the memory and acp execution halves, the U6 run-receipt audit events and the acp capability/grant fix. |
| [1.4.0](#140---2026-12-22) | 2026-12-22 | Add the guard batch JSONL mode, the append-only audit log and the restrict-only agent_profile surface. |
| [1.3.0](#130---2026-12-22) | 2026-12-22 | Add declarative budgets, triggers/procedures, hooks, agent, harness, acp and memory surfaces; fix guard force-push and branch deletion. |
| [1.2.3](#123---2026-12-20) | 2026-12-20 | Publish the audit and spec documentation. |
| [1.2.2](#122---2026-12-20) | 2026-12-20 | Harden doc-refs validation and artifact handling in CI. |
| [1.2.1](#121---2026-12-20) | 2026-12-20 | Refresh official doc refs with a hash cache and publish the internal audit summary. |
| [1.2.0](#120---2026-12-20) | 2026-12-20 | Add session integration helpers and sync the evidence-flow docs. |
| [1.1.2](#112---2026-12-20) | 2026-12-20 | Close the remaining truncation test advisories. |
| [1.1.1](#111---2026-12-20) | 2026-12-20 | Derive the truncation budgets from the served slice. |
| [1.1.0](#110---2026-12-20) | 2026-12-20 | Add a compact task slice to the session output and ship an SBOM, a keyless signature and SLSA provenance with releases. |
| [1.0.0](#100---2026-12-20) | 2026-12-20 | First public release of the machine-checkable contract layer. |

## [Unreleased]

No unreleased changes yet.

---

## [2.1.8] - 2026-12-31

The scheduled document-reference refresh works again after four official documents changed.

> **Highlight** — Only the four sha256 and fetched_at entries for the changed official documents were updated, and the refresh now exits 0 with 7 cache hits.

### Fixed

- **Doc refs lock** — Reviewed the four changed official-doc claims and updated their lock entries, so the scheduled refresh now exits 0 with 7 cache hits (a9f5542).

---

## [2.1.7] - 2026-12-28

This documentation release shows how to compare two ways of giving an agent build and test instructions.

> **Highlight** — The experiment runs in disposable copies. Faust's default instructions and the published benchmark stay unchanged.

### Docs

- **Compact onboarding** — Follow the [benchmark recipe](bench/README.md#try-compact-onboarding-for-build-and-test) to compare token use and time while checking the same four requirements (3ef8046).

---

## [2.1.6] - 2026-12-28

Harnesses can discover more of the existing CLI contract and resolve profiles without encoding an intermediate document.

> **Highlight** — When a profile is selected over `composition.refs`, Faust skips the discarded top-level YAML encoding. The final bytes, fingerprint and source provenance stay the same.

### Fixed

- **Command discovery** — `schema --json` lists `guard --suite` and seven grant options, including the distinction between proposing a capability and granting it (5596f50).
- **Profile resolution** — Avoid redundant encoding and hashing before applying profiles, while preserving standalone and recursive composition (314e119).

### Tests

- **Contract and footprint** — Check command registry parity and dependency boundaries, and benchmark the public Go API on small and large manifests (5596f50, fc4ac63).

### Docs

- **Harness integration** — Explain what Faust supplies, what the host controls and how to consume the contract through Go or the CLI (aa522c4, fc4ac63).

---

## [2.1.5] - 2026-12-26

Move the module path to the /v2 major-version path, commit faust.lock as contract state, and finish the test vocabulary and hermeticity cleanup.

> **Highlight** — the module path moves to `github.com/Javi3Code/jai_faust/v2` (Go semantic import versioning): v2.x tags become resolvable by the go command, so external consumers can import the session layer and the `pkg/faust` facade under the v2 path. Mechanical path move only (111 Go files + go.mod + README guidance) — no behavior, flag, exit code, fingerprint or schema change — and the external consumer probe re-verified 3/3 under the new path.

### Added

- **faust.lock** — committed as contract state pinning the declared suite fingerprint (`checks/declared` capability, sha256 fingerprint), so `migrate check` reports no drift; `jai_faust.yml` and `faust.lock` are the committed requests of SPEC invariant 6 (723b49a).
- **module path** — the module moves to `github.com/Javi3Code/jai_faust/v2` under Go semantic import versioning, so v2.x tags become resolvable by the go command; mechanical path move only, no behavior, flag, exit code, fingerprint or schema change, with the external consumer probe re-verified 3/3 under the new path (9b7cb50).

### Tests

- **fixtures** — finish the base-secret → base-private vocabulary cleanup in the composition, profiles and session chain tests (657b99a).
- **guard hook** — the fail-closed hook test now runs with a hermetic child PATH (the stub dir plus, when enabled, the dir holding the real binary only), so the outcome never depends on whether jai_faust happens to be installed on the host (2751dcc).

---

## [2.1.4] - 2026-12-26

Make the stability contract visible to consumers of the standard.

> **Highlight** — README stability tiers: the Capability map gains a "Stability" subsection that separates the surfaces covered by the frozen compatibility matrix (SPEC §9, stable under the 2.x LTS commitment) from the newer/evolving ones added after the core contract, so a reader can see at a glance which contract is frozen and which is still moving.

### Docs

- **readme:** stability tiers — every shipped surface is labeled Stable (LTS 2.x commitment) or Newer / evolving, each label backed by the frozen compatibility matrix, the CHANGELOG version where it shipped, or the bench evidence; no surface is labeled experimental because none is (26d9bb9).

## [2.1.3] - 2026-12-25

Land the composition→profiles resolution chain: `composition.refs` compose first into the effective document, then the selected profile applies over the composed result, so composed boundaries survive profile selection.

> **Highlight** — the composition→profiles resolution chain: `composition.refs` compose first under the existing nearest-wins semantics, then the selected profile applies over the composed result (SPEC sections 7-8), fixing the silent composition loss demonstrated by real-usage testing; provenance and fingerprint reflect the final composed+profiled document, and the no-refs and refs-without-profile cases render byte-identically.

### Added

- **faust:** additive `ResolveCompositionProfiles` facade family — the library face of the composition→profiles resolution chain, added alongside the pinned public type surface (f56f18c).
- **cli:** the `show` and `session --profile` faces use the chain, and `session` gains an additive profiles provenance face (f56f18c).

### Changed

- **spec:** SPEC sections 7-8 define the deterministic resolution order the human approved — `composition.refs` compose first into the effective document under the existing nearest-wins semantics, then the selected profile is applied over the composed result; composed boundaries and members survive profile selection, provenance and fingerprint reflect the final composed+profiled document, and manifests without refs or without a profile render byte-identically (6f7b435).
- **cli:** `show --profile` and `session --profile` semantics for the refs+profiles combination — the selected profile now applies over the composed result instead of the base manifest; `validate --profile` keeps its pre-existing no-composition contract (f56f18c).

### Fixed

- **manifest:** composed boundaries survive profile selection — the chain composes `composition.refs` first and applies the selected profile over the composed result, fixing the silent composition loss demonstrated by real-usage testing (f56f18c).
- **manifest:** harden the chain — fail-closed nil-provenance guard (`profile_provenance_missing`) instead of a panic on a resolver contract violation, durable tests pinning the nil-manifest facade contract, and profiles-pool precedence documented and pinned (the referring manifest's pool wins, ref-only profiles fail closed) (3840937).
- **session:** restore the `composition:`/`profiles:` axis qualifier on chain failure messages — the chain had unified the session resolution-failure message and dropped the qualifier the baseline carried; a `chainIssueAxis` classifier restores it (profile-specific codes, `profiles[...]` field, or `profiles:` message prefix; otherwise the composition axis), with both axes plus the chain-unique combination case pinned by tests (9600086).

---

## [2.1.2] - 2026-12-25

Resolve the LTS policy contradiction in SUPPORT.md and make `pkg/faust` resolution always return a defensive deep copy.

> **Highlight** — every `pkg/faust` resolution result is now a copy that never aliases the inputs: the identity paths of `ResolveComposition` and `ResolveProfiles` no longer hand back the caller's own document.

### Changed

- **support:** frame v2.1.0 as the initial LTS consolidation release — the LTS section said no feature minors would be cut during the 24-month window, yet v2.1.0/v2.1.1 shipped additive work the day after v2.0.0; SUPPORT.md now states that v2.1.0 is the initial consolidation release of the 2.x LTS line (it completed the public API and the Profiles formalization) and that from it onward the line receives fixes only (38bca16).

### Fixed

- **faust:** resolution always returns a defensive deep copy — the identity paths of `ResolveComposition` and `ResolveProfiles` returned the caller's own document while resolved paths returned a defensive copy, producing two mutability behaviors depending on the execution path; the facade now detects the core identity case (result pointer == input) and deep-copies before returning, so every resolution result is a copy that never aliases the inputs; `ResolveAgentSpecs` pinned as already allocating a fresh slice; doc comments and SPEC.md §7–§8 updated in the same unit; no exported signature changed (d32cebb).

---

## [2.1.1] - 2026-12-25

This patch updated the Go API reference and its tests without changing public signatures or runtime behavior.

> **Highlight** — API parity failures now show each difference separately in a stable order.

### Docs

- **Go API** — Document profile resolution and depth limits, and correct references to the public SPEC (ae36836).

### Tests

- **API parity** — Consolidate source inspection and check both resolvers on inputs that need no composition or profile selection (e8808e4).

---

## [2.1.0] - 2026-12-25

### Added

- **faust:** complete the additive public API — `ResolveProfiles` and `ResolveProfilesWithProvenance` (the library face of profiles resolution: combinatoria selection over the base manifest, per-profile provenance and the composed-document fingerprint) and the `ProfileSource` type alias (5b50aa4).
- **faust:** pin the full public type surface — `TestPublicTypeSurfaceIsPinned` pins the exported fields and methods of the core types behind every public alias, and `TestPinnedTypesMatchGoldenAliases` cross-checks the alias lists against the parsed package sources, so a new alias forgotten in either list fails the pin (5b50aa4).
- **faust:** CLI↔API parity tests for profiles resolution — the composed document is byte-identical to `EncodeManifest(ResolveProfilesWithProvenance(…))` for the identity, single and combinatoria selections; the `show --json` provenance record and fingerprint match the library; `validate --profile <unknown>` fails closed with identical issues on both faces (5b50aa4).

### Changed

- **spec:** add the normative `SPEC.md` §8 Profiles section (composition over the base manifest, fail-closed codes, byte-identical default without the section) and renumber the following sections — compatibility rules §8→§9, Agent Spec §9→§10, Pointers §10→§11 — with cross-references updated (c0b2091).
- **docs:** declare `pkg/faust` the **stable public Go API** in README (its exported surface pinned by the API contract test, additive-only within a major version) and clarify the 2.x LTS policy in SUPPORT.md (c0b2091).

### Tests

- **faust:** apply the seven advisory follow-ups from review-ed6d08b684a8de95 — fail-closed parity comparison over raw JSON documents, identity-path aliasing documentation on the facade, and contract-test hardening (b6da31c).

### Docs

- **faust:** close the residual doc-hygiene items from the advisory review (f91aad7).

### Release

- v2.1.0 published 2026-12-25 with verified artifacts: `shasum -c` OK, `cosign verify-blob` Verified OK (keyless identity `release.yml@refs/tags/v2.1.0`), `gh attestation verify` exit 0; tag `v2.1.0` on f91aad7.

## [2.0.0] - 2026-12-24

### Added

- **spec:** freeze the normative contract — §8 compatibility matrix (additive-only JSON within a major, stable exit codes 0–5, additive-only manifest schema) plus the per-surface validation-depth contract, and §9 Agent Spec (b6404de).
- **faust:** declare `pkg/faust` the STABLE public Go API; 22 symbols pinned by `api_contract_test.go` (b877c2b).
- **cli:** CLI↔`pkg/faust` parity test over the served faces (ca76671); `guard.RulesFromBoundaries` as the single source of boundary rules (075871e); core benchmarks for parse/validate/compose (190f848); CI gofmt gate (82dd36f).
- **mcp:** align `guard_verdict` validation depth with the CLI guard — `validate.Run` gate, fail-closed on a manifest that decodes but does not validate, verdicts for valid manifests byte-identical; `session/` stays decode-only by contract; differential test pins CLI/MCP/session agreement (19b14f3, adea48e).
- **cli:** `show --composed-yaml` composes once — the resolvers carry the canonical encoding on both composition and profile axes, fingerprint derived as sha256 of those bytes and cross-checked against the public `faust.ComposedFingerprint` (029ff7a, fd78c96).

### Changed

- **support:** the 24-month LTS commitment is in force from v2.0.0 (SUPPORT.md).

## [1.9.0] - 2026-12-24

### Added

- **spec:** add the root `SPEC.md` — the concise, versioned normative contract shipped with every release: invariants, command surface, exit and error codes, trust model, the four fingerprint identities, composition semantics and compatibility rules; facts verified against the code and the served `schema --json` (f1c6c8f).
- **manifest:** add historical compatibility fixtures v1.0–v1.8 under `testdata/compat/` — one representative manifest per released version line, derived from the manifest code at each git tag; `compat_test.go` decodes, validates, re-encodes and re-parses each fixture with current code, asserting semantic preservation and strict unknown-field rejection (18 subtests) (68628d8).
- **manifest:** add composition property tests — determinism, nearest-wins, wholesale list replacement, transitive cycle, max-depth boundary and non-aliasing (de2222e).
- **manifest:** add agent-spec non-aliasing and determinism tests (db7d349).

### Fixed

- **manifest:** composition resolution no longer aliases input manifests — `mergeLayerTracked` now deep-copies each layer (`deepCopyManifest`), so mutating a composed result no longer mutates its inputs; public signatures, JSON output and fingerprint semantics unchanged (de2222e).
- **manifest:** `ResolveAgentSpecs` no longer aliases parent/child declarations — `resolveAgentSpec` deep-copies the Env/Capabilities/References/Constraints members at the resolution boundary (reusing the composition copy helpers), so mutating one declaration no longer mutates the other; public signatures and JSON/YAML output unchanged (db7d349).
- **cli:** update the stale forbidden-token in the detect test after the runtime move — the list still named `internal/service` after the package moved under `internal/runtime/`; it now names `internal/runtime/service` (f92d809).

## [1.8.0] - 2026-12-23

### Added

- **manifest:** add the inline `profiles` member (faust-profiles T1/T2): named faust-yaml fragments nested INLINE within `jai_faust.yml` — each profile carries every base faust field inline plus the profile-only `inherits` member, with a required unique `name` (the `--profile` selector and the effective manifest name when active) and `version` fixed at the base `"1"`; `ResolveProfiles` composes the selected profiles over the base manifest (the always-bottom layer, overlay: members a profile does not declare fall through to it) reusing the composition merge — selection order is the composition order (combinatoria, last wins), each profile first resolved against its `inherits` chain (multiple inheritance, recursive), LIST members replaced wholesale, cycle detection and the depth limit of 8 fail-closed (`profile_not_found`, `profile_name_dup`, `profile_inherit_unknown`, `composition_cycle`, `composition_depth` — exit 2, no new exit code); profile resolution records per-profile provenance and the composed fingerprint additively (`composition.profiles`); manifests without the section parse and encode byte-identically (0fc0086).
- **cli:** add `--profile <name>` to `show`, `session` and `validate` (faust-profiles T3): `--profile a,b` (or repeated flags) combines profiles in selection order, last wins (combinatoria); the base manifest is always the bottom layer; `show` (text + `--json`) discovers the declared profiles and their inheritance via the additive `data.profiles` face, omitted when none are declared; `session` composes the selection over the nearest manifest before section composition (`session.Options.Profiles`); every profile-resolution failure exits 2 (fail-closed, reusing `config_invalid`) and no `--profile` is byte-identical to the base manifest (5a8d160).

## [1.7.1] - 2026-12-23

### Fixed

- **runtime:** the grant gates (agent, job, service, setup-validation) now route non-mode grants-store load errors to the exit-2 config-invalid path that plan/session already use, via a `grantsLoadRefusal` helper mirroring cli's `mcpGrantsLoadError`: a corrupt grants file is no longer silently treated as "no grants" (exit 5); an absent grants file still loads clean (exit 5 preserved) (7519bbf).
- **runtime:** the final log drain in `followLogs` now reads both stdout and stderr (extracted `drainLogs`), and `tailRead` surfaces open/seek failures as warnings instead of dropping them (7519bbf).
- **runtime/service:** readiness-failure cleanup now kills the child's whole process group via the new `service.KillGroup` — the group-kill tail extracted verbatim from `service.Stop`, so the logic lives in one place; `service.Stop` keeps its fingerprint + IdentityVerified pid-reuse guards for `down`, and `killStarted` calls `KillGroup` directly for the freshly-started child (pid reuse impossible), so an exec-ing child that fails readiness is reaped as a whole group instead of being orphaned; new characterization tests cover exec-ing children and grandchild group kills (7519bbf).

### Changed

- **manifest:** Agent Spec / profile list decoding: an explicitly empty list (`capabilities: []`, `references: []`) now decodes to a non-nil empty slice and overrides the inherited parent list, honoring the composition section-presence rule (an absent key still inherits); null/empty list entries are rejected fail-closed in both `decodeAgentStringList` and `decodeAgentProfileStringList` — a manifest that previously parsed a literal "~" capability value now exits 2; `decodeRestrictProfile` honors its absent-node contract (`node.Kind == 0`) (9e2d037).
- **session:** `SelectTask` now returns defensive copies of Rules/Tools so a TaskView can never alias the resolved Session (matching the Subagents copy discipline) (9e2d037).

### Tests

- **manifest:** pin the six-state §14 lifecycle vocabulary with a drift-catch table test (9e2d037).

### Docs

- **cli/manifest/schema/faust:** document that the CLI `show` face renders the Agent Spec `name`/`why`/`when` only — full Agent Spec resolution is served by the experimental `pkg/faust` facade; document composition aliasing on the facade; document the `Procedure.Content` trailing-newline trim (9e2d037).

## [1.7.0] - 2026-12-23

### Added

- **manifest:** formalize the Faust Agent Spec on `tooling.agents` (faust-external-review-consolidation T1/S1): an additive declarative agent definition surface — identity (`id`, `version`, `description`), `capabilities`, `references`, `constraints` (reusing the `agent_profile` deny model via a shared strict decoder) and inheritance (`inherits`, resolved deterministically with cycle detection and a depth limit of 8); new fail-closed codes `agent_inherit_unknown`, `agent_inherit_cycle` and `agent_inherit_depth` in the served registry; manifests without the new fields parse and encode byte-identically (fe1c4ef).
- **manifest:** composition provenance and fingerprint (faust-review-consolidation T1/S2): the `composition.refs` resolver now records which layer (the referring manifest or each ref, in merge order) contributed which top-level member of the composed effective manifest, plus a sha256 fingerprint of the composed document's canonical Faust YAML encoding, and a SPEC §14 lifecycle-state vocabulary for capability faces; the `session` and `show` faces expose the provenance and fingerprint additively (`composition.fingerprint`, `composition.sources[]`), and `show --composed-yaml` re-emits the composed result as Faust YAML (text mode only — a usage error with `--json`, which stays exactly one JSON document). Resolution semantics are unchanged (nearest-wins, list replacement, cycle detection, depth bound) and a manifest without `composition.refs` renders byte-identically (65e2617, 0386db2, 5d58e92).
- **cli:** tag every capability on the `plan`, `session` and `show` faces with its SPEC §14 lifecycle state — `authorized` when granted, `resolved` when not_granted or expired — additively alongside the existing grant status (faust-review-consolidation T2/S3); the external review's "Enforced" maps to §14 "applied", and no existing field is renamed or repurposed (65e2617, 0386db2, f33c03e).
- **pkg/faust:** add the public versioned library facade over the core (faust-external-review-consolidation T5/S3+S4): a curated, additive-only surface (SPEC §15.6) so external consumers can consult the effective state without the internals — parse and validate a manifest, resolve composition with provenance and fingerprint, resolve agent specs, and serve the schema and exit-code registry; type aliases preserve core type identity and the surface is pinned by an AST contract test (f46d002).

### Changed

- **runtime:** extract the provisioning runtime from the CLI into an optional package (faust-external-review-consolidation T4/S5): launch, job and service orchestration move to `internal/runtime` (with `internal/runtime/service` moved byte-identically from `internal/service`); the runtime consumes the standard packages (manifest, grant, suite, validate, atomicfs) and never imports the CLI, and `internal/cli` keeps thin commands delegating through a `runtimeHost` adapter; the `faust/v1` envelope types move to the runtime and the CLI re-exports them via transparent type aliases. Behavior-preserving internal refactor — no user-facing behavior change (0c8a596).
- **docs/faust:** mark `pkg/faust` experimental (faust-review-consolidation T8/S4, user decision 2026-12-23): the facade is subject to change without notice and is not a stable public contract; `session/` remains the only stable public Go library boundary. The package doc carries the explicit notice, `docs/ai/CORE-BOUNDARY.md` records the decision update, and SPEC §15.6 notes that `pkg/faust` is experimental and not covered by the stable additive-only contract. The notice is scoped by review: additive-only (§15.6) governs the API shape within a major version — no removal or reinterpretation of exported members — while "experimental" governs growth and refinement with no package-level stability guarantee (e5a795a, 4f764c1).

### Fixed

- **manifest:** restore the baseline lenient acceptance for the legacy `tooling.agents` members (`name`, `why`, `when`, `cmd`, `cwd`, `env`): the Agent Spec decoder had tightened typing and silently rejected baseline-valid input (numeric `cwd`, bare-number `env` values) with `decode_error`; the lenient scalar coercion returns for exactly those six legacy members while the new members (`id`, `version`, `description`, `capabilities`, `references`, `constraints`, `inherits`) keep strict typing (abc75d0).
- **schema:** the served command tree (`schema --json`) now lists `--composed-yaml` for `show`, mirroring SPEC §4.3 (faust-review-consolidation T7/S4); additive — no existing command, flag, code or schema member changed name, type or meaning, and the computed `contract_generation` reflects the corrected registry (f2f3070).
- **schema:** enforce the SPEC §4.3 flag mirror bidirectionally and document `--composed-yaml` in the `show` command Description: the mirror test now asserts both directions — every §4.3 flag is served, and every served flag is documented in §4.3 — closing the reverse-drift gap (4ad7d60).

## [1.6.1] - 2026-12-22

### Changed

- **docs:** treat the whole `docs/` tree (including `docs/ai` and `docs/promo`) as local-only scaffolding; it is now gitignored and untracked. The published spec and the good promo cut live in the design repo. Code, tests, fixtures, bench, testdata, packaging and install.sh remain tracked, so the suite and release keep working (2140de9).

## [1.6.0] - 2026-12-22

### Added

- **guard:** add `guard.mode` with an `observe` mode (closed object, enum `[enforce, observe]`, default `enforce`); observe keeps verdicts computed and audited but boundary-only denies serve exit 0 annotated `would_deny`; the always-blocked tier, unjudgeable and unreadable refusals still deny exit 5; an unknown mode is exit 2 `invalid_enum` (b3d9e07).
- **mcp:** expose guard verdicts read-only as the `guard_verdict` tool; it never executes, is never granted or fingerprinted, and fails closed on an unusable manifest (601fb4b).
- **harness:** emit a deterministic invocation plan (endpoint, prompt, budget) on the `show` and `session` faces; `llm` stays declared-only and no network or process is opened (f90bfeb).
- **acp:** contain stdio connector descendants at the reap point (one `ps` snapshot + BFS over ppid + SIGTERM/SIGKILL + survivor re-snapshot) and surface the containment outcome on the operator faces and the audit stream (73f30c8, fc0fbc2).
- **manifest:** compose referenced Faust manifests via `composition.refs` with a fail-closed resolver (nearest-wins, lists replaced, cycle/depth/ref-failure exit 2); the `show` and `session` faces reflect the composed config (25a8fec, 76d6cc6).
- **audit:** add the read-only `audit show` command with hash-chain verification and the configurable `audit.policy` (`fail_open|fail_closed`) with an additive hash chain (87fc00e, c951b6f).
- **test:** add deterministic benchmarks for the audit, memory and acp hot paths and a two-harness governance-parity e2e demo (1258f55, 1198cea).

### Changed

- **docs:** encode the standard positioning and capability semantics (SPEC §13 principles, §14 capability states, §15 public-interface contract, §13.2 native-runtime decision), add the scaling/complexity reference, and correct the stale red-team count (cf71be8, 6c8d941, 96f6c49, cd024c2, 4308ce5).

### Performance

- **audit:** read only the trailing line for the chain-head digest and decode each audit line once in `audit show` (5b3c37e, d1505ed).
- **guard:** compile boundary rules once per invocation (0e47580).
- **session:** resolve parent capabilities once per session Resolve (33f67c1).

### Chore

- **promo:** stop tracking the broken 2026-12-21 announcement video; the good cut lives in the design repo (3ab63c9).

## [1.5.0] - 2026-12-22

### Added

- **memory:** add `jai_faust memory put|get|list` — the first EXECUTION half, a file backend under a `memory/<backend>` machine grant; atomic writes, idempotent put, dry-run and an advisory ttl; exit 5 with no I/O when ungranted (cb0afda).
- **acp:** add `jai_faust acp connect [--request <file>]` — the second EXECUTION half, a single bounded JSON-RPC 2.0 exchange over HTTP under an `acp/<endpoint-hash>` machine grant; a hand-rolled client with no new dependency; named exit-4 failure codes (`acp_unreachable`, `acp_timeout`, `acp_protocol_error`, `acp_rpc_error`); the stdio connector spawning is recorded as an open loop (b064543).
- **audit:** add the U6 run-receipt execution events — kind, capability, fingerprint, verdict, grant_state and timestamp in the existing append-only audit stream for launch, memory and acp; fail-open with shared rotation; pre-commit and pre-push stay silent (61c6eab).

### Fixed

- **acp:** make the capability display and the grant paths match the gate exactly — non-http(s) acp endpoints emit no capability and are not grantable (dbca579, 50d1da4).

### Tests

- **memory:** pin the verifier-probed regression cases — expired grant, gate/grant fingerprint equality, atomic fail-closed and ttl (b137862).
- **suite:** pin the execution capability fingerprint equality with the gate (6cecd3a).

### Changed

- **ci:** re-baseline the doc-refs lock (github-oidc 4653abb4, github-attestations 192087d7) and pin `permissions: contents: read` in the CI workflow (fc08985).

### Docs

- **docs:** README doc-refs paragraph and capability-map legend; optional documentation-only `why` on SuiteCase with 8 rm-destructive-target corpus annotations (a5b61fb).

---

## [1.4.0] - 2026-12-22

### Added

- **guard:** add the `--batch` JSONL mode to the pre-tool stage — one faust/v1 verdict line per input line, byte-identical to single mode, aggregated exit, malformed lines fail closed (3119058).
- **audit:** add the append-only JSONL audit log for guard verdicts — one event per judged line, sha256 fingerprints instead of raw command text, deterministic rotation, fail-open writes that never change a verdict (462ca21).
- **manifest:** add the restrict-only `agent_profile` surface — `deny_paths`, `deny_commands`, `deny_classes` and `why`; a profile only adds restrictions and never grants (03ee31e).

### Tests

- **guard:** pin the batch/single-mode trim parity and the audit pre-commit scope boundary (f9db91f, ff87d02).

### Docs

- **show:** document `--routes` and the minified JSON face in the SPEC 4.3 row (b0b6fec).

---

## [1.3.0] - 2026-12-22

### Added

- **manifest:** add the declarative `budgets` group — `max_tokens`, `max_commands`, `max_wall_seconds`, `max_writes_bytes`; declared knowledge, never enforced by jai_faust (5e436c6, e265e68).
- **manifest:** add intelligent trigger `match` (`substring|regex|glob`) on `prompts[]` and the auto-injectable `procedures[]` surface, carried by `show`, `session`, `plan` and the delivery blocks (a08afb4, 2d5b923).
- **manifest:** add the declarative `hooks` surface (`pre_commit`, `pre_push`, `ci`) and the read-only `hooks emit` generator; jai_faust never executes a hook (55a2dfa, 4068686).
- **cli:** add the read-only non-resident companion `agent` command — install/config guidance, the companion banner and a suggested-config fragment derived from the manifest (9001721, bbe5c24, 3335b21).
- **manifest:** add the declarative `harness` stage surface — deterministic and probabilistic stages as config; declared only, never executed (e7280fa).
- **manifest:** add the declarative `acp` connector surface — an Agent Client Protocol v1 declaration; declared only, never connects (2f42ab3).
- **manifest:** add the declarative `memory` protocol surface — a configurable memory pointer; declared only, never reads or writes memory (7a5cb9c).

### Fixed

- **guard:** deny force-push via `+refspec` and branch deletion via push — the always-blocked tier now also denies forced updates via `+refspec` (entry `git-push-force-refspec`) and push-based branch deletion via `--delete` or empty-source `:dst` refspec (entry `git-push-branch-delete`); `--force-with-lease` and plain refspec/tag pushes stay allowed (a3a1b30).

### Changed

- **docs:** refresh the bench records (n=12, provision and judge-leg flows), simplify the README and correct the red-team corpus count.

---

## [1.2.3] - 2026-12-20

### Changed

- **docs:** publish the audit and spec documentation to the repository.

---

## [1.2.2] - 2026-12-20

### Fixed

- **ci:** harden doc-refs validation and artifact handling.

---

## [1.2.1] - 2026-12-20

### Changed

- **ci:** refresh official doc refs with a hash cache.
- **docs:** publish the internal audit summary and close the v5 shipping decision.

---

## [1.2.0] - 2026-12-20

### Added

- **session:** add ergonomic integration helpers on top of the session layer.

### Changed

- **docs:** sync the evidence flows and publish audit readiness.

---

## [1.1.2] - 2026-12-20

### Changed

- **test:** close the remaining truncation test advisories.

---

## [1.1.1] - 2026-12-20

### Changed

- **test:** derive the truncation budgets from the served slice.

---

## [1.1.0] - 2026-12-20

### Added

- **cli:** add a compact task slice to the session output.
- **release:** ship an SBOM, a keyless signature and SLSA provenance with releases.

### Fixed

- **cli:** bound the session slice budgets and pin the corpus count.
- **cli:** bound the session task slice and dedupe rendering.
- **session:** distinguish absent sections from explicitly empty ones.

### Changed

- **docs:** state the section-presence rule once.
- **docs:** document audit readiness and correct the corpus count.
- **docs:** frame declared-command checks as compliance, not outcome.
- **docs:** treat repo prompts as data and guard failures as deny.
- **test:** pin the red-team corpus count.
- **test:** pin null and explicit-empty section semantics.

---

## [1.0.0] - 2026-12-20

First public release: `jai_faust`, the machine-checkable contract layer between a
repository and any agent harness. A repo declares its needs in `jai_faust.yml`
(the pact); the machine grants capabilities explicitly, and every read command
serves a machine-readable `faust/v1` envelope. Guard is a policy decision point
(PDP), never a sandbox; the harness remains the enforcement point (PEP).

### Added

- **bench:** make the measurement harness-agnostic with `--harness` and a judge launcher.
- **cli:** add `show --routes` and `matched_route_ids` for compact contract queries.
- **cli:** add the thin `session` command over the integration layer.
- **session:** add the decoupled integration layer library.
- **cli:** add the additive session object to `plan --json`.
- **bench:** add an opt-in provisioning measurement flow.
- **cli:** add grant-gated job execution.
- **cli:** add grant-gated agent launch.
- **manifest:** declare the agent spawn command.
- **cli:** render v5 provisioning declarations and capabilities.
- **capability:** resolve agent and job provisioning capabilities.
- **manifest:** add jobs and prompt declarations.
- **contract:** add declarative agent hints and rule composition.
- **cli:** serve a deterministic toolkit pseudo-language.
- **bench:** add an opt-in localization split to scoring.
- **cli:** report the deterministic cost of the AGENTS.md block.
- **cli:** expose declared task routes and matched triggers in JSON.
- **cli:** add draft-only boundary detection.
- **mcp:** revoke grants during a running serve session.
- **mcp:** fingerprint declared tool identities.
- **init:** install the pointer contract block.
- **cli:** label verdict provenance on read envelopes.
- **cli:** serve the contract generation on read envelopes.
- **cli:** serve a compact task-scoped digest.
- **cli:** name the real surface for a declared command entered as a subcommand.
- **plan:** embed the routed task slice with `plan --task`.
- **agents-md:** disclose the degraded-mode contract path in the block.
- **schema:** name schema skew distinctly with a contract generation marker.
- **context:** declare the repository's own task routes in `faust.yml`.
- **mcp:** serve frontmatter names and skill resources for granted skills.
- **mcp:** serve granted skills in the MCP Skills extension shape.
- **show:** name the attribution verbs in the agents-md pointer.
- **show:** name the orientation in the agents-md pointer.
- **plan:** serve an additive orientation envelope an agent can cite.
- **baseline:** measure under a content identity where no commit resolves.
- **contract:** faust declares its own `faust.yml`.
- **plan:** hand over the declared context, manifest version and capability summaries.
- **plan:** state the owner-only grant path and the invocation that exercises a grant.
- **plan:** emit the resolved environment plan for an agent landing.
- **bench:** add the land-and-consume zero-onboarding probe.
- **guard:** add a committed policy suite and the red-team corpus.
- **grant:** expire grants and split proposal from disposition.
- **contract:** declare tools and handoff, and add the pointer AGENTS.md mode.
- **context:** route task slices with a measured token budget.
- **boundaries:** add boundary classes and a git-diff check.
- **guard:** normalize the pre-tool line lexically and refuse what cannot be judged.
- **guard:** add the always-blocked tier, hardcoded in code.
- **receipt:** add `faust receipt verify`, a read-only completion-evidence check.
- **guard:** explain every denial with rule id, reason and optional why.
- **guard:** serve a deterministic pre-tool verdict over both boundary sides.
- **up:** gate declared setup validation commands behind a setup/validation grant.
- **bench:** add blind agent judges for artifact trees.
- **bench:** test an installed procedural skill without changing published flows.
- **bench:** measure route discovery as the next hypothesis.
- **check:** add one verb for the daily question, with a refusal the agent can act on.
- **bench:** measure a world that can happen.
- **bench:** measure whether an agent attributes a pre-existing failure.
- **baseline:** attribute a failing check to the tree it was handed.
- **show:** make the block the summary, so nobody pays twice.
- **bench:** give both arms the same tool, not the same luck.
- **show:** name the declared services in the block agents actually read.
- **bench:** measure a second flow, the declared service.
- **bench:** run the agent under test as a real arm.
- **bench:** run both arms through an external agent and print the table.
- **bench:** score cold-build-test artifacts against deterministic checks.
- Complete the S11 documentation and smoke coverage.
- Add the `check_input` output-liveness gate, closing false-success services.
- Add optional `registry_signature` verification, fail-closed at parse time.
- Add setup and verification sections consumed by `up` and `suite check`.
- Add `init --pack` language scaffolds with marker validation.
- Add the `guard --hook` generator for git pre-commit and CI intake.
- Add the grant boundary and `mcp serve` with SDK and fail-closed drift checks.
- Add `suite plan/check/lock/apply` with a deterministic capability lockfile.
- Add guard advisory boundary checks for pre-commit and pre-push.
- Add the `up/down/status` runtime with pidfiles, fingerprints and readiness probes.
- Add `add/edit/rm` atomic manifest mutations with `short_changed` handling.
- Add `scan` with a central index cache and uniqueness codes.
- Add `init` with an atomic writer and idempotent AGENTS.md block install.
- Add `schema --json` serving the contract and the `jai_faust.yml` JSON Schema.
- Add `ls` and `show` with `--json` and the `--agents-md` delivery block.
- Implement `validate` with the strict manifest core and the `faust/v1` envelope.
- Seed the faust contract.

### Fixed

- **release:** propagate render failures; make install atomic with retries and offline tests.
- **bench:** apply the judge deadline on the default path, fail on stdout truncation, kill the process group.
- **bench:** bound the judge launcher and reject judge-only flags on other commands.
- **cli:** close review advisory findings and share the route matching rule.
- **bench:** credit explicit exit captures in provisioning checks.
- **cli:** harden declared text rendering in `show`.
- **cli:** compose specific rules and carry incomparable remediation.
- **cli/bench:** resolve bare `PI_BIN` via PATH and gate the corrective message on full validation.
- **bench:** verify `PI_BIN` exists and search the injected PATH.
- **bench:** resolve `pi` from PATH in the judge path too.
- **bench:** resolve `pi` from PATH when `PI_BIN` is unset.
- **check:** name both continuations after the base is registered.
- **refusals:** capability refusals carry no runnable grant; SPEC 4.2 tells the truth.
- **grants:** make every grants-mode refusal self-describing.
- **bench:** credit composed expansion lines in the landing probe.
- **bench:** credit piped expansions and supervisor evidence in the landing probe.
- **suite:** classify grants load errors as `config_invalid`.
- **schema:** align the guard description with the served limits.
- **guard:** tell the truth about the hardcoded tier in pre-tool verdicts.
- **schema:** register `guard_suite_mismatch` and pin `guard --suite` goldens.
- **mcp:** name the true cause of grant refusals.
- **guard:** unwrap every declared carrier and refuse escaped quotes.
- **guard:** fail closed when a carrier nested inside a carrier cannot be unwrapped.
- **cli:** emit an empty `warnings` array on every JSON envelope.
- **guard:** close the escapes two blind judges found.
- **bench:** credit attribution only when the verdict was captured.
- **bench:** credit the instrument when it ran the declared checks.
- **bench:** let the instrument credit the verb it was built for.
- **baseline:** stop the tool saying more than it measured.
- **baseline:** make the contract true where an independent verifier found it false.
- **bench:** make the prepend variable carry what its name promises.
- **bench:** the service flow checks the same declared boundary.
- **bench:** check the boundary the contract declares, not a subset of it.
- **bench:** make a flow's ground truth follow the contract it measures.
- **bench:** sample readiness while the run happens, not after it.
- **service:** stop the whole group faust started, not just its leader.
- **schema:** describe readiness the way manifests actually write it.
- **bench:** see the reads an agent performs through bash.
- **bench:** close the three findings the review left open.
- **bench:** make the deterministic checks measure what they claim.

### Changed

- **docs:** scope multi-harness measurement to third parties, not a project roadmap item.
- **docs:** adopt the Apache 2.0-NC license.
- **docs:** position as a governance layer and state measured evidence honestly.
- **docs:** sync the README with the session surface and the gate wiring.
- **docs:** add the public security model and threat model.
- **docs:** rewrite the README as the agent-contract front door.
- **docs:** publish a minimal repository surface.
- **docs:** record the measured provision-agent flow.
- **docs:** authorize the v5 provisioning contract in SPEC.
- **docs:** make the promo brief version-agnostic.
- **docs:** keep one definitive top-quality promo version.
- **docs:** add a dated 2026-12-19 main cut.
- **docs:** publish the fresh land-and-consume n=6 batch.
- **docs:** refresh and simplify the repository guide.
- **docs:** map agent standards to the faust vocabulary.
- **docs:** record the accessibility land-and-consume n=6 batch.
- **docs:** scope the degraded-line prohibition to the degraded line.
- **docs:** correct the §6.1 import rule for `internal/validate`.
- **docs:** pin the §6.1 layout to the real internal tree.
- **docs:** ship the v4 promo (the orientation) and remove the old cuts.
- **docs:** state the MCP revocation limit truthfully and pin the snapshot.
- **docs:** repair the stale SPEC citations for good.
- **docs:** ship the v3 promo (the pact) and archive v2.
- **docs:** publish the post-identity land-and-consume batch at n=12.
- **docs:** keep the 30s promo video and its run records in the repo.
- **docs:** bring the README to the current product and simplify it.
- **docs:** re-anchor the SPEC citations after the larger-n blocks.
- **docs:** publish the services-up-status larger-n batch.
- **docs:** publish the route-discovery larger-n batch and fix the landing quote.
- **docs:** commit the promotion inbox over the research corpus.
- **docs:** record the falsifier status and repair every stale citation.
- **docs:** publish the cold-build-test larger-n batch.
- **docs:** publish the larger-n landing batch honestly.
- **docs:** record the agentic baseline patterns and the resolved plan pipeline.
- **docs:** publish the out-of-sample land-and-consume batch.
- **docs:** publish the land-and-consume measurement honestly.
- **docs:** record the agent-env standard brainstorming and probe design.
- **docs:** publish the blind judge leg results.
- **docs:** publish the route-discovery and skill-entry measurements.
- **docs:** publish batch 4 with its honest attribution count.
- **docs:** publish flow #3 as a negative result.
- **docs:** publish the valuation report a human can read in a browser.
- **docs:** publish two flows, and read the difference between them honestly.
- **docs:** correct the published cell the stricter rule caught.
- **docs:** publish the agent model policy in AGENTS.md.
- **docs:** publish the first measurement of the cold-build-test flow.
- **docs:** point SPEC 12 evidence at `bench/runs` and record its status.
- **docs:** record the peer-evaluated agentic-flow benchmark proposal.
- **docs:** correct stale binary-existence claims in the e2e README.
- **docs:** record phase-1 research deltas in SPEC 11 and add an e2e smoke over the lab fixture.
- **docs:** rebrand as faust with MIT and fold research deltas into the contract.
- **test:** add per-shell carrier cases to the red-team corpus.
- **test:** pin fail-closed grants in the toolkit block.
- **test:** track the skill fixtures so the suite is green in a fresh clone.
- **test:** pin the skew hint to `unknown_field` and its generation agreement.
- **test:** add a direct test package for the trust core.
- **test:** give the lab a service that only the contract can start.
- **test:** add a blind A/B lab fixture for contract evidence.
- **ci:** harden the release workflow and add the release install path.
- **ci:** add a tag-triggered static binary release workflow.
- **ci:** add the build/vet/test and cross-compile workflow.
- **chore:** ignore the bench faust binary the documented build produces.
- **chore:** ignore `.DS_Store`.
- **chore:** keep agent scaffolding out of the committed tree.
- **refactor:** drop dead flag fields and share route winner selection.
- **refactor:** rename the project from faust to jai_faust.
