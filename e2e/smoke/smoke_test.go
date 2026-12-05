package smoke

// End-to-end smoke over the committed A/B fixture (T30/S9): builds the faust
// binary once and drives the v1 read surface — validate, ls, show, schema —
// plus init — against a DISPOSABLE COPY of e2e/lab/contract in t.TempDir().
// The committed fixture is never mutated and nothing is ever added under
// e2e/lab/ (e2e/lab/PROTOCOL.md fixture-integrity rule): this test reads the
// fixture, it does not extend it.
//
// The mini JSON Schema validator in cmd/faust/schema_test.go lives in
// package main and is not importable, so the schema-vs-fixture assertion here
// is a focused re-check of the shape the emitted manifest_schema claims
// (strict root, version enum, required fields, commands/boundaries shape)
// rather than a full validator duplicate.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"gopkg.in/yaml.v3"
)

const fixtureRel = "e2e/lab/contract"

// ---- binary: build once, or honor FAUST_BIN -------------------------------

var (
	binOnce sync.Once
	binPath string
	binErr  error
)

func faustBin(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("FAUST_BIN"); p != "" {
		return p
	}
	binOnce.Do(func() {
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			binErr = err
			return
		}
		dir, err := os.MkdirTemp("", "faust-smoke-bin-")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "faust")
		build := exec.Command("go", "build", "-o", binPath, "./cmd/faust")
		build.Dir = repoRoot
		out, err := build.CombinedOutput()
		if err != nil {
			binErr = fmt.Errorf("build faust binary: %v: %s", err, out)
			return
		}
	})
	if binErr != nil {
		t.Fatalf("%v", binErr)
	}
	return binPath
}

// ---- fixture copy ----------------------------------------------------------

// copyFixture copies the committed fixture into a fresh temp dir and returns
// the copy. The source is only ever read.
func copyFixture(t *testing.T) string {
	t.Helper()
	src, err := filepath.Abs(filepath.Join("..", "..", fixtureRel))
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copy fixture %s -> %s: %v", src, dst, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "faust.yml")); err != nil {
		t.Fatalf("fixture copy is missing faust.yml: %v", err)
	}
	return dst
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}

// ---- run helpers -----------------------------------------------------------

type runResult struct {
	exit   int
	stdout string
	stderr string
}

