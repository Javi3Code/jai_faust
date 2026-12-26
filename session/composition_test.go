package session

// Tests for the Faust→Faust composition wiring (faust-composition-resolver
// T1/S3): when the nearest manifest declares composition.refs, the resolver
// composes the referenced manifests into the effective manifest BEFORE any
// section is computed, so the resolved session document — the face `jai_faust
// session` serves — reflects the composed config with no new face and no new
// command. The merge rule is the resolver's (S2): later refs override earlier
// refs, the referring manifest's own members override all refs (nearest wins),
// LIST members are REPLACED by the nearest layer that sets them, never
// concatenated. Cycle (composition_cycle), depth (composition_depth) and ref
// load/parse failures fail the resolve closed (config_invalid, exit 2 at the
// CLI).
//
// Every test keeps its state in t.TempDir() and points FAUST_CONFIG_DIR at a
// fresh temp dir, so the machine config and the grants file never touch the
// real home directory.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// compDepthLimit is the resolver's documented depth limit: a chain beyond it
// is composition_depth (exit 2).
func compDepthLimit() int { return manifest.CompositionMaxDepth }

// compItoa renders a small non-negative int for the test fixture names.
func compItoa(i int) string {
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

// compBaseManifest is the nearest manifest: it declares composition.refs and
// its own boundaries; everything else it inherits from the refs.
const compBaseManifest = `version: 1
name: composed-repo
short: composed
purpose: The referring contract.
path: "."
composition:
  refs:
    - base/jai_faust.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`

// compBaseRefManifest is the referenced manifest: it declares boundaries
// (deny_commands), tools and prompts.
const compBaseRefManifest = `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
boundaries:
  deny_commands:
    - "rm -rf /"
tools:
  allowed:
    - name: rg
      why: "fast search"
      cost: cheap
prompts:
  - id: p-base
    triggers: ["base"]
    when: always
    text: "base text"
`

// writeCompFile writes content at root/rel and returns the path.
func writeCompFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// resolveCompRepo lays out a repo root whose jai_faust.yml is nearestContent
// plus a base ref at base/jai_faust.yml with refContent, and resolves the
// session with a hermetic grants path.
func resolveCompRepo(t *testing.T, nearestContent, refContent string) *Session {
	t.Helper()
	hermetic(t)
	root := t.TempDir()
	writeCompFile(t, root, "base/jai_faust.yml", refContent)
	writeManifest(t, root, nearestContent)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	s, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return s
}

// ---- S3: the session face reflects the composed config ----------------------

func TestSessionFaceReflectsComposedConfig(t *testing.T) {
	s := resolveCompRepo(t, compBaseManifest, compBaseRefManifest)

	// The composed config is what the faces compute from: the referring
	// manifest's boundaries win (LIST members replaced, not concatenated),
	// and the sections the nearest does not declare inherit from the ref.
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "own-secret/**" {
		t.Fatalf("deny_paths = %+v, want [own-secret/**] (nearest wins, lists replaced)", s.Rules.DenyPaths)
	}
	if len(s.Rules.DenyCommands) != 0 {
		t.Fatalf("deny_commands = %+v, want empty (the boundaries section is composed as a whole from the nearest layer that declares it)", s.Rules.DenyCommands)
	}
	if len(s.Tools.Allowed) != 1 || s.Tools.Allowed[0].Name != "rg" {
		t.Fatalf("tools = %+v, want the ref's rg (absent in the nearest, inherited)", s.Tools.Allowed)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-base" {
		t.Fatalf("prompts = %+v, want the ref's p-base (absent in the nearest, inherited)", s.Prompts)
	}
	// Provenance stays the nearest manifest's file: the composition is
	// consumed into the effective manifest, not a new source face.
	if s.Rules.Source.Repo != "nearest" {
		t.Fatalf("rules source repo = %q, want nearest", s.Rules.Source.Repo)
	}
}

func TestSessionFaceNearestOverridesRefPerSection(t *testing.T) {
	// The nearest declares tools itself: its tools replace the ref's (LIST
	// members replaced, never concatenated), while prompts still inherit.
	nearest := compBaseManifest + `tools:
  allowed:
    - name: git
      why: "version control"
`
	s := resolveCompRepo(t, nearest, compBaseRefManifest)
	if len(s.Tools.Allowed) != 1 || s.Tools.Allowed[0].Name != "git" {
		t.Fatalf("tools = %+v, want only git (nearest wins, lists replaced)", s.Tools.Allowed)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-base" {
		t.Fatalf("prompts = %+v, want p-base (absent in the nearest, inherited)", s.Prompts)
	}
}

func TestSessionFaceLaterRefsOverrideEarlier(t *testing.T) {
	// Two refs: the later one's prompts replace the earlier one's.
	nearest := `version: 1
name: composed-repo
short: composed
purpose: The referring contract.
path: "."
composition:
  refs:
    - r1.yml
    - r2.yml
`
	r1 := `version: 1
name: first
short: first
purpose: First ref.
path: "."
prompts:
  - id: p-first
    triggers: ["a"]
    when: always
    text: "first"
`
	r2 := `version: 1
name: second
short: second
purpose: Second ref.
path: "."
prompts:
  - id: p-second
    triggers: ["b"]
    when: always
    text: "second"
`
	hermetic(t)
	root := t.TempDir()
	writeCompFile(t, root, "r1.yml", r1)
	writeCompFile(t, root, "r2.yml", r2)
	writeManifest(t, root, nearest)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	s, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-second" {
		t.Fatalf("prompts = %+v, want only p-second (later ref overrides earlier)", s.Prompts)
	}
}

