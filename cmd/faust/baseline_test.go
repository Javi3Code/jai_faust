package main

// CLI tests for `faust baseline` and `faust delta` (T62/S14-S22): the
// attribution pair. They exercise the built binary end to end in disposable
// git repositories, with an explicit --state directory and an explicit
// FAUST_GRANTS file, so the real ~/.config/faust and ~/.local/state/faust are
// never read or written.
//
// What they pin, in the spec's language:
//   - S16: the check set comes from verification.checks[] and commands.* as
//     already declared; --only narrows by name or command substring.
//   - S17: identity is (sha, tree_hash, diff_hash, dirty); without git the
//     verdict is incomparable and the exit code is never 0.
//   - S18/S19: newly_failing needs a passing base run; a check not measured in
//     head is not_measured, never newly_failing and never green; the six exit
//     codes keep their meanings.
//   - S20: replay of the same identity executes nothing.
//   - S21/S24: no grant, exit 5, nothing executed, and the message names the
//     runnable `faust grant --all`. The grant covers the resolved declared
//     check set itself (`checks/declared`), so a repository that declares
//     checks and no other capability cannot execute them either, and a change
//     to one byte of one check is drift: exit 5 again until a human re-grants.
//   - S22: --dry-run prints each check and executes nothing; --json is one
//     faust/v1 document; --ref records against a concrete commit.
//   - Requirement 6: text output is one short line per check, never the
//     command's output.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ── helpers ───────────────────────────────────────────────────────────────

func attributionGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeRepoFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// attributionRepo builds a committed git repository holding the manifest.
// counter.txt is git-ignored: the checks append to it to prove whether they
// ran, without moving the measurement identity.
func attributionRepo(t *testing.T, manifestYAML string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	attributionGit(t, dir, "init", "-q")
	writeRepoFile(t, filepath.Join(dir, "faust.yml"), manifestYAML)
	writeRepoFile(t, filepath.Join(dir, "src.txt"), "ok\n")
	writeRepoFile(t, filepath.Join(dir, ".gitignore"), "/counter.txt\n")
	attributionGit(t, dir, "add", "-A")
	attributionGit(t, dir, "-c", "user.name=faust", "-c", "user.email=faust@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", "init")
	return dir
}

// runFaustExtra runs the built binary with hermetic env plus explicit extras
// (an isolated state dir and grants path). Extras never duplicate a key
// hermeticEnv already set: hermeticEnv strips FAUST_* and the extras only add
// FAUST_GRANTS back.
func runFaustExtra(t *testing.T, bin, dir string, extra []string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = append(hermeticEnv(t), extra...)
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

// runBaselineCLI runs the built binary against an isolated state dir and a
// grants file that lives beside it, so a test can grant once and measure
// afterwards: grants are machine-owned and must never touch the real
// ~/.config/faust (FAUST_GRANTS pins the file, --state pins the record).
func runBaselineCLI(t *testing.T, bin, repo, state string, args ...string) runResult {
	t.Helper()
	return runFaustExtra(t, bin, repo, []string{"FAUST_GRANTS=" + filepath.Join(state, "grants.yml")},
		append([]string{"--state", state}, args...)...)
}

// grantAllCLI runs the human step S24 makes the precondition of executing any
// declared check, through the existing command, exactly as the exit-5 message
// names it.
func grantAllCLI(t *testing.T, bin, repo, state string) {
	t.Helper()
	r := runBaselineCLI(t, bin, repo, state, "grant", "--all")
	if r.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

func counterLines(t *testing.T, repo string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "counter.txt"))
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return strings.Count(string(data), "x")
}

