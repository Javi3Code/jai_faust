package mcpserver

// Guard-verdict tool tests (N3/S5, odd/tasks/faust-open-loops.md): the MCP
// server exposes the guard verdict read-only — given a command line or a
// path, the `guard_verdict` tool returns the decision (allow/deny) and the
// rule that fired, computed by the same guard checks the CLI verdict paths
// run, without executing anything (reads never execute, invariant 9). The
// tool is declarative knowledge of the server: never granted, never
// fingerprinted, no grant surface, no fingerprint change (the
// manifest.go:57-60 pattern for non-granted declarative members).

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// guardManifest declares one deny_commands entry ("git push") and one
// deny_paths entry ("secrets/**") — enough to exercise both boundary sides
// and the always-blocked tier through the tool.
const guardManifest = `version: 1
name: guarddemo
short: guarddemo
purpose: A demo repository for MCP guard verdict tests.
path: "."
boundaries:
  deny_commands:
    - "git push"
  deny_paths:
    - "secrets/**"
`

// guardRepo writes the temp repo with the guard manifest and returns the
// repo root and the manifest path.
func guardRepo(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	mp := filepath.Join(repo, "jai_faust.yml")
	if err := os.WriteFile(mp, []byte(guardManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, mp
}

// guardVerdictWire is the verdict JSON the tool serves, decoded on the wire
// shape (decision + violations), never through the server's Go types.
type guardVerdictWire struct {
	Decision   string `json:"decision"`
	Violations []struct {
		Code     string `json:"code"`
		Pattern  string `json:"pattern"`
		Input    string `json:"input"`
		Boundary string `json:"boundary"`
		Rule     string `json:"rule"`
		Reason   string `json:"reason"`
	} `json:"violations"`
}

// callGuardVerdict calls the guard_verdict tool with args and decodes the
// verdict from the result text. An error result is returned as-is for the
// caller to assert on.
func callGuardVerdict(t *testing.T, cs *mcp.ClientSession, args map[string]any) (guardVerdictWire, *mcp.CallToolResult) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "guard_verdict", Arguments: args})
	if err != nil {
		t.Fatalf("guard_verdict call: %v", err)
	}
	if res.IsError {
		return guardVerdictWire{}, res
	}
	var out guardVerdictWire
	text := toolResultText(t, res)
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode verdict %q: %v", text, err)
	}
	return out, res
}

// TestGuardVerdictToolServesAllowAndDeny pins S5: the tool returns the
// correct verdict for an allow and a deny case on both input sides — the
// command line (deny_commands token-prefix, the always-blocked tier firing
// first) and the path (deny_paths glob, the tier's path targets) — naming
// the rule that fired, and refusing a request that names neither or both.
func TestGuardVerdictToolServesAllowAndDeny(t *testing.T) {
	repo, mp := guardRepo(t)
	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, mp)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	// Allow: a command no boundary denies.
	out, res := callGuardVerdict(t, cs, map[string]any{"command": "git status"})
	if res.IsError {
		t.Fatalf("allow call returned an error result: %+v", res)
	}
	if out.Decision != "allow" || len(out.Violations) != 0 {
		t.Fatalf("verdict = %+v, want allow with no violations", out)
	}

	// Deny: deny_commands token-prefix, the rule and boundary named.
	out, _ = callGuardVerdict(t, cs, map[string]any{"command": "git push origin main"})
	if out.Decision != "deny" || len(out.Violations) != 1 {
		t.Fatalf("verdict = %+v, want deny with one violation", out)
	}
	v := out.Violations[0]
	if v.Rule != "deny_commands[0]" || v.Pattern != "git push" || v.Boundary != "boundaries.deny_commands[0]" {
		t.Fatalf("violation = %+v, want rule deny_commands[0], pattern %q, boundary boundaries.deny_commands[0]", v, "git push")
	}
	if v.Input != "git push origin main" || v.Reason == "" {
		t.Fatalf("violation = %+v, want the judged input and a reason", v)
	}

	// Deny: the always-blocked tier fires before the boundaries — the same
	// line also matches deny_commands "git push", and the tier wins alone.
	out, _ = callGuardVerdict(t, cs, map[string]any{"command": "git push --force"})
	if out.Decision != "deny" || len(out.Violations) != 1 || out.Violations[0].Rule != "always_blocked" {
		t.Fatalf("verdict = %+v, want a single always_blocked tier violation", out)
	}

	// Allow path: a repo-relative path no boundary denies.
	out, _ = callGuardVerdict(t, cs, map[string]any{"path": "src/main.go"})
	if out.Decision != "allow" || len(out.Violations) != 0 {
		t.Fatalf("path verdict = %+v, want allow with no violations", out)
	}

	// Deny path: deny_paths glob, the rule and boundary named.
	out, _ = callGuardVerdict(t, cs, map[string]any{"path": "secrets/key.pem"})
	if out.Decision != "deny" || len(out.Violations) != 1 {
		t.Fatalf("path verdict = %+v, want deny with one violation", out)
	}
	v = out.Violations[0]
	if v.Rule != "deny_paths[0]" || v.Pattern != "secrets/**" || v.Boundary != "boundaries.deny_paths[0]" {
		t.Fatalf("path violation = %+v, want rule deny_paths[0], pattern secrets/**, boundary boundaries.deny_paths[0]", v)
	}

	// Deny path: the tier's path target (.git) fires before deny_paths.
	out, _ = callGuardVerdict(t, cs, map[string]any{"path": ".git/config"})
	if out.Decision != "deny" || len(out.Violations) != 1 || out.Violations[0].Rule != "always_blocked" {
		t.Fatalf("path verdict = %+v, want a single always_blocked tier violation", out)
	}

	// Usage: neither input nor both is a refusal, never a verdict.
	if _, res := callGuardVerdict(t, cs, map[string]any{}); !res.IsError {
		t.Fatalf("a call naming neither command nor path was served: %+v", res)
	}
	if _, res := callGuardVerdict(t, cs, map[string]any{"command": "git status", "path": "src/main.go"}); !res.IsError {
		t.Fatalf("a call naming both command and path was served: %+v", res)
	}
}

