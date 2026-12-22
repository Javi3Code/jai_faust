package main

// Golden tests for the additive `agent_profile` manifest surface
// (U4 of odd/tasks/faust-next-units.md, S3 of
// odd/tasks/faust-backlog-sweep.md): an OPTIONAL top-level object,
// restrict-only by construction — the profile has NO allow members, it can
// only ADD restrictions on top of the manifest's own boundaries. A profile
// NEVER grants (invariants 6-7): no capability, no fingerprint, no lockfile
// entry, no grant interaction, no spawn, no activation. It is declarative
// knowledge the harness loads and composes; jai_faust renders it and nothing
// more — no new exit code, no new command, reads never execute.
//
// Contract under test (SPEC §3.2/§3.3 agent_profile subsection, §10.14):
//   - a manifest declaring the surface decodes and renders it in show --json,
//     show text, session --json and session text (declared members only,
//     never empty);
//   - a manifest without the surface renders byte-identically: the key is
//     absent from every face, never empty;
//   - strict decode: an unknown member is unknown_field, a wrong-typed member
//     is decode_error, an unknown deny_classes id is unknown_class — all
//     exit 2, and the rejected manifest stays byte-identical;
//   - session carries it from the nearest manifest only (the R1-003 rule
//     like budgets/hooks/harness/acp/memory: no --parent composition);
//   - restrict-only pin: a profile cannot remove or widen an existing
//     boundary — the composed view (boundaries, session rules, guard
//     verdicts, capabilities) is identical with and without the profile, and
//     the face carries no allow-like member;
//   - validate --json stays green on an agent_profile-bearing manifest;
//   - the served JSON Schema describes the surface as a closed object with
//     the four optional members;
//   - idempotency: show/session are byte-identical on rerun; reads write
//     nothing.

import (
	"encoding/json"
	"strings"
	"testing"
)

// agentProfileManifest declares the full surface on top of boundaries, the
// shape the restrict-only pin compares against.
const agentProfileManifest = `version: 1
name: profile-demo
short: profile
purpose: A fixture repository for the restrict-only agent profile.
path: "."
boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "kubectl apply"
agent_profile:
  deny_paths:
    - "ops/prod/**"
  deny_commands:
    - "terraform apply"
  deny_classes:
    - git_hooks
    - agent_config
  why: extra restrictions this repo's agents must respect on top of boundaries
`

// agentProfileBoundariesOnlyManifest is the same repo WITHOUT the profile:
// the composed view must be identical to the profile-bearing one (the
// profile only adds; it never removes, widens or alters boundaries).
const agentProfileBoundariesOnlyManifest = `version: 1
name: profile-demo
short: profile
purpose: A fixture repository for the restrict-only agent profile.
path: "."
boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "kubectl apply"
`

// agentProfileWantSection is the show text section of the full surface.
const agentProfileWantSection = `agent_profile:
  deny_paths: ops/prod/**
  deny_commands: terraform apply
  deny_classes: git_hooks, agent_config
  why: extra restrictions this repo's agents must respect on top of boundaries`

