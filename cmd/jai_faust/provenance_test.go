package main

// CLI tests for the S2 provenance vocabulary on verdict-bearing rows
// (SPEC §4.3/§4.6): observed, declared, not_measured, with `inferred`
// reserved and never emitted by any current command.
//
// The five classes' derivation, pinned end to end through the public CLI:
//   - `check --json` / `delta --json` rows: a declared check measured in this
//     invocation is `observed`; a replayed (recorded) result is `declared`; a
//     check excluded by --only, planned by --dry-run or otherwise unmeasured
//     is `not_measured`;
//   - `guard --json`: the verdict object carries `data.provenance` `declared`
//     (pre-tool always; advisory success), and `guard --suite --json` rows
//     carry `data.cases[].provenance` `declared`;
//   - `receipt verify --json`: every recorded proof entry carries
//     `data.proof[].provenance` `declared`.
//
// `provenance` is appended as the LAST key of each row (additive-only JSON),
// `inferred` never appears, exit codes do not move and text output carries no
// provenance key.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// provenanceOf reads the row's provenance class and refuses the reserved
// `inferred` class on sight, which is the negative case every run pins.
func provenanceOf(t *testing.T, row map[string]any, what string) string {
	t.Helper()
	p, ok := row["provenance"].(string)
	if !ok {
		t.Fatalf("%s carries no provenance key: %v", what, row)
	}
	if p == "inferred" {
		t.Fatalf("%s claims provenance inferred, which is reserved and MUST never be emitted: %v", what, row)
	}
	return p
}

// assertNoInferredInOutput pins the negative case at the document level: no
// command may emit the reserved class anywhere.
func assertNoInferredInOutput(t *testing.T, stdout string) {
	t.Helper()
	if strings.Contains(stdout, `"provenance":"inferred"`) || strings.Contains(stdout, `"provenance": "inferred"`) {
		t.Fatalf("output emits the reserved inferred provenance class: %q", stdout)
	}
}

// assertProvenanceLastKey pins the additive key order: each of the rows ends
// with `"provenance":"<class>"}` so every pre-existing key keeps its position.
func assertProvenanceLastKey(t *testing.T, stdout, class string, rows int) {
	t.Helper()
	needle := `"provenance":"` + class + `"}`
	if got := strings.Count(stdout, needle); got != rows {
		t.Fatalf("stdout has %d %q endings, want %d (provenance must be the last key of every row): %q",
			got, needle, rows, stdout)
	}
}

// provenanceByCheck maps each check row name to its provenance class.
func provenanceByCheck(t *testing.T, env map[string]any) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, row := range envelopeChecks(t, env) {
		name, _ := row["name"].(string)
		out[name] = provenanceOf(t, row, "check row "+name)
	}
	return out
}

// ── check --json ──────────────────────────────────────────────────────────

