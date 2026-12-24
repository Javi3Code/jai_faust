package manifest

// The additive profiles member (faust-profiles T1/T2, S2/S3/S6): the
// optional top-level profiles list — named faust-yaml fragments nested
// INLINE within jai_faust.yml ("faust yaml dentro de faust yaml"),
// combinable ("combinatoria"), with optional (multiple) inheritance and no
// "current"/default marker. This is a manifest schema contract change
// approved by the human decision recorded in odd/tasks/faust-profiles.md.
//
// The member follows the established additive recipe (composition,
// audit.policy, guard.mode): optional and omitempty, so a manifest without
// the section decodes and encodes exactly as before; the strict decoder
// rejects an unknown member under a profile (unknown_field, exit 2 at every
// manifest reader, fail-closed at decode) and a non-list profiles
// (decode_error, exit 2). A profile carries EVERY base faust manifest field
// inline (a full faust-yaml fragment) plus the one profile-only member
// inherits (an optional list of profile names); name is the required unique
// identity — the profile's identity, its --profile selector and its
// effective manifest name when active. version is NOT overridable per
// profile: it stays "1" at the base, and a profile declaring a version
// other than the base is decode_error (exit 2), fail-closed.
//
// The resolver (T2) selects profiles by name and composes them over the
// base manifest, REUSING the composition merge (internal/manifest/
// composition.go): nearest-wins, LIST members REPLACED wholesale (never
// concatenated), fail-closed, composition_cycle/composition_depth (exit 2).
// The base manifest is the default bottom layer (the "standard"): members a
// selected profile does not declare fall through to it. The selected
// profiles compose in selection order (combinatoria: the last one wins),
// each first resolved against its inherits chain (multiple inheritance: the
// inherited profiles compose in declaration order, last wins, and the
// profile's own members override all of them — nearest wins). Cycle
// detection and the depth bound apply to profile inheritance, reusing the
// composition codes. The composed effective manifest does not carry the
// profiles member (the selection is consumed by the resolution) nor the
// composition member (composition.refs are the file-composition resolver's
// input, a separate resolution — a profile's composition member decodes and
// round-trips but is not consumed here).
//
// Profiles never grant, never activate — the same posture as composition:
// no capability, no fingerprint beyond the composed document's, no grant
// interaction, no new exit code (2 for every profile failure, reusing the
// decode/config class), no spawn. Reads never execute (invariant 9): the
// resolver is a pure function of the decoded manifest.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Profile is one entry of the optional top-level profiles list: a named
// faust-yaml fragment nested inline within the manifest. It carries every
// base faust manifest field inline (the same types and YAML keys as the
// Manifest they mirror) plus the one profile-only member Inherits. Name is
// the profile's identity: required, unique within the section, the
// --profile selector and the effective manifest name when the profile is
// active.
//
// The fields are MIRRORED, not embedded: Manifest.Commands is yaml:"-"
// (decoded by hand from the string-or-object union) and Manifest carries a
// custom MarshalYAML, so embedding would break the strict decode of the
// commands member under a profile and drag the root's encode shape into the
// fragment. The mirror keeps the strict decode (the closed member set via
// KnownFields, the hand-decoded sections via the same decoders the root
// uses) and the byte-identical absence (omitempty on the root Profiles
// member) exactly like the rest of the additive surfaces.
type Profile struct {
	// Name is the profile's identity: required, unique within the section,
	// the --profile selector and the effective manifest name when active.
	Name string `yaml:"name"`
	// Inherits names the profiles this profile inherits from (multiple
	// inheritance): each inherited profile is itself resolved (recursively)
	// first, and the inherited profiles compose in declaration order (last
	// wins). Optional: a profile may stand alone. The member is consumed by
	// the resolution and never rides into the composed effective manifest.
	Inherits []string `yaml:"inherits,omitempty"`
	// Version is the profile's declared contract version. It is NOT
	// overridable: it stays "1" at the base, and a profile declaring a
	// version other than the base is decode_error (exit 2), fail-closed.
	// Nil means the profile declares none (the base version applies).
	Version *int `yaml:"version,omitempty"`
	// The remaining members mirror the Manifest fields they compose over,
	// with the same types and YAML keys.
	Short             string              `yaml:"short,omitempty"`
	Purpose           string              `yaml:"purpose,omitempty"`
	Path              string              `yaml:"path,omitempty"`
	Stack             []string            `yaml:"stack,omitempty"`
	Commands          map[string]*Command `yaml:"-"`
	Services          []Service           `yaml:"services,omitempty"`
	Boundaries        *Boundaries         `yaml:"boundaries,omitempty"`
	Tooling           *Tooling            `yaml:"tooling,omitempty"`
	Tools             *Tools              `yaml:"tools,omitempty"`
	Handoff           *Handoff            `yaml:"handoff,omitempty"`
	Context           *Context            `yaml:"context,omitempty"`
	Prompts           []Prompt            `yaml:"prompts,omitempty"`
	Jobs              []Job               `yaml:"jobs,omitempty"`
	Procedures        []Procedure         `yaml:"procedures,omitempty"`
	Hooks             *Hooks              `yaml:"hooks,omitempty"`
	Harness           []HarnessStage      `yaml:"harness,omitempty"`
	Memory            *Memory             `yaml:"memory,omitempty"`
	ACP               *ACP                `yaml:"acp,omitempty"`
	Setup             *Setup              `yaml:"setup,omitempty"`
	Verification      *Verification       `yaml:"verification,omitempty"`
	Budgets           *Budgets            `yaml:"budgets,omitempty"`
	AgentProfile      *AgentProfile       `yaml:"agent_profile,omitempty"`
	Audit             *Audit              `yaml:"audit,omitempty"`
	Guard             *Guard              `yaml:"guard,omitempty"`
	Composition       *Composition        `yaml:"composition,omitempty"`
	RegistrySignature string              `yaml:"registry_signature,omitempty"`
}

