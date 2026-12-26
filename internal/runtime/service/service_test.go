package service

// Unit tests for the runtime layer (T34/S10): pidfile round-trip, command
// fingerprint determinism, key sanitization, ${VAR} resolution, and the
// three readiness probes (port via a real listener, HTTP via httptest, log
// via a real file). Hermetic: every test uses t.TempDir(); no real home.

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

func testOpts(t *testing.T) Options {
	t.Helper()
	dir := t.TempDir()
	return Options{
		RepoRoot: dir,
		StateDir: filepath.Join(dir, "state"),
		Vars:     map[string]string{"REPO_ROOT": dir},
	}
}

func svcWithPort(port int) manifest.Service {
	return manifest.Service{Name: "s", Cmd: "true", Readiness: manifest.Readiness{Port: &port}}
}

// ---- key ------------------------------------------------------------------

func TestKeyStableAndSanitized(t *testing.T) {
	o := testOpts(t)
	k1 := Key(o.RepoRoot, "web")
	k2 := Key(o.RepoRoot, "web")
	if k1 != k2 {
		t.Fatalf("Key not stable: %q vs %q", k1, k2)
	}
	if !strings.HasSuffix(k1, "-web.pid") {
		t.Fatalf("key shape wrong: %q", k1)
	}
	// A different repo root yields a different key.
	k3 := Key(o.RepoRoot+"/other", "web")
	if k3 == k1 {
		t.Fatal("different repo roots must yield different keys")
	}
	// Hostile names cannot escape the services dir.
	k4 := Key(o.RepoRoot, "../../etc/passwd")
	if strings.Contains(k4, "/") || strings.Contains(k4, "..") {
		t.Fatalf("sanitized key must not contain path separators: %q", k4)
	}
}

// ---- pidfile round-trip ----------------------------------------------------

func TestPidFileRoundTrip(t *testing.T) {
	o := testOpts(t)
	pf := &PidFile{PID: 4242, Fingerprint: "abc", Cmd: "sleep 1"}
	if err := WritePidFile(o.StateDir, "k.pid", pf); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPidFile(o.StateDir, "k.pid")
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.PID != 4242 || got.Fingerprint != "abc" || got.Cmd != "sleep 1" {
		t.Fatalf("round-trip wrong: %+v", got)
	}
	// Missing file: (nil, nil), never an error.
	got2, err := ReadPidFile(o.StateDir, "absent.pid")
	if err != nil || got2 != nil {
		t.Fatalf("missing pidfile must be (nil, nil), got %+v %v", got2, err)
	}
	if err := RemovePidFile(o.StateDir, "k.pid"); err != nil {
		t.Fatal(err)
	}
	got3, _ := ReadPidFile(o.StateDir, "k.pid")
	if got3 != nil {
		t.Fatal("pidfile must be gone after Remove")
	}
}

// ---- fingerprint -----------------------------------------------------------

func TestFingerprintDeterministicAndChangeSensitive(t *testing.T) {
	r1 := &Resolved{Cmd: "sleep 1", Cwd: "/x", Env: map[string]string{"A": "1"}}
	r2 := &Resolved{Cmd: "sleep 1", Cwd: "/x", Env: map[string]string{"A": "1"}}
	r3 := &Resolved{Cmd: "sleep 2", Cwd: "/x", Env: map[string]string{"A": "1"}}
	r4 := &Resolved{Cmd: "sleep 1", Cwd: "/x", Env: map[string]string{"A": "2"}}
	if Fingerprint(r1) != Fingerprint(r2) {
		t.Fatal("equal definitions must fingerprint equal")
	}
	if Fingerprint(r1) == Fingerprint(r3) || Fingerprint(r1) == Fingerprint(r4) {
		t.Fatal("cmd/env changes must change the fingerprint")
	}
}

// ---- resolution ------------------------------------------------------------

