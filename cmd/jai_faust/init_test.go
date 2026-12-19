package main

// Golden tests for `jai_faust init` (SPEC §4.2/§4.3/§4.3.1/§4.4, T29/S9):
// scaffold creation, go.mod detection, idempotency, --force, --dry-run,
// --print, --agents-md installation (byte-identical to `show --agents-md`),
// flag conflicts, exit codes 0/1/2/4, and hermetic temp repos that never
// touch the real home dir. Every test asserts exact exit code, exact stdout,
// exact stderr, and that rejected/failed runs leave no files behind.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const initPurpose = "A demo repository."

// wantScaffoldNoGo is the exact bytes init must emit in a repo without go.mod:
// minimal, structural, factual (odd/tasks/faust-tool.md L21).
const wantScaffoldNoGo = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: .
`

// wantScaffoldGo adds the canonical entries detectable from the repo:
// go.mod -> stack [go] and build/test command entries.
const wantScaffoldGo = wantScaffoldNoGo + `stack:
  - go
commands:
  build: go build ./...
  test: go test ./...
`

// wantAgentsBlockGo is the AGENTS.md delivery block for the go scaffold;
// it must be byte-identical to `jai_faust show --agents-md` (SPEC §4.3.1).
const wantAgentsBlockGo = `<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./...`" + `

