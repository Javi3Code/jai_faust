package cli

// faust-review-consolidation T1/T2 CLI face tests: the composition provenance
// + fingerprint on the session and show faces (T1/S2), the composed-result
// re-emission as Faust YAML (T1/S2), and the §14 state tagging on the
// plan/session/show capability faces (T2/S3). Every change is additive: a
// manifest without composition renders byte-identically, and the existing
// golden JSON tests keep passing (the new keys appear only where declared).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// rcAgentsManifest declares two agents (agents/helper, agents/helper2): the
// plan/session faces resolve them as capabilities. helper is granted in the
// state-tagging tests, helper2 is not.
const rcAgentsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: helper
      why: "the granted one"
    - name: helper2
      why: "the ungranted one"
`

// rcCompNearest is the nearest manifest: it declares composition.refs and its
// own boundaries; everything else it inherits from the refs.
const rcCompNearest = `version: 1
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

// rcCompBaseRef is the referenced manifest: it declares commands and tools.
const rcCompBaseRef = `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
commands:
  build: go build ./...
tools:
  allowed:
    - name: rg
      why: "fast search"
      cost: cheap
`

// seedCLIGrant writes a grant for the capability capID declared in the
// manifest at repoRoot, into the grants file at grantsPath (the hermeticCLI
// FAUST_GRANTS target), through the grant store so the file is written with
// the real fingerprint and mode.
func seedCLIGrant(t *testing.T, grantsPath, repoRoot, capID string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		t.Fatalf("manifest invalid: %v", issues)
	}
	caps := suite.Resolve(m, repoRoot)
	var target *suite.Capability
	for i := range caps {
		if caps[i].ID == capID {
			target = &caps[i]
			break
		}
	}
	if target == nil {
		t.Fatalf("capability %s not declared in %s", capID, repoRoot)
	}
	store := grant.NewStore(grantsPath)
	if !store.Add(target.Fingerprint, repoRoot, target.Type, target.Name, target.Doc, m.Short, "", "tester") {
		t.Fatalf("grant add failed for %s", capID)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("grant save: %v", err)
	}
}

// ---- T2/S3: the plan face tags each capability with its §14 state ----------