// TestCheckJSONProvenanceClasses: every class the check rows can legitimately
// carry — observed (measured now), declared (replayed record), not_measured
// (excluded by --only, planned by --dry-run) — and never inferred.
func TestCheckJSONProvenanceClasses(t *testing.T) {
	bin := faustBin(t)

	// --dry-run: nothing was measured, so every planned row is not_measured.
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	dry := runBaselineCLI(t, bin, repo, state, "check", "--dry-run", "--json")
	if dry.exit != 0 {
		t.Fatalf("check --dry-run --json exit = %d, want 0 (stdout: %q)", dry.exit, dry.stdout)
	}
	env := oneEnvelope(t, dry)
	got := provenanceByCheck(t, env)
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "not_measured" {
			t.Fatalf("dry-run row %s provenance = %q, want not_measured", name, got[name])
		}
	}
	assertProvenanceLastKey(t, dry.stdout, "not_measured", 2)
	assertNoInferredInOutput(t, dry.stdout)

	// Registration of the full set: both declared checks were measured now.
	repo = attributionRepo(t, attributionManifest)
	state = t.TempDir()
	grantAllCLI(t, bin, repo, state)
	reg := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if reg.exit != 3 {
		t.Fatalf("check registration exit = %d, want 3 (stdout: %q)", reg.exit, reg.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, reg))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "observed" {
			t.Fatalf("registration row %s provenance = %q, want observed", name, got[name])
		}
	}
	assertProvenanceLastKey(t, reg.stdout, "observed", 2)
	assertNoInferredInOutput(t, reg.stdout)

	// The second run on the unchanged tree replays the record: declared.
	replay := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if replay.exit != 4 {
		t.Fatalf("check replay exit = %d, want 4 (stdout: %q)", replay.exit, replay.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, replay))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "declared" {
			t.Fatalf("replay row %s provenance = %q, want declared", name, got[name])
		}
	}
	assertProvenanceLastKey(t, replay.stdout, "declared", 2)
	assertNoInferredInOutput(t, replay.stdout)

	// Registration narrowed by --only: the selected check is observed, the
	// excluded one is not_measured.
	onlyRepo := attributionRepo(t, attributionManifest)
	onlyState := t.TempDir()
	grantAllCLI(t, bin, onlyRepo, onlyState)
	regOnly := runBaselineCLI(t, bin, onlyRepo, onlyState, "check", "--only", "build", "--json")
	if regOnly.exit != 3 {
		t.Fatalf("check --only registration exit = %d, want 3 (stdout: %q)", regOnly.exit, regOnly.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, regOnly))
	if got["commands.build"] != "observed" {
		t.Fatalf("--only registration selected row provenance = %q, want observed", got["commands.build"])
	}
	if got["commands.test"] != "not_measured" {
		t.Fatalf("--only registration excluded row provenance = %q, want not_measured", got["commands.test"])
	}
	assertNoInferredInOutput(t, regOnly.stdout)

	// Compared run: the tree moved after the base was recorded, so both rows
	// were measured in this invocation.
	cmpRepo := attributionRepo(t, attributionManifest)
	cmpState := t.TempDir()
	grantAllCLI(t, bin, cmpRepo, cmpState)
	if reg := runBaselineCLI(t, bin, cmpRepo, cmpState, "check", "--json"); reg.exit != 3 {
		t.Fatalf("check base registration exit = %d, want 3 (stdout: %q)", reg.exit, reg.stdout)
	}
	writeRepoFile(t, filepath.Join(cmpRepo, "src.txt"), "bad\n")
	cmp := runBaselineCLI(t, bin, cmpRepo, cmpState, "check", "--json")
	if cmp.exit != 4 {
		t.Fatalf("check compared exit = %d, want 4 (stdout: %q)", cmp.exit, cmp.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, cmp))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "observed" {
			t.Fatalf("compared row %s provenance = %q, want observed", name, got[name])
		}
	}
	assertNoInferredInOutput(t, cmp.stdout)

	// Compared run narrowed by --only: measured row observed, excluded row
	// not_measured. A fresh repo, because the compared run above recorded the
	// dirty identity (a second run on it replays instead of comparing).
	cmpOnlyRepo := attributionRepo(t, attributionManifest)
	cmpOnlyState := t.TempDir()
	grantAllCLI(t, bin, cmpOnlyRepo, cmpOnlyState)
	if reg := runBaselineCLI(t, bin, cmpOnlyRepo, cmpOnlyState, "check", "--json"); reg.exit != 3 {
		t.Fatalf("check base registration exit = %d, want 3 (stdout: %q)", reg.exit, reg.stdout)
	}
	writeRepoFile(t, filepath.Join(cmpOnlyRepo, "src.txt"), "bad\n")
	cmpOnly := runBaselineCLI(t, bin, cmpOnlyRepo, cmpOnlyState, "check", "--only", "build", "--json")
	if cmpOnly.exit != 4 {
		t.Fatalf("check --only compared exit = %d, want 4 (stdout: %q)", cmpOnly.exit, cmpOnly.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, cmpOnly))
	if got["commands.build"] != "observed" {
		t.Fatalf("--only compared selected row provenance = %q, want observed", got["commands.build"])
	}
	if got["commands.test"] != "not_measured" {
		t.Fatalf("--only compared excluded row provenance = %q, want not_measured", got["commands.test"])
	}
	assertNoInferredInOutput(t, cmpOnly.stdout)
}

