// Package session is the decoupled integration layer of jai_faust
// (odd/tasks/faust-session-config.md T2/T4): it composes a resolved session
// document from the nearest repository manifest and an optional parent
// manifest, and evaluates prompt `when` conditions for loop-back prompting.
//
// The layer is a library, not a command: the core binary never imports it,
// and it never imports the core CLI. It is read-only — no writes, no spawns,
// no network — and its output is deterministic: lists keep declaration
// order, capabilities are sorted by id, and no timestamp ever appears.
//
// Override semantics (T2): per section — rules (boundaries), tools,
// subagents (tooling.agents) and prompts — the NEAREST manifest wins; a
// section absent in the nearest falls back to the parent. Every section
// carries its provenance: the repo role ("nearest" or "parent") and the
// manifest path it came from.
//
// Machine grants always override (T2): grant status is computed from the
// grant store — the machine's authority — via the same store.State mapping
// the core plan serves (granted | not_granted | expired). A manifest never
// declares grant status, so no repo can override a grant verdict; a section
// that fell back to the parent is judged against the parent's own capability
// fingerprints.
//
// Prompt selection mirrors the launch semantics of internal/cli/launch.go:
// when==always selects unconditionally; when==task_match selects only when a
// trigger matches a non-empty task string under the entry's match mode
// (manifest.TriggerMatches: substring — the default and the absent value —
// regex or glob); when==check_failed selects only on the check-failed
// signal — the core never selects it at launch (launch.go), the layer
// exposes it so a harness can drive the loop (T3). The loop itself lives in
// the harness or here, never in the core (invariant 8).
//
// Ergonomic integration helpers (faust-audit-v112 S3) sit on top of the same
// read-only machinery so a harness can integrate jai_faust without learning
// the internals: ResolveRepo (the one-call Resolve), Session.GetCapabilities
// and Session.GetGrantStatus (copies/reads of the resolved document, never a
// re-read of manifests or grants) and SelectTask (the nearest manifest's
// context.tasks routes mapped to the resolved sections with the same
// lowercase-substring rule). They are strictly additive: Resolve and every
// existing JSON/CLI behavior stay byte-identical.
package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/schema"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// ManifestFileName is the manifest file name at a repository root, the same
// name every core read surface resolves.
const ManifestFileName = "jai_faust.yml"

// Options configures a Resolve call.
type Options struct {
	// RepoRoot is the nearest repository root: the directory holding the
	// jai_faust.yml whose sections win. Required.
	RepoRoot string
	// ParentRoot is the optional parent repository root. When set, sections
	// absent in the nearest manifest fall back to it; it must exist and
	// decode validly (fail-closed, like every core manifest reader).
	ParentRoot string
	// GrantsPath is the grants file to judge capabilities against. When
	// empty, grant.GrantsPath() resolves it ($FAUST_GRANTS or the machine
	// config dir).
	GrantsPath string
	// Profiles is the optional profile selection (faust-profiles T3, S5 + the
	// CLI surface of S2/S6): the ordered list of profile names to compose over
	// the nearest manifest before section composition. Combinatoria: later
	// selections override earlier ones (last wins); each profile is first
	// resolved against its inherits chain (multiple inheritance). The nearest
	// manifest is ALWAYS the bottom layer (the "standard", overlay): members a
	// selected profile does not declare fall through to it. Empty (the default)
	// = the nearest manifest unchanged, byte-identical to before the field
	// existed. Every profile failure (profile_not_found, composition_cycle,
	// composition_depth, decode errors) fails the resolve closed — the caller
	// serves config_invalid, exit 2 — like an invalid manifest or a composition
	// failure does. The composed effective manifest does not carry the profiles
	// member (the selection is consumed) nor the composition member, so
	// composition.refs is effectively skipped when a profile is selected
	// (combining the two axes is a later unit).
	Profiles []string
}

// Source records where a resolved section or capability came from: the repo
// role ("nearest" or "parent") and the manifest file path it was read from.
type Source struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
}

// RuleEntry is one boundary entry with its declared why documentation: the
// pattern and the why text (empty string when the manifest declares none).
type RuleEntry struct {
	Pattern string `json:"pattern"`
	Why     string `json:"why"`
}

// Rules is the resolved boundaries section: the same entries the guard
// verdicts and `diff check` judge, with their why text.
type Rules struct {
	Source         Source      `json:"source"`
	DenyPaths      []RuleEntry `json:"deny_paths"`
	DenyCommands   []RuleEntry `json:"deny_commands"`
	DenyClasses    []string    `json:"deny_classes"`
	ProtectedPaths []RuleEntry `json:"protected_paths"`
}