func TestPlanCapabilityStateTagging(t *testing.T) {
	grantsPath := hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcAgentsManifest)
	seedCLIGrant(t, grantsPath, repo, "agents/helper")

	code, stdout := runCLI(t, "plan", "--json", repo)
	if code != 0 {
		t.Fatalf("plan --json: exit = %d, want 0\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			Capabilities []map[string]any `json:"capabilities"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	byID := map[string]map[string]any{}
	for _, c := range doc.Data.Capabilities {
		byID[c["id"].(string)] = c
	}
	helper, ok := byID["agents/helper"]
	if !ok {
		t.Fatalf("agents/helper missing from data.capabilities: %v", byID)
	}
	// The existing grant status field is untouched; the new state field tags
	// the §14 lifecycle state alongside it.
	if helper["status"] != "granted" {
		t.Fatalf("agents/helper status = %v, want granted", helper["status"])
	}
	if helper["state"] != "authorized" {
		t.Fatalf("agents/helper state = %v, want authorized (granted)", helper["state"])
	}
	helper2, ok := byID["agents/helper2"]
	if !ok {
		t.Fatalf("agents/helper2 missing from data.capabilities: %v", byID)
	}
	if helper2["status"] != "not_granted" {
		t.Fatalf("agents/helper2 status = %v, want not_granted", helper2["status"])
	}
	if helper2["state"] != "resolved" {
		t.Fatalf("agents/helper2 state = %v, want resolved (not_granted)", helper2["state"])
	}
	// The plan's session object carries the same capabilities array, so its
	// rows are tagged too.
}

// ---- T1/S2: the session command carries the composition provenance ---------

func TestSessionCommandCarriesComposition(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)

	code, stdout := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("session --json: exit = %d, want 0\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			Composition *struct {
				Fingerprint string `json:"fingerprint"`
				Sources     []struct {
					Role    string   `json:"role"`
					Ref     string   `json:"ref"`
					Path    string   `json:"path"`
					Members []string `json:"members"`
				} `json:"sources"`
			} `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	comp := doc.Data.Composition
	if comp == nil {
		t.Fatalf("data.composition missing: %s", stdout)
	}
	if len(comp.Fingerprint) != len("sha256:")+64 || comp.Fingerprint[:7] != "sha256:" {
		t.Fatalf("fingerprint = %q, want sha256:<64 hex>", comp.Fingerprint)
	}
	// Two sources: the ref, then the referring manifest.
	if len(comp.Sources) != 2 {
		t.Fatalf("sources = %+v, want 2", comp.Sources)
	}
	if comp.Sources[0].Role != "ref" || comp.Sources[0].Ref != "base/jai_faust.yml" {
		t.Fatalf("source[0] = %+v, want role=ref ref=base/jai_faust.yml", comp.Sources[0])
	}
	if comp.Sources[1].Role != "self" {
		t.Fatalf("source[1] = %+v, want role=self", comp.Sources[1])
	}
}

// ---- T1/S2: the show face carries the composition provenance ---------------

func TestShowCarriesComposition(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)

	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json: exit = %d, want 0\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			Composition *struct {
				Fingerprint string `json:"fingerprint"`
				Sources     []struct {
					Role    string   `json:"role"`
					Ref     string   `json:"ref"`
					Members []string `json:"members"`
				} `json:"sources"`
			} `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	comp := doc.Data.Composition
	if comp == nil {
		t.Fatalf("data.composition missing: %s", stdout)
	}
	if len(comp.Fingerprint) != len("sha256:")+64 || comp.Fingerprint[:7] != "sha256:" {
		t.Fatalf("fingerprint = %q, want sha256:<64 hex>", comp.Fingerprint)
	}
	if len(comp.Sources) != 2 {
		t.Fatalf("sources = %+v, want 2", comp.Sources)
	}
	// The show and session faces agree on the fingerprint (the same composed
	// document): both faces compute from the same resolver.
	code, sessOut := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("session --json: exit = %d\n%s", code, sessOut)
	}
	var sessDoc struct {
		Data struct {
			Composition *struct {
				Fingerprint string `json:"fingerprint"`
			} `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(sessOut), &sessDoc); err != nil {
		t.Fatal(err)
	}
	if sessDoc.Data.Composition == nil || sessDoc.Data.Composition.Fingerprint != comp.Fingerprint {
		t.Fatalf("show/session fingerprints disagree: show=%q session=%+v", comp.Fingerprint, sessDoc.Data.Composition)
	}
}

// ---- T1/S2: the composed result re-emits as Faust YAML ---------------------

// TestShowComposedYAMLRoundTrip: `show --composed-yaml` emits the composed
// effective manifest as Faust YAML, and the emitted document re-parses to the
// same composed document — its fingerprint equals the composition face's
// fingerprint, and it carries the composed config (the nearest's name, the
// ref's commands).
func TestShowComposedYAMLRoundTrip(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)

	// The composition face's fingerprint (the composed document's identity).
	code, jsonOut := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json: exit = %d\n%s", code, jsonOut)
	}
	var doc struct {
		Data struct {
			Composition *struct {
				Fingerprint string `json:"fingerprint"`
			} `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Data.Composition == nil {
		t.Fatalf("data.composition missing: %s", jsonOut)
	}
	wantFP := doc.Data.Composition.Fingerprint

	// The re-emitted composed document.
	code, yamlOut := runCLI(t, "show", "--composed-yaml", repo)
	if code != 0 {
		t.Fatalf("show --composed-yaml: exit = %d, want 0\n%s", code, yamlOut)
	}
	// The emitted YAML re-parses to the same composed document: its canonical
	// encoding hashes to the composition face's fingerprint.
	m, issues := manifest.Parse([]byte(yamlOut))
	if len(issues) > 0 {
		t.Fatalf("re-emitted YAML does not parse: %v\n%s", issues, yamlOut)
	}
	gotFP, err := manifest.ComposedFingerprint(m)
	if err != nil {
		t.Fatalf("ComposedFingerprint: %v", err)
	}
	if gotFP != wantFP {
		t.Fatalf("round-trip fingerprint drifted: re-emitted=%q face=%q", gotFP, wantFP)
	}
	// The emitted document carries the composed config: the nearest's name
	// (nearest wins) and the ref's commands (inherited).
	if m.Name != "composed-repo" {
		t.Fatalf("re-emitted name = %q, want composed-repo (nearest wins)", m.Name)
	}
	if _, ok := m.Commands["build"]; !ok {
		t.Fatalf("re-emitted commands = %v, want the ref's build (inherited)", m.Commands)
	}
	// The composed document does not carry the composition member.
	if m.Composition != nil {
		t.Fatalf("re-emitted Composition = %+v, want nil (consumed by the resolution)", m.Composition)
	}
	// Deterministic: a second run is byte-identical.
	_, yamlOut2 := runCLI(t, "show", "--composed-yaml", repo)
	if yamlOut != yamlOut2 {
		t.Fatalf("show --composed-yaml not byte-identical on repeat:\n%q\n%q", yamlOut, yamlOut2)
	}
}

// TestShowComposedYAMLTextOnly: --composed-yaml is text-only. With --json it
// is a usage error (exit 1) that emits no JSON document — the envelope would
// be the document — so the refusal goes to stderr, like --cost and --toolkit.
func TestShowComposedYAMLTextOnly(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)

	code, stdout := runCLI(t, "show", "--composed-yaml", "--json", repo)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (usage)\nstdout: %s", code, stdout)
	}
	if stdout != "" {
		t.Fatalf("stdout must be empty on the usage error, got %q", stdout)
	}
}