func stateFiles(t *testing.T, state string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(state, "baseline", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func oneEnvelope(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not exactly one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" {
		t.Fatalf("schema = %v, want faust/v1", env["schema"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || int(meta["exit_code"].(float64)) != r.exit {
		t.Fatalf("meta.exit_code does not mirror the process exit %d: %v", r.exit, env["meta"])
	}
	return env
}

func envelopeChecks(t *testing.T, env map[string]any) []map[string]any {
	t.Helper()
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	raw, _ := data["checks"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, c := range raw {
		cm, _ := c.(map[string]any)
		if cm == nil {
			t.Fatalf("check entry is not an object: %v", c)
		}
		out = append(out, cm)
	}
	return out
}

const attributionManifest = `version: 1
name: demo
short: demo
purpose: Attribution test repository.
path: "."
commands:
  build: printf x >> counter.txt
  test: grep -q ok src.txt
`

// ── S22: --dry-run executes nothing and needs no grant ────────────────────

func TestBaselineDryRunPrintsChecksAndExecutesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data := env["data"].(map[string]any)
	if data["dry_run"] != true {
		t.Fatalf("data.dry_run = %v, want true", data["dry_run"])
	}
	checks := envelopeChecks(t, env)
	if len(checks) != 2 {
		t.Fatalf("dry-run listed %d checks, want 2: %v", len(checks), checks)
	}
	if checks[0]["name"] != "commands.build" || checks[0]["cmd"] != "printf x >> counter.txt" {
		t.Fatalf("first planned check wrong: %v", checks[0])
	}
	if checks[0]["status"] != "planned" {
		t.Fatalf("dry-run check status = %v, want planned", checks[0]["status"])
	}
	if checks[0]["cwd"] != repo {
		t.Fatalf("planned cwd = %v, want the repo root %v", checks[0]["cwd"], repo)
	}
	if _, ok := checks[0]["env_keys"].([]any); !ok {
		t.Fatalf("planned check must carry env_keys: %v", checks[0])
	}

	// Nothing executed, nothing written.
	if n := counterLines(t, repo); n != 0 {
		t.Fatalf("--dry-run executed the checks (%d appends)", n)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("--dry-run wrote state: %v", files)
	}

	// Text mode: one short line per check naming cmd, cwd and env keys.
	text := runBaselineCLI(t, bin, repo, state, "baseline", "--dry-run")
	if text.exit != 0 {
		t.Fatalf("text dry-run exit = %d (stdout: %q)", text.exit, text.stdout)
	}
	lines := strings.Split(strings.TrimRight(text.stdout, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("dry-run printed %d lines, want one per check: %q", len(lines), text.stdout)
	}
	if !strings.Contains(lines[0], "commands.build") || !strings.Contains(lines[0], "printf x >> counter.txt") ||
		!strings.Contains(lines[0], repo) || !strings.Contains(lines[0], "env: none") {
		t.Fatalf("dry-run line does not name cmd/cwd/env keys: %q", lines[0])
	}
	if n := counterLines(t, repo); n != 0 {
		t.Fatalf("text --dry-run executed the checks (%d appends)", n)
	}
}

// ── S19/S20: measure, record, replay ──────────────────────────────────────

func TestBaselineMeasuresRecordsAndReplays(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	if env["command"] != "baseline" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	data := env["data"].(map[string]any)
	identity, _ := data["identity"].(map[string]any)
	if identity == nil {
		t.Fatalf("data.identity missing: %v", data)
	}
	if identity["dirty"] != false {
		t.Fatalf("clean tree recorded dirty=true: %v", identity)
	}
	if diff, _ := identity["diff_hash"].(string); diff != "" {
		t.Fatalf("clean tree diff_hash = %q, want empty", diff)
	}
	sha, _ := identity["sha"].(string)
	tree, _ := identity["tree_hash"].(string)
	if len(sha) != 40 || len(tree) != 40 {
		t.Fatalf("identity sha/tree_hash are not 40-hex: %v", identity)
	}
	if data["state_path"] == "" || data["replayed"] != false || data["recorded"] != true {
		t.Fatalf("data = %v", data)
	}

	checks := envelopeChecks(t, env)
	if len(checks) != 2 {
		t.Fatalf("measured %d checks, want 2", len(checks))
	}
	for _, c := range checks {
		if c["status"] != "passed" || c["measured"] != true {
			t.Fatalf("check %v is not a measured pass", c)
		}
		if d, _ := c["output_digest"].(string); !strings.HasPrefix(d, "sha256:") {
			t.Fatalf("check %v has no output digest: %v", c["name"], c)
		}
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("checks ran %d times, want 1", n)
	}
	files := stateFiles(t, state)
	if len(files) != 1 {
		t.Fatalf("state files = %v, want one record", files)
	}

	// Same identity (the repository tree did not move: counter.txt is
	// ignored) replays the recorded run and executes nothing (S20).
	repoTree := attributionGit(t, repo, "status", "--porcelain")
	if repoTree != "" {
		t.Fatalf("the test's own check output dirtied the tree: %q", repoTree)
	}
	replay := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if replay.exit != 0 {
		t.Fatalf("replay exit = %d (stdout: %q)", replay.exit, replay.stdout)
	}
	replayEnv := oneEnvelope(t, replay)
	replayData := replayEnv["data"].(map[string]any)
	if replayData["replayed"] != true || replayData["recorded"] != false {
		t.Fatalf("replay data = %v", replayData)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("replay executed the checks (%d appends)", n)
	}
	replayChecks := envelopeChecks(t, replayEnv)
	if len(replayChecks) != 2 || replayChecks[0]["status"] != "passed" {
		t.Fatalf("replayed checks = %v", replayChecks)
	}
}

// ── S19: a failing check is exit 4 ────────────────────────────────────────

func TestBaselineFailingCheckExits4WithoutDumpingOutput(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: Failing check repository.
path: "."
commands:
  build: echo SECRET-CHILD-OUTPUT; exit 3
`)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	if env["ok"] != false {
		t.Fatalf("ok = %v, want false", env["ok"])
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error = %v, want code external_failure", env["error"])
	}
	checks := envelopeChecks(t, env)
	if len(checks) != 1 || checks[0]["status"] != "failed" || checks[0]["measured"] != true {
		t.Fatalf("checks = %v", checks)
	}
	if ec, _ := checks[0]["exit_code"].(float64); int(ec) != 3 {
		t.Fatalf("recorded exit code = %v, want 3", checks[0]["exit_code"])
	}

	text := runBaselineCLI(t, bin, repo, state, "baseline")
	if text.exit != 4 {
		t.Fatalf("text exit = %d, want 4", text.exit)
	}
	if strings.Contains(text.stdout, "SECRET-CHILD-OUTPUT") || strings.Contains(text.stderr, "SECRET-CHILD-OUTPUT") {
		t.Fatalf("the check's output leaked into the report: %q", text.stdout+text.stderr)
	}
	if got := strings.TrimRight(text.stdout, "\n"); !strings.HasPrefix(got, "commands.build: failed (exit 3)") {
		t.Fatalf("text output = %q, want one short line for the check", got)
	}
}

// ── requirement 9: a timeout is not_measured, never a pass ───────────────

func TestBaselineTimeoutIsNotMeasured(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: Slow check repository.
path: "."
commands:
  test:
    cmd: sleep 5
    timeout_s: 1
`)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	checks := envelopeChecks(t, oneEnvelope(t, r))
	if len(checks) != 1 {
		t.Fatalf("checks = %v", checks)
	}
	if checks[0]["status"] != "not_measured" || checks[0]["measured"] != false {
		t.Fatalf("timed-out check = %v, want not_measured and not measured", checks[0])
	}
	if detail, _ := checks[0]["detail"].(string); !strings.Contains(detail, "timeout") {
		t.Fatalf("detail = %q, want the timeout named", detail)
	}
}

// ── S16: --only narrows by key name or command substring ─────────────────

func TestBaselineOnlyNarrowsTheCheckSet(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--only", "grep", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	checks := envelopeChecks(t, oneEnvelope(t, r))
	if len(checks) != 1 || checks[0]["name"] != "commands.test" {
		t.Fatalf("--only grep selected %v", checks)
	}
	if n := counterLines(t, repo); n != 0 {
		t.Fatalf("--only grep ran the build check (%d appends)", n)
	}
}

// ── S22: --ref registers against a concrete commit ──────────────────────

func TestBaselineRefRecordsAgainstTheNamedCommit(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	first := attributionGit(t, repo, "rev-parse", "HEAD")
	writeRepoFile(t, filepath.Join(repo, "second.txt"), "two\n")
	attributionGit(t, repo, "add", "-A")
	attributionGit(t, repo, "-c", "user.name=faust", "-c", "user.email=faust@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", "second")

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--ref", first, "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	data := env["data"].(map[string]any)
	identity := data["identity"].(map[string]any)
	if identity["sha"] != first {
		t.Fatalf("identity sha = %v, want the --ref commit %v", identity["sha"], first)
	}
	if identity["dirty"] != true {
		t.Fatalf("worktree differs from --ref but identity says clean: %v", identity)
	}
}

// ── S17: no git, no identity, never exit 0 ──────────────────────────────

func TestBaselineIncomparableWithoutGit(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	writeRepoFile(t, filepath.Join(dir, "faust.yml"), attributionManifest)
	state := t.TempDir()

	r := runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	if env["ok"] != false {
		t.Fatalf("ok = %v, want false", env["ok"])
	}
	errObj, _ := env["error"].(map[string]any)
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "incomparable") {
		t.Fatalf("message = %q, want the verdict incomparable", msg)
	}
	if n := counterLines(t, dir); n != 0 {
		t.Fatalf("an incomparable identity still executed checks (%d appends)", n)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("an incomparable identity wrote state: %v", files)
	}

	delta := runBaselineCLI(t, bin, dir, state, "delta")
	if delta.exit != 4 {
		t.Fatalf("delta exit = %d, want 4", delta.exit)
	}
	if !strings.Contains(delta.stdout, "incomparable") {
		t.Fatalf("delta text = %q, want the verdict incomparable", delta.stdout)
	}
}

// ── S21: the grant gate ─────────────────────────────────────────────────

const grantGateManifest = `version: 1
name: demo
short: demo
purpose: Grant gate repository.
path: "."
commands:
  build: printf x >> counter.txt
services:
  - name: api
    cmd: "sleep 30"
    readiness:
      port: 45871
`

func TestBaselineGrantGateExits5AndExecutesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, grantGateManifest)
	state := t.TempDir()
	grants := filepath.Join(t.TempDir(), "grants.yml")
	env := []string{"FAUST_GRANTS=" + grants}
	args := []string{"--state", state, "baseline"}
	recall := func(more ...string) []string {
		return append(append([]string{}, args...), more...)
	}

	r := runFaustExtra(t, bin, repo, env, recall()...)
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "faust grant --all") {
		t.Fatalf("exit-5 message must name the runnable grant command: %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "nothing was executed") {
		t.Fatalf("exit-5 message must say nothing ran: %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "services/api") {
		t.Fatalf("exit-5 message must name the ungranted capability: %q", r.stdout)
	}
	// The declared check set is a capability too, and this repo declares one
	// (grantGateManifest has commands.build), so it is named as well.
	if !strings.Contains(r.stdout, "checks/declared") {
		t.Fatalf("exit-5 message must name the declared check set: %q", r.stdout)
	}
	if n := counterLines(t, repo); n != 0 {
		t.Fatalf("the ungranted run executed checks (%d appends)", n)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("the ungranted run wrote state: %v", files)
	}

	// --dry-run needs no grant (S22) and still executes nothing.
	dry := runFaustExtra(t, bin, repo, env, recall("--dry-run")...)
	if dry.exit != 0 {
		t.Fatalf("dry-run exit = %d, want 0 (stdout: %q)", dry.exit, dry.stdout)
	}

	// The named command really is the one that unblocks the run.
	grant := runFaustExtra(t, bin, repo, env, "grant", "--all")
	if grant.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q stderr: %q)", grant.exit, grant.stdout, grant.stderr)
	}
	after := runFaustExtra(t, bin, repo, env, recall()...)
	if after.exit != 0 {
		t.Fatalf("granted baseline exit = %d (stdout: %q)", after.exit, after.stdout)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("granted run executed %d times, want 1", n)
	}
}