// ToolEntry is one tools.allowed entry as declared: name, why, cost and when.
type ToolEntry struct {
	Name string `json:"name"`
	Why  string `json:"why"`
	Cost string `json:"cost"`
	When string `json:"when"`
}

// Tools is the resolved tools section: the allowlist entries with their
// declared documentation and the denied names.
type Tools struct {
	Source  Source      `json:"source"`
	Allowed []ToolEntry `json:"allowed"`
	Denied  []string    `json:"denied"`
}

// Subagent is one tooling.agents declaration with the grant status of its
// agents/<name> capability, computed from the grant store (never declared by
// a manifest) and the provenance of the repo that declared it.
type Subagent struct {
	Name        string `json:"name"`
	Why         string `json:"why"`
	When        string `json:"when"`
	GrantStatus string `json:"grant_status"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	Source      Source `json:"source"`
}

// Prompt is one declared prompts[] entry verbatim, with the provenance of
// the repo that declared it. Match is the optional trigger grammar
// (harness-major T1): substring (the default and the absent value), regex
// or glob — omitted from the JSON face when the manifest declares none.
type Prompt struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
	Match    string   `json:"match,omitempty"`
	When     string   `json:"when"`
	Text     string   `json:"text"`
	Source   Source   `json:"source"`
}

// Procedure is one declared procedures[] entry (harness-major T1) with its
// resolved document content and the provenance of the repo that declared
// it. The content is read from the repo at resolve time (the path passed
// the containment rule at decode): the session document carries the
// auto-injectable procedure ready for a harness to inject, and a document
// the layer cannot read fails the resolve closed (config_invalid, exit 2).
// Match is omitted from the JSON face when the manifest declares none.
type Procedure struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
	Match    string   `json:"match,omitempty"`
	When     string   `json:"when"`
	Path     string   `json:"path"`
	// Content is the procedure document's content as read at resolve time,
	// with one trailing newline trimmed: composeProcedures applies
	// strings.TrimSuffix(content, "\n") so an injected procedure does not
	// carry a spurious trailing blank line. A harness that compares the
	// content against the file (e.g. by digest) must account for that single
	// trailing newline.
	Content string `json:"content"`
	Source  Source `json:"source"`
}

// Capability is one resolved capability with its store-computed grant status
// (granted | not_granted | expired), its current SPEC §14 lifecycle state
// (manifest.LifecycleStateForGrant: authorized when granted, resolved when
// not_granted or expired), and the repo that declared it. State is the
// additive T2/S3 face: it tags the capability with the §14 vocabulary the
// plan/session/show faces serve, alongside — never instead of — the grant
// status, which keeps its name, type and meaning.
type Capability struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Status      string `json:"status"`
	State       string `json:"state"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	Source      Source `json:"source"`
}

// CompositionSource records one layer of the nearest manifest's composition
// resolution (T1/S2): the referring manifest itself (Role "self") or one
// declared ref (Role "ref"), and the top-level members that layer contributed
// to the composed effective manifest. It is the session face of the resolver's
// provenance record (internal/manifest.CompositionSource); the JSON shape is
// identical.
type CompositionSource struct {
	Role    string   `json:"role"`
	Ref     string   `json:"ref"`
	Path    string   `json:"path"`
	Members []string `json:"members"`
}

// ProfileSource records one selected profile's contribution to the
// resolution chain (odd/tasks/faust-composition-profiles-chain.md, S5): the
// profile name, its declared inherits (declaration order) and the top-level
// member names its fragment contributed, sorted. It is the session face of
// the resolver's ProfileSource record (internal/manifest.ProfileSource); the
// JSON shape is identical.
type ProfileSource struct {
	Name     string   `json:"name"`
	Inherits []string `json:"inherits"`
	Members  []string `json:"members"`
}

// Composition is the additive composition provenance + fingerprint of the
// resolved session (T1/S2): present only when the nearest manifest declares
// composition.refs. Fingerprint is the sha256 of the composed effective
// manifest's canonical Faust YAML encoding; Sources are the contributing
// layers in merge order (refs in declaration order, then the referring
// manifest). Profiles is the additive profiles-resolution record
// (faust-composition-profiles-chain S5): one entry per SELECTED profile, in
// selection order — present only when a profile was selected and the
// manifest declared composition.refs (the combination case), omitted
// otherwise so every existing face is byte-identical. It is the session face
// of the resolver's provenance record (internal/manifest.CompositionProvenance);
// the JSON shape is identical.
type Composition struct {
	Fingerprint string              `json:"fingerprint"`
	Sources     []CompositionSource `json:"sources"`
	Profiles    []ProfileSource     `json:"profiles,omitempty"`
}

