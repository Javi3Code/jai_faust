package manifest

// The additive composition member (faust-composition-resolver T1/S1-S3): the
// optional top-level composition section {refs} declares an ordered list of
// paths to other Faust manifests, relative to the referring manifest's
// directory. The resolver composes them into the effective config that the
// session faces compute from (SPEC §13 principle 5: declarative composition —
// any Faust agent/config can join another Faust composition via explicit
// verifiable references).
//
// The member follows the established additive recipe (audit.policy,
// guard.mode): optional and omitempty, so a manifest without the section
// decodes and encodes exactly as before; the strict decoder rejects an
// unknown member under composition (unknown_field, exit 2 at every manifest
// reader, fail-closed at decode) and a non-list refs (decode_error, exit 2).
// An empty ref is decode_error: a ref is a path, and a path that is nothing
// fails closed at decode like the rest of the document.
//
// The resolver (S2), for each ref in declaration order: load, parse and
// validate that manifest — fail closed (exit 2) on any issue, the ref's own
// issues riding with the ref path named in the message. The composition rule
// is deterministic and documented here once:
//
//   - later refs override earlier refs;
//   - the referring manifest's own members override all refs (nearest wins);
//   - a member is composed as a whole from the NEAREST layer that declares
//     it: LIST members — boundaries' deny_paths/deny_commands/deny_classes/
//     protected_paths, prompts, jobs, procedures, harness stages, tooling
//     lists, services, stack — are REPLACED by that layer's list, NEVER
//     concatenated. An explicitly empty list (`key: []`) is declared and
//     wins with an empty result (the session layer's section-presence rule);
//     an absent member inherits from the next layer down.
//
// Resolution is nearest-only by decision: the chain starts at the referring
// (nearest) manifest, and a parent manifest's own composition.refs are
// intentionally not resolved, because parent manifests are the monorepo
// directory-walk mechanism — a different axis from explicit Faust→Faust
// composition (SPEC §14).
//
// A ref is resolved relative to the referring manifest's directory; `..`
// segments are allowed (monorepo composition, SPEC §3.2), and a ref that is
// not relative is joined under that directory rather than escaping it. Two
// bounds keep the graph finite: a ref resolving to a path already in the
// current resolution chain is composition_cycle (exit 2), and a chain beyond
// CompositionMaxDepth is composition_depth (exit 2). Both are path-lexical:
// the chain tracks cleaned absolute paths, not inodes.
//
// The composed effective manifest does not carry the composition member: the
// refs are consumed by the resolution. Composition is declarative knowledge
// (SPEC §13 principle 5): it never grants, never activates — no capability,
// no fingerprint beyond the manifest document the existing fingerprint
// already covers, no grant interaction, no new exit code (2 for every
// composition failure, reusing the decode/config class).

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

// CompositionMaxDepth is the documented composition depth limit: a resolution
// chain deeper than this many manifests is composition_depth (exit 2). The
// referring manifest itself is depth 1, so a chain of exactly
// CompositionMaxDepth manifests composes clean and the next link fails.
const CompositionMaxDepth = 8

// Composition is the optional top-level composition section: {refs} declares
// the ordered list of paths to other Faust manifests this manifest composes
// with, relative to the referring manifest's directory. Every member is
// optional; the absence of the section, or of refs, means no composition —
// the current behavior, byte-identical everywhere.
type Composition struct {
	Refs []string `yaml:"refs,omitempty"`
}

