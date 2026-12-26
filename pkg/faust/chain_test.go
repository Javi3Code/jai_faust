// chain_test.go — behavior tests for the composition→profiles resolution
// chain of pkg/faust (odd/tasks/faust-composition-profiles-chain.md, S1-S5;
// SPEC.md §7-8 as revised): ResolveCompositionProfiles,
// ResolveCompositionProfilesWithProvenance and
// ResolveCompositionProfilesWithEncoding sequence the two existing resolvers
// into the one deterministic chain — composition.refs compose FIRST, the
// selected profile applies OVER the composed result. These tests pin the
// facade contract: the combination case (composed boundaries survive profile
// selection, provenance carries the composed sources AND the profile
// contribution, the fingerprint is of the FINAL document), the backward-
// compatibility floor (a manifest without refs renders profile-over-base
// byte-identically; a manifest with refs but no selection renders
// byte-identically) and the always-defensive-deep-copy contract on the new
// chain paths (d32cebb).
package faust_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

// chainFacadeNearest declares BOTH axes: composition.refs (the ref carries
// the boundaries that must survive profile selection) and a profiles section
// (the "dev" profile declares commands only — it does not declare
// boundaries).
const chainFacadeNearest = `version: 1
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

// chainFacadeRef is the referenced manifest: it declares the composed
// boundaries and a command the profile's commands member replaces.
const chainFacadeRef = `version: 1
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

// chainFacadeRepo writes the chain fixture into a fresh temp repo and returns
// the referring manifest's path.
func chainFacadeRepo(t *testing.T) (string, *faust.Manifest) {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "base", "jai_faust.yml"), []byte(chainFacadeRef), 0o644); err != nil {
		t.Fatal(err)
	}
	mp := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(mp, []byte(chainFacadeNearest), 0o644); err != nil {
		t.Fatal(err)
	}
	m := parseProfilesFixture(t, chainFacadeNearest)
	return mp, m
}

// TestResolveCompositionProfilesChainFacade pins the combination case
// (S1/S3/S5): with composition.refs AND a selected profile, the refs compose
// first and the profile applies OVER the composed result — the ref's
// deny_paths survive profile selection, the profile's commands member
// replaces the composed commands wholesale, the active profile's name is the
// effective manifest name, the provenance carries the composed sources AND
// the profile contribution, and the fingerprint is the sha256 of the
// canonical encoding of the FINAL (composed + profiled) document.
func TestResolveCompositionProfilesChainFacade(t *testing.T) {
	mp, m := chainFacadeRepo(t)

	final, enc, prov, iss := faust.ResolveCompositionProfilesWithEncoding(m, mp, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("ResolveCompositionProfilesWithEncoding issues: %+v", iss)
	}
	// The composed boundaries survive profile selection (S1/S3).
	if final.Boundaries == nil || len(final.Boundaries.DenyPaths) != 1 || final.Boundaries.DenyPaths[0] != "base-private/**" {
		t.Fatalf("final boundaries = %+v, want [base-private/**] (the composed boundary survives profile selection)", final.Boundaries)
	}
	// The profile's members override the composed document: the commands map
	// is replaced wholesale (the ref's build is gone).
	if _, ok := final.Commands["lint"]; !ok {
		t.Fatalf("final commands = %v, want the profile's lint", final.Commands)
	}
	if _, ok := final.Commands["build"]; ok {
		t.Fatalf("final commands = %v, want the ref's build REPLACED by the profile's commands", final.Commands)
	}
	// The active profile's name is the effective manifest name; the chain
	// consumes both members.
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
	if len(prov.Profiles) != 1 || prov.Profiles[0].Name != "dev" {
		t.Fatalf("provenance profiles = %+v, want one record for dev", prov.Profiles)
	}
	// The fingerprint is of the FINAL document: the sha256 of the carried
	// encoding's exact bytes, and equal to the public ComposedFingerprint of
	// the returned document.
	if len(enc) == 0 {
		t.Fatal("carried encoding is empty")
	}
	publicFP, err := faust.ComposedFingerprint(final)
	if err != nil {
		t.Fatal(err)
	}
	if prov.Fingerprint != publicFP {
		t.Fatalf("provenance fingerprint = %s, want %s (the fingerprint of the final document)", prov.Fingerprint, publicFP)
	}
	publicEnc, err := faust.EncodeManifest(final)
	if err != nil {
		t.Fatal(err)
	}
	if string(enc) != string(publicEnc) {
		t.Fatalf("carried encoding diverges from the public canonical encoding:\n got: %q\nwant: %q", enc, publicEnc)
	}
}

