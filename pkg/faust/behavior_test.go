// Behavioral tests for the public library surface (T5, S3+S4 of the
// faust-external-review-consolidation work; context: SPEC.md §7 Composition
// and §8 Profiles and the CHANGELOG.md v1.9.0/v2.0.0 entries): they exercise the whole
// curated API — parse, validate, composition with provenance + fingerprint,
// agent-spec resolution and the served contract — through the PUBLIC API
// only (this is the external test package faust_test, so nothing internal
// is reachable). The facade must not reimplement logic: these tests pin the
// observable behavior a consumer gets from pkg/faust.
package faust_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	faust "github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

const cleanManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// ── parse ──────────────────────────────────────────────────────────────────

func TestParseManifestClean(t *testing.T) {
	m, issues := faust.ParseManifest([]byte(cleanManifest))
	if len(issues) != 0 {
		t.Fatalf("ParseManifest issues = %v, want none", issues)
	}
	if m == nil || m.Version != 1 || m.Name != "demo" || m.Short != "demo" {
		t.Fatalf("parsed manifest = %+v, want the declared document", m)
	}
}

func TestParseManifestUnknownFieldFailsClosed(t *testing.T) {
	doc := cleanManifest + "bogus_member: 1\n"
	_, issues := faust.ParseManifest([]byte(doc))
	if len(issues) == 0 {
		t.Fatal("an unknown top-level member must fail closed, got no issues")
	}
	if issues[0].Code != "unknown_field" {
		t.Fatalf("issue code = %q, want unknown_field (the strict decoder contract)", issues[0].Code)
	}
}

// ── validate ───────────────────────────────────────────────────────────────

// writeFixture writes name/content into dir and returns the absolute path.
func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatalf("cannot write fixture %s: %v", p, err)
	}
	return p
}

func TestValidateManifestClean(t *testing.T) {
	dir := t.TempDir()
	mp := writeFixture(t, dir, "jai_faust.yml", cleanManifest)
	res := faust.Validate(faust.ValidateOptions{
		ManifestPath: mp,
		// A machine config that does not exist: the default whitelist applies
		// deterministically, independent of the host's config.
		ConfigPath: filepath.Join(dir, "machine-config.yml"),
	})
	if res.NotFound {
		t.Fatalf("Validate reported the fixture manifest as not found")
	}
	if len(res.Violations) != 0 {
		t.Fatalf("Validate violations = %v, want none for a clean manifest", res.Violations)
	}
	if res.Manifest == nil || res.Manifest.Name != "demo" {
		t.Fatalf("Validate did not carry the decoded manifest: %+v", res.Manifest)
	}
}

func TestValidateManifestMissingName(t *testing.T) {
	dir := t.TempDir()
	doc := strings.Replace(cleanManifest, "name: demo\n", "", 1)
	mp := writeFixture(t, dir, "jai_faust.yml", doc)
	res := faust.Validate(faust.ValidateOptions{
		ManifestPath: mp,
		ConfigPath:   filepath.Join(dir, "machine-config.yml"),
	})
	var found bool
	for _, v := range res.Violations {
		if v.Code == "missing_field" && v.Field == "name" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a missing_field violation on name, got %v", res.Violations)
	}
}

// ── composition: provenance + fingerprint ──────────────────────────────────

const baseManifest = `version: 1
name: base-repo
short: base
purpose: The base purpose.
path: "."
`

const referringManifest = `version: 1
name: app
short: app
path: "."
composition:
  refs:
    - base.yml
`