// MarshalYAML emits the profile in the canonical field order: the profile
// identity first (name, inherits), then the base fields in the manifest's
// canonical order (manifestOut). The value receiver is deliberate: yaml.v3
// only consults a Marshaler when the encoded value's dynamic type implements
// it, and the profiles list is encoded element-wise as Profile values.
func (p Profile) MarshalYAML() (any, error) {
	return &profileOut{
		Name:              p.Name,
		Inherits:          p.Inherits,
		Version:           p.Version,
		Short:             p.Short,
		Purpose:           p.Purpose,
		Path:              p.Path,
		Stack:             p.Stack,
		Commands:          p.Commands,
		Services:          p.Services,
		Boundaries:        p.Boundaries,
		Tooling:           p.Tooling,
		Tools:             p.Tools,
		Handoff:           p.Handoff,
		Context:           p.Context,
		Prompts:           p.Prompts,
		Jobs:              p.Jobs,
		Procedures:        p.Procedures,
		Hooks:             p.Hooks,
		Harness:           p.Harness,
		Memory:            p.Memory,
		ACP:               p.ACP,
		Setup:             p.Setup,
		Verification:      p.Verification,
		Budgets:           p.Budgets,
		AgentProfile:      p.AgentProfile,
		Audit:             p.Audit,
		Guard:             p.Guard,
		Composition:       p.Composition,
		RegistrySignature: p.RegistrySignature,
	}, nil
}

