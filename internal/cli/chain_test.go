package cli

// Tests for the composition→profiles resolution chain (odd/tasks/
// faust-composition-profiles-chain.md, S1-S5; SPEC §7-8 as revised): when a
// manifest declares BOTH composition.refs AND profiles and a profile is
// selected, the refs compose first into the effective document under the
// §7 nearest-wins semantics and only THEN is the selected profile applied
// OVER the composed result — the composed boundaries and members survive
// profile selection, the provenance carries the composed sources AND the
// profile contribution, and the fingerprint is of the FINAL (composed +
// profiled) document.
//
// Backward compatibility (S4): a manifest without composition.refs renders
// byte-identically (profile over base = today's behavior), and a manifest
// with refs but no --profile renders byte-identically; only the combination
// changes.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// chainBothNearest declares BOTH axes at once: composition.refs (the
// file-composition axis) and a profiles section (the profile-selection
// axis). The "dev" profile declares commands only — it does NOT declare
// boundaries, so the composed boundaries (the ref's deny_paths) must survive
// profile selection.
const chainBothNearest = `version: 1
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

// chainBothBaseRef is the referenced manifest: it declares the composed
// boundaries (the deny list that must survive profile selection) and a
// command the profile's commands member replaces.
const chainBothBaseRef = `version: 1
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

// chainBothRepo writes the chain fixture into a hermetic repo and returns it.
func chainBothRepo(t *testing.T) string {
	t.Helper()
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, chainBothNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", chainBothBaseRef)
	return repo
}