// TestShowComposedYAMLMutuallyExclusive: --composed-yaml renders the composed
// manifest alone, so it is mutually exclusive with the other show output modes.
func TestShowComposedYAMLMutuallyExclusive(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)
	for _, args := range [][]string{
		{"show", "--composed-yaml", "--agents-md", repo},
		{"show", "--composed-yaml", "--toolkit", repo},
	} {
		code, _ := runCLI(t, args...)
		if code != 1 {
			t.Fatalf("%v exit = %d, want 1 (mutual exclusion)", args, code)
		}
	}
}

// ---- T1/S2: additive-only — no composition key when none is declared -------

func TestShowNoCompositionHasNoCompositionKey(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, showNoCompManifest)
	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json: exit = %d\n%s", code, stdout)
	}
	if strings.Contains(stdout, "\"composition\"") {
		t.Fatalf("a manifest without composition must not carry a composition key: %s", stdout)
	}
}

// ---- T2/S3: the show task digest tags capabilities with their §14 state ----

func TestShowDigestCapabilityStates(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, taskTestManifest)
	code, stdout := runCLI(t, "show", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("show --task --json: exit = %d\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			Digest *struct {
				Capabilities     []string          `json:"capabilities"`
				CapabilityStates map[string]string `json:"capability_states"`
			} `json:"digest"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	digest := doc.Data.Digest
	if digest == nil {
		t.Fatalf("data.digest missing: %s", stdout)
	}
	if len(digest.Capabilities) == 0 {
		t.Fatalf("digest.capabilities empty, want the declared capabilities: %v", digest.Capabilities)
	}
	// Every capability in the digest carries a §14 state, and the state is
	// consistent with the grant status the digest already serves: a granted
	// capability is authorized, an ungranted one is resolved.
	if len(digest.CapabilityStates) != len(digest.Capabilities) {
		t.Fatalf("capability_states = %v, want one entry per capability %v", digest.CapabilityStates, digest.Capabilities)
	}
	for _, entry := range digest.Capabilities {
		parts := strings.SplitN(entry, " ", 2)
		if len(parts) != 2 {
			t.Fatalf("digest capability entry %q is not 'id status'", entry)
		}
		id, status := parts[0], parts[1]
		state, ok := digest.CapabilityStates[id]
		if !ok {
			t.Fatalf("capability_states missing %q: %v", id, digest.CapabilityStates)
		}
		want := "resolved"
		if status == "granted" {
			want = "authorized"
		}
		if state != want {
			t.Fatalf("capability %s state = %q, want %q (status %s)", id, state, want, status)
		}
	}
}
