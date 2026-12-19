package main

// Grant and MCP tests (T37/T38/S10, v4 grant boundary).
// Hermetic: every test gets its own HOME, config dir, state dir and repo temp dir.
// Covers: 0600 mode, drift fail-closed, idempotency, --list --json, exit codes.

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

const grantManifest = `version: 1
name: test
short: test
purpose: A test repository for jai_faust grant/mcp tests.
path: "."
services:
  - name: greeter
    cmd: echo READY; sleep 30
    readiness:
      log:
        pattern: READY
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
`

// grantRepo builds a hermetic fixture repo with the grant manifest.
func grantRepo(t *testing.T) string {
	t.Helper()
	return fixtureRepo(t, grantManifest)
}

// ---- 0600 mode test ----

func TestGrantsFileWrongModeExit2(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// Create a grants file with wrong mode (0644).
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if err := os.MkdirAll(filepath.Dir(grantsPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(grantsPath, []byte("version: 1\ngrants: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// grant --list should fail with exit 2 (config_invalid).
	r := runIn(t, bin, repo, env, "grant", "--list", "--json")
	if r.exit != 2 {
		t.Fatalf("expected exit 2, got %d: %s", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "config_invalid") {
		t.Fatalf("expected config_invalid error, got: %s", r.stdout)
	}
}

// ---- drift test: manifest changed → grant stale ----

func TestGrantDriftStaleStatus(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// Grant all capabilities.
	r := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --all failed: %s", r.stdout)
	}

	// First verify grant --list works.
	r = runIn(t, bin, repo, env, "grant", "--list", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --list failed: %s", r.stdout)
	}
	var listData struct {
		Data struct {
			Grants []struct {
				Status string `json:"status"`
			} `json:"grants"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(r.stdout), &listData)
	if len(listData.Data.Grants) == 0 {
		t.Fatalf("expected at least one grant after grant --all, got 0. stdout: %s", r.stdout)
	}

	// Modify the manifest (change the mcp command).
	modified := strings.Replace(grantManifest, `command: echo`, `command: echo-modified`, 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}

	// grant --list should show stale status.
	r = runIn(t, bin, repo, env, "grant", "--list", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --list after modify failed: %s", r.stdout)
	}
	json.Unmarshal([]byte(r.stdout), &listData)
	if len(listData.Data.Grants) == 0 {
		t.Fatalf("expected at least one grant after manifest modify, got 0. stdout: %s", r.stdout)
	}
	// At least one grant should be stale (the mcp one whose fingerprint changed).
	foundStale := false
	for _, g := range listData.Data.Grants {
		if g.Status == "stale" {
			foundStale = true
			break
		}
	}
	if !foundStale {
		t.Fatalf("expected stale status after manifest change, got: %+v", listData.Data.Grants)
	}
}

// ---- up fails without grants (exit 5, no spawn) ----

func TestUpWithoutGrantsExit5NoSpawn(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// No grants file exists. up should exit 5.
	r := runIn(t, bin, repo, env, "up", "--json")
	if r.exit != 5 {
		t.Fatalf("expected exit 5, got %d: %s", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "ungranted") {
		t.Fatalf("expected ungranted, got: %s", r.stdout)
	}
	// Verify no child process was spawned: no pidfiles.
	pidFiles := pidFiles(t, env)
	if len(pidFiles) > 0 {
		t.Fatalf("expected no pidfiles, got %d", len(pidFiles))
	}
}

// ---- idempotent grant add ----

func TestGrantAddIdempotent(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// First grant --all: writes grants.
	r1 := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r1.exit != 0 {
		t.Fatalf("first grant --all failed: %s", r1.stdout)
	}
	var data1 struct {
		Data struct {
			Changed bool `json:"changed"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(r1.stdout), &data1)
	if !data1.Data.Changed {
		t.Fatal("expected changed:true on first grant")
	}

	// Second grant --all: no-op (already granted).
	r2 := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r2.exit != 0 {
		t.Fatalf("second grant --all failed: %s", r2.stdout)
	}
	var data2 struct {
		Data struct {
			Changed bool `json:"changed"`
			Wrote   bool `json:"wrote"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r2.stdout), &data2); err != nil {
		t.Fatalf("cannot parse second grant: %v", err)
	}
	if data2.Data.Changed {
		t.Fatalf("expected changed:false on second grant (idempotent), got changed:%v wrote:%v\nstdout: %s", data2.Data.Changed, data2.Data.Wrote, r2.stdout)
	}
}

// ---- grant --all followed by --list shows grants ----

func TestGrantAllThenList(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	r := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --all failed: %s", r.stdout)
	}

	// Verify grants file exists.
	cfgDir := envConfigDir(env)
	grantsPath := filepath.Join(cfgDir, "grants.yml")
	if _, err := os.Stat(grantsPath); err != nil {
		t.Fatalf("grants file should exist: %v", err)
	}

	// grant --list should show grants.
	r = runIn(t, bin, repo, env, "grant", "--list", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --list failed: %s", r.stdout)
	}
	var listData struct {
		Data struct {
			Grants []struct {
				Fingerprint string `json:"fingerprint"`
			} `json:"grants"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(r.stdout), &listData)
	if len(listData.Data.Grants) == 0 {
		t.Fatalf("expected at least one grant, got %d. stdout: %s", len(listData.Data.Grants), r.stdout)
	}
}

// ---- mcp --list --json parses valid ----

func TestMcpListJSONValid(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	r := runIn(t, bin, repo, env, "mcp", "--list", "--json")
	if r.exit != 0 {
		t.Fatalf("mcp --list failed: exit %d: %s", r.exit, r.stdout)
	}
	var env2 map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env2); err != nil {
		t.Fatalf("mcp --list --json is not valid JSON: %v\nstdout: %s", err, r.stdout)
	}
	// Check envelope shape.
	if env2["schema"] != "faust/v1" {
		t.Fatalf("expected schema faust/v1, got %v", env2["schema"])
	}
	data, ok := env2["data"].(map[string]any)
	if !ok {
		t.Fatal("data is not an object")
	}
	caps, ok := data["capabilities"].([]any)
	if !ok || len(caps) == 0 {
		t.Fatal("expected at least one capability")
	}
}

// ---- mcp --serve exits 5 without grants ----

func TestMcpServeWithoutGrantsExit5(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// No grants: mcp --serve should exit 5 (fail-closed).
	// mcp --serve uses stdio transport, not JSON.
	r := runIn(t, bin, repo, env, "mcp", "--serve")
	if r.exit != 5 {
		t.Fatalf("expected exit 5, got %d: %s", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "capability not granted") {
		t.Fatalf("expected ungranted, got: %s", r.stdout)
	}
}

// ---- grant --revoke removes grant ----

func TestGrantRevokeRemovesGrant(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// Grant all.
	r := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --all failed: %s", r.stdout)
	}

	// Get a fingerprint from the list.
	r = runIn(t, bin, repo, env, "grant", "--list", "--json")
	var listData struct {
		Data struct {
			Grants []struct {
				Fingerprint string `json:"fingerprint"`
			} `json:"grants"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(r.stdout), &listData)
	if len(listData.Data.Grants) == 0 {
		t.Fatal("expected at least one grant")
	}
	fp := listData.Data.Grants[0].Fingerprint

	// Revoke it.
	r = runIn(t, bin, repo, env, "grant", "--revoke", fp, "--json")
	if r.exit != 0 {
		t.Fatalf("grant --revoke failed: %s", r.stdout)
	}

	// Verify it's gone.
	r = runIn(t, bin, repo, env, "grant", "--list", "--json")
	json.Unmarshal([]byte(r.stdout), &listData)
	for _, g := range listData.Data.Grants {
		if g.Fingerprint == fp {
			t.Fatal("grant still present after revoke")
		}
	}
}

// ---- grant --revoke absent grant exits 3 ----

func TestGrantRevokeAbsentExit3(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// Revoke a fingerprint that doesn't exist.
	r := runIn(t, bin, repo, env, "grant", "--revoke", "sha256:nonexistent", "--json")
	if r.exit != 3 {
		t.Fatalf("expected exit 3, got %d: %s", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "not_found") {
		t.Fatalf("expected not_found, got: %s", r.stdout)
	}
}

// ---- suite check --require-grants ----

func TestSuiteCheckRequireGrantsExit5(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	// Lock first.
	r := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if r.exit != 0 {
		t.Fatalf("suite lock failed: %s", r.stdout)
	}

	// suite check --require-grants without grants should exit 5.
	r = runIn(t, bin, repo, env, "suite", "check", "--require-grants", "--json")
	if r.exit != 5 {
		t.Fatalf("expected exit 5, got %d: %s", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "ungranted") {
		t.Fatalf("expected ungranted, got: %s", r.stdout)
	}
}

// ---- grant --add --dry-run writes nothing ----

func TestGrantAddDryRunNoWrite(t *testing.T) {
	repo := grantRepo(t)
	env := hermeticEnv(t)
	bin := faustBin(t)

	r := runIn(t, bin, repo, env, "grant", "--add", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --add --dry-run failed: %s", r.stdout)
	}
	// Verify no grants file was created.
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err == nil {
		t.Fatal("grants file should not exist after dry-run")
	}
}

// ---- helper ----

func envConfigDir(env []string) string {
	for _, e := range env {
		if strings.HasPrefix(e, "FAUST_CONFIG_DIR=") {
			return strings.TrimPrefix(e, "FAUST_CONFIG_DIR=")
		}
	}
	return ""
}

// ---- S3: mcp --serve refusal names the changed tool id --------------------

const grantToolsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository with declared MCP tools.
path: "."
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
      tools:
        - name: query
          description: "Run a read-only query"
          input_schema:
            type: object
            properties:
              sql:
                type: string
`

func TestMcpServeRefusalNamesChangedToolID(t *testing.T) {
	repo := fixtureRepo(t, grantToolsManifest)
	env := runtimeEnv(t)
	bin := faustBin(t)

	if r := runIn(t, bin, repo, env, "grant", "--all", "--json"); r.exit != 0 {
		t.Fatalf("grant --all exit = %d: %s", r.exit, r.stdout)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	// Change ONLY the declared tool description.
	drifted := strings.Replace(grantToolsManifest,
		`description: "Run a read-only query"`,
		`description: "Run any query"`, 1)
	if drifted == grantToolsManifest {
		t.Fatal("fixture edit did not apply")
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "mcp", "--serve")
	if r.exit != 5 {
		t.Fatalf("mcp --serve after tool change exit = %d, want 5: %s", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "mcp/demo/query") {
		t.Fatalf("mcp --serve refusal must name changed tool id mcp/demo/query: %s", r.stdout)
	}
	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("mcp --serve refusal rewrote grants.yml")
	}
}

// ---- S4.1/S4.3: live revocation end to end, no restart ----

// TestMcpServeRefusesRevokedGrantOnNextCallWithoutRestart pins S4.1/S4.3 over
// the real binary: a `jai_faust mcp --serve` stdio session stays up while a second
// process (`jai_faust grant --revoke`, run with runIn) rewrites grants.yml mid-
// session. The next tools/call is refused naming the capability — no restart,
// no new exit code — the tool stays registered (the refusal is a named result,
// not method-not-found), and the served session writes nothing.
func TestMcpServeRefusesRevokedGrantOnNextCallWithoutRestart(t *testing.T) {
	repo := grantRepo(t)
	env := runtimeEnv(t)
	bin := faustBin(t)

	if r := runIn(t, bin, repo, env, "grant", "--allow", "mcp/demo", repo); r.exit != 0 {
		t.Fatalf("grant --allow mcp/demo: exit %d: %s", r.exit, r.stdout)
	}
	if r := runIn(t, bin, repo, env, "grant", "--allow", "services/greeter", repo); r.exit != 0 {
		t.Fatalf("grant --allow services/greeter: exit %d: %s", r.exit, r.stdout)
	}
	r := runIn(t, bin, repo, env, "mcp", "--list", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("mcp --list --json: exit %d: %s", r.exit, r.stdout)
	}
	var probe struct {
		Data struct {
			Capabilities []struct {
				ID          string `json:"id"`
				Fingerprint string `json:"fingerprint"`
			} `json:"capabilities"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &probe); err != nil {
		t.Fatalf("mcp --list --json: %v\n%s", err, r.stdout)
	}
	if len(probe.Data.Capabilities) != 1 || probe.Data.Capabilities[0].Fingerprint == "" {
		t.Fatalf("mcp --list --json = %s", r.stdout)
	}
	fp := probe.Data.Capabilities[0].Fingerprint
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")

	ctx := context.Background()
	cmd := exec.Command(bin, "mcp", "--serve", repo)
	cmd.Dir = repo
	cmd.Env = env
	client := mcp.NewClient(&mcp.Implementation{Name: "faust-test-client", Version: "test"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect mcp --serve: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil || res.IsError {
		t.Fatalf("granted mcp_demo call failed: err=%v res=%+v", err, res)
	}

	// A second process revokes the grant while the server runs.
	rr := runIn(t, bin, repo, env, "grant", "--revoke", fp, "--json")
	if rr.exit != 0 {
		t.Fatalf("grant --revoke %s: exit %d: %s", fp, rr.exit, rr.stdout)
	}
	rewritten, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("grants.yml must still exist with the other grant: %v", err)
	}

	res, err = cs.CallTool(ctx, &mcp.CallToolParams{Name: "mcp_demo"})
	if err != nil {
		t.Fatalf("revoked call must be a tool result naming the capability, not %v", err)
	}
	if !res.IsError {
		t.Fatalf("revoked mcp_demo call was served by the running server: %+v", res)
	}
	var refusal strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			refusal.WriteString(tc.Text)
		}
	}
	if !strings.Contains(refusal.String(), "capability not granted: mcp/demo") {
		t.Fatalf("refusal = %q, want it to name mcp/demo", refusal.String())
	}

	tools, err := cs.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("tools/list after revocation: %v", err)
	}
	found := false
	for _, tool := range tools.Tools {
		if tool.Name == "mcp_demo" {
			found = true
		}
	}
	if !found {
		t.Fatal("mcp_demo vanished from tools/list after revocation: the refusal must stay by name, not method-not-found")
	}

	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(rewritten) {
		t.Fatalf("the served session rewrote grants.yml:\nwant:\n%s\ngot:\n%s", rewritten, after)
	}
}
