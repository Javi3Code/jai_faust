package main

// surface_depth_test.go — Q5 (odd/tasks/faust-v2.0.0.md, Fase Q): the
// per-surface validation-depth contract, pinned differentially across the
// three faces that read a manifest:
//
//   - CLI guard (verdict surface): runs validate.Run before compiling
//     boundaries; an invalid manifest is exit 2 with no verdict.
//   - MCP guard_verdict (verdict surface): ALIGNED to the CLI depth (Q5) —
//     the same manifest is refused fail-closed with an error result and no
//     verdict, and a valid manifest yields the SAME verdict on both surfaces.
//   - session/ (composition surface): decode-only by design — a manifest
//     that decodes but fails validation still composes a session document;
//     semantic validity is validate's job, not the composition face's.
//
// The differential cases: one valid manifest and one invalid (semantic-dirty
// but decodable) manifest, driven through the built binary for the CLI side
// (the runPreTool/runGuard convention of guard_prettool_test.go) and through
// a live `mcp --serve` stdio session for the MCP side (the CommandTransport
// convention of grant_test.go); the session side runs the binary's `session`
// command — the CLI face of session/ — because the session package import is
// reserved to internal/cli (TestSessionImportBoundary). Verdict surfaces must
// agree; session must not.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// depthManifest is the VALID fixture: it passes validate.Run (name/short/
// purpose/path all valid, path "." resolves to the fixture repo root) and
// declares both boundary sides.
const depthManifest = `version: 1
name: depthdemo
short: depthdemo
purpose: A demo repository for the surface depth contract test.
path: "."
boundaries:
  deny_commands:
    - "git push"
  deny_paths:
    - "secrets/**"
`

// depthDirtyManifest is the INVALID fixture: it decodes cleanly (no
// manifest.Parse issues) but fails validation — the name violates
// ^[a-z0-9][a-z0-9._-]{1,62}$ and short and purpose are missing. It is the
// case Q5 names: verdict surfaces refuse it, session/ still composes it.
const depthDirtyManifest = `version: 1
name: DepthDemo!
boundaries:
  deny_commands:
    - "git push"
  deny_paths:
    - "secrets/**"
`

// depthViolation is one violation as both surfaces serve it (the CLI
// envelope's data.violations and the MCP verdict's violations carry the same
// guard.Violation fields).
type depthViolation struct {
	Code     string `json:"code"`
	Pattern  string `json:"pattern"`
	Input    string `json:"input"`
	Boundary string `json:"boundary"`
	Rule     string `json:"rule"`
	Reason   string `json:"reason"`
}

// depthVerdict is the guard_verdict tool's output shape (decision +
// violations), decoded from the MCP result text.
type depthVerdict struct {
	Decision   string           `json:"decision"`
	Violations []depthViolation `json:"violations"`
}

// connectDepthServe starts `jai_faust mcp --serve repo` over the SDK's
// command transport and returns the connected client session (the
// grant_test.go convention).
func connectDepthServe(t *testing.T, bin, repo string, env []string) *mcp.ClientSession {
	t.Helper()
	cmd := exec.Command(bin, "mcp", "--serve", repo)
	cmd.Dir = repo
	cmd.Env = env
	client := mcp.NewClient(&mcp.Implementation{Name: "depth-test-client", Version: "test"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect mcp --serve: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// callDepthVerdict calls guard_verdict and decodes the verdict from the
// result text. An error result is returned as-is for the caller to assert on.
func callDepthVerdict(t *testing.T, cs *mcp.ClientSession, args map[string]any) (depthVerdict, *mcp.CallToolResult) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "guard_verdict", Arguments: args})
	if err != nil {
		t.Fatalf("guard_verdict call: %v", err)
	}
	var out depthVerdict
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	if !res.IsError {
		if err := json.Unmarshal([]byte(b.String()), &out); err != nil {
			t.Fatalf("decode verdict %q: %v", b.String(), err)
		}
	}
	return out, res
}

