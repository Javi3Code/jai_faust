package mcpserver

// guard_verdict_test.go — Q5 (odd/tasks/faust-v2.0.0.md, Fase Q): the MCP
// guard_verdict surface ALIGNS to the CLI guard depth. The manifest is
// validated (validate.Run) BEFORE boundaries are compiled, so a manifest
// that decodes but fails validation refuses the verdict fail-closed — the
// same reading `jai_faust guard --stage pre-tool` serves (exit 2, no
// verdict). Verdict surfaces must agree: session/ stays decode-only because
// it is a composition surface, but every verdict surface runs the same
// validation depth (SPEC §8, per-surface validation-depth contract).
//
// The tests reuse the in-memory server harness of mcpserver_guard_test.go
// (guardRepo, connectMCPServer, callGuardVerdict, toolResultText).

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// dirtyManifest decodes cleanly (manifest.Parse reports no issues) but
// fails validation: the name violates ^[a-z0-9][a-z0-9._-]{1,62}$ and
// short and purpose are missing. It is the semantic-dirty-but-decodable
// case Q5 names: decode-only surfaces compose it, verdict surfaces refuse.
const dirtyManifest = `version: 1
name: DepthDemo!
boundaries:
  deny_commands:
    - "git push"
  deny_paths:
    - "secrets/**"
`

// TestGuardVerdictRefusesSemanticallyInvalidManifest pins the Q5 alignment:
// a manifest that decodes but fails validation yields an error result and
// NO verdict on both input sides — unknown never looks clean, and a refusal
// is never an allow (the same fail-closed reading the CLI guard serves with
// exit 2 and no verdict). Before the alignment this manifest was served a
// verdict, because the tool only ran the decoder.
func TestGuardVerdictRefusesSemanticallyInvalidManifest(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	mp := filepath.Join(repo, "jai_faust.yml")
	if err := os.WriteFile(mp, []byte(dirtyManifest), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fixture sanity: the manifest must decode cleanly, or this test would
	// pass against the pre-alignment parse-only path too (decode issues
	// already refused a verdict). The refusal must come from validation.
	data, err := os.ReadFile(mp)
	if err != nil {
		t.Fatal(err)
	}
	if m, issues := manifest.Parse(data); len(issues) != 0 || m == nil {
		t.Fatalf("fixture must decode cleanly for this test to pin the alignment: %v", issues)
	}

	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, mp)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	for _, args := range []map[string]any{
		{"command": "git push origin main"},
		{"command": "git status"},
		{"path": "secrets/key.pem"},
		{"path": "src/main.go"},
	} {
		_, res := callGuardVerdict(t, cs, args)
		if !res.IsError {
			t.Fatalf("args %v: a semantically invalid manifest was served a verdict: %+v", args, res)
		}
		text := toolResultText(t, res)
		if strings.Contains(text, `"decision"`) {
			t.Fatalf("args %v: the error result carries a verdict: %s", args, text)
		}
		if !strings.Contains(text, mp) {
			t.Fatalf("args %v: the error result does not name the manifest: %s", args, text)
		}
	}
}

// TestGuardVerdictRefusalNamesManifestReadCause pins R1-001
// (review-d9fb4e5536785d33): the unreadable/missing-manifest refusal names
// the underlying read cause instead of dropping it — a missing manifest
// yields an error result naming the missing cause, and an unreadable
// (chmod 000) manifest yields an error result naming the read cause. The
// fail-closed shape is unchanged: error result, never a verdict.
func TestGuardVerdictRefusalNamesManifestReadCause(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()

	// Missing manifest: the error result names the cause (missing).
	missing := filepath.Join(repo, "missing.yml")
	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, missing)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	_, res := callGuardVerdict(t, cs, map[string]any{"command": "git status"})
	if !res.IsError {
		t.Fatalf("a missing manifest was served a verdict: %+v", res)
	}
	text := toolResultText(t, res)
	if strings.Contains(text, `"decision"`) {
		t.Fatalf("the error result carries a verdict: %s", text)
	}
	if !strings.Contains(text, missing) {
		t.Fatalf("the error result does not name the manifest: %s", text)
	}
	if !strings.Contains(text, "no such file or directory") {
		t.Fatalf("the error result drops the missing cause: %s", text)
	}

	// Unreadable manifest (chmod 000): the error result names the read
	// cause. Skipped when the environment defeats the permission bits —
	// root ignores them, and some CI containers mount no-permission
	// filesystems that still serve reads.
	unreadable := filepath.Join(repo, "unreadable.yml")
	if err := os.WriteFile(unreadable, []byte(guardManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unreadable, 0o000); err != nil {
		t.Fatal(err)
	}
	if _, rerr := os.ReadFile(unreadable); rerr == nil {
		t.Skip("chmod 000 does not defeat reads in this environment; skipping the unreadable case")
	}
	srv2, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, unreadable)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs2 := connectMCPServer(t, srv2)
	_, res = callGuardVerdict(t, cs2, map[string]any{"command": "git status"})
	if !res.IsError {
		t.Fatalf("an unreadable manifest was served a verdict: %+v", res)
	}
	text = toolResultText(t, res)
	if strings.Contains(text, `"decision"`) {
		t.Fatalf("the error result carries a verdict: %s", text)
	}
	if !strings.Contains(text, unreadable) {
		t.Fatalf("the error result does not name the manifest: %s", text)
	}
	if !strings.Contains(text, "permission denied") {
		t.Fatalf("the error result drops the unreadable cause: %s", text)
	}
}