// ── S24: the declared check set is a capability of its own ───────────────

func TestBaselineDeclaredChecksNeedTheirOwnGrant(t *testing.T) {
	// The hole S24 closes: attributionManifest declares two commands and no
	// other capability, so the narrow reading of S21 found nothing to grant and
	// executed both. A cloned faust.yml running arbitrary shell with no consent
	// is exactly what the product refuses.
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grants := filepath.Join(t.TempDir(), "grants.yml")
	env := []string{"FAUST_GRANTS=" + grants}

	for _, cmd := range []string{"baseline", "delta"} {
		r := runFaustExtra(t, bin, repo, env, "--state", state, cmd)
		if r.exit != 5 {
			t.Fatalf("%s exit = %d, want 5 (stdout: %q stderr: %q)", cmd, r.exit, r.stdout, r.stderr)
		}
		if !strings.Contains(r.stdout, "nothing was executed") {
			t.Fatalf("%s exit-5 message must say nothing ran: %q", cmd, r.stdout)
		}
		if !strings.Contains(r.stdout, "checks/declared") {
			t.Fatalf("%s exit-5 message must name the check-set capability: %q", cmd, r.stdout)
		}
		if !strings.Contains(r.stdout, "faust grant --all") {
			t.Fatalf("%s exit-5 message must name the runnable grant command: %q", cmd, r.stdout)
		}
		if n := counterLines(t, repo); n != 0 {
			t.Fatalf("%s executed a declared check without a grant (%d appends)", cmd, n)
		}
		if files := stateFiles(t, state); len(files) != 0 {
			t.Fatalf("%s wrote state without a grant: %v", cmd, files)
		}
		if _, err := os.Stat(grants); !os.IsNotExist(err) {
			t.Fatalf("%s wrote a grants file: %v", cmd, err)
		}
	}

	// JSON: one document, capability_not_granted, exit 5, the capability named.
	j := runFaustExtra(t, bin, repo, env, "--state", state, "delta", "--json")
	if j.exit != 5 {
		t.Fatalf("delta --json exit = %d, want 5 (stdout: %q)", j.exit, j.stdout)
	}
	envDoc := oneEnvelope(t, j)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error = %v, want capability_not_granted", envDoc["error"])
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "checks/declared") {
		t.Fatalf("JSON message must name the check-set capability: %q", msg)
	}

	// The command the message names is the one that unblocks the run, once.
	grant := runFaustExtra(t, bin, repo, env, "grant", "--all")
	if grant.exit != 0 {
		t.Fatalf("grant --all exit = %d (stdout: %q stderr: %q)", grant.exit, grant.stdout, grant.stderr)
	}
	after := runFaustExtra(t, bin, repo, env, "--state", state, "delta")
	if after.exit != 3 {
		t.Fatalf("granted delta exit = %d, want 3 (registered the baseline) (stdout: %q)", after.exit, after.stdout)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("granted run appended the build marker %d times, want exactly 1", n)
	}
}

