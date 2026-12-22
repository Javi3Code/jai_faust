package main

// Golden tests for the additive declarative `budgets` manifest group
// (odd/tasks/faust-next-units.md U7, C1/C2 decisions): an OPTIONAL top-level
// object with four optional integer members — max_tokens, max_commands,
// max_wall_seconds, max_writes_bytes. Absence of the group, or absence of a
// member, means UNLIMITED for that dimension. Declarative only: jai_faust
// never enforces, never spawns and never exits differently because of a
// budget ("faust states, harness loads"); enforcement is host-side or
// harness-side. No exit-code change, no new error code, no grant/capability
// interaction, no fingerprint change.
//
// Contract under test (SPEC §3.2/§3.3 budgets subsection):
//   - a manifest declaring the group decodes and renders it in show --json,
//     show text, session --json and session text;
//   - a manifest without the group renders as unlimited/absent per the
//     additive-field convention: the key is omitted from both JSON faces and
//     no text line is rendered;
//   - strict decode: an unknown member under budgets is unknown_field and a
//     non-integer member is decode_error, both exit 2, and the rejected
//     manifest stays byte-identical;
//   - validate --json stays green on a budgets-bearing manifest;
//   - the served JSON Schema describes the group as a closed object with the
//     four integer members;
//   - idempotency: show/session are byte-identical on rerun; reads write
//     nothing.

import (
	"strings"
	"testing"
)

// budgetsManifest declares all four members.
const budgetsManifest = `version: 1
name: budgets-demo
short: budgets
purpose: A fixture repository for the declarative budgets group.
path: "."
budgets:
  max_tokens: 100000
  max_commands: 50
  max_wall_seconds: 3600
  max_writes_bytes: 1048576
`

// budgetsPartialManifest declares one member: the absent members ride as
// unlimited (the key is omitted, the additive-field convention).
const budgetsPartialManifest = `version: 1
name: budgets-partial
short: budgets-partial
purpose: A fixture repository declaring a single budgets member.
path: "."
budgets:
  max_tokens: 5000
`

// budgetsWantLine is the compact text rendering of budgetsManifest: one line,
// the declared members in the fixed order, key=value pairs.
const budgetsWantLine = "budgets: max_tokens=100000 max_commands=50 max_wall_seconds=3600 max_writes_bytes=1048576"

// TestBudgetsShowJSONCarriesDeclaredGroup: a manifest declaring all four
// members decodes and renders them in show --json (data.budgets with the four
// integer members) and in the show text (the compact line); session --json
// carries the same group and the session text renders the same line. Pure
// read: the repository stays byte-identical.
func TestBudgetsShowJSONCarriesDeclaredGroup(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, budgetsManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	jsonToolPretty(t, "show --json (budgets manifest)", r.stdout)
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	budgets, ok := data["budgets"].(map[string]any)
	if !ok {
		t.Fatalf("data.budgets missing from show --json: %v", data)
	}
	for key, want := range map[string]float64{
		"max_tokens":       100000,
		"max_commands":     50,
		"max_wall_seconds": 3600,
		"max_writes_bytes": 1048576,
	} {
		if got, _ := budgets[key].(float64); got != want {
			t.Fatalf("data.budgets.%s = %v, want %v", key, budgets[key], want)
		}
	}
	if len(budgets) != 4 {
		t.Fatalf("data.budgets carries %d members, want exactly the four declared: %v", len(budgets), budgets)
	}

	text := runFaust(t, bin, repo, "show")
	if text.exit != 0 {
		t.Fatalf("show text exit = %d, want 0 (stdout: %q stderr: %q)", text.exit, text.stdout, text.stderr)
	}
	if !strings.Contains(text.stdout, budgetsWantLine) {
		t.Fatalf("show text missing the compact budgets line %q:\n%s", budgetsWantLine, text.stdout)
	}

	s := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if s.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", s.exit, s.stdout, s.stderr)
	}
	jsonToolPretty(t, "session --json (budgets manifest)", s.stdout)
	sdata, _ := oneEnvelope(t, s)["data"].(map[string]any)
	sbudgets, ok := sdata["budgets"].(map[string]any)
	if !ok {
		t.Fatalf("data.budgets missing from session --json: %v", sdata)
	}
	for key, want := range map[string]float64{
		"max_tokens":       100000,
		"max_commands":     50,
		"max_wall_seconds": 3600,
		"max_writes_bytes": 1048576,
	} {
		if got, _ := sbudgets[key].(float64); got != want {
			t.Fatalf("session data.budgets.%s = %v, want %v", key, sbudgets[key], want)
		}
	}

	stext := runFaust(t, bin, t.TempDir(), "session", repo)
	if stext.exit != 0 {
		t.Fatalf("session text exit = %d, want 0 (stdout: %q stderr: %q)", stext.exit, stext.stdout, stext.stderr)
	}
	if !strings.Contains(stext.stdout, budgetsWantLine) {
		t.Fatalf("session text missing the compact budgets line %q:\n%s", budgetsWantLine, stext.stdout)
	}

	assertSnapshotUnchanged(t, repo, before)
}

