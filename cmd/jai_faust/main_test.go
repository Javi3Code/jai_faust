package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

var (
	binOnce sync.Once
	binPath string
	binErr  error
)

func faustBin(t *testing.T) string {
	t.Helper()
	binOnce.Do(func() {
		dir, err := os.MkdirTemp("", "jai_faust-bin-")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "jai_faust")
		out, err := exec.Command("go", "build", "-o", binPath, ".").CombinedOutput()
		if err != nil {
			binErr = err
			return
		}
		_ = out
	})
	if binErr != nil {
		t.Fatalf("build jai_faust binary: %v", binErr)
	}
	return binPath
}

// hermeticEnv guarantees the binary never reads or writes the real home dir.
func hermeticEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "FAUST_") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"FAUST_CONFIG_DIR="+cfg,
		"FAUST_STATE_DIR="+filepath.Join(home, ".local", "state", "jai_faust"),
	)
}

func fixtureRepo(t *testing.T, manifestYaml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if manifestYaml != "" {
		if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// realPath resolves /var -> /private/var style symlinks (macOS temp dirs):
// the child process sees the resolved cwd, so exact-path assertions must
// compare against the resolved form.
func realPath(t *testing.T, p string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type runResult struct {
	exit   int
	stdout string
	stderr string
}

func runFaust(t *testing.T, bin string, dir string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = hermeticEnv(t)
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

const e2eManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
stack:
  - go
`

// ---- golden exit 0 -------------------------------------------------------

func TestValidateOKText(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: OK\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
}

func TestValidateOKJSON(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" || env["command"] != "validate" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["short"] != "demo" || data["name"] != "demo" {
		t.Fatalf("data wrong: %v", env["data"])
	}
	if data["path"] != filepath.Join(realPath(t, repo), "jai_faust.yml") {
		t.Fatalf("data.path = %v, want %v", data["path"], filepath.Join(realPath(t, repo), "jai_faust.yml"))
	}
	warnings, okW := env["warnings"].([]any)
	next, okN := env["next"].([]any)
	if !okW || !okN || len(warnings) != 0 || len(next) != 0 {
		t.Fatalf("warnings/next must be empty arrays: %v %v", env["warnings"], env["next"])
	}
}

func TestValidateJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	repo := fixtureRepo(t, e2eManifest)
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

func TestValidateIdempotentAndDryRun(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	first := runFaust(t, bin, repo, "validate")
	second := runFaust(t, bin, repo, "validate")
	if first.exit != second.exit || first.stdout != second.stdout || first.stderr != second.stderr {
		t.Fatalf("validate not idempotent:\n%+v\n%+v", first, second)
	}
	dry := runFaust(t, bin, repo, "validate", "--dry-run")
	if dry.exit != first.exit || dry.stdout != first.stdout {
		t.Fatalf("--dry-run changed validate output:\n%+v\n%+v", first, dry)
	}
}

// ---- golden exit 2 -------------------------------------------------------

func TestValidateInvalidExit2ExactText(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, strings.Replace(e2eManifest, `path: "."`, `path: "nope"`, 1))
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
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
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("rejected input changed the repo tree")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rejected input changed %q", k)
		}
	}
}

func TestValidateInvalidJSONEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, strings.Replace(e2eManifest, `path: "."`, `path: "nope"`, 1))
	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("failure stdout is not one JSON document: %q", r.stdout)
	}
	var env struct {
		Schema   string `json:"schema"`
		Command  string `json:"command"`
		OK       bool   `json:"ok"`
		Data     any    `json:"data"`
		Warnings []any  `json:"warnings"`
		Error    *struct {
			Code       string `json:"code"`
			Message    string `json:"message"`
			Path       string `json:"path"`
			Retryable  bool   `json:"retryable"`
			Violations []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
				Field   string `json:"field"`
			} `json:"violations"`
		} `json:"error"`
		Meta struct {
			ExitCode int `json:"exit_code"`
		} `json:"meta"`
		Next []struct {
			By          string  `json:"by"`
			Command     *string `json:"command"`
			Description string  `json:"description"`
		} `json:"next"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env.Schema != "faust/v1" || env.Command != "validate" || env.OK {
		t.Fatalf("envelope wrong: %+v", env)
	}
	if env.Data != nil {
		t.Fatalf("data must be null on failure: %v", env.Data)
	}
	if env.Error == nil || env.Error.Code != "config_invalid" || env.Error.Retryable {
		t.Fatalf("error wrong: %+v", env.Error)
	}
	if len(env.Error.Violations) != 1 || env.Error.Violations[0].Code != "path_missing" || env.Error.Violations[0].Field != "path" {
		t.Fatalf("violations wrong: %+v", env.Error.Violations)
	}
	if env.Meta.ExitCode != 2 {
		t.Fatalf("meta.exit_code = %d, want 2", env.Meta.ExitCode)
	}
	if len(env.Next) == 0 || env.Next[0].By == "" || env.Next[0].Description == "" {
		t.Fatalf("next must carry remediation hints: %+v", env.Next)
	}
}

func TestValidateUnknownFieldExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest+"bogus: 1\n")
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2", r.exit)
	}
	if !strings.HasPrefix(r.stdout, "jai_faust.yml: INVALID\nunknown_field: ") {
		t.Fatalf("stdout = %q, want unknown_field violation line", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
}

func TestValidateEnvVarNotAllowedExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, strings.Replace(e2eManifest, `path: "."`, `path: "${AWS_SECRET_ACCESS_KEY}/repo"`, 1))
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (invariant 4: no envsubst-style expansion)", r.exit)
	}
	if !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("stdout = %q, want env_var_invalid", r.stdout)
	}
}

