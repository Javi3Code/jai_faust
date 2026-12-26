package manifest

// Tests for the additive profiles member (faust-profiles T1/T2, S2/S3/S6):
// the optional top-level profiles list — named faust-yaml fragments nested
// INLINE within jai_faust.yml, combinable ("combinatoria"), with optional
// (multiple) inheritance — and the resolver that composes the selected
// profiles over the base manifest.
//
// T1 (schema): each profile carries every base faust manifest field inline
// plus the one profile-only member inherits; name is the required unique
// identity. The member follows the established additive recipe: absent
// decodes and encodes byte-identically; an unknown member under a profile is
// unknown_field (exit 2); a profile declaring a version other than the base
// "1" is decode_error (exit 2).
//
// T2 (resolution): select a profile by name; combine several in order
// (combinatoria, last wins); a profile may inherits several (multiple
// inheritance, resolved recursively first). The resolver REUSES the
// composition merge (nearest-wins, LIST members REPLACED wholesale,
// fail-closed, composition_cycle/composition_depth, exit 2). The base
// manifest is the default bottom layer. Provenance records which profile
// contributed which member (additive JSON).
//
// Every profile failure reuses the exit-2 class (no new exit code): the
// codes asserted here — unknown_field, decode_error, missing_field,
// profile_name_dup, profile_inherit_unknown, composition_cycle,
// composition_depth, profile_not_found — are all config_invalid-class.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const profilesBase = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// profilesFixture declares three profiles: a "base" profile carrying commands
// and boundaries, a "dev" profile inheriting base with tooling, and a "prod"
// profile inheriting base with services.
const profilesFixture = profilesBase + `profiles:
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

// ---- T1: the additive member decodes, encodes and stays absent-safe -------

func TestProfilesAbsentDecodesCleanAndEncodesByteIdentical(t *testing.T) {
	// A manifest without the profiles section decodes and encodes exactly as
	// before the member existed: no profiles key anywhere on the wire.
	m, issues := Parse([]byte(profilesBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Profiles != nil {
		t.Fatalf("Profiles = %v, want nil when the section is absent", m.Profiles)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if strings.Contains(string(got), "profiles") {
		t.Fatalf("a manifest without profiles must not encode a profiles key: %q", got)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: .\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want byte-identical %q", got, want)
	}
}

func TestProfilesDecodesFullFragmentsInOrder(t *testing.T) {
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if len(m.Profiles) != 3 {
		t.Fatalf("len(Profiles) = %d, want 3", len(m.Profiles))
	}
	// Declaration order is preserved.
	names := []string{m.Profiles[0].Name, m.Profiles[1].Name, m.Profiles[2].Name}
	if !equalStrings(names, []string{"base", "dev", "prod"}) {
		t.Fatalf("profile names = %v, want [base dev prod] (declaration order)", names)
	}
	// Each profile is a full faust-yaml fragment: every base field inline.
	base := m.Profiles[0]
	if base.Commands["build"] == nil || base.Commands["build"].Shorthand != "go build ./..." {
		t.Fatalf("base profile commands = %+v, want the shorthand build command", base.Commands)
	}
	if base.Boundaries == nil || !equalStrings(base.Boundaries.DenyPaths, []string{"secrets/**"}) {
		t.Fatalf("base profile boundaries = %+v, want deny_paths [secrets/**]", base.Boundaries)
	}
	// inherits is the one profile-only member.
	if !equalStrings(m.Profiles[1].Inherits, []string{"base"}) {
		t.Fatalf("dev inherits = %v, want [base]", m.Profiles[1].Inherits)
	}
	if !equalStrings(m.Profiles[2].Inherits, []string{"base"}) {
		t.Fatalf("prod inherits = %v, want [base]", m.Profiles[2].Inherits)
	}
	if len(base.Inherits) != 0 {
		t.Fatalf("base inherits = %v, want empty (inheritance is optional)", base.Inherits)
	}
	// The dev profile's tooling fragment decodes inline.
	if m.Profiles[1].Tooling == nil || len(m.Profiles[1].Tooling.Agents) != 1 ||
		m.Profiles[1].Tooling.Agents[0].Name != "reviewer" {
		t.Fatalf("dev tooling = %+v, want the reviewer agent declaration", m.Profiles[1].Tooling)
	}
	// The prod profile's services fragment decodes inline.
	if len(m.Profiles[2].Services) != 1 || m.Profiles[2].Services[0].Name != "api" ||
		m.Profiles[2].Services[0].Readiness.Port == nil || *m.Profiles[2].Services[0].Readiness.Port != 8080 {
		t.Fatalf("prod services = %+v, want the api service on port 8080", m.Profiles[2].Services)
	}
}

func TestProfilesRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(got), "profiles:") {
		t.Fatalf("Encode lost the profiles section: %q", got)
	}
	// Round-trip: the encoded document re-parses to the same profiles.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	if len(m2.Profiles) != 3 {
		t.Fatalf("round-trip profiles = %d, want 3", len(m2.Profiles))
	}
	for i := range m.Profiles {
		if m2.Profiles[i].Name != m.Profiles[i].Name {
			t.Fatalf("round-trip profile[%d].name = %q, want %q", i, m2.Profiles[i].Name, m.Profiles[i].Name)
		}
		if !equalStrings(m2.Profiles[i].Inherits, m.Profiles[i].Inherits) {
			t.Fatalf("round-trip profile[%d].inherits = %v, want %v", i, m2.Profiles[i].Inherits, m.Profiles[i].Inherits)
		}
	}
	if m2.Profiles[0].Commands["build"] == nil || m2.Profiles[0].Commands["build"].Shorthand != "go build ./..." {
		t.Fatalf("round-trip lost the base profile commands: %+v", m2.Profiles[0].Commands)
	}
	if len(m2.Profiles[2].Services) != 1 || m2.Profiles[2].Services[0].Name != "api" {
		t.Fatalf("round-trip lost the prod profile services: %+v", m2.Profiles[2].Services)
	}
	// Deterministic: repeated encodes are byte-identical.
	again, _ := Encode(m)
	if string(again) != string(got) {
		t.Fatalf("Encode not deterministic:\n%q\n%q", got, again)
	}
}

func TestProfilesEmptyListDecodesClean(t *testing.T) {
	// profiles: [] is a declared section with an empty list — it decodes
	// clean and the resolver is a no-op for it (no profiles to select).
	m, issues := Parse([]byte(profilesBase + "profiles: []\n"))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if len(m.Profiles) != 0 {
		t.Fatalf("Profiles = %v, want empty", m.Profiles)
	}
}

// ---- T1: strict decode — the closed member set -----------------------------

func TestProfilesUnknownMemberIsUnknownField(t *testing.T) {
	src := profilesBase + `profiles:
  - name: dev
    bogus: 1
