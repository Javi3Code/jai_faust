package main

// Guard command tests (T35/S10, SPEC v2 acceptance criterion 5).
// Hermetic: every test gets its own HOME, config dir and state dir.
// Guard is advisory: it inspects boundaries, never blocks or modifies (L9,
// invariant 9). Exit codes: 0 (clean), 5 (violations, advisory).

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

const guardManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by faust guard tests.
path: "."
boundaries:
  deny_paths:
    - "secrets/**"
    - ".env*"
    - "deploy/prod/**"
  deny_commands:
    - "git push --force"
    - "kubectl apply"
`

// ---- deny_commands: clean (exit 0) ----------------------------------------

func TestGuardCleanExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// Feed a clean command line via stdin.
	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build ./...")
	if r.exit != 0 {
		t.Fatalf("guard clean command exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- deny_commands: violation (exit 5) ------------------------------------

func TestGuardDenyCommandExit5(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", "git push --force origin main")
	if r.exit != 5 {
		t.Fatalf("guard deny_command exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("guard stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "guard_violations" {
		t.Fatalf("error code wrong: %v", envDoc["error"])
	}
	meta, _ := envDoc["meta"].(map[string]any)
	if meta["exit_code"] != float64(5) {
		t.Fatalf("meta.exit_code = %v, want 5", meta["exit_code"])
	}
}

func TestGuardDenyCommandKubectlExit5(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "kubectl apply -f deploy.yaml")
	if r.exit != 5 {
		t.Fatalf("guard kubectl apply exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- deny_commands: token-prefix matching (SPEC §3.2) ----------------------

func TestGuardTokenPrefixNormalization(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// Multiple spaces should still match (whitespace normalization).
	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git  push  --force  origin main")
	if r.exit != 5 {
		t.Fatalf("guard normalized spaces exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}

	// Exact match.
	r = runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force")
	if r.exit != 5 {
		t.Fatalf("guard exact match exit = %d, want 5", r.exit)
	}

	// Prefix that is longer than the deny entry still matches.
	r = runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force --no-verify")
	if r.exit != 5 {
		t.Fatalf("guard extended match exit = %d, want 5", r.exit)
	}

	// Reordered flags should NOT match (honest limit, SPEC §3.2).
	r = runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git --no-pager push --force")
	if r.exit != 0 {
		t.Fatalf("guard reordered flags exit = %d, want 0 (honest limit: not a shell parser)", r.exit)
	}
}

// ---- deny_paths: violation (exit 5) ----------------------------------------

func TestGuardDenyPathExit5(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// secrets/foo.txt matches "secrets/**".
	r := runGuardStdin(t, bin, repo, env, "guard", "--paths", "--json", "secrets/foo.txt")
	if r.exit != 5 {
		t.Fatalf("guard deny_path exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("guard stdout not JSON: %q", r.stdout)
	}
}

func TestGuardDenyPathEnvFile(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// .env.local matches ".env*".
	r := runGuardStdin(t, bin, repo, env, "guard", "--paths", ".env.local")
	if r.exit != 5 {
		t.Fatalf("guard .env.local exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
}

func TestGuardDenyPathClean(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// src/main.go does not match any deny_path.
	r := runGuardStdin(t, bin, repo, env, "guard", "--paths", "src/main.go")
	if r.exit != 0 {
		t.Fatalf("guard clean path exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- multiple violations: every violation is reported, not just the first --

func TestGuardMultipleViolations(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// Multiple denied paths in one invocation.
	r := runGuardStdin(t, bin, repo, env, "guard", "--paths", "--json", "secrets/a.txt", "deploy/prod/config.yaml", ".env.local")
	if r.exit != 5 {
		t.Fatalf("guard multi-path exit = %d, want 5", r.exit)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("guard stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	if len(violations) < 3 {
		t.Fatalf("expected >=3 violations, got %d: %v", len(violations), violations)
	}
}

// ---- --stage pre-commit (auto-selects --paths) ----------------------------

func TestGuardStagePreCommit(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-commit"}, "secrets/key.pem")
	if r.exit != 5 {
		t.Fatalf("guard pre-commit exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- --stage pre-push (auto-selects --stdin) ------------------------------

func TestGuardStagePrePush(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-push"}, "git push --force origin main")
	if r.exit != 5 {
		t.Fatalf("guard pre-push exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
}

func TestGuardStagePrePushClean(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-push"}, "git push origin main")
	if r.exit != 0 {
		t.Fatalf("guard pre-push clean exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- --json envelope on success and failure -------------------------------

func TestGuardJSONEnvelopeSuccess(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", "go build ./...")
	if r.exit != 0 {
		t.Fatalf("guard --json clean exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("guard --json stdout not valid JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if envDoc["schema"] != "faust/v1" || envDoc["command"] != "guard" || envDoc["ok"] != true {
		t.Fatalf("envelope wrong: %v", envDoc)
	}
	data, _ := envDoc["data"].(map[string]any)
	if data == nil {
		t.Fatal("data must not be nil on success")
	}
	violations, _ := data["violations"].([]any)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations, got %v", violations)
	}
}

func TestGuardJSONEnvelopeViolation(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", "kubectl apply -f deploy.yaml")
	if r.exit != 5 {
		t.Fatalf("guard --json violation exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("guard --json violation stdout not valid JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if envDoc["schema"] != "faust/v1" || envDoc["command"] != "guard" || envDoc["ok"] != false {
		t.Fatalf("envelope wrong: %v", envDoc)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "guard_violations" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	if envDoc["data"] != nil {
		t.Fatalf("data must be null on failure: %v", envDoc["data"])
	}
}

func TestGuardJSONPipesToPython(t *testing.T) {
	bin := faustBin(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// Success path.
	cmd1 := exec.Command(bin, "guard", "--stdin", "--json")
	cmd1.Dir = repo
	cmd1.Env = env
	cmd1.Stdin = strings.NewReader("go build ./...")
	out1, err := cmd1.Output()
	if err != nil {
		t.Fatalf("guard --json exit: %v", err)
	}
	py1 := exec.Command("python3", "-m", "json.tool")
	py1.Stdin = strings.NewReader(string(out1))
	var pyOut strings.Builder
	py1.Stdout = &pyOut
	if err := py1.Run(); err != nil {
		t.Fatalf("python3 json.tool failed: %v", err)
	}
	if !strings.Contains(pyOut.String(), `"schema": "faust/v1"`) {
		t.Fatalf("python output unexpected: %q", pyOut.String())
	}

	// Violation path.
	cmd2 := exec.Command(bin, "guard", "--stdin", "--json")
	cmd2.Dir = repo
	cmd2.Env = env
	cmd2.Stdin = strings.NewReader("git push --force origin main")
	out2, _ := cmd2.Output() // exit 5, but we still check JSON validity
	if !json.Valid(out2) {
		t.Fatalf("guard violation stdout not JSON: %q", string(out2))
	}
}

// ---- idempotency: same input, same verdict --------------------------------

func TestGuardIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r1 := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force origin main")
	r2 := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force origin main")
	if r1.exit != r2.exit || r1.stdout != r2.stdout || r1.stderr != r2.stderr {
		t.Fatalf("guard not idempotent:\n%+v\n%+v", r1, r2)
	}

	r3 := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build ./...")
	r4 := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build ./...")
	if r3.exit != r4.exit || r3.stdout != r4.stdout || r3.stderr != r4.stderr {
		t.Fatalf("guard clean not idempotent:\n%+v\n%+v", r3, r4)
	}
}

// ---- usage errors (exit 1) ------------------------------------------------

func TestGuardNoFlagExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard")
	if r.exit != 1 {
		t.Fatalf("guard no flag exit = %d, want 1 (usage)", r.exit)
	}
}

func TestGuardStdinAndPathsMutuallyExclusive(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--paths", "test.txt")
	if r.exit != 1 {
		t.Fatalf("guard --stdin --paths exit = %d, want 1 (mutually exclusive)", r.exit)
	}
}

func TestGuardUnknownStageExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stage", "pre-merge", "test")
	if r.exit != 1 {
		t.Fatalf("guard unknown stage exit = %d, want 1 (usage)", r.exit)
	}
}

// ---- manifest gate (exit 2/3) ---------------------------------------------

func TestGuardMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build")
	if r.exit != 3 {
		t.Fatalf("guard missing manifest exit = %d, want 3", r.exit)
	}
}

func TestGuardInvalidManifestExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, strings.Replace(guardManifest,
		"boundaries:",
		"bogus_field:\n  x: 1\nboundaries:", 1))
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build")
	if r.exit != 2 {
		t.Fatalf("guard invalid manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- guard spawns nothing, writes nothing (invariant 9) -------------------

func TestGuardSpawnsNothingWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	before := snapshot(t, repo)
	runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force origin main")
	runGuardStdin(t, bin, repo, env, "guard", "--paths", "secrets/key.pem")
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("guard wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("guard changed %q", k)
		}
	}
}

// ---- no boundaries in manifest (clean, exit 0) ----------------------------

func TestGuardNoBoundariesClean(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: No boundaries.
path: "."
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force origin main")
	if r.exit != 0 {
		t.Fatalf("guard no boundaries exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}

	r = runGuardStdin(t, bin, repo, env, "guard", "--paths", "secrets/key.pem")
	if r.exit != 0 {
		t.Fatalf("guard no boundaries paths exit = %d, want 0", r.exit)
	}
}

// ---- help documents guard flags -------------------------------------------

func TestGuardHelpFooter(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	env := runtimeEnv(t)
	h := runIn(t, bin, dir, env, "--help")
	if h.exit != 0 {
		t.Fatalf("--help exit = %d", h.exit)
	}
	for _, want := range []string{"guard", "--stdin", "--paths", "--stage", "pre-commit", "pre-push"} {
		if !strings.Contains(h.stdout, want) {
			t.Fatalf("help must document %q: %q", want, h.stdout)
		}
	}
}

// ---- guard --stdin and --paths accept --json failure envelope -------------

func TestGuardJSONPipesToPythonFailure(t *testing.T) {
	bin := faustBin(t)
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	cmd := exec.Command(bin, "guard", "--stdin", "--json")
	cmd.Dir = repo
	cmd.Env = env
	cmd.Stdin = strings.NewReader("kubectl apply -f deploy.yaml")
	out, _ := cmd.Output() // exit 5
	if !json.Valid(out) {
		t.Fatalf("guard violation stdout not JSON: %q", string(out))
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = strings.NewReader(string(out))
	var pyOut strings.Builder
	py.Stdout = &pyOut
	if err := py.Run(); err != nil {
		t.Fatalf("python3 json.tool failed on violation: %v", err)
	}
	if !strings.Contains(pyOut.String(), `"schema": "faust/v1"`) {
		t.Fatalf("python output unexpected: %q", pyOut.String())
	}
}

// ---- helpers ---------------------------------------------------------------

// runGuard runs faust guard with stdin fed to the process.
// firstArg is the full argv (starting with "guard"), and stdin is
// the content piped to the process (joined by newlines).
func runGuard(t *testing.T, bin, dir string, env []string, argv []string, stdin string) runResult {
	t.Helper()
	cmd := exec.Command(bin, argv...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", argv, err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// runGuardStdin is a convenience wrapper that builds argv from args.
// The first arg is "guard", subsequent args starting with "-" are flags,
// and remaining non-flag args are joined as stdin content.
func runGuardStdin(t *testing.T, bin, dir string, env []string, args ...string) runResult {
	t.Helper()
	cmdArgs := []string{args[0]}
	var stdinLines []string
	for _, a := range args[1:] {
		if strings.HasPrefix(a, "-") {
			cmdArgs = append(cmdArgs, a)
		} else {
			stdinLines = append(stdinLines, a)
		}
	}
	return runGuard(t, bin, dir, env, cmdArgs, strings.Join(stdinLines, "\n"))
}