// ── delta --json ──────────────────────────────────────────────────────────

// TestDeltaJSONProvenanceClasses: the same derivation on the delta rows.
func TestDeltaJSONProvenanceClasses(t *testing.T) {
	bin := faustBin(t)

	// --dry-run: planned rows are not_measured.
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	dry := runBaselineCLI(t, bin, repo, state, "delta", "--dry-run", "--json")
	if dry.exit != 0 {
		t.Fatalf("delta --dry-run --json exit = %d, want 0 (stdout: %q)", dry.exit, dry.stdout)
	}
	got := provenanceByCheck(t, oneEnvelope(t, dry))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "not_measured" {
			t.Fatalf("delta dry-run row %s provenance = %q, want not_measured", name, got[name])
		}
	}
	assertProvenanceLastKey(t, dry.stdout, "not_measured", 2)
	assertNoInferredInOutput(t, dry.stdout)

	// Registration: measured now, so observed.
	repo = attributionRepo(t, attributionManifest)
	state = t.TempDir()
	grantAllCLI(t, bin, repo, state)
	reg := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if reg.exit != 3 {
		t.Fatalf("delta registration exit = %d, want 3 (stdout: %q)", reg.exit, reg.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, reg))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "observed" {
			t.Fatalf("delta registration row %s provenance = %q, want observed", name, got[name])
		}
	}
	assertProvenanceLastKey(t, reg.stdout, "observed", 2)
	assertNoInferredInOutput(t, reg.stdout)

	// Replay: recorded result, so declared.
	replay := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if replay.exit != 4 {
		t.Fatalf("delta replay exit = %d, want 4 (stdout: %q)", replay.exit, replay.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, replay))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "declared" {
			t.Fatalf("delta replay row %s provenance = %q, want declared", name, got[name])
		}
	}
	assertProvenanceLastKey(t, replay.stdout, "declared", 2)
	assertNoInferredInOutput(t, replay.stdout)

	// Registration narrowed by --only.
	onlyRepo := attributionRepo(t, attributionManifest)
	onlyState := t.TempDir()
	grantAllCLI(t, bin, onlyRepo, onlyState)
	regOnly := runBaselineCLI(t, bin, onlyRepo, onlyState, "delta", "--only", "build", "--json")
	if regOnly.exit != 3 {
		t.Fatalf("delta --only registration exit = %d, want 3 (stdout: %q)", regOnly.exit, regOnly.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, regOnly))
	if got["commands.build"] != "observed" {
		t.Fatalf("delta --only registration selected row provenance = %q, want observed", got["commands.build"])
	}
	if got["commands.test"] != "not_measured" {
		t.Fatalf("delta --only registration excluded row provenance = %q, want not_measured", got["commands.test"])
	}
	assertNoInferredInOutput(t, regOnly.stdout)

	// Compared run after the tree moved: both rows measured now.
	cmpRepo := attributionRepo(t, attributionManifest)
	cmpState := t.TempDir()
	grantAllCLI(t, bin, cmpRepo, cmpState)
	if reg := runBaselineCLI(t, bin, cmpRepo, cmpState, "delta", "--json"); reg.exit != 3 {
		t.Fatalf("delta base registration exit = %d, want 3 (stdout: %q)", reg.exit, reg.stdout)
	}
	writeRepoFile(t, filepath.Join(cmpRepo, "src.txt"), "bad\n")
	cmp := runBaselineCLI(t, bin, cmpRepo, cmpState, "delta", "--json")
	if cmp.exit != 4 {
		t.Fatalf("delta compared exit = %d, want 4 (stdout: %q)", cmp.exit, cmp.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, cmp))
	for _, name := range []string{"commands.build", "commands.test"} {
		if got[name] != "observed" {
			t.Fatalf("delta compared row %s provenance = %q, want observed", name, got[name])
		}
	}
	assertNoInferredInOutput(t, cmp.stdout)

	// Compared run narrowed by --only, on a fresh repo whose dirty identity was
	// not recorded yet (the compared run above recorded it).
	cmpOnlyRepo := attributionRepo(t, attributionManifest)
	cmpOnlyState := t.TempDir()
	grantAllCLI(t, bin, cmpOnlyRepo, cmpOnlyState)
	if reg := runBaselineCLI(t, bin, cmpOnlyRepo, cmpOnlyState, "delta", "--json"); reg.exit != 3 {
		t.Fatalf("delta base registration exit = %d, want 3 (stdout: %q)", reg.exit, reg.stdout)
	}
	writeRepoFile(t, filepath.Join(cmpOnlyRepo, "src.txt"), "bad\n")
	cmpOnly := runBaselineCLI(t, bin, cmpOnlyRepo, cmpOnlyState, "delta", "--only", "build", "--json")
	if cmpOnly.exit != 4 {
		t.Fatalf("delta --only compared exit = %d, want 4 (stdout: %q)", cmpOnly.exit, cmpOnly.stdout)
	}
	got = provenanceByCheck(t, oneEnvelope(t, cmpOnly))
	if got["commands.build"] != "observed" {
		t.Fatalf("delta --only compared selected row provenance = %q, want observed", got["commands.build"])
	}
	if got["commands.test"] != "not_measured" {
		t.Fatalf("delta --only compared excluded row provenance = %q, want not_measured", got["commands.test"])
	}
	assertNoInferredInOutput(t, cmpOnly.stdout)
}

