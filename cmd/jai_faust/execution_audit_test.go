package main

// U6 execution-audit tests (human decision 2026-12-22, "Extender el audit
// log"): the automatic run-receipt is an event in the EXISTING append-only
// audit stream (internal/audit, U3, SPEC §8.7) — not a new file and not a
// new faust-receipt.json. One "execution" event per grant-gated execution
// invocation, appended AFTER the verdict is decided so the recorded verdict
// is the real one — including exit-5 refusals (capability id + fingerprint +
// verdict not_granted).
//
// The rules pinned here:
//   - after a granted `memory put`, the audit file holds one execution event
//     with the right capability id, the fingerprint EQUAL to the gate's (the
//     fingerprint the ungranted refusal envelope carries), verdict "0" and
//     grant_state "granted";
//   - after an ungranted `acp connect`, one event with verdict "not_granted",
//     grant_state "none", and the command exits 5;
//   - an ungranted `memory put` refusal is audited too (verdict
//     "not_granted");
//   - a granted `launch` records one event for the agents/<name> capability;
//   - fail-open: an audit-write failure (unwritable state dir) never changes
//     the command's verdict or exit code — the command still prints its
//     envelope and exits with its own code, warning on stderr;
//   - --dry-run performs no write of any kind: no audit event — put serves
//     would_write, get/list serve would_read (no grant check, no read, no
//     event);
//   - the audit stream is a side file, never stdout (--json faces unchanged:
//     stdout stays exactly one faust/v1 envelope);
//   - the U3 pre-commit shorthand pin (no audit events) is untouched — it
//     lives in internal/cli/audit_test.go and must keep passing.
//
// Hermetic: every test gets its own HOME, config dir and state dir.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// readExecutionAudit reads <stateDir>/audit.jsonl and returns one decoded
// event per line.
func readExecutionAudit(t *testing.T, stateDir string) []map[string]any {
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

// envWithStateDir returns env with FAUST_STATE_DIR replaced by dir.
func envWithStateDir(env []string, dir string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, e := range env {
		if strings.HasPrefix(e, "FAUST_STATE_DIR=") {
			out = append(out, "FAUST_STATE_DIR="+dir)
			replaced = true
			continue
		}
		out = append(out, e)
	}
	if !replaced {
		out = append(out, "FAUST_STATE_DIR="+dir)
	}
	return out
}

// ---- granted memory put: one execution event, fingerprint equal to the gate's

func TestExecutionAuditGrantedMemoryPutRecordsOneEvent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))

	// Phase A: the ungranted refusal. The envelope carries the gate's
	// fingerprint (error.details.fingerprint) — the reference the audit event
	// must equal — and the refusal is audited too (verdict not_granted).
	envA := runtimeEnv(t)
	r := runIn(t, bin, repo, envA, "memory", "put", "k", "v", "--json")
	if r.exit != 5 {
		t.Fatalf("ungranted put exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("refusal stdout is not one JSON document: %v", err)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil {
		t.Fatalf("refusal envelope carries no error object: %q", r.stdout)
	}
	details, _ := errObj["details"].(map[string]any)
	gateFP, _ := details["fingerprint"].(string)
	if gateFP == "" {
		t.Fatalf("refusal details must carry the gate fingerprint: %q", r.stdout)
	}
	eventsA := readExecutionAudit(t, stateDirOf(envA))
	if len(eventsA) != 1 {
		t.Fatalf("the exit-5 refusal must be audited too: audit log holds %d events, want 1", len(eventsA))
	}
	if eventsA[0]["kind"] != "execution" || eventsA[0]["verdict"] != "not_granted" || eventsA[0]["grant_state"] != "none" {
		t.Errorf("refusal event wrong: %v", eventsA[0])
	}
	if eventsA[0]["fingerprint"] != gateFP {
		t.Errorf("refusal event fingerprint = %v, want the gate's %v", eventsA[0]["fingerprint"], gateFP)
	}

	// Phase B: a fresh state dir, the grant, then the granted put: exactly
	// one execution event with the right capability id, the fingerprint equal
	// to the gate's, verdict "0" and grant_state "granted".
	envB := envWithStateDir(envA, filepath.Join(t.TempDir(), "state"))
	memoryGrant(t, bin, repo, envB, "memory/file")
	r = runIn(t, bin, repo, envB, "memory", "put", "k", "v", "--json")
	if r.exit != 0 {
		t.Fatalf("granted put exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	// --json face unchanged: stdout is exactly one faust/v1 envelope.
	var putDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &putDoc); err != nil {
		t.Fatalf("granted put stdout is not one JSON document: %v", err)
	}
	if putDoc["ok"] != true {
		t.Errorf("granted put envelope must stay ok:true: %v", putDoc)
	}
	events := readExecutionAudit(t, stateDirOf(envB))
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1 (one event per invocation)", len(events))
	}
	ev := events[0]
	if ev["kind"] != "execution" {
		t.Errorf("kind = %v, want execution", ev["kind"])
	}
	if ev["command"] != "memory put" {
		t.Errorf("command = %v, want %q", ev["command"], "memory put")
	}
	if ev["capability"] != "memory/file" {
		t.Errorf("capability = %v, want memory/file", ev["capability"])
	}
	if ev["fingerprint"] != gateFP {
		t.Errorf("fingerprint = %v, want the gate's %v", ev["fingerprint"], gateFP)
	}
	if ev["verdict"] != "0" {
		t.Errorf("verdict = %v, want \"0\" (the exit code the command served)", ev["verdict"])
	}
	if ev["grant_state"] != "granted" {
		t.Errorf("grant_state = %v, want granted", ev["grant_state"])
	}
	ts, _ := ev["ts"].(string)
	if _, err := time.Parse(time.RFC3339, ts); err != nil {
		t.Errorf("ts = %v is not UTC RFC3339: %v", ts, err)
	}
}