// TestAgentProfileShowJSONCarriesDeclaredProfile: a manifest declaring the
// surface decodes and renders it in show --json (data.agent_profile with the
// declared members) and in the show text (the section); session --json
// carries the same surface and the session text renders the same line. Pure
// read: the repository stays byte-identical.
func TestAgentProfileShowJSONCarriesDeclaredProfile(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, agentProfileManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	jsonToolPretty(t, "show --json (agent_profile manifest)", r.stdout)
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	profile, ok := data["agent_profile"].(map[string]any)
	if !ok {
		t.Fatalf("data.agent_profile missing from show --json: %v", data)
	}
	denyPaths, _ := profile["deny_paths"].([]any)
	if len(denyPaths) != 1 || denyPaths[0] != "ops/prod/**" {
		t.Fatalf("data.agent_profile.deny_paths = %v, want [ops/prod/**]", profile["deny_paths"])
	}
	denyCommands, _ := profile["deny_commands"].([]any)
	if len(denyCommands) != 1 || denyCommands[0] != "terraform apply" {
		t.Fatalf("data.agent_profile.deny_commands = %v, want [terraform apply]", profile["deny_commands"])
	}
	denyClasses, _ := profile["deny_classes"].([]any)
	if len(denyClasses) != 2 || denyClasses[0] != "git_hooks" || denyClasses[1] != "agent_config" {
		t.Fatalf("data.agent_profile.deny_classes = %v, want [git_hooks agent_config]", profile["deny_classes"])
	}
	if profile["why"] != "extra restrictions this repo's agents must respect on top of boundaries" {
		t.Fatalf("data.agent_profile.why = %v", profile["why"])
	}
	if len(profile) != 4 {
		t.Fatalf("data.agent_profile carries %d members, want exactly the four declared: %v", len(profile), profile)
	}

	text := runFaust(t, bin, repo, "show")
	if text.exit != 0 {
		t.Fatalf("show text exit = %d, want 0 (stdout: %q stderr: %q)", text.exit, text.stdout, text.stderr)
	}
	if !strings.Contains(text.stdout, agentProfileWantSection) {
		t.Fatalf("show text missing the agent_profile section:\nwant:\n%s\ngot:\n%s", agentProfileWantSection, text.stdout)
	}

	s := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if s.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", s.exit, s.stdout, s.stderr)
	}
	jsonToolPretty(t, "session --json (agent_profile manifest)", s.stdout)
	sdata, _ := oneEnvelope(t, s)["data"].(map[string]any)
	sprofile, ok := sdata["agent_profile"].(map[string]any)
	if !ok {
		t.Fatalf("data.agent_profile missing from session --json: %v", sdata)
	}
	if len(sprofile) != 4 {
		t.Fatalf("session data.agent_profile carries %d members, want exactly the four declared: %v", len(sprofile), sprofile)
	}

	stext := runFaust(t, bin, t.TempDir(), "session", repo)
	if stext.exit != 0 {
		t.Fatalf("session text exit = %d, want 0 (stdout: %q stderr: %q)", stext.exit, stext.stdout, stext.stderr)
	}
	if !strings.Contains(stext.stdout, "agent_profile: deny_paths=ops/prod/** deny_commands=terraform apply deny_classes=git_hooks,agent_config why=extra restrictions this repo's agents must respect on top of boundaries") {
		t.Fatalf("session text missing the agent_profile line:\n%s", stext.stdout)
	}

	assertSnapshotUnchanged(t, repo, before)
}

// TestAgentProfilePartialMemberRidesAlone: a declared surface with one
// member carries that member only — the absent members stay omitted (never
// empty), the additive-field convention.
func TestAgentProfilePartialMemberRidesAlone(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: profile-partial
short: profile-partial
purpose: A fixture repository declaring a single agent_profile member.
path: "."
agent_profile:
  deny_paths:
    - "ops/prod/**"
`
	repo := fixtureRepo(t, manifest)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	profile, ok := data["agent_profile"].(map[string]any)
	if !ok {
		t.Fatalf("data.agent_profile missing: %v", data)
	}
	if len(profile) != 1 {
		t.Fatalf("data.agent_profile carries %v, want only the declared deny_paths member", profile)
	}
	for _, absent := range []string{"deny_commands", "deny_classes", "why"} {
		if _, present := profile[absent]; present {
			t.Fatalf("an undeclared member must be omitted, not empty: %s present in %v", absent, profile)
		}
	}
}

// TestAgentProfileEmptyDeclaresNothing: an empty agent_profile mapping
// declares no member — the faces omit the key entirely (never empty), and
// validate stays green.
func TestAgentProfileEmptyDeclaresNothing(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: profile-empty
short: profile-empty
purpose: A fixture repository with an empty agent_profile.
path: "."
agent_profile: {}
`
	repo := fixtureRepo(t, manifest)

	v := runFaust(t, bin, repo, "validate", "--json")
	if v.exit != 0 {
		t.Fatalf("validate --json exit = %d, want 0 (stdout: %q stderr: %q)", v.exit, v.stdout, v.stderr)
	}

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	if _, present := data["agent_profile"]; present {
		t.Fatalf("an empty agent_profile must omit the key, never carry an empty object: %v", data["agent_profile"])
	}
}

