package smoke

// End-to-end smoke over the committed A/B fixture (T30/S9): builds the jai_faust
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
// The mini JSON Schema validator in cmd/jai_faust/schema_test.go lives in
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
	"regexp"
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
		dir, err := os.MkdirTemp("", "jai_faust-smoke-bin-")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "jai_faust")
		build := exec.Command("go", "build", "-o", binPath, "./cmd/jai_faust")
		build.Dir = repoRoot
		out, err := build.CombinedOutput()
		if err != nil {
			binErr = fmt.Errorf("build jai_faust binary: %v: %s", err, out)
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
	if _, err := os.Stat(filepath.Join(dst, "jai_faust.yml")); err != nil {
		t.Fatalf("fixture copy is missing jai_faust.yml: %v", err)
	}
	return dst
}

// stripServicesSection removes the fixture's top-level services: block from
// the disposable copy's jai_faust.yml. The contract arm declares greeterd for the
// services measurement flow; the feature tests that append their own
// services: key must not collide with it, and none of them may start
// greeterd (it binds a real port, which tests never do). Column-0 anchored:
// only a top-level "services:" line and its indented continuation are
// removed; the next top-level key ends the block.
func stripServicesSection(t *testing.T, repo string) {
	t.Helper()
	p := filepath.Join(repo, "jai_faust.yml")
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
	for _, marker := range []string{"<!-- jai_faust:begin -->", "<!-- jai_faust:end -->"} {
		if !strings.Contains(r.stdout, marker) {
			t.Fatalf("agents-md output missing marker %q: %q", marker, r.stdout)
		}
	}
	// S28.8: the block carries behaviour, not a provenance sentence. Its first
	// content is the command a reader can run, and every attribution command is
	// named in one factual line each.
	if strings.Contains(r.stdout, "this block is its summary") {
		t.Fatalf("agents-md output still carries the overview sentence, which states no behaviour: %q", r.stdout)
	}
	for _, want := range []string{"Commands:\n- build: `", "\nAttribution:\n", "`jai_faust baseline`", "`jai_faust delta`", "`jai_faust check`"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("agents-md output is missing %q: %q", want, r.stdout)
		}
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
	// claims (full validation lives in cmd/jai_faust/schema_test.go).
	raw, err := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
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
	scaffold, err := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("init did not write jai_faust.yml: %v", err)
	}
	s := string(scaffold)
	for _, want := range []string{"version: 1", "name: smoke", "short: smoke", "stack:", "- go", "go build ./...", "go test ./..."} {
		if !strings.Contains(s, want) {
			t.Fatalf("go scaffold missing %q in:\n%s", want, s)
		}
	}
}

// ---- batch S11 smoke (T45): the six L26 improvements ----------------------