func TestValidateStrictEscalatesWarnings(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(e2eManifest, "stack:\n  - go\n", "stack:\n  - go\n  - bogusstack\n", 1)
	repo := fixtureRepo(t, manifest)
	plain := runFaust(t, bin, repo, "validate")
	if plain.exit != 0 || !strings.Contains(plain.stdout, "warning: unknown_stack_token") {
		t.Fatalf("plain validate should warn and exit 0: %+v", plain)
	}
	strict := runFaust(t, bin, repo, "validate", "--strict")
	if strict.exit != 2 || !strings.Contains(strict.stdout, "unknown_stack_token") {
		t.Fatalf("--strict should exit 2: %+v", strict)
	}
}

// ---- golden exit 3 -------------------------------------------------------

func TestValidateNotFoundExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "jai_faust.yml not found at " + filepath.Join(realPath(t, repo), "jai_faust.yml") + "\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("missing-manifest run wrote files")
	}
}

func TestValidateNotFoundJSON(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3", r.exit)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	json.Unmarshal([]byte(r.stdout), &env)
	if env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(3) {
		t.Fatalf("meta wrong: %v", meta)
	}
}

// ---- golden exit 1 (usage) and help/version ------------------------------

func TestUsageErrorExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "validate", "--bogus")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1", r.exit)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", r.stdout)
	}
	if r.stderr != "jai_faust: unknown flag: --bogus\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	rj := runFaust(t, bin, repo, "--json", "validate", "--bogus")
	if rj.exit != 1 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json usage envelope broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage envelope error wrong: %v", errObj)
	}
}

func TestUnknownCommandExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "bogus-command")
	if r.exit != 1 || r.stdout != "" || r.stderr != "jai_faust: unknown command \"bogus-command\"\n" {
		t.Fatalf("unknown command handling wrong: %+v", r)
	}
}

// declaredCommandsManifest is e2eManifest plus a commands section, so a test
// can guess a manifest command name (`jai_faust test`) the way the recorded bench
// failure did (run 09 of runs-land-n12e: bare unknown command "test").
const declaredCommandsManifest = e2eManifest + `commands:
  test: go test ./...
  build: go build ./...
`