// TestGuardVerdictRefusalNamesDirectoryCause pins the is-a-directory
// classification of the NotFound refusal (PRESERVE for
// R3-missing-manifest-cause-extra-read: the directory branch of
// manifestReadCause is unchanged by the stat-only classification). A
// manifest path that is a directory yields an error result naming the
// directory cause and the path, never a verdict.
func TestGuardVerdictRefusalNamesDirectoryCause(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	dirManifest := filepath.Join(repo, "dir.yml")
	if err := os.Mkdir(dirManifest, 0o755); err != nil {
		t.Fatal(err)
	}

	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, dirManifest)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)
	_, res := callGuardVerdict(t, cs, map[string]any{"command": "git status"})
	if !res.IsError {
		t.Fatalf("a directory manifest was served a verdict: %+v", res)
	}
	text := toolResultText(t, res)
	if strings.Contains(text, `"decision"`) {
		t.Fatalf("the error result carries a verdict: %s", text)
	}
	if !strings.Contains(text, dirManifest) {
		t.Fatalf("the error result does not name the manifest: %s", text)
	}
	if !strings.Contains(text, "is a directory") {
		t.Fatalf("the error result drops the directory cause: %s", text)
	}
}

// Golden verdict bytes for a VALID manifest on the existing guard fixture
// (guardManifest in mcpserver_guard_test.go). Q5 changes the manifest gate,
// never the verdict computation: these bytes are the pre-alignment verdict
// output and must stay byte-identical after the alignment.
const (
	goldenAllowVerdict       = `{"decision":"allow","violations":[]}`
	goldenDenyCommandVerdict = `{"decision":"deny","violations":[{"boundary":"boundaries.deny_commands[0]","code":"deny_command","input":"git push origin main","pattern":"git push","reason":"this command is denied by boundaries.deny_commands[0]; ask the repo owner or use an allowed command","rule":"deny_commands[0]"}]}`
	goldenDenyPathVerdict    = `{"decision":"deny","violations":[{"boundary":"boundaries.deny_paths[0]","code":"deny_path","input":"secrets/key.pem","pattern":"secrets/**","reason":"this path is denied by boundaries.deny_paths[0]; ask the repo owner or use an allowed path","rule":"deny_paths[0]"}]}`
)

// TestGuardVerdictValidManifestVerdictBytes pins the other half of Q5:
// aligning the manifest gate to validate.Run changes NOTHING about the
// verdict of a valid manifest — the served verdict JSON is byte-identical
// for the allow, the deny_commands deny and the deny_paths deny cases.
func TestGuardVerdictValidManifestVerdictBytes(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	repo, mp := guardRepo(t)
	srv, err := NewMCPServer("test", grant.NewStore("grants.yml"), repo, nil, mp)
	if err != nil {
		t.Fatalf("NewMCPServer: %v", err)
	}
	cs := connectMCPServer(t, srv)

	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"allow", map[string]any{"command": "git status"}, goldenAllowVerdict},
		{"deny command", map[string]any{"command": "git push origin main"}, goldenDenyCommandVerdict},
		{"deny path", map[string]any{"path": "secrets/key.pem"}, goldenDenyPathVerdict},
	} {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "guard_verdict", Arguments: tc.args})
		if err != nil {
			t.Fatalf("%s: guard_verdict call: %v", tc.name, err)
		}
		if res.IsError {
			t.Fatalf("%s: valid manifest returned an error result: %+v", tc.name, res)
		}
		got := strings.TrimSpace(toolResultText(t, res))
		if got != tc.want {
			t.Fatalf("%s: verdict bytes diverged:\nwant: %s\ngot:  %s", tc.name, tc.want, got)
		}
	}
}