// profileOut mirrors Profile for encoding with the canonical field order:
// the profile identity (name, inherits) first, then the base fields in the
// manifest's canonical order (the manifestOut order), omitempty on every
// optional field so a profile without them encodes byte-identically to what
// it encoded before.
type profileOut struct {
	Name              string              `yaml:"name"`
	Inherits          []string            `yaml:"inherits,omitempty"`
	Version           *int                `yaml:"version,omitempty"`
	Short             string              `yaml:"short,omitempty"`
	Purpose           string              `yaml:"purpose,omitempty"`
	Path              string              `yaml:"path,omitempty"`
	Stack             []string            `yaml:"stack,omitempty"`
	Commands          map[string]*Command `yaml:"commands,omitempty"`
	Services          []Service           `yaml:"services,omitempty"`
	Boundaries        *Boundaries         `yaml:"boundaries,omitempty"`
	Tooling           *Tooling            `yaml:"tooling,omitempty"`
	Tools             *Tools              `yaml:"tools,omitempty"`
	Handoff           *Handoff            `yaml:"handoff,omitempty"`
	Context           *Context            `yaml:"context,omitempty"`
	Prompts           []Prompt            `yaml:"prompts,omitempty"`
	Jobs              []Job               `yaml:"jobs,omitempty"`
	Procedures        []Procedure         `yaml:"procedures,omitempty"`
	Hooks             *Hooks              `yaml:"hooks,omitempty"`
	Harness           []HarnessStage      `yaml:"harness,omitempty"`
	Memory            *Memory             `yaml:"memory,omitempty"`
	ACP               *ACP                `yaml:"acp,omitempty"`
	Setup             *Setup              `yaml:"setup,omitempty"`
	Verification      *Verification       `yaml:"verification,omitempty"`
	Budgets           *Budgets            `yaml:"budgets,omitempty"`
	AgentProfile      *AgentProfile       `yaml:"agent_profile,omitempty"`
	Audit             *Audit              `yaml:"audit,omitempty"`
	Guard             *Guard              `yaml:"guard,omitempty"`
	Composition       *Composition        `yaml:"composition,omitempty"`
	RegistrySignature string              `yaml:"registry_signature,omitempty"`
}

// rawProfile mirrors Profile but keeps the sections the root decodes by hand
// as raw nodes (boundaries, tooling, hooks, memory, acp, agent_profile) and
// the commands values as nodes, so the string-or-object command union and
// the strict member typing the lenient struct decode cannot express are
// decoded with the SAME decoders the root uses — the profile is a full
// faust-yaml fragment, so it gets the root's strictness, not a weaker one.
type rawProfile struct {
	Name              string               `yaml:"name"`
	Inherits          []string             `yaml:"inherits,omitempty"`
	Version           *int                 `yaml:"version,omitempty"`
	Short             string               `yaml:"short,omitempty"`
	Purpose           string               `yaml:"purpose,omitempty"`
	Path              string               `yaml:"path,omitempty"`
	Stack             []string             `yaml:"stack,omitempty"`
	Commands          map[string]yaml.Node `yaml:"commands,omitempty"`
	Services          []Service            `yaml:"services,omitempty"`
	Boundaries        yaml.Node            `yaml:"boundaries"`
	Tooling           yaml.Node            `yaml:"tooling"`
	Tools             *Tools               `yaml:"tools,omitempty"`
	Handoff           *Handoff             `yaml:"handoff,omitempty"`
	Context           *Context             `yaml:"context,omitempty"`
	Prompts           []Prompt             `yaml:"prompts,omitempty"`
	Jobs              []Job                `yaml:"jobs,omitempty"`
	Procedures        []Procedure          `yaml:"procedures,omitempty"`
	Hooks             yaml.Node            `yaml:"hooks"`
	Harness           []HarnessStage       `yaml:"harness,omitempty"`
	Memory            yaml.Node            `yaml:"memory"`
	ACP               yaml.Node            `yaml:"acp"`
	Setup             *Setup               `yaml:"setup,omitempty"`
	Verification      *Verification        `yaml:"verification,omitempty"`
	Budgets           *Budgets             `yaml:"budgets,omitempty"`
	AgentProfile      yaml.Node            `yaml:"agent_profile"`
	Audit             *Audit               `yaml:"audit,omitempty"`
	Guard             *Guard               `yaml:"guard,omitempty"`
	Composition       *Composition         `yaml:"composition,omitempty"`
	RegistrySignature string               `yaml:"registry_signature,omitempty"`
}

