// Package faust is the public, importable library surface of the Faust
// standard (T5, S3+S4 of the faust-external-review-consolidation work;
// context: SPEC.md §7 Composition and §8 Profiles and the CHANGELOG.md
// v1.9.0/v2.0.0 entries): the parser, validator, resolver and composer of the
// core (internal/manifest,
// internal/validate, internal/schema) behind one curated, documented API that
// any consumer can import without knowing the internals.
//
// The core is runtime-independent; this package is its library face. It
// wraps and re-exports the existing exported core API — it never
// reimplements resolution, validation or schema logic — so a consumer that
// imports this package observes exactly the behavior the jai_faust binary
// implements.
//
// # Stability: the stable public Go API of the Faust Core
//
// This package is the STABLE public Go API of the Faust Core (external
// review item 3 / Fase 3 of the faust-v2.0.0 work; the stability declaration
// is the CHANGELOG.md v2.0.0 entry). Consumers may build on it as a
// supported contract within a major version.
//
// The exported surface is pinned by the contract test in this package
// (api_contract_test.go) and evolves ADDITIVELY ONLY within a major version
// (SPEC §9): new functions, new type aliases and new constants may be
// added at any time; existing signatures, names, types and meanings never
// change inside a major version. A breaking change requires a new major
// version and a SPEC revision first.
//
// The contract test's golden list is the public contract: any drift — an
// addition not recorded in the pin, a removal, a rename or a re-signature —
// fails the test instead of silently breaking consumers.
//
// # What is exposed
//
//   - Manifest parsing and encoding: ParseManifest, EncodeManifest (the
//     strict decoder and the canonical encoder of internal/manifest).
//   - Validation: Validate (the semantic checks of internal/validate on
//     top of strict decode).
//   - Composition: ResolveComposition and
//     ResolveCompositionWithProvenance (deterministic composition with cycle
//     detection, depth bound and per-member provenance) and
//     ComposedFingerprint (the sha256 identity of a composed document). The
//     composed result is ALWAYS a defensive deep copy, identity path
//     (no selection) included: it never aliases the input manifests, so
//     mutating it never changes them.
//   - Profiles: ResolveProfiles and
//     ResolveProfilesWithProvenance (deterministic profile resolution: the
//     ordered selection composes over the base manifest, inherits chains
//     resolve with multiple inheritance, the base manifest is always the
//     bottom layer and every failure fails closed with issues). The composed
//     result is ALWAYS a defensive deep copy, identity path (empty selection)
//     included: it never aliases the input manifests, so mutating it never
//     changes them.
//   - The resolution chain: ResolveCompositionProfiles,
//     ResolveCompositionProfilesWithProvenance and
//     ResolveCompositionProfilesWithEncoding sequence the two resolvers into
//     the one deterministic chain of SPEC §7-8 — composition.refs compose
//     FIRST into the effective document under the nearest-wins semantics, and
//     only THEN is the selected profile applied OVER the composed result
//     (profile members override the composed document; the composed
//     boundaries and members survive profile selection; profile-to-profile
//     inherits resolution happens before the profile is applied). The
//     provenance carries the composed sources AND the profile contribution,
//     and the fingerprint is of the FINAL (composed + profiled) document.
//     Backward compatible: a manifest without composition.refs renders
//     byte-identically (profile over base), a manifest with refs but no
//     selection renders byte-identically; only the combination changes. The
//     result is ALWAYS a defensive deep copy on the non-identity paths,
//     exactly like the resolvers it sequences.
//   - Agent specs (Faust Agent Spec): ResolveAgentSpecs, the deterministic
//     inheritance resolution of tooling.agents declarations.
//   - The served contract: Contract, ContractGeneration and ExitCodes over
//     internal/schema — the command tree, the exit-code and error-code
//     registries, the manifest and receipt JSON Schemas and the computed
//     contract-generation identifier.
//   - Depth limits: CompositionMaxDepth and AgentInheritMaxDepth, the
//     documented composition and agent-inheritance depth limits: a chain of
//     exactly the limit resolves clean and the next link fails closed with
//     composition_depth / agent_inherit_depth.
//
// The data types (Manifest, Issue, AgentDecl, CompositionProvenance,
// CompositionSource, ProfileSource, AgentProfile, ContractDocument,
// ExitCode, ValidateOptions, ValidationResult) are type ALIASES of the core
// types: identity is preserved, so values cross the facade in both
// directions and the JSON shapes stay exactly the core's.
//
// # Bounds
//
// This package is declarative knowledge only, like the core it exposes: it
// parses, validates, resolves, composes and serves contracts. It never
// executes, never spawns, never grants and never activates (SPEC §2
// invariants 6-7, 9); the runtime (launch, jobs, processes) is a separate,
// optional consumer of the same standard (S5).
package faust
