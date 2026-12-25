package faust

import (
	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/schema"
	"github.com/Javi3Code/jai_faust/internal/validate"
)

// The data types of the surface are type aliases of the core types: identity
// is preserved, so values cross the facade in both directions and the JSON
// shapes stay exactly the core's. The functions below wrap the exported core
// API one-to-one — no logic is reimplemented here.

// Manifest is the decoded jai_faust.yml document (the core data model).
type Manifest = manifest.Manifest

// Issue is one decode, grammar or invariant problem reported by the parser
// or the validator: a stable code, a message and the manifest field path
// when known.
type Issue = manifest.Issue

// ValidateOptions are the inputs of Validate: ManifestPath (empty means the
// default jai_faust.yml), Strict and ConfigPath (the machine config carrying
// the ${VAR} whitelist; empty means the machine default).
type ValidateOptions = validate.Options

// ValidationResult is the outcome of Validate: whether the manifest was
// found, its path, the decoded manifest and the violations and warnings.
type ValidationResult = validate.Result

// CompositionProvenance is the per-ref provenance record of a composition
// resolution plus the fingerprint of the composed effective manifest: which
// layer contributed which top-level member, and the sha256 identity of the
// composed document.
type CompositionProvenance = manifest.CompositionProvenance

// CompositionSource is one contributing layer of a composition resolution:
// its role ("ref" or "self"), the declared ref string, the resolved absolute
// path and the top-level members it contributed.
type CompositionSource = manifest.CompositionSource

// ProfileSource records one selected profile's contribution to a profile
// resolution: the profile name, its declared inherits (declaration order)
// and the top-level member names (the canonical YAML keys) the profile's
// effective fragment contributed to the composed effective manifest, sorted.
// Sources are emitted in selection order (the merge order).
type ProfileSource = manifest.ProfileSource

// AgentDecl is one tooling.agents declaration, carrying the Faust Agent Spec
// surface: identity (ID, Version, Description), Capabilities, References,
// Constraints (the restrict-only deny model) and Inherits (the parent agent
// reference).
type AgentDecl = manifest.AgentDecl

// AgentProfile is the restrict-only constraint profile reused by agent
// declarations (the agent_profile deny model): DenyPaths, DenyCommands,
// DenyClasses and Why.
type AgentProfile = manifest.AgentProfile

// ContractDocument is the served contract document: the command tree, the
// exit-code and error-code registries, the manifest and receipt JSON Schemas
// and the computed contract-generation identifier.
type ContractDocument = schema.Document

// ExitCode is one entry of the exit-code registry (SPEC §4.4).
type ExitCode = schema.ExitCode

// CompositionMaxDepth is the documented composition depth limit: the
// referring manifest is depth 1, so a chain of exactly CompositionMaxDepth
// manifests resolves clean and the next link is composition_depth.
const CompositionMaxDepth = manifest.CompositionMaxDepth

// AgentInheritMaxDepth is the documented agent-inheritance depth limit,
// consistent with CompositionMaxDepth: the inheriting agent itself is depth
// 1, so a chain of exactly AgentInheritMaxDepth agents resolves clean and
// the next link is agent_inherit_depth.
const AgentInheritMaxDepth = manifest.AgentInheritMaxDepth

// ParseManifest strictly decodes a Faust manifest document (the core parser:
// unknown fields are errors, version is enforced, the ${VAR} whitelist
// grammar of SPEC §3.4 is checked). Issues are the decode problems; a nil
// manifest with issues means the document did not decode.
func ParseManifest(data []byte) (*Manifest, []Issue) {
	return manifest.Parse(data)
}

// EncodeManifest renders a manifest back to canonical Faust YAML (stable key
// order, no timestamps): the same document always encodes byte-identically,
// which is what the composition fingerprint is computed over.
func EncodeManifest(m *Manifest) ([]byte, error) {
	return manifest.Encode(m)
}

// Validate runs the SPEC §3.5 invariant checks on top of strict decode: the
// required scalars, the ${VAR} grammar against the machine whitelist, path
// resolution and containment, boundaries, commands, services and the rest of
// the validator's rule set. It is the library face of `jai_faust validate`.
func Validate(opts ValidateOptions) *ValidationResult {
	return validate.Run(opts)
}

// ResolveComposition composes m with the manifests its composition.refs name
// and returns the effective manifest: refs resolve relative to manifestPath
// (the path of the referring manifest file), later refs override earlier
// refs and the referring manifest's own members override all (nearest wins,
// lists replaced). A manifest without the section, or with an empty refs
// list, is returned unchanged (identity) — the caller's own document.
// Every failure — an unreadable ref, a ref that does not parse, a cycle, a
// chain beyond CompositionMaxDepth — is returned as Issues, fail closed: no
// partial effective manifest is ever returned alongside issues.
//
// For a non-empty refs list the composed result is a defensive deep copy:
// the merge deep-copies every layer before it merges, so the result never
// aliases m or any ref's manifest, and mutating it never changes an input.
// The identity path stated above is the exception: it returns the caller's
// own document, so mutating that result does mutate the input.
func ResolveComposition(m *Manifest, manifestPath string) (*Manifest, []Issue) {
	return manifest.ResolveComposition(m, manifestPath)
}