// TestResolveCompositionProfilesChainByteIdentical pins the backward-
// compatibility floor (S4): a manifest without composition.refs renders
// byte-identically (the chain is profile-over-base — the same document,
// encoding and provenance the profiles resolver produces today), and a
// manifest with refs but no selection renders byte-identically (the chain is
// the composition resolution).
func TestResolveCompositionProfilesChainByteIdentical(t *testing.T) {
	// No refs, selection: identical to ResolveProfilesWithProvenance.
	noRefs := parseProfilesFixture(t, profilesFixtureManifest)
	chainFinal, chainEnc, chainProv, chainIss := faust.ResolveCompositionProfilesWithEncoding(noRefs, "/nonexistent/jai_faust.yml", []string{"dev"})
	if len(chainIss) != 0 {
		t.Fatalf("chain issues (no refs): %+v", chainIss)
	}
	profFinal, profProv, profIss := faust.ResolveProfilesWithProvenance(noRefs, []string{"dev"})
	if len(profIss) != 0 {
		t.Fatalf("profiles issues: %+v", profIss)
	}
	chainBytes, err := faust.EncodeManifest(chainFinal)
	if err != nil {
		t.Fatal(err)
	}
	profBytes, err := faust.EncodeManifest(profFinal)
	if err != nil {
		t.Fatal(err)
	}
	if string(chainBytes) != string(profBytes) {
		t.Fatalf("no-refs chain diverges from profile-over-base:\n chain: %q\nbase:  %q", chainBytes, profBytes)
	}
	if string(chainEnc) != string(profBytes) {
		t.Fatalf("no-refs chain carried encoding diverges from the profile-over-base encoding")
	}
	if chainProv.Fingerprint != profProv.Fingerprint {
		t.Fatalf("no-refs chain fingerprint = %s, want %s (profile-over-base, as today)", chainProv.Fingerprint, profProv.Fingerprint)
	}

	// Refs, no selection: identical to ResolveCompositionWithProvenance.
	mp, m := chainFacadeRepo(t)
	chainComposed, chainCompEnc, chainCompProv, chainCompIss := faust.ResolveCompositionProfilesWithEncoding(m, mp, nil)
	if len(chainCompIss) != 0 {
		t.Fatalf("chain issues (no selection): %+v", chainCompIss)
	}
	compFinal, compProv, compIss := faust.ResolveCompositionWithProvenance(m, mp)
	if len(compIss) != 0 {
		t.Fatalf("composition issues: %+v", compIss)
	}
	chainCompBytes, err := faust.EncodeManifest(chainComposed)
	if err != nil {
		t.Fatal(err)
	}
	compBytes, err := faust.EncodeManifest(compFinal)
	if err != nil {
		t.Fatal(err)
	}
	if string(chainCompBytes) != string(compBytes) {
		t.Fatalf("refs-no-selection chain diverges from the composition resolution:\n chain: %q\ncomp:  %q", chainCompBytes, compBytes)
	}
	if string(chainCompEnc) != string(compBytes) {
		t.Fatalf("refs-no-selection chain carried encoding diverges from the composition encoding")
	}
	if chainCompProv.Fingerprint != compProv.Fingerprint {
		t.Fatalf("refs-no-selection chain fingerprint = %s, want %s (the composition resolution, as today)", chainCompProv.Fingerprint, compProv.Fingerprint)
	}
	if len(chainCompProv.Profiles) != 0 {
		t.Fatalf("refs-no-selection chain provenance profiles = %+v, want none (no selection: byte-identical)", chainCompProv.Profiles)
	}
}

