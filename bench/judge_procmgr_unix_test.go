//go:build unix

package bench

// R4-judge-timeout-orphaned-grandchildren: on deadline expiry only the
// `sh -c` launcher was signalled and its children kept running. The judge
// call now kills the whole process group, so a launcher's child dies too.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// pidAlive reports whether pid exists (signal-0 probe).
func pidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// waitPidGone polls until the pid is gone (a killed process can linger as a
// zombie until its reparented reaper gets to it) or the deadline hits.
func waitPidGone(pid int, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		if !pidAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestCLIJudgeTimeoutKillsProcessGroup proves the deadline kill reaches the
// launcher's grandchildren: the launcher spawns a child that writes its pid
// to a pidfile and then sleeps; after the judge command returns exit 4 the
// child is gone (the whole process group was killed, not just the sh -c).
func TestCLIJudgeTimeoutKillsProcessGroup(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	pidfile := filepath.Join(tmp, "child.pid")
	launcher := filepath.Join(tmp, "spawning-agent.sh")
	script := "#!/bin/sh\n" +
		"cat > /dev/null\n" +
		"sh -c 'echo $$ > " + pidfile + "; exec sleep 30' &\n" +
		"wait\n"
	if err := os.WriteFile(launcher, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeOneTree(t, flow, out)
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+launcher, "--judge-timeout", "1000")
	if code != 4 {
		t.Fatalf("judge exit = %d, want 4; stderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "timed out") {
		t.Errorf("stderr does not report the timeout: %q", stderr)
	}
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatalf("launcher child never wrote its pidfile: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("pidfile %q is not a pid: %v", string(raw), err)
	}
	t.Cleanup(func() {
		if pidAlive(pid) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})
	if !waitPidGone(pid, 5*time.Second) {
		t.Errorf("launcher child pid %d survived the deadline kill (orphaned grandchild)", pid)
	}
}
