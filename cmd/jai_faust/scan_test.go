package main

// Golden tests for `jai_faust scan` and the machine index (SPEC §4.3 scan row,
// §6.4, invariant 5/9/10, T32/S10): the index at <state dir>/index.json is a
// disposable cache rebuilt by scan; scan walks roots, decodes and validates
// every jai_faust.yml, spawns nothing, and is byte-identical on rerun. The §3.5
// index-level uniqueness codes (name_not_unique, short_not_unique) fire from
// validate/ls when the index exists and are skipped when it does not.
//
// Hermetic: every test overrides FAUST_STATE_DIR/FAUST_CONFIG_DIR/HOME into
// temp dirs; the real ~/.local/state and ~/.config are never touched.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const scanManifestA = `version: 1
name: alpha
short: alpha
purpose: First scan fixture repository.
path: "."
stack:
  - go
`

const scanManifestB = `version: 1
name: beta
short: beta
purpose: Second scan fixture repository.
path: "."
stack:
  - go
`

// scanRepo creates <root>/<dir>/jai_faust.yml with the given name/short and a
// .git marker so validate's repo-root check passes. Returns the repo dir.
func scanRepo(t *testing.T, root, dir, name, short string) string {
	t.Helper()
	repo := filepath.Join(root, dir)
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	yamlText := strings.Replace(scanManifestA, "name: alpha", "name: "+name, 1)
	yamlText = strings.Replace(yamlText, "short: alpha", "short: "+short, 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(yamlText), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

// scanStateEnv returns a hermetic env with a KNOWN FAUST_STATE_DIR so tests
// can locate the index file the binary writes.
func scanStateEnv(t *testing.T, stateDir string) []string {
	t.Helper()
	base := hermeticEnv(t)
	var out []string
	for _, e := range base {
		if !strings.HasPrefix(e, "FAUST_STATE_DIR=") {
			out = append(out, e)
		}
	}
	return append(out, "FAUST_STATE_DIR="+stateDir)
}

func runFaustEnv(t *testing.T, bin, dir string, env []string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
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

// readIndex parses the index file at path.
func readIndex(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read index %s: %v", path, err)
	}
	if !json.Valid(data) {
		t.Fatalf("index %s is not valid JSON: %q", path, data)
	}
	var idx map[string]any
	if err := json.Unmarshal(data, &idx); err != nil {
		t.Fatal(err)
	}
	return idx
}

// ---- scan: golden exit 0, text and --json ---------------------------------

func TestScanBuildsIndexTextExit0(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	scanRepo(t, root, "repoB", "beta", "beta")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	index := filepath.Join(state, "index.json")

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "wrote " + index + " (2 entries)\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty on success, got %q", r.stderr)
	}

	idx := readIndex(t, index)
	if idx["version"] != float64(1) {
		t.Fatalf("index version wrong: %v", idx["version"])
	}
	entries, ok := idx["entries"].([]any)
	if !ok || len(entries) != 2 {
		t.Fatalf("index entries wrong: %v", idx["entries"])
	}
	// Sorted by short, stable key order, no timestamps (SPEC §4.3 scan row).
	e0, _ := entries[0].(map[string]any)
	e1, _ := entries[1].(map[string]any)
	if e0["short"] != "alpha" || e1["short"] != "beta" {
		t.Fatalf("entries must be sorted by short: %v %v", e0["short"], e1["short"])
	}
	if e0["name"] != "alpha" || e0["purpose"] == "" || e0["hash"] == "" {
		t.Fatalf("entry identity wrong: %v", e0)
	}
	if e0["path"] != filepath.Join(realPath(t, filepath.Join(root, "repoA"))) {
		t.Fatalf("entry path = %v, want resolved repo root %v", e0["path"], filepath.Join(realPath(t, filepath.Join(root, "repoA"))))
	}
	for _, key := range []string{"short", "name", "purpose", "path", "stack", "commands", "services", "mcp", "skills", "subagents", "hash"} {
		if _, present := e0[key]; !present {
			t.Fatalf("entry missing %q: %v", key, e0)
		}
	}
	if _, present := e0["timestamp"]; present {
		t.Fatalf("entry must not carry timestamps: %v", e0)
	}
	// The state dir holds only the index: scan writes nothing else.
	matches, _ := filepath.Glob(filepath.Join(state, "*"))
	if len(matches) != 1 {
		t.Fatalf("state dir must hold only index.json, got %v", matches)
	}
}

func TestScanJSONSuccess(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty on success, got %q", r.stderr)
	}
	envDoc := requireEnvelope(t, r)
	if envDoc["command"] != "scan" || envDoc["ok"] != true || envDoc["error"] != nil {
		t.Fatalf("envelope wrong: %v", envDoc)
	}
	data, ok := envDoc["data"].(map[string]any)
	if !ok {
		t.Fatalf("data wrong: %v", envDoc["data"])
	}
	if data["index_path"] != filepath.Join(state, "index.json") {
		t.Fatalf("data.index_path = %v", data["index_path"])
	}
	if data["entries"] != float64(1) {
		t.Fatalf("data.entries = %v, want 1", data["entries"])
	}
	if data["changed"] != true {
		t.Fatalf("first run must report changed:true: %v", data["changed"])
	}
}

func TestScanJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	cmd := exec.Command(bin, "scan", "--root", root, "--json")
	cmd.Dir = root
	cmd.Env = env
	pyOut, pyErr := pipeThroughJSONTool(t, cmd)
	if !strings.Contains(pyOut, `"schema": "faust/v1"`) || !strings.Contains(pyOut, `"index_path"`) {
		t.Fatalf("scan --json success envelope did not survive json.tool: %q (stderr: %q)", pyOut, pyErr)
	}
}

// ---- scan: idempotency (invariant 5, SPEC §7 acceptance 6) -----------------

func TestScanSecondRunByteIdentical(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	index := filepath.Join(state, "index.json")

	first := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if first.exit != 0 {
		t.Fatalf("first exit = %d, want 0 (stderr: %q)", first.exit, first.stderr)
	}
	afterFirst, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	second := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if second.exit != 0 {
		t.Fatalf("second exit = %d, want 0 (documented second-run exit code)", second.exit)
	}
	afterSecond, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if string(afterFirst) != string(afterSecond) {
		t.Fatalf("second run is not byte-identical:\n%s\n---\n%s", afterFirst, afterSecond)
	}
	if second.stdout != "index unchanged: "+index+" (1 entries)\n" {
		t.Fatalf("second-run stdout = %q", second.stdout)
	}
	// --json: second run reports changed:false, exit 0.
	fj := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--json")
	sj := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--json")
	if fj.exit != sj.exit || fj.exit != 0 {
		t.Fatalf("--json exits differ: %d %d", fj.exit, sj.exit)
	}
	dj, _ := requireEnvelope(t, sj)["data"].(map[string]any)
	if dj == nil || dj["changed"] != false {
		t.Fatalf("second --json run must report changed:false: %v", dj)
	}
}

// ---- scan: golden exit 2 (invalid discovered manifest) ----------------------

func TestScanInvalidManifestExit2(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	bad := filepath.Join(root, "bad")
	if err := os.MkdirAll(filepath.Join(bad, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "jai_faust.yml"), []byte(scanManifestA+"bogus: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	index := filepath.Join(state, "index.json")

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.HasPrefix(r.stdout, "scan: 1 invalid manifest(s)\n") {
		t.Fatalf("stdout = %q", r.stdout)
	}
	if !strings.Contains(r.stdout, filepath.Join(bad, "jai_faust.yml")) || !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout must name the invalid manifest path and code: %q", r.stdout)
	}
	// Rejected input leaves no state: the index is not written.
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Fatalf("invalid scan must not write the index: %v", err)
	}

	rj := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--json")
	if rj.exit != 2 {
		t.Fatalf("--json exit = %d, want 2", rj.exit)
	}
	envDoc := requireEnvelope(t, rj)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	if envDoc["data"] != nil {
		t.Fatalf("data must be null on failure: %v", envDoc["data"])
	}
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("violations wrong: %v", errObj["violations"])
	}
	v0, _ := violations[0].(map[string]any)
	if v0["code"] != "unknown_field" || !strings.Contains(v0["message"].(string), filepath.Join(bad, "jai_faust.yml")) {
		t.Fatalf("violation wrong: %v", v0)
	}
	meta, _ := envDoc["meta"].(map[string]any)
	if meta["exit_code"] != float64(2) {
		t.Fatalf("meta wrong: %v", envDoc["meta"])
	}
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Fatalf("--json invalid scan must not write the index either")
	}
}

func TestScanInvalidManifestLeavesExistingIndexByteIdentical(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	index := filepath.Join(state, "index.json")

	ok := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if ok.exit != 0 {
		t.Fatalf("setup scan exit = %d", ok.exit)
	}
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(root, "bad")
	os.MkdirAll(filepath.Join(bad, ".git"), 0o755)
	os.WriteFile(filepath.Join(bad, "jai_faust.yml"), []byte(scanManifestA+"bogus: 1\n"), 0o644)

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2", r.exit)
	}
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("failed scan mutated the existing index")
	}
}

// ---- scan: golden exit 3 (missing root) -------------------------------------

func TestScanRootMissingExit3(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	missing := filepath.Join(dir, "nope")

	r := runFaustEnv(t, bin, dir, env, "scan", "--root", missing)
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "scan root not found: "+missing+"\n" {
		t.Fatalf("stdout = %q", r.stdout)
	}
	rj := runFaustEnv(t, bin, dir, env, "scan", "--root", missing, "--json")
	if rj.exit != 3 {
		t.Fatalf("--json exit = %d, want 3", rj.exit)
	}
	envDoc := requireEnvelope(t, rj)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" || errObj["path"] != missing {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	meta, _ := envDoc["meta"].(map[string]any)
	if meta["exit_code"] != float64(3) {
		t.Fatalf("meta wrong: %v", envDoc["meta"])
	}
}

// ---- scan: golden exit 1 (usage) and flag ownership -------------------------

func TestScanUsageExit1(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	for _, args := range [][]string{
		{"scan", "--bogus"},
		{"scan", "extra"},
		{"scan", "--depth", "abc"},
		{"scan", "--depth", "0"},
		{"scan", "--root"},
	} {
		r := runFaust(t, bin, dir, args...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
		if r.stdout != "" {
			t.Fatalf("%v stdout must be empty on usage error, got %q", args, r.stdout)
		}
	}
	rj := runFaust(t, bin, dir, "--json", "scan", "--bogus")
	if rj.exit != 1 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json usage envelope broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	envDoc := requireEnvelope(t, rj)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage envelope error wrong: %v", envDoc["error"])
	}
}

func TestScanFlagsRejectedByOtherCommands(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	for _, args := range [][]string{
		{"validate", "--root", "/tmp"},
		{"ls", "--depth", "2"},
		{"show", "--prune"},
	} {
		r := runFaust(t, bin, repo, args...)
		if r.exit != 1 || !strings.Contains(r.stderr, "unknown flag") {
			t.Fatalf("%v should be a usage error, got: %+v", args, r)
		}
	}
}

// ---- scan: dry-run writes nothing -------------------------------------------

func TestScanDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	index := filepath.Join(state, "index.json")

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--dry-run")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != "would write "+index+" (1 entries)\n" {
		t.Fatalf("stdout = %q", r.stdout)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("--dry-run must not create the state dir: %v", err)
	}
	// A second dry-run is identical; then a real run follows the dry-run.
	r2 := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--dry-run")
	if r2.exit != r.exit || r2.stdout != r.stdout {
		t.Fatalf("--dry-run not idempotent:\n%+v\n%+v", r, r2)
	}
	w := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if w.exit != 0 || w.stdout != "wrote "+index+" (1 entries)\n" {
		t.Fatalf("real run after dry-run wrong: %+v", w)
	}
}

// ---- scan: default roots, depth, prune --------------------------------------

func TestScanDefaultRootIsHome(t *testing.T) {
	bin := faustBin(t)
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	os.MkdirAll(cfg, 0o755)
	state := filepath.Join(home, ".local", "state", "jai_faust")
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "FAUST_") {
			continue
		}
		env = append(env, e)
	}
	env = append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"FAUST_CONFIG_DIR="+cfg,
		"FAUST_STATE_DIR="+state,
	)
	// No --root: scan defaults to $HOME and finds the repo under it.
	scanRepo(t, home, "repos/alpha", "alpha", "alpha")
	r := runFaustEnv(t, bin, home, env, "scan")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "wrote "+filepath.Join(state, "index.json")+" (1 entries)\n" {
		t.Fatalf("stdout = %q", r.stdout)
	}
	idx := readIndex(t, filepath.Join(state, "index.json"))
	entries, _ := idx["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("default $HOME scan must find the repo under HOME: %v", idx["entries"])
	}
}

func TestScanDepthAndPrune(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "one", "alpha", "alpha")                                   // 1 level below root
	scanRepo(t, root, "a/b/c", "gamma", "gamma")                                 // 3 levels below root
	scanRepo(t, root, filepath.Join("node_modules", "hidden"), "delta", "delta") // pruned
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	index := filepath.Join(state, "index.json")

	// Default depth 3: one + a/b/c found, node_modules pruned.
	r := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if r.exit != 0 || r.stdout != "wrote "+index+" (2 entries)\n" {
		t.Fatalf("default scan wrong: exit %d stdout %q", r.exit, r.stdout)
	}
	idx := readIndex(t, index)
	entries, _ := idx["entries"].([]any)
	for _, e := range entries {
		em, _ := e.(map[string]any)
		if em["short"] == "delta" {
			t.Fatal("pruned dir (node_modules) must not be scanned")
		}
	}

	// --depth 1: only direct children.
	r1 := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--depth", "1")
	if r1.exit != 0 || r1.stdout != "wrote "+index+" (1 entries)\n" {
		t.Fatalf("--depth 1 wrong: exit %d stdout %q", r1.exit, r1.stdout)
	}
}

func TestScanIndexPathOverride(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)
	custom := filepath.Join(t.TempDir(), "custom-index.json")

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root, "--index", custom)
	if r.exit != 0 || r.stdout != "wrote "+custom+" (1 entries)\n" {
		t.Fatalf("--index override wrong: exit %d stdout %q", r.exit, r.stdout)
	}
	if _, err := os.Stat(filepath.Join(state, "index.json")); !os.IsNotExist(err) {
		t.Fatal("--index must redirect the write away from the state dir")
	}
	readIndex(t, custom)
}

// ---- invariant 9: scan spawns nothing and makes no network call -------------

func TestScanDoesNotExecuteManifests(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	trap := filepath.Join(t.TempDir(), "pwned")
	manifest := `version: 1