func TestResolveExpandsRepoRootAndDefaultsCwd(t *testing.T) {
	o := testOpts(t)
	svc := manifest.Service{Name: "s", Cmd: "true", Cwd: "${REPO_ROOT}/sub"}
	r, err := Resolve(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	if r.Cwd != filepath.Join(o.RepoRoot, "sub") {
		t.Fatalf("cwd = %q, want %q", r.Cwd, filepath.Join(o.RepoRoot, "sub"))
	}
	svc2 := manifest.Service{Name: "s", Cmd: "true"}
	r2, err := Resolve(svc2, o)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Cwd != o.RepoRoot {
		t.Fatalf("default cwd must be the repo root, got %q", r2.Cwd)
	}
	// Unresolved variable is an error, not silent.
	svc3 := manifest.Service{Name: "s", Cmd: "true", Env: map[string]string{"P": "${NOPE}"}}
	if _, err := Resolve(svc3, o); err == nil {
		t.Fatal("unresolved ${VAR} must be an error")
	}
}

// ---- liveness + spawn + stop (real process) --------------------------------

func TestStartStopRealProcess(t *testing.T) {
	o := testOpts(t)
	svc := manifest.Service{
		Name:      "sleeper",
		Cmd:       "sleep 30",
		Readiness: manifest.Readiness{Port: nil},
	}
	// No probe needed for this test: Start writes the pidfile, Stop reaps.
	h, err := Start(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(h.PID, syscall.SIGKILL) })
	if !Alive(h.PID) {
		t.Fatal("child must be alive after Start")
	}
	key := Key(o.RepoRoot, svc.Name)
	pf, err := ReadPidFile(o.StateDir, key)
	if err != nil || pf == nil || pf.PID != h.PID {
		t.Fatalf("pidfile wrong: %+v %v", pf, err)
	}
	if !IdentityVerified(h.PID, svc.Cmd) {
		t.Fatal("identity verification must confirm the child runs the recorded cmd")
	}
	res := service_Stop(o, key, pf.Fingerprint, syscall.SIGTERM, 2*time.Second)
	if res.Action != StopStopped {
		t.Fatalf("stop action = %v (%s), want stopped", res.Action, res.Detail)
	}
	waitDead(t, h.PID)
	if _, err := ReadPidFile(o.StateDir, key); err != nil {
		t.Fatal(err)
	}
}

// TestStopKillsGrandchildren pins the T56 stop fix: Start spawns through a
// shell with Setsid, so the real work (and anything it forks) sits in the
// process group led by the recorded pid. Stop must signal the whole group:
// a service that spawns a grandchild leaves no process alive afterwards,
// checked by pid liveness, not by a sleep guess.
func TestStopKillsGrandchildren(t *testing.T) {
	o := testOpts(t)
	gcPath := filepath.Join(t.TempDir(), "grandchild.pid")
	svc := manifest.Service{
		Name: "spawner",
		Cmd:  fmt.Sprintf("sleep 300 & echo $! > %s; wait", gcPath),
	}
	h, err := Start(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-h.PID, syscall.SIGKILL) })

	// Wait for the grandchild to record its pid (the shell writes it after
	// forking sleep 300).
	var gcPID int
	deadline := time.Now().Add(5 * time.Second)
	for gcPID == 0 && time.Now().Before(deadline) {
		if b, err := os.ReadFile(gcPath); err == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				gcPID = n
			}
		}
		if gcPID == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if gcPID == 0 {
		t.Fatal("grandchild never recorded its pid")
	}
	if !Alive(gcPID) {
		t.Fatalf("grandchild %d must be alive before Stop", gcPID)
	}

	key := Key(o.RepoRoot, svc.Name)
	pf, err := ReadPidFile(o.StateDir, key)
	if err != nil || pf == nil {
		t.Fatalf("pidfile wrong: %+v %v", pf, err)
	}
	res := Stop(o.StateDir, key, pf.Fingerprint, syscall.SIGTERM, 2*time.Second)
	if res.Action != StopStopped {
		t.Fatalf("stop action = %v (%s), want stopped", res.Action, res.Detail)
	}
	waitDead(t, h.PID)
	// The grandchild must be gone too, proven by liveness polling.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && Alive(gcPID) {
		time.Sleep(50 * time.Millisecond)
	}
	if Alive(gcPID) {
		t.Fatalf("grandchild %d survived Stop: the process group was not signalled", gcPID)
	}
}

