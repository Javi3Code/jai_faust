package main

// Tests for T44/S11: check_input per service (improvement 5 from L26 —
// closes false success where jai_faust itself executes a command that exits 0
// without performing the requested action when input is closed).
//
// check_input is an optional boolean field on service declarations. When
// true, jai_faust verifies the service ACTED (produced at least one byte on
// stdout or stderr since spawn) before reporting ready. The concrete
// mechanism is an output-liveness probe: require the service's stdout/stderr
// log files to have received at least 1 byte within the readiness window.
// Absent or false → behavior byte-identical to today (PRESERVE).
//
// Hermetic: t.TempDir, env overrides, real short-lived processes only.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// checkInputManifest: service with check_input:true + a command that writes
// to stdout before blocking. The log probe matches the written line, so the
// service becomes ready when both the output-liveness gate and the declared
// probe succeed.
const checkInputPassManifest = `version: 1
name: demo
short: demo
purpose: check_input pass test.
path: "."
services:
  - name: talker
    cmd: echo READY-check; sleep 60
    readiness:
      log:
        pattern: READY-check
    check_input: true
    stop:
      signal: SIGTERM
      timeout_s: 2
`

// checkInputSilentManifest: service with check_input:true + a command that
// never writes to stdout or stderr. The output-liveness gate must prevent
// readiness even if the declared probe somehow passes.
const checkInputSilentManifest = `version: 1
name: demo
short: demo
purpose: check_input silent test.
path: "."
services:
  - name: silent
    cmd: echo $$ > %s; sleep 30
    readiness:
      log:
        pattern: NEVER-MATCHES
    check_input: true
    stop:
      signal: SIGTERM
      timeout_s: 2
`

// checkInputAbsentManifest: service without check_input — existing behavior
// must be unchanged (PRESERVE: no regression when the field is absent).
const checkInputAbsentManifest = `version: 1
name: demo
short: demo
purpose: check_input absent test.
path: "."
services:
  - name: normal
    cmd: echo READY-normal; sleep 60
    readiness:
      log:
        pattern: READY-normal
    stop:
      signal: SIGTERM
      timeout_s: 2
`

// ── validate: accepts check_input:true ──────────────────────────────────────

func TestValidateCheckInputTrueOK(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, checkInputPassManifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("validate with check_input:true exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: OK\n")
	}
}

// ── validate: accepts check_input:false ─────────────────────────────────────

func TestValidateCheckInputFalseOK(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(checkInputPassManifest, "check_input: true", "check_input: false", 1)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("validate with check_input:false exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
}

// ── validate: rejects unknown nested field under service ─────────────────────

func TestValidateServiceUnknownNestedFieldExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: unknown nested field test.
path: "."
services:
  - name: s
    cmd: echo hi
    readiness:
      log:
        pattern: hi
    check_input: true
    bogus_field: value
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate with unknown nested field exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout must contain unknown_field: %q", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
}

// ── validate: rejects non-boolean check_input ────────────────────────────────

func TestValidateCheckInputNonBoolExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(checkInputPassManifest, "check_input: true", "check_input: 42", 1)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate with check_input:42 exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "decode_error") && !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout must contain decode_error or unknown_field: %q", r.stdout)
	}
}

// ── up: check_input:true + command writes stdout → exit 0, ready ───────────

func TestUpCheckInputTrueActingServiceExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, checkInputPassManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("up with check_input:true (acting service) exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	data := envelopeData(t, r)
	svcs, _ := data["services"].([]any)
	if len(svcs) != 1 {
		t.Fatalf("expected 1 service, got %v", data["services"])
	}
	svc, _ := svcs[0].(map[string]any)
	if svc["action"] != "started" {
		t.Fatalf("action = %v, want started: %v", svc["action"], svc)
	}
	pid := svc["pid"].(float64)
	if pid <= 0 {
		t.Fatalf("pid must be > 0: %v", svc)
	}
	if !pidAlive(int(pid)) {
		t.Fatalf("process %d not alive after up", int(pid))
	}
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// pidfile exists
	if got := pidFiles(t, env); len(got) != 1 {
		t.Fatalf("expected 1 pidfile, got %v", got)
	}

	// status reports ready with probe type log
	rs := runIn(t, bin, repo, env, "status", "--json")
	if rs.exit != 0 {
		t.Fatalf("status exit = %d (stdout: %q)", rs.exit, rs.stdout)
	}
	ssvc := envelopeData(t, rs)["services"].([]any)[0].(map[string]any)
	if ssvc["state"] != "ready" {
		t.Fatalf("status state = %v, want ready: %v", ssvc["state"], ssvc)
	}
	probe, _ := ssvc["probe"].(map[string]any)
	if probe == nil || probe["ready"] != true {
		t.Fatalf("status probe wrong: %v", ssvc["probe"])
	}
}