// ResolveCompositionWithProvenance is ResolveComposition plus the provenance
// record: it returns the composed effective manifest, the per-ref provenance
// (which layer contributed which top-level member, plus the fingerprint of
// the composed document) and the issues. The resolution semantics are
// exactly ResolveComposition's — the provenance only observes the merge. A
// manifest without the section, or with an empty refs list, is returned
// unchanged with a nil provenance. For a non-empty refs list the composed
// result is a defensive deep copy that never aliases the inputs, exactly
// like ResolveComposition's; the identity path returns the caller's own
// document, so mutating it does mutate the input.
func ResolveCompositionWithProvenance(m *Manifest, manifestPath string) (*Manifest, *CompositionProvenance, []Issue) {
	return manifest.ResolveCompositionWithProvenance(m, manifestPath)
}

// ComposedFingerprint returns the fingerprint of the composed effective
// manifest m: "sha256:" + the hex SHA-256 of m's canonical Faust YAML
// encoding. It is a pure function of the composed document: the same
// document always yields the same digest, stable across re-encodes and
// re-parses.
func ComposedFingerprint(m *Manifest) (string, error) {
	return manifest.ComposedFingerprint(m)
}

// ResolveProfiles composes the selected profiles over the base manifest and
// returns the effective manifest the session faces compute from: profiles is
// the ordered selection of profile names (the combinatoria — later selections
// override earlier ones, last wins) and each selected profile is first
// resolved against its inherits chain (multiple inheritance: the inherited
// profiles compose in declaration order, last wins, and the profile's own
// members override all of them). The base manifest is ALWAYS the bottom
// layer: members a selected profile does not declare fall through to it. An
// empty selection is the identity — the base manifest (the standard), the
// caller's own document, no provenance, no issues.
//
// Every failure — an unknown selection, an inherits cycle, a chain beyond
// CompositionMaxDepth — is returned as Issues, fail closed: no partial
// effective manifest is ever returned alongside issues.
//
// For a non-empty selection the composed result is a defensive deep copy,
// exactly like ResolveComposition's: the merge deep-copies every layer
// before it merges, so the result never aliases m or any declared profile's
// fragment, and mutating it never changes an input. The empty-selection
// identity path is the exception stated above: it returns the caller's own
// document, so mutating that result does mutate the input.
func ResolveProfiles(m *Manifest, profiles []string) (*Manifest, []Issue) {
	return manifest.ResolveProfiles(m, profiles)
}

// ResolveProfilesWithProvenance is ResolveProfiles plus the provenance
// record: it returns the composed effective manifest, the per-profile
// provenance (which profile contributed which top-level member, plus the
// fingerprint of the composed document) and the issues. The resolution
// semantics are exactly ResolveProfiles' — the provenance only observes the
// merge. An empty selection is the identity: the base manifest is returned
// unchanged with a nil provenance. For a non-empty selection the composed
// result is a defensive deep copy that never aliases the inputs, exactly
// like ResolveProfiles'; the empty-selection identity path returns the
// caller's own document, so mutating it does mutate the input.
func ResolveProfilesWithProvenance(m *Manifest, profiles []string) (*Manifest, *CompositionProvenance, []Issue) {
	return manifest.ResolveProfilesWithProvenance(m, profiles)
}

// ResolveAgentSpecs resolves the Faust Agent Spec inheritance of a
// tooling.agents declaration list deterministically: the parent's effective
// declaration is resolved first (memoized), the child's declared fields
// override it, LIST members are replaced by the nearest layer that declares
// them and constraints compose monotonically (a child can add restrictions,
// never lift one its parent declared). The resolved declaration does not
// carry the inherits member: the link is consumed by the resolution.
// Inheritance failures (cycle, over-deep chain, unknown parent) fail closed
// at decode, before this call.
func ResolveAgentSpecs(agents []AgentDecl) ([]AgentDecl, []Issue) {
	return manifest.ResolveAgentSpecs(agents)
}

// Contract returns the whole served contract document: the command tree with
// flags and read/write class, the exit-code registry, the stable
// error/violation-code registry, the manifest and receipt JSON Schemas and
// the contract-generation identifier. Deterministic: repeated calls are
// byte-identical. It is the library face of `jai_faust schema --json`.
func Contract() ContractDocument {
	return schema.Build()
}

// ContractGeneration returns the contract-generation identifier this build
// serves — "sha256:" + the hex SHA-256 over the canonical JSON of the served
// contract — without building the full document. It is the schema-skew hint:
// a stale build can be told apart from a wrong manifest.
func ContractGeneration() string {
	return schema.ContractGeneration()
}

// ExitCodes returns the exit-code registry (SPEC §4.4): codes 0-5 never
// change meaning inside a major version and none is ever added inside 0-5.
func ExitCodes() []ExitCode {
	return schema.ExitCodes()
}
