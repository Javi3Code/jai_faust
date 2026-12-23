package cli

// Profiles CLI tests (faust-profiles T3, S5 + the CLI surface of S2/S6):
// the `--profile <name>` flag on the read commands that resolve the effective
// manifest (show, session, validate), the discovery surface `show` lists, and
// the exit-code mapping. The flag selects the named profile(s); `--profile a,b`
// (or repeated) combines in order, LAST WINS (combinatoria). No `--profile` =
// the base manifest, byte-identical to current behavior. The base is ALWAYS the
// bottom layer (overlay): the selected profile overrides it and members it does
// not declare fall through to the base.
//
// Exit codes: profile resolution failures (profile_not_found, composition_cycle,
// composition_depth, decode errors) map to exit 2 (fail-closed), reusing the
// existing config_invalid class — no new exit code. `--json` stdout stays
// exactly one faust/v1 JSON document; JSON is additive-only.
//
// Every test keeps its state in t.TempDir() through hermeticCLI /
// envelopeFixtureRepo, so the machine config and the grants file never touch
// the real home directory.

import (
	"encoding/json"
	"strings"
	"testing"
)

// profilesCLIManifest declares three profiles over a valid base: a "base"
// profile carrying commands + boundaries, a "dev" profile inheriting base with
// tooling.agents, and a "prod" profile inheriting base with services.
const profilesCLIManifest = `version: 1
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

// profilesNoProfilesManifest is the same base WITHOUT the profiles section:
// the byte-identical preservation fixture (no --profile, no discovery key).
const profilesNoProfilesManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// profilesCycleManifest declares an inheritance cycle (a -> b -> a): decode is
// clean (cycles are a resolver property, not a decode one), but ResolveProfiles
// fails closed with composition_cycle (exit 2).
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

// jsonDoc parses stdout as exactly one JSON document and returns it, failing
// the test if stdout is not a single faust/v1 envelope (invariant 1).
func jsonDoc(t *testing.T, label, stdout string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("%s: stdout is not exactly one JSON document: %v\n%s", label, err, stdout)
	}
	if doc["schema"] != "faust/v1" {
		t.Fatalf("%s: schema = %v, want faust/v1", label, doc["schema"])
	}
	return doc
}

// dataOf returns the data member of an envelope as a map.
func dataOf(t *testing.T, label string, doc map[string]any) map[string]any {
	t.Helper()
	d, ok := doc["data"].(map[string]any)
	if !ok {
		t.Fatalf("%s: data is not an object: %v", label, doc["data"])
	}
	return d
}

// ---- show: --profile selects the effective manifest ----------------------

func TestShowProfileSelectsEffectiveManifest(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "show", "--profile", "dev", "--json", repo)
	if code != 0 {
		t.Fatalf("show --profile dev --json exit = %d, want 0\n%s", code, stdout)
	}
	doc := jsonDoc(t, "show --profile dev", stdout)
	if doc["ok"] != true {
		t.Fatalf("show --profile dev: ok = %v, want true", doc["ok"])
	}
	d := dataOf(t, "show --profile dev", doc)
	// The active profile's name is the effective manifest name.
	if d["name"] != "dev" {
		t.Fatalf("data.name = %v, want dev (the active profile's name)", d["name"])
	}
	// The base is the bottom layer: commands declared by the inherited "base"
	// profile fall through to the effective manifest.
	cmds, ok := d["commands"].(map[string]any)
	if !ok || cmds["build"] == nil {
		t.Fatalf("data.commands.build missing (base fall-through): %v", d["commands"])
	}
	// The profile's own members override: dev declares tooling.agents.
	tooling, ok := d["tooling"].(map[string]any)
	if !ok {
		t.Fatalf("data.tooling missing: %v", d["tooling"])
	}
	agents, ok := tooling["agents"].([]any)
	if !ok || len(agents) != 1 {
		t.Fatalf("data.tooling.agents = %v, want one entry (reviewer)", tooling["agents"])
	}
	if a, _ := agents[0].(map[string]any); a["name"] != "reviewer" {
		t.Fatalf("data.tooling.agents[0].name = %v, want reviewer", a["name"])
	}
}

func TestShowProfileCombinatoriaLastWins(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	// --profile dev,prod composes dev then prod: prod (last) wins the name and
	// any member both declare; members only one declares survive.
	code, stdout := runCLI(t, "show", "--profile", "dev,prod", "--json", repo)
	if code != 0 {
		t.Fatalf("show --profile dev,prod --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "show --profile dev,prod", jsonDoc(t, "combinatoria", stdout))
	if d["name"] != "prod" {
		t.Fatalf("data.name = %v, want prod (the last selected profile wins)", d["name"])
	}
	// dev's tooling.agents survives (prod does not declare tooling).
	tooling, _ := d["tooling"].(map[string]any)
	agents, _ := tooling["agents"].([]any)
	if len(agents) != 1 {
		t.Fatalf("data.tooling.agents = %v, want dev's reviewer to survive", tooling["agents"])
	}
	// prod's services survive.
	svcs, _ := d["services"].([]any)
	if len(svcs) != 1 {
		t.Fatalf("data.services = %v, want prod's api service", d["services"])
	}

	// The repeated form is equivalent to the comma form.
	code2, stdout2 := runCLI(t, "show", "--profile", "dev", "--profile", "prod", "--json", repo)
	if code2 != 0 {
		t.Fatalf("repeated --profile exit = %d, want 0\n%s", code2, stdout2)
	}
	d2 := dataOf(t, "repeated --profile", jsonDoc(t, "repeated", stdout2))
	if d2["name"] != "prod" {
		t.Fatalf("repeated --profile data.name = %v, want prod", d2["name"])
	}
}

func TestShowNoProfileIsBaseManifest(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	// No --profile = the base manifest: the effective name is the base's, not
	// any profile's.
	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "show no profile", jsonDoc(t, "show no profile", stdout))
	if d["name"] != "demo" {
		t.Fatalf("data.name = %v, want demo (the base manifest, no profile selected)", d["name"])
	}
}

func TestShowProfileUnknownIsExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "show", "--profile", "nope", "--json", repo)
	if code != 2 {
		t.Fatalf("show --profile nope --json exit = %d, want 2 (profile_not_found, fail-closed)\n%s", code, stdout)
	}
	doc := jsonDoc(t, "show --profile nope", stdout)
	if doc["ok"] != false {
		t.Fatalf("show --profile nope: ok = %v, want false", doc["ok"])
	}
	errObj, ok := doc["error"].(map[string]any)
	if !ok {
		t.Fatalf("show --profile nope: error missing: %v", doc["error"])
	}
	// profile_not_found is a resolver-level code mapped at the CLI to exit 2;
	// it rides in the violations of the config_invalid envelope.
	violations, _ := errObj["violations"].([]any)
	found := false
	for _, v := range violations {
		if vm, ok := v.(map[string]any); ok && vm["code"] == "profile_not_found" {
			found = true
		}
	}
	if !found {
		t.Fatalf("show --profile nope: violations lack profile_not_found: %v", errObj["violations"])
	}
}

func TestShowProfileCycleIsExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCycleManifest)

	code, stdout := runCLI(t, "show", "--profile", "a", "--json", repo)
	if code != 2 {
		t.Fatalf("show --profile a (cycle) exit = %d, want 2 (composition_cycle)\n%s", code, stdout)
	}
	doc := jsonDoc(t, "show cycle", stdout)
	errObj, _ := doc["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	found := false
	for _, v := range violations {
		if vm, ok := v.(map[string]any); ok && vm["code"] == "composition_cycle" {
			found = true
		}
	}
	if !found {
		t.Fatalf("show cycle: violations lack composition_cycle: %v", errObj["violations"])
	}
}

// ---- show: discovery lists the available profiles + inheritance ----------

func TestShowDiscoveryListsProfiles(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "show discovery", jsonDoc(t, "show discovery", stdout))
	profiles, ok := d["profiles"].([]any)
	if !ok {
		t.Fatalf("data.profiles missing (discovery): %v", d["profiles"])
	}
	if len(profiles) != 3 {
		t.Fatalf("data.profiles len = %d, want 3", len(profiles))
	}
	// Each entry carries name + inherits (inherits always present, [] standalone).
	want := []struct {
		name     string
		inherits []string
	}{
		{"base", []string{}},
		{"dev", []string{"base"}},
		{"prod", []string{"base"}},
	}
	for i, w := range want {
		p, ok := profiles[i].(map[string]any)
		if !ok {
			t.Fatalf("data.profiles[%d] not an object: %v", i, profiles[i])
		}
		if p["name"] != w.name {
			t.Fatalf("data.profiles[%d].name = %v, want %s", i, p["name"], w.name)
		}
		inh, ok := p["inherits"].([]any)
		if !ok {
			t.Fatalf("data.profiles[%d].inherits not an array: %v", i, p["inherits"])
		}
		if len(inh) != len(w.inherits) {
			t.Fatalf("data.profiles[%d].inherits = %v, want %v", i, inh, w.inherits)
		}
		for j, e := range w.inherits {
			if inh[j] != e {
				t.Fatalf("data.profiles[%d].inherits[%d] = %v, want %s", i, j, inh[j], e)
			}
		}
	}
}

func TestShowDiscoveryAbsentWhenNoProfiles(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesNoProfilesManifest)

	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "show no profiles", jsonDoc(t, "show no profiles", stdout))
	if _, present := d["profiles"]; present {
		t.Fatalf("data.profiles present on a manifest without profiles (must be omitted, additive-only): %v", d["profiles"])
	}
}

func TestShowProfilesTextListsInheritance(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("show (text) exit = %d, want 0\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "profiles:") {
		t.Fatalf("show (text) lacks a profiles section:\n%s", stdout)
	}
	if !strings.Contains(stdout, "dev") || !strings.Contains(stdout, "prod") || !strings.Contains(stdout, "base") {
		t.Fatalf("show (text) does not list the profile names:\n%s", stdout)
	}
}

// ---- validate: --profile resolves the selection, fail-closed -------------

func TestValidateProfileResolves(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "validate", "--profile", "dev", "--json", repo)
	if code != 0 {
		t.Fatalf("validate --profile dev --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "validate --profile dev", jsonDoc(t, "validate --profile dev", stdout))
	// The success face reports the effective manifest (the active profile's name).
	if d["name"] != "dev" {
		t.Fatalf("validate --profile dev data.name = %v, want dev", d["name"])
	}
}

func TestValidateProfileUnknownIsExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "validate", "--profile", "nope", "--json", repo)
	if code != 2 {
		t.Fatalf("validate --profile nope --json exit = %d, want 2\n%s", code, stdout)
	}
}

func TestValidateProfileCycleIsExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCycleManifest)

	code, stdout := runCLI(t, "validate", "--profile", "a", "--json", repo)
	if code != 2 {
		t.Fatalf("validate --profile a (cycle) exit = %d, want 2\n%s", code, stdout)
	}
}

// ---- session: --profile honors the selection -----------------------------

func TestSessionProfileSelectsEffectiveManifest(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "session", "--profile", "dev", "--json", repo)
	if code != 0 {
		t.Fatalf("session --profile dev --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "session --profile dev", jsonDoc(t, "session --profile dev", stdout))
	// dev declares tooling.agents=[reviewer]; the session subagents reflect it.
	subs, ok := d["subagents"].([]any)
	if !ok {
		t.Fatalf("data.subagents missing: %v", d["subagents"])
	}
	found := false
	for _, s := range subs {
		if sm, ok := s.(map[string]any); ok && sm["name"] == "reviewer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("session --profile dev: subagents lack reviewer (profile not honored): %v", d["subagents"])
	}
}

func TestSessionProfileUnknownIsExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	code, stdout := runCLI(t, "session", "--profile", "nope", "--json", repo)
	if code != 2 {
		t.Fatalf("session --profile nope --json exit = %d, want 2\n%s", code, stdout)
	}
}

func TestSessionNoProfileIsBaseManifest(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	// No --profile: the session is composed from the base manifest. The base
	// declares no tooling.agents, so no subagents (the profile's reviewer is
	// absent).
	code, stdout := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("session --json exit = %d, want 0\n%s", code, stdout)
	}
	d := dataOf(t, "session no profile", jsonDoc(t, "session no profile", stdout))
	subs, _ := d["subagents"].([]any)
	for _, s := range subs {
		if sm, ok := s.(map[string]any); ok && sm["name"] == "reviewer" {
			t.Fatalf("session --json (no profile): reviewer present, want base manifest only: %v", d["subagents"])
		}
	}
}

// ---- flag ownership + usage ----------------------------------------------

func TestProfileFlagRejectedByOtherCommands(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	// --profile belongs to show/session/validate alone; every other command
	// keeps the plain unknown-flag refusal (exit 1, usage).
	for _, cmd := range []string{"ls", "plan", "guard", "scan"} {
		args := []string{cmd, "--profile", "dev"}
		if cmd == "scan" {
			args = append(args, "--root", repo, "--index", repo+"/index.json")
		} else {
			args = append(args, repo)
		}
		code, _ := runCLI(t, args...)
		if code != 1 {
			t.Fatalf("%s --profile exit = %d, want 1 (unknown flag, not owned)", cmd, code)
		}
	}
}

func TestProfileFlagNeedsArgument(t *testing.T) {
	hermeticCLI(t)

	// --profile is a value flag: with no following token it is a usage error
	// (exit 1), the same refusal every value flag gives when its argument is
	// missing.
	code, _ := runCLI(t, "show", "--profile")
	if code != 1 {
		t.Fatalf("show --profile (no value) exit = %d, want 1 (flag needs an argument)", code)
	}
}

// ---- JSON invariants ------------------------------------------------------

func TestProfileJSONIsExactlyOneDocument(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesCLIManifest)

	// Success and failure paths both emit exactly one faust/v1 document.
	for _, args := range [][]string{
		{"show", "--profile", "dev", "--json", repo},
		{"show", "--profile", "nope", "--json", repo},
		{"validate", "--profile", "dev", "--json", repo},
		{"session", "--profile", "dev", "--json", repo},
	} {
		_, stdout := runCLI(t, args...)
		jsonDoc(t, strings.Join(args, " "), stdout)
	}
}

func TestShowProfileNoProfilesManifestIsBase(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, profilesNoProfilesManifest)

	// A manifest without profiles: --profile fails closed (profile_not_found),
	// and the no-flag render is byte-identical (no discovery key).
	code, stdout := runCLI(t, "show", "--profile", "dev", "--json", repo)
	if code != 2 {
		t.Fatalf("show --profile dev (no profiles declared) exit = %d, want 2\n%s", code, stdout)
	}
}
