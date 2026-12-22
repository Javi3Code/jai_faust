package main

// Runtime command tests (T34/S10): jai_faust up, jai_faust down, jai_faust status.
// Hermetic: every test gets its own HOME, config dir and state dir, so the
// real machine state is never touched. Real processes are spawned only
// through the manifest's own cmd strings (sh exists per invariant 11);
// pid liveness is verified with kill -0 from the test process.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const runtimeManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust runtime tests.
path: "."
services:
  - name: greeter
    cmd: echo READY-runtime; sleep 60
    readiness:
      log:
        pattern: READY-runtime
    stop:
      signal: SIGTERM
      timeout_s: 2
`

// runtimeEnv builds a hermetic environment once per test so consecutive
// invocations share the same state dir (unlike hermeticEnv, which builds a
// fresh temp home on every call).
func runtimeEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "FAUST_") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		"HOME="+home,
		"FAUST_CONFIG_DIR="+cfg,
		"FAUST_STATE_DIR="+filepath.Join(home, "state"),
	)
}

func stateDirOf(env []string) string {
	for _, e := range env {
		if strings.HasPrefix(e, "FAUST_STATE_DIR=") {
			return strings.TrimPrefix(e, "FAUST_STATE_DIR=")
		}
	}
	return ""
}

func runIn(t *testing.T, bin, dir string, env []string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}

func waitFor(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("condition never met: %s", msg)
}

func pidFiles(t *testing.T, env []string) []string {
	t.Helper()
	dir := filepath.Join(stateDirOf(env), "services")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".pid") {
			out = append(out, e.Name())
		}
	}
	return out
}

func envelopeData(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	data, _ := env["data"].(map[string]any)
	return data
}

// ---- up: start, readiness, pidfile ---------------------------------------

func TestUpStartsServiceReadyAndWritesPidfile(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("up exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	svcs, _ := data["services"].([]any)
	if len(svcs) != 1 {
		t.Fatalf("expected 1 service in data, got %v", data["services"])
	}
	svc, _ := svcs[0].(map[string]any)
	if svc["name"] != "greeter" || svc["action"] != "started" {
		t.Fatalf("service entry wrong: %v", svc)
	}
	pid := svc["pid"].(float64)
	if pid <= 0 {
		t.Fatalf("pid must be > 0: %v", svc)
	}
	if !pidAlive(int(pid)) {
		t.Fatalf("process %d not alive after up", int(pid))
	}
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// pidfile exists in the state dir.
	pfs := pidFiles(t, env)
	if len(pfs) != 1 {
		t.Fatalf("expected exactly 1 pidfile, got %v", pfs)
	}

	// status reports the same pid as ready.
	rs := runIn(t, bin, repo, env, "status", "--json")
	if rs.exit != 0 {
		t.Fatalf("status exit = %d (stdout: %q)", rs.exit, rs.stdout)
	}
	sdata := envelopeData(t, rs)
	ssvcs, _ := sdata["services"].([]any)
	if len(ssvcs) != 1 {
		t.Fatalf("status expected 1 service, got %v", sdata["services"])
	}
	ssvc, _ := ssvcs[0].(map[string]any)
	if ssvc["state"] != "ready" {
		t.Fatalf("status state = %v, want ready: %v", ssvc["state"], ssvc)
	}
	if ssvc["pid"].(float64) != pid {
		t.Fatalf("status pid = %v, want %v", ssvc["pid"], pid)
	}
	probe, _ := ssvc["probe"].(map[string]any)
	if probe == nil || probe["type"] != "log" || probe["ready"] != true {
		t.Fatalf("status probe wrong: %v", ssvc["probe"])
	}
}

// ---- up idempotency (invariant 5): matching running service is not restarted

func TestUpTwiceStartsExactlyOneProcess(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	first := runIn(t, bin, repo, env, "up", "--all", "--json")
	if first.exit != 0 {
		t.Fatalf("first up exit = %d (stdout: %q)", first.exit, first.stdout)
	}
	pid1 := envelopeData(t, first)["services"].([]any)[0].(map[string]any)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })

	second := runIn(t, bin, repo, env, "up", "--all", "--json")
	if second.exit != 0 {
		t.Fatalf("second up exit = %d, want 0 (stdout: %q)", second.exit, second.stdout)
	}
	svcs := envelopeData(t, second)["services"].([]any)
	svc := svcs[0].(map[string]any)
	if svc["action"] != "already_running" {
		t.Fatalf("second up action = %v, want already_running: %v", svc["action"], svc)
	}
	if svc["pid"].(float64) != pid1 {
		t.Fatalf("second up pid = %v, want the same pid %v", svc["pid"], pid1)
	}
	if got := pidFiles(t, env); len(got) != 1 {
		t.Fatalf("pidfiles after two ups = %v, want exactly 1", got)
	}
}

func TestUpDryRunSpawnsNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run up exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["dry_run"] != true {
		t.Fatalf("data.dry_run must be true: %v", data)
	}
	svc := data["services"].([]any)[0].(map[string]any)
	if svc["action"] != "would_start" {
		t.Fatalf("dry-run action = %v, want would_start: %v", svc["action"], svc)
	}
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("dry-run must write no pidfiles, got %v", got)
	}
}

func TestUpUnknownServiceExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)
	r := runIn(t, bin, repo, env, "up", "nosuch", "--json")
	if r.exit != 3 {
		t.Fatalf("up nosuch exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
}

// ---- up failure paths: crash and readiness timeout (no orphans) ----------

func TestUpCrashExit4NoOrphan(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	manifest := fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: crash test.
path: "."
services:
  - name: crashy
    cmd: echo $$ > %s; exit 3
    readiness:
      log:
        pattern: NEVER-MATCHES
`, pidFile)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--timeout", "2", "--json")
	if r.exit != 4 {
		t.Fatalf("up crash exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error code wrong: %v", envDoc["error"])
	}
	// No orphan: the child wrote its pid, and it must be dead.
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("child never wrote its pid file: %v", err)
	}
	var pid int
	fmt.Sscanf(string(data), "%d", &pid)
	waitFor(t, func() bool { return !pidAlive(pid) }, "crashed child must be dead (no orphan)")
	// pidfile removed.
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("failed up must leave no pidfile, got %v", got)
	}
}

