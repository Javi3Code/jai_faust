package suite

// The declared check set as a capability (S24). Two properties are load-bearing
// and a change to either one reopens the hole T64 closes:
//
//   - the capability exists for every repository that declares at least one
//     check, with or without any other capability, so a checks-only repo can
//     never execute its commands ungranted;
//   - its fingerprint is a pure function of the resolved check set and not of
//     the machine: faust.lock is committed, so the same manifest must resolve to
//     the same fingerprint under two different repository roots (invariant 5),
//     while a change to any byte of the set must resolve to a different one
//     (fail-closed drift).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/baseline"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

const checksCapabilityManifest = `version: 1
name: demo
short: demo
purpose: Declared checks capability test repository.
path: "."
commands:
  test: go test ./...
  build:
    cmd: go build ./...
    cwd: sub
    timeout_s: 7
    env:
      B_VAR: b
verification:
  checks:
    - test -f marker
`

func parseChecksManifest(t *testing.T, body string) *manifest.Manifest {
	t.Helper()
	m, issues := manifest.Parse([]byte(body))
	if len(issues) > 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	if m == nil {
		t.Fatal("manifest did not decode")
	}
	return m
}

func findCapability(caps []Capability, id string) *Capability {
	for i := range caps {
		if caps[i].ID == id {
			return &caps[i]
		}
	}
	return nil
}

func TestDeclaredChecksResolveAsOneCapability(t *testing.T) {
	m := parseChecksManifest(t, checksCapabilityManifest)

	one := findCapability(Resolve(m, "/scratch/machine-a/repo"), baseline.CheckSetID)
	if one == nil {
		t.Fatalf("a repository declaring checks must resolve %s", baseline.CheckSetID)
	}
	if one.Type != "checks" || one.Name != "declared" {
		t.Fatalf("capability = %+v, want type checks name declared", one)
	}
	if !strings.HasPrefix(one.Fingerprint, "sha256:") || len(one.Fingerprint) != len("sha256:")+64 {
		t.Fatalf("fingerprint %q must be sha256:<64 hex>", one.Fingerprint)
	}

	// The document carries every field that decides what would execute.
	raw, ok := one.Doc["checks"].([]any)
	if !ok || len(raw) != 3 {
		t.Fatalf("doc.checks = %v, want the three declared checks", one.Doc["checks"])
	}
	build, _ := raw[1].(map[string]any)
	if build["name"] != "commands.build" || build["cmd"] != "go build ./..." || build["cwd"] != "sub" {
		t.Fatalf("commands.build document = %v", build)
	}
	if build["timeout_s"] != 7 {
		t.Fatalf("commands.build timeout_s = %v, want 7", build["timeout_s"])
	}
	env, _ := build["env"].(map[string]any)
	if env["B_VAR"] != "b" {
		t.Fatalf("commands.build env = %v, want the declared value", build["env"])
	}

	// Same manifest, different machine and path: same fingerprint, because the
	// document carries the declared cwd and never the resolved absolute path.
	two := findCapability(Resolve(m, "/scratch/machine-b/other-checkout"), baseline.CheckSetID)
	if two == nil {
		t.Fatalf("second resolution lost %s", baseline.CheckSetID)
	}
	if two.Fingerprint != one.Fingerprint {
		t.Fatalf("the fingerprint depends on the repository path: %s != %s", one.Fingerprint, two.Fingerprint)
	}
}

func TestDeclaredCheckDriftYieldsADifferentFingerprint(t *testing.T) {
	one := findCapability(Resolve(parseChecksManifest(t, checksCapabilityManifest), "/scratch/repo"), baseline.CheckSetID)
	if one == nil {
		t.Fatal("no check-set capability to compare")
	}

	// One byte of one check: one more space inside the test command.
	drifted := strings.Replace(checksCapabilityManifest, "go test ./...", "go test  ./...", 1)
	if drifted == checksCapabilityManifest {
		t.Fatal("the fixture no longer contains the check this test edits")
	}
	two := findCapability(Resolve(parseChecksManifest(t, drifted), "/scratch/repo"), baseline.CheckSetID)
	if two == nil {
		t.Fatal("no check-set capability after drift")
	}
	if two.Fingerprint == one.Fingerprint {
		t.Fatalf("one byte of a declared check left the fingerprint unchanged: %s", one.Fingerprint)
	}
}

func TestNoDeclaredChecksMeansNoCheckSetCapability(t *testing.T) {
	// Nothing declared means nothing to execute, so there is nothing to grant
	// and no row to review (S14: the short path stays one invocation).
	m := parseChecksManifest(t, "version: 1\nname: demo\nshort: demo\npurpose: No checks declared here.\npath: \".\"\n")
	if cap := findCapability(Resolve(m, "/scratch/repo"), baseline.CheckSetID); cap != nil {
		t.Fatalf("a repository with no declared checks resolved %+v", cap)
	}
}

