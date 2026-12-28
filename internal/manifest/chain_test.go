package manifest

// Tests for the composition→profiles resolution chain (odd/tasks/
// faust-composition-profiles-chain.md, S1-S5; SPEC §7-8 as revised): the two
// existing resolvers sequence into one deterministic chain —
// composition.refs → effective document → profile selection → final document.
// These tests pin the chain resolver's contract at the core level: the
// combination case (composed boundaries survive profile selection, provenance
// carries the composed sources AND the profile contribution, the fingerprint
// is of the FINAL document), the backward-compatibility delegation (no refs
// = the profiles resolver; no selection = the composition resolver), the
// always-defensive-deep-copy contract on the new paths and fail-closed
// issues on both axes.

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// chainTestNearest declares BOTH axes: composition.refs (the ref carries the
// boundaries that must survive profile selection) and a profiles section (the
// "dev" profile declares commands only).
const chainTestNearest = `version: 1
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

// chainTestRef is the referenced manifest: it declares the composed
// boundaries and a command the profile's commands member replaces.
const chainTestRef = `version: 1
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

// chainTestRepo writes the chain fixture into a fresh temp repo and returns
// the referring manifest's path and decoded document.
func chainTestRepo(t *testing.T) (string, *Manifest) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "base", "jai_faust.yml"), []byte(chainTestRef), 0o644); err != nil {
		t.Fatal(err)
	}
	mp := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(mp, []byte(chainTestNearest), 0o644); err != nil {
		t.Fatal(err)
	}
	m, issues := Parse([]byte(chainTestNearest))
	if len(issues) > 0 {
		t.Fatalf("fixture does not parse: %+v", issues)
	}
	return mp, m
}

// TestResolveCompositionProfilesChainCombination pins the combination case
// (S1/S3/S5): the refs compose first and the selection applies OVER the
// composed result — the ref's deny_paths survive profile selection, the
// profile's commands member replaces the composed commands wholesale, the
// active profile's name is the effective manifest name, both members are
// consumed, the provenance carries the composed sources AND the profile
// contribution, and the fingerprint is the sha256 of the canonical encoding
// of the FINAL document (the carried encoding's exact bytes).
func TestResolveCompositionProfilesChainCombination(t *testing.T) {
	mp, m := chainTestRepo(t)

	final, enc, prov, iss := ResolveCompositionProfilesWithEncoding(m, mp, []string{"dev"})
	if len(iss) > 0 {
		t.Fatalf("chain issues = %+v, want none", iss)
	}
	// The composed boundaries survive profile selection (S1/S3).
	if final.Boundaries == nil || len(final.Boundaries.DenyPaths) != 1 || final.Boundaries.DenyPaths[0] != "base-private/**" {
		t.Fatalf("final boundaries = %+v, want [base-private/**] (the composed boundary survives profile selection)", final.Boundaries)
	}
	// The profile's members override the composed document (wholesale
	// replacement of the commands map).
	if _, ok := final.Commands["lint"]; !ok {
		t.Fatalf("final commands = %v, want the profile's lint", final.Commands)
	}
	if _, ok := final.Commands["build"]; ok {
		t.Fatalf("final commands = %v, want the ref's build REPLACED by the profile's commands", final.Commands)
	}
	if final.Name != "dev" {
		t.Fatalf("final name = %q, want dev (the active profile's name)", final.Name)
	}
	if final.Composition != nil {
		t.Fatalf("final Composition = %+v, want nil (consumed by the chain)", final.Composition)
	}
	if final.Profiles != nil {
		t.Fatalf("final Profiles = %+v, want nil (the selection is consumed)", final.Profiles)
	}
	// Provenance (S5): the composed sources AND the profile contribution.
	if prov == nil {
		t.Fatal("provenance is nil, want the chain's record")
	}
	if len(prov.Sources) != 2 {
		t.Fatalf("provenance sources = %d, want 2 (the ref and the referring manifest — no longer dropped to zero)", len(prov.Sources))
	}
	if prov.Sources[0].Role != "ref" || prov.Sources[1].Role != "self" {
		t.Fatalf("provenance source roles = %q, %q, want ref then self (merge order)", prov.Sources[0].Role, prov.Sources[1].Role)
	}
	if len(prov.Profiles) != 1 || prov.Profiles[0].Name != "dev" {
		t.Fatalf("provenance profiles = %+v, want one record for dev", prov.Profiles)
	}
	// The fingerprint is of the FINAL document: the sha256 of the carried
	// encoding's exact bytes, stable across re-encodes.
	if len(enc) == 0 {
		t.Fatal("carried encoding is empty")
	}
	publicFP, err := ComposedFingerprint(final)
	if err != nil {
		t.Fatal(err)
	}
	if prov.Fingerprint != publicFP {
		t.Fatalf("provenance fingerprint = %s, want %s (the fingerprint of the final document)", prov.Fingerprint, publicFP)
	}
	publicEnc, err := Encode(final)
	if err != nil {
		t.Fatal(err)
	}
	if string(enc) != string(publicEnc) {
		t.Fatalf("carried encoding diverges from the canonical encoding:\n got: %q\nwant: %q", enc, publicEnc)
	}
}