// appendManifestSection appends a YAML section to the copy's jai_faust.yml.
func appendManifestSection(t *testing.T, repo, section string) {
	t.Helper()
	p := filepath.Join(repo, "jai_faust.yml")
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
// the script is the entire stdout, parses as a script, and wires jai_faust guard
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
	if !strings.Contains(r.stdout, "jai_faust guard") {
		t.Fatalf("guard --hook git script does not wire jai_faust guard: %q", r.stdout)
	}

	rc := runFaust(t, bin, repo, "guard", "--hook", "ci")
	if rc.exit != 0 || !strings.Contains(rc.stdout, "jai_faust guard") {
		t.Fatalf("guard --hook ci exit = %d, script wiring jai_faust guard missing (stdout: %q)", rc.exit, rc.stdout)
	}

	rj := runFaust(t, bin, repo, "guard", "--hook", "git", "--json")
	env := requireEnvelope(t, rj, "guard")
	data, _ := env["data"].(map[string]any)
	if data["hook"] != "git" || data["kind"] != "pre-commit" {
		t.Fatalf("guard --hook --json data wrong: %v", data)
	}
	body, _ := data["body"].(string)
	if !strings.Contains(body, "jai_faust guard") {
		t.Fatalf("guard --hook --json data.body does not wire jai_faust guard: %q", body)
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
	if _, err := os.Stat(filepath.Join(bare, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Fatal("refused init --pack must not write jai_faust.yml")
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
	scaffold, err := os.ReadFile(filepath.Join(gorepo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("init --pack go did not write jai_faust.yml: %v", err)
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
	packed, err := os.ReadFile(filepath.Join(gorepo, "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	autod, err := os.ReadFile(filepath.Join(auto, "jai_faust.yml"))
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
	if _, err := os.Stat(filepath.Join(unk, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Fatal("refused init --pack must not write jai_faust.yml")
	}
}

// TestSmokeS11SetupSectionUpRequiresGrant: the gate T78 closes (S40/S42). A
// manifest with a setup section and NO grant: up exits 5, starts no service,
// writes no pidfile and executes no declared command — the hole cannot come
// back silently. Uses only this file's existing helpers.
func TestSmokeS11SetupSectionUpRequiresGrant(t *testing.T) {
	repo := copyFixture(t)
	stripServicesSection(t, repo)
	bin := faustBin(t)

	side := t.TempDir()
	marker := filepath.Join(side, "ran.txt")
	appendManifestSection(t, repo, `setup:
  validation_commands:
    - touch `+marker+`
`)

	// Explicit machine state outside the tree: state dir and (absent) grants
	// file, the same opt-in pattern the grant tests below use.
	state := filepath.Join(side, "state")
	env := map[string]string{
		"FAUST_STATE_DIR": state,
		"FAUST_GRANTS":    filepath.Join(side, "grants.yml"),
	}

	r := runFaustEnv(t, bin, repo, env, "up", "--json")
	if r.exit != 5 {
		t.Fatalf("up without a grant exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "capability_not_granted") ||
		!strings.Contains(r.stdout, "setup/validation") ||
		!strings.Contains(r.stdout, "jai_faust grant --allow setup/validation") {
		t.Fatalf("exit-5 envelope must name setup/validation and the narrow grant command: %q", r.stdout)
	}
	// No service started, no pidfile written: the state dir holds none.
	pids, _ := filepath.Glob(filepath.Join(state, "services", "*.pid"))
	if len(pids) != 0 {
		t.Fatalf("a denied up must write no pidfiles, got %v", pids)
	}
	// No declared command executed.
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a denied up must not execute the declared command (marker exists)")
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

	// The declared setup command set is a capability (setup/validation, T78):
	// up runs it only on a machine that has granted it. Narrow grant — the
	// fixture has its services stripped, so nothing else needs granting — and
	// the grants file lives in the disposable copy, as in the grant tests below.
	grantEnv := map[string]string{"FAUST_GRANTS": filepath.Join(repo, "grants.yml")}
	g := runFaustEnv(t, bin, repo, grantEnv, "grant", "--allow", "setup/validation", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow setup/validation exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	upEnv := requireEnvelope(t, runFaustEnv(t, bin, repo, grantEnv, "up", "--json"), "up")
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

	// Dry-run reports the commands without executing them — and needs no grant
	// (S43): this invocation stays ungranted on purpose.
	dryEnv := requireEnvelope(t, runFaust(t, bin, repo, "up", "--dry-run", "--json"), "up")
	dryData, _ := dryEnv["data"].(map[string]any)
	if _, ok := dryData["setup_commands"].([]any); !ok {
		t.Fatalf("up --dry-run must report setup_commands: %v", dryData)
	}

	// A failing validation command is exit 4 external_failure (fresh manifest,
	// no duplicate setup key).
	failManifest := "version: 1\nname: smoke\nshort: smoke\npurpose: Smoke scaffold.\npath: \".\"\n\nsetup:\n  validation_commands:\n    - sh -c 'exit 3'\n"
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(failManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	// The rewrite changed the declared set, so its fingerprint changed and the
	// gate closes again (S44 drift): the narrow grant must cover the new set
	// before up can execute it.
	g2 := runFaustEnv(t, bin, repo, grantEnv, "grant", "--allow", "setup/validation", "--json")
	if g2.exit != 0 {
		t.Fatalf("re-grant setup/validation after drift exit = %d (stdout: %q)", g2.exit, g2.stdout)
	}
	rf := runFaustEnv(t, bin, repo, grantEnv, "up", "--json")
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
// is surfaced declaratively by suite check in data.verification, and jai_faust
// never executes the checks (invariant 9).
func TestSmokeS11VerificationSuiteCheck(t *testing.T) {
	repo := copyFixture(t)
	stripServicesSection(t, repo)
	bin := faustBin(t)
	appendManifestSection(t, repo, `verification:
  checks:
    - test -f jai_faust.yml
    - touch verification-not-executed
`)

	// The declared check set is a capability of its own (S24), so declaring one
	// leaves the lockfile stale until `suite lock` runs — the same one-time step
	// any newly declared capability already needs.
	if lock := runFaust(t, bin, repo, "suite", "lock"); lock.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", lock.exit, lock.stdout)
	}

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

	// Child killed: jai_faust tracks no running pid for the failed service.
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
	manifestPath := filepath.Join(repo, "jai_faust.yml")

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

// ---- T63: failure attribution (baseline / delta), end to end --------------
//
// The final gate of S14-S24, proved against the built binary on a disposable
// copy: what the agent is told (the AGENTS.md block names both commands), what
// it costs (no grant, nothing executes), and what the verdict is worth (a check
// that never ran is never green; a green base turns an edit into
// newly_failing; a one-byte drift of a granted check closes the gate again).
//
// Every assertion here is observable from outside the process: the exit code,
// the stdout line it depends on, and the marker file that only an executed
// check can write. No internal state is inspected.

// t63Fixture is one disposable copy prepared for the attribution flow: a copy
// of the committed fixture with a manifest that declares the checks the flow
// measures, committed so the measurement identity is clean, plus machine state
// (state dir, grants file, run marker) that lives OUTSIDE the tree so no jai_faust
// invocation moves the identity it just measured.
type t63Fixture struct {
	repo   string
	marker string // each executed marker check appends one "x" here
	env    map[string]string
}

// t63Git runs git for the fixture. GIT_CONFIG_NOSYSTEM keeps the host's git
// configuration from deciding anything.
func t63Git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// t63GitOut runs git and returns its trimmed stdout, for the assertions that
// read the tree's state instead of commanding it.
func t63GitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// t63CommitAll commits the whole tree, so the measurement identity is the clean
// one an edit is attributed against.
func t63CommitAll(t *testing.T, repo, msg string) {
	t.Helper()
	t63Git(t, repo, "add", "-A")
	t63Git(t, repo, "-c", "user.name=smoke", "-c", "user.email=smoke@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", msg)
}

// t63Manifest is the manifest the flow measures: the two declaration forms S16
// already has, and nothing else. attribution.txt is the file the real edit
// touches; the marker check appends outside the tree, so it proves a run
// without changing the identity that run just measured.
func t63Manifest(marker string) string {
	return `version: 1
name: lab.attribution
short: attr
purpose: >
  Disposable copy of the lab contract, measuring failure attribution.
path: "."

verification:
  checks:
    - grep -q greetings-ok attribution.txt
    - sh -c 'printf x >> ` + marker + `'
`
}

// t63EscapingManifest declares one check that cannot run: its cwd leaves the
// repository, so it is not_measured and never green. The key uses the `x-`
// prefix because the manifest reserves the canonical keys for build/test/lint/run.
func t63EscapingManifest() string {
	return `version: 1
name: lab.attribution
short: attr
purpose: >
  Disposable copy of the lab contract, measuring failure attribution.
path: "."

commands:
  x-escaping:
    cmd: "true"
    cwd: ../outside-attribution
`
}

// t63FixtureRepo builds the disposable copy. manifest receives the marker path.
func t63FixtureRepo(t *testing.T, manifest func(marker string) string) *t63Fixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available: an attribution identity needs git and a commit")
	}
	repo := copyFixture(t)
	state := t.TempDir()
	f := &t63Fixture{
		repo:   repo,
		marker: filepath.Join(state, "runs"),
		env: map[string]string{
			"FAUST_STATE_DIR": filepath.Join(state, "state"),
			"FAUST_GRANTS":    filepath.Join(state, "grants.yml"),
		},
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(manifest(f.marker)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "attribution.txt"), []byte("greetings-ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t63Git(t, repo, "init", "-q")
	t63CommitAll(t, repo, "init")
	return f
}

// run invokes jai_faust with the pinned state dir and grants file.
func (f *t63Fixture) run(t *testing.T, bin string, args ...string) runResult {
	t.Helper()
	return runFaustEnv(t, bin, f.repo, f.env, args...)
}

// runs is how many marker checks executed: the absent side effect the gate
// promises. Zero means nothing ran.
func (f *t63Fixture) runs(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(f.marker)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return strings.Count(string(data), "x")
}

// TestSmokeT63AgentsMDNamesAttributionCommands: discovery without friction
// (S23). The block an agent already reads names both commands when the manifest
// declares checks, and each line says what the command answers.
func TestSmokeT63AgentsMDNamesAttributionCommands(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	r := f.run(t, faustBin(t), "show", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("show --agents-md exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"Attribution:\n- baseline: `jai_faust baseline` records what each declared check returned at this tree.\n- delta: `jai_faust delta` names the declared checks that newly fail against that record.\n- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation.\n",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("agents-md block does not name attribution as S23/S28.8 require:\n%s", r.stdout)
		}
	}
	// S28.8: the block carries behaviour, not a provenance sentence.
	if strings.Contains(r.stdout, "this block is its summary") {
		t.Fatalf("the block still carries its overview sentence, which states no behaviour:\n%s", r.stdout)
	}
	// Factual, not imperative: the block never tells the reader to run anything.
	if strings.Contains(r.stdout, "run `jai_faust baseline`") || strings.Contains(r.stdout, "run `jai_faust delta`") ||
		strings.Contains(r.stdout, "run `jai_faust check`") {
		t.Fatalf("attribution lines must state what the commands answer, not issue an imperative:\n%s", r.stdout)
	}
}

// TestSmokeT63GrantGateAndDrift: nothing declared executes without a grant
// (S21/S24), a dry run needs none and executes nothing (S22), and a one-byte
// change to a granted check closes the gate again (S24 drift).
func TestSmokeT63GrantGateAndDrift(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	bin := faustBin(t)

	// No grant: exit 5, the message names the command that grants, nothing ran.
	r := f.run(t, bin, "baseline")
	if r.exit != 5 {
		t.Fatalf("baseline without a grant exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "capability_not_granted") || !strings.Contains(r.stdout, "jai_faust grant --allow checks/declared") {
		t.Fatalf("exit-5 message must name the narrow granting command: %q", r.stdout)
	}
	if n := f.runs(t); n != 0 {
		t.Fatalf("a check ran without a grant: marker has %d run(s)", n)
	}

	// delta with no grant and no baseline: still the gate (5), still nothing ran.
	rd := f.run(t, bin, "delta")
	if rd.exit != 5 {
		t.Fatalf("delta without a grant exit = %d, want 5 (stdout: %q)", rd.exit, rd.stdout)
	}
	if n := f.runs(t); n != 0 {
		t.Fatalf("delta ran a check without a grant: marker has %d run(s)", n)
	}

	// --dry-run needs no grant (nothing executes) and says what it would run.
	dry := f.run(t, bin, "baseline", "--dry-run")
	if dry.exit != 0 {
		t.Fatalf("baseline --dry-run exit = %d, want 0 (stdout: %q)", dry.exit, dry.stdout)
	}
	if !strings.Contains(dry.stdout, `verification.checks[0]: would run "grep -q greetings-ok attribution.txt"`) {
		t.Fatalf("dry run must print each check: %q", dry.stdout)
	}
	if !strings.Contains(dry.stdout, "verification.checks[1]: would run") {
		t.Fatalf("dry run must print every declared check: %q", dry.stdout)
	}
	if n := f.runs(t); n != 0 {
		t.Fatalf("--dry-run executed a check: marker has %d run(s)", n)
	}

	// Grant, then the clean tree records: every declared check measured and
	// passing, and the marker proves the run really happened.
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	b := f.run(t, bin, "baseline")
	if b.exit != 0 {
		t.Fatalf("baseline on a clean tree exit = %d, want 0 (stdout: %q stderr: %q)", b.exit, b.stdout, b.stderr)
	}
	if !strings.Contains(b.stdout, "verification.checks[0]: passed (exit 0)") ||
		!strings.Contains(b.stdout, "verification.checks[1]: passed (exit 0)") {
		t.Fatalf("baseline must report one passing line per check: %q", b.stdout)
	}
	if n := f.runs(t); n != 1 {
		t.Fatalf("baseline marker runs = %d, want 1", n)
	}
	// The record is machine state, never repository content (S20): a tree that
	// was just measured is still clean.
	if status := t63GitOut(t, f.repo, "status", "--porcelain"); status != "" {
		t.Fatalf("baseline wrote into the repository tree: %q", status)
	}

	// Drift: one byte of one granted check changes the resolved set, so the
	// grant no longer matches. Exit 5 again, and nothing ran this time either.
	manifestPath := filepath.Join(f.repo, "jai_faust.yml")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	drifted := strings.Replace(string(raw), "greetings-ok attribution.txt", "greetings-oK attribution.txt", 1)
	if drifted == string(raw) {
		t.Fatal("drift fixture did not change the check by one byte")
	}
	if err := os.WriteFile(manifestPath, []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}
	dr := f.run(t, bin, "delta")
	if dr.exit != 5 {
		t.Fatalf("delta after one-byte drift exit = %d, want 5 (stdout: %q)", dr.exit, dr.stdout)
	}
	if !strings.Contains(dr.stdout, "capability_not_granted") || !strings.Contains(dr.stdout, "jai_faust grant --allow checks/declared") {
		t.Fatalf("drift message must name the narrow granting command: %q", dr.stdout)
	}
	if n := f.runs(t); n != 1 {
		t.Fatalf("a drifted check ran: marker runs = %d, want 1", n)
	}
}

// TestSmokeT63DeltaWithoutBaselineRegistersAndSaysSo: one invocation is the
// short path (S14). delta with no recorded base registers one, exits 3 and
// names the command to repeat; the repeat replays the record and exits 4,
// because a replay is not a green (S25.2): nothing was measured now, and
// --remeasure is what measures again.
func TestSmokeT63DeltaWithoutBaselineRegistersAndSaysSo(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	bin := faustBin(t)
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	r := f.run(t, bin, "delta")
	if r.exit != 3 {
		t.Fatalf("delta with no baseline exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "no baseline recorded for this identity") ||
		!strings.Contains(r.stdout, "Re-run `jai_faust delta` to compare against it") {
		t.Fatalf("exit-3 output must name the command to repeat: %q", r.stdout)
	}
	if n := f.runs(t); n != 1 {
		t.Fatalf("registering delta marker runs = %d, want 1", n)
	}

	again := f.run(t, bin, "delta")
	if again.exit != 4 {
		t.Fatalf("repeated delta exit = %d, want 4: a replay measured nothing now (stdout: %q)", again.exit, again.stdout)
	}
	if !strings.Contains(again.stdout, "verification.checks[0]: passed (exit 0)") {
		t.Fatalf("repeated delta must report the recorded pass: %q", again.stdout)
	}
	if !strings.Contains(again.stdout, "--remeasure") {
		t.Fatalf("a replay must name the flag that measures again: %q", again.stdout)
	}
}

// TestSmokeT63NewlyFailingAfterEdit: a clean recorded base plus a real edit
// attributes the failure to the touched check (S18), and only to it.
func TestSmokeT63NewlyFailingAfterEdit(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	bin := faustBin(t)
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	if b := f.run(t, bin, "baseline"); b.exit != 0 {
		t.Fatalf("baseline on a clean tree exit = %d, want 0 (stdout: %q)", b.exit, b.stdout)
	}

	// The real edit: one tracked file, the one the first check reads.
	if err := os.WriteFile(filepath.Join(f.repo, "attribution.txt"), []byte("greetings-broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := f.run(t, bin, "delta")
	if d.exit != 4 {
		t.Fatalf("delta after a failing edit exit = %d, want 4 (stdout: %q stderr: %q)", d.exit, d.stdout, d.stderr)
	}
	if !strings.Contains(d.stdout, "verification.checks[0]: newly_failing (base passed, head exit 1)") {
		t.Fatalf("the touched check must be newly_failing: %q", d.stdout)
	}
	if !strings.Contains(d.stdout, "verification.checks[1]: passed (exit 0)") {
		t.Fatalf("the untouched check must stay passed: %q", d.stdout)
	}
	if n := f.runs(t); n != 2 {
		t.Fatalf("marker runs = %d, want 2 (baseline + delta head)", n)
	}
}

// TestSmokeT63NotMeasuredIsNeverGreen: a check that cannot run is not_measured
// in both commands, never green and never newly_failing (S18/S19).
func TestSmokeT63NotMeasuredIsNeverGreen(t *testing.T) {
	f := t63FixtureRepo(t, func(string) string { return t63EscapingManifest() })
	bin := faustBin(t)
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	b := f.run(t, bin, "baseline")
	if b.exit != 4 {
		t.Fatalf("baseline with an unrunnable check exit = %d, want 4 (stdout: %q stderr: %q)", b.exit, b.stdout, b.stderr)
	}
	if !strings.Contains(b.stdout, "commands.x-escaping: not_measured (declared cwd \"../outside-attribution\" escapes the repository root)") {
		t.Fatalf("unrunnable check must report not_measured with its cause: %q", b.stdout)
	}
	if strings.Contains(b.stdout, "commands.x-escaping: passed") {
		t.Fatalf("an unrunnable check must never be green: %q", b.stdout)
	}

	d := f.run(t, bin, "delta")
	if d.exit != 4 {
		t.Fatalf("delta with an unmeasured base exit = %d, want 4 (stdout: %q)", d.exit, d.stdout)
	}
	if !strings.Contains(d.stdout, "commands.x-escaping: not_measured") {
		t.Fatalf("delta must report not_measured for a check it never measured: %q", d.stdout)
	}
	for _, never := range []string{"commands.x-escaping: passed", "commands.x-escaping: newly_failing", "commands.x-escaping: fixed"} {
		if strings.Contains(d.stdout, never) {
			t.Fatalf("an unmeasured check was reported %q: %q", never, d.stdout)
		}
	}
}

// ---- T67: one daily verb, the refusal declared early, names not hashes ------
//
// S27. The measured motivation is in the task document: in a six-run agentic
// measurement the contract arm reached for its own tool in one run of six,
// because the daily question took two invocations with two concepts
// (baseline then delta) and because nothing told the agent, before it needed
// it, that this machine had not granted the check set. Every assertion below is
// observable from outside the process: the exit code, the stdout line, and the
// marker file only an executed check writes.

// t67GrantLine is the one factual line S27.2 adds to `show`: when the manifest
// declares at least one check and this machine has not granted checks/declared,
// the reader is told so and told which command grants it.
const t67GrantLine = "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them"

// t67NoChecksManifest declares no check at all — no verification.checks[] and
// no commands.* — so the S27.2 line must never appear and the delivery block
// stays byte-identical to what it rendered before S27.
func t67NoChecksManifest() string {
	return `version: 1
name: lab.attribution
short: attr
purpose: >
  Disposable copy of the lab contract, declaring no check at all.
path: "."
`
}

// decodeEnvelope parses a faust/v1 envelope from stdout without requiring
// ok:true, so a test can read a failure document (the exit-5 refusal, the
// exit-3 registration) field by field. meta.exit_code must mirror the process.
func decodeEnvelope(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q (stderr: %q)", r.stdout, r.stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" {
		t.Fatalf("envelope schema = %v, want faust/v1", env["schema"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(r.exit) {
		t.Fatalf("meta.exit_code = %v, want %d (%q)", env["meta"], r.exit, r.stdout)
	}
	return env
}

// t67Data returns the envelope's data member.
func t67Data(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("envelope has no data member: %v", env)
	}
	return data
}

// t67Rows indexes data.checks[] by check name.
func t67Rows(t *testing.T, data map[string]any) map[string]map[string]any {
	t.Helper()
	items, ok := data["checks"].([]any)
	if !ok {
		t.Fatalf("data.checks is not an array: %v", data)
	}
	rows := make(map[string]map[string]any, len(items))
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("data.checks entry is not an object: %v", item)
		}
		name, _ := row["name"].(string)
		rows[name] = row
	}
	return rows
}

// t67Warnings returns the envelope's warnings as strings.
func t67Warnings(t *testing.T, env map[string]any) []string {
	t.Helper()
	items, ok := env["warnings"].([]any)
	if !ok {
		t.Fatalf("envelope warnings is not an array: %v", env["warnings"])
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("warning is not a string: %v", item)
		}
		out = append(out, s)
	}
	return out
}

// TestSmokeT67CheckMeasuresAndAttributesInOneInvocation: S27.1. One verb
// measures the declared check set and attributes it against the recorded base:
// no base means register and exit 3 naming `jai_faust check`; a replay is not a
// green (exit 4, `--remeasure`); exit 0 only when every declared check was
// measured now, passed and compared; an unmeasured check is a hole, never a
// pass.
func TestSmokeT67CheckMeasuresAndAttributesInOneInvocation(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	bin := faustBin(t)
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	// No base for this identity: one invocation measures the declared set,
	// records it as the base, exits 3 and names the command to repeat.
	first := f.run(t, bin, "check", "--json")
	if first.exit != 3 {
		t.Fatalf("check with no baseline exit = %d, want 3 (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	firstEnv := decodeEnvelope(t, first)
	if firstEnv["command"] != "check" || firstEnv["ok"] != false {
		t.Fatalf("exit-3 envelope wrong: %v", firstEnv)
	}
	firstData := t67Data(t, firstEnv)
	if firstData["base"] != "recorded-now" {
		t.Fatalf("data.base = %v, want recorded-now (this run recorded the base)", firstData["base"])
	}
	firstRows := t67Rows(t, firstData)
	if len(firstRows) != 2 {
		t.Fatalf("data.checks must carry one entry per declared check: %v", firstData["checks"])
	}
	for name, row := range firstRows {
		if _, compared := row["attribution"]; compared {
			t.Fatalf("%s: a run that registered the base compared nothing and carries no attribution: %v", name, row)
		}
		if row["head_status"] != "passed" {
			t.Fatalf("%s: registered base head_status = %v, want passed", name, row["head_status"])
		}
	}
	errObj, _ := firstEnv["error"].(map[string]any)
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "Re-run `jai_faust check`") {
		t.Fatalf("exit-3 message must name `jai_faust check` as the command to repeat: %q", msg)
	}
	if n := f.runs(t); n != 1 {
		t.Fatalf("the registering check measured the marker %d time(s), want 1", n)
	}

	// S25.2 through check: a replay measures nothing, exits 4 and offers
	// --remeasure. Text is one line per check, never a dump.
	replay := f.run(t, bin, "check")
	if replay.exit != 4 {
		t.Fatalf("repeated check exit = %d, want 4: a replay is not a green (stdout: %q)", replay.exit, replay.stdout)
	}
	for _, want := range []string{
		"nothing was measured now",
		"--remeasure",
		"verification.checks[0]: passed (exit 0)",
		"verification.checks[1]: passed (exit 0)",
	} {
		if !strings.Contains(replay.stdout, want) {
			t.Fatalf("replay text is missing %q: %q", want, replay.stdout)
		}
	}
	if got := strings.Count(replay.stdout, "\n"); got != 3 {
		t.Fatalf("replay text must be one line per check plus one line saying nothing was measured now, got %d line(s): %q", got, replay.stdout)
	}
	if n := f.runs(t); n != 1 {
		t.Fatalf("a replayed check executed something: marker runs = %d, want 1", n)
	}

	replayJSON := f.run(t, bin, "check", "--json")
	if replayJSON.exit != 4 {
		t.Fatalf("check --json replay exit = %d, want 4 (stdout: %q)", replayJSON.exit, replayJSON.stdout)
	}
	if got := t67Data(t, decodeEnvelope(t, replayJSON))["base"]; got != "replayed" {
		t.Fatalf("replay data.base = %v, want replayed", got)
	}

	// A new identity whose checks all pass is measured now and compared
	// against the recorded base: exit 0, data.base says compared-against, and
	// each row carries the S18 attribution.
	edit := func(body string) {
		if err := os.WriteFile(filepath.Join(f.repo, "attribution.txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("greetings-ok\nkeep\n")
	passing := f.run(t, bin, "check", "--json")
	if passing.exit != 0 {
		t.Fatalf("check on a passing tree against a recorded base exit = %d, want 0 (stdout: %q)", passing.exit, passing.stdout)
	}
	passData := t67Data(t, decodeEnvelope(t, passing))
	if passData["base"] != "compared-against" {
		t.Fatalf("data.base = %v, want compared-against", passData["base"])
	}
	if passData["base_identity"] == nil {
		t.Fatalf("a compared run must name the base it compared against: %v", passData)
	}
	for name, row := range t67Rows(t, passData) {
		if row["attribution"] != "passed" || row["measured"] != true {
			t.Fatalf("%s: attribution/measured = %v/%v, want passed/true", name, row["attribution"], row["measured"])
		}
	}
	if n := f.runs(t); n != 2 {
		t.Fatalf("the compared check measured the marker %d time(s), want 2", n)
	}

	// A real edit that breaks one declared check: newly_failing on that one,
	// passed on the other, exit 4.
	edit("greetings-broken\n")
	failing := f.run(t, bin, "check", "--json")
	if failing.exit != 4 {
		t.Fatalf("check after a failing edit exit = %d, want 4 (stdout: %q)", failing.exit, failing.stdout)
	}
	failRows := t67Rows(t, t67Data(t, decodeEnvelope(t, failing)))
	if got := failRows["verification.checks[0]"]["attribution"]; got != "newly_failing" {
		t.Fatalf("the touched check attribution = %v, want newly_failing", got)
	}
	if got := failRows["verification.checks[1]"]["attribution"]; got != "passed" {
		t.Fatalf("the untouched check attribution = %v, want passed", got)
	}

	// S25.1 through check: --only leaves the declared check it excluded
	// not_measured, which is exit 4 and never 0.
	edit("greetings-broken2\n")
	partial := f.run(t, bin, "check", "--only", "verification.checks[0]")
	if partial.exit != 4 {
		t.Fatalf("check --only on a partial set exit = %d, want 4 (stdout: %q)", partial.exit, partial.stdout)
	}
	if want := `verification.checks[1]: not_measured (not measured: excluded by --only "verification.checks[0]")`; !strings.Contains(partial.stdout, want) {
		t.Fatalf("check --only must report the excluded declared check not_measured: %q", partial.stdout)
	}

	// A filter that matches nothing is exit 2 naming the filter, and it
	// measures nothing at all.
	runsBeforeFilter := f.runs(t)
	none := f.run(t, bin, "check", "--only", "nomatch-xyz")
	if none.exit != 2 {
		t.Fatalf("check --only that matches nothing exit = %d, want 2 (stdout: %q)", none.exit, none.stdout)
	}
	if want := `--only "nomatch-xyz" matched none of the 2 declared check(s)`; !strings.Contains(none.stdout, want) {
		t.Fatalf("the empty-filter message must name the filter: %q", none.stdout)
	}
	if got := f.runs(t); got != runsBeforeFilter {
		t.Fatalf("an empty --only filter executed a check: marker runs = %d, want %d", got, runsBeforeFilter)
	}

	// --dry-run prints the plan, executes nothing and needs no grant.
	dry := f.run(t, bin, "check", "--dry-run")
	if dry.exit != 0 {
		t.Fatalf("check --dry-run exit = %d, want 0 (stdout: %q)", dry.exit, dry.stdout)
	}
	if !strings.Contains(dry.stdout, `verification.checks[0]: would run "grep -q greetings-ok attribution.txt"`) {
		t.Fatalf("check --dry-run must print each check it would run: %q", dry.stdout)
	}
	if got := f.runs(t); got != runsBeforeFilter {
		t.Fatalf("check --dry-run executed a check: marker runs = %d, want %d", got, runsBeforeFilter)
	}

	// A declared check that cannot be measured is a hole, not a pass: the run
	// that would have registered the base says so and exits 4, and the check is
	// never reported green.
	hole := t63FixtureRepo(t, func(string) string { return t63EscapingManifest() })
	if g := hole.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all on the hole fixture exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	h := hole.run(t, bin, "check")
	if h.exit != 4 {
		t.Fatalf("check with an unrunnable declared check exit = %d, want 4 (stdout: %q)", h.exit, h.stdout)
	}
	if want := `commands.x-escaping: not_measured (declared cwd "../outside-attribution" escapes the repository root)`; !strings.Contains(h.stdout, want) {
		t.Fatalf("a hole must be reported not_measured with its cause: %q", h.stdout)
	}
	for _, never := range []string{"commands.x-escaping: passed", "commands.x-escaping: newly_failing", "commands.x-escaping: registered (passed"} {
		if strings.Contains(h.stdout, never) {
			t.Fatalf("an unmeasured check was reported %q: %q", never, h.stdout)
		}
	}
}

// TestSmokeT67ShowDeclaresUngrantedChecks: S27.2. Before it hurts, the reader is
// told that this machine has not granted the declared check set and which
// command grants it — in all three modes `show` has — and the output is
// byte-identical when the capability is granted or when no check is declared.
func TestSmokeT67ShowDeclaresUngrantedChecks(t *testing.T) {
	bin := faustBin(t)
	f := t63FixtureRepo(t, t63Manifest)

	textBefore := f.run(t, bin, "show")
	if textBefore.exit != 0 {
		t.Fatalf("show exit = %d, want 0 (stdout: %q stderr: %q)", textBefore.exit, textBefore.stdout, textBefore.stderr)
	}
	if got := strings.Count(textBefore.stdout, t67GrantLine); got != 1 {
		t.Fatalf("show text must carry the not-granted line exactly once, got %d:\n%s", got, textBefore.stdout)
	}
	jsonBefore := f.run(t, bin, "show", "--json")
	if jsonBefore.exit != 0 {
		t.Fatalf("show --json exit = %d (stdout: %q)", jsonBefore.exit, jsonBefore.stdout)
	}
	warningsBefore := t67Warnings(t, decodeEnvelope(t, jsonBefore))
	carried := 0
	for _, w := range warningsBefore {
		if w == t67GrantLine {
			carried++
		}
	}
	if carried != 1 {
		t.Fatalf("show --json must carry the not-granted line exactly once in warnings, got %v", warningsBefore)
	}
	agentsBefore := f.run(t, bin, "show", "--agents-md")
	if agentsBefore.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stdout: %q)", agentsBefore.exit, agentsBefore.stdout)
	}
	if !strings.Contains(agentsBefore.stdout, t67GrantLine) {
		t.Fatalf("show --agents-md must carry the not-granted line:\n%s", agentsBefore.stdout)
	}
	if strings.Index(agentsBefore.stdout, t67GrantLine) < strings.Index(agentsBefore.stdout, "<!-- jai_faust:end -->") {
		t.Fatalf("the not-granted line must follow the block: it states machine state and the committed block must not:\n%s", agentsBefore.stdout)
	}

	// Granting the resolved check set removes the line and nothing else: the
	// text loses exactly that one line.
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	textAfter := f.run(t, bin, "show")
	if want := strings.Replace(textBefore.stdout, t67GrantLine+"\n", "", 1); textAfter.stdout != want {
		t.Fatalf("a granted machine must render the same text minus that one line:\ngot:\n%s\nwant:\n%s", textAfter.stdout, want)
	}
	jsonAfter := decodeEnvelope(t, f.run(t, bin, "show", "--json"))
	warningsAfter := t67Warnings(t, jsonAfter)
	if len(warningsAfter) != len(warningsBefore)-1 || len(warningsAfter) != 0 {
		t.Fatalf("warnings after granting = %v, want %v", warningsAfter, warningsBefore[:len(warningsBefore)-1])
	}
	agentsAfter := f.run(t, bin, "show", "--agents-md")
	if agentsAfter.stdout != textAgentsBlock(agentsBefore.stdout) {
		t.Fatalf("a granted machine must render the block byte-identically:\ngot:\n%s\nwant:\n%s", agentsAfter.stdout, textAgentsBlock(agentsBefore.stdout))
	}
	if !strings.HasSuffix(agentsAfter.stdout, "<!-- jai_faust:end -->\n") {
		t.Fatalf("the granted --agents-md output is the block and nothing else: %q", agentsAfter.stdout)
	}
	// And the block it prints is the block init installs for the same manifest.
	if r := f.run(t, bin, "init", "--agents-md"); r.exit != 0 {
		t.Fatalf("init --agents-md exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	installed, err := os.ReadFile(filepath.Join(f.repo, "AGENTS.md"))
	if err != nil {
		t.Fatalf("init --agents-md did not write AGENTS.md: %v", err)
	}
	if string(installed) != agentsAfter.stdout {
		t.Fatalf("the installed block diverges from show --agents-md on a granted machine:\n%q\n%q", installed, agentsAfter.stdout)
	}

	// No check declared: no line, in any mode, and granting changes nothing
	// byte for byte — including the delivery block.
	noChecks := t63FixtureRepo(t, func(string) string { return t67NoChecksManifest() })
	textNo := noChecks.run(t, bin, "show")
	jsonNo := noChecks.run(t, bin, "show", "--json")
	agentsNo := noChecks.run(t, bin, "show", "--agents-md")
	for mode, r := range map[string]runResult{"show": textNo, "show --json": jsonNo, "show --agents-md": agentsNo} {
		if r.exit != 0 {
			t.Fatalf("%s on a no-checks manifest exit = %d (stdout: %q stderr: %q)", mode, r.exit, r.stdout, r.stderr)
		}
		if strings.Contains(r.stdout, t67GrantLine) || strings.Contains(r.stdout, "not granted") {
			t.Fatalf("%s must not carry the not-granted line when no check is declared: %q", mode, r.stdout)
		}
	}
	if g := noChecks.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all on a no-checks manifest exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	if after := noChecks.run(t, bin, "show"); after.stdout != textNo.stdout {
		t.Fatalf("granting changed the show text of a no-checks manifest:\n%q\n%q", textNo.stdout, after.stdout)
	}
	if after := noChecks.run(t, bin, "show", "--json"); after.stdout != jsonNo.stdout {
		t.Fatalf("granting changed the show --json output of a no-checks manifest:\n%q\n%q", jsonNo.stdout, after.stdout)
	}
	if after := noChecks.run(t, bin, "show", "--agents-md"); after.stdout != agentsNo.stdout {
		t.Fatalf("granting changed the --agents-md block of a no-checks manifest:\n%q\n%q", agentsNo.stdout, after.stdout)
	}
	if r := noChecks.run(t, bin, "init", "--agents-md"); r.exit != 0 {
		t.Fatalf("init --agents-md on a no-checks manifest exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	noChecksBlock, err := os.ReadFile(filepath.Join(noChecks.repo, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(noChecksBlock) != agentsNo.stdout {
		t.Fatalf("the no-checks block diverges from show --agents-md:\n%q\n%q", noChecksBlock, agentsNo.stdout)
	}
}

// textAgentsBlock strips the trailing S27.2 line from a `show --agents-md`
// output, leaving the block the granted machine must render.
func textAgentsBlock(out string) string {
	return strings.TrimSuffix(out, t67GrantLine+"\n")
}

// TestSmokeT67RefusalNamesCapabilityNotFingerprint: S27.3. The exit-5 refusal
// of baseline, check and delta names the capability as type/name, and the full
// fingerprint travels only in error.details.fingerprint — where the machine that
// grants it reads it.
func TestSmokeT67RefusalNamesCapabilityNotFingerprint(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	bin := faustBin(t)

	refusal := f.run(t, bin, "check", "--json")
	if refusal.exit != 5 {
		t.Fatalf("check without a grant exit = %d, want 5 (stdout: %q stderr: %q)", refusal.exit, refusal.stdout, refusal.stderr)
	}
	env := decodeEnvelope(t, refusal)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error = %v, want capability_not_granted", env["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "checks/declared") {
		t.Fatalf("the refusal must name the capability as type/name: %q", msg)
	}
	if strings.Contains(msg, "sha256:") {
		t.Fatalf("the refusal message must not carry the fingerprint: %q", msg)
	}
	details, _ := errObj["details"].(map[string]any)
	fp, _ := details["fingerprint"].(string)
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(fp) {
		t.Fatalf("error.details.fingerprint = %q, want sha256:<64 lowercase hex>", fp)
	}

	// Text mode of all three commands: the name, never the hash.
	for _, cmd := range []string{"baseline", "check", "delta"} {
		r := f.run(t, bin, cmd)
		if r.exit != 5 {
			t.Fatalf("%s without a grant exit = %d, want 5 (stdout: %q)", cmd, r.exit, r.stdout)
		}
		if !strings.Contains(r.stdout, "checks/declared") {
			t.Fatalf("%s exit-5 text must name the capability: %q", cmd, r.stdout)
		}
		if strings.Contains(r.stdout, "sha256:") {
			t.Fatalf("%s exit-5 text must not carry the fingerprint: %q", cmd, r.stdout)
		}
		if !strings.Contains(r.stdout, "jai_faust grant --allow checks/declared") {
			t.Fatalf("%s exit-5 text must name the narrow granting command: %q", cmd, r.stdout)
		}
	}

	// The fingerprint in details is the one the machine actually grants: the
	// human runs the named command and the grant it writes is that fingerprint.
	if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	list := decodeEnvelope(t, f.run(t, bin, "grant", "--list", "--json"))
	listData := t67Data(t, list)
	grants, _ := listData["grants"].([]any)
	if len(grants) != 1 {
		t.Fatalf("grant --list must report exactly the granted check set: %v", listData["grants"])
	}
	grant, _ := grants[0].(map[string]any)
	if grant["fingerprint"] != fp {
		t.Fatalf("the granted fingerprint %v is not the one the refusal named in details: %q", grant["fingerprint"], fp)
	}
	if grant["capability_type"] != "checks" || grant["capability_name"] != "declared" {
		t.Fatalf("the granted capability is not checks/declared: %v", grant)
	}
	// And it unblocks the daily verb: the same invocation now measures.
	after := f.run(t, bin, "check", "--json")
	if after.exit != 3 {
		t.Fatalf("granted check exit = %d, want 3 (registered the base) (stdout: %q)", after.exit, after.stdout)
	}
}

// ---- T68: the instrument says what it measured, and no more ----------------
//
// S28, end to end: a refusal that names the narrow capability and hands the
// agent no runnable grant, a flake that is reported as instability instead of
// blame, and a delivery block that carries behaviour. Every assertion is
// observable from outside the process: the exit code, the stdout document and
// the marker file only an executed check writes.

// namesGrantAll reports whether s names the blanket grant command. It is not a
// plain substring test: `jai_faust grant --allow <capability>` starts with the same
// bytes and is exactly the narrow command S28.1 requires.
func namesGrantAll(s string) bool {
	const blanket = "jai_faust grant --all"
	for i := 0; ; {
		j := strings.Index(s[i:], blanket)
		if j < 0 {
			return false
		}
		j += i
		if !strings.HasPrefix(s[j+len(blanket):], "ow") {
			return true
		}
		i = j + 1
	}
}

// TestSmokeT68RefusalOffersNoRunnableGrant: S28.1. The refusal names the narrow
// capability a human has to grant, and its JSON `next[]` is an ask-the-human
// entry with no command: granting on the human's behalf must not be one exec
// away from an agent that was just told no.
func TestSmokeT68RefusalOffersNoRunnableGrant(t *testing.T) {
	f := t63FixtureRepo(t, t63Manifest)
	bin := faustBin(t)

	text := f.run(t, bin, "check")
	if text.exit != 5 {
		t.Fatalf("check without a grant exit = %d, want 5 (stdout: %q stderr: %q)", text.exit, text.stdout, text.stderr)
	}
	if !strings.Contains(text.stdout, "`jai_faust grant --allow checks/declared`") {
		t.Fatalf("the refusal must name the narrow command: %q", text.stdout)
	}
	if namesGrantAll(text.stdout) {
		t.Fatalf("the refusal names `jai_faust grant --all`, which grants every capability the repository resolves: %q", text.stdout)
	}

	doc := decodeEnvelope(t, f.run(t, bin, "check", "--json"))
	if namesGrantAll(f.run(t, bin, "check", "--json").stdout) {
		t.Fatal("the refusal document names `jai_faust grant --all`")
	}
	next, _ := doc["next"].([]any)
	if len(next) != 1 {
		t.Fatalf("next = %v, want exactly one ask-the-human entry", doc["next"])
	}
	entry, _ := next[0].(map[string]any)
	if entry["by"] != "user" {
		t.Fatalf("next[].by = %v, want user", entry["by"])
	}
	if entry["command"] != nil {
		t.Fatalf("next[].command = %v, want null: a refusal must not carry a runnable grant", entry["command"])
	}
	if desc, _ := entry["description"].(string); !strings.Contains(desc, "checks/declared") {
		t.Fatalf("next[].description = %q, want the capability named", desc)
	}

	// Nothing ran, and the agent is not holding a door: no grants file was
	// written either.
	if n := f.runs(t); n != 0 {
		t.Fatalf("the ungranted check executed something: marker runs = %d", n)
	}
}

// TestSmokeT68FlakeIsUnstableNotACause: S28.2/S28.3. A check that flaps with no
// edit is measured twice through `check --remeasure`: the verdict is
// `unstable`, the row says `samples: 2`, and both observations stay in the
// store instead of the second destroying the first.
func TestSmokeT68FlakeIsUnstableNotACause(t *testing.T) {
	bin := faustBin(t)
	flakyFixture := func(t *testing.T) (*t63Fixture, string) {
		t.Helper()
		state := t.TempDir()
		counter := filepath.Join(state, "counter")
		// The counter lives outside the tree, so the identity never moves: the
		// check fails on an odd observation and passes on an even one.
		f := t63FixtureRepo(t, func(string) string {
			return `version: 1
name: lab.attribution
short: attr
purpose: >
  Disposable copy of the lab contract, measuring a check that flaps.
path: "."

commands:
  x-flaky: n=$(cat ` + counter + ` 2>/dev/null || printf 0); n=$((n+1)); printf %s $n > ` + counter + `; [ $((n % 2)) -eq 0 ]
`
		})
		if g := f.run(t, bin, "grant", "--all"); g.exit != 0 {
			t.Fatalf("grant --all exit = %d (stdout: %q)", g.exit, g.stdout)
		}
		return f, state
	}

	// JSON: the two observations of one identity disagree, and the row says so.
	f, _ := flakyFixture(t)
	first := f.run(t, bin, "check", "--json")
	if first.exit != 3 {
		t.Fatalf("first check exit = %d, want 3 (recorded the base) (stdout: %q)", first.exit, first.stdout)
	}
	second := f.run(t, bin, "check", "--remeasure", "--json")
	if second.exit != 4 {
		t.Fatalf("check --remeasure exit = %d, want 4: one identity measured twice, disagreeing (stdout: %q)", second.exit, second.stdout)
	}
	data := t67Data(t, decodeEnvelope(t, second))
	row, ok := t67Rows(t, data)["commands.x-flaky"]
	if !ok {
		t.Fatalf("row for the flapping check missing: %v", data["checks"])
	}
	if row["attribution"] != "unstable" {
		t.Fatalf("attribution = %v, want unstable: the tree did not move, so no edit can be blamed", row["attribution"])
	}
	if got, _ := row["samples"].(float64); int(got) != 2 {
		t.Fatalf("samples = %v, want 2", row["samples"])
	}
	if row["base_status"] != "failed" {
		t.Fatalf("base_status = %v, want the original observation", row["base_status"])
	}
	if entries := t68RecordEntries(t, f); len(entries) != 2 {
		t.Fatalf("the record holds %d observations, want both that were taken", len(entries))
	}

	// Text: one line per check, the count when it is greater than one, and the
	// verdict named as a fact.
	textFixture, _ := flakyFixture(t)
	if r := textFixture.run(t, bin, "check"); r.exit != 3 {
		t.Fatalf("first text check exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	text := textFixture.run(t, bin, "check", "--remeasure")
	if text.exit != 4 {
		t.Fatalf("text check --remeasure exit = %d, want 4 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "commands.x-flaky: unstable (2 samples of one identity disagree: base failed, head exit 0)") {
		t.Fatalf("text must report the instability with its sample count: %q", text.stdout)
	}
}

// t68RecordEntries returns the entries of the fixture's single state record.
func t68RecordEntries(t *testing.T, f *t63Fixture) []map[string]any {
	t.Helper()
	records, err := filepath.Glob(filepath.Join(f.env["FAUST_STATE_DIR"], "baseline", "*.json"))
	if err != nil || len(records) != 1 {
		t.Fatalf("state records = %v (err %v), want exactly one", records, err)
	}
	raw, rerr := os.ReadFile(records[0])
	if rerr != nil {
		t.Fatal(rerr)
	}
	var doc struct {
		Entries []map[string]any `json:"entries"`
	}
	if jerr := json.Unmarshal(raw, &doc); jerr != nil {
		t.Fatalf("state record is not readable JSON: %v", jerr)
	}
	return doc.Entries
}
