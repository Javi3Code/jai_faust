//go:build unix

package acp

// Descendant-containment tests for the stdio transport reap (SPEC §10.16,
// SECURITY.md "ACP stdio connector risk model"): the reap point must contain
// the connector child's DESCENDANTS, not only its process group — a
// grandchild that escapes the group with setsid() must not survive the
// invocation.
//
// The stub children are the test binary itself re-executed with a
// FAUST_ACP_STUB mode env var (TestMain dispatches before any test runs):
// no external helper binary, no interpreter dependency, deterministic.
//
//   - connector-setsid: spawns a grandchild that calls setsid() (escapes the
//     process group), waits for the grandchild's pidfile, prints the JSON-RPC
//     response, then stays alive (so the process-tree snapshot at reap time
//     still sees the child→grandchild chain);
//   - grandchild-setsid: calls setsid(), records its own pid, sleeps;
//   - connector-multilevel: spawns an intermediate child that spawns the
//     setsid grandchild — the grandchild is NOT a direct child of the
//     connector, pinning the BFS over the whole ppid tree;
//   - intermediate: stays alive (so the chain is intact at snapshot time)
//     while its setsid grandchild records its pid;
//   - connector-plain: answers and stays alive, no descendants — the
//     direct-child-only preservation case.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// ── stub dispatch (runs inside the re-executed test binary) ───────────────

func TestMain(m *testing.M) {
	if mode := os.Getenv("FAUST_ACP_STUB"); mode != "" {
		os.Exit(runStub(mode))
	}
	os.Exit(m.Run())
}

// stubPidFile is the env var carrying the file the grandchild records its pid
// into; the connector stubs wait for it before answering, so the grandchild
// provably exists before the exchange ends and the reap snapshots the tree.
const stubPidFileEnv = "FAUST_ACP_STUB_PIDFILE"

const stubResponse = `{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}`

func runStub(mode string) int {
	pidFile := os.Getenv(stubPidFileEnv)
	switch mode {
	case "connector-setsid":
		spawnStubProcess("grandchild-setsid", pidFile)
		waitForStubPidFile(pidFile)
		fmt.Println(stubResponse)
		time.Sleep(30 * time.Second)
		return 0
	case "grandchild-setsid":
		_, _ = syscall.Setsid() // escape the connector's process group
		if pidFile != "" {
			_ = os.WriteFile(pidFile, []byte(fmt.Sprint(os.Getpid())), 0o600)
		}
		time.Sleep(60 * time.Second)
		return 0
	case "connector-multilevel":
		spawnStubProcess("intermediate", pidFile)
		waitForStubPidFile(pidFile)
		fmt.Println(stubResponse)
		time.Sleep(30 * time.Second)
		return 0
	case "intermediate":
		spawnStubProcess("grandchild-setsid", pidFile)
		waitForStubPidFile(pidFile)
		time.Sleep(30 * time.Second)
		return 0
	case "connector-plain":
		fmt.Println(stubResponse)
		time.Sleep(30 * time.Second)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown stub mode %q\n", mode)
		return 2
	}
}

// spawnStubProcess re-executes the test binary in another stub mode.
func spawnStubProcess(mode, pidFile string) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = []string{
		"FAUST_ACP_STUB=" + mode,
		stubPidFileEnv + "=" + pidFile,
	}
	cmd.Stdout = nil // /dev/null: the stubs never answer over this pipe
	cmd.Stderr = nil
	_ = cmd.Start()
}