func TestUpReadinessTimeoutExit4KillsChild(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	manifest := fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: timeout test.
path: "."
services:
  - name: slowpoke
    cmd: echo $$ > %s; exec sleep 30
    readiness:
      log:
        pattern: NEVER-MATCHES
`, pidFile)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--timeout", "1", "--json")
	if r.exit != 4 {
		t.Fatalf("timeout up exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" || errObj["retryable"] != true {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("child never wrote its pid file: %v", err)
	}
	var pid int
	fmt.Sscanf(string(data), "%d", &pid)
	waitFor(t, func() bool { return !pidAlive(pid) }, "timed-out child must be killed (no orphan)")
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("timed-out up must leave no pidfile, got %v", got)
	}
}

// ---- down -----------------------------------------------------------------

func TestDownStopsServiceAndSecondDownIsNoop(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	up := runIn(t, bin, repo, env, "up", "--all", "--json")
	if up.exit != 0 {
		t.Fatalf("up exit = %d (stdout: %q)", up.exit, up.stdout)
	}
	pid := envelopeData(t, up)["services"].([]any)[0].(map[string]any)["pid"].(float64)

	down := runIn(t, bin, repo, env, "down", "--all", "--json")
	if down.exit != 0 {
		t.Fatalf("down exit = %d, want 0 (stdout: %q)", down.exit, down.stdout)
	}
	ddata := envelopeData(t, down)
	if ddata["changed"] != true {
		t.Fatalf("down changed must be true: %v", ddata)
	}
	svc := ddata["services"].([]any)[0].(map[string]any)
	if svc["action"] != "stopped" {
		t.Fatalf("down action = %v, want stopped: %v", svc["action"], svc)
	}
	waitFor(t, func() bool { return !pidAlive(int(pid)) }, "service must be dead after down")
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("down must remove the pidfile, got %v", got)
	}

	// Second down: converged no-op, exit 0, changed:false.
	again := runIn(t, bin, repo, env, "down", "--all", "--json")
	if again.exit != 0 {
		t.Fatalf("second down exit = %d, want 0 (stdout: %q)", again.exit, again.stdout)
	}
	adata := envelopeData(t, again)
	if adata["changed"] != false {
		t.Fatalf("second down changed must be false: %v", adata)
	}
	asvc := adata["services"].([]any)[0].(map[string]any)
	if asvc["action"] != "already_stopped" {
		t.Fatalf("second down action = %v, want already_stopped: %v", asvc["action"], asvc)
	}
}

func TestDownDryRunStopsNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	up := runIn(t, bin, repo, env, "up", "--all", "--json")
	pid := envelopeData(t, up)["services"].([]any)[0].(map[string]any)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	r := runIn(t, bin, repo, env, "down", "--all", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run down exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	svc := envelopeData(t, r)["services"].([]any)[0].(map[string]any)
	if svc["action"] != "would_stop" {
		t.Fatalf("dry-run action = %v, want would_stop: %v", svc["action"], svc)
	}
	if !pidAlive(int(pid)) {
		t.Fatal("dry-run down must not stop the process")
	}
}

func TestDownUnknownServiceExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)
	r := runIn(t, bin, repo, env, "down", "nosuch", "--json")
	if r.exit != 3 {
		t.Fatalf("down nosuch exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
}

func TestDownFingerprintMismatchNotSignalled(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	up := runIn(t, bin, repo, env, "up", "--all", "--json")
	if up.exit != 0 {
		t.Fatalf("up exit = %d (stdout: %q)", up.exit, up.stdout)
	}
	pid := envelopeData(t, up)["services"].([]any)[0].(map[string]any)["pid"].(float64)

	// Change the service command in the manifest: the pidfile fingerprint
	// no longer matches, so down must refuse to signal (pid reuse
	// protection, v2 acceptance criterion 4).
	changed := strings.Replace(runtimeManifest,
		"cmd: echo READY-runtime; sleep 60",
		"cmd: echo READY-runtime; sleep 61", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "down", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("down after cmd change exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	svc := envelopeData(t, r)["services"].([]any)[0].(map[string]any)
	if svc["action"] != "not_signalled" {
		t.Fatalf("action = %v, want not_signalled: %v", svc["action"], svc)
	}
	if !pidAlive(int(pid)) {
		t.Fatalf("process %d must NOT be signalled on fingerprint mismatch", int(pid))
	}
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })
}

func TestDownEscalatesToKillAfterTimeout(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	// The service ignores SIGTERM; down must escalate to SIGKILL after
	// stop.timeout_s (v2 acceptance criterion 3).
	manifest := fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: stubborn service.
path: "."
services:
  - name: stubborn
    cmd: trap '' TERM; echo $$ > %s; echo READY-stubborn; while true; do sleep 1; done
    readiness:
      log:
        pattern: READY-stubborn
    stop:
      signal: SIGTERM
      timeout_s: 1
`, pidFile)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	up := runIn(t, bin, repo, env, "up", "--all", "--json")
	if up.exit != 0 {
		t.Fatalf("up exit = %d (stdout: %q)", up.exit, up.stdout)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	fmt.Sscanf(string(data), "%d", &pid)

	down := runIn(t, bin, repo, env, "down", "--all", "--json")
	if down.exit != 0 {
		t.Fatalf("down exit = %d, want 0 (stdout: %q)", down.exit, down.stdout)
	}
	waitFor(t, func() bool { return !pidAlive(pid) }, "stubborn service must be killed after escalation")
}