`
	_, issues := Parse([]byte(src))
	var found bool
	for _, iss := range issues {
		if iss.Code == "unknown_field" && strings.Contains(iss.Message, "bogus") {
			found = true
		}
	}
	if !found {
		t.Fatalf("an unknown member under a profile must be unknown_field: %v", issues)
	}
}

func TestProfilesUnknownNestedMemberIsUnknownField(t *testing.T) {
	// Strictness reaches inside the profile's own sections: an unknown key
	// under the profile's boundaries is unknown_field, like everywhere else.
	src := profilesBase + `profiles:
  - name: dev
    boundaries:
      deny_paths:
        - "secrets/**"
      bogus_key: 1
`
	_, issues := Parse([]byte(src))
	var found bool
	for _, iss := range issues {
		if iss.Code == "unknown_field" && strings.Contains(iss.Message, "bogus_key") {
			found = true
		}
	}
	if !found {
		t.Fatalf("an unknown member under a profile's boundaries must be unknown_field: %v", issues)
	}
}

func TestProfilesNonListIsDecodeError(t *testing.T) {
	// profiles as a bare string: a type error, reported as decode_error.
	_, issues := Parse([]byte(profilesBase + "profiles: just-a-string\n"))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("a non-list profiles must be decode_error: %v", issues)
	}
	// profiles as a mapping: also decode_error.
	_, issues = Parse([]byte(profilesBase + "profiles:\n  a: b\n"))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("a mapping profiles must be decode_error: %v", issues)
	}
	// A profile entry that is not a mapping: also decode_error, fail-closed.
	_, issues = Parse([]byte(profilesBase + "profiles:\n  - just-a-string\n"))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("a non-mapping profile entry must be decode_error: %v", issues)
	}
}

// ---- T1: name is the required unique identity ------------------------------

func TestProfilesMissingNameIsMissingField(t *testing.T) {
	src := profilesBase + `profiles:
  - commands:
      build: go build ./...