// ── guard --json ──────────────────────────────────────────────────────────

// TestGuardJSONProvenanceDeclared: the guard verdict object carries
// data.provenance declared as its last key — pre-tool allow, deny and
// unreadable, advisory success — and guard --suite rows carry
// data.cases[].provenance declared.
func TestGuardJSONProvenanceDeclared(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// pre-tool allow.
	allow := runPreTool(t, bin, repo, env, "go build ./...", "--json")
	if allow.exit != 0 {
		t.Fatalf("pre-tool allow exit = %d, want 0 (stdout: %q)", allow.exit, allow.stdout)
	}
	doc := preToolJSON(t, allow)
	data, _ := doc["data"].(map[string]any)
	if got := provenanceOf(t, data, "pre-tool allow verdict"); got != "declared" {
		t.Fatalf("pre-tool allow data.provenance = %q, want declared", got)
	}
	assertProvenanceLastKey(t, allow.stdout, "declared", 1)
	assertNoInferredInOutput(t, allow.stdout)

	// pre-tool deny.
	deny := runPreTool(t, bin, repo, env, "kubectl apply -f deploy.yaml", "--json")
	if deny.exit != 5 {
		t.Fatalf("pre-tool deny exit = %d, want 5 (stdout: %q)", deny.exit, deny.stdout)
	}
	doc = preToolJSON(t, deny)
	data, _ = doc["data"].(map[string]any)
	if got := provenanceOf(t, data, "pre-tool deny verdict"); got != "declared" {
		t.Fatalf("pre-tool deny data.provenance = %q, want declared", got)
	}
	assertProvenanceLastKey(t, deny.stdout, "declared", 1)
	assertNoInferredInOutput(t, deny.stdout)

	// pre-tool unreadable input (fail-closed verdict): still declared.
	unreadable := runPreTool(t, bin, repo, env, strings.Repeat("a", (1<<20)+16), "--json")
	if unreadable.exit != 5 {
		t.Fatalf("pre-tool unreadable exit = %d, want 5 (stdout: %q)", unreadable.exit, unreadable.stdout)
	}
	doc = preToolJSON(t, unreadable)
	data, _ = doc["data"].(map[string]any)
	if got := provenanceOf(t, data, "pre-tool unreadable verdict"); got != "declared" {
		t.Fatalf("pre-tool unreadable data.provenance = %q, want declared", got)
	}
	assertProvenanceLastKey(t, unreadable.stdout, "declared", 1)
	assertNoInferredInOutput(t, unreadable.stdout)

	// advisory --stdin success: the verdict object carries declared last.
	adv := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", "go build ./...")
	if adv.exit != 0 {
		t.Fatalf("guard --stdin exit = %d, want 0 (stdout: %q)", adv.exit, adv.stdout)
	}
	if !json.Valid([]byte(adv.stdout)) {
		t.Fatalf("guard --stdin --json stdout is not JSON: %q", adv.stdout)
	}
	var advEnv map[string]any
	if err := json.Unmarshal([]byte(adv.stdout), &advEnv); err != nil {
		t.Fatal(err)
	}
	advData, _ := advEnv["data"].(map[string]any)
	if got := provenanceOf(t, advData, "guard --stdin verdict"); got != "declared" {
		t.Fatalf("guard --stdin data.provenance = %q, want declared", got)
	}
	assertProvenanceLastKey(t, adv.stdout, "declared", 1)
	assertNoInferredInOutput(t, adv.stdout)

	// guard --suite: every case row carries declared last.
	suiteRepo, suiteEnv := guardSuiteRepoE2E(t, "suite.json", guardSuitePass)
	suite := runGuard(t, bin, suiteRepo, suiteEnv, []string{"guard", "--suite", "suite.json", "--json"}, "")
	if suite.exit != 0 {
		t.Fatalf("guard --suite --json exit = %d, want 0 (stdout: %q)", suite.exit, suite.stdout)
	}
	assertProvenanceLastKey(t, suite.stdout, "declared", 2)
	assertNoInferredInOutput(t, suite.stdout)
	var suiteEnvDoc map[string]any
	if err := json.Unmarshal([]byte(suite.stdout), &suiteEnvDoc); err != nil {
		t.Fatal(err)
	}
	suiteData, _ := suiteEnvDoc["data"].(map[string]any)
	cases, _ := suiteData["cases"].([]any)
	if len(cases) != 2 {
		t.Fatalf("guard --suite cases = %v, want 2 rows", suiteData["cases"])
	}
	for i, raw := range cases {
		row, _ := raw.(map[string]any)
		if got := provenanceOf(t, row, "guard --suite case row"); got != "declared" {
			t.Fatalf("guard --suite case %d provenance = %q, want declared", i, got)
		}
	}
}