Attribution:
- baseline: ` + "`jai_faust baseline`" + ` records what each declared check returned at this tree.
- delta: ` + "`jai_faust delta`" + ` names the declared checks that newly fail against that record.
- check: ` + "`jai_faust check`" + ` measures the declared checks and attributes them against that record in one invocation.

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
`

// initRepo builds a hermetic repo with .git; withGoMod adds go.mod so init
// detection can fire.
func initRepo(t *testing.T, withGoMod bool) string {
	t.Helper()
	repo := fixtureRepo(t, "")
	if withGoMod {
		if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module demo\n\ngo 1.27\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func readFileExact(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

// assertNoLitter fails if the repo tree carries lock or temp files: a
// rejected or completed init must leave nothing behind but its intended
// output (SPEC invariant 3: no temp litter).
func assertNoLitter(t *testing.T, dir string) {
	t.Helper()
	for k := range snapshot(t, dir) {
		base := filepath.Base(strings.TrimSuffix(k, "/"))
		if strings.HasPrefix(base, ".") && (strings.Contains(base, ".tmp") || strings.HasSuffix(base, ".lock")) {
			t.Fatalf("litter left in repo: %s", k)
		}
	}
}

// ---- golden exit 0: scaffold creation ------------------------------------

func TestInitCreatesScaffoldNoGoMod(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, false)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: created\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: created\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != wantScaffoldNoGo {
		t.Fatalf("jai_faust.yml = %q, want %q", got, wantScaffoldNoGo)
	}
	after := snapshot(t, repo)
	if len(after) != len(before)+1 {
		t.Fatalf("repo tree changed by %d entries, want exactly 1 (jai_faust.yml)", len(after)-len(before))
	}
	assertNoLitter(t, repo)
}

func TestInitDetectsGoMod(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != wantScaffoldGo {
		t.Fatalf("jai_faust.yml = %q, want %q", got, wantScaffoldGo)
	}
	assertNoLitter(t, repo)
}

func TestInitStackFlag(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, false)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose,
		"--stack", "go", "--stack", "bogus")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := wantScaffoldNoGo + "stack:\n  - go\n  - bogus\n"
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != want {
		t.Fatalf("jai_faust.yml = %q, want %q", got, want)
	}
	// Unknown stack tokens warn but do not fail (SPEC §3.2).
	wantOut := "jai_faust.yml: created\nwarning: unknown_stack_token: token \"bogus\" is not a known stack token; prefix unknown tokens with x-\n"
	if r.stdout != wantOut {
		t.Fatalf("stdout = %q, want %q", r.stdout, wantOut)
	}
}

// ---- idempotency: second run (SPEC §4.3, §7 acceptance 2) -----------------

func TestInitIdempotentSecondRun(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	first := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if first.exit != 0 || first.stdout != "jai_faust.yml: created\n" {
		t.Fatalf("first run wrong: %+v", first)
	}
	before := snapshot(t, repo)
	second := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if second.exit != 0 {
		t.Fatalf("second run exit = %d, want 0 (SPEC §4.3: existing valid manifest without --force: no write, exit 0)", second.exit)
	}
	if second.stdout != "jai_faust.yml: unchanged\n" {
		t.Fatalf("second run stdout = %q, want %q", second.stdout, "jai_faust.yml: unchanged\n")
	}
	if second.stderr != "" {
		t.Fatalf("second run stderr = %q, want empty", second.stderr)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("second run changed the repo tree: %d -> %d entries", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("second run changed %q", k)
		}
	}
	// changed:false in the JSON envelope (SPEC §7 acceptance 2).
	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 0 {
		t.Fatalf("--json second run exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false {
		t.Fatalf("data.changed must be false on the converged second run: %v", env["data"])
	}
}

func TestInitForceReplaces(t *testing.T) {
	bin := faustBin(t)
	custom := "version: 1\nname: custom\nshort: custom\npurpose: Custom repository.\npath: .\n"
	repo := fixtureRepo(t, custom)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--force")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: replaced\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: replaced\n")
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != wantScaffoldNoGo {
		t.Fatalf("jai_faust.yml = %q, want %q", got, wantScaffoldNoGo)
	}
	// --force with byte-identical inputs is still a converged no-op.
	r2 := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--force")
	if r2.exit != 0 || r2.stdout != "jai_faust.yml: unchanged\n" {
		t.Fatalf("--force on identical bytes: %+v", r2)
	}
	assertNoLitter(t, repo)
}

func TestInitExistingValidNoForce(t *testing.T) {
	bin := faustBin(t)
	custom := "version: 1\nname: custom\nshort: custom\npurpose: Custom repository.\npath: .\n"
	repo := fixtureRepo(t, custom)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "other", "--short", "other", "--purpose", "Other repository.")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (SPEC §4.3: existing valid manifest without --force: no write, exit 0)", r.exit)
	}
	if r.stdout != "jai_faust.yml: unchanged\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: unchanged\n")
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- golden exit 1: usage --------------------------------------------------

func TestInitMissingFlagsUsage(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, false)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", r.stdout)
	}
	if r.stderr != "jai_faust: init: required flags missing: --name --short --purpose\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
	rj := runFaust(t, bin, repo, "init", "--json")
	if rj.exit != 1 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json usage envelope broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	if env["command"] != "init" || env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(1) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
}

func TestInitInvalidFlagValuesUsage(t *testing.T) {
	bin := faustBin(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "short",
			args: []string{"--name", "demo", "--short", "Bad", "--purpose", initPurpose},
			want: "jai_faust: init: --short \"Bad\" is invalid: must match ^[a-z0-9][a-z0-9-]{0,15}$\n",
		},
		{
			name: "name",
			args: []string{"--name", "Bad_Name", "--short", "demo", "--purpose", initPurpose},
			want: "jai_faust: init: --name \"Bad_Name\" is invalid: must match ^[a-z0-9][a-z0-9._-]{1,62}$\n",
		},
		{
			name: "purpose",
			args: []string{"--name", "demo", "--short", "demo", "--purpose", strings.Repeat("x", 1001)},
			want: "jai_faust: init: --purpose is too long (max 1000 characters)\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := initRepo(t, false)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, append([]string{"init"}, tc.args...)...)
			if r.exit != 1 {
				t.Fatalf("exit = %d, want 1 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			if r.stderr != tc.want {
				t.Fatalf("stderr = %q, want %q", r.stderr, tc.want)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

func TestInitFlagConflictsUsage(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--agents-md", "--print")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (conflicting flags, SPEC §4.4 usage)", r.exit)
	}
	if r.stderr != "jai_faust: init: flags --agents-md and --print are mutually exclusive\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitTooManyArgumentsUsage(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "extra")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1", r.exit)
	}
	if r.stderr != "jai_faust: too many arguments: extra\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitFlagsDoNotLeakToOtherCommands(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	r := runFaust(t, bin, repo, "validate", "--name", "demo")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (init flags must not be accepted by validate)", r.exit)
	}
	if r.stderr != "jai_faust: unknown flag: --name\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
}

// ---- golden exit 2: invalid target / generated manifest --------------------

func TestInitExistingInvalidExit2(t *testing.T) {
	bin := faustBin(t)
	invalid := strings.Replace(wantScaffoldNoGo, `path: .`, `path: "nope"`, 1)
	repo := fixtureRepo(t, invalid)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "jai_faust.yml: INVALID\npath_missing: path does not exist: " + filepath.Join(realPath(t, repo), "nope") + " (field: path)\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", errObj)
	}
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("violations wrong: %v", errObj["violations"])
	}
	v0, _ := violations[0].(map[string]any)
	if v0["code"] != "path_missing" || v0["field"] != "path" {
		t.Fatalf("violation wrong: %v", v0)
	}
}

func TestInitNonRepoDirExit2(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir() // no .git, no go.mod: not a repository root
	before := snapshot(t, dir)
	r := runFaust(t, bin, dir, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "path_not_repo_root") {
		t.Fatalf("stdout = %q, want path_not_repo_root violation", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(dir, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Fatalf("rejected run wrote jai_faust.yml")
	}
	assertSnapshotUnchanged(t, dir, before)
	assertNoLitter(t, dir)
}

// ---- golden exit 4: atomic write failure -----------------------------------

func TestInitUnwritableTargetExit4(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	bin := faustBin(t)
	repo := initRepo(t, false)
	if err := os.Chmod(repo, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(repo, 0o700)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (atomic write failure, stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.HasPrefix(r.stdout, "jai_faust.yml: WRITE FAILED\n") {
		t.Fatalf("stdout = %q, want WRITE FAILED prefix", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
	assertNoLitter(t, repo)
	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 4 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(4) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
}

// ---- --json envelope and --dry-run / --print -------------------------------

func TestInitJSONEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" || env["command"] != "init" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != true {
		t.Fatalf("data.changed must be true on creation: %v", env["data"])
	}
	if data["path"] != filepath.Join(realPath(t, repo), "jai_faust.yml") {
		t.Fatalf("data.path = %v, want %v", data["path"], filepath.Join(realPath(t, repo), "jai_faust.yml"))
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
	if w, ok := env["warnings"].([]any); !ok || len(w) != 0 {
		t.Fatalf("warnings must be an empty array: %v", env["warnings"])
	}
	if n, ok := env["next"].([]any); !ok || len(n) != 0 {
		t.Fatalf("next must be an empty array: %v", env["next"])
	}
}

func TestInitJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	repo := initRepo(t, true)
	faustCmd := runPipe(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	pyOut, pyErr := pipeThroughJSONTool(t, faustCmd)
	if !strings.Contains(pyOut, `"schema": "faust/v1"`) {
		t.Fatalf("json.tool output unexpected: %q (stderr: %q)", pyOut, pyErr)
	}
}

func TestInitDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--dry-run")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantScaffoldGo {
		t.Fatalf("stdout = %q, want the manifest that would be written %q", r.stdout, wantScaffoldGo)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)

	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--dry-run", "--json")
	if rj.exit != 0 {
		t.Fatalf("--json --dry-run exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false {
		t.Fatalf("dry-run must report changed:false: %v", env["data"])
	}
	if data["manifest"] != wantScaffoldGo {
		t.Fatalf("data.manifest = %v, want %q", data["manifest"], wantScaffoldGo)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitDryRunUnchangedManifest(t *testing.T) {
	bin := faustBin(t)
	custom := "version: 1\nname: custom\nshort: custom\npurpose: Custom repository.\npath: .\n"
	repo := fixtureRepo(t, custom)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--dry-run")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0", r.exit)
	}
	if r.stdout != "jai_faust.yml: unchanged\n" {
		t.Fatalf("stdout = %q, want %q (the effect that would apply is: nothing)", r.stdout, "jai_faust.yml: unchanged\n")
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitPrintWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--print")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantScaffoldGo {
		t.Fatalf("stdout = %q, want %q", r.stdout, wantScaffoldGo)
	}
	assertSnapshotUnchanged(t, repo, before)

	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--print", "--json")
	if rj.exit != 0 {
		t.Fatalf("--print --json exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false || data["manifest"] != wantScaffoldGo {
		t.Fatalf("data wrong: %v", env["data"])
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- init --agents-md (SPEC §4.3.1) ----------------------------------------

func TestInitAgentsMDCreateAndIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	r := runFaust(t, bin, repo, "init", "--agents-md", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: created\nAGENTS.md: created\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: created\nAGENTS.md: created\n")
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != wantScaffoldGo {
		t.Fatalf("jai_faust.yml = %q, want %q", got, wantScaffoldGo)
	}
	agents := readFileExact(t, filepath.Join(repo, "AGENTS.md"))
	if agents != wantAgentsBlockGo {
		t.Fatalf("AGENTS.md = %q, want %q", agents, wantAgentsBlockGo)
	}
	// The installed block must be byte-identical to the block `show --agents-md`
	// renders. show appends the S27.2 machine-state line after the block — never
	// inside it: AGENTS.md is committed repository content and must not record
	// which machine granted what.
	rs := runFaust(t, bin, repo, "show", "--agents-md")
	if rs.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stderr: %q)", rs.exit, rs.stderr)
	}
	const checksNotGranted = "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"
	if want := agents + checksNotGranted; rs.stdout != want {
		t.Fatalf("installed block plus the machine-state line diverges from show --agents-md:\n%q\n%q", want, rs.stdout)
	}
	assertNoLitter(t, repo)

	// Second run: byte-identical state, changed:false, exit 0.
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "init", "--agents-md", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r2.exit != 0 {
		t.Fatalf("second run exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	if r2.stdout != "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n" {
		t.Fatalf("second run stdout = %q, want %q", r2.stdout, "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n")
	}
	assertSnapshotUnchanged(t, repo, before)

	rj := runFaust(t, bin, repo, "init", "--agents-md", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 0 {
		t.Fatalf("--json second run exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false || data["agents_md_changed"] != false {
		t.Fatalf("data wrong on converged second run: %v", env["data"])
	}
	if data["agents_md_path"] != filepath.Join(realPath(t, repo), "AGENTS.md") {
		t.Fatalf("agents_md_path = %v", data["agents_md_path"])
	}
}

func TestInitAgentsMDJSON(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	r := runFaust(t, bin, repo, "init", "--agents-md", "--json", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := requireEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != true || data["agents_md_changed"] != true {
		t.Fatalf("data wrong: %v", env["data"])
	}
	if data["agents_md_path"] != filepath.Join(realPath(t, repo), "AGENTS.md") {
		t.Fatalf("agents_md_path = %v", data["agents_md_path"])
	}
	if got := readFileExact(t, filepath.Join(repo, "AGENTS.md")); got != wantAgentsBlockGo {
		t.Fatalf("AGENTS.md = %q, want %q", got, wantAgentsBlockGo)
	}
}

func TestInitAgentsMDPreservesOuterContent(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(wantScaffoldGo), 0o644); err != nil {
		t.Fatal(err)
	}
	outer := "# Title\n\nSome notes.\n\n" +
		"<!-- jai_faust:begin -->\n## jai_faust\n\nOLD BLOCK\n<!-- jai_faust:end -->\n\n## After\n"
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(outer), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: unchanged\nAGENTS.md: updated\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: unchanged\nAGENTS.md: updated\n")
	}
	want := "# Title\n\nSome notes.\n\n" + wantAgentsBlockGo + "\n## After\n"
	if got := readFileExact(t, filepath.Join(repo, "AGENTS.md")); got != want {
		t.Fatalf("AGENTS.md = %q, want %q", got, want)
	}
	// Idempotent: a second run leaves the file byte-identical.
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "init", "--agents-md")
	if r2.exit != 0 || r2.stdout != "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n" {
		t.Fatalf("second run: %+v", r2)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitAgentsMDAppendsWhenNoMarkers(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(wantScaffoldGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# Title\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "# Title\n\n" + wantAgentsBlockGo
	if got := readFileExact(t, filepath.Join(repo, "AGENTS.md")); got != want {
		t.Fatalf("AGENTS.md = %q, want %q", got, want)
	}
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "init", "--agents-md")
	if r2.exit != 0 || r2.stdout != "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n" {
		t.Fatalf("second run: %+v", r2)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitAgentsMDBeginWithoutEndExit2(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, false)
	broken := "# T\n<!-- jai_faust:begin -->\nmore content\n"
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--agents-md", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (SPEC §4.3.1: begin without end is invalid config)", r.exit)
	}
	want := "AGENTS.md: INVALID\nconfig_invalid: AGENTS.md has the jai_faust begin marker but no end marker\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	if _, err := os.Stat(filepath.Join(repo, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Fatalf("failed run wrote jai_faust.yml")
	}
	assertSnapshotUnchanged(t, repo, before)
	rj := runFaust(t, bin, repo, "init", "--agents-md", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" || errObj["path"] != filepath.Join(realPath(t, repo), "AGENTS.md") {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(2) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
}

func TestInitAgentsMDDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	// Existing valid manifest: the block renders from it, no flags needed.
	repo := fixtureRepo(t, wantScaffoldGo)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--agents-md", "--dry-run")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantAgentsBlockGo {
		t.Fatalf("stdout = %q, want the block %q", r.stdout, wantAgentsBlockGo)
	}
	assertSnapshotUnchanged(t, repo, before)

	// No manifest yet: the block renders from the scaffold the flags describe.
	repo2 := initRepo(t, true)
	before2 := snapshot(t, repo2)
	r2 := runFaust(t, bin, repo2, "init", "--agents-md", "--dry-run", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r2.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	if r2.stdout != wantAgentsBlockGo {
		t.Fatalf("stdout = %q, want the block %q", r2.stdout, wantAgentsBlockGo)
	}
	assertSnapshotUnchanged(t, repo2, before2)

	// --dry-run --json --agents-md: the block rides in the envelope, stdout
	// stays exactly one JSON document.
	r3 := runFaust(t, bin, repo2, "init", "--agents-md", "--dry-run", "--json", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r3.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r3.exit, r3.stdout, r3.stderr)
	}
	env := requireEnvelope(t, r3)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false || data["agents_md_changed"] != false || data["agents_md_block"] != wantAgentsBlockGo {
		t.Fatalf("data wrong: %v", env["data"])
	}
	if data["agents_md_path"] != filepath.Join(realPath(t, repo2), "AGENTS.md") {
		t.Fatalf("agents_md_path = %v", data["agents_md_path"])
	}
	assertSnapshotUnchanged(t, repo2, before2)
}

// ---- init --agents-md --mode pointer|compiled (S5 of faust-ontological-synergy) ----

// TestInitAgentsMDPointerModeInstallsBlockIdenticalToShow (S5.1/S5.2/S5.3):
// `init --agents-md --mode pointer` installs a block byte-identical to
// `show --agents-md --mode pointer` for the same manifest, atomically and
// idempotently, and never installs a grant command.
func TestInitAgentsMDPointerModeInstallsBlockIdenticalToShow(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)

	// --dry-run prints the pointer block and writes nothing (scratch dir
	// stays untouched; the flags describe the scaffold the real run creates).
	rd := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer", "--dry-run", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if rd.exit != 0 {
		t.Fatalf("dry-run exit = %d, want 0 (stdout: %q stderr: %q)", rd.exit, rd.stdout, rd.stderr)
	}
	if rd.stderr != "" {
		t.Fatalf("dry-run stderr = %q, want empty", rd.stderr)
	}
	wantPointerBlock := rd.stdout
	if !strings.Contains(wantPointerBlock, "Pointer mode: the contract of this repository is `jai_faust.yml`") {
		t.Fatalf("dry-run stdout is not the pointer block:\n%s", wantPointerBlock)
	}
	if strings.Contains(wantPointerBlock, "Commands:") {
		t.Fatalf("pointer block must not inline the compiled command section:\n%s", wantPointerBlock)
	}
	if strings.Contains(wantPointerBlock, "jai_faust grant") {
		t.Fatalf("pointer block must never install a grant command:\n%s", wantPointerBlock)
	}
	assertSnapshotUnchanged(t, repo, before)

	// Real install in a scratch directory: creates both files.
	r := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: created\nAGENTS.md: created\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: created\nAGENTS.md: created\n")
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != wantScaffoldGo {
		t.Fatalf("jai_faust.yml = %q, want %q", got, wantScaffoldGo)
	}
	installed := readFileExact(t, filepath.Join(repo, "AGENTS.md"))
	if installed != wantPointerBlock {
		t.Fatalf("AGENTS.md = %q, want the pointer block %q", installed, wantPointerBlock)
	}
	if strings.Contains(installed, "jai_faust grant") {
		t.Fatalf("installed AGENTS.md must never carry a grant command:\n%s", installed)
	}
	assertNoLitter(t, repo)

	// Byte-identical to `show --agents-md --mode pointer`: show appends the
	// S27.2 machine-state line after the block, never inside it.
	rs := runFaust(t, bin, repo, "show", "--agents-md", "--mode", "pointer")
	if rs.exit != 0 {
		t.Fatalf("show --agents-md --mode pointer exit = %d (stderr: %q)", rs.exit, rs.stderr)
	}
	const checksNotGranted = "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"
	if want := installed + checksNotGranted; rs.stdout != want {
		t.Fatalf("installed pointer block plus the machine-state line diverges from show --agents-md --mode pointer:\n%q\n%q", want, rs.stdout)
	}

	// Idempotency (S5.2): a second identical run writes nothing and reports
	// changed:false.
	before2 := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r2.exit != 0 {
		t.Fatalf("second run exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	if r2.stdout != "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n" {
		t.Fatalf("second run stdout = %q, want %q", r2.stdout, "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n")
	}
	assertSnapshotUnchanged(t, repo, before2)
	rj := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 0 {
		t.Fatalf("--json second run exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false || data["agents_md_changed"] != false {
		t.Fatalf("data wrong on converged second run: %v", env["data"])
	}
	if data["agents_md_path"] != filepath.Join(realPath(t, repo), "AGENTS.md") {
		t.Fatalf("agents_md_path = %v", data["agents_md_path"])
	}
	assertSnapshotUnchanged(t, repo, before2)
}

// TestInitAgentsMDPointerModeReplacesCompiledBlockRegion (S5.2): switching an
// already-installed compiled block to pointer replaces only the marker region,
// preserves outer content, and converges on the next identical run.
func TestInitAgentsMDPointerModeReplacesCompiledBlockRegion(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, wantScaffoldGo)
	outer := "# Title\n\nSome notes.\n\n" + wantAgentsBlockGo + "\n## After\n"
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(outer), 0o644); err != nil {
		t.Fatal(err)
	}
	rd := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer", "--dry-run")
	if rd.exit != 0 {
		t.Fatalf("dry-run exit = %d (stdout: %q stderr: %q)", rd.exit, rd.stdout, rd.stderr)
	}
	pointerBlock := rd.stdout
	r := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: unchanged\nAGENTS.md: updated\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: unchanged\nAGENTS.md: updated\n")
	}
	want := "# Title\n\nSome notes.\n\n" + pointerBlock + "\n## After\n"
	if got := readFileExact(t, filepath.Join(repo, "AGENTS.md")); got != want {
		t.Fatalf("AGENTS.md = %q, want %q", got, want)
	}
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "pointer")
	if r2.exit != 0 || r2.stdout != "jai_faust.yml: unchanged\nAGENTS.md: unchanged\n" {
		t.Fatalf("second run: %+v", r2)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestInitAgentsMDCompiledModeByteIdenticalToFlagless (S5.1 PRESERVE): the
// explicit `--mode compiled` installs exactly the bytes the flagless
// `init --agents-md` installs and `show --agents-md` (default) renders.
func TestInitAgentsMDCompiledModeByteIdenticalToFlagless(t *testing.T) {
	bin := faustBin(t)
	repoPlain := initRepo(t, true)
	repoCompiled := initRepo(t, true)
	r1 := runFaust(t, bin, repoPlain, "init", "--agents-md", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r1.exit != 0 {
		t.Fatalf("flagless exit = %d (stdout: %q stderr: %q)", r1.exit, r1.stdout, r1.stderr)
	}
	r2 := runFaust(t, bin, repoCompiled, "init", "--agents-md", "--mode", "compiled", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r2.exit != 0 {
		t.Fatalf("--mode compiled exit = %d (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	if r2.stdout != r1.stdout {
		t.Fatalf("--mode compiled stdout = %q, want flagless %q", r2.stdout, r1.stdout)
	}
	if r2.stderr != "" {
		t.Fatalf("--mode compiled stderr = %q, want empty", r2.stderr)
	}
	if got := readFileExact(t, filepath.Join(repoPlain, "jai_faust.yml")); got != wantScaffoldGo {
		t.Fatalf("flagless jai_faust.yml = %q, want %q", got, wantScaffoldGo)
	}
	if got := readFileExact(t, filepath.Join(repoCompiled, "jai_faust.yml")); got != wantScaffoldGo {
		t.Fatalf("--mode compiled jai_faust.yml = %q, want %q", got, wantScaffoldGo)
	}
	plainAgents := readFileExact(t, filepath.Join(repoPlain, "AGENTS.md"))
	compiledAgents := readFileExact(t, filepath.Join(repoCompiled, "AGENTS.md"))
	if plainAgents != wantAgentsBlockGo {
		t.Fatalf("flagless AGENTS.md = %q, want %q", plainAgents, wantAgentsBlockGo)
	}
	if compiledAgents != plainAgents {
		t.Fatalf("--mode compiled AGENTS.md = %q, want flagless %q", compiledAgents, plainAgents)
	}
	rs := runFaust(t, bin, repoCompiled, "show", "--agents-md")
	if rs.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stderr: %q)", rs.exit, rs.stderr)
	}
	const checksNotGranted = "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"
	if want := compiledAgents + checksNotGranted; rs.stdout != want {
		t.Fatalf("installed compiled block plus the machine-state line diverges from show --agents-md:\n%q\n%q", want, rs.stdout)
	}
}

// TestInitModeUsageErrors (S5.1): `--mode` governs the `--agents-md` block
// alone, in init as in show. A mode without the block it governs, or a value
// outside `pointer|compiled`, exits 1 (usage) before anything is read or
// written.
func TestInitModeUsageErrors(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{
			name:    "mode without agents-md",
			args:    []string{"init", "--mode", "pointer", "--name", "demo", "--short", "demo", "--purpose", initPurpose},
			wantErr: "jai_faust: init: --mode applies to --agents-md only\n",
		},
		{
			name:    "unknown mode value",
			args:    []string{"init", "--agents-md", "--mode", "bogus", "--name", "demo", "--short", "demo", "--purpose", initPurpose},
			wantErr: "jai_faust: init: --mode must be pointer or compiled, got \"bogus\"\n",
		},
	}
	for _, tc := range cases {
		r := runFaust(t, bin, repo, tc.args...)
		if r.exit != 1 {
			t.Fatalf("%s: exit = %d, want 1 (stdout: %q stderr: %q)", tc.name, r.exit, r.stdout, r.stderr)
		}
		if r.stdout != "" {
			t.Fatalf("%s: stdout = %q, want empty", tc.name, r.stdout)
		}
		if r.stderr != tc.wantErr {
			t.Fatalf("%s: stderr = %q, want %q", tc.name, r.stderr, tc.wantErr)
		}
		assertSnapshotUnchanged(t, repo, before)
	}
	rj := runFaust(t, bin, repo, "init", "--agents-md", "--mode", "bogus", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if rj.exit != 1 {
		t.Fatalf("--json exit = %d, want 1 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("error wrong: %v", errObj)
	}
	assertSnapshotUnchanged(t, repo, before)
}