// CompositionSource records one layer of a composition resolution (T1/S2):
// the referring manifest itself (Role "self") or one declared ref (Role
// "ref"), and the top-level members that layer contributed to the composed
// effective manifest. A member is composed as a whole from the NEAREST layer
// that declares it, so Members lists exactly the members this layer's
// declaration survived into the result — a member a nearer layer overrode is
// credited to that nearer layer, not here. Sources are emitted in merge
// order: the refs' effective manifests in declaration order (farthest first),
// then the referring manifest itself (nearest, last — it overrides all).
type CompositionSource struct {
	// Role is "self" for the referring manifest or "ref" for a declared ref.
	Role string `json:"role"`
	// Ref is the declared ref string exactly as composition.refs names it;
	// empty for the referring manifest itself.
	Ref string `json:"ref"`
	// Path is the resolved absolute path of the layer's manifest file.
	Path string `json:"path"`
	// Members are the top-level member names (the canonical YAML keys) this
	// layer contributed, sorted; an empty slice (never nil) when the layer
	// contributed nothing that survived.
	Members []string `json:"members"`
}

// CompositionProvenance is the per-ref provenance record of a composition
// resolution (T1/S2) plus the fingerprint of the composed effective manifest:
// which layer contributed which top-level member, and the sha256 of the
// composed document's canonical Faust YAML encoding. It is the additive
// observability of the resolution — the resolution semantics (nearest-wins,
// list replacement, cycle detection, depth bound) are unchanged by it.
type CompositionProvenance struct {
	// Fingerprint is "sha256:" + the hex SHA-256 of the canonical Faust YAML
	// encoding (Encode) of the composed effective manifest: the same composed
	// document always yields the same digest, a different one a different
	// digest. It is the identity of the composed result, not of any single
	// ref.
	Fingerprint string `json:"fingerprint"`
	// Sources are the contributing layers in merge order (refs in declaration
	// order, then the referring manifest itself); never nil.
	Sources []CompositionSource `json:"sources"`
	// Profiles is the additive profiles-resolution record (faust-profiles
	// T2): one entry per SELECTED profile, in selection order (the merge
	// order), recording which top-level members that profile's fragment
	// contributed to the composed effective manifest (the nearest layer that
	// declares a member wins). Nil for composition resolutions — the key is
	// absent from their JSON (additive-only: existing consumers are
	// unchanged).
	Profiles []ProfileSource `json:"profiles,omitempty"`
}

// validateComposition fails closed at decode time like the rest of the
// document: a ref that is the empty string is decode_error, reported as an
// Issue so every manifest reader (validate, show, guard, …) exits 2 on it.
// An absent section or an empty refs list is the default (no composition)
// and reports nothing. The member types (a list of strings) and the closed
// member set are enforced by the strict decoder itself.
func validateComposition(c *Composition) []Issue {
	if c == nil {
		return nil
	}
	var issues []Issue
	for i, ref := range c.Refs {
		if ref == "" {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: fmt.Sprintf("composition.refs[%d] must not be empty: a ref is a path to a Faust manifest", i),
				Field:   fmt.Sprintf("composition.refs[%d]", i),
			})
		}
	}
	return issues
}

// ResolveComposition composes m with the manifests its composition.refs name
// and returns the effective manifest the session faces compute from.
// manifestPath is the path of the referring manifest file: refs resolve
// relative to its directory, and its own path seeds the cycle-detection
// chain (a ref resolving to it is composition_cycle).
//
// A manifest without the section, or with an empty refs list, is returned
// unchanged (identity, no issues): the member is additive and absent is the
// byte-identical default. Every failure — an unreadable ref, a ref that does
// not parse, a cycle, a chain beyond CompositionMaxDepth — is returned as
// Issues (exit 2 at every manifest reader), fail closed: no partial
// effective manifest is ever returned alongside issues.
func ResolveComposition(m *Manifest, manifestPath string) (*Manifest, []Issue) {
	composed, _, issues := ResolveCompositionWithProvenance(m, manifestPath)
	return composed, issues
}