// TestBudgetsPartialMemberRidesAlone: a declared group with one member
// carries that member only — the absent members stay omitted (unlimited per
// the additive-field convention), never null and never invented.
func TestBudgetsPartialMemberRidesAlone(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, budgetsPartialManifest)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	budgets, ok := data["budgets"].(map[string]any)
	if !ok {
		t.Fatalf("data.budgets missing: %v", data)
	}
	if got, _ := budgets["max_tokens"].(float64); got != 5000 {
		t.Fatalf("data.budgets.max_tokens = %v, want 5000", budgets["max_tokens"])
	}
	if len(budgets) != 1 {
		t.Fatalf("data.budgets carries %v, want only the declared max_tokens member", budgets)
	}
}

// TestBudgetsAbsentRendersUnlimitedPerConvention: a manifest without the
// budgets group renders as unlimited/absent per the additive-field
// convention — the key is omitted from show --json and session --json, no
// text line is rendered, and validate stays green.
func TestBudgetsAbsentRendersUnlimitedPerConvention(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	if _, present := data["budgets"]; present {
		t.Fatalf("data.budgets must be absent for a manifest without the group: %v", data["budgets"])
	}

	text := runFaust(t, bin, repo, "show")
	if text.exit != 0 {
		t.Fatalf("show text exit = %d, want 0 (stdout: %q stderr: %q)", text.exit, text.stdout, text.stderr)
	}
	if strings.Contains(text.stdout, "budgets") {
		t.Fatalf("show text must render no budgets line for a manifest without the group:\n%s", text.stdout)
	}

	s := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if s.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", s.exit, s.stdout, s.stderr)
	}
	sdata, _ := oneEnvelope(t, s)["data"].(map[string]any)
	if _, present := sdata["budgets"]; present {
		t.Fatalf("session data.budgets must be absent for a manifest without the group: %v", sdata["budgets"])
	}

	stext := runFaust(t, bin, t.TempDir(), "session", repo)
	if stext.exit != 0 {
		t.Fatalf("session text exit = %d, want 0 (stdout: %q stderr: %q)", stext.exit, stext.stdout, stext.stderr)
	}
	if strings.Contains(stext.stdout, "budgets") {
		t.Fatalf("session text must render no budgets line for a manifest without the group:\n%s", stext.stdout)
	}
}

// TestBudgetsUnknownMemberExit2: strict decode — an unknown member under
// budgets is unknown_field naming the member, exit 2, and the rejected
// manifest stays byte-identical.
func TestBudgetsUnknownMemberExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: budgets-bad
short: budgets-bad
purpose: A fixture repository with an unknown budgets member.
path: "."
budgets:
  max_tokens: 100
  max_tokenss: 200
`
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
	if !strings.Contains(r.stdout, "max_tokenss") {
		t.Fatalf("the violation must name the unknown member max_tokenss: %s", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestBudgetsNonIntegerMemberExit2: strict decode — a non-integer member is
// decode_error (the package's existing code for top-level type errors, whose
// message is the yaml.v3 type error and does not carry the field path),
// exit 2, and the rejected manifest stays byte-identical.
func TestBudgetsNonIntegerMemberExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: budgets-bad
short: budgets-bad
purpose: A fixture repository with a non-integer budgets member.
path: "."
budgets:
  max_tokens: many
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	codes := v5ViolationCodes(t, r)
	if !v5HasCode(codes, "decode_error") {
		t.Fatalf("violation codes = %v, want decode_error", codes)
	}
	if !strings.Contains(r.stdout, "cannot unmarshal") {
		t.Fatalf("the violation must be the yaml.v3 type error: %s", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestBudgetsValidateJSONGreen: validate --json stays green on a
// budgets-bearing manifest — the group is declarative knowledge, never a
// violation source.
func TestBudgetsValidateJSONGreen(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, budgetsManifest)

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

// TestBudgetsIdempotentRerun: show and session are byte-identical on rerun
// for a budgets-bearing manifest (invariant 5), and the reads write nothing.
func TestBudgetsIdempotentRerun(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, budgetsManifest)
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

// TestBudgetsSchemaDescribesGroup: the served JSON Schema describes the
// budgets group exactly as the strict decoder implements it — a closed object
// (additionalProperties false) with the four optional integer members.
func TestBudgetsSchemaDescribesGroup(t *testing.T) {
	bin := faustBin(t)

	r := runFaust(t, bin, t.TempDir(), "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	manifestSchema, _ := data["manifest_schema"].(map[string]any)
	props, _ := manifestSchema["properties"].(map[string]any)
	budgets, ok := props["budgets"].(map[string]any)
	if !ok {
		t.Fatalf("budgets missing from the manifest schema properties: %v", props)
	}
	if budgets["additionalProperties"] != false {
		t.Fatal("budgets must be a closed object (strict decode)")
	}
	bProps, _ := budgets["properties"].(map[string]any)
	for _, key := range []string{"max_tokens", "max_commands", "max_wall_seconds", "max_writes_bytes"} {
		member, ok := bProps[key].(map[string]any)
		if !ok {
			t.Fatalf("budgets.%s missing from the schema", key)
		}
		if member["type"] != "integer" {
			t.Fatalf("budgets.%s type = %v, want integer", key, member["type"])
		}
	}
	if len(bProps) != 4 {
		t.Fatalf("budgets schema carries %d members, want exactly the four: %v", len(bProps), bProps)
	}
}