// TestShowProfileChainKeepsComposedBoundaries pins the combination case
// (S1/S3): `show --json --profile dev` on a manifest declaring both
// composition.refs and profiles serves the composed boundaries (the ref's
// deny_paths survive profile selection), the profile's members override the
// composed document, the active profile's name is the effective manifest
// name, and the additive data.composition record carries the composed
// sources AND the profile contribution, with the fingerprint of the FINAL
// (composed + profiled) document.
func TestShowProfileChainKeepsComposedBoundaries(t *testing.T) {
	repo := chainBothRepo(t)

	code, stdout := runCLI(t, "show", "--json", "--profile", "dev", repo)
	if code != 0 {
		t.Fatalf("show --json --profile dev: exit = %d, want 0\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			Name       string              `json:"name"`
			Commands   map[string]struct{} `json:"commands"`
			Boundaries struct {
				DenyPaths []string `json:"deny_paths"`
			} `json:"boundaries"`
			Composition *struct {
				Fingerprint string `json:"fingerprint"`
				Sources     []struct {
					Role string `json:"role"`
					Ref  string `json:"ref"`
				} `json:"sources"`
				Profiles []struct {
					Name    string   `json:"name"`
					Members []string `json:"members"`
				} `json:"profiles"`
			} `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("show --json: stdout is not one JSON document: %v\n%s", err, stdout)
	}
	d := doc.Data
	// The active profile's name is the effective manifest name.
	if d.Name != "dev" {
		t.Fatalf("data.name = %q, want dev (the active profile's name)", d.Name)
	}
	// The composed boundaries survive profile selection (S1/S3): the ref's
	// deny_paths ride into the final document — the profile does not declare
	// boundaries, so they fall through the composed document.
	if len(d.Boundaries.DenyPaths) != 1 || d.Boundaries.DenyPaths[0] != "base-private/**" {
		t.Fatalf("data.boundaries.deny_paths = %v, want [base-private/**] (the composed boundary survives profile selection)", d.Boundaries.DenyPaths)
	}
	// The profile's members override the composed document: the profile's
	// commands member REPLACES the composed commands (the ref's build is
	// gone — LIST/map members are replaced wholesale, never merged).
	if _, ok := d.Commands["lint"]; !ok {
		t.Fatalf("data.commands = %v, want the profile's lint (profile members override the composed document)", d.Commands)
	}
	if _, ok := d.Commands["build"]; ok {
		t.Fatalf("data.commands = %v, want the ref's build REPLACED by the profile's commands (wholesale replacement)", d.Commands)
	}
	// Provenance (S5): the composed sources are present (no longer zero) AND
	// the profile contribution is visible.
	if d.Composition == nil {
		t.Fatalf("data.composition missing: the chain must serve its provenance\n%s", stdout)
	}
	if len(d.Composition.Sources) != 2 {
		t.Fatalf("data.composition.sources = %d entries, want 2 (the ref and the referring manifest)", len(d.Composition.Sources))
	}
	roles := map[string]bool{}
	for _, s := range d.Composition.Sources {
		roles[s.Role] = true
	}
	if !roles["ref"] || !roles["self"] {
		t.Fatalf("data.composition.sources roles = %v, want both ref and self", roles)
	}
	if len(d.Composition.Profiles) != 1 {
		t.Fatalf("data.composition.profiles = %d entries, want 1 (the selected profile's contribution)", len(d.Composition.Profiles))
	}
	if d.Composition.Profiles[0].Name != "dev" {
		t.Fatalf("data.composition.profiles[0].name = %q, want dev", d.Composition.Profiles[0].Name)
	}
	if d.Composition.Fingerprint == "" {
		t.Fatal("data.composition.fingerprint empty: the chain must fingerprint the final document")
	}
	// The fingerprint identifies the FINAL (composed + profiled) document:
	// it equals the sha256 of the --composed-yaml bytes of the same chain.
	_, yamlOut := runCLI(t, "show", "--composed-yaml", "--profile", "dev", repo)
	sum := sha256.Sum256([]byte(yamlOut))
	wantFP := "sha256:" + hex.EncodeToString(sum[:])
	if d.Composition.Fingerprint != wantFP {
		t.Fatalf("data.composition.fingerprint = %s, want %s (the fingerprint of the final composed+profiled document)", d.Composition.Fingerprint, wantFP)
	}
}

// TestShowProfileChainComposedYaml pins the composed YAML face of the chain:
// `show --composed-yaml --profile dev` emits the FINAL document — the
// composed boundaries and the profile's commands, the active profile's name,
// neither the composition member (consumed by the chain) nor the profiles
// member (the selection is consumed).
func TestShowProfileChainComposedYaml(t *testing.T) {
	repo := chainBothRepo(t)

	code, stdout := runCLI(t, "show", "--composed-yaml", "--profile", "dev", repo)
	if code != 0 {
		t.Fatalf("show --composed-yaml --profile dev: exit = %d, want 0\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "base-private/**") {
		t.Fatalf("composed YAML lacks the composed deny_paths:\n%s", stdout)
	}
	if !strings.Contains(stdout, "go vet ./...") {
		t.Fatalf("composed YAML lacks the profile's command:\n%s", stdout)
	}
	if strings.Contains(stdout, "go build ./...") {
		t.Fatalf("composed YAML still carries the ref's build command (the profile's commands member must replace it wholesale):\n%s", stdout)
	}
	if strings.Contains(stdout, "composition:") {
		t.Fatalf("composed YAML carries the composition member (consumed by the chain):\n%s", stdout)
	}
	if strings.Contains(stdout, "profiles:") {
		t.Fatalf("composed YAML carries the profiles member (the selection is consumed):\n%s", stdout)
	}
}

// TestShowChainByteIdenticalCompat pins the backward-compatibility floor
// (S4): a manifest with refs but no --profile renders exactly as before the
// chain existed (the composition face carries the composed sources and NO
// profiles key — the additive profiles face stays absent), and a manifest
// without refs renders profile-over-base exactly as before (the composition
// face carries an empty sources array and the profile contribution, the
// shape today's profiles resolution already serves).
func TestShowChainByteIdenticalCompat(t *testing.T) {
	// Refs manifest WITHOUT --profile: the composition face as today —
	// sources present, no profiles key (omitempty, nil).
	repo := chainBothRepo(t)
	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json (refs, no profile): exit = %d, want 0\n%s", code, stdout)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &raw); err != nil {
		t.Fatalf("show --json: %v\n%s", err, stdout)
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw["data"], &data); err != nil {
		t.Fatalf("data: %v", err)
	}
	var comp struct {
		Fingerprint string            `json:"fingerprint"`
		Sources     []json.RawMessage `json:"sources"`
		Profiles    json.RawMessage   `json:"profiles"`
	}
	if err := json.Unmarshal(data["composition"], &comp); err != nil {
		t.Fatalf("data.composition missing on a refs manifest without --profile: %v\n%s", err, stdout)
	}
	if len(comp.Sources) != 2 {
		t.Fatalf("data.composition.sources = %d, want 2 (the composed sources as today)", len(comp.Sources))
	}
	if comp.Profiles != nil {
		t.Fatalf("data.composition.profiles present on a refs manifest without --profile (must stay absent — byte-identical): %v", comp.Profiles)
	}

	// Profiles-only manifest WITH --profile: today's profiles-resolution
	// shape — an empty sources array and the profile contribution.
	profilesOnly := `version: 1
name: profiles-only
short: po
purpose: A manifest with profiles and no composition refs.
path: "."
profiles:
  - name: dev
    commands:
      lint: go vet ./...
`
	repo2 := envelopeFixtureRepo(t, profilesOnly)
	code, stdout = runCLI(t, "show", "--json", "--profile", "dev", repo2)
	if code != 0 {
		t.Fatalf("show --json --profile dev (profiles-only): exit = %d, want 0\n%s", code, stdout)
	}
	// Fresh documents and record (json.Unmarshal into reused values would
	// merge/keep stale fields across subcases).
	var raw2 map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &raw2); err != nil {
		t.Fatalf("show --json: %v\n%s", err, stdout)
	}
	var data2 map[string]json.RawMessage
	if err := json.Unmarshal(raw2["data"], &data2); err != nil {
		t.Fatalf("data: %v", err)
	}
	var comp2 struct {
		Fingerprint string            `json:"fingerprint"`
		Sources     []json.RawMessage `json:"sources"`
		Profiles    json.RawMessage   `json:"profiles"`
	}
	if err := json.Unmarshal(data2["composition"], &comp2); err != nil {
		t.Fatalf("data.composition missing on a profiles manifest with --profile: %v\n%s", err, stdout)
	}
	if len(comp2.Sources) != 0 {
		t.Fatalf("data.composition.sources = %d, want 0 (no composition refs: the sources stay empty, as today)", len(comp2.Sources))
	}
	var profRecords []json.RawMessage
	if err := json.Unmarshal(comp2.Profiles, &profRecords); err != nil {
		t.Fatalf("data.composition.profiles is not a JSON array: %v", err)
	}
	if len(profRecords) != 1 {
		t.Fatalf("data.composition.profiles = %d entries, want 1 (the profile contribution, as today)", len(profRecords))
	}

	// Profiles-only manifest WITHOUT --profile: no composition key at all.
	code, stdout = runCLI(t, "show", "--json", repo2)
	if code != 0 {
		t.Fatalf("show --json (profiles-only, no profile): exit = %d, want 0\n%s", code, stdout)
	}
	// Fresh documents: json.Unmarshal into a reused map merges keys, which
	// would carry the previous subcase's composition key over.
	var raw3 map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &raw3); err != nil {
		t.Fatalf("show --json: %v\n%s", err, stdout)
	}
	var data3 map[string]json.RawMessage
	if err := json.Unmarshal(raw3["data"], &data3); err != nil {
		t.Fatalf("data: %v", err)
	}
	if _, present := data3["composition"]; present {
		t.Fatalf("data.composition present on a profiles-only manifest without --profile (must stay absent): %v", data3["composition"])
	}
}