// Session is the resolved session document: the sections an agent session at
// RepoRoot may use, composed with the override semantics of T2, every section
// carrying its provenance. Every list is an empty array when nothing is
// declared, never null; nothing in it executes (invariant 9). Procedures is
// the additive harness-major T1 surface: omitted when the resolved section
// is empty, so a manifest without it serves byte-identically to what it
// served before.
type Session struct {
	RepoRoot           string       `json:"repo_root"`
	ParentRoot         string       `json:"parent_root,omitempty"`
	Rules              Rules        `json:"rules"`
	Tools              Tools        `json:"tools"`
	Subagents          []Subagent   `json:"subagents"`
	Prompts            []Prompt     `json:"prompts"`
	Procedures         []Procedure  `json:"procedures,omitempty"`
	Capabilities       []Capability `json:"capabilities"`
	ContractGeneration string       `json:"contract_generation"`
	// Composition is the additive composition provenance + fingerprint
	// (T1/S2): present only when the nearest manifest declares
	// composition.refs, omitted otherwise so an undeclared manifest's document
	// is byte-identical. It records which layer contributed which top-level
	// member and the fingerprint of the composed effective manifest.
	Composition *Composition `json:"composition,omitempty"`
}

// loadedManifest is one decoded manifest with the root, path and repo role
// it was read from, so provenance never re-derives paths or roles.
type loadedManifest struct {
	root string
	role string // "nearest" or "parent"
	path string
	m    *manifest.Manifest
}

// loadManifest reads and strictly decodes <root>/jai_faust.yml. A missing,
// unreadable or invalid manifest is a named error: the layer fails closed
// like every core manifest reader. role names the repo role ("nearest" or
// "parent") carried into every provenance record.
func loadManifest(root, role string) (*loadedManifest, error) {
	path := filepath.Join(root, ManifestFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("session: cannot read %s: %w", path, err)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, fmt.Errorf("session: manifest %s invalid: %s", path, strings.Join(msgs, "; "))
	}
	return &loadedManifest{root: root, role: role, path: path, m: m}, nil
}

// chainIssueAxis classifies one resolution-chain issue by the axis that
// produced it: "profiles" for the profile axis (profile_not_found, an
// inherits cycle or depth — those carry a profiles[...] field — and the
// profile-specific codes), "composition" otherwise (the composition axis:
// ref decode errors, composition_cycle, composition_depth). The chain fails
// closed on the first failing phase, so a failure list is single-axis in
// practice; this keeps the session error message's axis qualifier exact.
func chainIssueAxis(iss manifest.Issue) string {
	switch iss.Code {
	case "profile_not_found", "profile_inherit_unknown", "profile_provenance_missing":
		return "profiles"
	}
	if strings.HasPrefix(iss.Field, "profiles") || strings.HasPrefix(iss.Message, "profiles: ") {
		return "profiles"
	}
	return "composition"
}

// Resolve composes the resolved Session document from the nearest manifest at
// opts.RepoRoot and the optional parent manifest at opts.ParentRoot: per
// section the nearest wins, absent sections fall back to the parent, and
// every grant status is computed from the grant store (never declared by a
// manifest). It is read-only and deterministic.
func Resolve(opts Options) (*Session, error) {
	s, _, err := resolveSession(opts)
	return s, err
}