// repoSnapshot records every file under root as rel path → sha256 of its
// content, so a verdict call that wrote, appended or replaced anything in
// the repo is caught (content included, not just the file set).
func repoSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		snap[filepath.ToSlash(rel)] = sha256Hex(string(data))
		return nil
	})
	if err != nil {
		t.Fatalf("repo snapshot: %v", err)
	}
	return snap
}

// TestGuardVerdictToolNeverExecutesTheJudgedInput pins the read-only
// contract: judging a command line that would leave an observable side
// effect if it were run (a file created, a redirect target written, a
// carrier's inner command run) leaves the repo byte-identical — the tool
// evaluates the boundary rules and nothing else. No process spawn, no
// write, no state change.
func TestGuardVerdictToolNeverExecutesTheJudgedInput(t *testing.T) {
	repo, mp := guardRepo(t)
	srv, err := NewMCPServer("test", grant.NewStore(filepath.Join(repo, "grants.yml")), repo, nil, mp)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	before := repoSnapshot(t, repo)

	sideEffecting := []string{
		"touch " + filepath.Join(repo, "pwned.txt"),
		"echo hi > " + filepath.Join(repo, "out.txt"),
		"sh -c 'touch " + filepath.Join(repo, "pwned2.txt") + "'",
	}
	for _, cmd := range sideEffecting {
		out, res := callGuardVerdict(t, cs, map[string]any{"command": cmd})
		if res.IsError {
			t.Fatalf("verdict call for %q returned an error result: %+v", cmd, res)
		}
		if out.Decision != "allow" {
			t.Fatalf("verdict for %q = %+v, want allow (no boundary denies it)", cmd, out)
		}
	}

	after := repoSnapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("the verdict calls changed the repo file set:\nbefore: %v\nafter: %v", sortedKeys(before), sortedKeys(after))
	}
	for rel, sum := range before {
		if after[rel] != sum {
			t.Fatalf("the verdict calls changed %s: %s → %s", rel, sum, after[rel])
		}
	}
	for _, rel := range []string{"pwned.txt", "out.txt", "pwned2.txt"} {
		if _, ok := after[rel]; ok {
			t.Fatalf("the judged command was executed: %s now exists", rel)
		}
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// TestGuardVerdictToolIsNeverGrantedNorFingerprinted pins the declarative-
// knowledge contract (manifest.go:57-60 pattern): the tool is listed next
// to the granted capability tools and serves a verdict with NO grant of its
// own (grants.yml carries only the capability's fingerprint), and its
// presence changes no fingerprint — the capability document is untouched by
// the tool's registration, its fingerprint still equals the pre-
// registration computation, the grant still keys on it, and grants.yml is
// byte-identical after the verdict calls (pure read).
func TestGuardVerdictToolIsNeverGrantedNorFingerprinted(t *testing.T) {
	repo, mp := guardRepo(t)
	demo := mcpCap("mcp/demo", "sha256:demo")
	// The capability fingerprint is a function of the capability document
	// alone: record it before the server (and the tool) exist.
	fpBefore := suite.Fingerprint(demo.Doc)

	path := filepath.Join(repo, "grants.yml")
	st := grantsFixture(t, path, repo, demo)
	grantsBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	srv, err := NewMCPServer("test", st, repo, []suite.Capability{demo}, mp)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	// The tool is listed next to the granted capability tool.
	names := listedToolNames(t, cs)
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "guard_verdict") || !strings.Contains(joined, "mcp_demo") {
		t.Fatalf("tools/list = %v, want guard_verdict and mcp_demo", names)
	}

	// No grant surface: grants.yml carries only the demo fingerprint, yet
	// the tool serves a verdict — it needs no grant and has no fingerprint.
	out, res := callGuardVerdict(t, cs, map[string]any{"command": "git status"})
	if res.IsError {
		t.Fatalf("guard_verdict without a grant of its own was refused: %+v", res)
	}
	if out.Decision != "allow" {
		t.Fatalf("verdict = %+v, want allow", out)
	}
	grantsAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(grantsAfter), demo.Fingerprint) {
		t.Fatalf("grants.yml lost the demo grant: %q", grantsAfter)
	}
	if strings.Contains(string(grantsAfter), "guard_verdict") {
		t.Fatalf("the tool created a grant surface: %q", grantsAfter)
	}
	if string(grantsAfter) != string(grantsBefore) {
		t.Fatalf("the verdict calls rewrote grants.yml:\nbefore:\n%s\nafter:\n%s", grantsBefore, grantsAfter)
	}

	// No fingerprint change: the capability document is untouched by the
	// tool's presence — the fingerprint still equals the pre-registration
	// computation and the grant still keys on it.
	if suite.Fingerprint(demo.Doc) != fpBefore {
		t.Fatalf("the tool's presence changed the capability fingerprint: %s → %s", fpBefore, suite.Fingerprint(demo.Doc))
	}
	if st.State(demo.Fingerprint) != grant.GrantActive {
		t.Fatal("the demo grant no longer keys on the capability fingerprint")
	}
}

