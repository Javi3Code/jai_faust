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
    - "base-secret/**"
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
