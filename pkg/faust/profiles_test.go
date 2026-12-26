// Behavior tests for the profiles-resolution face of pkg/faust (S3 of the
// v2-lts-closure work; context: SPEC.md §8 Profiles and the CHANGELOG.md
// v1.9.0/v2.0.0 entries): ResolveProfiles and
// ResolveProfilesWithProvenance are the library face of the core resolver
// (internal/manifest.ResolveProfiles/ResolveProfilesWithProvenance). These
// tests pin the facade contract: the composed effective manifest, the
// defensive deep copy (the result never aliases the input), the identity
// path (no selection = the base manifest), fail-closed issues and the
// provenance record.
package faust_test

import (
	"testing"

	"github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

// profilesFixtureManifest declares three profiles over a valid base: "base"
// carries commands + boundaries, "dev" inherits base with tooling.agents and
// "prod" inherits base with services (the same shape the CLI profiles tests
// use).
const profilesFixtureManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
profiles:
  - name: base
    commands:
      build: go build ./...
    boundaries:
      deny_paths:
        - "secrets/**"
  - name: dev
    inherits: [base]
    tooling:
      agents:
        - name: reviewer
          why: "reviews the changes"
  - name: prod
    inherits: [base]
    services:
      - name: api
        cmd: serve
        readiness:
          port: 8080
`

// profilesCycleManifest declares an inheritance cycle (a -> b -> a): decode
// is clean (cycles are a resolver property), but resolution fails closed
// with composition_cycle.
const profilesCycleManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
profiles:
  - name: a
    inherits: [b]
  - name: b
    inherits: [a]
`

func parseProfilesFixture(t *testing.T, data string) *faust.Manifest {
	t.Helper()
	m, issues := faust.ParseManifest([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("fixture does not parse: %+v", issues)
	}
	return m
}

// TestResolveProfilesFacade pins the composed effective manifest: the
// selected profile composes over the base (the bottom layer), the active
// profile's name is the effective manifest name, the selection is consumed
// (the composed manifest does not carry the profiles member) and the
// inherited members fall through (base's commands and boundaries survive
// into the dev resolution).
func TestResolveProfilesFacade(t *testing.T) {
	lib := parseProfilesFixture(t, profilesFixtureManifest)
	composed, issues := faust.ResolveProfiles(lib, []string{"dev"})
	if len(issues) != 0 {
		t.Fatalf("ResolveProfiles issues = %+v, want none", issues)
	}
	if composed == nil {
		t.Fatal("ResolveProfiles returned a nil manifest with no issues")
	}
	if composed.Name != "dev" {
		t.Errorf("composed name = %q, want %q (the active profile's name is the effective manifest name)", composed.Name, "dev")
	}
	if len(composed.Profiles) != 0 {
		t.Errorf("composed manifest carries %d profiles, want 0 (the selection is consumed)", len(composed.Profiles))
	}
	if composed.Commands["build"] == nil {
		t.Error("composed commands missing build: the inherited profile's members must fall through to the base layer")
	}
	if composed.Boundaries == nil || len(composed.Boundaries.DenyPaths) != 1 || composed.Boundaries.DenyPaths[0] != "secrets/**" {
		t.Errorf("composed boundaries = %+v, want the inherited deny_paths [secrets/**]", composed.Boundaries)
	}
	if composed.Tooling == nil || len(composed.Tooling.Agents) != 1 || composed.Tooling.Agents[0].Name != "reviewer" {
		t.Errorf("composed tooling = %+v, want the dev profile's agents [reviewer]", composed.Tooling)
	}
}

// TestResolveProfilesDefensiveDeepCopy pins the v1.9.0 composition
// guarantee on the profiles face: the composed result is a defensive deep
// copy — it never aliases the input manifest or any declared profile's
// fragment, so mutating the result never changes an input.
func TestResolveProfilesDefensiveDeepCopy(t *testing.T) {
	lib := parseProfilesFixture(t, profilesFixtureManifest)
	composed, issues := faust.ResolveProfiles(lib, []string{"dev"})
	if len(issues) != 0 {
		t.Fatalf("ResolveProfiles issues = %+v, want none", issues)
	}
	if composed == lib {
		t.Fatal("composed result aliases the input manifest: the result must be a defensive deep copy")
	}
	// Guard the shape before dereferencing: a regression to a nil Boundaries
	// or Tooling must report the merge defect readably, not panic with a
	// nil-pointer stack trace.
	if composed.Boundaries == nil || len(composed.Boundaries.DenyPaths) == 0 {
		t.Fatalf("composed boundaries = %+v, want non-nil boundaries carrying at least the inherited deny path (the base profile's fragment)", composed.Boundaries)
	}
	if composed.Tooling == nil || len(composed.Tooling.Agents) == 0 {
		t.Fatalf("composed tooling = %+v, want non-nil tooling carrying at least the dev profile's agent", composed.Tooling)
	}
	// Mutate the result through every layer it draws from: the composed
	// manifest itself, the inherited boundaries (the base profile's
	// fragment) and the profile's own tooling (the dev fragment).
	composed.Name = "mutated"
	composed.Boundaries.DenyPaths[0] = "mutated/**"
	composed.Tooling.Agents[0].Name = "mutated"
	// The input must be untouched: the declared profiles keep their own
	// fragments and the base manifest keeps its own members.
	if lib.Name != "demo" {
		t.Errorf("input name changed to %q: the result aliases the input", lib.Name)
	}
	if lib.Boundaries != nil {
		t.Errorf("base manifest grew boundaries %+v: the result aliases the base layer", lib.Boundaries)
	}
	if lib.Profiles[0].Boundaries == nil || lib.Profiles[0].Boundaries.DenyPaths[0] != "secrets/**" {
		t.Errorf("base profile's boundaries changed to %+v: the result aliases the profile fragment", lib.Profiles[0].Boundaries)
	}
	if lib.Profiles[1].Tooling == nil || lib.Profiles[1].Tooling.Agents[0].Name != "reviewer" {
		t.Errorf("dev profile's tooling changed to %+v: the result aliases the profile fragment", lib.Profiles[1].Tooling)
	}
}

// TestResolveProfilesIdentity pins the identity path: an empty selection is
// the base manifest (the standard) — content-identical, with no provenance
// and no issues — returned as a defensive deep copy, never the caller's own
// object.
func TestResolveProfilesIdentity(t *testing.T) {
	lib := parseProfilesFixture(t, profilesFixtureManifest)
	composed, issues := faust.ResolveProfiles(lib, nil)
	if len(issues) != 0 {
		t.Fatalf("ResolveProfiles(nil selection) issues = %+v, want none", issues)
	}
	if composed == lib {
		t.Fatal("empty selection returned the caller's own document: resolution must ALWAYS return a defensive deep copy, identity path included")
	}
	if composed.Name != lib.Name || len(composed.Profiles) != len(lib.Profiles) {
		t.Errorf("identity-path result is not content-identical to the base manifest: %+v vs %+v", composed, lib)
	}
	_, prov, iss := faust.ResolveProfilesWithProvenance(lib, nil)
	if len(iss) != 0 || prov != nil {
		t.Errorf("empty selection: prov = %+v, iss = %+v, want nil/none (identity path)", prov, iss)
	}
}

// TestResolveProfilesIdentityAlwaysCopies pins the always-copy contract
// (external re-evaluation follow-up): an empty selection takes the identity
// path, and the result is a content-identical defensive deep copy — never
// the caller's own document — so mutating the result (including through its
// nested reference-typed members) never changes the input.
func TestResolveProfilesIdentityAlwaysCopies(t *testing.T) {
	lib := parseProfilesFixture(t, profilesFixtureManifest)

	composed, issues := faust.ResolveProfiles(lib, nil)
	if len(issues) != 0 {
		t.Fatalf("ResolveProfiles(nil selection) issues = %+v, want none", issues)
	}
	if composed == lib {
		t.Fatalf("empty selection returned the caller's own document (%p): resolution must ALWAYS return a defensive deep copy, identity path included", composed)
	}
	// Mutate the result through every reference-typed member the base
	// manifest carries: scalars, the profiles slice (with a nested fragment
	// section) and the commands map.
	composed.Name = "mutated"
	composed.Profiles[0].Name = "mutated"
	if composed.Profiles[0].Boundaries != nil {
		composed.Profiles[0].Boundaries.DenyPaths[0] = "mutated/**"
	}
	if composed.Commands != nil {
		delete(composed.Commands, "build")
	}
	// The input must be untouched everywhere: a shallow or aliased copy
	// would leak at least one of these mutations back into lib.
	if lib.Name != "demo" {
		t.Errorf("input name changed to %q: the identity-path result aliases the input", lib.Name)
	}
	if lib.Profiles[0].Name != "base" {
		t.Errorf("input profiles[0] changed to %q: the identity-path result aliases the input's profiles slice", lib.Profiles[0].Name)
	}
	if lib.Profiles[0].Boundaries != nil && lib.Profiles[0].Boundaries.DenyPaths[0] != "secrets/**" {
		t.Errorf("input base profile's boundaries changed to %+v: the identity-path result aliases the input's nested fragments", lib.Profiles[0].Boundaries)
	}

	lib2 := parseProfilesFixture(t, profilesFixtureManifest)
	composed2, prov, iss := faust.ResolveProfilesWithProvenance(lib2, []string{})
	if len(iss) != 0 || prov != nil {
		t.Fatalf("ResolveProfilesWithProvenance(empty selection) = prov %+v, iss %+v, want nil/none (identity path)", prov, iss)
	}
	if composed2 == lib2 {
		t.Fatalf("empty selection returned the caller's own document (%p): resolution must ALWAYS return a defensive deep copy, identity path included", composed2)
	}
	composed2.Name = "mutated-through-the-provenance-identity-path"
	if lib2.Name != "demo" {
		t.Errorf("mutating the provenance identity-path result changed the input (lib2.Name = %q): the result must never alias the input", lib2.Name)
	}
}

// TestResolveProfilesFailClosed pins the fail-closed contract: an unknown
// selection and an inherits cycle are returned as Issues with no partial
// effective manifest alongside.
func TestResolveProfilesFailClosed(t *testing.T) {
	lib := parseProfilesFixture(t, profilesFixtureManifest)
	composed, issues := faust.ResolveProfiles(lib, []string{"nope"})
	if composed != nil {
		t.Errorf("unknown selection returned a manifest %+v: fail closed, no partial result", composed)
	}
	if len(issues) != 1 || issues[0].Code != "profile_not_found" {
		t.Fatalf("unknown selection issues = %+v, want exactly one profile_not_found", issues)
	}

	cycle := parseProfilesFixture(t, profilesCycleManifest)
	composed, issues = faust.ResolveProfiles(cycle, []string{"a"})
	if composed != nil {
		t.Errorf("inherits cycle returned a manifest %+v: fail closed, no partial result", composed)
	}
	if len(issues) != 1 || issues[0].Code != "composition_cycle" {
		t.Fatalf("inherits cycle issues = %+v, want exactly one composition_cycle", issues)
	}
}

// TestResolveProfilesProvenance pins the provenance variant: one source per
// selected profile, in selection order, each carrying the members its
// fragment contributed, plus the fingerprint of the composed document —
// the same digest ComposedFingerprint produces.
func TestResolveProfilesProvenance(t *testing.T) {
	lib := parseProfilesFixture(t, profilesFixtureManifest)
	composed, prov, issues := faust.ResolveProfilesWithProvenance(lib, []string{"base", "dev"})
	if len(issues) != 0 {
		t.Fatalf("ResolveProfilesWithProvenance issues = %+v, want none", issues)
	}
	if prov == nil {
		t.Fatal("ResolveProfilesWithProvenance returned a nil provenance with no issues")
	}
	if len(prov.Profiles) != 2 {
		t.Fatalf("provenance carries %d profile sources, want 2 (one per selected profile)", len(prov.Profiles))
	}
	if prov.Profiles[0].Name != "base" || prov.Profiles[1].Name != "dev" {
		t.Errorf("provenance sources = [%q, %q], want [base, dev] (selection order)",
			prov.Profiles[0].Name, prov.Profiles[1].Name)
	}
	// The dev profile's fragment contributed tooling (its own member);
	// members are sorted.
	found := false
	for _, m := range prov.Profiles[1].Members {
		if m == "tooling" {
			found = true
		}
	}
	if !found {
		t.Errorf("dev profile source members = %v, want it to include tooling", prov.Profiles[1].Members)
	}
	fp, err := faust.ComposedFingerprint(composed)
	if err != nil {
		t.Fatal(err)
	}
	if prov.Fingerprint != fp {
		t.Errorf("provenance fingerprint = %q, want %q (the composed document's identity)", prov.Fingerprint, fp)
	}
}