// ResolveCompositionWithProvenance is ResolveComposition plus the provenance
// (T1/S2): it returns the composed effective manifest, the per-ref provenance
// record (which layer contributed which top-level member, plus the fingerprint
// of the composed document) and the issues. The resolution semantics are
// exactly ResolveComposition's — nearest-wins, list replacement, cycle
// detection and the depth bound are unchanged; the provenance only observes
// the merge.
//
// A manifest without the section, or with an empty refs list, is returned
// unchanged with a nil provenance (identity, no issues): the member is
// additive and absent is the byte-identical default. Every failure is returned
// as Issues (exit 2 at every manifest reader), fail closed: no partial
// effective manifest is ever returned alongside issues.
func ResolveCompositionWithProvenance(m *Manifest, manifestPath string) (*Manifest, *CompositionProvenance, []Issue) {
	if m == nil {
		return nil, nil, []Issue{{Code: "decode_error", Message: "composition: manifest is nil"}}
	}
	if m.Composition == nil || len(m.Composition.Refs) == 0 {
		return m, nil, nil
	}
	absPath, err := filepath.Abs(manifestPath)
	if err != nil {
		return nil, nil, []Issue{{
			Code:    "decode_error",
			Message: fmt.Sprintf("composition: cannot resolve the referring manifest path %s: %v", manifestPath, err),
		}}
	}
	return composeManifestTracked(m, absPath, []string{absPath}, 1)
}