`
	_, issues := Parse([]byte(src))
	var found bool
	for _, iss := range issues {
		if iss.Code == "missing_field" && iss.Field == "profiles[0].name" {
			found = true
		}
	}
	if !found {
		t.Fatalf("a profile without a name must be missing_field at profiles[0].name: %v", issues)
	}
}

func TestProfilesDuplicateNameIsProfileNameDup(t *testing.T) {
	src := profilesBase + `profiles:
  - name: dev
    tooling:
      agents:
        - name: a
  - name: dev
    tooling:
      agents:
        - name: b
`
	_, issues := Parse([]byte(src))
	var found bool
	for _, iss := range issues {
		if iss.Code == "profile_name_dup" && strings.Contains(iss.Message, "dev") {
			found = true
		}
	}
	if !found {
		t.Fatalf("two profiles sharing a name must be profile_name_dup: %v", issues)
	}
}

// ---- T1: version is fixed at the base --------------------------------------

func TestProfilesVersionMustBeBaseVersion(t *testing.T) {
	// A profile declaring version 2 (anything other than the base "1") is a
	// decode error, fail-closed: the contract version is uniform.
	src := profilesBase + `profiles:
  - name: dev
    version: 2
`
	_, issues := Parse([]byte(src))
	var found bool
	for _, iss := range issues {
		if iss.Code == "decode_error" && iss.Field == "profiles[0].version" {
			found = true
		}
	}
	if !found {
		t.Fatalf("a profile declaring version 2 must be decode_error at profiles[0].version: %v", issues)
	}
	// Declaring the base version (1) is clean.
	src = profilesBase + `profiles:
  - name: dev
    version: 1
`
	if _, issues := Parse([]byte(src)); len(issues) != 0 {
		t.Fatalf("a profile declaring version 1 must decode clean: %v", issues)
	}
	// Absent version is clean (the base version applies).
	src = profilesBase + `profiles:
  - name: dev
`
	if _, issues := Parse([]byte(src)); len(issues) != 0 {
		t.Fatalf("a profile without version must decode clean: %v", issues)
	}
}

// ---- T1: inherits addresses declared profiles ------------------------------

func TestProfilesInheritsUnknownTarget(t *testing.T) {
	src := profilesBase + `profiles:
  - name: dev
    inherits: [nope]
`
	_, issues := Parse([]byte(src))
	var found bool
	for _, iss := range issues {
		if iss.Code == "profile_inherit_unknown" && strings.Contains(iss.Message, "nope") {
			found = true
		}
	}
	if !found {
		t.Fatalf("an inherits entry naming an undeclared profile must be profile_inherit_unknown: %v", issues)
	}
}

func TestProfilesInheritsForwardReferenceIsClean(t *testing.T) {
	// An inherits entry may name a profile declared LATER in the list: the
	// whole list is in memory, so forward references resolve.
	src := profilesBase + `profiles:
  - name: dev
    inherits: [base]
  - name: base
    commands:
      build: go build ./...
`
	if _, issues := Parse([]byte(src)); len(issues) != 0 {
		t.Fatalf("a forward inherits reference must decode clean: %v", issues)
	}
}

func TestProfilesInheritsEmptyEntryIsDecodeError(t *testing.T) {
	src := profilesBase + `profiles:
  - name: dev
    inherits: [""]