// resolveSession is Resolve plus the loaded nearest manifest, so SelectTask
// can read context.tasks without a second read of the same file. Resolve's
// behavior and its JSON output are unchanged.
func resolveSession(opts Options) (*Session, *loadedManifest, error) {
	if opts.RepoRoot == "" {
		return nil, nil, errors.New("session: RepoRoot is required")
	}
	nearest, err := loadManifest(opts.RepoRoot, "nearest")
	if err != nil {
		return nil, nil, err
	}
	// The composition→profiles resolution chain (odd/tasks/
	// faust-composition-profiles-chain.md, S1-S5; SPEC §7-8 as revised): the
	// refs compose FIRST into the effective document under the §7 nearest-wins
	// semantics, and only THEN is the --profile selection applied OVER the
	// composed result — profile members override the composed document's
	// members and the composed boundaries and members survive profile
	// selection. The chain reuses the two existing resolvers verbatim
	// (manifest.ResolveCompositionProfiles sequences them): combinatoria
	// (later selections override earlier ones, last wins), each profile first
	// resolved against its inherits chain, the effective document always the
	// bottom layer. Every failure — a composition failure (an unreadable or
	// invalid ref, composition_cycle, composition_depth) or a profile failure
	// (profile_not_found, an inherits cycle, a chain beyond the depth bound) —
	// fails the resolve closed, the caller serves config_invalid, exit 2 —
	// like an invalid manifest does. Backward compatibility (S4): a manifest
	// without composition.refs resolves profile-over-base exactly as before,
	// and a manifest with refs but no selection resolves exactly as before;
	// only the combination changes. The additive composition face is present
	// exactly when the nearest manifest declared composition.refs (the
	// presence rule is unchanged); in the combination case it carries the
	// composed sources AND the profile contribution, with the fingerprint of
	// the final (composed + profiled) document (S5).
	hasRefs := nearest.m.Composition != nil && len(nearest.m.Composition.Refs) > 0
	var compositionFace *Composition
	if hasRefs || len(opts.Profiles) > 0 {
		composed, prov, iss := manifest.ResolveCompositionProfilesWithProvenance(nearest.m, nearest.path, opts.Profiles)
		if len(iss) > 0 {
			// The baseline axis qualifier is observable command output on the
			// failure path and the chain must not drop it: composition-axis
			// failures (an unreadable or invalid ref, composition_cycle,
			// composition_depth) carry "composition: ", profile-axis failures
			// (profile_not_found, an inherits cycle, a chain beyond the depth
			// bound) carry "profiles: ". The chain fails closed on the first
			// failing phase, so a failure list is single-axis in practice; the
			// issues are still classified per issue and grouped, composition
			// first (the chain's own order), so the message stays exact even
			// if a mixed list ever arrives.
			var compMsgs, profMsgs []string
			for _, i := range iss {
				entry := i.Code + ": " + i.Message
				if chainIssueAxis(i) == "profiles" {
					profMsgs = append(profMsgs, entry)
				} else {
					compMsgs = append(compMsgs, entry)
				}
			}
			segs := make([]string, 0, 2)
			if len(compMsgs) > 0 {
				segs = append(segs, "composition: "+strings.Join(compMsgs, "; "))
			}
			if len(profMsgs) > 0 {
				segs = append(segs, "profiles: "+strings.Join(profMsgs, "; "))
			}
			return nil, nil, fmt.Errorf("session: manifest %s %s", nearest.path, strings.Join(segs, "; "))
		}
		nearest.m = composed
		if hasRefs {
			compositionFace = compositionFaceFrom(prov)
		}
	}
	var parent *loadedManifest
	if opts.ParentRoot != "" {
		parent, err = loadManifest(opts.ParentRoot, "parent")
		if err != nil {
			return nil, nil, err
		}
	}

	grantsPath := opts.GrantsPath
	if grantsPath == "" {
		grantsPath = grant.GrantsPath()
	}
	store := grant.NewStore(grantsPath)
	if err := store.Load(); err != nil {
		// A grants file the machine cannot trust refuses fail-closed, through
		// the same load path every core grant reader uses. A missing file is
		// not an error: every capability is then not_granted.
		return nil, nil, fmt.Errorf("session: grants: %w", err)
	}

	// Capabilities per repo, with the store-computed status: the one mapping
	// the core plan serves (granted | not_granted | expired), never restated
	// from manifest data.
	nearestCaps := suite.Resolve(nearest.m, nearest.root)
	nearestStatus, nearestByID := capabilityStates(store, nearestCaps)
	var parentStatus map[string]string
	var parentByID map[string]suite.Capability
	var parentCaps []suite.Capability
	if parent != nil {
		// Resolve the parent's capabilities once per session Resolve and share
		// the result with composeCapabilities (faust-scalability-pass T3/S4):
		// the status mapping and the composed document must never re-read the
		// same skill/subagent files twice.
		parentCaps = suite.Resolve(parent.m, parent.root)
		parentStatus, parentByID = capabilityStates(store, parentCaps)
	}

	s := &Session{
		RepoRoot:           nearest.root,
		ParentRoot:         opts.ParentRoot,
		Rules:              composeRules(nearest, parent),
		Tools:              composeTools(nearest, parent),
		Subagents:          composeSubagents(nearest, parent, nearestStatus, parentStatus, nearestByID, parentByID, store),
		Prompts:            composePrompts(nearest, parent),
		Capabilities:       composeCapabilities(nearest, nearestCaps, nearest.root, parent, parentCaps, parentByID, store),
		ContractGeneration: schema.ContractGeneration(),
	}
	// harness-major T1: the auto-injectable procedures section, composed by
	// the same section-presence rule as prompts, with each document's content
	// resolved from the repo that declared it. A document the layer cannot
	// read fails the resolve closed (the caller serves config_invalid, exit
	// 2): the session never serves a declared procedure without its content.
	s.Procedures, err = composeProcedures(nearest, parent)
	if err != nil {
		return nil, nil, err
	}
	// T1/S2: the additive composition provenance face, present only when the
	// nearest manifest declared composition.refs.
	s.Composition = compositionFace
	return s, nearest, nil
}