// ---- ungranted acp connect: one event, verdict not_granted, exit 5 ---------

func TestExecutionAuditUngrantedAcpConnectRecordsNotGranted(t *testing.T) {
	bin := faustBin(t)
	// A discard port: the grant gate refuses BEFORE any network call, so no
	// server is needed — the test pins that the refusal is audited.
	endpoint := "http://127.0.0.1:9"
	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %s\n", endpoint)))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 5 {
		t.Fatalf("ungranted acp connect exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	events := readExecutionAudit(t, stateDirOf(env))
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	ev := events[0]
	if ev["kind"] != "execution" {
		t.Errorf("kind = %v, want execution", ev["kind"])
	}
	if ev["command"] != "acp connect" {
		t.Errorf("command = %v, want %q", ev["command"], "acp connect")
	}
	wantCap := "acp/" + acpEndpointHash(endpoint)
	if ev["capability"] != wantCap {
		t.Errorf("capability = %v, want %v", ev["capability"], wantCap)
	}
	fp, _ := ev["fingerprint"].(string)
	if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Errorf("fingerprint = %v, want the sha256-prefixed capability fingerprint", fp)
	}
	if ev["verdict"] != "not_granted" {
		t.Errorf("verdict = %v, want not_granted", ev["verdict"])
	}
	if ev["grant_state"] != "none" {
		t.Errorf("grant_state = %v, want none", ev["grant_state"])
	}
}

// ---- granted launch: one event for the agents/<name> capability -----------

func TestExecutionAuditGrantedLaunchRecordsOneEvent(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if r.exit != 0 {
		t.Fatalf("launch exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	pid, _ := data["pid"].(float64)
	if pid > 0 {
		t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })
	}
	capFP, _ := data["fingerprint"].(string)
	if capFP == "" {
		t.Fatalf("launch envelope must carry the capability fingerprint: %v", data)
	}
	events := readExecutionAudit(t, stateDirOf(env))
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
	ev := events[0]
	if ev["kind"] != "execution" || ev["command"] != "launch" {
		t.Errorf("event wrong: %v", ev)
	}
	if ev["capability"] != "agents/worker" {
		t.Errorf("capability = %v, want agents/worker", ev["capability"])
	}
	if ev["fingerprint"] != capFP {
		t.Errorf("fingerprint = %v, want the launch capability fingerprint %v", ev["fingerprint"], capFP)
	}
	if ev["verdict"] != "0" || ev["grant_state"] != "granted" {
		t.Errorf("verdict/grant_state wrong: %v", ev)
	}
}

