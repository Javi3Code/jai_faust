// Package faust is the public, importable library surface of the Faust
// standard (T5, S3+S4 of odd/tasks/faust-external-review-consolidation.md):
// the parser, validator, resolver and composer of the core (internal/manifest,
// internal/validate, internal/schema) behind one curated, documented API that
// any consumer can import without knowing the internals.
//
// The core is runtime-independent; this package is its library face. It
// wraps and re-exports the existing exported core API — it never
// reimplements resolution, validation or schema logic — so a consumer that
// imports this package observes exactly the behavior the jai_faust binary
// implements.
//
// # Experimental status (user decision, 2026-12-23)
//
// This package is EXPERIMENTAL. "Experimental" means the member set may
// grow and the design may be refined without notice; it does not mean the
// existing surface can be broken. The two statements cohere by scope:
//
//   - Additive-only (§15.6) governs the shape of the API within a major
//     version: no exported member here is removed, renamed, re-signatured
//     or semantically reinterpreted inside a major version. That rule
//     binds experimental members too (SPEC §15.6, docs/ai/CORE-BOUNDARY.md).
//   - "Experimental" governs everything else: new members may be added at
//     any time, the facade's shape and coverage may be refined, and no
//     stability guarantee attaches to the package as a whole until it
//     proves a full release cycle. Consumers should not build on it as a
//     stable contract; a consumer that needs a guarantee waits for the next
//     major release.
//
// `session/` (repo root) remains the only STABLE public Go library boundary
// of jai_faust (docs/ai/CORE-BOUNDARY.md).
//
// # Stability and the additive-only contract (SPEC §15.6)
//
// Everything exported by this package is the public surface of the library
// interface, governed by the same versioning rule as every other Faust
// interface (§15.6): within a major version the surface is ADDITIVE-ONLY.
// New functions, new type aliases and new constants may be added;
// existing identifiers are never removed, renamed, re-signatured or
// semantically changed inside a major version. A breaking change requires a
// new major version and a SPEC revision first.
//
// The exact surface is pinned by the contract test in this package
// (api_contract_test.go): its golden list is the public contract, and any
// drift fails the test instead of silently breaking consumers.
//
// # What is exposed
//
//   - Manifest parsing and encoding: ParseManifest, EncodeManifest (the
//     strict decoder and the canonical encoder of internal/manifest).
//   - Validation: Validate (the SPEC §3.5 invariant checks of
//     internal/validate on top of strict decode).
//   - Composition: ResolveComposition and
//     ResolveCompositionWithProvenance (deterministic composition with cycle
//     detection, depth bound and per-member provenance) and
//     ComposedFingerprint (the sha256 identity of a composed document). The
//     composed result is a defensive deep copy: it never aliases the input
//     manifests, so mutating it never changes them.
//   - Agent specs (Faust Agent Spec): ResolveAgentSpecs, the deterministic
//     inheritance resolution of tooling.agents declarations.
//   - The served contract: Contract, ContractGeneration and ExitCodes over
//     internal/schema — the command tree, the exit-code and error-code
//     registries, the manifest and receipt JSON Schemas and the computed
//     contract-generation identifier.
//
// The data types (Manifest, Issue, AgentDecl, CompositionProvenance,
// CompositionSource, AgentProfile, ContractDocument, ExitCode,
// ValidateOptions, ValidationResult) are type ALIASES of the core types:
// identity is preserved, so values cross the facade in both directions and
// the JSON shapes stay exactly the core's.
//
// # Bounds
//
// This package is declarative knowledge only, like the core it exposes: it
// parses, validates, resolves, composes and serves contracts. It never
// executes, never spawns, never grants and never activates (SPEC §9
// invariants 6-7, 9); the runtime (launch, jobs, processes) is a separate,
// optional consumer of the same standard (S5).
package faust