// compositionFaceFrom converts the resolver's provenance record (internal/
// manifest) into the session face type, copying every slice so the session
// document never aliases the resolver's record. A nil provenance (no
// composition) yields nil: the additive face stays absent.
func compositionFaceFrom(prov *manifest.CompositionProvenance) *Composition {
	if prov == nil {
		return nil
	}
	face := &Composition{
		Fingerprint: prov.Fingerprint,
		Sources:     make([]CompositionSource, 0, len(prov.Sources)),
	}
	for _, s := range prov.Sources {
		face.Sources = append(face.Sources, CompositionSource{
			Role:    s.Role,
			Ref:     s.Ref,
			Path:    s.Path,
			Members: append([]string{}, s.Members...),
		})
	}
	for _, p := range prov.Profiles {
		face.Profiles = append(face.Profiles, ProfileSource{
			Name:     p.Name,
			Inherits: append([]string{}, p.Inherits...),
			Members:  append([]string{}, p.Members...),
		})
	}
	return face
}

// ResolveRepo is the one-call integration entry point (faust-audit-v112 S3):
// it resolves the session at repoRoot with the default grants path
// (grant.GrantsPath(): $FAUST_GRANTS or the machine config dir) and no parent
// manifest. It is exactly Resolve(Options{RepoRoot: repoRoot}) — same
// document, same bytes — for callers that do not need the full Options.
func ResolveRepo(repoRoot string) (*Session, error) {
	return Resolve(Options{RepoRoot: repoRoot})
}

// GetCapabilities returns a copy of the resolved capabilities (faust-audit-
// v112 S3): the store-computed statuses of the resolved document, never a
// re-read of the grant store or the manifests. Mutating the result never
// reaches the session document; an empty result is non-nil.
func (s *Session) GetCapabilities() []Capability {
	out := make([]Capability, len(s.Capabilities))
	copy(out, s.Capabilities)
	return out
}

// GetGrantStatus returns the store-computed grant status (granted |
// not_granted | expired) of the capability with the given id, read from the
// resolved document — never a re-read of the grant store — and "not_granted"
// when the session declares no such capability (faust-audit-v112 S3).
func (s *Session) GetGrantStatus(id string) string {
	for _, c := range s.Capabilities {
		if c.ID == id {
			return c.Status
		}
	}
	return "not_granted"
}

// TaskView is the result of SelectTask (faust-audit-v112 S3): the matched
// route of the nearest manifest's context.tasks and the resolved session
// sections that route names. The sections a route maps onto are the ones the
// session resolves: "boundaries" → Rules, "tools" → Tools, "tooling" →
// Subagents; the remaining declared section names (commands, commands.<key>,
// services, context, environment) are contract sections the session does not
// resolve and appear in Sections only.
//
// On the no-route fallback — no trigger matched, the task is empty, or the
// manifest declares no context.tasks — Matched is false, RouteID and Sections
// are empty, and Rules/Tools/Subagents carry the FULL resolved session: the
// documented default the core's route selector falls back to.
//
// The sections the view carries are copies of the resolved session's: the
// view never aliases the session it was derived from (the package's copy
// discipline, as SelectPrompts states), so a caller mutating the view never
// mutates the session.
type TaskView struct {
	// RouteID is the id of the matched context.tasks route; empty on the
	// no-route fallback.
	RouteID string `json:"route_id"`
	// Matched reports whether a route matched the task string.
	Matched bool `json:"matched"`
	// Sections are the matched route's declared section names, in declaration
	// order; empty (never nil) on the fallback.
	Sections []string `json:"sections"`
	// Rules is the resolved boundaries section when the route declares
	// "boundaries" (or on the fallback); nil otherwise.
	Rules *Rules `json:"rules"`
	// Tools is the resolved tools section when the route declares "tools"
	// (or on the fallback); nil otherwise.
	Tools *Tools `json:"tools"`
	// Subagents is the resolved tooling.agents section when the route declares
	// "tooling" (or on the fallback); nil otherwise.
	Subagents []Subagent `json:"subagents"`
}

