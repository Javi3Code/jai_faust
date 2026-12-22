package cli

// `jai_faust agent` golden tests (harness-major T4, second bounded unit of
// S4): the visual identity (ASCII white-ball-with-eyes banner with gadget
// slots) and the read-only suggested-config fragment. The surface stays
// NON-RESIDENT (invariant 11: prints and exits, no daemon, no spawn, no
// .git/ write) and read-only (invariant 9); the JSON face is additive —
// every pre-existing data key is preserved and `suggested_config` is new.
//
// Every test keeps its state in t.TempDir() through hermeticCLI, so the
// machine config and the grants file never touch the real home directory.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const agentDeclaredManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
services:
  - name: db
    cmd: docker compose up -d db
    readiness:
      port: 5432
hooks:
  pre_commit: scripts/hooks/pre-commit.sh
procedures:
  - id: release
    triggers: [release]
    when: task_match
    path: docs/release.md
budgets:
  max_tokens: 1000
`

const agentBareManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// agentTreeSnapshot records the full file tree (relative paths and contents)
// of dir so a non-resident run can be proven not to change anything.
func agentTreeSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snap[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// agentDeclaredRepo returns a hermetic repo carrying the declared manifest
// plus the files the hook and procedure declarations reference (validation
// checks containment and existence).
func agentDeclaredRepo(t *testing.T) string {
	t.Helper()
	repo := envelopeFixtureRepo(t, agentDeclaredManifest)
	for path, content := range map[string]string{
		"scripts/hooks/pre-commit.sh": "#!/bin/sh\nexit 0\n",
		"docs/release.md":             "# Release\n",
	} {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// TestAgentTextBannerAndSuggestedConfig: the text face leads with the
// companion banner, mounts one gadget per declared surface family plus one
// per service, and carries the read-only suggested-config fragment.
func TestAgentTextBannerAndSuggestedConfig(t *testing.T) {
	hermeticCLI(t)
	repo := agentDeclaredRepo(t)

	code, stdout := runCLI(t, "agent", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	for _, want := range []string{
		"     .-\"\"\"-.",
		"    /  o o  \\",
		"   |    -    |",
		"    \\  \\__/  /",
		"     '-...-'",
		"gadgets: [hook] [procedure] [budget] [service:db]",
		"suggested config:",
		"# faust suggested config",
		"  services: [db]",
		"  hooks: [pre_commit]",
		"  procedures: [release]",
		"    max_tokens: 1000",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("agent text missing %q:\n%s", want, stdout)
		}
	}
}

// TestAgentJSONAdditiveKeys: the --json face preserves every pre-existing
// data key and adds `suggested_config` additively.
func TestAgentJSONAdditiveKeys(t *testing.T) {
	hermeticCLI(t)
	repo := agentDeclaredRepo(t)

	code, stdout := runCLI(t, "agent", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if doc["schema"] != "faust/v1" || doc["command"] != "agent" || doc["ok"] != true {
		t.Fatalf("envelope wrong: %s", stdout)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	// The pre-existing keys (the absence floor).
	for _, key := range []string{"manifest", "services", "hooks", "procedures", "budgets", "companion", "steps"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("data.%s missing (existing key must be preserved): %s", key, stdout)
		}
	}
	// The new additive key.
	sug, ok := data["suggested_config"].(string)
	if !ok || sug == "" {
		t.Fatalf("data.suggested_config missing or empty: %s", stdout)
	}
	for _, want := range []string{"companion:", "manifest: jai_faust.yml", "services: [db]", "hooks: [pre_commit]", "procedures: [release]", "max_tokens: 1000"} {
		if !strings.Contains(sug, want) {
			t.Fatalf("suggested_config missing %q:\n%s", want, sug)
		}
	}
	budgets, _ := data["budgets"].(map[string]any)
	if budgets == nil || budgets["max_tokens"] != float64(1000) {
		t.Fatalf("budgets wrong: %v", data["budgets"])
	}
}

// TestAgentBareMinimal: a bare manifest still works — minimal banner (no
// gadgets), minimal suggested config, every list an empty array, budgets
// omitted, exit 0.
func TestAgentBareMinimal(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, agentBareManifest)

	code, stdout := runCLI(t, "agent", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "gadgets: none declared") {
		t.Fatalf("bare manifest must render the minimal banner:\n%s", stdout)
	}
	if !strings.Contains(stdout, "suggested config:") {
		t.Fatalf("bare manifest must carry the suggested config:\n%s", stdout)
	}

	code, stdout = runCLI(t, "agent", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	data, _ := doc["data"].(map[string]any)
	for _, key := range []string{"services", "hooks", "procedures"} {
		arr, ok := data[key].([]any)
		if !ok || len(arr) != 0 {
			t.Fatalf("data.%s must be an empty array, never null: %v", key, data[key])
		}
	}
	if _, ok := data["budgets"]; ok {
		t.Fatalf("budgets key must be omitted when undeclared: %s", stdout)
	}
	sug, _ := data["suggested_config"].(string)
	if strings.Contains(sug, "services:") || strings.Contains(sug, "hooks:") || strings.Contains(sug, "procedures:") {
		t.Fatalf("bare suggested config must name no surfaces:\n%s", sug)
	}
	if !strings.Contains(sug, "manifest: jai_faust.yml") {
		t.Fatalf("bare suggested config must name the manifest:\n%s", sug)
	}
}

// TestAgentNonResidentDeterministic: two runs are byte-identical and the
// repository tree never changes (no daemon, no spawn, no write — invariant
// 11; read-only — invariant 9).
func TestAgentNonResidentDeterministic(t *testing.T) {
	hermeticCLI(t)
	repo := agentDeclaredRepo(t)

	before := agentTreeSnapshot(t, repo)
	code1, out1 := runCLI(t, "agent", repo)
	code2, out2 := runCLI(t, "agent", repo)
	after := agentTreeSnapshot(t, repo)

	if code1 != 0 || code2 != 0 {
		t.Fatalf("exit codes = %d, %d; want 0, 0", code1, code2)
	}
	if out1 != out2 {
		t.Fatalf("two runs differ:\n--- first ---\n%s\n--- second ---\n%s", out1, out2)
	}
	if len(before) != len(after) {
		t.Fatalf("tree changed: %d files before, %d after", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			t.Fatalf("tree file %q changed by a read-only run", path)
		}
	}
}

// TestAgentExitCodesUnchanged pins the exit-code floor (no meaning change):
// 0 ok, 1 usage (too many arguments), 2 config_invalid (invalid manifest),
// 3 not_found (no manifest).
func TestAgentExitCodesUnchanged(t *testing.T) {
	hermeticCLI(t)

	// 1 usage: two positional arguments.
	repo := envelopeFixtureRepo(t, agentBareManifest)
	if code, _ := runCLI(t, "agent", repo, repo); code != 1 {
		t.Fatalf("too many arguments: exit = %d, want 1", code)
	}

	// 3 not_found: a path with no manifest.
	empty := t.TempDir()
	if code, _ := runCLI(t, "agent", empty); code != 3 {
		t.Fatalf("no manifest: exit = %d, want 3", code)
	}

	// 2 config_invalid: a manifest that fails validation.
	bad := envelopeFixtureRepo(t, "version: 1\nbogus_key: true\n")
	if code, _ := runCLI(t, "agent", bad); code != 2 {
		t.Fatalf("invalid manifest: exit = %d, want 2", code)
	}
}