// toProfile converts one raw profile into its decoded form: the struct-
// decoded members copy across, the hand-decoded sections go through the same
// decoders the root uses (decodeBoundaries, decodeTooling, decodeHooks,
// decodeACP, decodeMemory, decodeAgentProfile) and the commands map through
// decodeCommandMap. field names the profile ("profiles[i]") so every issue
// carries the profile's position in the field path.
func (r *rawProfile) toProfile(field string) (*Profile, []Issue) {
	p := &Profile{
		Name:              r.Name,
		Inherits:          r.Inherits,
		Version:           r.Version,
		Short:             r.Short,
		Purpose:           r.Purpose,
		Path:              r.Path,
		Stack:             r.Stack,
		Services:          r.Services,
		Tools:             r.Tools,
		Handoff:           r.Handoff,
		Context:           r.Context,
		Prompts:           r.Prompts,
		Jobs:              r.Jobs,
		Procedures:        r.Procedures,
		Harness:           r.Harness,
		Setup:             r.Setup,
		Verification:      r.Verification,
		Budgets:           r.Budgets,
		Audit:             r.Audit,
		Guard:             r.Guard,
		Composition:       r.Composition,
		RegistrySignature: r.RegistrySignature,
		Commands:          map[string]*Command{},
	}
	var issues []Issue
	// prefixField rewrites the hand-decoded sections' issue field paths so
	// they name the profile's position ("profiles[i].boundaries..."), the
	// same way the root's sections name themselves.
	prefixField := func(iss []Issue) []Issue {
		for j := range iss {
			if iss[j].Field != "" {
				iss[j].Field = field + "." + iss[j].Field
			}
		}
		return iss
	}
	if r.Boundaries.Kind != 0 {
		b, iss := decodeBoundaries(&r.Boundaries)
		issues = append(issues, prefixField(iss)...)
		p.Boundaries = b
	}
	if r.Hooks.Kind != 0 {
		h, iss := decodeHooks(&r.Hooks)
		issues = append(issues, prefixField(iss)...)
		p.Hooks = h
	}
	if r.ACP.Kind != 0 {
		a, iss := decodeACP(&r.ACP)
		issues = append(issues, prefixField(iss)...)
		p.ACP = a
	}
	if r.Memory.Kind != 0 {
		mem, iss := decodeMemory(&r.Memory)
		issues = append(issues, prefixField(iss)...)
		p.Memory = mem
	}
	if r.AgentProfile.Kind != 0 {
		ap, iss := decodeAgentProfile(&r.AgentProfile)
		issues = append(issues, prefixField(iss)...)
		p.AgentProfile = ap
	}
	if r.Tooling.Kind != 0 {
		tooling, iss := decodeTooling(&r.Tooling)
		issues = append(issues, prefixField(iss)...)
		p.Tooling = tooling
	}
	cmds, iss := decodeCommandMap(r.Commands, field+".commands")
	issues = append(issues, iss...)
	p.Commands = cmds
	return p, issues
}

// decodeProfiles decodes the raw profiles list into its decoded form, every
// problem reported as an Issue like the rest of Parse.
func decodeProfiles(raw []rawProfile) ([]Profile, []Issue) {
	profiles := make([]Profile, 0, len(raw))
	var issues []Issue
	for i := range raw {
		field := fmt.Sprintf("profiles[%d]", i)
		p, iss := raw[i].toProfile(field)
		issues = append(issues, iss...)
		profiles = append(profiles, *p)
	}
	return profiles, issues
}