func TestResolveCompositionWithProvenance(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "base.yml", baseManifest)
	mp := writeFixture(t, dir, "jai_faust.yml", referringManifest)

	m, issues := faust.ParseManifest([]byte(referringManifest))
	if len(issues) != 0 {
		t.Fatalf("ParseManifest issues = %v, want none", issues)
	}
	composed, prov, issues := faust.ResolveCompositionWithProvenance(m, mp)
	if len(issues) != 0 {
		t.Fatalf("ResolveCompositionWithProvenance issues = %v, want none", issues)
	}
	// Nearest wins: the referring manifest's own members override the ref;
	// members the referring manifest does not declare ride from the ref.
	if composed.Name != "app" {
		t.Fatalf("composed name = %q, want %q (nearest wins)", composed.Name, "app")
	}
	if composed.Purpose != "The base purpose." {
		t.Fatalf("composed purpose = %q, want the ref's %q (undeclared members ride)", composed.Purpose, "The base purpose.")
	}
	// Provenance: the ref layer contributed the undeclared member, the
	// referring layer contributed its own.
	if prov == nil {
		t.Fatal("provenance = nil, want the per-ref record")
	}
	if len(prov.Sources) != 2 {
		t.Fatalf("provenance sources = %d, want 2 (ref, then self)", len(prov.Sources))
	}
	if prov.Sources[0].Role != "ref" || prov.Sources[0].Ref != "base.yml" {
		t.Fatalf("sources[0] = %+v, want the ref layer", prov.Sources[0])
	}
	if !contains(prov.Sources[0].Members, "purpose") {
		t.Fatalf("the ref layer must be credited for the member it contributed: %v", prov.Sources[0].Members)
	}
	if prov.Sources[1].Role != "self" || prov.Sources[1].Ref != "" {
		t.Fatalf("sources[1] = %+v, want the referring manifest itself", prov.Sources[1])
	}
	if !contains(prov.Sources[1].Members, "name") {
		t.Fatalf("the referring layer must be credited for the member it contributed: %v", prov.Sources[1].Members)
	}
	// Fingerprint: the composed document's identity, stable across reruns.
	if !strings.HasPrefix(prov.Fingerprint, "sha256:") || len(prov.Fingerprint) != len("sha256:")+64 {
		t.Fatalf("fingerprint = %q, want \"sha256:\" + 64 hex chars", prov.Fingerprint)
	}
	again, _, issues := faust.ResolveCompositionWithProvenance(m, mp)
	if len(issues) != 0 {
		t.Fatalf("second resolution issues = %v, want none", issues)
	}
	fp2, err := faust.ComposedFingerprint(again)
	if err != nil {
		t.Fatalf("ComposedFingerprint: %v", err)
	}
	if fp2 != prov.Fingerprint {
		t.Fatalf("fingerprint is not deterministic: %q vs %q", fp2, prov.Fingerprint)
	}
	// The plain resolver agrees with the provenance resolver on the result.
	plain, issues := faust.ResolveComposition(m, mp)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	if plain.Name != composed.Name || plain.Purpose != composed.Purpose {
		t.Fatalf("ResolveComposition and ResolveCompositionWithProvenance disagree: %+v vs %+v", plain, composed)
	}
}

// richIdentityManifest carries every reference-typed member shape the
// identity-path copy must cover: a string slice (stack), a map of pointers
// (commands) and a nested pointer section with a string slice inside
// (boundaries.deny_paths).
const richIdentityManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
stack:
  - go
commands:
  build: go build ./...
boundaries:
  deny_paths:
    - "secrets/**"