`
	_, issues := Parse([]byte(src))
	if !hasCode(issues, "decode_error") {
		t.Fatalf("an empty inherits entry must be decode_error (fail-closed at decode): %v", issues)
	}
}

// ---- T2: selection and the base bottom layer --------------------------------

func TestResolveProfilesNoSelectionIsIdentity(t *testing.T) {
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	// No profile selected = the base manifest (the standard): identity.
	got, iss := ResolveProfiles(m, nil)
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	if got != m {
		t.Fatal("an empty selection must return the base manifest unchanged (identity)")
	}
	got, prov, iss := ResolveProfilesWithProvenance(m, []string{})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfilesWithProvenance issues = %v, want none", iss)
	}
	if got != m || prov != nil {
		t.Fatal("an empty selection must be the identity with nil provenance")
	}
}

func TestResolveProfilesBaseManifestIsBottomLayer(t *testing.T) {
	// The base manifest is the default bottom layer: members the selected
	// profile does not declare fall through to it, and the profile's own
	// members ride on top. The active profile's name is the effective name.
	src := profilesBase + `commands:
  build: go build ./...
profiles:
  - name: dev
    tooling:
      agents:
        - name: reviewer
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	if effective.Name != "dev" {
		t.Fatalf("name = %q, want dev (the active profile's name is the effective manifest name)", effective.Name)
	}
	if effective.Commands["build"] == nil || effective.Commands["build"].Shorthand != "go build ./..." {
		t.Fatalf("commands = %+v, want the base manifest's build command (bottom layer)", effective.Commands)
	}
	if effective.Tooling == nil || len(effective.Tooling.Agents) != 1 ||
		effective.Tooling.Agents[0].Name != "reviewer" {
		t.Fatalf("tooling = %+v, want the profile's reviewer agent", effective.Tooling)
	}
	// The base manifest's scalar identity members the profile does not
	// declare ride along.
	if effective.Short != "demo" || effective.Purpose != "A demo repository." {
		t.Fatalf("short/purpose = %q/%q, want the base manifest's (bottom layer)", effective.Short, effective.Purpose)
	}
	// The effective manifest does not carry the profiles member.
	if effective.Profiles != nil {
		t.Fatalf("Profiles = %+v, want nil (consumed by the resolution)", effective.Profiles)
	}
}

func TestResolveProfilesCombinatoriaLastWins(t *testing.T) {
	// Combinatoria: the selected profiles compose in selection order, the
	// last one wins. dev and prod each declare different members; both ride.
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"dev", "prod"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	// The last selected profile's name wins.
	if effective.Name != "prod" {
		t.Fatalf("name = %q, want prod (last wins)", effective.Name)
	}
	// dev's tooling rides (prod does not declare tooling).
	if effective.Tooling == nil || len(effective.Tooling.Agents) != 1 ||
		effective.Tooling.Agents[0].Name != "reviewer" {
		t.Fatalf("tooling = %+v, want dev's reviewer (prod does not declare tooling)", effective.Tooling)
	}
	// prod's services ride.
	if len(effective.Services) != 1 || effective.Services[0].Name != "api" {
		t.Fatalf("services = %+v, want prod's api service", effective.Services)
	}
	// Both inherit the base profile: its commands and boundaries ride.
	if effective.Commands["build"] == nil || effective.Commands["build"].Shorthand != "go build ./..." {
		t.Fatalf("commands = %+v, want the base profile's build command", effective.Commands)
	}
	if effective.Boundaries == nil || !equalStrings(effective.Boundaries.DenyPaths, []string{"secrets/**"}) {
		t.Fatalf("boundaries = %+v, want the base profile's deny_paths", effective.Boundaries)
	}
}

