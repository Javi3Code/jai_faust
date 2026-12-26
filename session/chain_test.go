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
	"strings"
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
    - "base-private/**"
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
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "base-private/**" {
		t.Fatalf("rules.deny_paths = %+v, want [base-private/**] (the composed boundary survives profile selection)", s.Rules.DenyPaths)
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
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "base-private/**" {
		t.Fatalf("rules.deny_paths = %+v, want [base-private/**] (the composed boundary, as today)", s.Rules.DenyPaths)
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

// chainProfilesOnlySessionNearest declares ONLY the profiles axis: no
// composition.refs, so every chain failure on it is a profile-axis failure.
const chainProfilesOnlySessionNearest = `version: 1
name: chain-profiles-only
short: chain
purpose: A manifest carrying profiles only.
path: "."
profiles:
  - name: dev
    commands:
      lint: go vet ./...
`

// TestResolveChainCompositionFailureCarriesAxisQualifier pins the baseline
// error-message shape on the composition axis: a refs manifest whose ref is
// unreadable fails closed with "session: manifest <path> composition: <code>:
// <message>" — the axis qualifier is observable command output on the failure
// path and the chain must not drop it.
func TestResolveChainCompositionFailureCarriesAxisQualifier(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	// chainBothSessionNearest declares the ref base/jai_faust.yml, which this
	// test deliberately does NOT write: the ref is unreadable.
	writeManifest(t, root, chainBothSessionNearest)

	_, err := Resolve(Options{RepoRoot: root, Profiles: []string{"dev"}})
	if err == nil {
		t.Fatal("Resolve with an unreadable ref: want a fail-closed error, got nil")
	}
	if want := " composition: decode_error"; !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to contain %q (the composition axis qualifier)", err.Error(), want)
	}
}

// TestResolveChainProfileFailureCarriesAxisQualifier pins the baseline
// error-message shape on the profile axis: a profiles-only manifest with an
// unknown --profile fails closed with "session: manifest <path> profiles: <code>:
// <message>" — the axis qualifier is observable command output on the failure
// path and the chain must not drop it.
func TestResolveChainProfileFailureCarriesAxisQualifier(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, chainProfilesOnlySessionNearest)

	_, err := Resolve(Options{RepoRoot: root, Profiles: []string{"nope"}})
	if err == nil {
		t.Fatal("Resolve with an unknown profile: want a fail-closed error, got nil")
	}
	if want := " profiles: profile_not_found"; !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to contain %q (the profiles axis qualifier)", err.Error(), want)
	}
}

// TestResolveChainProfileFailureOverRefsCarriesAxisQualifier pins the axis
// qualifier in the combination case the chain uniquely produces: a clean
// composition followed by a profile failure (unknown selection over the
// composed document) still carries the "profiles: " qualifier — the failure
// belongs to the profile axis even though refs are declared.
func TestResolveChainProfileFailureOverRefsCarriesAxisQualifier(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, chainBothSessionNearest)
	writeCompFile(t, root, "base/jai_faust.yml", chainBothSessionRef)

	_, err := Resolve(Options{RepoRoot: root, Profiles: []string{"nope"}})
	if err == nil {
		t.Fatal("Resolve with an unknown profile over refs: want a fail-closed error, got nil")
	}
	if want := " profiles: profile_not_found"; !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %q, want it to contain %q (the profiles axis qualifier)", err.Error(), want)
	}
}
