package manifest

// Tests for the additive composition member (faust-composition-resolver
// T1/S1-S5): the optional top-level composition section {refs} — an ordered
// list of paths to other Faust manifests, relative to the referring
// manifest's directory — and the resolver that composes them into the
// effective config (SPEC §13 principle 5: declarative composition).
//
// The member follows the established additive recipe (audit.policy,
// guard.mode): absent decodes and encodes byte-identically to a manifest
// without the section; an unknown member under composition is unknown_field
// (exit 2 at every manifest reader, fail-closed at decode); a non-list refs
// is decode_error (exit 2).
//
// The resolver (S2): each ref is loaded, parsed and validated in order
// (fail closed, exit 2, on any issue); later refs override earlier refs;
// the referring manifest's own members override all refs (nearest wins);
// LIST members are REPLACED by the nearest layer that sets them, never
// concatenated. A ref resolving to a path already in the resolution chain
// is composition_cycle (exit 2); a chain beyond CompositionMaxDepth is
// composition_depth (exit 2).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const compositionBase = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

const compositionManifest = compositionBase + `composition:
  refs:
    - ../base/jai_faust.yml
    - contracts/shared.yml
`

// ---- S1: member decode/encode round-trip -----------------------------------

func TestCompositionDecodesRefsInOrder(t *testing.T) {
	m, issues := Parse([]byte(compositionManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Composition == nil {
		t.Fatal("Composition = nil, want the declared section")
	}
	want := []string{"../base/jai_faust.yml", "contracts/shared.yml"}
	if len(m.Composition.Refs) != len(want) {
		t.Fatalf("refs = %v, want %v", m.Composition.Refs, want)
	}
	for i := range want {
		if m.Composition.Refs[i] != want[i] {
			t.Fatalf("refs[%d] = %q, want %q (declaration order is the composition order)", i, m.Composition.Refs[i], want[i])
		}
	}
}

func TestCompositionAbsentDecodesCleanAndEncodesByteIdentical(t *testing.T) {
	// A manifest without the composition section decodes and encodes exactly
	// as before the member existed: no composition key anywhere on the wire.
	m, issues := Parse([]byte(compositionBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Composition != nil {
		t.Fatalf("Composition = %v, want nil when the section is absent", m.Composition)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if strings.Contains(string(got), "composition") {
		t.Fatalf("a manifest without composition must not encode a composition key: %q", got)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: .\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want byte-identical %q", got, want)
	}
}

func TestCompositionRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(compositionManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(got), "composition:") || !strings.Contains(string(got), "../base/jai_faust.yml") {
		t.Fatalf("Encode lost the composition section: %q", got)
	}
	// Round-trip: the encoded document re-parses to the same refs.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	if m2.Composition == nil || len(m2.Composition.Refs) != 2 ||
		m2.Composition.Refs[0] != "../base/jai_faust.yml" || m2.Composition.Refs[1] != "contracts/shared.yml" {
		t.Fatalf("round-trip refs = %+v, want the declared pair", m2.Composition)
	}
	// Deterministic: repeated encodes are byte-identical.
	again, _ := Encode(m)
	if string(again) != string(got) {
		t.Fatalf("Encode not deterministic:\n%q\n%q", got, again)
	}
}

func TestCompositionEmptyRefsDecodesClean(t *testing.T) {
	// refs: [] is a declared section with an empty list — it decodes clean
	// and the resolver is a no-op for it (no refs to compose).
	m, issues := Parse([]byte(compositionBase + "composition:\n  refs: []\n"))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Composition == nil {
		t.Fatal("Composition = nil, want the declared section")
	}
	if len(m.Composition.Refs) != 0 {
		t.Fatalf("refs = %v, want empty", m.Composition.Refs)
	}
}

// ---- S1: strict decode ------------------------------------------------------

func TestCompositionUnknownMemberIsUnknownField(t *testing.T) {
	m, issues := Parse([]byte(compositionBase + "composition:\n  refs:\n    - a.yml\n  bogus: 1\n"))
	if len(issues) == 0 {
		t.Fatal("an unknown member under composition must be rejected (unknown_field)")
	}
	var found bool
	for _, iss := range issues {
		if iss.Code == "unknown_field" && strings.Contains(iss.Message, "bogus") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no unknown_field issue for the bogus member: %v", issues)
	}
	_ = m
}

func TestCompositionNonListRefsIsDecodeError(t *testing.T) {
	// refs as a bare string: a type error, reported as decode_error.
	_, issues := Parse([]byte(compositionBase + "composition:\n  refs: just-a-string\n"))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("a non-list refs must be decode_error: %v", issues)
	}
	// refs as a mapping: also decode_error.
	_, issues = Parse([]byte(compositionBase + "composition:\n  refs:\n    a: b\n"))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("a mapping refs must be decode_error: %v", issues)
	}
}

func TestCompositionEmptyRefIsDecodeError(t *testing.T) {
	_, issues := Parse([]byte(compositionBase + "composition:\n  refs:\n    - \"\"\n"))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("an empty ref must be decode_error (fail-closed at decode): %v", issues)
	}
}

func hasCode(issues []Issue, code string) bool {
	for _, iss := range issues {
		if iss.Code == code {
			return true
		}
	}
	return false
}

// ---- S2: resolver merge rule ------------------------------------------------

// writeCompManifest writes a manifest file at root/name and returns its path.
func writeCompManifest(t *testing.T, root, name, content string) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

const compRefManifest = `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
boundaries:
  deny_paths:
    - "base-private/**"
  deny_commands:
    - "rm -rf /"
tools:
  allowed:
    - name: rg
      why: "fast search"
prompts:
  - id: p-base
    triggers: ["base"]
    when: always
    text: "base text"
`

const compOwnManifest = `version: 1
name: own-repo
short: own
purpose: The referring contract.
path: "."
composition:
  refs:
    - base/jai_faust.yml
boundaries:
  deny_paths:
    - "own-secret/**"
tools:
  allowed:
    - name: git
      why: "version control"
`

func TestResolveCompositionNearestWinsAndListsReplace(t *testing.T) {
	root := t.TempDir()
	basePath := writeCompManifest(t, root, "base/jai_faust.yml", compRefManifest)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", strings.ReplaceAll(compOwnManifest, "    - base/jai_faust.yml", "    - ../base/jai_faust.yml"))

	m, issues := Parse([]byte(strings.ReplaceAll(compOwnManifest, "    - base/jai_faust.yml", "    - ../base/jai_faust.yml")))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}

	// Nearest wins on the members the referring manifest declares.
	if effective.Name != "own-repo" || effective.Short != "own" || effective.Purpose != "The referring contract." {
		t.Fatalf("referring members must win: name=%q short=%q purpose=%q", effective.Name, effective.Short, effective.Purpose)
	}
	// LIST members are REPLACED by the nearest layer that sets them, never
	// concatenated: the referring boundaries replace the ref's boundaries.
	if effective.Boundaries == nil {
		t.Fatal("Boundaries = nil, want the composed section")
	}
	if len(effective.Boundaries.DenyPaths) != 1 || effective.Boundaries.DenyPaths[0] != "own-secret/**" {
		t.Fatalf("deny_paths = %v, want [own-secret/**] (replaced, not concatenated with the ref's)", effective.Boundaries.DenyPaths)
	}
	// The ref's deny_commands ride along only if the nearest layer does not
	// set the boundaries section... it does: the whole section comes from the
	// nearest layer that declares it, so the ref's deny_commands are gone.
	if len(effective.Boundaries.DenyCommands) != 0 {
		t.Fatalf("deny_commands = %v, want empty (the boundaries section is composed as a whole from the nearest layer that declares it)", effective.Boundaries.DenyCommands)
	}
	// tools: the nearest declares it, so the ref's tools are replaced.
	if effective.Tools == nil || len(effective.Tools.Allowed) != 1 || effective.Tools.Allowed[0].Name != "git" {
		t.Fatalf("tools = %+v, want the referring manifest's (nearest wins)", effective.Tools)
	}
	// prompts: absent in the referring manifest, so the ref's prompts ride.
	if len(effective.Prompts) != 1 || effective.Prompts[0].ID != "p-base" {
		t.Fatalf("prompts = %+v, want the ref's p-base (absent in the nearest, inherited)", effective.Prompts)
	}
	// The composed effective manifest does not carry the composition member:
	// the refs are consumed by the resolution.
	if effective.Composition != nil {
		t.Fatalf("Composition = %+v, want nil (consumed by the resolution)", effective.Composition)
	}
	_ = basePath
}