// validateProfiles fails closed at decode time like the rest of the
// document: a profile without a name is missing_field, two profiles sharing
// a name are profile_name_dup (a profile's name is its identity and
// selector), a profile declaring a version other than the base "1" is
// decode_error (the contract version is uniform), an empty inherits entry is
// decode_error and an inherits entry naming an undeclared profile is
// profile_inherit_unknown (inheritance addresses declared profiles, like
// jobs[].depends_on). Forward references resolve: the whole list is in
// memory, so an inherits entry may name a profile declared later.
//
// Cycle detection and the depth bound are the resolver's
// (composition_cycle/composition_depth): they are graph-walk properties of
// the inheritance chain, judged where the chain is walked, reusing the
// composition codes (exit 2).
func validateProfiles(profiles []Profile) []Issue {
	var issues []Issue
	// First pass: the names — required and unique.
	seen := make(map[string]int, len(profiles))
	for i, p := range profiles {
		field := fmt.Sprintf("profiles[%d]", i)
		if p.Name == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: field + ".name is required: a profile's name is its identity and its --profile selector",
				Field:   field + ".name",
			})
			continue
		}
		if prev, dup := seen[p.Name]; dup {
			issues = append(issues, Issue{
				Code:    "profile_name_dup",
				Message: fmt.Sprintf("%s: profile name %q is declared more than once (first at profiles[%d]): a profile's name is its identity and selector, so it must be unique", field, p.Name, prev),
				Field:   field + ".name",
			})
		} else {
			seen[p.Name] = i
		}
	}
	// Second pass: version and inherits (every name is known by now, so
	// forward references resolve).
	for i, p := range profiles {
		field := fmt.Sprintf("profiles[%d]", i)
		if p.Version != nil && *p.Version != 1 {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: fmt.Sprintf("%s.version must be 1: the contract version is fixed at the base and a profile cannot change it", field),
				Field:   field + ".version",
			})
		}
		for j, inh := range p.Inherits {
			inhField := fmt.Sprintf("%s.inherits[%d]", field, j)
			if inh == "" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: inhField + " must not be empty: an inherits entry names a profile",
					Field:   inhField,
				})
				continue
			}
			if _, ok := seen[inh]; !ok {
				issues = append(issues, Issue{
					Code:    "profile_inherit_unknown",
					Message: fmt.Sprintf("%s names profile %q, which the manifest does not declare: inheritance addresses declared profiles", inhField, inh),
					Field:   inhField,
				})
			}
		}
	}
	return issues
}

// toManifest converts the profile into the manifest layer the merge consumes:
// the profile's declared members over an empty manifest, with the profile's
// name as the layer's name (the active profile's name is the effective
// manifest name). The composition member is deliberately NOT carried: the
// composed effective manifest does not carry composition (composition.refs
// are the file-composition resolver's input, a separate resolution). Values
// are shared, not copied: the composed manifest is read-only downstream,
// exactly like the composition merge.
func (p *Profile) toManifest() *Manifest {
	m := &Manifest{
		Name:              p.Name,
		Short:             p.Short,
		Purpose:           p.Purpose,
		Path:              p.Path,
		Stack:             p.Stack,
		Commands:          p.Commands,
		Services:          p.Services,
		Boundaries:        p.Boundaries,
		Tooling:           p.Tooling,
		Tools:             p.Tools,
		Handoff:           p.Handoff,
		Context:           p.Context,
		Prompts:           p.Prompts,
		Jobs:              p.Jobs,
		Procedures:        p.Procedures,
		Hooks:             p.Hooks,
		Harness:           p.Harness,
		ACP:               p.ACP,
		Memory:            p.Memory,
		Setup:             p.Setup,
		Verification:      p.Verification,
		Budgets:           p.Budgets,
		AgentProfile:      p.AgentProfile,
		Audit:             p.Audit,
		Guard:             p.Guard,
		RegistrySignature: p.RegistrySignature,
	}
	if p.Version != nil {
		m.Version = *p.Version
	}
	if m.Commands == nil {
		m.Commands = map[string]*Command{}
	}
	return m
}

// ProfileSource records one SELECTED profile's contribution to a profile
// resolution (faust-profiles T2): the profile name, its declared inherits,
// and the top-level member names (the canonical YAML keys) the profile's
// effective fragment contributed to the composed effective manifest. A
// member is composed as a whole from the NEAREST layer that declares it, so
// Members lists exactly the members this profile's declaration survived into
// the result — a member a later selected profile overrode is credited to
// that later profile, not here. A member an inherited profile declared is
// credited to the selected profile whose fragment carried it (the transitive
// record is internal, exactly like the composition resolver's transitive
// provenance). Sources are emitted in selection order (the merge order).
type ProfileSource struct {
	// Name is the profile's name (its identity and --profile selector).
	Name string `json:"name"`
	// Inherits are the profile names this profile declares, in declaration
	// order; empty (never nil) when it stands alone.
	Inherits []string `json:"inherits"`
	// Members are the top-level member names this profile contributed,
	// sorted; empty (never nil) when the profile contributed nothing that
	// survived.
	Members []string `json:"members"`
}