`

// TestResolveCompositionIdentityAlwaysCopies pins the always-copy contract
// on the composition face (external re-evaluation follow-up): a manifest
// without composition.refs takes the identity path, and the result is a
// content-identical defensive deep copy — never the caller's own document —
// so mutating the result (including through its nested reference-typed
// members) never changes the input.
func TestResolveCompositionIdentityAlwaysCopies(t *testing.T) {
	dir := t.TempDir()
	mp := writeFixture(t, dir, "jai_faust.yml", richIdentityManifest)

	m, issues := faust.ParseManifest([]byte(richIdentityManifest))
	if len(issues) != 0 {
		t.Fatalf("ParseManifest issues = %v, want none", issues)
	}
	composed, issues := faust.ResolveComposition(m, mp)
	if len(issues) != 0 {
		t.Fatalf("ResolveComposition issues = %v, want none", issues)
	}
	if composed == m {
		t.Fatalf("identity path returned the caller's own document (%p): resolution must ALWAYS return a defensive deep copy, identity path included", composed)
	}
	// Content-identical to the input: the identity result is the same
	// document, just not the same object.
	if composed.Name != m.Name || composed.Purpose != m.Purpose || len(composed.Stack) != 1 || composed.Stack[0] != "go" {
		t.Fatalf("identity-path result is not content-identical to the input: %+v vs %+v", composed, m)
	}
	if composed.Boundaries == nil || len(composed.Boundaries.DenyPaths) != 1 || composed.Boundaries.DenyPaths[0] != "secrets/**" {
		t.Fatalf("identity-path result lost the boundaries member: %+v", composed.Boundaries)
	}
	if composed.Commands["build"] == nil {
		t.Fatal("identity-path result lost the commands member")
	}
	// Mutate the result through every reference-typed member it carries:
	// scalars, the stack slice, the commands map and the nested boundaries
	// section (pointer + slice inside).
	composed.Name = "mutated"
	composed.Stack[0] = "mutated"
	composed.Boundaries.DenyPaths[0] = "mutated/**"
	delete(composed.Commands, "build")
	// The input must be untouched everywhere: a shallow or aliased copy
	// would leak at least one of these mutations back into m.
	if m.Name != "demo" {
		t.Errorf("input name changed to %q: the identity-path result aliases the input", m.Name)
	}
	if m.Stack[0] != "go" {
		t.Errorf("input stack changed to %v: the identity-path result aliases the input's stack slice", m.Stack)
	}
	if m.Boundaries == nil || m.Boundaries.DenyPaths[0] != "secrets/**" {
		t.Errorf("input boundaries changed to %+v: the identity-path result aliases the input's nested sections", m.Boundaries)
	}
	if m.Commands["build"] == nil {
		t.Error("input commands lost build: the identity-path result aliases the input's commands map")
	}

	// The provenance variant keeps the same contract: content-identical
	// defensive deep copy on the identity path, nil provenance.
	m2, issues := faust.ParseManifest([]byte(richIdentityManifest))
	if len(issues) != 0 {
		t.Fatalf("ParseManifest issues = %v, want none", issues)
	}
	composed2, prov, issues := faust.ResolveCompositionWithProvenance(m2, mp)
	if len(issues) != 0 || prov != nil {
		t.Fatalf("ResolveCompositionWithProvenance identity = prov %+v, issues %+v, want nil/none", prov, issues)
	}
	if composed2 == m2 {
		t.Fatalf("identity path returned the caller's own document (%p): resolution must ALWAYS return a defensive deep copy, identity path included", composed2)
	}
	composed2.Name = "mutated-through-the-provenance-identity-path"
	composed2.Stack[0] = "mutated"
	if m2.Name != "demo" || m2.Stack[0] != "go" {
		t.Errorf("mutating the provenance identity-path result changed the input (name %q, stack %v): the result must never alias the input", m2.Name, m2.Stack)
	}
}

// TestResolveAgentSpecsEmptyInputReturnsFreshSlice pins that ResolveAgentSpecs
// has no identity path: even an empty (or nil) declaration list resolves to a
// freshly allocated slice, never the caller's own slice object.
func TestResolveAgentSpecsEmptyInputReturnsFreshSlice(t *testing.T) {
	resolved, issues := faust.ResolveAgentSpecs(nil)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs(nil) issues = %v, want none", issues)
	}
	if resolved == nil {
		t.Fatal("ResolveAgentSpecs(nil) returned the caller's own nil slice: it must return a freshly allocated slice")
	}
	if len(resolved) != 0 {
		t.Fatalf("ResolveAgentSpecs(nil) resolved %d declarations, want 0", len(resolved))
	}

	empty := []faust.AgentDecl{}
	resolved, issues = faust.ResolveAgentSpecs(empty)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs(empty) issues = %v, want none", issues)
	}
	if len(resolved) != 0 {
		t.Fatalf("ResolveAgentSpecs(empty) resolved %d declarations, want 0", len(resolved))
	}
	// The resolved slice is a fresh object: appending to it must never
	// write through to the caller's slice.
	resolved = append(resolved, faust.AgentDecl{Name: "added"})
	if len(empty) != 0 {
		t.Fatalf("appending to the resolved slice changed the caller's input (len = %d): the resolved slice aliases the input", len(empty))
	}
}

func TestResolveCompositionCycleFailsClosed(t *testing.T) {
	dir := t.TempDir()
	doc := `version: 1
name: app
short: app
purpose: A self-referencing repository.
path: "."
composition:
  refs:
    - jai_faust.yml
