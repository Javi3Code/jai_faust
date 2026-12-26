package cli

// Behavior-level tests of the guard pre-tool audit log (U3 of
// odd/tasks/faust-backlog-sweep.md, S2): one event per judged decision —
// single-line mode and every line of --batch mode, including the fail-closed
// malformed lines — written as append-only JSONL inside the machine state
// dir only. The command line itself never reaches the file (no secrets in
// clear): only its sha256 fingerprint plus the jai_faust-generated verdict
// fields. An audit-write failure warns on stderr and never changes the
// verdict or its exit code (invariant 2: no new exit codes).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
)

const auditTestManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - secrets/**
  deny_commands:
    - kubectl apply
`

// auditRepo returns a hermetic repo chdir'd into, with the machine state dir
// under the temp dir (FAUST_STATE_DIR), so the audit log never touches the
// real home dir. It returns the state dir.
func auditRepo(t *testing.T) string {
	t.Helper()
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditTestManifest)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	t.Chdir(repo)
	return stateDir
}

// feedStdin replaces os.Stdin with the given content for the duration of the
// test (the pre-tool verdict paths read the command line from stdin).
func feedStdin(t *testing.T, content string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	t.Cleanup(func() {
		os.Stdin = old
		f.Close()
	})
}

// readAuditLines reads the audit log and returns one decoded event per line.
func readAuditLines(t *testing.T, stateDir string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(stateDir, "audit.jsonl"))
	if err != nil {
		t.Fatalf("audit log not written: %v", err)
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil
	}
	var events []map[string]any
	for _, line := range strings.Split(text, "\n") {
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("audit line is not valid JSON: %v\n%s", err, line)
		}
		events = append(events, doc)
	}
	return events
}

func readAuditRaw(t *testing.T, stateDir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(stateDir, "audit.jsonl"))
	if err != nil {
		t.Fatalf("audit log not written: %v", err)
	}
	return string(raw)
}

// ---- single-line mode: one event per verdict --------------------------------

func TestAuditSingleAllowWritesOneEvent(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "go test ./...\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stderr != "" {
		t.Errorf("stderr must be silent on a successful audit write: %q", stderr)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1 (one event per decision)", len(events))
	}
	ev := events[0]
	if ev["stage"] != "pre-tool" || ev["decision"] != "allow" {
		t.Errorf("event wrong: %v", ev)
	}
	if ev["cmd_sha256"] != audit.Fingerprint("go test ./...") {
		t.Errorf("cmd_sha256 = %v, want the sha256 of the exact command line", ev["cmd_sha256"])
	}
	if ev["exit_code"] != float64(0) || ev["error_code"] != "" {
		t.Errorf("allow event must carry exit_code 0 and no error code: %v", ev)
	}
	if ev["rules"] == nil || ev["reasons"] == nil {
		t.Errorf("rules/reasons must be arrays, never null: %v", ev)
	}
	// Stable wire order: the first key on the wire is ts.
	if raw := readAuditRaw(t, stateDir); !strings.HasPrefix(raw, `{"ts":"`) {
		t.Errorf("audit line must start with the ts key (stable field order): %.40q", raw)
	}
}

func TestAuditSingleDenyWritesOneEvent(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	ev := events[0]
	if ev["decision"] != "deny" || ev["exit_code"] != float64(5) {
		t.Errorf("deny event wrong: %v", ev)
	}
	if ev["error_code"] != "guard_violations" {
		t.Errorf("error_code = %v, want guard_violations", ev["error_code"])
	}
	rules, _ := ev["rules"].([]any)
	found := false
	for _, r := range rules {
		if r == "deny_commands[0]" {
			found = true
		}
	}
	if !found {
		t.Errorf("rules must carry the violated rule deny_commands[0]: %v", ev["rules"])
	}
	reasons, _ := ev["reasons"].([]any)
	if len(reasons) == 0 {
		t.Errorf("reasons must carry the jai_faust-generated reason text: %v", ev["reasons"])
	}
}

func TestAuditTierDenyCarriesAlwaysBlockedRule(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "git push -f origin main\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (tier deny)", code)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	rules, _ := events[0]["rules"].([]any)
	if len(rules) == 0 || rules[0] != "always_blocked" {
		t.Errorf("tier deny must carry rule always_blocked: %v", events[0]["rules"])
	}
}

func TestAuditUnreadableSingleLineFailsClosedWithEvent(t *testing.T) {
	stateDir := auditRepo(t)
	// Over the documented 1 MiB reader cap: the command line cannot be read,
	// the verdict fails closed, and the fail-closed decision is audited too.
	feedStdin(t, strings.Repeat("a", preToolScannerCap+1)+"\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (fail closed)", code)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	ev := events[0]
	if ev["decision"] != "deny" || ev["error_code"] != "guard_unreadable_input" || ev["exit_code"] != float64(5) {
		t.Errorf("fail-closed event wrong: %v", ev)
	}
	// The command line could not be read: the fingerprint is of the empty
	// string (the bytes the reader actually received).
	if ev["cmd_sha256"] != audit.Fingerprint("") {
		t.Errorf("unreadable event must fingerprint the received bytes (empty): %v", ev["cmd_sha256"])
	}
}

func TestAuditTextModeAlsoWritesEvent(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "go test ./...\n")
	code, stdout, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "allow") {
		t.Fatalf("text-mode stdout wrong: %q", stdout)
	}
	if events := readAuditLines(t, stateDir); len(events) != 1 {
		t.Errorf("text mode must audit too (the log write happens on the verdict path): %d events", len(events))
	}
}

// ---- batch mode: one event per judged line, including malformed ------------

func TestAuditBatchOneEventPerJudgedLine(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "\"go test ./...\"\n\"kubectl apply -f deploy.yaml\"\nnot-json\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--batch", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (aggregated: one line denies)", code)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 3 {
		t.Fatalf("audit log holds %d events, want 3 (one per judged line, malformed included)", len(events))
	}
	if events[0]["decision"] != "allow" || events[0]["exit_code"] != float64(0) {
		t.Errorf("line 1 event wrong: %v", events[0])
	}
	if events[0]["cmd_sha256"] != audit.Fingerprint("go test ./...") {
		t.Errorf("line 1 must fingerprint the judged command line: %v", events[0]["cmd_sha256"])
	}
	if events[1]["decision"] != "deny" || events[1]["error_code"] != "guard_violations" {
		t.Errorf("line 2 event wrong: %v", events[1])
	}
	if events[1]["cmd_sha256"] != audit.Fingerprint("kubectl apply -f deploy.yaml") {
		t.Errorf("line 2 must fingerprint the judged command line: %v", events[1]["cmd_sha256"])
	}
	// The malformed line fails closed and is audited: the fingerprint is of
	// the exact raw input line.
	if events[2]["decision"] != "deny" || events[2]["error_code"] != "guard_unreadable_input" {
		t.Errorf("line 3 (malformed) event wrong: %v", events[2])
	}
	if events[2]["cmd_sha256"] != audit.Fingerprint("not-json") {
		t.Errorf("malformed line must fingerprint the exact raw line: %v", events[2]["cmd_sha256"])
	}
}

func TestAuditBatchMalformedVariantsEachGetAnEvent(t *testing.T) {
	stateDir := auditRepo(t)
	// An empty line, a JSON number and a JSON object all fail closed.
	feedStdin(t, "\n42\n{\"a\":1}\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--batch", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5", code)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 3 {
		t.Fatalf("audit log holds %d events, want 3", len(events))
	}
	for i, ev := range events {
		if ev["decision"] != "deny" || ev["error_code"] != "guard_unreadable_input" {
			t.Errorf("event %d must fail closed: %v", i, ev)
		}
	}
}

// ---- no secrets in clear ----------------------------------------------------

func TestAuditNeverLogsRawCommandText(t *testing.T) {
	stateDir := auditRepo(t)
	secret := "sk-secret-token-123"
	feedStdin(t, "curl -H \"Authorization: Bearer "+secret+"\" https://example.com\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (allow)", code)
	}
	raw := readAuditRaw(t, stateDir)
	for _, forbidden := range []string{secret, "Bearer", "Authorization", "curl", "https://example.com"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("audit log must never carry raw command text, found %q in:\n%s", forbidden, raw)
		}
	}
}

func TestAuditDenyEventCarriesNoInputText(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "cat secrets/token.txt\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (deny_paths)", code)
	}
	raw := readAuditRaw(t, stateDir)
	for _, forbidden := range []string{"secrets/token.txt", "token.txt"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("deny event must not carry the judged input text, found %q in:\n%s", forbidden, raw)
		}
	}
}

// ---- fail-open: an audit-write failure never changes the verdict ------------

func TestAuditWriteFailureKeepsVerdictAndWarnsOnStderr(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditTestManifest)
	t.Chdir(repo)
	// The state dir path sits under a regular file: MkdirAll fails, so every
	// audit write fails. The verdict and exit code must not move.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_STATE_DIR", filepath.Join(blocker, "state"))

	// Allow path: exit 0, envelope unchanged, warning on stderr.
	feedStdin(t, "go test ./...\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (audit failure must not change the verdict)", code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout must remain exactly one faust/v1 envelope: %v", err)
	}
	if doc["ok"] != true {
		t.Errorf("envelope must stay the allow verdict: %v", doc)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}

	// Deny path: exit 5, envelope unchanged, warning on stderr.
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, stderr = runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (audit failure must not change the verdict)", code)
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout must remain exactly one faust/v1 envelope: %v", err)
	}
	if doc["ok"] != false {
		t.Errorf("envelope must stay the deny verdict: %v", doc)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
}

// ---- scope: only the pre-tool verdict paths audit ---------------------------

func TestAuditNotWrittenForPrePushShorthand(t *testing.T) {
	stateDir := auditRepo(t)
	// --stage pre-push (--stdin mode) is out of scope for this unit: the
	// audit log covers the pre-tool verdicts only.
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-push", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (advisory deny)", code)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "audit.jsonl")); !os.IsNotExist(err) {
		t.Errorf("pre-push shorthand must not write audit events (out of scope for U3): %v", err)
	}
}

func TestAuditNotWrittenForPreCommitShorthand(t *testing.T) {
	stateDir := auditRepo(t)
	// --stage pre-commit (auto-selects --paths) is out of scope for this
	// unit too: the audit log covers the pre-tool verdicts only (SPEC §8.7).
	feedStdin(t, "src/main.go\n")
	code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-commit", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (advisory allow)", code)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "audit.jsonl")); !os.IsNotExist(err) {
		t.Errorf("pre-commit shorthand must not write audit events (out of scope for U3): %v", err)
	}
}