const mcpToolsManifest = `version: 1
name: demo
short: demo
purpose: MCP declared tool identity metadata.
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
            properties:
              sql:
                type: string
            required: [sql]
        - name: list_tables
          description: "List tables"
          input_schema:
            type: object
`

// The MCP capability document always carries a canonical per-tool digest list
// (empty when no tools are declared), so every existing MCP grant becomes stale
// by design, and a description-only change alters only that tool's digest and
// the capability fingerprint.
func TestMCPToolDigestsInFingerprintDocument(t *testing.T) {
	m := parseChecksManifest(t, mcpToolsManifest)
	caps := Resolve(m, "/scratch/repo")
	cap := findCapability(caps, "mcp/postgres")
	if cap == nil {
		t.Fatal("mcp/postgres capability missing")
	}

	raw, ok := cap.Doc["tools"].(interface{})
	if !ok || raw == nil {
		t.Fatalf("mcp capability doc lacks tools field: %v", cap.Doc)
	}
	gotTools, _ := raw.([]manifest.ToolIdentity)
	if len(gotTools) != 2 {
		t.Fatalf("doc.tools = %#v, want two tool identities", raw)
	}
	if gotTools[0].ID != "mcp/postgres/list_tables" || gotTools[1].ID != "mcp/postgres/query" {
		t.Fatalf("tool identities not sorted by id: %+v", gotTools)
	}
	for _, tool := range gotTools {
		if !strings.HasPrefix(tool.Digest, "sha256:") || len(tool.Digest) != len("sha256:")+64 {
			t.Fatalf("tool %s digest %q must be sha256:<64 hex>", tool.ID, tool.Digest)
		}
	}

	// The query digest is the canonical sha256 over name, description and
	// input schema with sorted JSON keys.
	queryDoc := map[string]any{
		"name":        "query",
		"description": "Run a read-only SQL query",
		"input_schema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"sql": map[string]any{"type": "string"},
			},
			"required": []any{"sql"},
		},
	}
	b, err := json.Marshal(queryDoc)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	wantDigest := "sha256:" + hex.EncodeToString(sum[:])
	if gotTools[1].Digest != wantDigest {
		t.Fatalf("query digest = %s, want canonical sha256 %s", gotTools[1].Digest, wantDigest)
	}

	// One description change: new fingerprint, only the query digest changes.
	drifted := strings.Replace(mcpToolsManifest, "Run a read-only SQL query", "Run any SQL query", 1)
	m2 := parseChecksManifest(t, drifted)
	cap2 := findCapability(Resolve(m2, "/scratch/repo"), "mcp/postgres")
	if cap2 == nil {
		t.Fatal("mcp/postgres capability missing after drift")
	}
	if cap2.Fingerprint == cap.Fingerprint {
		t.Fatalf("description-only tool change left fingerprint unchanged: %s", cap.Fingerprint)
	}
	got2, _ := cap2.Doc["tools"].([]manifest.ToolIdentity)
	if len(got2) != 2 || got2[0].Digest != gotTools[0].Digest {
		t.Fatalf("unchanged tool digest drifted: before %+v after %+v", gotTools, got2)
	}
	if got2[1].Digest == gotTools[1].Digest {
		t.Fatalf("changed tool description left query digest unchanged: %s", got2[1].Digest)
	}

	// Even with no declared tools the document carries an empty tool list:
	// the pre-tool fingerprint is therefore stale by design.
	noTools := parseChecksManifest(t, "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n"+
		"tooling:\n  mcp:\n    - name: postgres\n      transport: stdio\n      command: npx\n")
	capNoTools := findCapability(Resolve(noTools, "/scratch/repo"), "mcp/postgres")
	if capNoTools == nil {
		t.Fatal("mcp/postgres capability missing without tools")
	}
	if _, ok := capNoTools.Doc["tools"]; !ok {
		t.Fatalf("mcp doc must always carry tools (empty list when none declared): %v", capNoTools.Doc)
	}
	legacyDoc := map[string]any{
		"type": "mcp", "name": "postgres", "transport": "stdio",
		"command": "npx", "args": []string{}, "env_allow": []string(nil),
	}
	legacyDoc["command"] = "npx"
	if Fingerprint(legacyDoc) == capNoTools.Fingerprint {
		t.Fatalf("fingerprint with empty tools list matches the legacy tool-less document: %s", capNoTools.Fingerprint)
	}
}