// TestResolveCompositionProfilesChainAlwaysCopies pins the always-defensive-
// deep-copy contract (d32cebb) on the new chain paths: the combination result
// never aliases the input manifest or any ref's manifest (mutating it never
// changes an input), and the identity path (no refs, no selection) returns a
// deep copy, never the caller's own object.
func TestResolveCompositionProfilesChainAlwaysCopies(t *testing.T) {
	mp, m := chainFacadeRepo(t)

	// Combination path: mutate the final document; the input manifest is
	// unchanged (the result never aliases it) and the ref file on disk is
	// untouched.
	final, iss := faust.ResolveCompositionProfiles(m, mp, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("chain issues: %+v", iss)
	}
	final.Boundaries.DenyPaths = append(final.Boundaries.DenyPaths, "mutated/**")
	final.Name = "mutated"
	delete(final.Commands, "lint")
	// If the result aliased the input, these mutations would have reached m:
	// its name, its composition member and its profiles list must be intact.
	if m.Name != "chain-both" {
		t.Fatalf("input manifest name mutated: %q, want chain-both untouched", m.Name)
	}
	if m.Composition == nil || len(m.Composition.Refs) != 1 || m.Composition.Refs[0] != "base/jai_faust.yml" {
		t.Fatalf("input manifest composition mutated: %+v, want the declared ref untouched", m.Composition)
	}
	if len(m.Profiles) != 1 || m.Profiles[0].Name != "dev" {
		t.Fatalf("input manifest profiles mutated: %+v, want the declared profile untouched", m.Profiles)
	}
	refData, err := os.ReadFile(filepath.Join(filepath.Dir(mp), "base", "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	refM := parseProfilesFixture(t, string(refData))
	if len(refM.Boundaries.DenyPaths) != 1 || refM.Boundaries.DenyPaths[0] != "base-private/**" {
		t.Fatalf("ref manifest boundaries mutated: %+v, want [base-private/**] untouched", refM.Boundaries)
	}

	// Identity path (no refs, no selection): a deep copy, never the caller's
	// own object.
	plain := parseProfilesFixture(t, profilesFixtureManifest)
	plain.Composition = nil
	idFinal, idIss := faust.ResolveCompositionProfiles(plain, "/nonexistent/jai_faust.yml", nil)
	if len(idIss) != 0 {
		t.Fatalf("identity chain issues: %+v", idIss)
	}
	if idFinal == plain {
		t.Fatal("identity path returned the caller's own document: the facade contract is always a defensive deep copy")
	}
	idFinal.Name = "mutated"
	if plain.Name == "mutated" {
		t.Fatal("identity path result aliases the input: mutating it changed the input")
	}
}

// TestResolveCompositionProfilesNilManifest pins the nil-manifest facade
// contract: all three chain entry points fail closed with the core's
// decode_error issue and a nil manifest — they never panic on a nil input
// (the facade's identity-path deep copy is nil-safe).
func TestResolveCompositionProfilesNilManifest(t *testing.T) {
	// ResolveCompositionProfiles: decode_error, nil manifest, no panic.
	m, iss := faust.ResolveCompositionProfiles(nil, "", []string{"x"})
	if m != nil {
		t.Fatalf("nil manifest: got %+v, want nil", m)
	}
	if len(iss) != 1 || iss[0].Code != "decode_error" {
		t.Fatalf("nil manifest issues = %+v, want exactly one decode_error", iss)
	}

	// ResolveCompositionProfilesWithProvenance: same contract.
	m2, prov2, iss2 := faust.ResolveCompositionProfilesWithProvenance(nil, "", []string{"x"})
	if m2 != nil || prov2 != nil {
		t.Fatalf("nil manifest (WithProvenance): got manifest=%v prov=%v, want both nil", m2, prov2)
	}
	if len(iss2) != 1 || iss2[0].Code != "decode_error" {
		t.Fatalf("nil manifest (WithProvenance) issues = %+v, want exactly one decode_error", iss2)
	}

	// ResolveCompositionProfilesWithEncoding: same contract.
	m3, enc3, prov3, iss3 := faust.ResolveCompositionProfilesWithEncoding(nil, "", []string{"x"})
	if m3 != nil || enc3 != nil || prov3 != nil {
		t.Fatalf("nil manifest (WithEncoding): got manifest=%v enc=%v prov=%v, want all nil", m3, enc3, prov3)
	}
	if len(iss3) != 1 || iss3[0].Code != "decode_error" {
		t.Fatalf("nil manifest (WithEncoding) issues = %+v, want exactly one decode_error", iss3)
	}
}