// ── up: check_input:true + silent command → exit 4, child killed, no orphan ─

func TestUpCheckInputTrueSilentServiceExit4NoOrphan(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	manifest := fmt.Sprintf(checkInputSilentManifest, pidFile)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--timeout", "2", "--json")
	if r.exit != 4 {
		t.Fatalf("up with check_input:true (silent service) exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error code wrong: %v", envDoc["error"])
	}
	if errObj["retryable"] != true {
		t.Fatalf("error.retryable must be true for check_input timeout: %v", envDoc["error"])
	}

	// No orphan: the child wrote its pid, and it must be dead.
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("child never wrote its pid file: %v", err)
	}
	var pid int
	fmt.Sscanf(string(data), "%d", &pid)
	waitFor(t, func() bool { return !pidAlive(pid) }, "silent check_input child must be killed (no orphan)")

	// pidfile removed (no orphan left behind)
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("failed check_input up must leave no pidfile, got %v", got)
	}
}

// ── up: check_input:true timeout message mentions check_input ────────────────

func TestUpCheckInputTimeoutMessage(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	manifest := fmt.Sprintf(checkInputSilentManifest, pidFile)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--timeout", "2", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4", r.exit)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "check_input") && !strings.Contains(msg, "no output") {
		t.Fatalf("error message must mention check_input or no output: %q", msg)
	}
	// Cleanup: child should already be dead from the previous test's kill,
	// but ensure no lingering process.
	t.Cleanup(func() {
		if data, err := os.ReadFile(pidFile); err == nil {
			var pid int
			fmt.Sscanf(string(data), "%d", &pid)
			if pidAlive(pid) {
				syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})
}

// ── up: absent check_input → existing behavior unchanged (PRESERVE) ─────────

func TestUpCheckInputAbsentUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, checkInputAbsentManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("up without check_input exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	svc := data["services"].([]any)[0].(map[string]any)
	if svc["action"] != "started" {
		t.Fatalf("action = %v, want started", svc["action"])
	}
	pid := svc["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// status reports ready (same as without check_input)
	rs := runIn(t, bin, repo, env, "status", "--json")
	ssvc := envelopeData(t, rs)["services"].([]any)[0].(map[string]any)
	if ssvc["state"] != "ready" {
		t.Fatalf("state = %v, want ready", ssvc["state"])
	}
}

// ── up: check_input:false → existing behavior unchanged (PRESERVE) ──────────

func TestUpCheckInputFalseUnchanged(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(checkInputPassManifest, "check_input: true", "check_input: false", 1)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("up with check_input:false exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	svc := data["services"].([]any)[0].(map[string]any)
	if svc["action"] != "started" {
		t.Fatalf("action = %v, want started", svc["action"])
	}
	pid := svc["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })
}

// ── idempotency: up→down→up deterministic ──────────────────────────────────

func TestCheckInputIdempotentUpDownUp(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, checkInputPassManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	// First up
	up1 := runIn(t, bin, repo, env, "up", "--all", "--json")
	if up1.exit != 0 {
		t.Fatalf("first up exit = %d (stdout: %q)", up1.exit, up1.stdout)
	}
	pid1 := envelopeData(t, up1)["services"].([]any)[0].(map[string]any)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })

	// Down
	down := runIn(t, bin, repo, env, "down", "--all", "--json")
	if down.exit != 0 {
		t.Fatalf("down exit = %d (stdout: %q)", down.exit, down.stdout)
	}
	waitFor(t, func() bool { return !pidAlive(int(pid1)) }, "service must be dead after down")

	// Second up: new pid, deterministic envelope shape
	up2 := runIn(t, bin, repo, env, "up", "--all", "--json")
	if up2.exit != 0 {
		t.Fatalf("second up exit = %d (stdout: %q)", up2.exit, up2.stdout)
	}
	pid2 := envelopeData(t, up2)["services"].([]any)[0].(map[string]any)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid2), syscall.SIGKILL) })
	if pid2 == pid1 {
		t.Fatalf("second up must produce a new pid (old one was stopped)")
	}
	if got := pidFiles(t, env); len(got) != 1 {
		t.Fatalf("expected exactly 1 pidfile after up-down-up, got %v", got)
	}
}

// ── --json valid on all paths ───────────────────────────────────────────────