// ComposedFingerprint returns the fingerprint of the composed effective
// manifest m (T1/S2): "sha256:" + the hex SHA-256 of m's canonical Faust YAML
// encoding (Encode — stable key order, no timestamps). It is a pure function
// of the composed document: the same document always yields the same digest,
// and the digest is stable across re-encodes and re-parses of the document
// (the round-trip the composed-result re-emission relies on).
func ComposedFingerprint(m *Manifest) (string, error) {
	data, err := Encode(m)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// compositionLayer is one layer of a resolution: the manifest merged into the
// effective config, the declared ref string that named it ("" for the
// referring manifest itself) and its resolved absolute path. The layer list is
// the merge order: the refs' effective manifests in declaration order
// (farthest first), then the referring manifest (nearest, last).
type compositionLayer struct {
	m    *Manifest
	ref  string
	path string
}

// composeManifestTracked resolves m's refs (m carries a non-empty
// composition.refs) and merges them: layers farthest-first are the refs'
// effective manifests in declaration order (later refs override earlier refs),
// then m's own members override all (nearest wins). chain holds the cleaned
// absolute paths already in the resolution chain (seeded with m's own path);
// depth is m's depth in the chain (the referring manifest is 1).
//
// Alongside the composed manifest it returns the provenance record (T1/S2):
// which layer contributed which top-level member, plus the fingerprint of the
// composed document. The merge semantics are exactly the resolver's — the
// provenance only observes which layer's declaration of each member survived.
func composeManifestTracked(m *Manifest, absPath string, chain []string, depth int) (*Manifest, *CompositionProvenance, []Issue) {
	base := filepath.Dir(absPath)
	layers := make([]compositionLayer, 0, len(m.Composition.Refs))
	for i, ref := range m.Composition.Refs {
		field := fmt.Sprintf("composition.refs[%d]", i)
		// A ref is resolved relative to the referring manifest's directory;
		// an absolute-looking ref is joined under it, never escapes it.
		absRef, err := filepath.Abs(filepath.Join(base, ref))
		if err != nil {
			return nil, nil, []Issue{{
				Code:    "decode_error",
				Message: fmt.Sprintf("composition ref %q: cannot resolve path: %v", ref, err),
				Field:   field,
			}}
		}
		// Cycle: a ref resolving to a path already in the current chain.
		for _, seen := range chain {
			if seen == absRef {
				return nil, nil, []Issue{{
					Code:    "composition_cycle",
					Message: fmt.Sprintf("composition ref %q resolves to %s, which is already in the resolution chain", ref, absRef),
					Field:   field,
				}}
			}
		}
		// Depth limit: the chain may not grow beyond CompositionMaxDepth.
		if depth+1 > CompositionMaxDepth {
			return nil, nil, []Issue{{
				Code:    "composition_depth",
				Message: fmt.Sprintf("composition chain exceeds the depth limit of %d at ref %q", CompositionMaxDepth, ref),
				Field:   field,
			}}
		}
		data, rerr := os.ReadFile(absRef)
		if rerr != nil {
			return nil, nil, []Issue{{
				Code:    "decode_error",
				Message: fmt.Sprintf("composition ref %q (%s): cannot read: %v", ref, absRef, rerr),
				Field:   field,
			}}
		}
		refM, issues := Parse(data)
		if len(issues) > 0 {
			// Fail closed: the ref's own issues ride, with the ref named.
			for _, iss := range issues {
				iss.Message = fmt.Sprintf("composition ref %q (%s): %s", ref, absRef, iss.Message)
			}
			return nil, nil, issues
		}
		// Transitive composition: the ref's own refs resolve relative to the
		// ref's directory, under the same chain and depth budget. The
		// transitive provenance is internal to the ref's effective manifest:
		// at this level the DIRECT ref is the layer that contributed its
		// members, so the transitive record is discarded here.
		if refM.Composition != nil && len(refM.Composition.Refs) > 0 {
			refM, _, issues = composeManifestTracked(refM, absRef, append(chain, absRef), depth+1)
			if len(issues) > 0 {
				return nil, nil, issues
			}
		}
		layers = append(layers, compositionLayer{m: refM, ref: ref, path: absRef})
	}

	// Merge: the refs' effective manifests in declaration order (later refs
	// override earlier refs), then the referring manifest's own members
	// override all (nearest wins). The composed manifest does not carry the
	// composition member: the refs are consumed by the resolution. The merge
	// records, per top-level member, the index of the layer whose declaration
	// won (the nearest layer that declares it).
	effective := &Manifest{Commands: map[string]*Command{}}
	claims := memberClaims{}
	for idx, layer := range layers {
		mergeLayerTracked(effective, layer.m, claims, idx)
	}
	selfIdx := len(layers)
	mergeLayerTracked(effective, m, claims, selfIdx)

	prov := buildCompositionProvenance(layers, absPath, claims, selfIdx)
	fp, ferr := ComposedFingerprint(effective)
	if ferr != nil {
		return nil, nil, []Issue{{
			Code:    "decode_error",
			Message: fmt.Sprintf("composition: cannot fingerprint the composed manifest: %v", ferr),
		}}
	}
	prov.Fingerprint = fp
	return effective, prov, nil
}

// buildCompositionProvenance assembles the provenance record from the merge
// claims: for each layer (refs in declaration order, then the referring
// manifest), the top-level members whose winning layer is that layer, sorted.
// Every layer appears as a source even when it contributed nothing that
// survived (Members is an empty slice, never nil), so the record is a complete
// picture of the merge order.
func buildCompositionProvenance(layers []compositionLayer, selfPath string, claims memberClaims, selfIdx int) *CompositionProvenance {
	membersByLayer := make(map[string][]string, len(claims))
	for member, idx := range claims {
		key := strconv.Itoa(idx)
		membersByLayer[key] = append(membersByLayer[key], member)
	}
	sources := make([]CompositionSource, 0, len(layers)+1)
	for i, layer := range layers {
		members := membersByLayer[strconv.Itoa(i)]
		sort.Strings(members)
		sources = append(sources, CompositionSource{
			Role:    "ref",
			Ref:     layer.ref,
			Path:    layer.path,
			Members: nonNilStrings(members),
		})
	}
	selfMembers := membersByLayer[strconv.Itoa(selfIdx)]
	sort.Strings(selfMembers)
	sources = append(sources, CompositionSource{
		Role:    "self",
		Ref:     "",
		Path:    selfPath,
		Members: nonNilStrings(selfMembers),
	})
	return &CompositionProvenance{Sources: sources}
}

// nonNilStrings returns s, or an empty non-nil slice when s is nil — the JSON
// faces serialize an empty array, never null.
func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// memberClaims maps a top-level member name (its canonical YAML key) to the
// index of the layer whose declaration of it won the merge (the nearest layer
// that declares it). It is the provenance's single source of truth: the merge
// records a claim exactly when it sets the member from the layer.
type memberClaims map[string]int

// mergeLayerTracked merges src's declared members into dst: every member dst
// takes comes from the nearest layer that declares it (dst is merged
// farthest-first, so a later merge always overrides the earlier one). A member
// is declared when it is present in the decoded manifest: a non-nil pointer
// section, a non-nil list (an explicitly empty list is declared and wins with
// an empty result — the session layer's section-presence rule), a non-empty
// map or a non-zero scalar. LIST members are REPLACED wholesale by the nearest
// layer that declares them, never concatenated; a section is composed as a
// whole from the one layer that declares it. Values are shared, not copied: the
// composed manifest is read-only downstream.
//
// When claims is non-nil, it records for each member it sets the index of the
// layer (layer) whose declaration won. The claim is recorded
// in the same branch that sets the member, so the provenance can never drift
// from the merge: a member is credited to the one layer whose declaration
// survived, which is exactly the layer that set it last (merge order is
// farthest-first, so the last setter is the nearest layer that declares it).
func mergeLayerTracked(dst, src *Manifest, claims memberClaims, layer int) {
	claim := func(name string) {
		if claims != nil {
			claims[name] = layer
		}
	}
	if src.Version != 0 {
		dst.Version = src.Version
		claim("version")
	}
	if src.Name != "" {
		dst.Name = src.Name
		claim("name")
	}
	if src.Short != "" {
		dst.Short = src.Short
		claim("short")
	}
	if src.Purpose != "" {
		dst.Purpose = src.Purpose
		claim("purpose")
	}
	if src.Path != "" {
		dst.Path = src.Path
		claim("path")
	}
	if src.Stack != nil {
		dst.Stack = src.Stack
		claim("stack")
	}
	if len(src.Commands) > 0 {
		dst.Commands = src.Commands
		claim("commands")
	}
	if src.Services != nil {
		dst.Services = src.Services
		claim("services")
	}
	if src.Boundaries != nil {
		dst.Boundaries = src.Boundaries
		claim("boundaries")
	}
	if src.Tooling != nil {
		dst.Tooling = src.Tooling
		claim("tooling")
	}
	if src.Tools != nil {
		dst.Tools = src.Tools
		claim("tools")
	}
	if src.Handoff != nil {
		dst.Handoff = src.Handoff
		claim("handoff")
	}
	if src.Context != nil {
		dst.Context = src.Context
		claim("context")
	}
	if src.Prompts != nil {
		dst.Prompts = src.Prompts
		claim("prompts")
	}
	if src.Jobs != nil {
		dst.Jobs = src.Jobs
		claim("jobs")
	}
	if src.Procedures != nil {
		dst.Procedures = src.Procedures
		claim("procedures")
	}
	if src.Hooks != nil {
		dst.Hooks = src.Hooks
		claim("hooks")
	}
	if src.Harness != nil {
		dst.Harness = src.Harness
		claim("harness")
	}
	if src.ACP != nil {
		dst.ACP = src.ACP
		claim("acp")
	}
	if src.Memory != nil {
		dst.Memory = src.Memory
		claim("memory")
	}
	if src.Setup != nil {
		dst.Setup = src.Setup
		claim("setup")
	}
	if src.Verification != nil {
		dst.Verification = src.Verification
		claim("verification")
	}
	if src.Budgets != nil {
		dst.Budgets = src.Budgets
		claim("budgets")
	}
	if src.AgentProfile != nil {
		dst.AgentProfile = src.AgentProfile
		claim("agent_profile")
	}
	if src.Audit != nil {
		dst.Audit = src.Audit
		claim("audit")
	}
	if src.Guard != nil {
		dst.Guard = src.Guard
		claim("guard")
	}
	if src.RegistrySignature != "" {
		dst.RegistrySignature = src.RegistrySignature
		claim("registry_signature")
	}
}