// SelectTask resolves the session at opts and maps the task string to the
// nearest manifest's context.tasks routes (faust-audit-v112 S3). Matching is
// the SAME lowercase-substring rule the package and the core use — the
// manifest package's SelectTaskRoute: most trigger hits wins, ties by
// declaration order, both sides lowercased at match time. The view exposes
// the matched route id, its section names and the resolved session sections
// those names carry; when nothing matches, the full resolved session is the
// fallback (see TaskView). Read-only and deterministic.
func SelectTask(opts Options, task string) (*TaskView, error) {
	s, nearest, err := resolveSession(opts)
	if err != nil {
		return nil, err
	}
	var tasks []manifest.ContextTask
	if nearest.m.Context != nil {
		tasks = nearest.m.Context.Tasks
	}
	route := manifest.SelectTaskRoute(tasks, task)
	return taskViewOf(s, route), nil
}

// taskViewOf maps a resolved session onto the TaskView of the matched route
// (a nil route is the no-route fallback: the full resolved session). The
// sections the view carries are copies — the result never aliases the
// resolved session it was derived from.
func taskViewOf(s *Session, route *manifest.ContextTask) *TaskView {
	if route == nil {
		// No-route fallback: the full resolved session, deterministically.
		return &TaskView{
			Sections:  []string{},
			Rules:     copyRules(&s.Rules),
			Tools:     copyTools(&s.Tools),
			Subagents: append([]Subagent{}, s.Subagents...),
		}
	}
	tv := &TaskView{
		RouteID:  route.ID,
		Matched:  true,
		Sections: append([]string{}, route.Sections...),
	}
	for _, name := range route.Sections {
		switch name {
		case "boundaries":
			tv.Rules = copyRules(&s.Rules)
		case "tools":
			tv.Tools = copyTools(&s.Tools)
		case "tooling":
			tv.Subagents = append([]Subagent{}, s.Subagents...)
		}
	}
	return tv
}

// copyRules returns a copy of the resolved boundaries section: every slice
// gets a new backing array, so mutating the copy never mutates the resolved
// session it was derived from. RuleEntry holds only strings, so the element
// copy is complete.
func copyRules(r *Rules) *Rules {
	return &Rules{
		Source:         r.Source,
		DenyPaths:      append([]RuleEntry{}, r.DenyPaths...),
		DenyCommands:   append([]RuleEntry{}, r.DenyCommands...),
		DenyClasses:    append([]string{}, r.DenyClasses...),
		ProtectedPaths: append([]RuleEntry{}, r.ProtectedPaths...),
	}
}

// copyTools returns a copy of the resolved tools section, like copyRules:
// every slice gets a new backing array so the result never aliases the input.
func copyTools(t *Tools) *Tools {
	return &Tools{
		Source:  t.Source,
		Allowed: append([]ToolEntry{}, t.Allowed...),
		Denied:  append([]string{}, t.Denied...),
	}
}

// capabilityStates maps each capability id to its store-computed status and
// keeps the capability by id for expiry lookups.
func capabilityStates(store *grant.Store, caps []suite.Capability) (map[string]string, map[string]suite.Capability) {
	status := make(map[string]string, len(caps))
	byID := make(map[string]suite.Capability, len(caps))
	for _, c := range caps {
		switch store.State(c.Fingerprint) {
		case grant.GrantActive:
			status[c.ID] = "granted"
		case grant.GrantExpired:
			status[c.ID] = "expired"
		default:
			status[c.ID] = "not_granted"
		}
		byID[c.ID] = c
	}
	return status, byID
}

// composeRules resolves the boundaries section: nearest wins when it declares
// one, otherwise the parent.
func composeRules(nearest, parent *loadedManifest) Rules {
	src := nearest
	b := nearest.m.Boundaries
	if b == nil && parent != nil {
		b = parent.m.Boundaries
		src = parent
	}
	r := Rules{
		Source:         Source{Repo: src.role, Path: src.path},
		DenyPaths:      []RuleEntry{},
		DenyCommands:   []RuleEntry{},
		DenyClasses:    []string{},
		ProtectedPaths: []RuleEntry{},
	}
	if b == nil {
		return r
	}
	for _, p := range b.DenyPaths {
		r.DenyPaths = append(r.DenyPaths, RuleEntry{Pattern: p, Why: b.DenyPathWhys[p]})
	}
	for _, p := range b.DenyCommands {
		r.DenyCommands = append(r.DenyCommands, RuleEntry{Pattern: p, Why: b.DenyCommandWhys[p]})
	}
	r.DenyClasses = append(r.DenyClasses, b.DenyClasses...)
	for _, p := range b.ProtectedPaths {
		r.ProtectedPaths = append(r.ProtectedPaths, RuleEntry{Pattern: p, Why: b.ProtectedPathWhys[p]})
	}
	return r
}