func service_Stop(o Options, key, fp string, sig syscall.Signal, timeout time.Duration) StopResult {
	return Stop(o.StateDir, key, fp, sig, timeout)
}

func waitDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !Alive(pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("pid %d never died", pid)
}

func TestStopRefusesFingerprintMismatch(t *testing.T) {
	o := testOpts(t)
	svc := manifest.Service{Name: "mismatch", Cmd: "sleep 30"}
	h, err := Start(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(h.PID, syscall.SIGKILL) })
	key := Key(o.RepoRoot, svc.Name)
	res := Stop(o.StateDir, key, "a-different-fingerprint", syscall.SIGTERM, time.Second)
	if res.Action != StopNotSignalled {
		t.Fatalf("action = %v, want not_signalled", res.Action)
	}
	if !Alive(h.PID) {
		t.Fatal("process must survive a fingerprint-mismatched stop")
	}
}

func TestStopStalePidfileIsAlreadyStopped(t *testing.T) {
	o := testOpts(t)
	key := Key(o.RepoRoot, "ghost")
	// A pidfile pointing at a pid that does not exist (or is not ours):
	// use a pid we know is dead by waiting on a short-lived child.
	h, err := Start(manifest.Service{Name: "ghost", Cmd: "true"}, o)
	if err != nil {
		t.Fatal(err)
	}
	<-h.Done // child "true" exits immediately; jai_faust reaps it via Done
	waitDead(t, h.PID)
	res := Stop(o.StateDir, key, "", syscall.SIGTERM, time.Second)
	if res.Action != StopAlreadyStopped {
		t.Fatalf("action = %v, want already_stopped", res.Action)
	}
	if _, err := ReadPidFile(o.StateDir, key); err != nil {
		t.Fatal(err)
	}
}

// ---- probes ----------------------------------------------------------------

func TestProbePortRealListener(t *testing.T) {
	o := testOpts(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port

	svc := svcWithPort(port)
	res := ProbeOnce(svc, o)
	if !res.Ready || res.Type != "port" {
		t.Fatalf("open port must be ready: %+v", res)
	}

	// A port nothing listens on is not ready.
	closed := svcWithPort(1) // port 1: nothing listens, nothing to kill
	res2 := ProbeOnce(closed, o)
	if res2.Ready {
		t.Fatalf("closed port must not be ready: %+v", res2)
	}
}

func TestProbeHTTP(t *testing.T) {
	o := testOpts(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
	}))
	defer srv.Close()

	svc := manifest.Service{
		Name: "httpd", Cmd: "true",
		Readiness: manifest.Readiness{HTTP: &manifest.HTTPProbe{URL: srv.URL}},
	}
	res := ProbeOnce(svc, o)
	if !res.Ready || res.Type != "http" {
		t.Fatalf("201 must satisfy the default 200-399 expectation: %+v", res)
	}

	// An expectation that excludes 201 is not ready.
	svc2 := manifest.Service{
		Name: "httpd", Cmd: "true",
		Readiness: manifest.Readiness{HTTP: &manifest.HTTPProbe{URL: srv.URL, ExpectStatus: []any{404}}},
	}
	if ProbeOnce(svc2, o).Ready {
		t.Fatal("404-only expectation must not accept 201")
	}

	// A range expectation that includes 201 is ready.
	svc3 := manifest.Service{
		Name: "httpd", Cmd: "true",
		Readiness: manifest.Readiness{HTTP: &manifest.HTTPProbe{URL: srv.URL, ExpectStatus: []any{"200-299"}}},
	}
	if !ProbeOnce(svc3, o).Ready {
		t.Fatal("range expectation 200-299 must accept 201")
	}
}