func TestResolveProfilesListMembersReplacedWholesale(t *testing.T) {
	// LIST members are REPLACED by the nearest layer that declares them,
	// never concatenated — the composition merge rule, reused.
	src := profilesBase + `services:
  - name: db
    cmd: postgres
    readiness:
      port: 5432
boundaries:
  deny_paths:
    - "base-private/**"
profiles:
  - name: dev
    services:
      - name: api
        cmd: serve
        readiness:
          port: 8080
    boundaries:
      deny_paths:
        - "profile-secret/**"
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	if len(effective.Services) != 1 || effective.Services[0].Name != "api" {
		t.Fatalf("services = %+v, want only the profile's api (replaced, not concatenated with the base's db)", effective.Services)
	}
	if effective.Boundaries == nil || !equalStrings(effective.Boundaries.DenyPaths, []string{"profile-secret/**"}) {
		t.Fatalf("boundaries = %+v, want the profile's deny_paths (the section is composed as a whole from the nearest layer that declares it)", effective.Boundaries)
	}
}

// ---- T2: inheritance (multiple, recursive) ----------------------------------

func TestResolveProfilesInheritanceRecursive(t *testing.T) {
	// c inherits b, b inherits a: each inherited profile is itself resolved
	// (recursively) first. a declares commands; c's own members win.
	src := profilesBase + `profiles:
  - name: a
    commands:
      build: go build ./...
  - name: b
    inherits: [a]
    tooling:
      agents:
        - name: mid
  - name: c
    inherits: [b]
    services:
      - name: api
        cmd: serve
        readiness:
          port: 8080
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"c"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	if effective.Commands["build"] == nil || effective.Commands["build"].Shorthand != "go build ./..." {
		t.Fatalf("commands = %+v, want a's build command inherited transitively", effective.Commands)
	}
	if effective.Tooling == nil || len(effective.Tooling.Agents) != 1 ||
		effective.Tooling.Agents[0].Name != "mid" {
		t.Fatalf("tooling = %+v, want b's mid agent inherited transitively", effective.Tooling)
	}
	if len(effective.Services) != 1 || effective.Services[0].Name != "api" {
		t.Fatalf("services = %+v, want c's own api service", effective.Services)
	}
	if effective.Name != "c" {
		t.Fatalf("name = %q, want c (the selected profile's name)", effective.Name)
	}
}

func TestResolveProfilesMultipleInheritanceLastWins(t *testing.T) {
	// A profile may inherits several (multiple inheritance): the inherited
	// profiles compose in declaration order (last wins) and the profile's
	// own members override all of them (nearest wins).
	src := profilesBase + `profiles:
  - name: a
    services:
      - name: from-a
        cmd: a
        readiness:
          port: 1001
  - name: b
    services:
      - name: from-b
        cmd: b
        readiness:
          port: 1002
  - name: c
    inherits: [a, b]
    tooling:
      agents:
        - name: agent-c
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"c"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	// b is later in the inherits list: its services replace a's (LIST
	// members replaced wholesale, last wins).
	if len(effective.Services) != 1 || effective.Services[0].Name != "from-b" {
		t.Fatalf("services = %+v, want only from-b (b is later in inherits, last wins)", effective.Services)
	}
	if effective.Tooling == nil || len(effective.Tooling.Agents) != 1 ||
		effective.Tooling.Agents[0].Name != "agent-c" {
		t.Fatalf("tooling = %+v, want c's own agent (own members override all inherited)", effective.Tooling)
	}
}

func TestResolveProfilesOwnMembersOverrideInherited(t *testing.T) {
	// The profile's own members override the inherited ones (nearest wins),
	// on scalars and on LIST members alike.
	src := profilesBase + `profiles:
  - name: base
    purpose: The base purpose.
    services:
      - name: from-base
        cmd: base
        readiness:
          port: 2001
  - name: dev
    inherits: [base]
    purpose: The dev purpose.
    services:
      - name: from-dev
        cmd: dev
        readiness:
          port: 2002
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	if effective.Purpose != "The dev purpose." {
		t.Fatalf("purpose = %q, want the dev profile's own (nearest wins)", effective.Purpose)
	}
	if len(effective.Services) != 1 || effective.Services[0].Name != "from-dev" {
		t.Fatalf("services = %+v, want only from-dev (replaced, not concatenated)", effective.Services)
	}
}

// ---- T2: cycle detection and depth bound (composition codes, exit 2) -------

func TestResolveProfilesCycleIsExit2(t *testing.T) {
	src := profilesBase + `profiles:
  - name: a
    inherits: [b]
  - name: b
    inherits: [a]
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, iss := ResolveProfiles(m, []string{"a"})
	if !hasCode(iss, "composition_cycle") {
		t.Fatalf("a mutual inherits cycle must be composition_cycle: %v", iss)
	}
}

func TestResolveProfilesSelfCycleIsExit2(t *testing.T) {
	src := profilesBase + `profiles:
  - name: a
    inherits: [a]
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, iss := ResolveProfiles(m, []string{"a"})
	if !hasCode(iss, "composition_cycle") {
		t.Fatalf("a self-inheriting profile must be composition_cycle: %v", iss)
	}
}