func TestBaselineCheckDriftRequiresANewGrant(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()

	grantAllCLI(t, bin, repo, state)
	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("granted baseline appended the build marker %d times, want 1", n)
	}

	// One byte of one declared check changes: the resolved check set is a
	// different capability, so the grant of the old set no longer matches.
	drifted := strings.Replace(attributionManifest, "grep -q ok src.txt", "grep -q ok  src.txt", 1)
	if drifted == attributionManifest {
		t.Fatal("the fixture no longer contains the check this test edits")
	}
	writeRepoFile(t, filepath.Join(repo, "faust.yml"), drifted)

	for _, cmd := range []string{"baseline", "delta"} {
		r := runBaselineCLI(t, bin, repo, state, cmd)
		if r.exit != 5 {
			t.Fatalf("%s exit = %d, want 5 after one byte of a granted check changed (stdout: %q)", cmd, r.exit, r.stdout)
		}
		if !strings.Contains(r.stdout, "checks/declared") {
			t.Fatalf("%s must name the drifted check-set capability: %q", cmd, r.stdout)
		}
		if n := counterLines(t, repo); n != 1 {
			t.Fatalf("%s executed the drifted check set (%d appends)", cmd, n)
		}
	}

	// Re-granting the new set, and only that, lets the commands run again.
	grantAllCLI(t, bin, repo, state)
	after := runBaselineCLI(t, bin, repo, state, "baseline")
	if after.exit != 0 {
		t.Fatalf("re-granted baseline exit = %d (stdout: %q)", after.exit, after.stdout)
	}
	if n := counterLines(t, repo); n != 2 {
		t.Fatalf("re-granted run appended the build marker %d times, want 2 total", n)
	}
}