`
	mp := writeFixture(t, dir, "jai_faust.yml", doc)
	m, issues := faust.ParseManifest([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("ParseManifest issues = %v, want none", issues)
	}
	_, _, issues = faust.ResolveCompositionWithProvenance(m, mp)
	var found bool
	for _, iss := range issues {
		if iss.Code == "composition_cycle" {
			found = true
		}
	}
	if !found {
		t.Fatalf("a ref resolving to the referring manifest must be composition_cycle, got %v", issues)
	}
}

// ── agent specs (Faust Agent Spec, T1) ─────────────────────────────────────

const agentSpecManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: base
      id: agent-base
      version: "1.0.0"
      description: A base agent with shared capabilities.
      capabilities:
        - tools/go
        - agents/reviewer
      constraints:
        deny_paths:
          - "ops/prod/**"
        deny_classes:
          - git_hooks
        why: base restrictions
      cmd: make build
    - name: child
      inherits: base
      id: agent-child
      description: The child overrides the base.
      capabilities:
        - tools/node
      constraints:
        deny_commands:
          - "kubectl apply"
`

func TestResolveAgentSpecsInheritance(t *testing.T) {
	m, issues := faust.ParseManifest([]byte(agentSpecManifest))
	if len(issues) != 0 {
		t.Fatalf("ParseManifest issues = %v, want none", issues)
	}
	resolved, issues := faust.ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues = %v, want none", issues)
	}
	if len(resolved) != 2 {
		t.Fatalf("resolved length = %d, want 2", len(resolved))
	}
	child := resolved[1]
	if child.Name != "child" || child.Inherits != "" {
		t.Fatalf("the child keeps its own name and the inherits link is consumed: %+v", child)
	}
	if child.ID != "agent-child" || child.Description != "The child overrides the base." {
		t.Fatalf("child-declared identity must win: %+v", child)
	}
	// LIST members are replaced by the nearest layer that declares them.
	if len(child.Capabilities) != 1 || child.Capabilities[0] != "tools/node" {
		t.Fatalf("capabilities must be replaced, not concatenated: %v", child.Capabilities)
	}
	// Undeclared fields ride from the parent.
	if child.Cmd != "make build" {
		t.Fatalf("undeclared fields must ride from the parent: %+v", child)
	}
	// Constraints compose monotonically: the parent's restrictions survive
	// and the child's are added.
	c := child.Constraints
	if c == nil {
		t.Fatal("resolved constraints must not be nil")
	}
	if len(c.DenyPaths) != 1 || c.DenyPaths[0] != "ops/prod/**" {
		t.Fatalf("the parent's deny_paths must survive: %v", c.DenyPaths)
	}
	if len(c.DenyClasses) != 1 || c.DenyClasses[0] != "git_hooks" {
		t.Fatalf("the parent's deny_classes must survive: %v", c.DenyClasses)
	}
	if len(c.DenyCommands) != 1 || c.DenyCommands[0] != "kubectl apply" {
		t.Fatalf("the child's deny_commands must be added: %v", c.DenyCommands)
	}
	if c.Why != "base restrictions" {
		t.Fatalf("why must be the parent's when the child declares none: %q", c.Why)
	}
}

// ── served contract (schema + error-code registry) ─────────────────────────

func TestContractDocument(t *testing.T) {
	doc := faust.Contract()
	if doc.ManifestVersion != 1 {
		t.Fatalf("manifest_version = %d, want 1", doc.ManifestVersion)
	}
	if len(doc.Commands) == 0 {
		t.Fatal("the command tree must not be empty")
	}
	if len(doc.ErrorCodes.Envelope) == 0 || len(doc.ErrorCodes.Violations) == 0 {
		t.Fatal("the error-code registry must not be empty")
	}
	if doc.ManifestSchema == nil {
		t.Fatal("the manifest JSON Schema must be served")
	}
	if !strings.HasPrefix(doc.ContractGeneration, "sha256:") {
		t.Fatalf("contract_generation = %q, want a sha256 identifier", doc.ContractGeneration)
	}
	if again := faust.ContractGeneration(); again != doc.ContractGeneration {
		t.Fatalf("contract generation is not deterministic: %q vs %q", again, doc.ContractGeneration)
	}
	codes := faust.ExitCodes()
	if len(codes) == 0 {
		t.Fatal("the exit-code registry must not be empty")
	}
	seen := map[int]bool{}
	for _, ec := range codes {
		seen[ec.Code] = true
	}
	for _, want := range []int{0, 1, 2, 3, 4, 5} {
		if !seen[want] {
			t.Fatalf("exit code %d is missing from the registry: %v", want, codes)
		}
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}