// profileChainManifest builds a chain of n profiles: p0 inherits p1, p1
// inherits p2, ... The last declares no inherits.
func profileChainManifest(n int) string {
	var b strings.Builder
	b.WriteString(profilesBase)
	b.WriteString("profiles:\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "  - name: p%d\n", i)
		if i < n-1 {
			fmt.Fprintf(&b, "    inherits: [p%d]\n", i+1)
		}
	}
	return b.String()
}

func TestResolveProfilesDepthLimitExit2(t *testing.T) {
	// A chain of CompositionMaxDepth + 1 profiles: the link that would push
	// the chain beyond the limit is composition_depth.
	src := profileChainManifest(CompositionMaxDepth + 1)
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, iss := ResolveProfiles(m, []string{"p0"})
	if !hasCode(iss, "composition_depth") {
		t.Fatalf("a chain beyond depth %d must be composition_depth: %v", CompositionMaxDepth, iss)
	}
}

func TestResolveProfilesDepthExactlyAtLimitSucceeds(t *testing.T) {
	// A chain of exactly CompositionMaxDepth profiles resolves clean: the
	// selected profile is depth 1 and the next link would fail.
	src := profileChainManifest(CompositionMaxDepth)
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, iss := ResolveProfiles(m, []string{"p0"})
	if len(iss) != 0 {
		t.Fatalf("a chain of exactly %d must resolve clean: %v", CompositionMaxDepth, iss)
	}
	if effective.Name != "p0" {
		t.Fatalf("name = %q, want p0 (the selected profile)", effective.Name)
	}
}

// ---- T2: unknown selection fails closed -------------------------------------