// ---- fail-open: an audit-write failure never changes the verdict ----------

func TestExecutionAuditWriteFailureKeepsVerdictAndWarns(t *testing.T) {
	bin := faustBin(t)
	// The memory store lives OUTSIDE the state dir (the declared endpoint),
	// so the blocked state dir fails ONLY the audit write.
	store := filepath.Join(t.TempDir(), "memstore")
	repo := fixtureRepo(t, memoryManifest(t, fmt.Sprintf("memory:\n  backend: file\n  endpoint: %s\n", store)))
	env := runtimeEnv(t)
	// The state dir path sits under a regular file: MkdirAll fails, so every
	// audit write fails. The verdict and exit code must not move.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	env = envWithStateDir(env, filepath.Join(blocker, "state"))
	memoryGrant(t, bin, repo, env, "memory/file")

	r := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--json")
	if r.exit != 0 {
		t.Fatalf("audit failure must not change the verdict: exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatalf("stdout must remain exactly one faust/v1 envelope: %v", err)
	}
	if doc["ok"] != true {
		t.Errorf("envelope must stay the granted verdict: %v", doc)
	}
	if !strings.Contains(r.stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", r.stderr)
	}
}

// ---- --dry-run performs no write of any kind: no audit event ---------------

func TestExecutionAuditNotWrittenForDryRun(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "memory", "put", "k", "v", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run put exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "audit.jsonl")); !os.IsNotExist(err) {
		t.Errorf("--dry-run performs no write of any kind, the audit event included: %v", err)
	}
}

// ---- --dry-run on get/list: would_read, no grant check, no audit event ------
//
// F1 of the 61c6eab verification: get and list must follow the put dry-run
// pattern exactly — an ungranted `memory get k --dry-run` exits 0 with the
// would_read envelope (no exit-5 refusal, no audit event), and a granted
// `memory list --dry-run` likewise performs no read and appends no event.

func TestExecutionAuditNotWrittenForDryRunGetList(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, memoryManifest(t, "memory:\n  backend: file\n"))

	// Ungranted `memory get k --dry-run`: exit 0 with the would_read envelope
	// — no grant check (no exit-5 refusal), no read and no audit event.
	envA := runtimeEnv(t)
	r := runIn(t, bin, repo, envA, "memory", "get", "k", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("ungranted dry-run get exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["action"] != "would_read" || data["key"] != "k" || data["dry_run"] != true {
		t.Fatalf("dry-run get data wrong: %v", data)
	}
	if _, err := os.Stat(filepath.Join(stateDirOf(envA), "audit.jsonl")); !os.IsNotExist(err) {
		t.Errorf("--dry-run performs no write of any kind, the audit event included: %v", err)
	}
	if _, err := os.Stat(filepath.Join(stateDirOf(envA), "memory")); !os.IsNotExist(err) {
		t.Errorf("--dry-run get must perform no read: the store must not exist: %v", err)
	}

	// Granted `memory list --dry-run`: exit 0 with the would_read envelope
	// and no audit event.
	envB := envWithStateDir(envA, filepath.Join(t.TempDir(), "state"))
	memoryGrant(t, bin, repo, envB, "memory/file")
	r = runIn(t, bin, repo, envB, "memory", "list", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("granted dry-run list exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data = envelopeData(t, r)
	if data["action"] != "would_read" || data["key"] != "list" || data["dry_run"] != true {
		t.Fatalf("dry-run list data wrong: %v", data)
	}
	if _, err := os.Stat(filepath.Join(stateDirOf(envB), "audit.jsonl")); !os.IsNotExist(err) {
		t.Errorf("--dry-run performs no write of any kind, the audit event included: %v", err)
	}
}