// TestAgentProfileAbsentRendersByteIdentical: a manifest without the surface
// renders byte-identically per the additive-field convention — the key is
// absent from every face (show --json, show text, session --json, session
// text), never empty, and validate stays green.
func TestAgentProfileAbsentRendersByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if strings.Contains(r.stdout, "agent_profile") {
		t.Fatalf("a manifest without agent_profile must not carry the key:\n%s", r.stdout)
	}

	text := runFaust(t, bin, repo, "show")
	if text.exit != 0 {
		t.Fatalf("show text exit = %d, want 0 (stdout: %q stderr: %q)", text.exit, text.stdout, text.stderr)
	}
	if strings.Contains(text.stdout, "agent_profile") {
		t.Fatalf("show text must render no agent_profile section:\n%s", text.stdout)
	}

	s := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if s.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", s.exit, s.stdout, s.stderr)
	}
	if strings.Contains(s.stdout, "agent_profile") {
		t.Fatalf("session --json must not carry the key:\n%s", s.stdout)
	}

	stext := runFaust(t, bin, t.TempDir(), "session", repo)
	if stext.exit != 0 {
		t.Fatalf("session text exit = %d, want 0 (stdout: %q stderr: %q)", stext.exit, stext.stdout, stext.stderr)
	}
	if strings.Contains(stext.stdout, "agent_profile") {
		t.Fatalf("session text must render no agent_profile line:\n%s", stext.stdout)
	}
}