// TestResolveCompositionProfilesChainDelegation pins the backward-
// compatibility delegation (S4): with no composition.refs the chain is
// exactly the profiles resolution over the base manifest (byte-identical
// document, encoding and provenance), and with refs but no selection it is
// exactly the composition resolution.
func TestResolveCompositionProfilesChainDelegation(t *testing.T) {
	// No refs, selection: identical to ResolveProfilesWithEncoding.
	noRefs, issues := Parse([]byte(profilesTestManifestForChain))
	if len(issues) > 0 {
		t.Fatalf("no-refs fixture does not parse: %+v", issues)
	}
	_, chainEnc, chainProv, chainIss := ResolveCompositionProfilesWithEncoding(noRefs, "/nonexistent/jai_faust.yml", []string{"dev"})
	if len(chainIss) > 0 {
		t.Fatalf("chain issues (no refs): %+v", chainIss)
	}
	_, profEnc, profProv, profIss := ResolveProfilesWithEncoding(noRefs, []string{"dev"})
	if len(profIss) > 0 {
		t.Fatalf("profiles issues: %+v", profIss)
	}
	if string(chainEnc) != string(profEnc) {
		t.Fatalf("no-refs chain encoding diverges from profile-over-base:\n chain: %q\nbase:  %q", chainEnc, profEnc)
	}
	if chainProv.Fingerprint != profProv.Fingerprint {
		t.Fatalf("no-refs chain fingerprint = %s, want %s (profile-over-base, as today)", chainProv.Fingerprint, profProv.Fingerprint)
	}
	if len(chainProv.Profiles) != len(profProv.Profiles) {
		t.Fatalf("no-refs chain provenance profiles = %+v, want %+v (as today)", chainProv.Profiles, profProv.Profiles)
	}

	// Refs, no selection: identical to ResolveCompositionWithEncoding.
	mp, m := chainTestRepo(t)
	_, chainCompEnc, chainCompProv, chainCompIss := ResolveCompositionProfilesWithEncoding(m, mp, nil)
	if len(chainCompIss) > 0 {
		t.Fatalf("chain issues (no selection): %+v", chainCompIss)
	}
	_, compEnc, compProv, compIss := ResolveCompositionWithEncoding(m, mp)
	if len(compIss) > 0 {
		t.Fatalf("composition issues: %+v", compIss)
	}
	if string(chainCompEnc) != string(compEnc) {
		t.Fatalf("refs-no-selection chain encoding diverges from the composition resolution:\n chain: %q\ncomp:  %q", chainCompEnc, compEnc)
	}
	if chainCompProv.Fingerprint != compProv.Fingerprint {
		t.Fatalf("refs-no-selection chain fingerprint = %s, want %s (the composition resolution, as today)", chainCompProv.Fingerprint, compProv.Fingerprint)
	}
	if len(chainCompProv.Profiles) != 0 {
		t.Fatalf("refs-no-selection chain provenance profiles = %+v, want none (no selection: byte-identical)", chainCompProv.Profiles)
	}
}

// profilesTestManifestForChain is a profiles-only fixture (no composition
// refs) for the delegation test.
const profilesTestManifestForChain = `version: 1
name: profiles-only
short: po
purpose: A manifest with profiles and no composition refs.
path: "."
profiles:
  - name: dev
    commands:
      lint: go vet ./...
`