// S3.1/S3.3: an unknown command whose name is a key declared in the
// reachable manifest's `commands` exits 1 with the corrective message naming
// the real surface; in JSON mode error.code stays `usage` and the correction
// is additive text inside error.message.
func TestUnknownCommandDeclaredKeyCorrective(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, declaredCommandsManifest)
	want := "jai_faust: unknown command \"test\": jai_faust.yml declares commands.test; jai_faust expands " +
		"contracts (jai_faust show, jai_faust plan, jai_faust check) rather than exposing manifest commands as subcommands\n"
	r := runFaust(t, bin, repo, "test")
	if r.exit != 1 || r.stdout != "" || r.stderr != want {
		t.Fatalf("corrective unknown-command handling wrong: %+v", r)
	}
	rj := runFaust(t, bin, repo, "--json", "test")
	if rj.exit != 1 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json corrective envelope broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage envelope error wrong: %v", errObj)
	}
	jsonMsg := strings.TrimSuffix(strings.TrimPrefix(want, "jai_faust: "), "\n")
	if errObj["message"] != jsonMsg {
		t.Fatalf("error.message = %v, want %q", errObj["message"], jsonMsg)
	}
}

// S3.2: in the same repo an unrelated unknown name keeps the plain message
// byte-identical.
func TestUnknownCommandUnrelatedNameInDeclaredRepo(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, declaredCommandsManifest)
	r := runFaust(t, bin, repo, "bogus-command")
	if r.exit != 1 || r.stdout != "" || r.stderr != "jai_faust: unknown command \"bogus-command\"\n" {
		t.Fatalf("unknown command handling wrong: %+v", r)
	}
}

// S3.2: no valid manifest reachable (none at the cwd) — the message stays the
// current one; no new failure mode, no new exit code.
func TestUnknownCommandNoManifestReachable(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	r := runFaust(t, bin, repo, "test")
	if r.exit != 1 || r.stdout != "" || r.stderr != "jai_faust: unknown command \"test\"\n" {
		t.Fatalf("unknown command handling wrong: %+v", r)
	}
}

func TestHelpAndVersion(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	h := runFaust(t, bin, repo, "--help")
	if h.exit != 0 || !strings.Contains(h.stdout, "validate") || !strings.Contains(h.stdout, "--json") {
		t.Fatalf("--help wrong: %+v", h)
	}
	none := runFaust(t, bin, repo)
	if none.exit != 0 || none.stdout != h.stdout {
		t.Fatalf("bare invocation should print help with exit 0: %+v", none)
	}
	v := runFaust(t, bin, repo, "--version")
	if v.exit != 0 || v.stdout != "jai_faust dev\n" {
		t.Fatalf("--version wrong: %+v", v)
	}
}

// ---- ws alias and positional path ---------------------------------------

func TestWSAliasIsIdentical(t *testing.T) {
	bin := faustBin(t)
	ws := filepath.Join(filepath.Dir(bin), "ws")
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ws, data, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := fixtureRepo(t, e2eManifest)
	a := runFaust(t, bin, repo, "validate", "--json")
	b := runFaust(t, ws, repo, "validate", "--json")
	if a.exit != b.exit || a.stdout != b.stdout || a.stderr != b.stderr {
		t.Fatalf("ws alias diverges from jai_faust:\n%+v\n%+v", a, b)
	}
	if b.exit != 0 || !json.Valid([]byte(b.stdout)) {
		t.Fatalf("ws validate --json broken: %+v", b)
	}
}

func TestValidatePositionalDir(t *testing.T) {
	bin := faustBin(t)
	parent := t.TempDir()
	repo := fixtureRepo(t, e2eManifest)
	rel, err := filepath.Rel(parent, repo)
	if err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, parent, "validate", rel)
	if r.exit != 0 || r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("positional dir handling wrong: %+v", r)
	}
}