// ---- status ----------------------------------------------------------------

func TestStatusStoppedServices(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "status", "--json")
	if r.exit != 0 {
		t.Fatalf("status exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	svc := envelopeData(t, r)["services"].([]any)[0].(map[string]any)
	if svc["state"] != "stopped" {
		t.Fatalf("state = %v, want stopped: %v", svc["state"], svc)
	}
}

func TestStatusServiceFilterAndUnknown(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "status", "--service", "greeter", "--json")
	if r.exit != 0 {
		t.Fatalf("status --service exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	svcs := envelopeData(t, r)["services"].([]any)
	if len(svcs) != 1 {
		t.Fatalf("expected 1 filtered service, got %v", svcs)
	}

	rn := runIn(t, bin, repo, env, "status", "--service", "nosuch", "--json")
	if rn.exit != 3 {
		t.Fatalf("status --service nosuch exit = %d, want 3 (stdout: %q)", rn.exit, rn.stdout)
	}
}

func TestStatusWatchAndJSONAreMutuallyExclusive(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)
	r := runIn(t, bin, repo, env, "status", "--watch", "1s", "--json")
	if r.exit != 1 {
		t.Fatalf("--watch --json exit = %d, want 1 (usage): %+v", r.exit, r)
	}
}

// ---- manifest gate: all three commands require a valid manifest ----------

func TestUpMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	env := runtimeEnv(t)
	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 3 {
		t.Fatalf("up without manifest exit = %d, want 3", r.exit)
	}
	r2 := runIn(t, bin, repo, env, "down", "--all", "--json")
	if r2.exit != 3 {
		t.Fatalf("down without manifest exit = %d, want 3", r2.exit)
	}
	r3 := runIn(t, bin, repo, env, "status", "--json")
	if r3.exit != 3 {
		t.Fatalf("status without manifest exit = %d, want 3", r3.exit)
	}
}

func TestUpInvalidManifestExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, strings.Replace(runtimeManifest,
		"pattern: READY-runtime",
		"pattern: READY-runtime\n        port: 9", 1))
	env := runtimeEnv(t)
	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 2 {
		t.Fatalf("up with readiness_ambiguous exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- up --follow streams the service log ----------------------------------

func TestUpFollowStreamsLogs(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: follow test.
path: "."
services:
  - name: quick
    cmd: echo FOLLOWME; sleep 1
    readiness:
      log:
        pattern: FOLLOWME
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)
	r := runIn(t, bin, repo, env, "up", "--all", "--follow")
	if r.exit != 0 {
		t.Fatalf("up --follow exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "FOLLOWME") {
		t.Fatalf("up --follow must stream the log, stdout = %q", r.stdout)
	}
}

// ---- help documents the runtime commands ----------------------------------

func TestRuntimeHelpFooter(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	env := runtimeEnv(t)
	h := runIn(t, bin, dir, env, "--help")
	if h.exit != 0 {
		t.Fatalf("--help exit = %d", h.exit)
	}
	for _, want := range []string{"up [service...]", "down [service...]", "status", "--all", "--timeout", "--signal", "--follow"} {
		if !strings.Contains(h.stdout, want) {
			t.Fatalf("help must document %q: %q", want, h.stdout)
		}
	}
}

// grantAll runs `jai_faust grant --all` in the given repo/env, then locks.
// This is required for v4 grant enforcement: up/down require grants.
func grantAll(t *testing.T, bin, repo string, env []string) {
	t.Helper()
	r := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --all failed: %s", r.stdout)
	}
}