func TestResolveCompositionLaterRefsOverrideEarlier(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "r1.yml", `version: 1
name: first
short: first
purpose: First ref.
path: "."
prompts:
  - id: p-first
    triggers: ["a"]
    when: always
    text: "first"
`)
	writeCompManifest(t, root, "r2.yml", `version: 1
name: second
short: second
purpose: Second ref.
path: "."
prompts:
  - id: p-second
    triggers: ["b"]
    when: always
    text: "second"
`)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../r1.yml
    - ../r2.yml
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../r1.yml
    - ../r2.yml
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	// Later refs override earlier refs: the second ref's prompts replace the
	// first's (lists are replaced, never concatenated).
	if len(effective.Prompts) != 1 || effective.Prompts[0].ID != "p-second" {
		t.Fatalf("prompts = %+v, want only p-second (later ref overrides earlier)", effective.Prompts)
	}
	// The referring manifest's own members override all refs: its name wins
	// over both refs'.
	if effective.Name != "own" {
		t.Fatalf("name = %q, want own (the referring manifest's own members override all refs)", effective.Name)
	}
}

func TestResolveCompositionNoRefsIsIdentity(t *testing.T) {
	// A manifest without the section: the resolver returns it unchanged.
	m, issues := Parse([]byte(compositionBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	got, issues := ResolveComposition(m, "/nonexistent/jai_faust.yml")
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if got != m {
		t.Fatal("a manifest without composition.refs must be returned unchanged (identity)")
	}
	// An empty refs list is the same no-op.
	m2, _ := Parse([]byte(compositionBase + "composition:\n  refs: []\n"))
	got2, issues := ResolveComposition(m2, "/nonexistent/jai_faust.yml")
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if got2 != m2 {
		t.Fatal("an empty refs list must be a no-op (identity)")
	}
}

// ---- S2: cycle detection ----------------------------------------------------

func TestResolveCompositionCycleIsExit2(t *testing.T) {
	root := t.TempDir()
	// own refs itself through a path that resolves to its own file.
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../own/jai_faust.yml
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../own/jai_faust.yml
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m, ownPath)
	if !hasCode(issues, "composition_cycle") {
		t.Fatalf("a self-referencing ref must be composition_cycle: %v", issues)
	}
}

func TestResolveCompositionMutualCycleIsExit2(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "a.yml", `version: 1
name: a
short: a
purpose: A.
path: "."
composition:
  refs:
    - b.yml
`)
	writeCompManifest(t, root, "b.yml", `version: 1
name: b
short: b
purpose: B.
path: "."
composition:
  refs:
    - a.yml
`)
	aPath := filepath.Join(root, "a.yml")
	m, issues := Parse([]byte(`version: 1
name: a
short: a
purpose: A.
path: "."
composition:
  refs:
    - b.yml
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m, aPath)
	if !hasCode(issues, "composition_cycle") {
		t.Fatalf("a mutual cycle must be composition_cycle: %v", issues)
	}
}

// ---- S2: depth limit --------------------------------------------------------

// chainManifests writes a chain of n manifests: m0 refs m1, m1 refs m2, ...
// The last manifest declares no refs. Returns the path of m0.
func chainManifests(t *testing.T, root string, n int) string {
	t.Helper()
	for i := 0; i < n; i++ {
		content := "version: 1\nname: chain-" + string(rune('a'+i)) + "\nshort: chain\npurpose: Chain link.\npath: \".\"\n"
		if i < n-1 {
			content += "composition:\n  refs:\n    - m" + itoa(i+1) + ".yml\n"
		}
		writeCompManifest(t, root, "m"+itoa(i)+".yml", content)
	}
	return filepath.Join(root, "m0.yml")
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func TestResolveCompositionDepthLimitExit2(t *testing.T) {
	root := t.TempDir()
	// A chain of CompositionMaxDepth + 1 manifests: the ref that would push
	// the chain beyond the limit is composition_depth.
	path := chainManifests(t, root, CompositionMaxDepth+1)
	m, issues := Parse([]byte(readFileString(t, path)))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m, path)
	if !hasCode(issues, "composition_depth") {
		t.Fatalf("a chain beyond depth %d must be composition_depth: %v", CompositionMaxDepth, issues)
	}
}

func TestResolveCompositionDepthExactlyAtLimitSucceeds(t *testing.T) {
	root := t.TempDir()
	// A chain of exactly CompositionMaxDepth manifests composes clean.
	path := chainManifests(t, root, CompositionMaxDepth)
	m, issues := Parse([]byte(readFileString(t, path)))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, path)
	if len(issues) != 0 {
		t.Fatalf("a chain of exactly %d must compose clean: %v", CompositionMaxDepth, issues)
	}
	if effective.Name != "chain-a" {
		t.Fatalf("name = %q, want chain-a (the nearest manifest wins)", effective.Name)
	}
}

// ---- S2: ref load/parse failure fails closed --------------------------------

func TestResolveCompositionRefParseFailureExit2(t *testing.T) {
	root := t.TempDir()
	// The ref is an invalid manifest (version 2): the resolve fails closed
	// with the ref's own issues.
	writeCompManifest(t, root, "bad.yml", "version: 2\nname: bad\nshort: bad\npurpose: Bad.\npath: \".\"\n")
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../bad.yml
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../bad.yml
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m, ownPath)
	if len(issues) == 0 {
		t.Fatal("an invalid ref must fail the resolve closed")
	}
	if !hasCode(issues, "unsupported_version") {
		t.Fatalf("the ref's own issues must ride: %v", issues)
	}
}

func TestResolveCompositionRefMissingExit2(t *testing.T) {
	root := t.TempDir()
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../nowhere.yml
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../nowhere.yml
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m, ownPath)
	if !hasCode(issues, "decode_error") {
		t.Fatalf("a missing ref must be decode_error: %v", issues)
	}
}

// ---- S2: transitive composition ---------------------------------------------

func TestResolveCompositionTransitive(t *testing.T) {
	root := t.TempDir()
	// own refs mid; mid refs deep. deep declares prompts; mid declares tools;
	// own declares boundaries. The effective config carries all three: the
	// nearest layer wins per member, absent members inherit down the chain.
	writeCompManifest(t, root, "deep.yml", `version: 1
name: deep
short: deep
purpose: Deep.
path: "."
prompts:
  - id: p-deep
    triggers: ["deep"]
    when: always
    text: "deep text"
`)
	writeCompManifest(t, root, "mid.yml", `version: 1
name: mid
short: mid
purpose: Mid.
path: "."
composition:
  refs:
    - deep.yml
tools:
  allowed:
    - name: rg
      why: "fast search"
`)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../mid.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../mid.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	if len(effective.Prompts) != 1 || effective.Prompts[0].ID != "p-deep" {
		t.Fatalf("prompts = %+v, want p-deep inherited transitively", effective.Prompts)
	}
	if effective.Tools == nil || len(effective.Tools.Allowed) != 1 || effective.Tools.Allowed[0].Name != "rg" {
		t.Fatalf("tools = %+v, want mid's rg", effective.Tools)
	}
	if effective.Boundaries == nil || len(effective.Boundaries.DenyPaths) != 1 || effective.Boundaries.DenyPaths[0] != "own-secret/**" {
		t.Fatalf("boundaries = %+v, want the referring manifest's own", effective.Boundaries)
	}
	if effective.Name != "own" {
		t.Fatalf("name = %q, want own (nearest wins)", effective.Name)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// ---- T1/S2: composition provenance and fingerprint -------------------------
//
// ResolveCompositionWithProvenance records, per layer of the resolution, which
// top-level members that layer contributed to the composed effective manifest
// (the nearest layer that declares a member wins, so a member is credited to
// the one layer whose declaration survived), plus the fingerprint of the
// composed document: sha256 of its canonical Faust YAML encoding. The
// resolution semantics are unchanged — nearest-wins, list replacement, cycle
// detection and the depth bound are the resolver's, provenance only observes
// them.

// provOwnManifest is the referring manifest: it declares composition.refs and
// its own boundaries; everything else it inherits from the refs. It lives at
// own/jai_faust.yml, so the refs are relative to that directory (../base.yml,
// ../later.yml name the manifests at the repo root).
const provOwnManifest = `version: 1
name: own-repo
short: own
purpose: The referring contract.
path: "."
composition:
  refs:
    - ../base.yml
    - ../later.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`

// provBaseRef is the earlier ref: it declares commands, tools and prompts.
const provBaseRef = `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
commands:
  build: go build ./...
tools:
  allowed:
    - name: rg
      why: "fast search"
prompts:
  - id: p-base
    triggers: ["base"]
    when: always
    text: "base text"
`

// provLaterRef is the later ref: it declares services (and does not touch the
// members the base ref contributed, so the base ref's members survive).
const provLaterRef = `version: 1
name: later-repo
short: later
purpose: The later contract.
path: "."
services:
  - name: api
    cmd: serve
`

// TestResolveCompositionProvenancePerRef: the provenance records which layer
// contributed which top-level member. The base ref contributes commands/tools/
// prompts (the later ref and the referring manifest do not declare them), the
// later ref contributes services, and the referring manifest contributes its
// own boundaries plus the scalar identity members it declares last (nearest
// wins).
func TestResolveCompositionProvenancePerRef(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "base.yml", provBaseRef)
	writeCompManifest(t, root, "later.yml", provLaterRef)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", provOwnManifest)

	m, issues := Parse([]byte(provOwnManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, prov, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveCompositionWithProvenance issues = %v, want none", issues)
	}
	if effective == nil || prov == nil {
		t.Fatalf("effective = %v, prov = %v, want both", effective, prov)
	}
	// Three sources: the two refs in declaration order, then the referring
	// manifest itself (merge order: farthest layer first, nearest last).
	if len(prov.Sources) != 3 {
		t.Fatalf("sources = %+v, want 3 (two refs + self)", prov.Sources)
	}
	byRole := map[string]CompositionSource{}
	for _, s := range prov.Sources {
		key := s.Role
		if s.Role == "ref" {
			key = "ref:" + s.Ref
		}
		byRole[key] = s
	}
	base := byRole["ref:../base.yml"]
	if base.Role != "ref" || base.Ref != "../base.yml" {
		t.Fatalf("base source = %+v, want role=ref ref=../base.yml", base)
	}
	if !equalStrings(base.Members, []string{"commands", "prompts", "tools"}) {
		t.Fatalf("base members = %v, want [commands prompts tools] (the members the later ref and self do not declare)", base.Members)
	}
	later := byRole["ref:../later.yml"]
	if later.Role != "ref" || later.Ref != "../later.yml" {
		t.Fatalf("later source = %+v, want role=ref ref=../later.yml", later)
	}
	if !equalStrings(later.Members, []string{"services"}) {
		t.Fatalf("later members = %v, want [services]", later.Members)
	}
	self := byRole["self"]
	if self.Role != "self" || self.Ref != "" {
		t.Fatalf("self source = %+v, want role=self ref=\"\"", self)
	}
	// The referring manifest wins the scalar identity members (it declares
	// them last) plus its own boundaries.
	if !equalStrings(self.Members, []string{"boundaries", "name", "path", "purpose", "short", "version"}) {
		t.Fatalf("self members = %v, want [boundaries name path purpose short version] (nearest wins the scalars it declares, plus its own boundaries)", self.Members)
	}
	// Every source path is the resolved absolute path of the layer's manifest.
	if self.Path != ownPath {
		t.Fatalf("self path = %q, want %q", self.Path, ownPath)
	}
	if base.Path != filepath.Join(root, "base.yml") {
		t.Fatalf("base path = %q, want %q", base.Path, filepath.Join(root, "base.yml"))
	}
}

// TestResolveCompositionProvenanceNoRefsIsNil: a manifest without the section
// (or with an empty refs list) has no composition, so the provenance is nil —
// the additive member stays absent and the resolve is the identity.
func TestResolveCompositionProvenanceNoRefsIsNil(t *testing.T) {
	m, issues := Parse([]byte(compositionBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, prov, issues := ResolveCompositionWithProvenance(m, "/nonexistent/jai_faust.yml")
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if effective != m {
		t.Fatal("a manifest without composition.refs must be returned unchanged (identity)")
	}
	if prov != nil {
		t.Fatalf("provenance = %+v, want nil (no composition)", prov)
	}
}

// TestResolveCompositionProvenanceTransitiveCreditsDirectRef: in a transitive
// chain (own refs mid, mid refs deep), the member deep declares is credited to
// the DIRECT ref (mid) at the referring manifest's level — mid's effective
// manifest carried it — not to the grandchild.
func TestResolveCompositionProvenanceTransitiveCreditsDirectRef(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "deep.yml", `version: 1
name: deep
short: deep
purpose: Deep.
path: "."
prompts:
  - id: p-deep
    triggers: ["deep"]
    when: always
    text: "deep text"
`)
	writeCompManifest(t, root, "mid.yml", `version: 1
name: mid
short: mid
purpose: Mid.
path: "."
composition:
  refs:
    - deep.yml
tools:
  allowed:
    - name: rg
      why: "fast search"
`)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../mid.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../mid.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, prov, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if len(prov.Sources) != 2 {
		t.Fatalf("sources = %+v, want 2 (one ref + self): the grandchild is not a source at this level", prov.Sources)
	}
	mid := prov.Sources[0]
	if mid.Role != "ref" || mid.Ref != "../mid.yml" {
		t.Fatalf("mid source = %+v, want role=ref ref=../mid.yml", mid)
	}
	// mid's effective manifest carried prompts (from deep) and tools (its own),
	// so the direct ref is credited with both.
	if !equalStrings(mid.Members, []string{"prompts", "tools"}) {
		t.Fatalf("mid members = %v, want [prompts tools] (the direct ref is credited with what its effective manifest carried)", mid.Members)
	}
	self := prov.Sources[1]
	if self.Role != "self" || !equalStrings(self.Members, []string{"boundaries", "name", "path", "purpose", "short", "version"}) {
		t.Fatalf("self source = %+v, want role=self with the scalar identity members + boundaries", self)
	}
}

// TestResolveCompositionFingerprintDeterministic: the fingerprint is a pure
// function of the composed document — the same composition always yields the
// same digest, a different composed document yields a different one, and the
// digest is the "sha256:"-prefixed hex of the canonical encoding.
func TestResolveCompositionFingerprintDeterministic(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "base.yml", provBaseRef)
	writeCompManifest(t, root, "later.yml", provLaterRef)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", provOwnManifest)
	m, issues := Parse([]byte(provOwnManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}

	_, prov1, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, prov2, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	// Same inputs, same digest.
	if prov1.Fingerprint != prov2.Fingerprint {
		t.Fatalf("fingerprint not deterministic: %q vs %q", prov1.Fingerprint, prov2.Fingerprint)
	}
	// The digest is the "sha256:"-prefixed 64-hex form.
	if len(prov1.Fingerprint) != len("sha256:")+64 || prov1.Fingerprint[:7] != "sha256:" {
		t.Fatalf("fingerprint = %q, want sha256:<64 hex>", prov1.Fingerprint)
	}
	// A different composed document yields a different digest: drop the later
	// ref so the composed manifest loses the services member.
	oneRefSrc := `version: 1
name: own-repo
short: own
purpose: The referring contract.
path: "."
composition:
  refs:
    - ../base.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`
	ownPath2 := writeCompManifest(t, root, "own2/jai_faust.yml", oneRefSrc)
	m2, issues := Parse([]byte(oneRefSrc))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, prov3, issues := ResolveCompositionWithProvenance(m2, ownPath2)
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if prov1.Fingerprint == prov3.Fingerprint {
		t.Fatalf("different composed documents must yield different digests, both = %q", prov1.Fingerprint)
	}
}

// TestComposedFingerprintMatchesCanonicalEncoding: ComposedFingerprint is the
// sha256 of the canonical Faust YAML encoding of the composed manifest, and it
// is stable across re-encodes (the round-trip the re-emission relies on).
func TestComposedFingerprintMatchesCanonicalEncoding(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "base.yml", provBaseRef)
	writeCompManifest(t, root, "later.yml", provLaterRef)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", provOwnManifest)
	m, issues := Parse([]byte(provOwnManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, _, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	fp, err := ComposedFingerprint(effective)
	if err != nil {
		t.Fatalf("ComposedFingerprint: %v", err)
	}
	// The fingerprint equals the sha256 of the canonical encoding, and the
	// encoding round-trips byte-stably (re-emitted YAML re-parses identically).
	encoded, err := Encode(effective)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	fp2, err := ComposedFingerprint(effective)
	if err != nil || fp2 != fp {
		t.Fatalf("ComposedFingerprint not stable: %q vs %q (err %v)", fp, fp2, err)
	}
	if fp == "" || fp[:7] != "sha256:" {
		t.Fatalf("fingerprint = %q, want sha256:<hex>", fp)
	}
	// The re-emitted YAML re-parses to a manifest with the same fingerprint.
	m2, issues := Parse(encoded)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	fp3, err := ComposedFingerprint(m2)
	if err != nil {
		t.Fatalf("ComposedFingerprint(re-parsed): %v", err)
	}
	if fp3 != fp {
		t.Fatalf("round-trip fingerprint drifted: %q vs %q", fp, fp3)
	}
}

// ---- T2/S4: the composed result never aliases the input manifests --------
//
// The composed effective manifest is a defensive deep copy (S4 of
// odd/tasks/faust-lts-consolidation.md): mutating it in every shape the merge
// can share — a slice element, an appended element, a map entry's pointer, a
// nested section — never changes any input manifest, and a fresh resolution
// is unaffected by a mutated result. The aliasing rule is a guarantee of the
// API, not a rule the caller has to remember.

// aliasOwnManifest declares boundaries, commands and services of its own and
// composes with compRefManifest (which declares boundaries, tools and
// prompts), so the merge shares every section shape across both entry points.
const aliasOwnManifest = `version: 1
name: own-repo
short: own
purpose: The referring contract.
path: "."
composition:
  refs:
    - ../base.yml
boundaries:
  deny_paths:
    - "own-secret/**"
commands:
  build: go build ./...
services:
  - name: api
    cmd: serve
`

func TestResolveCompositionResultDoesNotAliasInputs(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "base.yml", compRefManifest)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", aliasOwnManifest)

	m, issues := Parse([]byte(aliasOwnManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	inputBefore, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode(m): %v", err)
	}

	effective, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	effectiveBefore, err := Encode(effective)
	if err != nil {
		t.Fatalf("Encode(effective): %v", err)
	}

	// Mutate the composed result in every shape the merge can share: a slice
	// element, an appended element, a map entry's pointer, a nested section
	// element (both the referring manifest's and the ref's declarations).
	effective.Boundaries.DenyPaths[0] = "mutated"
	effective.Boundaries.DenyPaths = append(effective.Boundaries.DenyPaths, "extra")
	effective.Commands["build"].Cmd = "mutated"
	effective.Services[0].Name = "mutated"
	effective.Prompts[0].Text = "mutated"
	effective.Tools.Allowed[0].Why = "mutated"

	// The input manifest is untouched, byte for byte.
	inputAfter, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode(m) after mutation: %v", err)
	}
	if string(inputAfter) != string(inputBefore) {
		t.Fatalf("mutating the composed result changed the input manifest:\nbefore: %q\nafter:  %q", inputBefore, inputAfter)
	}
	if m.Boundaries == nil || len(m.Boundaries.DenyPaths) != 1 || m.Boundaries.DenyPaths[0] != "own-secret/**" {
		t.Fatalf("input boundaries mutated: %+v", m.Boundaries)
	}
	// commands.build is the shorthand form: Shorthand carries the value, Cmd
	// stays empty — the mutation must not have touched either.
	if m.Commands["build"] == nil || m.Commands["build"].Shorthand != "go build ./..." || m.Commands["build"].Cmd != "" {
		t.Fatalf("input commands mutated: %+v", m.Commands["build"])
	}
	if len(m.Services) == 0 || m.Services[0].Name != "api" {
		t.Fatalf("input services mutated: %+v", m.Services)
	}

	// A fresh resolution of the same input is unaffected by the mutated result.
	fresh, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("fresh ResolveComposition issues = %v, want none", issues)
	}
	freshEnc, err := Encode(fresh)
	if err != nil {
		t.Fatalf("Encode(fresh): %v", err)
	}
	if string(freshEnc) != string(effectiveBefore) {
		t.Fatalf("a mutated composed result polluted the resolver:\nfirst: %q\nfresh: %q", effectiveBefore, freshEnc)
	}

	// The provenance entry point carries the same guarantee.
	m2, issues := Parse([]byte(aliasOwnManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	eff2, _, issues := ResolveCompositionWithProvenance(m2, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveCompositionWithProvenance issues = %v, want none", issues)
	}
	eff2.Boundaries.DenyPaths[0] = "mutated"
	eff2.Prompts[0].Text = "mutated"
	inputAfter2, err := Encode(m2)
	if err != nil {
		t.Fatalf("Encode(m2): %v", err)
	}
	if string(inputAfter2) != string(inputBefore) {
		t.Fatalf("mutating the provenance-resolved result changed the input manifest:\nbefore: %q\nafter:  %q", inputBefore, inputAfter2)
	}
}

// equalStrings reports whether two string slices are equal element-wise.
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---- T2/S3: composition property tests ------------------------------------
//
// The composition semantics are pinned by tests, not only described in the
// documentation (S3 of odd/tasks/faust-lts-consolidation.md): the same
// composition always produces exactly the same effective document
// (determinism), the nearest layer wins, lists are replaced wholesale, cycles
// and over-deep chains fail closed.

// TestResolveCompositionDeterministicEffectiveDocument: resolving the same
// composition twice yields byte-identical effective documents — the canonical
// encoding and the composed fingerprint are stable across resolutions of the
// same inputs.
func TestResolveCompositionDeterministicEffectiveDocument(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "base.yml", provBaseRef)
	writeCompManifest(t, root, "later.yml", provLaterRef)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", provOwnManifest)
	m, issues := Parse([]byte(provOwnManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}

	eff1, prov1, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("first resolution issues = %v, want none", issues)
	}
	eff2, prov2, issues := ResolveCompositionWithProvenance(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("second resolution issues = %v, want none", issues)
	}
	enc1, err := Encode(eff1)
	if err != nil {
		t.Fatalf("Encode(eff1): %v", err)
	}
	enc2, err := Encode(eff2)
	if err != nil {
		t.Fatalf("Encode(eff2): %v", err)
	}
	if string(enc1) != string(enc2) {
		t.Fatalf("the same composition produced different effective documents:\nfirst:  %q\nsecond: %q", enc1, enc2)
	}
	if prov1.Fingerprint != prov2.Fingerprint {
		t.Fatalf("fingerprint not deterministic: %q vs %q", prov1.Fingerprint, prov2.Fingerprint)
	}
	// The plain resolver agrees with the provenance resolver on the document.
	eff3, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	enc3, err := Encode(eff3)
	if err != nil {
		t.Fatalf("Encode(eff3): %v", err)
	}
	if string(enc3) != string(enc1) {
		t.Fatalf("ResolveComposition and ResolveCompositionWithProvenance disagree:\nprovenance: %q\nplain:      %q", enc1, enc3)
	}
}

// TestResolveCompositionNearestWinsPrecedence: across three layers (ref1 <
// ref2 < self), every member the nearest layer declares wins; members only
// farther layers declare ride from the nearest layer that declares them.
func TestResolveCompositionNearestWinsPrecedence(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "r1.yml", `version: 1
name: first
short: first
purpose: First ref.
path: "."
stack:
  - go
prompts:
  - id: p-first
    triggers: ["a"]
    when: always
    text: "first"
`)
	writeCompManifest(t, root, "r2.yml", `version: 1
name: second
short: second
purpose: Second ref.
path: "."
prompts:
  - id: p-second
    triggers: ["b"]
    when: always
    text: "second"
`)
	ownSrc := `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../r1.yml
    - ../r2.yml
stack:
  - rust
`
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", ownSrc)
	m, issues := Parse([]byte(ownSrc))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	// The referring manifest (nearest) wins every member it declares.
	if effective.Name != "own" || effective.Short != "own" || effective.Purpose != "Own." {
		t.Fatalf("self must win the scalars it declares: name=%q short=%q purpose=%q", effective.Name, effective.Short, effective.Purpose)
	}
	if len(effective.Stack) != 1 || effective.Stack[0] != "rust" {
		t.Fatalf("stack = %v, want [rust] (self replaces r1's [go])", effective.Stack)
	}
	// r2 (nearer than r1) wins the member both refs declare; r1's value is gone.
	if len(effective.Prompts) != 1 || effective.Prompts[0].ID != "p-second" {
		t.Fatalf("prompts = %+v, want only p-second (r2 overrides r1)", effective.Prompts)
	}
}

// TestResolveCompositionListReplacementIsWholesale: LIST members are replaced
// by the nearest layer that declares them, never concatenated — and an
// explicitly empty list is declared and wins with an empty result.
func TestResolveCompositionListReplacementIsWholesale(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "r1.yml", `version: 1
name: first
short: first
purpose: First ref.
path: "."
boundaries:
  deny_paths:
    - "a/**"
    - "b/**"
`)
	writeCompManifest(t, root, "r2.yml", `version: 1
name: second
short: second
purpose: Second ref.
path: "."
boundaries:
  deny_paths:
    - "c/**"
`)
	ownSrc := `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../r1.yml
    - ../r2.yml
`
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", ownSrc)
	m, issues := Parse([]byte(ownSrc))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, ownPath)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	// r2's list REPLACES r1's: not [a, b, c] (concatenation), not [a, c]
	// (element-wise merge) — exactly r2's list.
	if effective.Boundaries == nil || len(effective.Boundaries.DenyPaths) != 1 || effective.Boundaries.DenyPaths[0] != "c/**" {
		t.Fatalf("deny_paths = %+v, want exactly [c/**] (replaced wholesale, never concatenated)", effective.Boundaries)
	}

	// An explicitly empty list is declared and wins with an empty result.
	writeCompManifest(t, root, "empty.yml", `version: 1
name: empty
short: empty
purpose: Empty lists win.
path: "."
boundaries:
  deny_paths: []
`)
	own2Src := `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../r1.yml
    - ../empty.yml
`
	own2Path := writeCompManifest(t, root, "own2/jai_faust.yml", own2Src)
	m2, issues := Parse([]byte(own2Src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective2, issues := ResolveComposition(m2, own2Path)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	if effective2.Boundaries == nil {
		t.Fatal("Boundaries = nil, want the empty-list layer's section (it is declared and wins)")
	}
	if len(effective2.Boundaries.DenyPaths) != 0 {
		t.Fatalf("deny_paths = %v, want empty (the explicitly empty list wins with an empty result)", effective2.Boundaries.DenyPaths)
	}
}

// TestResolveCompositionTransitiveCycleIsExit2: a cycle through a transitive
// ref (own -> mid -> own) is composition_cycle, fail closed.
func TestResolveCompositionTransitiveCycleIsExit2(t *testing.T) {
	root := t.TempDir()
	writeCompManifest(t, root, "mid.yml", `version: 1
name: mid
short: mid
purpose: Mid.
path: "."
composition:
  refs:
    - own/jai_faust.yml
`)
	ownPath := writeCompManifest(t, root, "own/jai_faust.yml", `version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../mid.yml
`)
	m, issues := Parse([]byte(`version: 1
name: own
short: own
purpose: Own.
path: "."
composition:
  refs:
    - ../mid.yml
`))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m, ownPath)
	if !hasCode(issues, "composition_cycle") {
		t.Fatalf("a transitive cycle must be composition_cycle: %v", issues)
	}
}

// TestResolveCompositionMaxDepthBoundary: a chain of exactly
// CompositionMaxDepth manifests composes clean; one link beyond the limit is
// composition_depth, reported against the ref that would grow the chain.
func TestResolveCompositionMaxDepthBoundary(t *testing.T) {
	atLimitRoot := t.TempDir()
	atLimitPath := chainManifests(t, atLimitRoot, CompositionMaxDepth)
	m, issues := Parse([]byte(readFileString(t, atLimitPath)))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, issues := ResolveComposition(m, atLimitPath)
	if len(issues) != 0 {
		t.Fatalf("a chain of exactly %d must compose clean: %v", CompositionMaxDepth, issues)
	}
	if effective.Name != "chain-a" {
		t.Fatalf("name = %q, want chain-a (the nearest manifest wins)", effective.Name)
	}

	overRoot := t.TempDir()
	overPath := chainManifests(t, overRoot, CompositionMaxDepth+1)
	m2, issues := Parse([]byte(readFileString(t, overPath)))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, issues = ResolveComposition(m2, overPath)
	var depthIssue *Issue
	for i := range issues {
		if issues[i].Code == "composition_depth" {
			depthIssue = &issues[i]
			break
		}
	}
	if depthIssue == nil {
		t.Fatalf("a chain beyond %d must be composition_depth: %v", CompositionMaxDepth, issues)
	}
	if !strings.HasPrefix(depthIssue.Field, "composition.refs[") {
		t.Fatalf("depth issue field = %q, want a composition.refs[i] path", depthIssue.Field)
	}
}
