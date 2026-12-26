package cli

// faust-deferred-batch T4/S4: the ACP stdio containment outcome is visible
// to the operator. internal/acp reports ContainmentOutcome via
// ExchangeStdioWithContainment; this unit pins that the stdio `acp connect`
// path surfaces it additively on both operator-visible faces, through the
// public interface (Main):
//
//   (a) the --json data face carries a `containment` object with the
//       ContainmentOutcome wire names (supported, descendants, survivors,
//       verified, note — omitempty members);
//   (b) the execution audit event carries the same outcome as an additive
//       `containment` tail field, and the hash chain still verifies;
//   (c) the HTTP path carries neither face (no containment, no new fields);
//   (d) the face reports the platform's containment support honestly:
//       supported=true on the unix branch, supported=false with the
//       documented limitation in note on non-unix — never a silent omission.
//
// The stdio connector fixtures are sh scripts that answer ONE JSON-RPC
// request and then stay alive (sleep 30), so the process-tree snapshot at the
// reap point sees the child→descendant chain deterministically (the same
// trick the internal/acp containment stubs use: a connector that exits
// immediately reparents its descendants before the snapshot, which is the
// documented residual race, not what these tests pin).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
)

// ── fixtures and helpers ──────────────────────────────────────────────────

// acpContainmentEndpointHash is the test-side independent implementation of
// the capability-name rule: the first 16 hex chars of the sha256 of the
// endpoint string (the rule internal/acp.EndpointHash serves). Pinning it
// here keeps the golden test honest about the contract the binary serves.
func acpContainmentEndpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])[:16]
}

// acpContainmentManifest builds a minimal valid manifest declaring the acp
// surface with the given endpoint.
func acpContainmentManifest(endpoint string) string {
	return fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: A demo repository used by the acp containment tests.
path: "."
acp:
  enabled: true
  endpoint: %q
  protocol: "1"
`, endpoint)
}

// acpContainmentGrant grants the acp/<endpoint-hash> capability through the
// public CLI — the owner's act, the same path a human takes.
func acpContainmentGrant(t *testing.T, repo, endpoint string) {
	t.Helper()
	id := "acp/" + acpContainmentEndpointHash(endpoint)
	code, out := runCLI(t, "grant", "--allow", id, repo)
	if code != 0 {
		t.Fatalf("grant --allow %s: exit %d, want 0\n%s", id, code, out)
	}
}

// acpContainmentConnector writes an sh connector script into dir that records
// its own pid, reads ONE request line, answers with the given response line,
// and then stays alive (exec sleep 30 — exec, so the connector keeps its pid
// and spawns NO child: the plain case has an empty descendant set) so the
// process-tree snapshot at the reap point sees the child→descendant chain
// deterministically. When forkDescendant is set it also spawns a background
// descendant (sleep 30 &) and records its pid BEFORE answering.
func acpContainmentConnector(t *testing.T, dir, response string, forkDescendant bool) string {
	t.Helper()
	pidFile := filepath.Join(dir, "child.pid")
	descFile := filepath.Join(dir, "desc.pid")
	respFile := filepath.Join(dir, "response.txt")
	if err := os.WriteFile(respFile, []byte(response+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fork := ""
	if forkDescendant {
		fork = fmt.Sprintf("sleep 30 &\necho $! > %s\n", descFile)
	}
	body := fmt.Sprintf("#!/bin/sh\necho $$ > %s\n%sread -r req || true\ncat %s\nexec sleep 30\n",
		pidFile, fork, respFile)
	script := filepath.Join(dir, "connector.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// acpContainmentPidAlive reports whether a pid is still a live process
// (kill -0).
func acpContainmentPidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// acpContainmentWait polls a predicate with a short bound (the containment
// kill is prompt; the bound only absorbs scheduler noise).
func acpContainmentWait(t *testing.T, cond func() bool, msg string) {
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

// acpContainmentUnix reports whether this host runs the unix containment
// branch (the //go:build unix platform set of internal/acp).
func acpContainmentUnix() bool {
	switch runtime.GOOS {
	case "aix", "android", "darwin", "dragonfly", "freebsd", "hurd",
		"illumos", "ios", "linux", "netbsd", "openbsd", "solaris":
		return true
	}
	return false
}

// acpContainmentEnvelopeData decodes the faust/v1 envelope and returns its
// data object.
func acpContainmentEnvelopeData(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not exactly one JSON document: %v\n%s", err, stdout)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("envelope carries no data object:\n%s", stdout)
	}
	return data
}

// acpContainmentAuditEvents reads the audit log and returns its execution
// events (a missing log — the dry-run case — is zero events).
func acpContainmentAuditEvents(t *testing.T, stateDir string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(stateDir, audit.FileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("cannot read the audit log: %v", err)
	}
	var events []map[string]any
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("audit line is not valid JSON: %q", line)
		}
		if ev["kind"] == "execution" {
			events = append(events, ev)
		}
	}
	return events
}

// ── (a)+(d) the stdio data face carries the containment outcome ───────────

func TestAcpStdioConnectCarriesContainmentFace(t *testing.T) {
	hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	dir := t.TempDir()
	script := acpContainmentConnector(t, dir,
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}`, false)
	endpoint := "stdio://" + script
	repo := envelopeFixtureRepo(t, acpContainmentManifest(endpoint))
	acpContainmentGrant(t, repo, endpoint)
	t.Chdir(repo)

	code, out := runCLI(t, "acp", "connect", "--json")
	if code != 0 {
		t.Fatalf("acp connect (stdio) exit = %d, want 0\n%s", code, out)
	}
	data := acpContainmentEnvelopeData(t, out)
	if data["action"] != "exchanged" {
		t.Fatalf("data.action = %v, want exchanged\n%s", data["action"], out)
	}
	c, ok := data["containment"].(map[string]any)
	if !ok {
		t.Fatalf("the stdio connect data face must carry the containment object:\n%s", out)
	}
	if acpContainmentUnix() {
		// The unix branch: containment ran; a connector without descendants
		// reports the trivially clean verification with the omitempty members
		// absent — never empty arrays or an empty note.
		if c["supported"] != true {
			t.Fatalf("containment.supported = %v, want true on the unix branch: %v", c["supported"], c)
		}
		if c["verified"] != true {
			t.Fatalf("containment.verified = %v, want true: %v", c["verified"], c)
		}
		for _, absent := range []string{"descendants", "survivors", "note"} {
			if _, has := c[absent]; has {
				t.Fatalf("containment.%s must be omitted when absent, got %v: %v", absent, c[absent], c)
			}
		}
	} else {
		// The non-unix branch: honest limitation, never a silent omission.
		if c["supported"] != false {
			t.Fatalf("containment.supported = %v, want false on the non-unix branch: %v", c["supported"], c)
		}
		note, _ := c["note"].(string)
		if note == "" {
			t.Fatalf("the non-unix containment face must carry the documented limitation in note: %v", c)
		}
	}
}

