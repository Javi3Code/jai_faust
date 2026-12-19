package main

// Cross-repository isolation regression for S3 stale tool naming: one
// machine-wide FAUST_GRANTS file can hold grants for many repositories, so
// Store.StaleToolChanges must match entries by repo_root as well as type/name.
// Repo B must never see repo A's declared tool ids in its refusal.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const crossRepoRepoToolsManifest = `version: 1
name: alpha
short: alpha
purpose: Cross-repo fixture A declaring MCP tool identity metadata.
path: "."
tooling:
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "server-postgres"]
      tools:
        - name: query
          description: "Run a read-only SQL query"
          input_schema:
            type: object
        - name: list_tables
          description: "List tables"
          input_schema:
            type: object
`

const crossRepoRepoToolLessManifest = `version: 1
name: beta
short: beta
purpose: Cross-repo fixture B with the same MCP server name and no tools.
path: "."
tooling:
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "server-postgres"]
`

func TestS3CrossRepoStaleToolChangesAreIsolated(t *testing.T) {
	bin := faustBin(t)
	repoA := fixtureRepo(t, crossRepoRepoToolsManifest)
	repoB := fixtureRepo(t, crossRepoRepoToolLessManifest)
	grantsPath := filepath.Join(t.TempDir(), "shared-grants.yml")

	var env []string
	for _, e := range runtimeEnv(t) {
		if !strings.HasPrefix(e, "FAUST_GRANTS=") {
			env = append(env, e)
		}
	}
	env = append(env, "FAUST_GRANTS="+grantsPath)

	// Repo A: lock, then grant its MCP capability into the shared grants file.
	if r := runIn(t, bin, repoA, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("repo A suite lock exit = %d: %s", r.exit, r.stdout)
	}
	if r := runIn(t, bin, repoA, env, "grant", "--all", "--json"); r.exit != 0 {
		t.Fatalf("repo A grant --all exit = %d: %s", r.exit, r.stdout)
	}
	grantsBefore, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("read shared grants: %v", err)
	}

	// Repo B declares mcp/postgres without tools. Its refusal must not name
	// repo A's tool ids even though the shared grants file holds repo A.
	rB := runIn(t, bin, repoB, env, "mcp", "--serve")
	if rB.exit != 5 {
		t.Fatalf("repo B mcp --serve exit = %d, want 5: %s", rB.exit, rB.stdout)
	}
	if strings.Contains(rB.stdout, "mcp/postgres/query") || strings.Contains(rB.stdout, "mcp/postgres/list_tables") {
		t.Fatalf("repo B refusal leaked repo A's tool ids: %s", rB.stdout)
	}
	if strings.Contains(rB.stdout, "changed tools") {
		t.Fatalf("repo B with no tool drift must not report changed tools: %s", rB.stdout)
	}
	afterB, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("read shared grants after repo B refusal: %v", err)
	}
	if string(grantsBefore) != string(afterB) {
		t.Fatal("repo B refusal rewrote the shared grants file")
	}

	// Repo A: change ONLY the query tool description, relock, then refuse.
	drifted := strings.Replace(crossRepoRepoToolsManifest,
		`description: "Run a read-only SQL query"`,
		`description: "Run any SQL query"`, 1)
	if drifted == crossRepoRepoToolsManifest {
		t.Fatal("repo A fixture edit did not apply")
	}
	if err := os.WriteFile(filepath.Join(repoA, "jai_faust.yml"), []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, bin, repoA, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("repo A relock exit = %d: %s", r.exit, r.stdout)
	}

	rA := runIn(t, bin, repoA, env, "suite", "check", "--require-grants", "--json")
	if rA.exit != 5 {
		t.Fatalf("repo A suite check --require-grants exit = %d, want 5: %s", rA.exit, rA.stdout)
	}
	if !strings.Contains(rA.stdout, "mcp/postgres/query") {
		t.Fatalf("repo A refusal must name mcp/postgres/query: %s", rA.stdout)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(rA.stdout), &envDoc); err != nil {
		t.Fatalf("repo A refusal is not JSON: %v\n%s", err, rA.stdout)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	errMsg, _ := errObj["message"].(string)
	if strings.Contains(errMsg, "mcp/postgres/list_tables") {
		t.Fatalf("repo A refusal names unchanged tool list_tables: %s", errMsg)
	}
	details, _ := errObj["details"].(map[string]any)
	changed, _ := details["changed_tools"].([]any)
	if len(changed) != 1 || changed[0] != "mcp/postgres/query" {
		t.Fatalf("repo A error.details.changed_tools = %v, want only [mcp/postgres/query]", details["changed_tools"])
	}
	afterA, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("read shared grants after repo A refusal: %v", err)
	}
	if string(grantsBefore) != string(afterA) {
		t.Fatal("repo A refusal rewrote the shared grants file")
	}
}