// composeTools resolves the tools section: nearest wins when it declares one,
// otherwise the parent.
func composeTools(nearest, parent *loadedManifest) Tools {
	src := nearest
	t := nearest.m.Tools
	if t == nil && parent != nil {
		t = parent.m.Tools
		src = parent
	}
	out := Tools{
		Source:  Source{Repo: src.role, Path: src.path},
		Allowed: []ToolEntry{},
		Denied:  []string{},
	}
	if t == nil {
		return out
	}
	for _, e := range t.Allowed {
		out.Allowed = append(out.Allowed, ToolEntry{Name: e.Name, Why: e.Why, Cost: e.Cost, When: e.When})
	}
	out.Denied = append(out.Denied, t.Denied...)
	return out
}

// Section presence rule (faust-audit-backlog S3), stated once here and
// referenced by every composer that resolves a section by presence: a section
// is absent when its YAML key is missing or an explicit null (`key:` with no
// list) — both decode to nil and fall back to the parent. Only a present list
// overrides: an explicitly empty list (`key: []`) is present and wins with an
// empty result; declared entries mean nearest wins.

// composeSubagents resolves the tooling.agents section by the section
// presence rule stated above. Each entry carries the grant status of its
// agents/<name> capability computed from the store against the repo that
// declared the section — the machine's authority, never a manifest claim.
func composeSubagents(nearest, parent *loadedManifest,
	nearestStatus, parentStatus map[string]string,
	nearestByID, parentByID map[string]suite.Capability,
	store *grant.Store) []Subagent {
	src := nearest
	status := nearestStatus
	byID := nearestByID
	agents := agentsOf(nearest.m)
	if agents == nil && parent != nil {
		src = parent
		status = parentStatus
		byID = parentByID
		agents = agentsOf(parent.m)
	}
	out := []Subagent{}
	for _, a := range agents {
		sa := Subagent{
			Name:        a.Name,
			Why:         a.Why,
			When:        a.When,
			GrantStatus: status["agents/"+a.Name],
			Source:      Source{Repo: src.role, Path: src.path},
		}
		if sa.GrantStatus == "" {
			sa.GrantStatus = "not_granted"
		}
		if c, ok := byID["agents/"+a.Name]; ok {
			sa.ExpiresAt = store.Expiry(c.Fingerprint)
		}
		out = append(out, sa)
	}
	return out
}

// composePrompts resolves the prompts section by the section presence rule
// stated above composeSubagents.
func composePrompts(nearest, parent *loadedManifest) []Prompt {
	src := nearest
	prompts := nearest.m.Prompts
	if prompts == nil && parent != nil {
		src = parent
		prompts = parent.m.Prompts
	}
	out := []Prompt{}
	for _, p := range prompts {
		out = append(out, Prompt{
			ID:       p.ID,
			Triggers: append([]string{}, p.Triggers...),
			Match:    p.Match,
			When:     p.When,
			Text:     p.Text,
			Source:   Source{Repo: src.role, Path: src.path},
		})
	}
	return out
}

// composeProcedures resolves the procedures section (harness-major T1) by
// the same section presence rule composePrompts uses, and resolves each
// entry's document content from the repo that declared the section: the
// path passed the containment rule at decode (lexical at Parse, existence
// at the validate machinery), and the layer reads the document it names.
// A document the layer cannot read is a named error: the resolve fails
// closed (the caller serves config_invalid, exit 2) rather than serving a
// declared procedure without its content.
func composeProcedures(nearest, parent *loadedManifest) ([]Procedure, error) {
	src := nearest
	procedures := nearest.m.Procedures
	if procedures == nil && parent != nil {
		src = parent
		procedures = parent.m.Procedures
	}
	if procedures == nil {
		return nil, nil
	}
	out := []Procedure{}
	for _, p := range procedures {
		data, err := os.ReadFile(filepath.Join(src.root, p.Path))
		if err != nil {
			return nil, fmt.Errorf("session: procedure %q: cannot read %s: %w", p.ID, filepath.Join(src.root, p.Path), err)
		}
		out = append(out, Procedure{
			ID:       p.ID,
			Triggers: append([]string{}, p.Triggers...),
			Match:    p.Match,
			When:     p.When,
			Path:     p.Path,
			Content:  strings.TrimSuffix(string(data), "\n"),
			Source:   Source{Repo: src.role, Path: src.path},
		})
	}
	return out, nil
}