// TestAcpStdioConnectContainmentTerminatesDescendants: a connector that
// forked a background descendant — the containment face reports the
// descendant it found, the verification is clean, and the descendant is dead
// when the invocation ends (containment terminated it); the child itself was
// reaped too (the preservation floor).
func TestAcpStdioConnectContainmentTerminatesDescendants(t *testing.T) {
	hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	dir := t.TempDir()
	script := acpContainmentConnector(t, dir,
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}`, true)
	endpoint := "stdio://" + script
	repo := envelopeFixtureRepo(t, acpContainmentManifest(endpoint))
	acpContainmentGrant(t, repo, endpoint)
	t.Chdir(repo)

	code, out := runCLI(t, "acp", "connect", "--json")
	if code != 0 {
		t.Fatalf("acp connect (stdio, forking connector) exit = %d, want 0\n%s", code, out)
	}
	data := acpContainmentEnvelopeData(t, out)
	c, ok := data["containment"].(map[string]any)
	if !ok {
		t.Fatalf("the stdio connect data face must carry the containment object:\n%s", out)
	}
	desc, ok := c["descendants"].([]any)
	if !ok || len(desc) == 0 {
		t.Fatalf("the containment face must report the descendants it found: %v\n%s", c, out)
	}
	if _, has := c["survivors"]; has {
		t.Fatalf("a clean containment must omit survivors: %v", c)
	}
	if c["verified"] != true {
		t.Fatalf("containment.verified = %v, want true: %v", c["verified"], c)
	}
	if !acpContainmentUnix() {
		t.Fatalf("the non-unix branch contains nothing, but the fixture expects descendants: %v", c)
	}

	// The descendant is dead: containment terminated it.
	descData, err := os.ReadFile(filepath.Join(dir, "desc.pid"))
	if err != nil {
		t.Fatalf("the connector never recorded its descendant: %v", err)
	}
	var descPid int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(descData)), "%d", &descPid); err != nil || descPid <= 0 {
		t.Fatalf("cannot read the descendant pid from %q: %v", descData, err)
	}
	acpContainmentWait(t, func() bool { return !acpContainmentPidAlive(descPid) },
		fmt.Sprintf("the descendant %d is still resident after the invocation", descPid))

	// The child itself was reaped (the preservation floor: nothing resident).
	childData, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatalf("the connector never recorded its pid: %v", err)
	}
	var childPid int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(childData)), "%d", &childPid); err != nil || childPid <= 0 {
		t.Fatalf("cannot read the child pid from %q: %v", childData, err)
	}
	acpContainmentWait(t, func() bool { return !acpContainmentPidAlive(childPid) },
		fmt.Sprintf("the child %d is still resident after the invocation", childPid))
}

// ── (b) the audit execution event carries the containment tail ────────────

func TestAcpStdioConnectAuditCarriesContainmentTail(t *testing.T) {
	hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	dir := t.TempDir()
	script := acpContainmentConnector(t, dir,
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}`, false)
	endpoint := "stdio://" + script
	repo := envelopeFixtureRepo(t, acpContainmentManifest(endpoint))
	acpContainmentGrant(t, repo, endpoint)
	t.Chdir(repo)

	code, out := runCLI(t, "acp", "connect", "--json")
	if code != 0 {
		t.Fatalf("acp connect (stdio) exit = %d, want 0\n%s", code, out)
	}
	events := acpContainmentAuditEvents(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("want exactly one execution event, got %d: %v", len(events), events)
	}
	ev := events[0]
	if ev["command"] != "acp connect" {
		t.Fatalf("event.command = %v, want %q: %v", ev["command"], "acp connect", ev)
	}
	if ev["verdict"] != "0" {
		t.Fatalf("event.verdict = %v, want \"0\" (the exit code as a decimal string): %v", ev["verdict"], ev)
	}
	c, ok := ev["containment"].(map[string]any)
	if !ok {
		t.Fatalf("the stdio execution event must carry the containment tail:\n%v", ev)
	}
	if acpContainmentUnix() {
		if c["supported"] != true {
			t.Fatalf("containment.supported = %v, want true on the unix branch: %v", c["supported"], c)
		}
		if c["verified"] != true {
			t.Fatalf("containment.verified = %v, want true: %v", c["verified"], c)
		}
	} else {
		if c["supported"] != false {
			t.Fatalf("containment.supported = %v, want false on the non-unix branch: %v", c["supported"], c)
		}
	}

	// The hash chain still verifies across the tail field (chain verification
	// is order-independent, so a tail field is safe).
	raw, err := os.ReadFile(filepath.Join(stateDir, audit.FileName))
	if err != nil {
		t.Fatalf("cannot read the audit log: %v", err)
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if err := audit.VerifyChain(lines); err != nil {
		t.Fatalf("the audit chain must verify across the containment tail: %v", err)
	}
}