// TestResolveCompositionProfilesChainAlwaysCopies pins the always-defensive-
// deep-copy contract (d32cebb) on the new chain paths: the combination result
// never aliases the input manifest (mutating it never changes the input), and
// the identity path (no refs AND no selection) returns the caller's own
// document exactly like the underlying resolvers' identity paths (the facade
// deep-copies it).
func TestResolveCompositionProfilesChainAlwaysCopies(t *testing.T) {
	mp, m := chainTestRepo(t)

	// Combination path: mutate the final document; the input is untouched.
	final, iss := ResolveCompositionProfiles(m, mp, []string{"dev"})
	if len(iss) > 0 {
		t.Fatalf("chain issues: %+v", iss)
	}
	final.Boundaries.DenyPaths = append(final.Boundaries.DenyPaths, "mutated/**")
	final.Name = "mutated"
	delete(final.Commands, "lint")
	if m.Name != "chain-both" {
		t.Fatalf("input manifest name mutated: %q, want chain-both untouched", m.Name)
	}
	if m.Composition == nil || len(m.Composition.Refs) != 1 || m.Composition.Refs[0] != "base/jai_faust.yml" {
		t.Fatalf("input manifest composition mutated: %+v, want the declared ref untouched", m.Composition)
	}
	if len(m.Profiles) != 1 || m.Profiles[0].Name != "dev" {
		t.Fatalf("input manifest profiles mutated: %+v, want the declared profile untouched", m.Profiles)
	}

	// Identity path (no refs, no selection): the caller's own document,
	// exactly like the underlying resolvers' identity paths.
	plain, issues := Parse([]byte(profilesTestManifestForChain))
	if len(issues) > 0 {
		t.Fatalf("parse: %+v", issues)
	}
	idFinal, idEnc, idProv, idIss := ResolveCompositionProfilesWithEncoding(plain, "/nonexistent/jai_faust.yml", nil)
	if len(idIss) > 0 || idFinal != plain || idEnc != nil || idProv != nil {
		t.Fatalf("identity path = (composed=%v enc=%v prov=%v iss=%v), want (self, nil, nil, none)", idFinal, idEnc, idProv, idIss)
	}
}