// TestGuardVerdictToolFailsClosedOnUnusableManifest pins the fail-closed
// reading: a manifest that cannot be read or does not decode refuses the
// verdict — unknown never looks clean, and a refusal is never an allow.
func TestGuardVerdictToolFailsClosedOnUnusableManifest(t *testing.T) {
	repo := t.TempDir()

	// Missing manifest.
	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	if _, res := callGuardVerdict(t, cs, map[string]any{"command": "git status"}); !res.IsError {
		t.Fatalf("a missing manifest was served a verdict: %+v", res)
	}

	// Manifest that does not decode (version 2 → unsupported_version).
	bad := filepath.Join(repo, "bad.yml")
	if err := os.WriteFile(bad, []byte("version: 2\nname: guarddemo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv2, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, bad)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs2 := connectMCPServer(t, srv2)
	if _, res := callGuardVerdict(t, cs2, map[string]any{"command": "git status"}); !res.IsError {
		t.Fatalf("an invalid manifest was served a verdict: %+v", res)
	}
}

// TestGuardVerdictToolOnEmptyServer pins the additive surface on the
// capability-less server: `mcp --serve` in a repo with no declared
// capabilities still exposes the guard verdict tool (it is declarative
// knowledge of the server, never a capability).
func TestGuardVerdictToolOnEmptyServer(t *testing.T) {
	_, mp := guardRepo(t)
	srv, err := NewEmptyServer(mp)
	if err != nil {
		t.Fatalf("NewEmptyServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	names := listedToolNames(t, cs)
	if strings.Join(names, ",") != "guard_verdict" {
		t.Fatalf("tools/list = %v, want exactly guard_verdict", names)
	}

	out, res := callGuardVerdict(t, cs, map[string]any{"path": "secrets/key.pem"})
	if res.IsError {
		t.Fatalf("guard_verdict on the empty server returned an error result: %+v", res)
	}
	if out.Decision != "deny" || len(out.Violations) != 1 || out.Violations[0].Rule != "deny_paths[0]" {
		t.Fatalf("verdict = %+v, want deny with the deny_paths[0] rule", out)
	}
}