func TestBaselineWithoutChecksNeedsNoGrant(t *testing.T) {
	// A repository that declares no checks has nothing to execute, so there is
	// nothing to grant and the short path stays one invocation (S14).
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: No declared checks.
path: "."
`)
	state := t.TempDir()
	grants := filepath.Join(t.TempDir(), "grants.yml")

	r := runFaustExtra(t, bin, repo, []string{"FAUST_GRANTS=" + grants}, "--state", state, "baseline")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "declares no checks") {
		t.Fatalf("text must say nothing is declared: %q", r.stdout)
	}
	if _, err := os.Stat(grants); !os.IsNotExist(err) {
		t.Fatalf("baseline wrote a grants file: %v", err)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("nothing was declared but state was written: %v", files)
	}
}

// ── the capability row in the suite plan (S24, additive) ──────────────────

func TestSuitePlanShowsTheDeclaredChecksCapability(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("suite plan exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	if len(caps) != 1 {
		t.Fatalf("capabilities = %v, want the single checks/declared row", caps)
	}
	row, _ := caps[0].(map[string]any)
	if row["id"] != "checks/declared" || row["type"] != "checks" || row["name"] != "declared" {
		t.Fatalf("row = %v, want checks/declared of type checks", row)
	}
	if row["state"] != "added" {
		t.Fatalf("state = %v, want added on a repository with no lockfile", row["state"])
	}
	fp, _ := row["fingerprint"].(string)
	if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Fatalf("fingerprint %q must be sha256:<64 hex>", fp)
	}

	// suite lock writes the row additively and a second plan is clean.
	if lock := runIn(t, bin, repo, env, "suite", "lock", "--json"); lock.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", lock.exit, lock.stdout)
	}
	lockBytes := string(readLockBytes(t, repo))
	if !strings.Contains(lockBytes, "checks/declared") || !strings.Contains(lockBytes, fp) {
		t.Fatalf("faust.lock does not carry the check-set capability:\n%s", lockBytes)
	}
	clean := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if clean.exit != 0 {
		t.Fatalf("second plan exit = %d (stdout: %q)", clean.exit, clean.stdout)
	}
	cdata := envelopeData(t, clean)
	if cdata["pending"] != false || cdata["unchanged"].(float64) != 1 {
		t.Fatalf("plan after lock = %v, want nothing pending and unchanged:1", cdata)
	}

	// One byte of one check is a different capability: the plan says so.
	writeRepoFile(t, filepath.Join(repo, "faust.yml"),
		strings.Replace(attributionManifest, "grep -q ok src.txt", "grep -q ok  src.txt", 1))
	drift := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if drift.exit != 0 {
		t.Fatalf("drifted plan exit = %d (stdout: %q)", drift.exit, drift.stdout)
	}
	ddata := envelopeData(t, drift)
	if ddata["pending"] != true || ddata["changed"].(float64) != 1 {
		t.Fatalf("drifted plan = %v, want changed:1 and pending", ddata)
	}
	dcaps, _ := ddata["capabilities"].([]any)
	drow, _ := dcaps[0].(map[string]any)
	fields, _ := drow["fields"].([]any)
	if len(fields) != 1 || fields[0] != "checks" {
		t.Fatalf("changed fields = %v, want [checks]", drow["fields"])
	}
}

// ── S19/S14: delta without a baseline registers one and exits 3 ──────────

func TestDeltaWithoutBaselineRegistersAndExits3(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "delta")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "faust delta") {
		t.Fatalf("the message must name the command to repeat: %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "no baseline") {
		t.Fatalf("the message must say no baseline was recorded: %q", r.stdout)
	}
	if files := stateFiles(t, state); len(files) != 1 {
		t.Fatalf("delta did not register a baseline: %v", files)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("registration ran the checks %d times, want 1", n)
	}

	// JSON: one document, error code not_found, next names the repeat command.
	j := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	env := oneEnvelope(t, j)
	if j.exit != 0 {
		// Second delta replays: same identity, everything passed.
		t.Fatalf("second delta exit = %d, want 0 (stdout: %q)", j.exit, j.stdout)
	}
	data := env["data"].(map[string]any)
	if data["replayed"] != true {
		t.Fatalf("second delta did not replay: %v", data)
	}

	// The exit-3 envelope itself names the command to repeat.
	other := attributionRepo(t, attributionManifest)
	state2 := t.TempDir()
	grantAllCLI(t, bin, other, state2)
	j3 := runBaselineCLI(t, bin, other, state2, "delta", "--json")
	if j3.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q)", j3.exit, j3.stdout)
	}
	env3 := oneEnvelope(t, j3)
	errObj, _ := env3["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error = %v, want not_found", env3["error"])
	}
	next, _ := env3["next"].([]any)
	if len(next) == 0 {
		t.Fatalf("next is empty: %v", env3)
	}
	entry, _ := next[0].(map[string]any)
	if cmd, _ := entry["command"].(string); cmd != "faust delta" {
		t.Fatalf("next command = %v, want faust delta", entry["command"])
	}
}

// ── the attribution itself: a real edit produces newly_failing ───────────

func TestDeltaNewlyFailingAfterRealEdit(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	// A real edit: the grep the manifest declares starts failing.
	writeRepoFile(t, filepath.Join(repo, "src.txt"), "bad\n")

	r := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	if env["ok"] != false || env["command"] != "delta" {
		t.Fatalf("envelope = %v", env)
	}
	data := env["data"].(map[string]any)
	identity := data["identity"].(map[string]any)
	if identity["dirty"] != true {
		t.Fatalf("edited tree identity says clean: %v", identity)
	}
	if diff, _ := identity["diff_hash"].(string); diff == "" {
		t.Fatalf("edited tree identity has no diff_hash: %v", identity)
	}
	base, _ := data["base_identity"].(map[string]any)
	if base == nil || base["dirty"] != false {
		t.Fatalf("base_identity = %v, want the clean baseline of the same commit", data["base_identity"])
	}

	checks := envelopeChecks(t, env)
	if len(checks) != 2 {
		t.Fatalf("classified %d checks, want 2: %v", len(checks), checks)
	}
	byName := map[string]map[string]any{}
	for _, c := range checks {
		byName[c["name"].(string)] = c
	}
	if got := byName["commands.test"]["attribution"]; got != "newly_failing" {
		t.Fatalf("commands.test attribution = %v, want newly_failing", got)
	}
	if byName["commands.test"]["measured"] != true {
		t.Fatalf("commands.test measured = %v, want true", byName["commands.test"]["measured"])
	}
	if got := byName["commands.build"]["attribution"]; got != "passed" {
		t.Fatalf("commands.build attribution = %v, want passed", got)
	}

	// Text mode: one short line per check naming the verdict.
	text := runBaselineCLI(t, bin, repo, state, "delta")
	if text.exit != 4 {
		t.Fatalf("text exit = %d, want 4", text.exit)
	}
	lines := strings.Split(strings.TrimRight(text.stdout, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("text delta printed %d lines, want one per check: %q", len(lines), text.stdout)
	}
	if !strings.Contains(lines[1], "commands.test: newly_failing") {
		t.Fatalf("text line = %q, want the verdict per check", lines[1])
	}
}

// ── requirement 4: not measured in head is never newly_failing ──────────

func TestDeltaNotMeasuredHeadIsNeverNewlyFailing(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: Timeout on edit repository.
path: "."
commands:
  test:
    cmd: grep -q ok src.txt || sleep 5
    timeout_s: 1
`)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	writeRepoFile(t, filepath.Join(repo, "src.txt"), "bad\n")

	r := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	checks := envelopeChecks(t, oneEnvelope(t, r))
	if len(checks) != 1 {
		t.Fatalf("checks = %v", checks)
	}
	if checks[0]["attribution"] != "not_measured" {
		t.Fatalf("attribution = %v, want not_measured", checks[0]["attribution"])
	}
	if checks[0]["measured"] != false {
		t.Fatalf("measured = %v, want false", checks[0]["measured"])
	}
	if checks[0]["base_status"] != "passed" {
		t.Fatalf("base_status = %v, want passed (the base run must be preserved)", checks[0]["base_status"])
	}
}