func TestCheckInputJSONValidOnAllPaths(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, checkInputPassManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	// Success path
	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("success path stdout not JSON: %q", r.stdout)
	}
	pid := envelopeData(t, r)["services"].([]any)[0].(map[string]any)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// Status path
	rs := runIn(t, bin, repo, env, "status", "--json")
	if !json.Valid([]byte(rs.stdout)) {
		t.Fatalf("status path stdout not JSON: %q", rs.stdout)
	}

	// Down path
	rd := runIn(t, bin, repo, env, "down", "--all", "--json")
	if !json.Valid([]byte(rd.stdout)) {
		t.Fatalf("down path stdout not JSON: %q", rd.stdout)
	}
}

// ── --json pipe to python3 json.tool ────────────────────────────────────────

func TestCheckInputPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	repo := fixtureRepo(t, checkInputPassManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	faustCmd := exec.Command(bin, "up", "--all", "--json")
	faustCmd.Dir = repo
	faustCmd.Env = env
	outPipe, err := faustCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := faustCmd.Start(); err != nil {
		t.Fatal(err)
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = outPipe
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	runErr := py.Run()
	if err := faustCmd.Wait(); err != nil {
		t.Fatalf("jai_faust exited: %v", err)
	}
	if runErr != nil {
		t.Fatalf("python3 -m json.tool failed: %v\n%s", runErr, pyErr.String())
	}
	if !strings.Contains(pyOut.String(), `"schema": "faust/v1"`) {
		t.Fatalf("json.tool output unexpected: %q", pyOut.String())
	}
	// Cleanup: kill the service we just started.
	if pfs := pidFiles(t, env); len(pfs) > 0 {
		// Read the pidfile to get the pid
		pidPath := filepath.Join(stateDirOf(env), "services", pfs[0])
		if data, err := os.ReadFile(pidPath); err == nil {
			var pf struct {
				PID int `json:"pid"`
			}
			json.Unmarshal(data, &pf)
			if pf.PID > 0 && pidAlive(pf.PID) {
				syscall.Kill(pf.PID, syscall.SIGKILL)
			}
		}
	}
}

// ── schema --json: check_input documented in services properties ────────────

func TestSchemaCheckInputDocumented(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema exit = %d", r.exit)
	}
	data, ok := envelopeData(t, r)["manifest_schema"].(map[string]any)
	if !ok {
		t.Fatal("manifest_schema missing")
	}
	svcs, _ := data["properties"].(map[string]any)["services"].(map[string]any)
	if svcs == nil {
		t.Fatal("services schema missing")
	}
	items, _ := svcs["items"].(map[string]any)
	if items == nil {
		t.Fatal("services items schema missing")
	}
	props, _ := items["properties"].(map[string]any)
	if props == nil {
		t.Fatal("services properties missing")
	}
	ci, ok := props["check_input"]
	if !ok {
		t.Fatal("check_input must be documented in services schema")
	}
	ciMap, _ := ci.(map[string]any)
	if ciMap == nil || ciMap["type"] != "boolean" {
		t.Fatalf("check_input schema wrong: %v", ci)
	}
}

// ── schema --json: new violation codes registered ───────────────────────────

func TestSchemaViolationCodesRegistered(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema exit = %d", r.exit)
	}
	data, ok := envelopeData(t, r)["error_codes"].(map[string]any)
	if !ok {
		t.Fatal("error_codes missing")
	}
	violations, _ := data["violations"].(map[string]any)
	if violations == nil {
		t.Fatal("violations registry missing")
	}
	for _, code := range []string{
		"check_input_timeout",
		"registry_signature_invalid",
		"registry_signature_mismatch",
	} {
		if _, ok := violations[code]; !ok {
			t.Fatalf("violation code %q must be registered, got %v", code, violations)
		}
	}
}

// ── status: check_input service reports which probe decided ─────────────────

func TestStatusCheckInputReportsProbe(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, checkInputPassManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	// Start the service
	up := runIn(t, bin, repo, env, "up", "--all", "--json")
	if up.exit != 0 {
		t.Fatalf("up exit = %d", up.exit)
	}
	pid := envelopeData(t, up)["services"].([]any)[0].(map[string]any)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// Status must report the probe that decided
	rs := runIn(t, bin, repo, env, "status", "--json")
	if rs.exit != 0 {
		t.Fatalf("status exit = %d", rs.exit)
	}
	ssvc := envelopeData(t, rs)["services"].([]any)[0].(map[string]any)
	if ssvc["state"] != "ready" {
		t.Fatalf("state = %v, want ready", ssvc["state"])
	}
	probe, _ := ssvc["probe"].(map[string]any)
	if probe == nil {
		t.Fatal("probe must be present in status")
	}
	if probe["type"] != "log" {
		t.Fatalf("probe type = %v, want log", probe["type"])
	}
}