// composeCapabilities lists the nearest repo's capabilities first (sorted by
// id from suite.Resolve), then the parent's capabilities the nearest does not
// declare, each tagged with the repo that declared it and the store-computed
// status. The parent's capabilities arrive resolved by the caller (the single
// suite.Resolve of faust-scalability-pass T3/S4); this function never
// re-resolves them.
func composeCapabilities(nearest *loadedManifest, nearestCaps []suite.Capability, nearestRoot string,
	parent *loadedManifest, parentCaps []suite.Capability, parentByID map[string]suite.Capability, store *grant.Store) []Capability {
	out := make([]Capability, 0, len(nearestCaps))
	seen := map[string]bool{}
	for _, c := range nearestCaps {
		seen[c.ID] = true
		out = append(out, capabilityOf(c, "nearest", nearestRoot, store))
	}
	if parent != nil {
		for _, c := range parentCaps {
			if seen[c.ID] {
				continue
			}
			out = append(out, capabilityOf(c, "parent", parent.root, store))
		}
	}
	return out
}

func capabilityOf(c suite.Capability, repo, root string, store *grant.Store) Capability {
	cap := Capability{
		ID:          c.ID,
		Type:        c.Type,
		Name:        c.Name,
		Fingerprint: c.Fingerprint,
		Source:      Source{Repo: repo, Path: filepath.Join(root, ManifestFileName)},
	}
	state := store.State(c.Fingerprint)
	switch state {
	case grant.GrantActive:
		cap.Status = "granted"
	case grant.GrantExpired:
		cap.Status = "expired"
	default:
		cap.Status = "not_granted"
	}
	// T2/S3: the additive §14 lifecycle state, derived from the grant status
	// by the one mapping every capability face uses (manifest.
	// LifecycleStateForGrant): authorized when granted, resolved otherwise.
	cap.State = manifest.LifecycleStateForGrant(cap.Status)
	if state != grant.GrantMissing {
		cap.ExpiresAt = store.Expiry(c.Fingerprint)
	}
	return cap
}

// agentsOf returns the declared tooling.agents entries, or nil.
func agentsOf(m *manifest.Manifest) []manifest.AgentDecl {
	if m.Tooling == nil {
		return nil
	}
	return m.Tooling.Agents
}

// SelectPrompts evaluates each prompt's `when` condition and returns the
// selected prompts in declaration order (copies: the result never aliases the
// input). The semantics mirror the launch selection of internal/cli/launch.go:
//
//   - always: selected unconditionally;
//   - task_match: selected only when task is non-empty and any trigger
//     matches the task string under the entry's match mode
//     (manifest.TriggerMatches: substring — the default and the absent
//     value — lowercase substrings, both sides lowercased at match time,
//     the rule context.tasks triggers use; regex or glob verbatim);
//   - check_failed: selected only when checkFailed is true — the
//     check-failure remediation surface the core never selects at launch
//     (launch.go), exposed here so a harness can drive the loop (T3).
func SelectPrompts(prompts []Prompt, task string, checkFailed bool) []Prompt {
	out := []Prompt{}
	for _, p := range prompts {
		switch p.When {
		case "always":
			out = append(out, copyPrompt(p))
		case "task_match":
			if task != "" && triggersMatch(p.Match, p.Triggers, task) {
				out = append(out, copyPrompt(p))
			}
		case "check_failed":
			if checkFailed {
				out = append(out, copyPrompt(p))
			}
		}
	}
	return out
}

// SelectPrompts is the Session method form of SelectPrompts: it evaluates the
// resolved prompts against a task string and a check-failed signal.
func (s *Session) SelectPrompts(task string, checkFailed bool) []Prompt {
	return SelectPrompts(s.Prompts, task, checkFailed)
}

// copyPrompt returns a prompt whose triggers slice is a copy, so a caller
// mutating the selection never reaches the session document.
func copyPrompt(p Prompt) Prompt {
	p.Triggers = append([]string{}, p.Triggers...)
	return p
}

// triggersMatch reports whether any trigger of the entry matches the task
// string under the entry's match mode — the one deterministic matching rule
// every surface uses (manifest.TriggerMatches): substring (the default and
// the absent value — lowercase substrings, both sides lowercased at match
// time, the rule context.tasks triggers use), regex (RE2 pattern against
// the task verbatim) or glob (filepath.Match against the whole task
// verbatim). An unknown match mode matches nothing (fail-closed; decode
// rejects it).
func triggersMatch(match string, triggers []string, task string) bool {
	return manifest.TriggerMatches(match, triggers, task)
}