func runFaust(t *testing.T, bin string, dir string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	// Hermetic: the binary must never read or write the real home dir.
	home := t.TempDir()
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "FAUST_") {
			env = append(env, e)
		}
	}
	env = append(env, "HOME="+home)
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// requireEnvelope asserts stdout is exactly one faust/v1 envelope for the
// given command with ok=true, and returns the parsed document.
func requireEnvelope(t *testing.T, r runResult, cmd string) map[string]any {
	t.Helper()
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty on success, got %q", r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" || env["command"] != cmd || env["ok"] != true || env["error"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
	return env
}

// ---- the smoke itself ------------------------------------------------------

func TestSmokeValidateJSONOnFixtureCopy(t *testing.T) {
	repo := copyFixture(t)
	env := requireEnvelope(t, runFaust(t, faustBin(t), repo, "validate", "--json"), "validate")
	data, ok := env["data"].(map[string]any)
	if !ok || data["short"] != "greeter" || data["name"] != "lab.greeter" {
		t.Fatalf("validate data wrong for the fixture: %v", env["data"])
	}
}

func TestSmokeLsAndShowJSONOnFixtureCopy(t *testing.T) {
	repo := copyFixture(t)
	envLS := requireEnvelope(t, runFaust(t, faustBin(t), repo, "ls", "--json"), "ls")
	if _, ok := envLS["data"]; !ok {
		t.Fatalf("ls envelope has no data: %v", envLS)
	}
	envShow := requireEnvelope(t, runFaust(t, faustBin(t), repo, "show", "--json"), "show")
	if _, ok := envShow["data"]; !ok {
		t.Fatalf("show envelope has no data: %v", envShow)
	}
}

func TestSmokeShowAgentsMDOnFixtureCopy(t *testing.T) {
	repo := copyFixture(t)
	r := runFaust(t, faustBin(t), repo, "show", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, marker := range []string{"<!-- faust:begin -->", "<!-- faust:end -->"} {
		if !strings.Contains(r.stdout, marker) {
			t.Fatalf("agents-md output missing marker %q: %q", marker, r.stdout)
		}
	}
	if !strings.Contains(r.stdout, "faust.yml") {
		t.Fatalf("agents-md output does not point at faust.yml: %q", r.stdout)
	}
}

func TestSmokeSchemaManifestSchemaMatchesFixtureCopy(t *testing.T) {
	repo := copyFixture(t)
	env := requireEnvelope(t, runFaust(t, faustBin(t), repo, "schema", "--json"), "schema")
	data, _ := env["data"].(map[string]any)
	ms, ok := data["manifest_schema"].(map[string]any)
	if !ok {
		t.Fatalf("schema envelope has no manifest_schema: %v", data)
	}
	// The emitted schema must claim a strict root with the required fields.
	if ms["type"] != "object" || ms["additionalProperties"] != false {
		t.Fatalf("manifest_schema root is not strict: %v", ms)
	}
	props, _ := ms["properties"].(map[string]any)
	for _, field := range []string{"version", "name", "short", "purpose", "path", "commands", "boundaries"} {
		if _, present := props[field]; !present {
			t.Fatalf("manifest_schema.properties missing %q", field)
		}
	}

	// Focused re-check: the fixture copy conforms to the shape the schema
	// claims (full validation lives in cmd/faust/schema_test.go).
	raw, err := os.ReadFile(filepath.Join(repo, "faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatalf("fixture copy does not parse as YAML: %v", err)
	}
	if m["version"] != 1 {
		t.Fatalf("version = %v, want 1", m["version"])
	}
	for _, field := range []string{"name", "short", "purpose", "path"} {
		if _, present := m[field]; !present {
			t.Fatalf("fixture copy missing required field %q", field)
		}
	}
	cmds, okC := m["commands"].(map[string]any)
	if !okC || len(cmds) == 0 {
		t.Fatalf("fixture copy commands wrong: %v", m["commands"])
	}
	for key, c := range cmds {
		cm, okCM := c.(map[string]any)
		if !okCM {
			t.Fatalf("command %q is not a mapping: %v", key, c)
		}
		if _, ok := cm["cmd"].(string); !ok {
			t.Fatalf("command %q has no cmd string: %v", key, cm)
		}
	}
	b, okB := m["boundaries"].(map[string]any)
	if !okB {
		t.Fatalf("fixture copy boundaries wrong: %v", m["boundaries"])
	}
	deny, okD := b["deny_paths"].([]any)
	if !okD || len(deny) == 0 {
		t.Fatalf("boundaries.deny_paths wrong: %v", b["deny_paths"])
	}
	for _, p := range deny {
		if _, ok := p.(string); !ok {
			t.Fatalf("deny_paths entry is not a string: %v", p)
		}
	}
}

func TestSmokeInitGoScaffoldInFreshRepo(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module smoke\n\ngo 1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, faustBin(t), repo, "init", "--name", "smoke", "--short", "smoke", "--purpose", "Smoke scaffold.", "--json")
	env := requireEnvelope(t, r, "init")
	data, _ := env["data"].(map[string]any)
	if changed, _ := data["changed"].(bool); !changed {
		t.Fatalf("init must report changed:true on a fresh repo: %v", data)
	}
	scaffold, err := os.ReadFile(filepath.Join(repo, "faust.yml"))
	if err != nil {
		t.Fatalf("init did not write faust.yml: %v", err)
	}
	s := string(scaffold)
	for _, want := range []string{"version: 1", "name: smoke", "short: smoke", "stack:", "- go", "go build ./...", "go test ./..."} {
		if !strings.Contains(s, want) {
			t.Fatalf("go scaffold missing %q in:\n%s", want, s)
		}
	}
}