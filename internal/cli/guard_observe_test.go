package cli

// Behavior-level tests of the guard enforcement mode (faust-open-loops T3/S3,
// the L2 parent ruling): the additive manifest member guard.mode with the
// two documented values. enforce (the DEFAULT, byte-identical to absent)
// keeps today's behavior — a boundary deny serves exit 5. observe keeps the
// verdict computed and audited, but enforcement does not deny: the guard
// exit stays 0 and the would-deny verdict is annotated additively — a
// would_deny field in the audit event tail and in the guard JSON data. The
// always-blocked tier still denies in observe mode (the mode never changes
// the tier), the fail-closed refusals (unjudgeable_*, unreadable input)
// still deny (unknown never looks clean), and an unknown mode value is
// exit 2 (config_invalid, SPEC §4.4 — no new exit codes).

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
)

const guardObserveManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - secrets/**
  deny_commands:
    - kubectl apply
guard:
  mode: observe
`

var guardObserveEnforceManifest = strings.Replace(guardObserveManifest, "mode: observe", "mode: enforce", 1)

var guardObserveAbsentManifest = strings.Replace(guardObserveManifest, "guard:\n  mode: observe\n", "", 1)

var guardObserveUnknownManifest = strings.Replace(guardObserveManifest, "mode: observe", "mode: observe-only", 1)

// observeRepo returns a hermetic repo (observe-mode manifest + boundaries)
// chdir'd into, with the machine state dir under the temp dir
// (FAUST_STATE_DIR), so the audit log never touches the real home dir. It
// returns the state dir.
func observeRepo(t *testing.T) string {
	t.Helper()
	return observeRepoWith(t, guardObserveManifest)
}

// observeRepoWith returns a hermetic repo carrying the given manifest,
// chdir'd into, with the machine state dir under the temp dir. It returns
// the state dir.
func observeRepoWith(t *testing.T, manifestYAML string) string {
	t.Helper()
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, manifestYAML)
	stateDir := t.TempDir() + "/state"
	t.Setenv("FAUST_STATE_DIR", stateDir)
	t.Chdir(repo)
	return stateDir
}

// ---- observe: a boundary deny exits 0, annotated would_deny ------------------

func TestGuardObserveBoundaryDenyExits0WithWouldDeny(t *testing.T) {
	stateDir := observeRepo(t)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (observe: enforcement does not deny)\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v\n%s", err, stdout)
	}
	if env["ok"] != true {
		t.Errorf("envelope ok = %v, want true (observe serves no denial): %v", env["ok"], env)
	}
	if env["error"] != nil {
		t.Errorf("observe must serve no envelope error: %v", env["error"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Errorf("meta.exit_code = %v, want 0 (the guard exit stays 0): %v", meta, env)
	}
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("the pre-tool verdict always carries data: %v", env)
	}
	// The verdict is still computed: decision stays the computed deny and
	// the violations ride along.
	if data["decision"] != "deny" {
		t.Errorf("data.decision = %v, want deny (the verdict is still computed)", data["decision"])
	}
	if data["would_deny"] != true {
		t.Errorf("data.would_deny = %v, want true (the additive annotation)", data["would_deny"])
	}
	violations, _ := data["violations"].([]any)
	if len(violations) != 1 {
		t.Errorf("data.violations = %v, want the computed violation", data["violations"])
	}
	// The verdict is still audited: one event, the computed verdict fields,
	// the served exit (0) and the would_deny annotation.
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	ev := events[0]
	if ev["decision"] != "deny" {
		t.Errorf("audit decision = %v, want deny (the verdict is still computed and audited)", ev["decision"])
	}
	if ev["would_deny"] != true {
		t.Errorf("audit would_deny = %v, want true", ev["would_deny"])
	}
	if ev["exit_code"] != float64(0) {
		t.Errorf("audit exit_code = %v, want 0 (the exit the command served)", ev["exit_code"])
	}
	if ev["cmd_sha256"] != audit.Fingerprint("kubectl apply -f deploy.yaml") {
		t.Errorf("cmd_sha256 = %v, want the sha256 of the exact command line", ev["cmd_sha256"])
	}
}

func TestGuardObserveAllowCarriesNoAnnotation(t *testing.T) {
	stateDir := observeRepo(t)
	feedStdin(t, "go test ./...\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (allow)", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v", err)
	}
	data, _ := env["data"].(map[string]any)
	if _, present := data["would_deny"]; present {
		t.Errorf("an allow verdict must not carry would_deny: %v", data)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	if _, present := events[0]["would_deny"]; present {
		t.Errorf("an allow event must not carry would_deny: %v", events[0])
	}
}

// ---- enforce (default) is byte-identical to absent ----------------------------

func TestGuardEnforceDefaultDeniesExit5Unannotated(t *testing.T) {
	// The absent manifest (no guard section): the deny serves exit 5 with no
	// would_deny annotation anywhere — byte-identical to the behavior before
	// the member existed.
	stateDir := observeRepoWith(t, guardObserveAbsentManifest)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (absent guard.mode is enforce)", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v", err)
	}
	if env["ok"] != false {
		t.Errorf("envelope ok = %v, want false (enforce denies): %v", env["ok"], env)
	}
	data, _ := env["data"].(map[string]any)
	if _, present := data["would_deny"]; present {
		t.Errorf("an enforce deny must not carry would_deny: %v", data)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	if _, present := events[0]["would_deny"]; present {
		t.Errorf("an enforce event must not carry would_deny: %v", events[0])
	}
	if events[0]["exit_code"] != float64(5) {
		t.Errorf("audit exit_code = %v, want 5", events[0]["exit_code"])
	}
}

func TestGuardEnforceExplicitIsByteIdenticalToAbsent(t *testing.T) {
	// The explicit enforce manifest serves the SAME stdout bytes as the
	// absent manifest for the same input: the default is byte-identical.
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	observeRepoWith(t, guardObserveAbsentManifest)
	codeAbsent, stdoutAbsent, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	observeRepoWith(t, guardObserveEnforceManifest)
	codeEnforce, stdoutEnforce, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if codeAbsent != 5 || codeEnforce != 5 {
		t.Fatalf("exits = %d/%d, want 5/5", codeAbsent, codeEnforce)
	}
	if stdoutAbsent != stdoutEnforce {
		t.Fatalf("explicit enforce must be byte-identical to absent:\nabsent:  %s\nenforce: %s", stdoutAbsent, stdoutEnforce)
	}
}

// ---- strict decode: an unknown mode value is exit 2 ----------------------------

func TestGuardModeUnknownValueExits2(t *testing.T) {
	observeRepoWith(t, guardObserveUnknownManifest)
	code, stdout := runCLI(t, "validate", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (an unknown guard.mode value is config_invalid)", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v", err)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code = %v, want config_invalid: %s", errObj, stdout)
	}
	violations, _ := errObj["violations"].([]any)
	found := false
	for _, v := range violations {
		vm, _ := v.(map[string]any)
		if vm["code"] == "invalid_enum" && vm["field"] == "guard.mode" {
			found = true
		}
	}
	if !found {
		t.Fatalf("violations must carry invalid_enum at guard.mode: %s", stdout)
	}
	// The guard command itself refuses the manifest the same way (exit 2,
	// fail-closed at every manifest reader).
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, _ = runCLI(t, "guard", "--stage", "pre-tool", "--json")
	if code != 2 {
		t.Fatalf("guard exit = %d, want 2 (the unknown mode fails closed at every reader)", code)
	}
}

// ---- the always-blocked tier still denies in observe ---------------------------

func TestGuardObserveAlwaysBlockedStillDenies(t *testing.T) {
	stateDir := observeRepo(t)
	feedStdin(t, "git push -f origin main\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the always-blocked tier still denies in observe)", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v", err)
	}
	if env["ok"] != false {
		t.Errorf("envelope ok = %v, want false (the tier deny stands): %v", env["ok"], env)
	}
	data, _ := env["data"].(map[string]any)
	if _, present := data["would_deny"]; present {
		t.Errorf("a tier deny is a real deny, not a would-deny: %v", data)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	ev := events[0]
	if ev["decision"] != "deny" || ev["exit_code"] != float64(5) {
		t.Errorf("tier event wrong: %v", ev)
	}
	if _, present := ev["would_deny"]; present {
		t.Errorf("a tier deny event must not carry would_deny: %v", ev)
	}
	rules, _ := ev["rules"].([]any)
	if len(rules) == 0 || rules[0] != "always_blocked" {
		t.Errorf("tier deny must carry rule always_blocked: %v", ev["rules"])
	}
}

func TestGuardObserveUnreadableInputStillDenies(t *testing.T) {
	observeRepo(t)
	// Over the documented 1 MiB reader cap: the fail-closed refusal is not a
	// boundary verdict — observe never fails open on unreadable input.
	feedStdin(t, strings.Repeat("a", preToolScannerCap+1)+"\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (unreadable input fails closed even in observe)", code)
	}
}

func TestGuardObserveUnjudgeableRefusalStillDenies(t *testing.T) {
	observeRepo(t)
	// A code-enforced fail-closed refusal (unjudgeable_sudo) is not a
	// manifest boundary verdict: observe never suppresses it.
	feedStdin(t, "sudo kubectl apply -f deploy.yaml\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the unjudgeable refusal still denies in observe)", code)
	}
}

// ---- batch: suppressed lines contribute 0, real denies still aggregate 5 -------

func TestGuardObserveBatchMixedLines(t *testing.T) {
	stateDir := observeRepo(t)
	feedStdin(t, "\"go test ./...\"\n\"kubectl apply -f deploy.yaml\"\n\"git push -f origin main\"\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--batch", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the tier line still denies the aggregate)", code)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("batch served %d lines, want 3", len(lines))
	}
	// Line 1: allow, no annotation.
	var env1 map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &env1); err != nil {
		t.Fatal(err)
	}
	if env1["ok"] != true {
		t.Errorf("line 1 ok = %v, want true", env1["ok"])
	}
	// Line 2: boundary deny suppressed — ok envelope, would_deny data.
	var env2 map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &env2); err != nil {
		t.Fatal(err)
	}
	if env2["ok"] != true {
		t.Errorf("line 2 ok = %v, want true (observe suppresses the boundary deny)", env2["ok"])
	}
	data2, _ := env2["data"].(map[string]any)
	if data2 == nil || data2["would_deny"] != true {
		t.Errorf("line 2 data must carry would_deny: %v", env2["data"])
	}
	// Line 3: tier deny — the real denial.
	var env3 map[string]any
	if err := json.Unmarshal([]byte(lines[2]), &env3); err != nil {
		t.Fatal(err)
	}
	if env3["ok"] != false {
		t.Errorf("line 3 ok = %v, want false (the tier deny stands)", env3["ok"])
	}
	data3, _ := env3["data"].(map[string]any)
	if _, present := data3["would_deny"]; present {
		t.Errorf("line 3 (tier deny) must not carry would_deny: %v", data3)
	}
	// One event per judged line: the suppressed line records exit 0 +
	// would_deny; the tier line records exit 5 with no annotation.
	events := readAuditLines(t, stateDir)
	if len(events) != 3 {
		t.Fatalf("audit log holds %d events, want 3", len(events))
	}
	if events[1]["would_deny"] != true || events[1]["exit_code"] != float64(0) {
		t.Errorf("line 2 event wrong: %v", events[1])
	}
	if _, present := events[2]["would_deny"]; present {
		t.Errorf("line 3 (tier) event must not carry would_deny: %v", events[2])
	}
	if events[2]["exit_code"] != float64(5) {
		t.Errorf("line 3 event exit_code = %v, want 5", events[2]["exit_code"])
	}
}

// ---- the advisory --stdin/--paths surfaces keep exit 0 in observe -------------

func TestGuardObserveStdinBoundaryDenyExits0(t *testing.T) {
	observeRepo(t)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stdin", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (observe: the guard exit stays 0)", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v", err)
	}
	if env["ok"] != true {
		t.Errorf("envelope ok = %v, want true: %v", env["ok"], env)
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["would_deny"] != true {
		t.Errorf("data must carry would_deny: %v", env["data"])
	}
}

func TestGuardObserveStdinTierStillDenies(t *testing.T) {
	observeRepo(t)
	feedStdin(t, "git push -f origin main\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stdin", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the always-blocked tier still denies in observe)", code)
	}
}

func TestGuardObservePathsBoundaryDenyExits0(t *testing.T) {
	observeRepo(t)
	feedStdin(t, "secrets/token.txt\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--paths", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (observe: the guard exit stays 0)", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v", err)
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["would_deny"] != true {
		t.Errorf("data must carry would_deny: %v", env["data"])
	}
}

func TestGuardObservePathsTierStillDenies(t *testing.T) {
	observeRepo(t)
	feedStdin(t, ".git/config\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--paths", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the always-blocked tier still denies in observe)", code)
	}
}

// ---- text mode: the annotated verdict says would deny --------------------------

func TestGuardObserveTextModeSaysWouldDeny(t *testing.T) {
	observeRepo(t)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (observe: the guard exit stays 0)\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "would deny") {
		t.Errorf("text mode must say the verdict would deny (the served text is contract):\n%s", stdout)
	}
}