// waitForStubPidFile polls until the grandchild has recorded its pid (bounded:
// the stubs are the test binary itself, so this is near-instant).
func waitForStubPidFile(pidFile string) {
	if pidFile == "" {
		return
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(pidFile); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ── test helpers ───────────────────────────────────────────────────────────

// stubPidAlive reports whether a pid is still a live process (kill -0).
func stubPidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil
}

// waitForStubPid polls a predicate with a short bound (the containment kill is
// prompt; the bound only absorbs scheduler noise).
func waitForStubPid(t *testing.T, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

// spawnConnectorStub spawns a stub connector child exactly the way the stdio
// transport does: its own process group (Setpgid), no stdio pipes needed for
// the unit-level reap path. It returns the command and registers a cleanup
// that kills the child and any recorded grandchild, so a failing run leaves
// nothing resident on the host.
func spawnConnectorStub(t *testing.T, mode string) (*exec.Cmd, string) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	cmd := exec.Command(os.Args[0])
	cmd.Env = []string{
		"FAUST_ACP_STUB=" + mode,
		stubPidFileEnv + "=" + pidFile,
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("cannot spawn the stub connector %q: %v", mode, err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // best effort: the group
		if data, err := os.ReadFile(pidFile); err == nil {
			var pid int
			if _, err := fmt.Sscanf(string(data), "%d", &pid); err == nil && pid > 0 {
				_ = syscall.Kill(pid, syscall.SIGKILL) // best effort: the grandchild
			}
		}
		_ = cmd.Wait()
	})
	return cmd, pidFile
}

// readStubPid reads the pid the grandchild recorded, waiting briefly.
func readStubPid(t *testing.T, pidFile string) int {
	t.Helper()
	var pid int
	waitForStubPid(t, func() bool {
		data, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		_, err = fmt.Sscanf(string(data), "%d", &pid)
		return err == nil && pid > 0
	}, "the stub grandchild never recorded its pid")
	return pid
}

// containsInt reports whether a sorted pid slice contains a pid.
func containsInt(pids []int, pid int) bool {
	for _, p := range pids {
		if p == pid {
			return true
		}
	}
	return false
}

// ── the containment tests ──────────────────────────────────────────────────

// TestContainmentSetsidGrandchildKilled_ReapPath: the unit-level pin — a
// connector child whose grandchild escaped the process group with setsid():
// the reap path must terminate the grandchild, not only the group. Before
// descendant containment the group kill reaches only the child's own group
// and the escaped grandchild SURVIVES the invocation (the documented setsid
// limit); with containment it must be dead when the reap returns.
func TestContainmentSetsidGrandchildKilled_ReapPath(t *testing.T) {
	cmd, pidFile := spawnConnectorStub(t, "connector-setsid")
	grandchild := readStubPid(t, pidFile)
	if grandchild == cmd.Process.Pid {
		t.Fatalf("the grandchild pid %d equals the child pid", grandchild)
	}
	if !stubPidAlive(grandchild) {
		t.Fatalf("the stub grandchild %d is not alive before the reap", grandchild)
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	outcome := reapStdioChild(cmd, done)

	if !outcome.Supported {
		t.Fatalf("the unix containment must report Supported=true, got %+v", outcome)
	}
	if !containsInt(outcome.Descendants, grandchild) {
		t.Fatalf("the descendant set %+v does not contain the setsid grandchild %d", outcome.Descendants, grandchild)
	}
	if containsInt(outcome.Descendants, os.Getpid()) {
		t.Fatal("the descendant set must not contain the test process itself")
	}
	if len(outcome.Survivors) != 0 || !outcome.Verified {
		t.Fatalf("the verification must be clean: survivors=%v verified=%v note=%q", outcome.Survivors, outcome.Verified, outcome.Note)
	}
	waitForStubPid(t, func() bool { return !stubPidAlive(grandchild) },
		fmt.Sprintf("the setsid grandchild %d survived the reap (the setsid escape limit is still open)", grandchild))
}

// TestContainmentSetsidGrandchildKilled_ExchangeStdio: the end-to-end pin —
// the full ExchangeStdio path (spawn, exchange, reap) with a connector whose
// grandchild escaped the process group: the grandchild must be dead when the
// exchange returns.
func TestContainmentSetsidGrandchildKilled_ExchangeStdio(t *testing.T) {
	t.Setenv("FAUST_ACP_STUB", "connector-setsid")
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	t.Setenv(stubPidFileEnv, pidFile)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	endpoint := "stdio://" + os.Args[0]
	raw, outcome, err := ExchangeStdioWithContainment(ctx, endpoint, DefaultRequest(), "")
	if err != nil {
		t.Fatalf("ExchangeStdio failed: %v", err)
	}
	if !outcome.Supported || !outcome.Verified || len(outcome.Survivors) != 0 {
		t.Fatalf("the containment outcome is not clean: %+v", outcome)
	}
	var rpc struct {
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(raw, &rpc); err != nil {
		t.Fatalf("the response is not JSON: %v", err)
	}
	if rpc.Result["ok"] != true {
		t.Fatalf("the response result is wrong: %s", raw)
	}

	grandchild := readStubPid(t, pidFile)
	waitForStubPid(t, func() bool { return !stubPidAlive(grandchild) },
		fmt.Sprintf("the setsid grandchild %d survived ExchangeStdio (the setsid escape limit is still open)", grandchild))
}

// TestContainmentMultilevelGrandchildKilled: the BFS pin — the setsid
// grandchild is a grandchild of the connector (child → intermediate →
// grandchild), not a direct child: the descendant set must be walked over the
// whole ppid tree, and the escaped grandchild must die.
func TestContainmentMultilevelGrandchildKilled(t *testing.T) {
	cmd, pidFile := spawnConnectorStub(t, "connector-multilevel")
	grandchild := readStubPid(t, pidFile)

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	outcome := reapStdioChild(cmd, done)

	// The grandchild is a grandchild of the connector (child → intermediate →
	// grandchild): the BFS must have walked the whole ppid tree and found at
	// least the intermediate and the grandchild.
	if !containsInt(outcome.Descendants, grandchild) || len(outcome.Descendants) < 2 {
		t.Fatalf("the descendant set %+v does not contain the multilevel grandchild %d", outcome.Descendants, grandchild)
	}
	if len(outcome.Survivors) != 0 || !outcome.Verified {
		t.Fatalf("the verification must be clean: survivors=%v verified=%v note=%q", outcome.Survivors, outcome.Verified, outcome.Note)
	}
	waitForStubPid(t, func() bool { return !stubPidAlive(grandchild) },
		fmt.Sprintf("the multilevel setsid grandchild %d survived the reap", grandchild))
}

// TestContainmentDirectChildOnlyUnchanged: the preservation pin — a connector
// child with NO descendants: the reap must still kill and reap the child
// exactly as before (the direct-child-only case is unchanged by containment).
func TestContainmentDirectChildOnlyUnchanged(t *testing.T) {
	cmd, _ := spawnConnectorStub(t, "connector-plain")
	child := cmd.Process.Pid

	done := make(chan error, 1)
	waited := make(chan struct{})
	go func() { _ = cmd.Wait(); done <- nil; close(waited) }()
	outcome := reapStdioChild(cmd, done)

	// The preservation pin: no descendants, so the containment is trivially
	// clean and the child is killed and reaped exactly as before.
	if len(outcome.Descendants) != 0 || len(outcome.Survivors) != 0 || !outcome.Verified || !outcome.Supported {
		t.Fatalf("the direct-child-only containment outcome is wrong: %+v", outcome)
	}
	waitForStubPid(t, func() bool { return !stubPidAlive(child) },
		fmt.Sprintf("the direct child %d is still resident after the reap", child))
	select {
	case <-waited:
	case <-time.After(2 * time.Second):
		t.Fatal("the child was not reaped (Wait did not complete)")
	}
}
