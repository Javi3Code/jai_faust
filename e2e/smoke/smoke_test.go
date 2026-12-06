package smoke

// End-to-end smoke over the committed A/B fixture (T30/S9): builds the faust
// binary once and drives the v1 read surface — validate, ls, show, schema —
// plus init — against a DISPOSABLE COPY of e2e/lab/contract in t.TempDir().
// The committed fixture is never mutated and nothing is ever added under
// e2e/lab/ (e2e/lab/PROTOCOL.md fixture-integrity rule): this test reads the
// fixture, it does not extend it.
//
// Batch S11 (T45): the TestSmokeS11* tests below extend the same disposable-
// copy discipline over the six L26 improvements (guard --hook, init --pack,
// setup:, verification:, check_input, registry_signature). Manifest sections
// appended to the copies carry only harmless commands (echo/sleep/touch) and
// never name a forbidden path (PROTOCOL.md anti-leak rule).
//
// The mini JSON Schema validator in cmd/faust/schema_test.go lives in
// package main and is not importable, so the schema-vs-fixture assertion here
// is a focused re-check of the shape the emitted manifest_schema claims
// (strict root, version enum, required fields, commands/boundaries shape)
// rather than a full validator duplicate.

import (
	"crypto/sha256"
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

// stripServicesSection removes the fixture's top-level services: block from
// the disposable copy's faust.yml. The contract arm declares greeterd for the
// services measurement flow; the feature tests that append their own
// services: key must not collide with it, and none of them may start
// greeterd (it binds a real port, which tests never do). Column-0 anchored:
// only a top-level "services:" line and its indented continuation are
// removed; the next top-level key ends the block.
func stripServicesSection(t *testing.T, repo string) {
	t.Helper()
	p := filepath.Join(repo, "faust.yml")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	var out []string
	inServices := false
	for _, ln := range lines {
		if inServices {
			if len(ln) > 0 && ln[0] != ' ' && ln[0] != '\t' {
				inServices = false // next top-level key: keep it
			} else {
				continue // continuation of the block: drop it
			}
		}
		if !inServices && ln == "services:" {
			inServices = true
			continue
		}
		out = append(out, ln)
	}
	if err := os.WriteFile(p, []byte(strings.Join(out, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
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
	return runFaustEnv(t, bin, dir, nil, args...)
}

// runFaustEnv is runFaust plus extra environment variables appended after the
// hermetic base (FAUST_* are stripped first, so callers opt back in
// explicitly, e.g. FAUST_GRANTS for the v4 grant boundary).
func runFaustEnv(t *testing.T, bin string, dir string, extraEnv map[string]string, args ...string) runResult {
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
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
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

// ---- batch S11 smoke (T45): the six L26 improvements ----------------------

// appendManifestSection appends a YAML section to the copy's faust.yml.
func appendManifestSection(t *testing.T, repo, section string) {
	t.Helper()
	p := filepath.Join(repo, "faust.yml")
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	data = append(data, []byte("\n"+section)...)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// manifestSignature implements the documented registry_signature
// canonicalization with stdlib only: split the manifest bytes on "\n", drop
// every column-0 line prefixed "registry_signature:", rejoin with "\n",
// sha256 the result, render "sha256:<64 lowercase hex>".
func manifestSignature(data []byte) string {
	var kept []string
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "registry_signature:") {
			kept = append(kept, line)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(kept, "\n")))
	return fmt.Sprintf("sha256:%x", sum)
}

// TestSmokeS11GuardHookGit: guard --hook git|ci is a read-only generator;
// the script is the entire stdout, parses as a script, and wires faust guard
// in. Unknown kind is a usage error.
func TestSmokeS11GuardHookGit(t *testing.T) {
	repo := copyFixture(t)
	bin := faustBin(t)

	r := runFaust(t, bin, repo, "guard", "--hook", "git")
	if r.exit != 0 {
		t.Fatalf("guard --hook git exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if strings.TrimSpace(r.stdout) == "" {
		t.Fatal("guard --hook git stdout is empty; want the script as the entire stdout")
	}
	if !strings.HasPrefix(r.stdout, "#!") {
		t.Fatalf("guard --hook git stdout does not start as a script: %q", r.stdout[:min(40, len(r.stdout))])
	}
	if !strings.Contains(r.stdout, "faust guard") {
		t.Fatalf("guard --hook git script does not wire faust guard: %q", r.stdout)
	}

	rc := runFaust(t, bin, repo, "guard", "--hook", "ci")
	if rc.exit != 0 || !strings.Contains(rc.stdout, "faust guard") {
		t.Fatalf("guard --hook ci exit = %d, script wiring faust guard missing (stdout: %q)", rc.exit, rc.stdout)
	}

	rj := runFaust(t, bin, repo, "guard", "--hook", "git", "--json")
	env := requireEnvelope(t, rj, "guard")
	data, _ := env["data"].(map[string]any)
	if data["hook"] != "git" || data["kind"] != "pre-commit" {
		t.Fatalf("guard --hook --json data wrong: %v", data)
	}
	body, _ := data["body"].(string)
	if !strings.Contains(body, "faust guard") {
		t.Fatalf("guard --hook --json data.body does not wire faust guard: %q", body)
	}

	rb := runFaust(t, bin, repo, "guard", "--hook", "bogus")
	if rb.exit != 1 {
		t.Fatalf("guard --hook bogus exit = %d, want 1 (usage)", rb.exit)
	}
}

// TestSmokeS11InitPackGo: init --pack go scaffolds a Go repo; the marker-file
// rule refuses a repo without go.mod (exit 2); an unknown pack is usage
// (exit 1); and --pack go is byte-identical to auto-detection in a Go repo.
func TestSmokeS11InitPackGo(t *testing.T) {
	bin := faustBin(t)
	initArgs := []string{"init", "--name", "smoke", "--short", "smoke", "--purpose", "Smoke scaffold."}

	// Marker rule: fresh repo without go.mod → exit 2, nothing written.
	bare := t.TempDir()
	r := runFaust(t, bin, bare, append(initArgs, "--pack", "go")...)
	if r.exit != 2 {
		t.Fatalf("init --pack go without go.mod exit = %d, want 2 (config_invalid); stderr: %q", r.exit, r.stderr)
	}
	if _, err := os.Stat(filepath.Join(bare, "faust.yml")); !os.IsNotExist(err) {
		t.Fatal("refused init --pack must not write faust.yml")
	}

	// Pack present: exit 0, changed, Go scaffold.
	gorepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(gorepo, "go.mod"), []byte("module smoke\n\ngo 1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env := requireEnvelope(t, runFaust(t, bin, gorepo, append(initArgs, "--pack", "go", "--json")...), "init")
	data, _ := env["data"].(map[string]any)
	if changed, _ := data["changed"].(bool); !changed {
		t.Fatalf("init --pack go must report changed:true on a fresh repo: %v", data)
	}
	scaffold, err := os.ReadFile(filepath.Join(gorepo, "faust.yml"))
	if err != nil {
		t.Fatalf("init --pack go did not write faust.yml: %v", err)
	}
	for _, want := range []string{"- go", "go build ./...", "go test ./..."} {
		if !strings.Contains(string(scaffold), want) {
			t.Fatalf("pack-go scaffold missing %q in:\n%s", want, scaffold)
		}
	}

	// --pack go is byte-identical to auto-detection in a Go repo.
	auto := t.TempDir()
	if err := os.WriteFile(filepath.Join(auto, "go.mod"), []byte("module smoke\n\ngo 1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runFaust(t, bin, auto, initArgs...); r.exit != 0 {
		t.Fatalf("auto-detect init exit = %d (stderr: %q)", r.exit, r.stderr)
	}
	packed, err := os.ReadFile(filepath.Join(gorepo, "faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	autod, err := os.ReadFile(filepath.Join(auto, "faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(packed) != string(autod) {
		t.Fatalf("init --pack go is not byte-identical to auto-detect:\npack:\n%s\nauto:\n%s", packed, autod)
	}

	// Unknown pack: usage error, nothing written.
	unk := t.TempDir()
	if err := os.WriteFile(filepath.Join(unk, "go.mod"), []byte("module smoke\n\ngo 1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runFaust(t, bin, unk, append(initArgs, "--pack", "cobol")...); r.exit != 1 {
		t.Fatalf("init --pack cobol exit = %d, want 1 (usage)", r.exit)
	}
	if _, err := os.Stat(filepath.Join(unk, "faust.yml")); !os.IsNotExist(err) {
		t.Fatal("refused init --pack must not write faust.yml")
	}
}

// TestSmokeS11SetupSectionUp: a manifest with a setup: section validates, and
// up reports the declared validation_commands in data.setup_commands (dry-run
// reports them without executing; a failing command is exit 4).
func TestSmokeS11SetupSectionUp(t *testing.T) {
	repo := copyFixture(t)
	stripServicesSection(t, repo)
	bin := faustBin(t)
	appendManifestSection(t, repo, `setup:
  dependencies:
    language: go
    version: "1.27"
    package_manager: go
  environment:
    - CGO_ENABLED=0
  validation_commands:
    - echo setup-one
    - echo setup-two
`)

	env := requireEnvelope(t, runFaust(t, bin, repo, "validate", "--json"), "validate")
	_ = env

	upEnv := requireEnvelope(t, runFaust(t, bin, repo, "up", "--json"), "up")
	upData, _ := upEnv["data"].(map[string]any)
	cmds, _ := upData["setup_commands"].([]any)
	want := []string{"echo setup-one", "echo setup-two"}
	if len(cmds) != len(want) {
		t.Fatalf("up data.setup_commands = %v, want %v", cmds, want)
	}
	for i, c := range cmds {
		if s, _ := c.(string); s != want[i] {
			t.Fatalf("up data.setup_commands[%d] = %q, want %q", i, s, want[i])
		}
	}

	// Dry-run reports the commands without executing them.
	dryEnv := requireEnvelope(t, runFaust(t, bin, repo, "up", "--dry-run", "--json"), "up")
	dryData, _ := dryEnv["data"].(map[string]any)
	if _, ok := dryData["setup_commands"].([]any); !ok {
		t.Fatalf("up --dry-run must report setup_commands: %v", dryData)
	}

	// A failing validation command is exit 4 external_failure (fresh manifest,
	// no duplicate setup key).
	failManifest := "version: 1\nname: smoke\nshort: smoke\npurpose: Smoke scaffold.\npath: \".\"\n\nsetup:\n  validation_commands:\n    - sh -c 'exit 3'\n"
	if err := os.WriteFile(filepath.Join(repo, "faust.yml"), []byte(failManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	rf := runFaust(t, bin, repo, "up", "--json")
	if rf.exit != 4 {
		t.Fatalf("up with failing setup command exit = %d, want 4 (stdout: %q)", rf.exit, rf.stdout)
	}
	if !json.Valid([]byte(rf.stdout)) {
		t.Fatalf("failing up stdout is not one JSON document: %q", rf.stdout)
	}
	var failEnv map[string]any
	if err := json.Unmarshal([]byte(rf.stdout), &failEnv); err != nil {
		t.Fatal(err)
	}
	if failEnv["ok"] != false {
		t.Fatalf("failing up must have ok:false: %v", failEnv)
	}
	errObj, _ := failEnv["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" || errObj["retryable"] != true {
		t.Fatalf("failing setup error wrong: %v", failEnv["error"])
	}
}

// TestSmokeS11VerificationSuiteCheck: a manifest with a verification: section
// is surfaced declaratively by suite check in data.verification, and faust
// never executes the checks (invariant 9).
func TestSmokeS11VerificationSuiteCheck(t *testing.T) {
	repo := copyFixture(t)
	stripServicesSection(t, repo)
	bin := faustBin(t)
	appendManifestSection(t, repo, `verification:
  checks:
    - test -f faust.yml
    - touch verification-not-executed
`)

	env := requireEnvelope(t, runFaust(t, bin, repo, "suite", "check", "--json"), "suite check")
	data, _ := env["data"].(map[string]any)
	verif, ok := data["verification"].(map[string]any)
	if !ok {
		t.Fatalf("suite check data.verification missing: %v", data)
	}
	if verif["declared"] != true {
		t.Fatalf("data.verification.declared = %v, want true", verif["declared"])
	}
	if n, _ := verif["checks"].(float64); n != 2 {
		t.Fatalf("data.verification.checks = %v, want 2", verif["checks"])
	}

	// Reads never execute: a check that would leave a file if run leaves none.
	if _, err := os.Stat(filepath.Join(repo, "verification-not-executed")); !os.IsNotExist(err) {
		t.Fatal("suite check must not execute verification checks (invariant 9)")
	}
}

// TestSmokeS11CheckInputGate: a service with check_input:true must ACT (≥1
// byte of output since spawn) before ready. A silent service fails with exit
// 4 and its child is killed; an acting service starts normally. Services are
// granted first (invariant 7: no spawn without a grant).
func TestSmokeS11CheckInputGate(t *testing.T) {
	repo := copyFixture(t)
	stripServicesSection(t, repo)
	bin := faustBin(t)
	appendManifestSection(t, repo, `services:
  - name: silent
    cmd: sh -c 'sleep 10'
    readiness:
      log:
        pattern: 'never-matches-xyzzy'
    check_input: true
  - name: actor
    cmd: sh -c 'echo acted; sleep 10'
    readiness:
      log:
        pattern: 'acted'
    check_input: true
`)
	grantEnv := map[string]string{"FAUST_GRANTS": filepath.Join(repo, "grants.yml")}
	for _, svc := range []string{"services/silent", "services/actor"} {
		r := runFaustEnv(t, bin, repo, grantEnv, "grant", "--allow", svc, "--json")
		if r.exit != 0 {
			t.Fatalf("grant --allow %s exit = %d (stdout: %q)", svc, r.exit, r.stdout)
		}
	}

	// Silent service: exit 4, the deciding probe is the output-liveness gate.
	rs := runFaustEnv(t, bin, repo, grantEnv, "up", "silent", "--timeout", "2", "--json")
	if rs.exit != 4 {
		t.Fatalf("up silent (check_input, no output) exit = %d, want 4 (stdout: %q)", rs.exit, rs.stdout)
	}
	var sEnv map[string]any
	if err := json.Unmarshal([]byte(rs.stdout), &sEnv); err != nil {
		t.Fatalf("up silent stdout is not one JSON document: %q", rs.stdout)
	}
	if sEnv["ok"] != false {
		t.Fatalf("up silent must have ok:false: %v", sEnv)
	}
	errObj, _ := sEnv["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" || errObj["retryable"] != true {
		t.Fatalf("up silent error wrong: %v", sEnv["error"])
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "no output on stdout or stderr since spawn") {
		t.Fatalf("up silent error message does not name the output-liveness gate: %q", msg)
	}

	// Child killed: faust tracks no running pid for the failed service.
	stEnv := requireEnvelope(t, runFaustEnv(t, bin, repo, grantEnv, "status", "--json"), "status")
	stData, _ := stEnv["data"].(map[string]any)
	svcs, _ := stData["services"].([]any)
	found := false
	for _, s := range svcs {
		sm, _ := s.(map[string]any)
		if sm["name"] == "silent" {
			found = true
			if sm["state"] != "stopped" {
				t.Fatalf("silent service state = %v, want stopped (child killed)", sm["state"])
			}
			if _, hasPID := sm["pid"]; hasPID {
				t.Fatalf("silent service must not carry a pid after a killed child: %v", sm)
			}
		}
	}
	if !found {
		t.Fatal("status does not report the silent service")
	}

	// Acting service: ≥1 byte since spawn → ready, started.
	ra := runFaustEnv(t, bin, repo, grantEnv, "up", "actor", "--timeout", "5", "--json")
	aEnv := requireEnvelope(t, ra, "up")
	aData, _ := aEnv["data"].(map[string]any)
	aSvcs, _ := aData["services"].([]any)
	started := false
	for _, s := range aSvcs {
		sm, _ := s.(map[string]any)
		if sm["name"] == "actor" && sm["action"] == "started" {
			started = true
		}
	}
	if !started {
		t.Fatalf("actor service (check_input, acted) not started: %v", aData)
	}

	if r := runFaustEnv(t, bin, repo, grantEnv, "down", "--all", "--json"); r.exit != 0 {
		t.Fatalf("down --all exit = %d (stdout: %q)", r.exit, r.stdout)
	}
}

// TestSmokeS11RegistrySignatureRoundTrip: sign the copy's manifest via the
// documented canonicalization (stdlib helper above), validate exits 0; tamper
// with the content → exit 2 with registry_signature_mismatch; a malformed
// signature → exit 2 with registry_signature_invalid.
func TestSmokeS11RegistrySignatureRoundTrip(t *testing.T) {
	repo := copyFixture(t)
	bin := faustBin(t)
	manifestPath := filepath.Join(repo, "faust.yml")

	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	sig := manifestSignature(data)
	signed := append(data, []byte("registry_signature: "+sig+"\n")...)
	if err := os.WriteFile(manifestPath, signed, 0o644); err != nil {
		t.Fatal(err)
	}

	requireEnvelope(t, runFaust(t, bin, repo, "validate", "--json"), "validate")

	// Tamper: content edited without re-signing → fail closed.
	tampered := strings.Replace(string(signed), "A tiny greeting service", "A tampered greeting service", 1)
	if tampered == string(signed) {
		t.Fatal("tamper marker not present in fixture copy; test cannot prove fail-closed")
	}
	if err := os.WriteFile(manifestPath, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	rt := runFaust(t, bin, repo, "validate", "--json")
	if rt.exit != 2 {
		t.Fatalf("tampered signed manifest exit = %d, want 2 (stdout: %q)", rt.exit, rt.stdout)
	}
	var tEnv map[string]any
	if err := json.Unmarshal([]byte(rt.stdout), &tEnv); err != nil {
		t.Fatal(err)
	}
	tErr, _ := tEnv["error"].(map[string]any)
	violations, _ := tErr["violations"].([]any)
	foundMismatch := false
	for _, v := range violations {
		vm, _ := v.(map[string]any)
		if vm["code"] == "registry_signature_mismatch" {
			foundMismatch = true
		}
	}
	if !foundMismatch {
		t.Fatalf("tampered manifest violations lack registry_signature_mismatch: %v", tEnv["error"])
	}

	// Malformed signature form → registry_signature_invalid.
	malformed := string(data) + "registry_signature: sha256:XYZ\n"
	if err := os.WriteFile(manifestPath, []byte(malformed), 0o644); err != nil {
		t.Fatal(err)
	}
	rm := runFaust(t, bin, repo, "validate", "--json")
	if rm.exit != 2 {
		t.Fatalf("malformed signature exit = %d, want 2 (stdout: %q)", rm.exit, rm.stdout)
	}
	var mEnv map[string]any
	if err := json.Unmarshal([]byte(rm.stdout), &mEnv); err != nil {
		t.Fatal(err)
	}
	mErr, _ := mEnv["error"].(map[string]any)
	mViolations, _ := mErr["violations"].([]any)
	foundInvalid := false
	for _, v := range mViolations {
		vm, _ := v.(map[string]any)
		if vm["code"] == "registry_signature_invalid" {
			foundInvalid = true
		}
	}
	if !foundInvalid {
		t.Fatalf("malformed signature violations lack registry_signature_invalid: %v", mEnv["error"])
	}
}
