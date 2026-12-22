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
purpose: A demo repository used by jai_faust guard tests.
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

// ---- no boundaries in manifest (tier command still denies, benign clean) ---
//
// T3 (S5-S6): the always-blocked tier is hardcoded in jai_faust's code, so a
// manifest with NO boundaries no longer allows a tier command. This test used
// to pin the pre-tier behavior (no boundaries -> exit 0 for `git push
// --force`); the tier intentionally changes that. The benign command and the
// non-tier path keep their old clean verdicts.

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

	// A tier command denies even with no boundaries: the manifest cannot lift
	// the tier. Exit 5, one violation carrying rule `always_blocked`.
	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", "git push --force origin main")
	if r.exit != 5 {
		t.Fatalf("guard no-boundaries tier command exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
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
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("expected 1 tier violation, got %d: %v", len(violations), violations)
	}
	v, _ := violations[0].(map[string]any)
	if v["rule"] != "always_blocked" || v["code"] != "always_blocked" {
		t.Fatalf("tier violation shape wrong: %v", v)
	}
	if v["boundary"] != nil && v["boundary"] != "" {
		t.Fatalf("tier violation must not carry a manifest boundary: %v", v)
	}

	// A benign command with no boundaries is still clean (exit 0): the tier
	// does not catch it and there is no manifest boundary either.
	r = runGuardStdin(t, bin, repo, env, "guard", "--stdin", "go build ./...")
	if r.exit != 0 {
		t.Fatalf("guard no boundaries benign exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}

	// A path that is not a tier target with no boundaries is still clean.
	r = runGuardStdin(t, bin, repo, env, "guard", "--paths", "secrets/key.pem")
	if r.exit != 0 {
		t.Fatalf("guard no boundaries paths exit = %d, want 0", r.exit)
	}
}

// ---- T3 (S5-S6): the always-blocked tier fires on every verdict path ------

// tierRuleInOutput asserts the stdout JSON carries a violation with rule
// `always_blocked` — pre-tool carries it in data.violations, the advisory
// --stdin/--paths modes (and the pre-commit/pre-push shorthands) in
// error.violations.
func tierRuleInOutput(t *testing.T, stdout string) {
	t.Helper()
	if !json.Valid([]byte(stdout)) {
		t.Fatalf("stdout not JSON: %q", stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	var violations []any
	if data, ok := doc["data"].(map[string]any); ok {
		violations, _ = data["violations"].([]any)
	}
	if len(violations) == 0 {
		if errObj, ok := doc["error"].(map[string]any); ok {
			violations, _ = errObj["violations"].([]any)
		}
	}
	if len(violations) == 0 {
		t.Fatalf("expected a violation carrying rule always_blocked: %q", stdout)
	}
	v, _ := violations[0].(map[string]any)
	if v["rule"] != "always_blocked" {
		t.Fatalf("violation rule = %v, want always_blocked: %v", v["rule"], v)
	}
}

func TestGuardTierAllStages(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// Every guard verdict path denies a tier command with rule
	// `always_blocked`: pre-tool and --stdin/pre-push judge command lines,
	// pre-commit and --paths judge path lists.
	cases := []struct {
		name  string
		argv  []string
		stdin string
	}{
		{"pre-tool", []string{"guard", "--stage", "pre-tool", "--json"}, "git push --force origin main"},
		{"stdin", []string{"guard", "--stdin", "--json"}, "git reset --hard"},
		{"pre-push", []string{"guard", "--stage", "pre-push", "--json"}, "git clean -fdx"},
		{"pre-commit", []string{"guard", "--stage", "pre-commit", "--json"}, ".git/config"},
		{"paths", []string{"guard", "--paths", "--json"}, "~/.config/jai_faust/grants.yml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runGuard(t, bin, repo, env, tc.argv, tc.stdin)
			if r.exit != 5 {
				t.Fatalf("%s tier exit = %d, want 5 (stdout: %q)", tc.name, r.exit, r.stdout)
			}
			tierRuleInOutput(t, r.stdout)
		})
	}
}

func TestGuardTierBenignStagesAllow(t *testing.T) {
	bin := faustBin(t)
	// A silent manifest: the manifest side allows everything, so exit 0 here
	// proves the tier did NOT catch the benign command (it fell through to
	// the boundaries as before).
	manifest := `version: 1
name: demo
short: demo
purpose: Silent manifest for benign tier checks.
path: "."
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	cases := []struct {
		name  string
		argv  []string
		stdin string
	}{
		{"pre-tool", []string{"guard", "--stage", "pre-tool"}, "git status"},
		{"stdin", []string{"guard", "--stdin"}, "go test ./..."},
		{"pre-push", []string{"guard", "--stage", "pre-push"}, "git push origin main"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runGuard(t, bin, repo, env, tc.argv, tc.stdin)
			if r.exit != 0 {
				t.Fatalf("%s benign exit = %d, want 0 (stdout: %q)", tc.name, r.exit, r.stdout)
			}
		})
	}
}

func TestGuardTierManifestFieldCannotLift(t *testing.T) {
	bin := faustBin(t)
	env := runtimeEnv(t)

	// A hypothetical `allow: always_blocked` field under boundaries is not a
	// manifest field: strict decode rejects it (exit 2), so it can never take
	// effect and can never change the verdict for a tier command.
	allowManifest := `version: 1
name: demo
short: demo
purpose: Hypothetical allow field must not lift the tier.
path: "."
boundaries:
  allow: always_blocked
`
	repo := fixtureRepo(t, allowManifest)
	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "git push --force origin main")
	if r.exit != 2 {
		t.Fatalf("manifest with allow field exit = %d, want 2 (strict decode rejects unknown boundary fields; stdout: %q)", r.exit, r.stdout)
	}

	// A valid manifest that is silent (no boundaries) still denies the tier
	// command: the tier is code-hardcoded and no manifest content lifts it.
	silent := `version: 1
name: demo
short: demo
purpose: Silent manifest.
path: "."
`
	repo2 := fixtureRepo(t, silent)
	r = runGuardStdin(t, bin, repo2, env, "guard", "--stdin", "--json", "git push --force origin main")
	if r.exit != 5 {
		t.Fatalf("silent manifest tier command exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	tierRuleInOutput(t, r.stdout)
}

// ---- T?: the always-blocked tier closes the push tier gap ----------------
//
// The external review found two push shapes the tier let through: a `+`-prefixed
// refspec (a forced update, same effect as --force) and push-based branch
// deletion (`--delete` anywhere after `git push`, or an empty-source refspec
// `:branch`). Both are now tier entries — git-push-force-refspec and
// git-push-branch-delete — while --force-with-lease and plain refspec pushes
// stay allowed. These tests pin the gap shut through the public --stdin path.

func TestGuardTierPushRefspecAndDelete(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	denyCases := []struct{ line, pattern string }{
		{"git push origin +main", "git-push-force-refspec"},
		{"git push origin +refs/heads/main:refs/heads/main", "git-push-force-refspec"},
		{"git push -u origin +hotfix", "git-push-force-refspec"},
		{"git push --delete origin feature-x", "git-push-branch-delete"},
		{"git push origin --delete feature-x", "git-push-branch-delete"},
		{"git push origin :feature-x", "git-push-branch-delete"},
	}
	// The wrapper shape (`sh -c "git push origin +main"`) is pinned by the
	// corpus at the pre-tool stage, where carrier unwrapping lives; the
	// advisory --stdin path judges the raw line and never unwrapped carriers
	// (pre-existing behavior, unchanged by this tier entry).
	for _, tc := range denyCases {
		r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", tc.line)
		if r.exit != 5 {
			t.Fatalf("guard %q exit = %d, want 5 (stdout: %q)", tc.line, r.exit, r.stdout)
		}
		if !json.Valid([]byte(r.stdout)) {
			t.Fatalf("guard stdout not JSON: %q", r.stdout)
		}
		var envDoc map[string]any
		json.Unmarshal([]byte(r.stdout), &envDoc)
		errObj, _ := envDoc["error"].(map[string]any)
		violations, _ := errObj["violations"].([]any)
		found := false
		for _, raw := range violations {
			v, _ := raw.(map[string]any)
			if v["rule"] == "always_blocked" && v["pattern"] == tc.pattern {
				found = true
			}
		}
		if !found {
			t.Fatalf("guard %q: expected an always_blocked violation with pattern %q, got %v", tc.line, tc.pattern, violations)
		}
	}

	// Benign pins: the lease-guarded push and plain refspec/tag pushes stay
	// allowed — the tier must not over-catch them.
	allowCases := []string{
		"git push --force-with-lease origin main",
		"git push origin main:refs/heads/feature",
		"git push origin HEAD:refs/heads/x",
		"git push origin v1.2.3",
	}
	for _, line := range allowCases {
		r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", line)
		if r.exit != 0 {
			t.Fatalf("guard %q exit = %d, want 0 (stdout: %q)", line, r.exit, r.stdout)
		}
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

// runGuard runs jai_faust guard with stdin fed to the process.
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

// ---- S4 (agent contract ergonomics): remediation text in guard --json ----
//
// The pre-tool verdict carries an additive data.next: []string derived from
// the violations' reason text (the manifest's why rides inside it). No
// verdict logic change, no process spawn, no state change, no prompt: the
// advisory deny path keeps data: null and its remediation stays in the
// existing reason text.

// guardWhyManifest declares a deny_commands entry with a why. The pattern is
// deliberately outside the always-blocked tier (which fires before the
// boundaries), so the violation carries the manifest boundary reason.
const guardWhyManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust guard tests.
path: "."
boundaries:
  deny_commands:
    - pattern: "make deploy"
      why: deploys are owned by the release pipeline
`

// TestGuardPreToolDenyNextCarriesReasons: the pre-tool deny verdict carries
// data.next as an array of strings, each derived from a violation's reason
// text — the declared why rides inside it. Exit 5, decision deny and the
// violations are unchanged; stderr stays empty.
func TestGuardPreToolDenyNextCarriesReasons(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardWhyManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-tool", "--json"}, "make deploy production")
	if r.exit != 5 {
		t.Fatalf("guard pre-tool deny exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	envDoc := oneEnvelope(t, r)
	data, _ := envDoc["data"].(map[string]any)
	if data["decision"] != "deny" {
		t.Fatalf("data.decision = %v, want deny", data["decision"])
	}
	next, ok := data["next"].([]any)
	if !ok || len(next) != 1 {
		t.Fatalf("data.next = %v, want one entry derived from the violation reason", data["next"])
	}
	entry, isStr := next[0].(string)
	if !isStr {
		t.Fatalf("data.next[0] = %v, want a string", next[0])
	}
	if !strings.Contains(entry, "deploys are owned by the release pipeline") {
		t.Fatalf("data.next[0] = %q, want it to carry the declared why", entry)
	}
}

// TestGuardPreToolAllowHasNoNextKey: an allow verdict produces no finding,
// so the additive data.next key stays out — an allow's bytes do not move.
func TestGuardPreToolAllowHasNoNextKey(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardWhyManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-tool", "--json"}, "go build ./...")
	if r.exit != 0 {
		t.Fatalf("guard pre-tool allow exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	envDoc := oneEnvelope(t, r)
	data, _ := envDoc["data"].(map[string]any)
	if data["decision"] != "allow" {
		t.Fatalf("data.decision = %v, want allow", data["decision"])
	}
	if _, present := data["next"]; present {
		t.Fatalf("data.next present on an allow verdict: %v", data["next"])
	}
}

// TestGuardAdvisoryDenyDataStaysNull: the advisory deny path keeps data: null
// (SPEC §4.3 fixes that shape); remediation stays in the existing reason
// text on the violation rows. The additive data.next never moves this shape.
func TestGuardAdvisoryDenyDataStaysNull(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// kubectl apply is a deny_commands entry of guardManifest that the
	// always-blocked tier does not name, so the violation carries the
	// manifest boundary reason rather than the tier reason.
	r := runGuardStdin(t, bin, repo, env, "guard", "--stdin", "--json", "kubectl apply -f deploy.yaml")
	if r.exit != 5 {
		t.Fatalf("guard advisory deny exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	envDoc := oneEnvelope(t, r)
	if envDoc["data"] != nil {
		t.Fatalf("advisory deny data must stay null: %v", envDoc["data"])
	}
	errObj, _ := envDoc["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	if len(violations) == 0 {
		t.Fatalf("advisory deny carries no violations: %v", envDoc["error"])
	}
	first, _ := violations[0].(map[string]any)
	reason, _ := first["reason"].(string)
	if !strings.Contains(reason, "denied by boundaries.deny_commands") {
		t.Fatalf("violation reason = %q, want the existing reason text", reason)
	}
}