// ── receipt verify --json ─────────────────────────────────────────────────

// TestReceiptVerifyJSONProvenanceDeclared: every recorded proof entry carries
// data.proof[].provenance declared as its last key.
func TestReceiptVerifyJSONProvenanceDeclared(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust receipt tests.
path: "."
commands:
  test: go test ./...
`)
	receipt := `{"schema":"faust/receipt/v1","task":"x","proof":[
  {"command":"test","status":"passed"},
  {"command":"go vet ./...","status":"skipped","note":"local only"}
]}`
	if err := os.WriteFile(filepath.Join(repo, "faust-receipt.json"), []byte(receipt), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runIn(t, bin, repo, runtimeEnv(t), "receipt", "verify", "faust-receipt.json", "--json")
	if r.exit != 0 {
		t.Fatalf("receipt verify --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("receipt verify --json stdout is not JSON: %q", r.stdout)
	}
	assertProvenanceLastKey(t, r.stdout, "declared", 2)
	assertNoInferredInOutput(t, r.stdout)
	if !strings.Contains(r.stdout, `"note":"local only","provenance":"declared"}`) {
		t.Fatalf("receipt proof row must keep note and carry provenance last: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	data, _ := env["data"].(map[string]any)
	proof, _ := data["proof"].([]any)
	if len(proof) != 2 {
		t.Fatalf("receipt proof rows = %v, want 2", data["proof"])
	}
	for i, raw := range proof {
		row, _ := raw.(map[string]any)
		if got := provenanceOf(t, row, "receipt proof row"); got != "declared" {
			t.Fatalf("receipt proof row %d provenance = %q, want declared", i, got)
		}
	}
}

// ── PRESERVE: text output and exit codes do not move ─────────────────────

// TestProvenanceTextOutputsUnchanged: the touched read commands keep their
// text output and exit codes; provenance is a JSON-only additive key.
func TestProvenanceTextOutputsUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// guard pre-tool allow / deny text lines.
	allow := runPreTool(t, bin, repo, env, "go build ./...")
	if allow.exit != 0 || allow.stdout != "guard pre-tool: allow (no violations)\n" {
		t.Fatalf("pre-tool allow text: exit=%d stdout=%q, want exit=0 and the unchanged line", allow.exit, allow.stdout)
	}
	deny := runPreTool(t, bin, repo, env, "kubectl apply -f deploy.yaml")
	if deny.exit != 5 || !strings.HasPrefix(deny.stdout, "guard pre-tool: deny (1 violation(s))\n") {
		t.Fatalf("pre-tool deny text: exit=%d stdout=%q, want exit=5 and the unchanged header", deny.exit, deny.stdout)
	}

	// advisory --stdin success text line.
	adv := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build ./...")
	if adv.exit != 0 || adv.stdout != "guard: OK (no violations)\n" {
		t.Fatalf("guard --stdin text: exit=%d stdout=%q, want exit=0 and the unchanged line", adv.exit, adv.stdout)
	}

	// receipt verify text: same header lines, exit 0.
	receiptRepo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust receipt tests.
path: "."
commands:
  test: go test ./...
`)
	if err := os.WriteFile(filepath.Join(receiptRepo, "faust-receipt.json"),
		[]byte(`{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"test","status":"passed"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := runIn(t, bin, receiptRepo, runtimeEnv(t), "receipt", "verify", "faust-receipt.json")
	if rec.exit != 0 || !strings.HasPrefix(rec.stdout, "receipt: OK (") || !strings.Contains(rec.stdout, "task: x\n") {
		t.Fatalf("receipt verify text: exit=%d stdout=%q, want exit=0 and the unchanged header", rec.exit, rec.stdout)
	}
	if strings.Contains(rec.stdout, "provenance") {
		t.Fatalf("receipt text output must not carry provenance: %q", rec.stdout)
	}

	// check and delta dry-run text: exit 0 and the planned lines, no provenance.
	attrRepo := attributionRepo(t, attributionManifest)
	attrState := t.TempDir()
	for _, cmd := range []string{"check", "delta"} {
		r := runBaselineCLI(t, bin, attrRepo, attrState, cmd, "--dry-run")
		if r.exit != 0 {
			t.Fatalf("%s --dry-run text exit = %d, want 0 (stdout: %q)", cmd, r.exit, r.stdout)
		}
		if !strings.Contains(r.stdout, `commands.build: would run "printf x >> counter.txt"`) {
			t.Fatalf("%s --dry-run text = %q, want the unchanged planned line", cmd, r.stdout)
		}
		if strings.Contains(r.stdout, "provenance") {
			t.Fatalf("%s text output must not carry provenance: %q", cmd, r.stdout)
		}
	}
}

// TestCheckJSONProvenanceIncomparableLastKey pins the S2 last-key contract on
// the incomparable path of check and delta (SPEC §4.6): every data.checks[]
// row ends with "provenance":"not_measured"} — the rows must not be rendered
// through a map whose alphabetical key order pushes another key after it.
func TestCheckJSONProvenanceIncomparableLastKey(t *testing.T) {
	bin := faustBin(t)
	for _, cmd := range []string{"check", "delta"} {
		repo := attributionRepo(t, attributionManifest)
		state := t.TempDir()
		grantAllCLI(t, bin, repo, state)
		r := runBaselineCLI(t, bin, repo, state, cmd, "--ref", "nosuchref", "--json")
		if r.exit != 4 {
			t.Fatalf("%s --ref <unresolvable> --json exit = %d, want 4 (stdout: %q)", cmd, r.exit, r.stdout)
		}
		assertProvenanceLastKey(t, r.stdout, "not_measured", 2)
		assertNoInferredInOutput(t, r.stdout)
	}
}