// ---- S2/S3: failures fail the resolve closed --------------------------------

func TestSessionResolveCycleFailsClosed(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	// The manifest refs itself: composition_cycle.
	content := `version: 1
name: cyclic
short: cyclic
purpose: Cyclic.
path: "."
composition:
  refs:
    - jai_faust.yml
`
	writeManifest(t, root, content)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	_, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err == nil {
		t.Fatal("a self-referencing ref must fail the resolve closed")
	}
	if !strings.Contains(err.Error(), "composition_cycle") {
		t.Fatalf("error = %v, want it to name composition_cycle", err)
	}
}

func TestSessionResolveDepthFailsClosed(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	// A chain of CompositionMaxDepth + 1 manifests: composition_depth. The
	// root manifest refs m1, m1 refs m2, ...; m<compDepthLimit()> is the last
	// link and declares no refs — resolving the root would push the chain to
	// depth CompositionMaxDepth + 1.
	for i := 1; i <= compDepthLimit(); i++ {
		content := "version: 1\nname: chain\nshort: chain\npurpose: Chain.\npath: \".\"\n"
		if i < compDepthLimit() {
			content += "composition:\n  refs:\n    - ../m" + compItoa(i+1) + "/jai_faust.yml\n"
		}
		writeCompFile(t, root, "m"+compItoa(i)+"/jai_faust.yml", content)
	}
	writeManifest(t, root, "version: 1\nname: chain\nshort: chain\npurpose: Chain.\npath: \".\"\ncomposition:\n  refs:\n    - m1/jai_faust.yml\n")
	gp := filepath.Join(t.TempDir(), "grants.yml")
	_, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err == nil {
		t.Fatalf("a chain beyond depth %d must fail the resolve closed", compDepthLimit())
	}
	if !strings.Contains(err.Error(), "composition_depth") {
		t.Fatalf("error = %v, want it to name composition_depth", err)
	}
}

func TestSessionResolveRefParseFailureFailsClosed(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	// The ref is an invalid manifest (version 2): the resolve fails closed
	// with the ref's own issue.
	writeCompFile(t, root, "base/jai_faust.yml", "version: 2\nname: bad\nshort: bad\npurpose: Bad.\npath: \".\"\n")
	writeManifest(t, root, compBaseManifest)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	_, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err == nil {
		t.Fatal("an invalid ref must fail the resolve closed")
	}
	if !strings.Contains(err.Error(), "unsupported_version") {
		t.Fatalf("error = %v, want it to carry the ref's own issue", err)
	}
}

func TestSessionResolveRefMissingFailsClosed(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, compBaseManifest) // base/jai_faust.yml does not exist
	gp := filepath.Join(t.TempDir(), "grants.yml")
	_, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err == nil {
		t.Fatal("a missing ref must fail the resolve closed")
	}
	if !strings.Contains(err.Error(), "decode_error") {
		t.Fatalf("error = %v, want it to name decode_error", err)
	}
}

// ---- S3: a manifest without composition is untouched -------------------------