func TestResolveProfilesUnknownSelection(t *testing.T) {
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, iss := ResolveProfiles(m, []string{"nope"})
	if !hasCode(iss, "profile_not_found") {
		t.Fatalf("selecting an undeclared profile must be profile_not_found: %v", iss)
	}
	// A manifest without any profiles: every selection is unknown.
	m2, issues := Parse([]byte(profilesBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, iss = ResolveProfiles(m2, []string{"dev"})
	if !hasCode(iss, "profile_not_found") {
		t.Fatalf("selecting a profile from a manifest without profiles must be profile_not_found: %v", iss)
	}
}

func TestResolveProfilesNilManifest(t *testing.T) {
	_, iss := ResolveProfiles(nil, []string{"dev"})
	if !hasCode(iss, "decode_error") {
		t.Fatalf("a nil manifest must be decode_error: %v", iss)
	}
}

// ---- T2: provenance — which profile contributed which member ----------------

func TestResolveProfilesProvenancePerProfile(t *testing.T) {
	src := profilesBase + `profiles:
  - name: dev
    tooling:
      agents:
        - name: reviewer
  - name: ops
    services:
      - name: api
        cmd: serve
        readiness:
          port: 8080
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	effective, prov, iss := ResolveProfilesWithProvenance(m, []string{"dev", "ops"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfilesWithProvenance issues = %v, want none", iss)
	}
	if effective == nil || prov == nil {
		t.Fatalf("effective = %v, prov = %v, want both", effective, prov)
	}
	// One source per selected profile, in selection order.
	if len(prov.Profiles) != 2 {
		t.Fatalf("prov.Profiles = %+v, want 2 entries (one per selected profile)", prov.Profiles)
	}
	dev := prov.Profiles[0]
	if dev.Name != "dev" {
		t.Fatalf("profiles[0].name = %q, want dev", dev.Name)
	}
	// dev contributed its tooling; the base manifest contributed the scalar
	// identity members (no profile declares them) and ops — the LAST selected
	// profile — won the name member (nearest wins: the active profile's name
	// is the effective manifest name).
	if !equalStrings(dev.Members, []string{"tooling"}) {
		t.Fatalf("dev members = %v, want [tooling] (ops is last and wins the name member)", dev.Members)
	}
	ops := prov.Profiles[1]
	if ops.Name != "ops" {
		t.Fatalf("profiles[1].name = %q, want ops", ops.Name)
	}
	if !equalStrings(ops.Members, []string{"name", "services"}) {
		t.Fatalf("ops members = %v, want [name services] (ops is last: its name wins)", ops.Members)
	}
	// The fingerprint is the sha256-prefixed digest of the composed document.
	if len(prov.Fingerprint) != len("sha256:")+64 || prov.Fingerprint[:7] != "sha256:" {
		t.Fatalf("fingerprint = %q, want sha256:<64 hex>", prov.Fingerprint)
	}
}

func TestResolveProfilesProvenanceInheritanceCreditedToSelected(t *testing.T) {
	// A member an inherited profile declares is credited to the SELECTED
	// profile whose fragment carried it (the transitive record is internal,
	// exactly like the composition resolver's transitive provenance).
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, prov, iss := ResolveProfilesWithProvenance(m, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("issues = %v, want none", iss)
	}
	if len(prov.Profiles) != 1 {
		t.Fatalf("prov.Profiles = %+v, want 1 entry", prov.Profiles)
	}
	dev := prov.Profiles[0]
	if dev.Name != "dev" {
		t.Fatalf("name = %q, want dev", dev.Name)
	}
	if !equalStrings(dev.Inherits, []string{"base"}) {
		t.Fatalf("inherits = %v, want [base]", dev.Inherits)
	}
	// dev's fragment carried the base profile's commands and boundaries plus
	// its own tooling and name.
	if !equalStrings(dev.Members, []string{"boundaries", "commands", "name", "tooling"}) {
		t.Fatalf("dev members = %v, want [boundaries commands name tooling]", dev.Members)
	}
}

func TestResolveProfilesProvenanceJSONAdditive(t *testing.T) {
	// Additive JSON: the composition provenance carries no profiles key
	// (existing consumers are unchanged); the profile provenance carries it.
	compProv := &CompositionProvenance{Fingerprint: "sha256:abc", Sources: []CompositionSource{}}
	raw, err := json.Marshal(compProv)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), `"profiles"`) {
		t.Fatalf("a composition provenance must not carry a profiles key: %s", raw)
	}

	m, issues := Parse([]byte(profilesBase + "profiles:\n  - name: dev\n    tooling:\n      agents:\n        - name: reviewer\n"))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, prov, iss := ResolveProfilesWithProvenance(m, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("issues = %v, want none", iss)
	}
	raw, err = json.Marshal(prov)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"fingerprint", "sources", "profiles"} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("profile provenance missing %q: %s", key, raw)
		}
	}
}

func TestResolveProfilesFingerprintDeterministic(t *testing.T) {
	m, issues := Parse([]byte(profilesFixture))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	_, prov1, iss := ResolveProfilesWithProvenance(m, []string{"dev", "prod"})
	if len(iss) != 0 {
		t.Fatalf("issues = %v, want none", iss)
	}
	_, prov2, iss := ResolveProfilesWithProvenance(m, []string{"dev", "prod"})
	if len(iss) != 0 {
		t.Fatalf("issues = %v, want none", iss)
	}
	// Same inputs, same digest.
	if prov1.Fingerprint != prov2.Fingerprint {
		t.Fatalf("fingerprint not deterministic: %q vs %q", prov1.Fingerprint, prov2.Fingerprint)
	}
	// A different selection composes a different document: a different digest.
	_, prov3, iss := ResolveProfilesWithProvenance(m, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("issues = %v, want none", iss)
	}
	if prov1.Fingerprint == prov3.Fingerprint {
		t.Fatalf("different selections must yield different digests, both = %q", prov1.Fingerprint)
	}
	// The composed document is byte-stable across re-encodes (the round-trip
	// the re-emission relies on).
	enc1, err := Encode(provEffective(t, m, []string{"dev", "prod"}))
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	enc2, err := Encode(provEffective(t, m, []string{"dev", "prod"}))
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if string(enc1) != string(enc2) {
		t.Fatalf("composed document not byte-stable:\n%s\n---\n%s", enc1, enc2)
	}
}

// provEffective resolves and returns the effective manifest (test helper).
func provEffective(t *testing.T, m *Manifest, selection []string) *Manifest {
	t.Helper()
	effective, iss := ResolveProfiles(m, selection)
	if len(iss) != 0 {
		t.Fatalf("ResolveProfiles issues = %v, want none", iss)
	}
	return effective
}