// ── (c) the HTTP path carries neither face ─────────────────────────────────

func TestAcpHttpConnectCarriesNoContainment(t *testing.T) {
	hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"http"}}`)
	}))
	defer srv.Close()
	endpoint := srv.URL
	repo := envelopeFixtureRepo(t, acpContainmentManifest(endpoint))
	acpContainmentGrant(t, repo, endpoint)
	t.Chdir(repo)

	code, out := runCLI(t, "acp", "connect", "--json")
	if code != 0 {
		t.Fatalf("acp connect (http) exit = %d, want 0\n%s", code, out)
	}
	data := acpContainmentEnvelopeData(t, out)
	if _, has := data["containment"]; has {
		t.Fatalf("the HTTP path must not carry a containment face:\n%s", out)
	}
	events := acpContainmentAuditEvents(t, stateDir)
	if len(events) != 1 {
		t.Fatalf("want exactly one execution event, got %d: %v", len(events), events)
	}
	if _, has := events[0]["containment"]; has {
		t.Fatalf("the HTTP execution event must not carry a containment tail:\n%v", events[0])
	}
}

// TestAcpDryRunCarriesNoContainment: --dry-run performs no exchange of any
// kind, so it carries no containment face and writes no audit event.
func TestAcpDryRunCarriesNoContainment(t *testing.T) {
	hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	dir := t.TempDir()
	script := acpContainmentConnector(t, dir,
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`, false)
	endpoint := "stdio://" + script
	repo := envelopeFixtureRepo(t, acpContainmentManifest(endpoint))
	// No grant: dry-run needs none (the launch/up/memory precedent).
	t.Chdir(repo)

	code, out := runCLI(t, "acp", "connect", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("acp connect --dry-run exit = %d, want 0\n%s", code, out)
	}
	data := acpContainmentEnvelopeData(t, out)
	if data["action"] != "would_connect" {
		t.Fatalf("data.action = %v, want would_connect\n%s", data["action"], out)
	}
	if _, has := data["containment"]; has {
		t.Fatalf("dry-run performs no exchange and must carry no containment face:\n%s", out)
	}
	if events := acpContainmentAuditEvents(t, stateDir); len(events) != 0 {
		t.Fatalf("dry-run must write no audit event, got %d", len(events))
	}
}