func TestSessionResolveWithoutCompositionUnchanged(t *testing.T) {
	// The existing behavior is preserved byte-for-byte: a manifest without
	// composition.refs resolves exactly as before the member existed.
	s := resolveCompRepo(t, `version: 1
name: plain-repo
short: plain
purpose: A plain contract.
path: "."
boundaries:
  deny_paths:
    - "mine/**"
tools:
  allowed:
    - name: rg
      why: "fast search"
`, compBaseRefManifest)
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "mine/**" {
		t.Fatalf("deny_paths = %+v, want [mine/**]", s.Rules.DenyPaths)
	}
	if len(s.Prompts) != 0 {
		t.Fatalf("prompts = %+v, want empty (no composition: nothing is inherited)", s.Prompts)
	}
	// T1/S2: a manifest without composition carries no composition face — the
	// additive member stays absent and the document is byte-identical.
	if s.Composition != nil {
		t.Fatalf("Composition = %+v, want nil (no composition)", s.Composition)
	}
}

// ---- T1/S2: the session face carries the composition provenance ------------

// TestSessionFaceCarriesCompositionProvenance: the resolved session document
// carries the additive composition face — the per-ref provenance (which layer
// contributed which top-level member) and the fingerprint of the composed
// effective manifest.
func TestSessionFaceCarriesCompositionProvenance(t *testing.T) {
	// resolveCompRepo lays out root/jai_faust.yml (nearest: refs base/jai_faust.yml
	// + its own boundaries) and root/base/jai_faust.yml (the ref: boundaries,
	// tools, prompts). The nearest wins the boundaries section and the scalar
	// identity members; the ref contributes tools and prompts.
	root := t.TempDir()
	writeCompFile(t, root, "base/jai_faust.yml", compBaseRefManifest)
	writeManifest(t, root, compBaseManifest)
	hermetic(t)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	s, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.Composition == nil {
		t.Fatal("Composition = nil, want the provenance face")
	}
	// The fingerprint is the sha256-prefixed digest of the composed document.
	if len(s.Composition.Fingerprint) != len("sha256:")+64 || s.Composition.Fingerprint[:7] != "sha256:" {
		t.Fatalf("fingerprint = %q, want sha256:<64 hex>", s.Composition.Fingerprint)
	}
	// Two sources: the ref (declaration order), then the referring manifest.
	if len(s.Composition.Sources) != 2 {
		t.Fatalf("sources = %+v, want 2 (one ref + self)", s.Composition.Sources)
	}
	ref := s.Composition.Sources[0]
	if ref.Role != "ref" || ref.Ref != "base/jai_faust.yml" {
		t.Fatalf("source[0] = %+v, want role=ref ref=base/jai_faust.yml", ref)
	}
	if ref.Path != filepath.Join(root, "base/jai_faust.yml") {
		t.Fatalf("ref path = %q, want %q", ref.Path, filepath.Join(root, "base/jai_faust.yml"))
	}
	// The ref contributed the members the nearest does not declare: tools and
	// prompts (the nearest declares boundaries, which wins whole, and the
	// scalar identity members, which the nearest declares last).
	if !equalStrSlices(ref.Members, []string{"prompts", "tools"}) {
		t.Fatalf("ref members = %v, want [prompts tools]", ref.Members)
	}
	self := s.Composition.Sources[1]
	if self.Role != "self" || self.Ref != "" {
		t.Fatalf("source[1] = %+v, want role=self ref=\"\"", self)
	}
	if self.Path != filepath.Join(root, "jai_faust.yml") {
		t.Fatalf("self path = %q, want %q", self.Path, filepath.Join(root, "jai_faust.yml"))
	}
	if !equalStrSlices(self.Members, []string{"boundaries", "name", "path", "purpose", "short", "version"}) {
		t.Fatalf("self members = %v, want [boundaries name path purpose short version]", self.Members)
	}
}

// TestSessionFaceCompositionFingerprintDeterministic: the same composition
// always yields the same fingerprint (a pure function of the composed
// document).
func TestSessionFaceCompositionFingerprintDeterministic(t *testing.T) {
	root := t.TempDir()
	writeCompFile(t, root, "base/jai_faust.yml", compBaseRefManifest)
	writeManifest(t, root, compBaseManifest)
	hermetic(t)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	opts := Options{RepoRoot: root, GrantsPath: gp}
	s1, err := Resolve(opts)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	s2, err := Resolve(opts)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s1.Composition == nil || s2.Composition == nil {
		t.Fatal("Composition = nil, want the provenance face")
	}
	if s1.Composition.Fingerprint != s2.Composition.Fingerprint {
		t.Fatalf("fingerprint not deterministic: %q vs %q", s1.Composition.Fingerprint, s2.Composition.Fingerprint)
	}
}

// equalStrSlices reports whether two string slices are equal element-wise.
func equalStrSlices(a, b []string) bool {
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