// TestResolveCompositionProfilesChainFailClosed pins fail-closed on both axes
// of the chain: an unknown selection fails with profile_not_found AFTER a
// clean composition (the refs compose before the selection is judged), and a
// broken ref fails with a composition issue before the selection is judged.
func TestResolveCompositionProfilesChainFailClosed(t *testing.T) {
	mp, m := chainTestRepo(t)

	// Unknown selection: profile_not_found, no partial document.
	final, _, prov, iss := ResolveCompositionProfilesWithEncoding(m, mp, []string{"nope"})
	if final != nil || prov != nil {
		t.Fatalf("unknown selection returned a partial result: final=%v prov=%v, want both nil", final, prov)
	}
	if len(iss) != 1 || iss[0].Code != "profile_not_found" {
		t.Fatalf("unknown selection issues = %+v, want exactly one profile_not_found", iss)
	}

	// Broken ref: the composition failure fires first (the refs compose
	// before the selection is judged).
	dir := t.TempDir()
	broken := "version: 1\nname: broken\nshort: b\npurpose: B.\npath: \".\"\ncomposition:\n  refs:\n    - missing/jai_faust.yml\nprofiles:\n  - name: dev\n    commands:\n      lint: go vet ./...\n"
	bmp := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(bmp, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	bm, pIssues := Parse([]byte(broken))
	if len(pIssues) > 0 {
		t.Fatalf("broken fixture does not parse: %+v", pIssues)
	}
	_, _, _, iss2 := ResolveCompositionProfilesWithEncoding(bm, bmp, []string{"dev"})
	if len(iss2) == 0 {
		t.Fatal("broken ref: want a composition issue, got none")
	}
	if iss2[0].Code != "decode_error" {
		t.Fatalf("broken ref issue code = %q, want decode_error (the unreadable ref fails closed)", iss2[0].Code)
	}
}

// Compare with the same two steps retaining the intermediate encoding.
// A relative check avoids a machine-specific time or allocation budget.
func TestResolveCompositionProfilesChainSkipsIntermediateEncoding(t *testing.T) {
	mp, m := chainTestRepo(t)

	var want, got *Manifest
	twoStep := func() {
		composed, _, _, iss := ResolveCompositionWithEncoding(m, mp)
		if len(iss) > 0 {
			t.Fatalf("two-step composition issues: %+v", iss)
		}
		base := deepCopyManifest(composed)
		base.Profiles = copyProfiles(m.Profiles)
		want, _, _, iss = resolveProfilesWithEncoding(base, []string{"dev"})
		if len(iss) > 0 {
			t.Fatalf("two-step profiles issues: %+v", iss)
		}
	}
	chain := func() {
		var iss []Issue
		got, _, _, iss = ResolveCompositionProfilesWithEncoding(m, mp, []string{"dev"})
		if len(iss) > 0 {
			t.Fatalf("chain issues: %+v", iss)
		}
	}

	twoStepAllocs := testing.AllocsPerRun(100, twoStep)
	chainAllocs := testing.AllocsPerRun(100, chain)
	if got == nil || !reflect.DeepEqual(got, want) {
		t.Fatal("profile chain differs from explicit composition followed by profile selection")
	}
	if chainAllocs >= twoStepAllocs {
		t.Fatalf("allocations/run: chain %.1f, want fewer than explicit two-step %.1f", chainAllocs, twoStepAllocs)
	}
}

// TestResolveCompositionProfilesChainPoolPrecedence pins the profiles-pool
// precedence of the chain: the composition merge consumes the profiles
// member, and the chain re-attaches the REFERRING manifest's declared
// profiles as the selection pool — so a profile declared only by a
// referenced manifest is NOT selectable when the referring manifest
// declares its own pool (selecting it fails closed with profile_not_found),
// while the referring pool's profiles resolve normally over the composed
// document.
func TestResolveCompositionProfilesChainPoolPrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The ref declares its OWN profile (refonly) plus the composed boundary.
	ref := `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
boundaries:
  deny_paths:
    - "base-private/**"
profiles:
  - name: refonly
    commands:
      refcmd: make ref
`
	if err := os.WriteFile(filepath.Join(dir, "base", "jai_faust.yml"), []byte(ref), 0o644); err != nil {
		t.Fatal(err)
	}
	// The referring manifest declares a DIFFERENT pool (dev).
	nearest := `version: 1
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
	mp := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(mp, []byte(nearest), 0o644); err != nil {
		t.Fatal(err)
	}
	m, issues := Parse([]byte(nearest))
	if len(issues) > 0 {
		t.Fatalf("referring fixture does not parse: %+v", issues)
	}

	// Selecting the REF-ONLY profile fails closed: the selection pool is the
	// referring manifest's declared profiles, not the union with the refs'.
	final, _, prov, iss := ResolveCompositionProfilesWithEncoding(m, mp, []string{"refonly"})
	if final != nil || prov != nil {
		t.Fatalf("ref-only selection returned a partial result: final=%v prov=%v, want both nil", final, prov)
	}
	if len(iss) != 1 || iss[0].Code != "profile_not_found" {
		t.Fatalf("ref-only selection issues = %+v, want exactly one profile_not_found (the ref's profiles are not in the selection pool)", iss)
	}

	// Selecting the REFERRING pool's profile works: the composed boundary
	// survives and the profile's members override the composed document.
	final2, _, _, iss2 := ResolveCompositionProfilesWithEncoding(m, mp, []string{"dev"})
	if len(iss2) > 0 {
		t.Fatalf("referring-pool selection issues = %+v, want none", iss2)
	}
	if final2.Boundaries == nil || len(final2.Boundaries.DenyPaths) != 1 || final2.Boundaries.DenyPaths[0] != "base-private/**" {
		t.Fatalf("final boundaries = %+v, want [base-private/**] (the composed boundary survives)", final2.Boundaries)
	}
	if _, ok := final2.Commands["lint"]; !ok {
		t.Fatalf("final commands = %v, want the referring pool's dev lint", final2.Commands)
	}
}