// TestAgentProfileUnknownMemberExit2: strict decode — an unknown member
// under agent_profile is unknown_field naming the member, exit 2, and the
// rejected manifest stays byte-identical.
func TestAgentProfileUnknownMemberExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(agentProfileManifest,
		"  why: extra restrictions this repo's agents must respect on top of boundaries\n",
		"  why: extra restrictions this repo's agents must respect on top of boundaries\n  allow_paths:\n    - \"secrets/**\"\n", 1)
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	codes := v5ViolationCodes(t, r)
	if !v5HasCode(codes, "unknown_field") {
		t.Fatalf("violation codes = %v, want unknown_field", codes)
	}
	if !strings.Contains(r.stdout, "allow_paths") {
		t.Fatalf("the violation must name the unknown member allow_paths: %s", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestAgentProfileWrongTypeExit2: strict decode — a non-mapping
// agent_profile, a non-list deny_paths/deny_commands/deny_classes, a
// non-string list entry and a non-string why are decode_error, exit 2, and
// the rejected manifest stays byte-identical.
func TestAgentProfileWrongTypeExit2(t *testing.T) {
	bin := faustBin(t)
	cases := []struct {
		name     string
		manifest string
	}{
		{"agent_profile is a string", strings.Replace(agentProfileManifest,
			"agent_profile:\n  deny_paths:\n", "agent_profile: strict\nboundaries_extra:\n  deny_paths:\n", 1)},
		{"deny_paths is a string", strings.Replace(agentProfileManifest,
			"  deny_paths:\n    - \"ops/prod/**\"\n", "  deny_paths: \"ops/prod/**\"\n", 1)},
		{"deny_paths entry is a number", strings.Replace(agentProfileManifest,
			"    - \"ops/prod/**\"\n", "    - 42\n", 1)},
		{"deny_commands is a string", strings.Replace(agentProfileManifest,
			"  deny_commands:\n    - \"terraform apply\"\n", "  deny_commands: \"terraform apply\"\n", 1)},
		{"deny_classes is a string", strings.Replace(agentProfileManifest,
			"  deny_classes:\n    - git_hooks\n", "  deny_classes: git_hooks\n", 1)},
		{"why is a number", strings.Replace(agentProfileManifest,
			"  why: extra restrictions this repo's agents must respect on top of boundaries\n", "  why: 42\n", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := fixtureRepo(t, tc.manifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, "validate", "--json")
			if r.exit != 2 {
				t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			codes := v5ViolationCodes(t, r)
			if !v5HasCode(codes, "decode_error") {
				t.Fatalf("violation codes = %v, want decode_error", codes)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

// TestAgentProfileUnknownClassExit2: an unknown deny_classes id reuses the
// existing class validation — unknown_class, exit 2, fail-closed: the
// profile can use a class, never invent one.
func TestAgentProfileUnknownClassExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(agentProfileManifest,
		"    - git_hooks\n", "    - not_a_class\n", 1)
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	codes := v5ViolationCodes(t, r)
	if !v5HasCode(codes, "unknown_class") {
		t.Fatalf("violation codes = %v, want unknown_class", codes)
	}
	if !strings.Contains(r.stdout, "not_a_class") {
		t.Fatalf("the violation must name the unknown class: %s", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestAgentProfileValidateJSONGreen: validate --json stays green on an
// agent_profile-bearing manifest — the surface is declarative knowledge,
// never a violation source.
func TestAgentProfileValidateJSONGreen(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, agentProfileManifest)

	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 0 {
		t.Fatalf("validate --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	if env["ok"] != true || env["error"] != nil {
		t.Fatalf("envelope must be ok with no error: %v", env)
	}

	text := runFaust(t, bin, repo, "validate")
	if text.exit != 0 || text.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("validate text = %d %q, want 0 %q", text.exit, text.stdout, "jai_faust.yml: OK\n")
	}
}

// TestAgentProfileSessionNearestManifestOnly: session carries the surface
// from the NEAREST manifest only — the R1-003 rule like budgets/hooks/
// harness/acp/memory: it does not compose across --parent. A parent that
// declares the surface does not inject it into a child that does not; a
// child that declares it carries it regardless of the parent.
func TestAgentProfileSessionNearestManifestOnly(t *testing.T) {
	bin := faustBin(t)
	parent := fixtureRepo(t, agentProfileManifest)
	child := fixtureRepo(t, agentProfileBoundariesOnlyManifest)

	// Parent declares the surface, child does not: the child's session must
	// NOT carry the key (no --parent composition).
	s := runFaust(t, bin, t.TempDir(), "session", "--json", "--parent", parent, child)
	if s.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", s.exit, s.stdout, s.stderr)
	}
	sdata, _ := oneEnvelope(t, s)["data"].(map[string]any)
	if _, present := sdata["agent_profile"]; present {
		t.Fatalf("agent_profile must not compose across --parent: %v", sdata["agent_profile"])
	}

	// Child declares the surface, parent does not: the child's session
	// carries it (nearest manifest wins by declaration).
	profileChild := fixtureRepo(t, agentProfileManifest)
	plainParent := fixtureRepo(t, agentProfileBoundariesOnlyManifest)
	s2 := runFaust(t, bin, t.TempDir(), "session", "--json", "--parent", plainParent, profileChild)
	if s2.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", s2.exit, s2.stdout, s2.stderr)
	}
	s2data, _ := oneEnvelope(t, s2)["data"].(map[string]any)
	profile, ok := s2data["agent_profile"].(map[string]any)
	if !ok {
		t.Fatalf("data.agent_profile missing from the declaring child's session: %v", s2data)
	}
	if len(profile) != 4 {
		t.Fatalf("session data.agent_profile carries %d members, want exactly the four declared: %v", len(profile), profile)
	}
}

// TestAgentProfileRestrictOnlyPin: the profile is restrict-only by
// construction — it can only ADD restrictions, it never removes, widens or
// alters an existing boundary, and it never grants. The composed view is
// identical with and without the profile:
//   - show --json data.boundaries is identical;
//   - session --json data.rules and data.capabilities are identical (a
//     profile never grants: no capability appears, no grant interaction);
//   - guard --stage pre-tool verdicts are identical for a boundary-denied
//     command, a benign command AND a command the profile alone would
//     restrict (the profile never changes matching — it is declarative
//     knowledge the harness composes);
//   - the face carries no allow-like member.
func TestAgentProfileRestrictOnlyPin(t *testing.T) {
	bin := faustBin(t)
	withProfile := fixtureRepo(t, agentProfileManifest)
	withoutProfile := fixtureRepo(t, agentProfileBoundariesOnlyManifest)
	env := runtimeEnv(t)

	// show --json: the boundaries section is identical with and without the
	// profile — the profile neither removes nor widens a boundary.
	a := runFaust(t, bin, withProfile, "show", "--json")
	b := runFaust(t, bin, withoutProfile, "show", "--json")
	if a.exit != 0 || b.exit != 0 {
		t.Fatalf("show exits = %d/%d, want 0/0", a.exit, b.exit)
	}
	aData, _ := oneEnvelope(t, a)["data"].(map[string]any)
	bData, _ := oneEnvelope(t, b)["data"].(map[string]any)
	aBoundaries, _ := aData["boundaries"].(map[string]any)
	bBoundaries, _ := bData["boundaries"].(map[string]any)
	if !jsonEqual(aBoundaries, bBoundaries) {
		t.Fatalf("boundaries must be identical with and without the profile:\nwith:    %v\nwithout: %v", aBoundaries, bBoundaries)
	}

	// The face carries no allow-like member: restrict-only by construction.
	profile, ok := aData["agent_profile"].(map[string]any)
	if !ok {
		t.Fatalf("data.agent_profile missing: %v", aData)
	}
	for key := range profile {
		switch key {
		case "deny_paths", "deny_commands", "deny_classes", "why":
		default:
			t.Fatalf("agent_profile must be restrict-only: unexpected member %q in %v", key, profile)
		}
	}

	// session --json: rules and capabilities are identical with and without
	// the profile — a profile never grants and never changes the resolved
	// rules.
	sa := runFaust(t, bin, t.TempDir(), "session", "--json", withProfile)
	sb := runFaust(t, bin, t.TempDir(), "session", "--json", withoutProfile)
	if sa.exit != 0 || sb.exit != 0 {
		t.Fatalf("session exits = %d/%d, want 0/0", sa.exit, sb.exit)
	}
	saData, _ := oneEnvelope(t, sa)["data"].(map[string]any)
	sbData, _ := oneEnvelope(t, sb)["data"].(map[string]any)
	// Compare the resolved rule lists only: source.path names each fixture
	// repo's own manifest and necessarily differs between the two repos.
	if !jsonEqual(rulesLists(saData["rules"]), rulesLists(sbData["rules"])) {
		t.Fatalf("session rules must be identical with and without the profile:\nwith:    %v\nwithout: %v", saData["rules"], sbData["rules"])
	}
	if !jsonEqual(saData["capabilities"], sbData["capabilities"]) {
		t.Fatalf("a profile never grants: capabilities must be identical:\nwith:    %v\nwithout: %v", saData["capabilities"], sbData["capabilities"])
	}

	// guard --stage pre-tool: verdicts are identical with and without the
	// profile — the profile never changes matching (it is declarative
	// knowledge; the harness composes it). The third case is the load-bearing
	// one: a command the profile ALONE would restrict still gets the same
	// verdict, because jai_faust does not enforce the profile.
	for _, cmdline := range []string{
		"cat secrets/token.txt",   // denied by boundaries in both
		"ls -la",                  // benign in both
		"cat ops/prod/deploy.yml", // restricted by the profile alone
	} {
		ga := runPreTool(t, bin, withProfile, env, cmdline, "--json")
		gb := runPreTool(t, bin, withoutProfile, env, cmdline, "--json")
		if ga.exit != gb.exit || ga.stdout != gb.stdout {
			t.Fatalf("guard verdict for %q must be identical with and without the profile:\nwith:    %d %s\nwithout: %d %s",
				cmdline, ga.exit, ga.stdout, gb.exit, gb.stdout)
		}
	}
}

// jsonEqual compares two decoded JSON values for deep equality via their
// re-serialized bytes.
func jsonEqual(a, b any) bool {
	ab, err1 := json.Marshal(a)
	bb, err2 := json.Marshal(b)
	if err1 != nil || err2 != nil {
		return false
	}
	return string(ab) == string(bb)
}

// rulesLists extracts the resolved rule lists of a session rules section,
// dropping source (the provenance names each repo's own manifest and
// necessarily differs between fixture repos).
func rulesLists(rules any) map[string]any {
	rm, _ := rules.(map[string]any)
	out := map[string]any{}
	for _, key := range []string{"deny_paths", "deny_commands", "deny_classes", "protected_paths"} {
		out[key] = rm[key]
	}
	return out
}

// TestAgentProfileIdempotentRerun: show and session are byte-identical on
// rerun for an agent_profile-bearing manifest (invariant 5), and the reads
// write nothing.
func TestAgentProfileIdempotentRerun(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, agentProfileManifest)
	before := snapshot(t, repo)

	first := runFaust(t, bin, repo, "show", "--json")
	second := runFaust(t, bin, repo, "show", "--json")
	if first.exit != 0 || second.exit != 0 {
		t.Fatalf("show --json exits = %d/%d, want 0/0", first.exit, second.exit)
	}
	if first != second {
		t.Fatalf("show --json is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", first, second)
	}

	sfirst := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	ssecond := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if sfirst.exit != 0 || ssecond.exit != 0 {
		t.Fatalf("session --json exits = %d/%d, want 0/0", sfirst.exit, ssecond.exit)
	}
	if sfirst != ssecond {
		t.Fatalf("session --json is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", sfirst, ssecond)
	}

	assertSnapshotUnchanged(t, repo, before)
}

// TestAgentProfileSchemaDescribesSurface: the served JSON Schema describes
// the agent_profile surface exactly as the strict decoder implements it — a
// closed object (additionalProperties false) with the four optional members,
// the deny_classes enum derived from the code table.
func TestAgentProfileSchemaDescribesSurface(t *testing.T) {
	bin := faustBin(t)

	r := runFaust(t, bin, t.TempDir(), "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	manifestSchema, _ := data["manifest_schema"].(map[string]any)
	props, _ := manifestSchema["properties"].(map[string]any)
	profile, ok := props["agent_profile"].(map[string]any)
	if !ok {
		t.Fatalf("agent_profile missing from the manifest schema properties: %v", props)
	}
	if profile["additionalProperties"] != false {
		t.Fatal("agent_profile must be a closed object (strict decode)")
	}
	pProps, _ := profile["properties"].(map[string]any)
	for _, key := range []string{"deny_paths", "deny_commands", "deny_classes", "why"} {
		member, ok := pProps[key].(map[string]any)
		if !ok {
			t.Fatalf("agent_profile.%s missing from the schema", key)
		}
		if key == "why" {
			if member["type"] != "string" {
				t.Fatalf("agent_profile.why type = %v, want string", member["type"])
			}
			continue
		}
		if member["type"] != "array" {
			t.Fatalf("agent_profile.%s type = %v, want array", key, member["type"])
		}
	}
	if len(pProps) != 4 {
		t.Fatalf("agent_profile schema carries %d members, want exactly the four: %v", len(pProps), pProps)
	}
	denyClasses, _ := pProps["deny_classes"].(map[string]any)
	dcItems, _ := denyClasses["items"].(map[string]any)
	enum, _ := dcItems["enum"].([]any)
	wantClasses := []string{"git_hooks", "ci_workflows", "lifecycle_scripts", "shell_startup", "agent_config"}
	if len(enum) != len(wantClasses) {
		t.Fatalf("agent_profile.deny_classes enum = %v, want %v", enum, wantClasses)
	}
	for i, want := range wantClasses {
		if enum[i] != want {
			t.Fatalf("agent_profile.deny_classes enum[%d] = %v, want %v", i, enum[i], want)
		}
	}
}
