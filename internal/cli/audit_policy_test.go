package cli

// Behavior-level tests of the configurable audit policy (audit priority 3,
// SPEC §8.7/§10.17): the additive manifest member audit.policy with the two
// documented values. fail_open (the DEFAULT, byte-identical to absent) keeps
// the current behavior — an audit-write failure warns on stderr and never
// changes the verdict or its exit code. fail_closed aborts the operation on
// an audit-write failure and exits 4 (external_failure): the six-code
// contract already assigns 4 to a failed invoked operation, and the audit
// write is failed I/O on the machine state dir — no new exit code, no new
// envelope code. The hash chain (prev_sha256 tail field) is verified across
// real CLI invocations.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
)

const auditPolicyRepoManifest = `version: 1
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

const auditPolicyFailClosedManifest = auditPolicyRepoManifest + `audit:
  policy: fail_closed
`

const auditPolicyFailOpenManifest = auditPolicyRepoManifest + `audit:
  policy: fail_open
`

const auditPolicyMemoryManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
memory:
  backend: file
`

const auditPolicyMemoryFailClosedManifest = auditPolicyMemoryManifest + `audit:
  policy: fail_closed
`

// blockAuditWrites points FAUST_STATE_DIR under a regular file: every audit
// write fails (MkdirAll cannot create a dir under a file). It returns the
// state dir path the CLI will try to use.
func blockAuditWrites(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(blocker, "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	return stateDir
}

// ---- fail_open is the default and the explicit value: current behavior -------

func TestAuditPolicyAbsentKeepsFailOpenBehavior(t *testing.T) {
	auditRepo(t) // no audit section: the default
	feedStdin(t, "go test ./...\n")
	// Re-point the state dir at an unwritable path AFTER auditRepo set it up.
	blockAuditWrites(t)
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (absent audit.policy is fail_open: the verdict stands)", code)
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
}

func TestAuditPolicyFailOpenExplicitKeepsVerdict(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyFailOpenManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (fail_open: the deny verdict stands)", code)
	}
	var doc map[string]any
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

// ---- fail_closed: an audit-write failure aborts with exit 4 -------------------

func TestAuditPolicyFailClosedAbortsAllowWithExit4(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyFailClosedManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	feedStdin(t, "go test ./...\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (fail_closed: the audit-write failure aborts the operation)", code)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("fail_closed abort must not serve a verdict envelope, got stdout:\n%s", stdout)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
	if !strings.Contains(stderr, "fail_closed") {
		t.Errorf("the warning must name the policy that aborted the operation:\n%s", stderr)
	}
}

func TestAuditPolicyFailClosedAbortsDenyWithExit4(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyFailClosedManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (fail_closed aborts even a deny verdict)", code)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("fail_closed abort must not serve a verdict envelope, got stdout:\n%s", stdout)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
}

func TestAuditPolicyFailClosedBatchAbortsAtTheFailingLine(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyFailClosedManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	feedStdin(t, "\"go test ./...\"\n\"kubectl apply -f deploy.yaml\"\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--batch", "--json")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (fail_closed aborts the batch at the failing audit write)", code)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("fail_closed batch abort must not serve verdict envelopes, got stdout:\n%s", stdout)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
}

func TestAuditPolicyFailClosedTextModeAborts(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyFailClosedManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	feedStdin(t, "go test ./...\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (fail_closed aborts in text mode too)", code)
	}
	if strings.TrimSpace(stdout) != "" {
		t.Errorf("fail_closed abort must not serve a verdict, got stdout:\n%s", stdout)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
}

func TestAuditPolicyFailClosedSuccessfulWriteServesTheVerdict(t *testing.T) {
	stateDir := auditRepo(t)
	// fail_closed with a WRITABLE state dir: the verdict is served as usual
	// and the event carries the chain tail.
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyFailClosedManifest)
	t.Chdir(repo)
	t.Setenv("FAUST_STATE_DIR", stateDir)
	feedStdin(t, "go test ./...\n")
	code, stdout, stderr := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (a successful audit write changes nothing)\nstderr:\n%s", code, stderr)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout must be exactly one faust/v1 envelope: %v", err)
	}
	if doc["ok"] != true {
		t.Errorf("envelope must be the allow verdict: %v", doc)
	}
	if stderr != "" {
		t.Errorf("stderr must be silent on a successful audit write: %q", stderr)
	}
	events := readAuditLines(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("audit log holds %d events, want 1", len(events))
	}
}

// ---- fail_closed on the execution surface: the exit-5 refusal aborts with 4 ---

func TestAuditPolicyFailClosedExecutionRefusalAbortsWithExit4(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyMemoryFailClosedManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	// No grant: memory put refuses with exit 5 — and the refusal is audited.
	// Under fail_closed the failed audit write aborts the operation with 4.
	code, stdout, stderr := runCLIWithStderr(t, "memory", "put", "k", "v")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (fail_closed: the audited refusal's failed write aborts with external_failure)\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
}

func TestAuditPolicyAbsentExecutionRefusalKeepsExit5(t *testing.T) {
	// PRESERVE: without the audit section (fail_open default), the audited
	// exit-5 refusal keeps its exit code and only warns.
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditPolicyMemoryManifest)
	t.Chdir(repo)
	blockAuditWrites(t)
	code, _, stderr := runCLIWithStderr(t, "memory", "put", "k", "v")
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (fail_open: the refusal verdict stands)", code)
	}
	if !strings.Contains(stderr, "audit log write failed") {
		t.Errorf("an audit-write failure must warn on stderr:\n%s", stderr)
	}
}

// ---- strict decode: an unknown policy value is exit 2 --------------------------

func TestAuditPolicyUnknownValueExits2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(auditPolicyFailClosedManifest, "fail_closed", "fail-open", 1))
	t.Chdir(repo)
	code, stdout := runCLI(t, "validate", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (an unknown audit.policy value is config_invalid)", code)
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
		if vm["code"] == "invalid_enum" && vm["field"] == "audit.policy" {
			found = true
		}
	}
	if !found {
		t.Fatalf("violations must carry invalid_enum at audit.policy: %s", stdout)
	}
}

// ---- the hash chain verifies across real CLI invocations -----------------------

func TestAuditChainVerifiesAcrossCLIInvocations(t *testing.T) {
	stateDir := auditRepo(t)
	feedStdin(t, "go test ./...\n")
	if code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json"); code != 0 {
		t.Fatalf("first guard exit = %d, want 0", code)
	}
	feedStdin(t, "kubectl apply -f deploy.yaml\n")
	if code, _, _ := runCLIWithStderr(t, "guard", "--stage", "pre-tool", "--json"); code != 5 {
		t.Fatalf("second guard exit = %d, want 5", code)
	}
	// The log written by two real invocations must verify: every event's
	// prev_sha256 is the digest of the serialized form of the event before
	// it, and the first event carries no prev.
	raw := readAuditRaw(t, stateDir)
	text := strings.TrimSuffix(raw, "\n")
	lines := strings.Split(text, "\n")
	if len(lines) != 2 {
		t.Fatalf("audit log holds %d lines, want 2", len(lines))
	}
	if err := audit.VerifyChain(lines); err != nil {
		t.Fatalf("VerifyChain over the CLI-written log must hold: %v", err)
	}
	// The chain head carries no prev; the second event links to the first.
	var first, second map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if _, present := first["prev_sha256"]; present {
		t.Errorf("the chain head must carry no prev_sha256: %v", first)
	}
	if second["prev_sha256"] != audit.ChainDigest([]byte(lines[0])) {
		t.Errorf("event 2 prev_sha256 = %v, want the digest of event 1", second["prev_sha256"])
	}
}