// depthCLIEnvelope decodes the CLI pre-tool envelope's data.decision and
// data.violations.
func depthCLIEnvelope(t *testing.T, r runResult) (string, []depthViolation) {
	t.Helper()
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	decision, _ := data["decision"].(string)
	raw, _ := json.Marshal(data["violations"])
	var violations []depthViolation
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &violations); err != nil {
			t.Fatalf("decode CLI violations %s: %v", raw, err)
		}
	}
	return decision, violations
}

// TestSurfaceDepthVerdictSurfacesAgreeOnValidManifest pins the aligned
// contract on the valid half: for one valid manifest and one command line,
// the CLI guard verdict path and the MCP guard_verdict path serve the SAME
// verdict — same decision, same violations field for field (deny_commands
// deny and allow).
func TestSurfaceDepthVerdictSurfacesAgreeOnValidManifest(t *testing.T) {
	bin := faustBin(t)
	env := runtimeEnv(t)
	repo := fixtureRepo(t, depthManifest)

	for _, cmdline := range []string{"git push origin main", "git status"} {
		// CLI side: `guard --stage pre-tool --json`.
		cli := runPreTool(t, bin, repo, env, cmdline, "--json")
		wantExit := 0
		if strings.HasPrefix(cmdline, "git push") {
			wantExit = 5
		}
		if cli.exit != wantExit {
			t.Fatalf("CLI guard %q: exit = %d, want %d (stdout: %s)", cmdline, cli.exit, wantExit, cli.stdout)
		}
		cliDecision, cliViolations := depthCLIEnvelope(t, cli)

		// MCP side: the same command line through guard_verdict.
		cs := connectDepthServe(t, bin, repo, env)
		mcpVerdict, res := callDepthVerdict(t, cs, map[string]any{"command": cmdline})
		if res.IsError {
			t.Fatalf("MCP guard_verdict %q: valid manifest returned an error result: %+v", cmdline, res)
		}
		if mcpVerdict.Decision != cliDecision {
			t.Fatalf("MCP guard_verdict %q: decision = %q, CLI decision = %q", cmdline, mcpVerdict.Decision, cliDecision)
		}
		if len(mcpVerdict.Violations) != len(cliViolations) {
			t.Fatalf("MCP guard_verdict %q: %d violations, CLI served %d", cmdline, len(mcpVerdict.Violations), len(cliViolations))
		}
		for i := range cliViolations {
			if mcpVerdict.Violations[i] != cliViolations[i] {
				t.Fatalf("MCP guard_verdict %q: violation %d = %+v, CLI = %+v", cmdline, i, mcpVerdict.Violations[i], cliViolations[i])
			}
		}
	}

	// The deny case must actually deny on both surfaces (the fixture is not
	// vacuously allowing): the CLI deny names the deny_commands rule.
	cli := runPreTool(t, bin, repo, env, "git push origin main", "--json")
	_, cliViolations := depthCLIEnvelope(t, cli)
	if len(cliViolations) != 1 || cliViolations[0].Rule != "deny_commands[0]" {
		t.Fatalf("CLI deny violations = %+v, want one deny_commands[0] violation", cliViolations)
	}
	cs := connectDepthServe(t, bin, repo, env)
	v, _ := callDepthVerdict(t, cs, map[string]any{"command": "git push origin main"})
	if v.Decision != "deny" || len(v.Violations) != 1 || v.Violations[0].Rule != "deny_commands[0]" {
		t.Fatalf("MCP deny verdict = %+v, want deny with one deny_commands[0] violation", v)
	}
}

