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
	"fmt"
	"os"
	"path/filepath"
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
	if m == nil {
		return nil, []Issue{{Code: "decode_error", Message: "composition: manifest is nil"}}
	}
	if m.Composition == nil || len(m.Composition.Refs) == 0 {
		return m, nil
	}
	absPath, err := filepath.Abs(manifestPath)
	if err != nil {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: fmt.Sprintf("composition: cannot resolve the referring manifest path %s: %v", manifestPath, err),
		}}
	}
	return composeManifest(m, absPath, []string{absPath}, 1)
}

// composeManifest resolves m's refs (m carries a non-empty composition.refs)
// and merges them: layers farthest-first are the refs' effective manifests in
// declaration order (later refs override earlier refs), then m's own members
// override all (nearest wins). chain holds the cleaned absolute paths already
// in the resolution chain (seeded with m's own path); depth is m's depth in
// the chain (the referring manifest is 1).
func composeManifest(m *Manifest, absPath string, chain []string, depth int) (*Manifest, []Issue) {
	base := filepath.Dir(absPath)
	layers := make([]*Manifest, 0, len(m.Composition.Refs))
	for i, ref := range m.Composition.Refs {
		field := fmt.Sprintf("composition.refs[%d]", i)
		// A ref is resolved relative to the referring manifest's directory;
		// an absolute-looking ref is joined under it, never escapes it.
		absRef, err := filepath.Abs(filepath.Join(base, ref))
		if err != nil {
			return nil, []Issue{{
				Code:    "decode_error",
				Message: fmt.Sprintf("composition ref %q: cannot resolve path: %v", ref, err),
				Field:   field,
			}}
		}
		// Cycle: a ref resolving to a path already in the current chain.
		for _, seen := range chain {
			if seen == absRef {
				return nil, []Issue{{
					Code:    "composition_cycle",
					Message: fmt.Sprintf("composition ref %q resolves to %s, which is already in the resolution chain", ref, absRef),
					Field:   field,
				}}
			}
		}
		// Depth limit: the chain may not grow beyond CompositionMaxDepth.
		if depth+1 > CompositionMaxDepth {
			return nil, []Issue{{
				Code:    "composition_depth",
				Message: fmt.Sprintf("composition chain exceeds the depth limit of %d at ref %q", CompositionMaxDepth, ref),
				Field:   field,
			}}
		}
		data, rerr := os.ReadFile(absRef)
		if rerr != nil {
			return nil, []Issue{{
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
			return nil, issues
		}
		// Transitive composition: the ref's own refs resolve relative to the
		// ref's directory, under the same chain and depth budget.
		if refM.Composition != nil && len(refM.Composition.Refs) > 0 {
			refM, issues = composeManifest(refM, absRef, append(chain, absRef), depth+1)
			if len(issues) > 0 {
				return nil, issues
			}
		}
		layers = append(layers, refM)
	}

	// Merge: the refs' effective manifests in declaration order (later refs
	// override earlier refs), then the referring manifest's own members
	// override all (nearest wins). The composed manifest does not carry the
	// composition member: the refs are consumed by the resolution.
	effective := &Manifest{Commands: map[string]*Command{}}
	for _, layer := range layers {
		mergeLayer(effective, layer)
	}
	mergeLayer(effective, m)
	return effective, nil
}

// mergeLayer merges src's declared members into dst: every member dst takes
// comes from the nearest layer that declares it (dst is merged farthest-first,
// so a later merge always overrides the earlier one). A member is declared
// when it is present in the decoded manifest: a non-nil pointer section, a
// non-nil list (an explicitly empty list is declared and wins with an empty
// result — the session layer's section-presence rule), a non-empty map or a
// non-zero scalar. LIST members are REPLACED wholesale by the nearest layer
// that declares them, never concatenated; a section is composed as a whole
// from the one layer that declares it. Values are shared, not copied: the
// composed manifest is read-only downstream.
func mergeLayer(dst, src *Manifest) {
	if src.Version != 0 {
		dst.Version = src.Version
	}
	if src.Name != "" {
		dst.Name = src.Name
	}
	if src.Short != "" {
		dst.Short = src.Short
	}
	if src.Purpose != "" {
		dst.Purpose = src.Purpose
	}
	if src.Path != "" {
		dst.Path = src.Path
	}
	if src.Stack != nil {
		dst.Stack = src.Stack
	}
	if len(src.Commands) > 0 {
		dst.Commands = src.Commands
	}
	if src.Services != nil {
		dst.Services = src.Services
	}
	if src.Boundaries != nil {
		dst.Boundaries = src.Boundaries
	}
	if src.Tooling != nil {
		dst.Tooling = src.Tooling
	}
	if src.Tools != nil {
		dst.Tools = src.Tools
	}
	if src.Handoff != nil {
		dst.Handoff = src.Handoff
	}
	if src.Context != nil {
		dst.Context = src.Context
	}
	if src.Prompts != nil {
		dst.Prompts = src.Prompts
	}
	if src.Jobs != nil {
		dst.Jobs = src.Jobs
	}
	if src.Procedures != nil {
		dst.Procedures = src.Procedures
	}
	if src.Hooks != nil {
		dst.Hooks = src.Hooks
	}
	if src.Harness != nil {
		dst.Harness = src.Harness
	}
	if src.ACP != nil {
		dst.ACP = src.ACP
	}
	if src.Memory != nil {
		dst.Memory = src.Memory
	}
	if src.Setup != nil {
		dst.Setup = src.Setup
	}
	if src.Verification != nil {
		dst.Verification = src.Verification
	}
	if src.Budgets != nil {
		dst.Budgets = src.Budgets
	}
	if src.AgentProfile != nil {
		dst.AgentProfile = src.AgentProfile
	}
	if src.Audit != nil {
		dst.Audit = src.Audit
	}
	if src.Guard != nil {
		dst.Guard = src.Guard
	}
	if src.RegistrySignature != "" {
		dst.RegistrySignature = src.RegistrySignature
	}
}