// ResolveProfiles composes the selected profiles over the base manifest and
// returns the effective manifest the session faces compute from. selection
// is the ordered list of profile names (the combinatoria: later selections
// override earlier ones); an empty selection is the identity — the base
// manifest (the standard), no provenance, no issues.
//
// Every failure — an unknown selection, an inherits cycle, a chain beyond
// CompositionMaxDepth — is returned as Issues (exit 2 at every manifest
// reader), fail closed: no partial effective manifest is ever returned
// alongside issues.
func ResolveProfiles(m *Manifest, selection []string) (*Manifest, []Issue) {
	effective, _, issues := ResolveProfilesWithProvenance(m, selection)
	return effective, issues
}

// ResolveProfilesWithProvenance is ResolveProfiles plus the provenance (T2):
// it returns the composed effective manifest, the per-profile provenance
// record (which profile contributed which top-level member, plus the
// fingerprint of the composed document) and the issues. The resolution
// semantics are exactly ResolveProfiles' — nearest-wins, list replacement,
// cycle detection and the depth bound are unchanged; the provenance only
// observes the merge.
//
// The base manifest is the default bottom layer: it is merged first, so
// every member a selected profile does not declare falls through to it. The
// selected profiles then compose in selection order (last wins), each first
// resolved against its inherits chain (multiple inheritance: the inherited
// profiles compose in declaration order, last wins, and the profile's own
// members override all of them). The composed effective manifest does not
// carry the profiles member (the selection is consumed) nor the composition
// member (composition.refs are the file-composition resolver's input).
func ResolveProfilesWithProvenance(m *Manifest, selection []string) (*Manifest, *CompositionProvenance, []Issue) {
	composed, _, prov, issues := resolveProfilesWithEncoding(m, selection)
	return composed, prov, issues
}

// ResolveProfilesWithEncoding is ResolveProfilesWithProvenance plus the
// canonical encoding of the composed effective manifest (faust-v2.0.0 Q6,
// gap 7): the exact bytes ComposedFingerprint hashes. The resolver encodes
// the composed document once to fingerprint it; this path carries those same
// bytes out alongside the document and the provenance, so a caller that
// re-emits the composed document (show --composed-yaml over a --profile
// selection) reuses the one encoding instead of encoding the document a
// second time. The resolution semantics, the provenance record and every
// issue are exactly ResolveProfilesWithProvenance's — the carried bytes are
// the same canonical encoding ComposedFingerprint would produce, byte for
// byte. The identity path (no selection) carries a nil encoding with the nil
// provenance, exactly as before.
func ResolveProfilesWithEncoding(m *Manifest, selection []string) (*Manifest, []byte, *CompositionProvenance, []Issue) {
	return resolveProfilesWithEncoding(m, selection)
}

// resolveProfilesWithEncoding is the shared body of
// ResolveProfilesWithProvenance and ResolveProfilesWithEncoding.
func resolveProfilesWithEncoding(m *Manifest, selection []string) (*Manifest, []byte, *CompositionProvenance, []Issue) {
	if m == nil {
		return nil, nil, nil, []Issue{{Code: "decode_error", Message: "profiles: manifest is nil"}}
	}
	if len(selection) == 0 {
		// No profile selected = the base manifest (the standard): identity.
		return m, nil, nil, nil
	}
	r := &profileResolver{
		profiles: m.Profiles,
		byName:   make(map[string]int, len(m.Profiles)),
	}
	for i := range m.Profiles {
		r.byName[m.Profiles[i].Name] = i
	}

	effective := &Manifest{Commands: map[string]*Command{}}
	claims := memberClaims{}
	// The base manifest is the default bottom layer (the "standard").
	mergeLayerTracked(effective, m, claims, 0)
	for i, name := range selection {
		if _, ok := r.byName[name]; !ok {
			return nil, nil, nil, []Issue{{
				Code:    "profile_not_found",
				Message: fmt.Sprintf("profiles: no profile named %q is declared (declared: %s)", name, profileNames(m.Profiles)),
				Field:   "profiles",
			}}
		}
		frag, iss := r.resolveFragment(name, []string{name}, 1)
		if len(iss) > 0 {
			return nil, nil, nil, iss
		}
		// Combinatoria: the selected profiles compose in selection order,
		// the last one wins (later merges override earlier ones).
		mergeLayerTracked(effective, frag, claims, i+1)
	}

	// Provenance: one source per selected profile, in selection order, each
	// carrying the members its fragment contributed (the nearest layer that
	// declares a member wins).
	prov := &CompositionProvenance{Sources: []CompositionSource{}}
	membersByLayer := make(map[int][]string, len(claims))
	for member, idx := range claims {
		membersByLayer[idx] = append(membersByLayer[idx], member)
	}
	for i, name := range selection {
		members := membersByLayer[i+1]
		sort.Strings(members)
		prov.Profiles = append(prov.Profiles, ProfileSource{
			Name:     name,
			Inherits: nonNilStrings(r.profiles[r.byName[name]].Inherits),
			Members:  nonNilStrings(members),
		})
	}
	// The canonical encoding is computed once and carried out (faust-v2.0.0
	// Q6, gap 7): the fingerprint is the sha256 of these exact bytes — the
	// same digest ComposedFingerprint produces — and the bytes ride out so a
	// caller that re-emits the composed document reuses the one encoding.
	data, err := Encode(effective)
	if err != nil {
		return nil, nil, nil, []Issue{{
			Code:    "decode_error",
			Message: fmt.Sprintf("profiles: cannot fingerprint the composed manifest: %v", err),
		}}
	}
	sum := sha256.Sum256(data)
	prov.Fingerprint = "sha256:" + hex.EncodeToString(sum[:])
	return effective, data, prov, nil
}

