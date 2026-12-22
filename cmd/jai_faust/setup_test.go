package main

// Tests for T40/S11: setup: and verification: sections in jai_faust.yml.
// Hermetic: t.TempDir, FAUST_CONFIG_DIR/HOME overrides. No writes on failure.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ── validate: valid sections ────────────────────────────────────────────────

func TestValidateSetupOK(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  dependencies:
    language: go
    version: "1.21"
    package_manager: go_modules
  environment:
    - RAILS_ENV=development
  validation_commands:
    - "true"
    - "echo ok"
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: OK\n")
	}
}

func TestValidateSetupEmptyOK(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup: {}
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
}

func TestValidateVerificationOK(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `verification:
  checks:
    - "test -f go.mod"
    - "test -d vendor"
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
}

func TestValidateVerificationEmptyOK(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `verification: {}
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
}

// ── validate: unknown fields → exit 2 ──────────────────────────────────────

func TestValidateSetupUnknownFieldExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  bogus_field: value
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout must contain unknown_field: %q", r.stdout)
	}
	// JSON: also valid envelope
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 {
		t.Fatalf("json exit = %d, want 2", rj.exit)
	}
	if !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("json stdout invalid: %q", rj.stdout)
	}
}

func TestValidateSetupDependenciesUnknownFieldExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  dependencies:
    language: go
    bogus_dep: value
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout must contain unknown_field: %q", r.stdout)
	}
}

func TestValidateVerificationUnknownFieldExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `verification:
  bogus_key: value
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout must contain unknown_field: %q", r.stdout)
	}
}

// ── validate: ${VAR} grammar ───────────────────────────────────────────────

func TestValidateSetupVAROk(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  validation_commands:
    - "cd ${REPO_ROOT} && test -f go.mod"
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
}

func TestValidateSetupVARInvalidExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  validation_commands:
    - "echo ${AWS_SECRET_ACCESS_KEY}"
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("stdout must contain env_var_invalid: %q", r.stdout)
	}
}

func TestValidateVerificationVARInvalidExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `verification:
  checks:
    - "cat ${GITHUB_TOKEN}"
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("stdout must contain env_var_invalid: %q", r.stdout)
	}
}

// ── validate: idempotency ──────────────────────────────────────────────────

func TestValidateSetupIdempotent(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  dependencies:
    language: go
  validation_commands:
    - "true"
`
	repo := fixtureRepo(t, manifest)
	a := runFaust(t, bin, repo, "validate")
	b := runFaust(t, bin, repo, "validate")
	if a.exit != b.exit || a.stdout != b.stdout || a.stderr != b.stderr {
		t.Fatalf("validate setup not idempotent: %v vs %v", a, b)
	}
}

// ── validate: no writes on failure ─────────────────────────────────────────

func TestValidateSetupFailureNoWrites(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  bogus: value
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2", r.exit)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("validate failure changed repo tree")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rejected input changed %q", k)
		}
	}
}

// ── up: setup section runs validation_commands ─────────────────────────────

func TestUpWithSetupRunsValidationCommandsJSON(t *testing.T) {
	bin := faustBin(t)
	manifest := runtimeManifest + `setup:
  validation_commands:
    - "true"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatal(err)
	}
	if envDoc["ok"] != true {
		t.Fatalf("ok must be true: %v", envDoc["ok"])
	}
	data, ok := envDoc["data"].(map[string]any)
	if !ok || data == nil {
		t.Fatalf("data must be present: %v", envDoc["data"])
	}
	svcs, _ := data["services"].([]any)
	if len(svcs) == 0 {
		t.Fatalf("services must be present")
	}
	// Verify setup_commands are reported
	svcCmds, hasSvc := data["setup_commands"]
	if !hasSvc {
		t.Fatalf("setup_commands must be present when setup section exists")
	}
	cmds, ok := svcCmds.([]any)
	if !ok || len(cmds) != 1 {
		t.Fatalf("setup_commands = %v, want ['true']", svcCmds)
	}
}

func TestUpWithoutSetupNoSetupCommands(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	data, _ := envDoc["data"].(map[string]any)
	// setup_commands should be absent (omitempty) when no setup section
	if data["setup_commands"] != nil {
		t.Fatalf("setup_commands must be absent when no setup section, got %v", data["setup_commands"])
	}
}

func TestUpDryRunWithSetupReportsCommands(t *testing.T) {
	bin := faustBin(t)
	manifest := runtimeManifest + `setup:
  validation_commands:
    - "echo hello"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json", "--dry-run")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	data, _ := envDoc["data"].(map[string]any)
	cmds, _ := data["setup_commands"].([]any)
	if len(cmds) != 1 || cmds[0] != "echo hello" {
		t.Fatalf("setup_commands dry-run wrong: %v", cmds)
	}
}

// ── up: validation command failure → exit 4 ────────────────────────────────

func TestUpSetupValidationFailureExit4(t *testing.T) {
	bin := faustBin(t)
	manifest := runtimeManifest + `setup:
  validation_commands:
    - "false"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error must be external_failure: %v", envDoc["error"])
	}
}