// TestSurfaceDepthVerdictSurfacesRefuseInvalidManifest pins the aligned
// contract on the invalid half: for one semantic-dirty-but-decodable
// manifest, the CLI guard serves exit 2 with no verdict, `mcp --serve`
// refuses to start (exit 2, no verdict), and a server started on a valid
// manifest that is re-read against the dirty one (the tool re-reads at call
// time) returns an error result with no verdict. Verdict surfaces agree:
// neither serves a verdict for an invalid manifest.
func TestSurfaceDepthVerdictSurfacesRefuseInvalidManifest(t *testing.T) {
	bin := faustBin(t)
	env := runtimeEnv(t)

	// CLI side: exit 2, no verdict.
	repo := fixtureRepo(t, depthDirtyManifest)
	cli := runPreTool(t, bin, repo, env, "git push origin main", "--json")
	if cli.exit != 2 {
		t.Fatalf("CLI guard on invalid manifest: exit = %d, want 2 (stdout: %s)", cli.exit, cli.stdout)
	}
	doc := preToolJSON(t, cli)
	if data, ok := doc["data"].(map[string]any); ok {
		if _, hasDecision := data["decision"]; hasDecision {
			t.Fatalf("CLI guard on invalid manifest served a verdict: %s", cli.stdout)
		}
	}

	// MCP side: `mcp --serve` refuses to start on the invalid manifest.
	serve := runIn(t, bin, repo, env, "mcp", "--serve", repo)
	if serve.exit != 2 {
		t.Fatalf("mcp --serve on invalid manifest: exit = %d, want 2 (stdout: %s)", serve.exit, serve.stdout)
	}
	if strings.Contains(serve.stdout, `"decision"`) {
		t.Fatalf("mcp --serve on invalid manifest served a verdict: %s", serve.stdout)
	}

	// MCP tool level: a server started on the VALID manifest, then the
	// manifest replaced with the dirty one — the tool re-reads at call time,
	// so the next call fails closed with an error result and no verdict.
	repo2 := fixtureRepo(t, depthManifest)
	cs := connectDepthServe(t, bin, repo2, env)
	if v, res := callDepthVerdict(t, cs, map[string]any{"command": "git status"}); res.IsError || v.Decision != "allow" {
		t.Fatalf("pre-corruption call: verdict = %+v, err result = %v, want allow", v, res.IsError)
	}
	if err := os.WriteFile(filepath.Join(repo2, "jai_faust.yml"), []byte(depthDirtyManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	v, res := callDepthVerdict(t, cs, map[string]any{"command": "git status"})
	if !res.IsError {
		t.Fatalf("post-corruption call: a semantically invalid manifest was served a verdict: %+v", v)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	if strings.Contains(b.String(), `"decision"`) {
		t.Fatalf("post-corruption call: the error result carries a verdict: %s", b.String())
	}
}

// TestSurfaceDepthSessionStaysDecodeOnly pins the composition face's half of
// the contract: session/ is decode-only — the SAME semantic-dirty-but-
// decodable manifest that both verdict surfaces refuse still composes a
// session document carrying its declared boundaries. Semantic validity is
// validate's job; the composition face never runs it (SPEC §8). Driven
// through the binary's `session` command (the CLI face of session/): the
// session package import is reserved to internal/cli, so the differential
// test exercises the same composition through the served surface.
func TestSurfaceDepthSessionStaysDecodeOnly(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, depthDirtyManifest)

	r := runFaust(t, bin, repo, "session", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("session --json on the semantic-dirty-but-decodable manifest: exit = %d, want 0 (stdout: %q stderr: %q) — session/ must stay decode-only", r.exit, r.stdout, r.stderr)
	}
	var doc struct {
		Data struct {
			Rules struct {
				DenyCommands []struct {
					Pattern string `json:"pattern"`
				} `json:"deny_commands"`
				DenyPaths []struct {
					Pattern string `json:"pattern"`
				} `json:"deny_paths"`
			} `json:"rules"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatalf("decode session envelope: %v (%s)", err, r.stdout)
	}
	if len(doc.Data.Rules.DenyCommands) != 1 || doc.Data.Rules.DenyCommands[0].Pattern != "git push" {
		t.Fatalf("session rules deny_commands = %+v, want the declared git push entry", doc.Data.Rules.DenyCommands)
	}
	if len(doc.Data.Rules.DenyPaths) != 1 || doc.Data.Rules.DenyPaths[0].Pattern != "secrets/**" {
		t.Fatalf("session rules deny_paths = %+v, want the declared secrets/** entry", doc.Data.Rules.DenyPaths)
	}
}