// profileResolver resolves profile inheritance chains over a decoded
// manifest: byName maps a profile name to its index in the profiles list.
type profileResolver struct {
	profiles []Profile
	byName   map[string]int
}

// resolveFragment resolves one profile into its effective manifest fragment:
// the inherited profiles compose first (in declaration order, last wins —
// each itself resolved recursively), then the profile's own members override
// all of them (nearest wins). chain holds the profile names already in the
// current resolution chain (seeded with the profile itself); depth is the
// profile's depth in the chain (the selected profile is 1). A profile whose
// name is already in the chain is composition_cycle and a chain beyond
// CompositionMaxDepth is composition_depth (both exit 2, reusing the
// composition codes).
func (r *profileResolver) resolveFragment(name string, chain []string, depth int) (*Manifest, []Issue) {
	idx := r.byName[name]
	p := &r.profiles[idx]
	frag := &Manifest{Commands: map[string]*Command{}}
	for j, inh := range p.Inherits {
		// Cycle: the inherited profile is already in the current chain.
		for _, seen := range chain {
			if seen == inh {
				return nil, []Issue{{
					Code:    "composition_cycle",
					Message: fmt.Sprintf("profile %q inherits %q, which is already in the resolution chain", name, inh),
					Field:   fmt.Sprintf("profiles[%d].inherits[%d]", idx, j),
				}}
			}
		}
		// Depth limit: the chain may not grow beyond CompositionMaxDepth.
		if depth+1 > CompositionMaxDepth {
			return nil, []Issue{{
				Code:    "composition_depth",
				Message: fmt.Sprintf("profile inheritance chain exceeds the depth limit of %d at profile %q", CompositionMaxDepth, inh),
				Field:   fmt.Sprintf("profiles[%d].inherits[%d]", idx, j),
			}}
		}
		next := make([]string, len(chain)+1)
		copy(next, chain)
		next[len(chain)] = name
		sub, iss := r.resolveFragment(inh, next, depth+1)
		if len(iss) > 0 {
			return nil, iss
		}
		// Inherited layers merge farthest-first: later inherits entries
		// override earlier ones (the combinatoria order).
		mergeLayerTracked(frag, sub, nil, 0)
	}
	// The profile's own members override all inherited ones (nearest wins).
	mergeLayerTracked(frag, p.toManifest(), nil, 0)
	return frag, nil
}

// profileNames renders the declared profile names for an error message.
func profileNames(profiles []Profile) string {
	if len(profiles) == 0 {
		return "none"
	}
	names := make([]string, len(profiles))
	for i, p := range profiles {
		names[i] = p.Name
	}
	return strings.Join(names, ", ")
}
