package faust

import (
	"reflect"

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

// ExitCode is one entry of the exit-code registry (SPEC §4).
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
// grammar of SPEC §2 invariant 4 is checked). Issues are the decode problems; a nil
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

// Validate runs the validator's semantic checks on top of strict decode:
// the required scalars, the ${VAR} grammar against the machine whitelist,
// path resolution and containment, boundaries, commands, services and the
// rest of its rule set. It is the library face of `jai_faust validate`.
func Validate(opts ValidateOptions) *ValidationResult {
	return validate.Run(opts)
}

// ResolveComposition composes m with the manifests its composition.refs name
// and returns the effective manifest: refs resolve relative to manifestPath
// (the path of the referring manifest file), later refs override earlier
// refs and the referring manifest's own members override all (nearest wins,
// lists replaced). A manifest without the section, or with an empty refs
// list, takes the identity path: the effective manifest is content-
// identical to m (no composition happens), with no issues.
// Every failure — an unreadable ref, a ref that does not parse, a cycle, a
// chain beyond CompositionMaxDepth — is returned as Issues, fail closed: no
// partial effective manifest is ever returned alongside issues.
//
// The result is ALWAYS a defensive deep copy, identity path included: the
// merge deep-copies every layer before it merges, and the identity path
// deep-copies the input itself, so the result never aliases m or any ref's
// manifest and mutating it never changes an input.
func ResolveComposition(m *Manifest, manifestPath string) (*Manifest, []Issue) {
	composed, issues := manifest.ResolveComposition(m, manifestPath)
	if composed == m {
		// Identity path (no composition.refs): the core hands back the
		// caller's own document; the facade contract is that resolution
		// always returns a defensive deep copy.
		composed = deepCopyManifest(m)
	}
	return composed, issues
}

// ResolveCompositionWithProvenance is ResolveComposition plus the provenance
// record: it returns the composed effective manifest, the per-ref provenance
// (which layer contributed which top-level member, plus the fingerprint of
// the composed document) and the issues. The resolution semantics are
// exactly ResolveComposition's — the provenance only observes the merge. A
// manifest without the section, or with an empty refs list, takes the
// identity path (content-identical result, nil provenance, no issues).
// The result is ALWAYS a defensive deep copy, identity path included —
// exactly like ResolveComposition's: it never aliases the inputs and
// mutating it never changes an input.
func ResolveCompositionWithProvenance(m *Manifest, manifestPath string) (*Manifest, *CompositionProvenance, []Issue) {
	composed, prov, issues := manifest.ResolveCompositionWithProvenance(m, manifestPath)
	if composed == m {
		// Identity path (no composition.refs): deep-copy so the result
		// never aliases the caller's document.
		composed = deepCopyManifest(m)
	}
	return composed, prov, issues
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
// empty selection is the identity: the effective manifest is content-
// identical to the base manifest (the standard), with no provenance and no
// issues.
//
// Every failure — an unknown selection, an inherits cycle, a chain beyond
// CompositionMaxDepth — is returned as Issues, fail closed: no partial
// effective manifest is ever returned alongside issues.
//
// The result is ALWAYS a defensive deep copy, identity path included: the
// merge deep-copies every layer before it merges, and the empty-selection
// path deep-copies the base manifest itself, so the result never aliases m
// or any declared profile's fragment and mutating it never changes an input.
func ResolveProfiles(m *Manifest, profiles []string) (*Manifest, []Issue) {
	composed, issues := manifest.ResolveProfiles(m, profiles)
	if composed == m {
		// Identity path (empty selection): the core hands back the
		// caller's own document; the facade contract is that resolution
		// always returns a defensive deep copy.
		composed = deepCopyManifest(m)
	}
	return composed, issues
}

// ResolveProfilesWithProvenance is ResolveProfiles plus the provenance
// record: it returns the composed effective manifest, the per-profile
// provenance (which profile contributed which top-level member, plus the
// fingerprint of the composed document) and the issues. The resolution
// semantics are exactly ResolveProfiles' — the provenance only observes the
// merge. An empty selection is the identity: content-identical result, nil
// provenance, no issues. The result is ALWAYS a defensive deep copy,
// identity path included — exactly like ResolveProfiles': it never aliases
// the inputs and mutating it never changes an input.
func ResolveProfilesWithProvenance(m *Manifest, profiles []string) (*Manifest, *CompositionProvenance, []Issue) {
	composed, prov, issues := manifest.ResolveProfilesWithProvenance(m, profiles)
	if composed == m {
		// Identity path (empty selection): deep-copy so the result
		// never aliases the caller's document.
		composed = deepCopyManifest(m)
	}
	return composed, prov, issues
}

// ResolveAgentSpecs resolves the Faust Agent Spec inheritance of a
// tooling.agents declaration list deterministically: the parent's effective
// declaration is resolved first (memoized), the child's declared fields
// override it, LIST members are replaced by the nearest layer that declares
// them and constraints compose monotonically (a child can add restrictions,
// never lift one its parent declared). The resolved declaration does not
// carry the inherits member: the link is consumed by the resolution.
// Inheritance failures (cycle, over-deep chain, unknown parent) fail closed
// at decode, before this call. There is no identity path: the resolved
// declaration list is always freshly allocated, even for an empty (or nil)
// input list — the caller's own slice is never returned.
func ResolveAgentSpecs(agents []AgentDecl) ([]AgentDecl, []Issue) {
	return manifest.ResolveAgentSpecs(agents)
}

// deepCopyManifest returns a deep copy of m: every slice, map, pointer and
// nested section is a fresh value, so the copy never aliases m. A nil
// manifest copies to nil. The copy is exhaustive by construction: it walks
// the value's dynamic type graph, and the Manifest type graph carries no
// unexported fields (the core decodes YAML into exported structs only), so
// no member can be missed. The copy preserves the nil/empty distinction of
// every slice and map, so it encodes byte-identically to its source.
func deepCopyManifest(m *Manifest) *Manifest {
	if m == nil {
		return nil
	}
	return deepCopyValue(reflect.ValueOf(m)).Interface().(*Manifest)
}

// deepCopyValue returns a deep copy of v: pointers, maps, slices and
// structs are rebuilt with copied contents, interface values are copied
// through their dynamic value, and scalars pass through unchanged (they are
// immutable). Nil pointers, maps and slices stay nil, preserving the
// nil/empty distinction the canonical encoder's omitempty relies on.
func deepCopyValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		p := reflect.New(v.Type().Elem())
		p.Elem().Set(deepCopyValue(v.Elem()))
		return p
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		out := reflect.New(v.Type()).Elem()
		out.Set(deepCopyValue(v.Elem()))
		return out
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		iter := v.MapRange()
		for iter.Next() {
			out.SetMapIndex(deepCopyValue(iter.Key()), deepCopyValue(iter.Value()))
		}
		return out
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		out := reflect.MakeSlice(v.Type(), v.Len(), v.Cap())
		for i := range v.Len() {
			out.Index(i).Set(deepCopyValue(v.Index(i)))
		}
		return out
	case reflect.Struct:
		out := reflect.New(v.Type()).Elem()
		for i := range v.NumField() {
			if out.Field(i).CanSet() {
				out.Field(i).Set(deepCopyValue(v.Field(i)))
			}
		}
		return out
	default:
		return v
	}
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

// ExitCodes returns the exit-code registry (SPEC §4): codes 0-5 never
// change meaning inside a major version and none is ever added inside 0-5.
func ExitCodes() []ExitCode {
	return schema.ExitCodes()
}