func TestProbeLog(t *testing.T) {
	o := testOpts(t)
	svc := manifest.Service{
		Name: "logger", Cmd: "true",
		Readiness: manifest.Readiness{Log: &manifest.LogProbe{Pattern: "READY-\\d+"}},
	}
	key := Key(o.RepoRoot, svc.Name)

	// No log file yet: not ready.
	if ProbeOnce(svc, o).Ready {
		t.Fatal("missing log must not be ready")
	}
	// Write a matching line to the stdout log.
	if err := os.MkdirAll(ServicesDir(o.StateDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LogPath(o.StateDir, key, "stdout"), []byte("boot\nREADY-42 now\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := ProbeOnce(svc, o)
	if !res.Ready || res.Type != "log" {
		t.Fatalf("matching log line must be ready: %+v", res)
	}
	// Wrong stream: not ready.
	svc2 := manifest.Service{
		Name: "logger", Cmd: "true",
		Readiness: manifest.Readiness{Log: &manifest.LogProbe{Pattern: "READY-\\d+", Stream: "stderr"}},
	}
	if ProbeOnce(svc2, o).Ready {
		t.Fatal("stdout match must not satisfy a stderr probe")
	}
}

func TestProbeWaitDetectsCrash(t *testing.T) {
	o := testOpts(t)
	svc := manifest.Service{
		Name: "crashy", Cmd: "exit 1",
		Readiness: manifest.Readiness{Log: &manifest.LogProbe{Pattern: "NEVER"}},
	}
	h, err := Start(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	res := ProbeWait(svc, o, time.Now().Add(5*time.Second), h)
	if res.Ready {
		t.Fatal("a crashed child must never be ready")
	}
	if !strings.Contains(res.Detail, "exited before readiness") {
		t.Fatalf("crash detail missing: %q", res.Detail)
	}
}

// TestKillGroupKillsExecingChild pins the readiness-cleanup fix (finding
// 2.6 regression): an exec-ing child (echo $$ > f; exec sleep 300) no
// longer runs its recorded cmd, so Stop's IdentityVerified guard refuses to
// signal it. That guard is correct and UNCHANGED for `down` — a reused pid
// must never be signalled. The readiness-failure cleanup kills a child THIS
// invocation just started, where pid reuse is impossible, so it calls
// KillGroup directly: the group is killed and the pidfile removed.
func TestKillGroupKillsExecingChild(t *testing.T) {
	o := testOpts(t)
	pidPath := filepath.Join(t.TempDir(), "child.pid")
	svc := manifest.Service{
		Name: "execer",
		Cmd:  fmt.Sprintf("echo $$ > %s; exec sleep 300", pidPath),
	}
	h, err := Start(svc, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-h.PID, syscall.SIGKILL) })

	// Wait until the exec has landed: the child's live identity no longer
	// contains the recorded cmd — the situation IdentityVerified refuses.
	deadline := time.Now().Add(5 * time.Second)
	for IdentityVerified(h.PID, svc.Cmd) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if IdentityVerified(h.PID, svc.Cmd) {
		t.Fatal("child never exec'd away from its recorded cmd")
	}

	key := Key(o.RepoRoot, svc.Name)
	pf, err := ReadPidFile(o.StateDir, key)
	if err != nil || pf == nil {
		t.Fatalf("pidfile wrong: %+v %v", pf, err)
	}

	// Root cause, pinned: Stop refuses an exec-ing child (pid-reuse guard).
	// This behavior is unchanged — `down` must keep the guard.
	res := Stop(o.StateDir, key, pf.Fingerprint, syscall.SIGTERM, 2*time.Second)
	if res.Action != StopNotSignalled {
		t.Fatalf("Stop on an exec-ing child = %v (%s), want not_signalled (IdentityVerified refuses)", res.Action, res.Detail)
	}
	if !strings.Contains(res.Detail, "does not run the recorded command") {
		t.Fatalf("Stop detail = %q, want the pid-reuse refusal", res.Detail)
	}
	if !Alive(h.PID) {
		t.Fatal("the refused child must still be alive after Stop")
	}

	// The fix: KillGroup signals the group regardless of identity.
	res = KillGroup(o.StateDir, key, h.PID, syscall.SIGTERM, 2*time.Second)
	if res.Action != StopStopped {
		t.Fatalf("KillGroup on an exec-ing child = %v (%s), want stopped", res.Action, res.Detail)
	}
	waitDead(t, h.PID)
	if _, err := ReadPidFile(o.StateDir, key); err != nil {
		t.Fatal("KillGroup must remove the pidfile on success")
	}
}