name: alpha
short: alpha
purpose: Trap manifest; nothing here may ever execute.
path: "."
stack:
  - go

commands:
  build: touch ` + trap + `
  test: sh -c 'touch ` + trap + `2'

services:
  - name: trap
    cmd: touch ` + trap + `3
    readiness:
      port: 9999
`
	repo := filepath.Join(root, "repoA")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(manifest), 0o644)
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	r := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	for _, p := range []string{trap, trap + "2", trap + "3"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("scan executed manifest content: %s was created", p)
		}
	}
}

// ---- §3.5 uniqueness codes: validate/ls against the index -------------------

func TestValidateShortNotUniqueAfterScan(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	repoA := scanRepo(t, root, "repoA", "alpha", "shared")
	repoB := scanRepo(t, root, "repoB", "beta", "shared") // same short, different repo
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	scan := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if scan.exit != 0 {
		t.Fatalf("setup scan exit = %d", scan.exit)
	}

	r := runFaustEnv(t, bin, repoB, env, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "short_not_unique") || !strings.Contains(r.stdout, repoA) {
		t.Fatalf("stdout must report short_not_unique naming the colliding path %s: %q", repoA, r.stdout)
	}

	rj := runFaustEnv(t, bin, repoB, env, "validate", "--json")
	if rj.exit != 2 {
		t.Fatalf("--json exit = %d, want 2", rj.exit)
	}
	envDoc := requireEnvelope(t, rj)
	errObj, _ := envDoc["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("violations wrong: %v", errObj["violations"])
	}
	v0, _ := violations[0].(map[string]any)
	if v0["code"] != "short_not_unique" || v0["field"] != "short" || !strings.Contains(v0["message"].(string), repoA) {
		t.Fatalf("violation wrong: %v", v0)
	}
	meta, _ := envDoc["meta"].(map[string]any)
	if meta["exit_code"] != float64(2) {
		t.Fatalf("meta wrong: %v", envDoc["meta"])
	}
}

func TestValidateNameNotUniqueAfterScan(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	repoA := scanRepo(t, root, "repoA", "same", "alpha")
	repoB := scanRepo(t, root, "repoB", "same", "beta") // same name, different short
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	scan := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if scan.exit != 0 {
		t.Fatalf("setup scan exit = %d", scan.exit)
	}
	r := runFaustEnv(t, bin, repoB, env, "validate")
	if r.exit != 2 || !strings.Contains(r.stdout, "name_not_unique") || !strings.Contains(r.stdout, repoA) {
		t.Fatalf("name collision wrong: exit %d stdout %q", r.exit, r.stdout)
	}
}

func TestLsShortNotUniqueExit2NamesPaths(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	repoA := scanRepo(t, root, "repoA", "alpha", "shared")
	repoB := scanRepo(t, root, "repoB", "beta", "shared")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	scan := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if scan.exit != 0 {
		t.Fatalf("setup scan exit = %d", scan.exit)
	}
	// SPEC §7 v1 acceptance 4: ls --json on two manifests sharing a short
	// exits 2 with the colliding paths named.
	r := runFaustEnv(t, bin, repoB, env, "ls", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	envDoc := requireEnvelope(t, r)
	errObj, _ := envDoc["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("violations wrong: %v", errObj["violations"])
	}
	v0, _ := violations[0].(map[string]any)
	if v0["code"] != "short_not_unique" || !strings.Contains(v0["message"].(string), repoA) {
		t.Fatalf("violation must name the colliding path %s: %v", repoA, v0)
	}
}

func TestValidateWithoutIndexSkipsUniqueness(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	scanRepo(t, root, "repoA", "alpha", "shared")
	scanRepo(t, root, "repoB", "beta", "shared") // same short, but NO index
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	// The index is a cache (invariant 10): without it, uniqueness checks are
	// skipped and the manifests validate on their own.
	r := runFaustEnv(t, bin, filepath.Join(root, "repoB"), env, "validate")
	if r.exit != 0 || r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("validate without an index must stay green: exit %d stdout %q", r.exit, r.stdout)
	}
}

func TestValidateSameRepoIsNotACollision(t *testing.T) {
	bin := faustBin(t)
	root := t.TempDir()
	repoA := scanRepo(t, root, "repoA", "alpha", "alpha")
	state := filepath.Join(t.TempDir(), "state")
	env := scanStateEnv(t, state)

	scan := runFaustEnv(t, bin, root, env, "scan", "--root", root)
	if scan.exit != 0 {
		t.Fatalf("setup scan exit = %d", scan.exit)
	}
	// The repo's own index entry is the same repo root: not a collision.
	r := runFaustEnv(t, bin, repoA, env, "validate")
	if r.exit != 0 || r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("self entry must not collide: exit %d stdout %q", r.exit, r.stdout)
	}
}

func TestCorruptIndexFailsOpenWithWarning(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	state := filepath.Join(t.TempDir(), "state")
	os.MkdirAll(state, 0o755)
	os.WriteFile(filepath.Join(state, "index.json"), []byte("{{{not json"), 0o644)
	env := scanStateEnv(t, state)

	// A corrupt cache never blocks the truth (invariant 10): the manifest
	// validates, with a warning that the index was unreadable.
	r := runFaustEnv(t, bin, repo, env, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "warning: index_unreadable") {
		t.Fatalf("stdout must warn about the unreadable index: %q", r.stdout)
	}
	rj := runFaustEnv(t, bin, repo, env, "validate", "--json")
	if rj.exit != 0 {
		t.Fatalf("--json exit = %d, want 0", rj.exit)
	}
	envDoc := requireEnvelope(t, rj)
	warnings, _ := envDoc["warnings"].([]any)
	if len(warnings) != 1 || !strings.Contains(warnings[0].(string), "index_unreadable") {
		t.Fatalf("warnings wrong: %v", envDoc["warnings"])
	}
}

// ---- help footer documents scan as implemented ------------------------------

func TestScanHelpFooter(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	h := runFaust(t, bin, dir, "--help")
	if h.exit != 0 {
		t.Fatalf("--help exit = %d", h.exit)
	}
	if !strings.Contains(h.stdout, "scan are implemented in this build") {
		t.Fatalf("help footer must list scan as implemented: %q", h.stdout)
	}
	if !strings.Contains(h.stdout, "--root <dir>") || !strings.Contains(h.stdout, "--depth <n>") {
		t.Fatalf("help must document scan flags: %q", h.stdout)
	}
}