// ── S19: an invalid manifest is exit 2 and measures nothing ─────────────

func TestBaselineInvalidManifestExits2(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: Invalid path repository.
path: "nope"
commands:
  build: printf x >> counter.txt
`)
	state := t.TempDir()

	r := runBaselineCLI(t, bin, repo, state, "baseline")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if n := counterLines(t, repo); n != 0 {
		t.Fatalf("an invalid manifest still executed checks (%d appends)", n)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("an invalid manifest wrote state: %v", files)
	}
}

// ── PRESERVE: the new flags belong to baseline and delta only ────────────

func TestAttributionFlagsAreRejectedByOtherCommands(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	for _, args := range [][]string{
		{"validate", "--only", "build"},
		{"validate", "--ref", "HEAD"},
		{"ls", "--only", "build"},
	} {
		r := runFaust(t, bin, repo, args...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (usage)", args, r.exit)
		}
		if r.stderr == "" {
			t.Fatalf("%v produced no usage message", args)
		}
	}
	// And the commands exist and are documented in --help.
	help := runFaust(t, bin, repo, "--help")
	if help.exit != 0 {
		t.Fatalf("--help exit = %d", help.exit)
	}
	for _, want := range []string{"\n  baseline ", "\n  delta "} {
		if !strings.Contains(help.stdout, want) {
			t.Fatalf("--help does not document %q", want)
		}
	}
}
