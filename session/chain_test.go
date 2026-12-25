package session

// Tests for the composition→profiles resolution chain at the session face
// (odd/tasks/faust-composition-profiles-chain.md, S1/S5; SPEC §7-8 as
// revised): when the nearest manifest declares BOTH composition.refs AND
// profiles and a profile is selected, the refs compose first and the profile
// is applied OVER the composed result — the composed boundaries survive
// profile selection and the additive composition face carries the composed
// sources AND the profile contribution, with the fingerprint of the final
// (composed + profiled) document.

import (
	"testing"
)

// chainBothSessionNearest declares BOTH axes: composition.refs (the ref
// carries the boundaries that must survive profile selection) and a profiles
// section (the "dev" profile declares commands only).
const chainBothSessionNearest = `version: 1
name: chain-both
short: chain
purpose: A manifest carrying composition.refs AND profiles.
path: "."
composition:
  refs:
    - base/jai_faust.yml
profiles:
  - name: dev
    commands:
      lint: go vet ./...
`

// chainBothSessionRef is the referenced manifest: it declares the composed
// boundaries.
const chainBothSessionRef = `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
boundaries:
  deny_paths:
    - "base-secret/**"
commands:
  build: go build ./...
`

// TestResolveChainKeepsComposedBoundaries pins the combination case (S1/S3):
// Resolve with Profiles=["dev"] on a manifest declaring both axes composes
// the refs first and applies the profile OVER the composed result — the
// ref's deny_paths survive profile selection (they are not silently
// discarded), and the composition face carries the composed sources AND the
// profile contribution.
func TestResolveChainKeepsComposedBoundaries(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, chainBothSessionNearest)
	writeCompFile(t, root, "base/jai_faust.yml", chainBothSessionRef)

	s, err := Resolve(Options{RepoRoot: root, Profiles: []string{"dev"}})
	if err != nil {
		t.Fatalf("Resolve with Profiles=[dev]: %v", err)
	}
	// The composed boundaries survive profile selection (S1/S3).
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "base-secret/**" {
		t.Fatalf("rules.deny_paths = %+v, want [base-secret/**] (the composed boundary survives profile selection)", s.Rules.DenyPaths)
	}
	// Provenance (S5): the composed sources AND the profile contribution.
	if s.Composition == nil {
		t.Fatal("session.Composition missing: the chain must serve its provenance")
	}
	if len(s.Composition.Sources) != 2 {
		t.Fatalf("composition.sources = %d entries, want 2 (the ref and the referring manifest)", len(s.Composition.Sources))
	}
	if len(s.Composition.Profiles) != 1 {
		t.Fatalf("composition.profiles = %d entries, want 1 (the selected profile's contribution)", len(s.Composition.Profiles))
	}
	if s.Composition.Profiles[0].Name != "dev" {
		t.Fatalf("composition.profiles[0].name = %q, want dev", s.Composition.Profiles[0].Name)
	}
	if s.Composition.Fingerprint == "" {
		t.Fatal("composition.fingerprint empty: the chain must fingerprint the final document")
	}
}

// TestResolveChainRefsWithoutProfileIsUnchanged pins the backward-
// compatibility floor (S4): a manifest with refs but no selection resolves
// exactly as before the chain existed — the composition face carries the
// composed sources and NO profiles contribution (the additive face stays
// absent), and the composed boundaries ride.
func TestResolveChainRefsWithoutProfileIsUnchanged(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, chainBothSessionNearest)
	writeCompFile(t, root, "base/jai_faust.yml", chainBothSessionRef)

	s, err := Resolve(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("Resolve without Profiles: %v", err)
	}
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "base-secret/**" {
		t.Fatalf("rules.deny_paths = %+v, want [base-secret/**] (the composed boundary, as today)", s.Rules.DenyPaths)
	}
	if s.Composition == nil {
		t.Fatal("session.Composition missing on a refs manifest (as today)")
	}
	if len(s.Composition.Sources) != 2 {
		t.Fatalf("composition.sources = %d entries, want 2 (as today)", len(s.Composition.Sources))
	}
	if len(s.Composition.Profiles) != 0 {
		t.Fatalf("composition.profiles = %+v, want none (no selection: the additive face stays absent — byte-identical)", s.Composition.Profiles)
	}
}