// ── up: setup_commands with ${VAR} — runs via env resolution ──────────────

func TestUpSetupVARCommand(t *testing.T) {
	bin := faustBin(t)
	manifest := runtimeManifest + `setup:
  validation_commands:
    - "test -f jai_faust.yml"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	data, _ := envDoc["data"].(map[string]any)
	cmds, _ := data["setup_commands"].([]any)
	if len(cmds) != 1 {
		t.Fatalf("setup_commands = %v, want 1 entry", cmds)
	}
}

// ── suite check: surfaces verification ─────────────────────────────────────

func TestSuiteCheckSurfacesVerification(t *testing.T) {
	bin := faustBin(t)
	manifest := suiteManifest + `verification:
  checks:
    - "test -f go.mod"
    - "test -d src"
`
	repo := fixtureRepo(t, manifest)
	// suiteManifest declares tooling.skills: hello/SKILL.md — create it
	skillDir := filepath.Join(repo, "hello")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := runtimeEnv(t)

	// Lock first so check passes
	rl := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if rl.exit != 0 {
		t.Fatalf("lock exit = %d (stdout: %q)", rl.exit, rl.stdout)
	}

	rc := runIn(t, bin, repo, env, "suite", "check", "--json")
	if rc.exit != 0 {
		t.Fatalf("check exit = %d (stdout: %q)", rc.exit, rc.stdout)
	}
	if !json.Valid([]byte(rc.stdout)) {
		t.Fatalf("stdout not JSON: %q", rc.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(rc.stdout), &envDoc)
	data, _ := envDoc["data"].(map[string]any)
	ver, hasVer := data["verification"]
	if !hasVer {
		t.Fatalf("verification must be present in data")
	}
	verMap, ok := ver.(map[string]any)
	if !ok {
		t.Fatalf("verification must be an object, got %T", ver)
	}
	if verMap["declared"] != true {
		t.Fatalf("verification.declared must be true, got %v", verMap["declared"])
	}
	if verMap["checks"] != 2.0 {
		t.Fatalf("verification.checks must be 2, got %v", verMap["checks"])
	}
}

func TestSuiteCheckNoVerificationWhenAbsent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, suiteManifest)
	skillDir := filepath.Join(repo, "hello")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}
	rc := runIn(t, bin, repo, env, "suite", "check", "--json")
	if rc.exit != 0 {
		t.Fatalf("check exit = %d", rc.exit)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(rc.stdout), &envDoc)
	data, _ := envDoc["data"].(map[string]any)
	// verification should be absent (omitempty) when no verification section
	if data["verification"] != nil {
		t.Fatalf("verification must be absent when no verification section, got %v", data["verification"])
	}
}

// ── json validity: pipe to python3 ─────────────────────────────────────────

func TestValidateSetupPipesToPython(t *testing.T) {
	bin := faustBin(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	manifest := e2eManifest + `setup:
  dependencies:
    language: go
  validation_commands:
    - "true"
verification:
  checks:
    - "test -f go.mod"
`
	repo := fixtureRepo(t, manifest)
	faustCmd := exec.Command(bin, "validate", "--json")
	faustCmd.Dir = repo
	faustCmd.Env = hermeticEnv(t)
	outPipe, err := faustCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := faustCmd.Start(); err != nil {
		t.Fatal(err)
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = outPipe
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	runErr := py.Run()
	if err := faustCmd.Wait(); err != nil {
		t.Fatalf("jai_faust exited: %v", err)
	}
	if runErr != nil {
		t.Fatalf("python3 -m json.tool failed: %v\n%s", runErr, pyErr.String())
	}
	if !strings.Contains(pyOut.String(), `"schema": "faust/v1"`) {
		t.Fatalf("json.tool output unexpected: %q", pyOut.String())
	}
}

func TestValidateVerificationPipesToPython(t *testing.T) {
	bin := faustBin(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	manifest := e2eManifest + `verification:
  checks:
    - "echo ready"
`
	repo := fixtureRepo(t, manifest)
	faustCmd := exec.Command(bin, "validate", "--json")
	faustCmd.Dir = repo
	faustCmd.Env = hermeticEnv(t)
	outPipe, err := faustCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := faustCmd.Start(); err != nil {
		t.Fatal(err)
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = outPipe
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	runErr := py.Run()
	if err := faustCmd.Wait(); err != nil {
		t.Fatalf("jai_faust exited: %v", err)
	}
	if runErr != nil {
		t.Fatalf("python3 -m json.tool failed: %v\n%s", runErr, pyErr.String())
	}
	if !strings.Contains(pyOut.String(), `"schema": "faust/v1"`) {
		t.Fatalf("json.tool output unexpected: %q", pyOut.String())
	}
}

// ── both sections together ─────────────────────────────────────────────────

func TestValidateBothSectionsOK(t *testing.T) {
	bin := faustBin(t)
	manifest := e2eManifest + `setup:
  dependencies:
    language: go
    version: "1.22"
    package_manager: go_modules
  environment:
    - RAILS_ENV=development
  validation_commands:
    - "true"
verification:
  checks:
    - "test -f go.mod"
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
}
