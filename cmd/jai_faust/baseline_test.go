package main

// CLI tests for `jai_faust baseline` and `jai_faust delta` (T62/S14-S22): the
// attribution pair. They exercise the built binary end to end in disposable
// git repositories, with an explicit --state directory and an explicit
// FAUST_GRANTS file, so the real ~/.config/jai_faust and ~/.local/state/jai_faust are
// never read or written.
//
// What they pin, in the spec's language:
//   - S16: the check set comes from verification.checks[] and commands.* as
//     already declared; --only narrows by name or command substring.
//   - S17 / faust-content-identity: identity is (sha, tree_hash, diff_hash,
//     dirty) where a commit resolves; where no commit resolves (no git
//     binary, no repository, or a repository with no commit) the identity is
//     a content identity — kind "content", empty sha, a sha256 digest over
//     the repository's files — and measuring, attribution and the fixed exit
//     codes keep working. The content identity never writes into the user's
//     repository. Incomparable remains reachable when the content identity
//     itself cannot be computed (unreadable file, walk error), and the exit
//     code is never 0 on it.
//   - S18/S19: newly_failing needs a passing base run; a check not measured in
//     head is not_measured, never newly_failing and never green; the six exit
//     codes keep their meanings.
//   - S20: replay of the same identity executes nothing.
//   - S21/S24: no grant, exit 5, nothing executed, and the message names the
//     narrow runnable command `jai_faust grant --allow checks/declared` (S28.1: never
//     `grant --all`, which would grant every capability the repo resolves). The
//     grant covers the resolved declared
//     check set itself (`checks/declared`), so a repository that declares
//     checks and no other capability cannot execute them either, and a change
//     to one byte of one check is drift: exit 5 again until a human re-grants.
//   - S22: --dry-run prints each check and executes nothing; --json is one
//     faust/v1 document; --ref records against a concrete commit.
//   - Requirement 6: text output is one short line per check, never the
//     command's output.

import (
	"encoding/json"
	"io/fs"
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
	writeRepoFile(t, filepath.Join(dir, "jai_faust.yml"), manifestYAML)
	writeRepoFile(t, filepath.Join(dir, "src.txt"), "ok\n")
	writeRepoFile(t, filepath.Join(dir, ".gitignore"), "/counter.txt\n")
	attributionGit(t, dir, "add", "-A")
	attributionGit(t, dir, "-c", "user.name=jai_faust", "-c", "user.email=jai_faust@example.invalid",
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
// ~/.config/jai_faust (FAUST_GRANTS pins the file, --state pins the record).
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

// ── S25.2: baseline's contract is "there is a base", not "everything passes" ──

func TestBaselineRecordsAFailingCheckWithoutDumpingOutput(t *testing.T) {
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
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0: the record exists, which is baseline's contract (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	if env["ok"] != true || env["error"] != nil {
		t.Fatalf("envelope = %v, want ok:true and no error: the base was recorded", env)
	}
	checks := envelopeChecks(t, env)
	if len(checks) != 1 || checks[0]["status"] != "failed" || checks[0]["measured"] != true {
		t.Fatalf("checks = %v", checks)
	}
	if ec, _ := checks[0]["exit_code"].(float64); int(ec) != 3 {
		t.Fatalf("recorded exit code = %v, want 3", checks[0]["exit_code"])
	}

	text := runBaselineCLI(t, bin, repo, state, "baseline")
	if text.exit != 0 {
		t.Fatalf("text exit = %d, want 0 (the record exists)", text.exit)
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
		t.Fatalf("exit = %d, want 4: a check that could not be measured is no base (stdout: %q)", r.exit, r.stdout)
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
	attributionGit(t, repo, "-c", "user.name=jai_faust", "-c", "user.email=jai_faust@example.invalid",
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

// ── faust-content-identity S3/S4/S5: content identity where no commit resolves ──

// contentRepoDir builds a plain directory holding the manifest and an ignore
// file, with no git anywhere: the place the daily verb used to refuse.
func contentRepoDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeRepoFile(t, filepath.Join(dir, "jai_faust.yml"), attributionManifest)
	writeRepoFile(t, filepath.Join(dir, "src.txt"), "ok\n")
	writeRepoFile(t, filepath.Join(dir, ".gitignore"), "counter.txt\n*.log\nlogs/\n/root-only.txt\n")
	return dir
}

func TestBaselineContentIdentityWithoutRepository(t *testing.T) {
	bin := faustBin(t)
	dir := contentRepoDir(t)
	state := t.TempDir()

	// No grant: exit 5, nothing executed, nothing written (S21 unchanged).
	r := runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if n := counterLines(t, dir); n != 0 {
		t.Fatalf("the ungranted run executed checks (%d appends)", n)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("the ungranted run wrote state: %v", files)
	}

	grantAllCLI(t, bin, dir, state)

	r = runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0: a directory with no git must still measure (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data := env["data"].(map[string]any)
	identity, _ := data["identity"].(map[string]any)
	if identity == nil {
		t.Fatalf("data.identity missing: %v", data)
	}
	if identity["kind"] != "content" {
		t.Fatalf("identity.kind = %v, want content", identity["kind"])
	}
	if identity["sha"] != "" {
		t.Fatalf("identity.sha = %v, want empty: no commit resolves", identity["sha"])
	}
	tree, _ := identity["tree_hash"].(string)
	if !strings.HasPrefix(tree, "sha256:") || len(tree) != len("sha256:")+64 {
		t.Fatalf("identity.tree_hash = %v, want sha256:<64 hex>", identity["tree_hash"])
	}
	if identity["diff_hash"] != "" || identity["dirty"] != false {
		t.Fatalf("identity claims a diff/dirty against a base that does not exist: %v", identity)
	}
	if data["recorded"] != true || data["replayed"] != false {
		t.Fatalf("data = %v, want recorded:true replayed:false", data)
	}
	for _, c := range envelopeChecks(t, env) {
		if c["status"] != "passed" || c["measured"] != true {
			t.Fatalf("check %v is not a measured pass", c)
		}
	}

	// The content identity never writes into the user's repository: no .git
	// appears, whatever the manifest declares.
	if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("the content identity wrote a .git into the user's repository: %v", err)
	}

	// S4/S20: ignored paths keep the identity stable. The build check already
	// wrote counter.txt (ignored); a stray log is ignored too, and the same
	// identity replays — nothing is measured again.
	writeRepoFile(t, filepath.Join(dir, "any.log"), "noise\n")
	replay := runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if replay.exit != 0 {
		t.Fatalf("replay exit = %d, want 0 (stdout: %q)", replay.exit, replay.stdout)
	}
	rdata := oneEnvelope(t, replay)["data"].(map[string]any)
	if rdata["replayed"] != true || rdata["recorded"] != false {
		t.Fatalf("replay data = %v, want replayed:true recorded:false", rdata)
	}
	if n := counterLines(t, dir); n != 1 {
		t.Fatalf("the replay executed the checks (%d appends, want 1)", n)
	}

	// Text mode is honest: it names the content identity and never claims a
	// clean/dirty comparison against a base commit that does not exist (S3).
	text := runBaselineCLI(t, bin, dir, state, "baseline", "--remeasure")
	if text.exit != 0 {
		t.Fatalf("text exit = %d, want 0 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "content-") {
		t.Fatalf("text must name the content identity: %q", text.stdout)
	}
	if strings.Contains(text.stdout, "dirty") || strings.Contains(text.stdout, "clean") {
		t.Fatalf("text must not claim clean/dirty against a base that does not exist: %q", text.stdout)
	}
}

func TestBaselineContentIdentityWithoutGitBinary(t *testing.T) {
	// S3: no git binary on the PATH is one of the three no-commit cases, and
	// it must not refuse the measurement.
	bin := faustBin(t)
	dir := t.TempDir()
	writeRepoFile(t, filepath.Join(dir, "jai_faust.yml"), `version: 1
name: demo
short: demo
purpose: No git binary repository.
path: "."
commands:
  build: printf x >> counter.txt
`)
	writeRepoFile(t, filepath.Join(dir, ".gitignore"), "/counter.txt\n")
	state := t.TempDir()

	// A PATH carrying nothing but sh: git cannot be found, and the declared
	// check (a shell builtin) still runs.
	binDir := t.TempDir()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatalf("sh not available: %v", err)
	}
	if err := os.Symlink(sh, filepath.Join(binDir, "sh")); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) runResult {
		cmd := exec.Command(bin, append([]string{"--state", state}, args...)...)
		cmd.Dir = dir
		var env []string
		for _, e := range hermeticEnv(t) {
			if !strings.HasPrefix(e, "PATH=") {
				env = append(env, e)
			}
		}
		env = append(env, "PATH="+binDir, "FAUST_GRANTS="+filepath.Join(state, "grants.yml"))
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

	grant := run("grant", "--all")
	if grant.exit != 0 {
		t.Fatalf("grant exit = %d (stdout: %q stderr: %q)", grant.exit, grant.stdout, grant.stderr)
	}
	r := run("baseline", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0: no git binary must not refuse the measurement (stdout: %q)", r.exit, r.stdout)
	}
	data := oneEnvelope(t, r)["data"].(map[string]any)
	identity, _ := data["identity"].(map[string]any)
	if identity == nil || identity["kind"] != "content" {
		t.Fatalf("identity = %v, want the content identity", data["identity"])
	}
	if n := counterLines(t, dir); n != 1 {
		t.Fatalf("the checks ran %d times, want 1", n)
	}
}

func TestBaselineContentIdentityIsCloneStable(t *testing.T) {
	// S3: the content identity is deterministic across clones — the same tree
	// on another path yields the same digest.
	bin := faustBin(t)
	src := contentRepoDir(t)
	dst := filepath.Join(t.TempDir(), "clone")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFixtureTree(t, src, dst); err != nil {
		t.Fatal(err)
	}
	stateSrc, stateDst := t.TempDir(), t.TempDir()
	grantAllCLI(t, bin, src, stateSrc)
	grantAllCLI(t, bin, dst, stateDst)

	rs := runBaselineCLI(t, bin, src, stateSrc, "baseline", "--json")
	rd := runBaselineCLI(t, bin, dst, stateDst, "baseline", "--json")
	if rs.exit != 0 || rd.exit != 0 {
		t.Fatalf("baseline exits = %d / %d, want 0 / 0 (stdout: %q / %q)", rs.exit, rd.exit, rs.stdout, rd.stdout)
	}
	sID := oneEnvelope(t, rs)["data"].(map[string]any)["identity"].(map[string]any)
	dID := oneEnvelope(t, rd)["data"].(map[string]any)["identity"].(map[string]any)
	if sID["kind"] != "content" || dID["kind"] != "content" {
		t.Fatalf("identities = %v / %v, want content identities", sID, dID)
	}
	if sID["tree_hash"] != dID["tree_hash"] {
		t.Fatalf("clone digest differs: %v vs %v", sID["tree_hash"], dID["tree_hash"])
	}
}

// copyFixtureTree copies the files of src into dst (the fixtures carry no
// symlinks or empty directories).
func copyFixtureTree(t *testing.T, src, dst string) error {
	t.Helper()
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func TestBaselineContentIdentityStateDirInsideRepo(t *testing.T) {
	// S4: the state directory never enters the digest, even when it lives
	// inside the repository: the record written by the first run must not move
	// the identity of the second.
	bin := faustBin(t)
	dir := contentRepoDir(t)
	state := filepath.Join(dir, "faust-state")
	grantAllCLI(t, bin, dir, state)

	first := runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if first.exit != 0 {
		t.Fatalf("first baseline exit = %d (stdout: %q)", first.exit, first.stdout)
	}
	if files := stateFiles(t, state); len(files) != 1 {
		t.Fatalf("state files = %v, want one record", files)
	}
	second := runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if second.exit != 0 {
		t.Fatalf("second baseline exit = %d (stdout: %q)", second.exit, second.stdout)
	}
	sdata := oneEnvelope(t, second)["data"].(map[string]any)
	if sdata["replayed"] != true {
		t.Fatalf("second baseline data = %v, want replayed:true (the state dir wrote inside the repo between the runs)", sdata)
	}
}

func TestBaselineContentIdentityUnreadableFileExits4(t *testing.T) {
	// S5: fail-closed is untouched — when the content identity itself cannot
	// be computed, the verdict is incomparable, nothing runs and the exit is 4.
	if os.Geteuid() == 0 {
		t.Skip("root can read mode-000 files")
	}
	bin := faustBin(t)
	dir := contentRepoDir(t)
	secret := filepath.Join(dir, "secret.txt")
	writeRepoFile(t, secret, "classified\n")
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	grantAllCLI(t, bin, dir, state)

	r := runBaselineCLI(t, bin, dir, state, "baseline", "--json")
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error = %v, want external_failure", env["error"])
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "incomparable") {
		t.Fatalf("message = %q, want the verdict incomparable", msg)
	}
	for _, c := range envelopeChecks(t, env) {
		if c["attribution"] != "incomparable" || c["measured"] != false {
			t.Fatalf("check %v is not an incomparable unmeasured row", c)
		}
	}
	if n := counterLines(t, dir); n != 0 {
		t.Fatalf("an incomparable identity still executed checks (%d appends)", n)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("an incomparable identity wrote state: %v", files)
	}
}

// ── faust-content-identity S6: delta and check attribute in content mode ──

func TestDeltaContentModeAttributesAgainstRecordedContent(t *testing.T) {
	bin := faustBin(t)
	dir := contentRepoDir(t)
	state := t.TempDir()
	grantAllCLI(t, bin, dir, state)

	// No recorded base: registers one and exits 3, naming the command to
	// repeat — exactly as in git mode (S6).
	r := runBaselineCLI(t, bin, dir, state, "delta", "--json")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "jai_faust delta") || !strings.Contains(r.stdout, "no baseline") {
		t.Fatalf("the registration must name the command to repeat: %q", r.stdout)
	}

	// A real edit: the declared grep starts failing, and the content identity
	// moved with it.
	writeRepoFile(t, filepath.Join(dir, "src.txt"), "bad\n")
	d := runBaselineCLI(t, bin, dir, state, "delta", "--json")
	if d.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q stderr: %q)", d.exit, d.stdout, d.stderr)
	}
	env := oneEnvelope(t, d)
	data := env["data"].(map[string]any)
	identity, _ := data["identity"].(map[string]any)
	if identity == nil || identity["kind"] != "content" {
		t.Fatalf("identity = %v, want the content identity", data["identity"])
	}
	base, _ := data["base_identity"].(map[string]any)
	if base == nil || base["kind"] != "content" {
		t.Fatalf("base_identity = %v, want the recorded content identity", data["base_identity"])
	}
	if base["tree_hash"] == identity["tree_hash"] {
		t.Fatal("base and head content identities are equal: the edit did not move the identity")
	}
	byName := map[string]map[string]any{}
	for _, c := range envelopeChecks(t, env) {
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

	// The edited identity is now recorded: a repeat replays and exits 4 — a
	// replay is not a green (S25.2, as in git mode).
	again := runBaselineCLI(t, bin, dir, state, "delta", "--json")
	if again.exit != 4 {
		t.Fatalf("repeat delta exit = %d, want 4 (replay is not a green) (stdout: %q)", again.exit, again.stdout)
	}
	if oneEnvelope(t, again)["data"].(map[string]any)["replayed"] != true {
		t.Fatalf("repeat delta did not replay: %q", again.stdout)
	}
}

func TestCheckContentMode(t *testing.T) {
	// S6: the daily verb works in content mode: register the base (exit 3),
	// replay is not a green (exit 4), and a real edit is attributed against
	// the recorded content identity.
	bin := faustBin(t)
	dir := contentRepoDir(t)
	state := t.TempDir()
	grantAllCLI(t, bin, dir, state)

	c1 := runBaselineCLI(t, bin, dir, state, "check", "--json")
	if c1.exit != 3 {
		t.Fatalf("first check exit = %d, want 3 (registered the base) (stdout: %q)", c1.exit, c1.stdout)
	}
	if base := oneEnvelope(t, c1)["data"].(map[string]any)["base"]; base != "recorded-now" {
		t.Fatalf("data.base = %v, want recorded-now", base)
	}

	c2 := runBaselineCLI(t, bin, dir, state, "check", "--json")
	if c2.exit != 4 {
		t.Fatalf("second check exit = %d, want 4 (replay is not a green) (stdout: %q)", c2.exit, c2.stdout)
	}
	if base := oneEnvelope(t, c2)["data"].(map[string]any)["base"]; base != "replayed" {
		t.Fatalf("data.base = %v, want replayed", base)
	}

	writeRepoFile(t, filepath.Join(dir, "src.txt"), "bad\n")
	c3 := runBaselineCLI(t, bin, dir, state, "check", "--json")
	if c3.exit != 4 {
		t.Fatalf("edited check exit = %d, want 4 (stdout: %q stderr: %q)", c3.exit, c3.stdout, c3.stderr)
	}
	env := oneEnvelope(t, c3)
	data := env["data"].(map[string]any)
	if base := data["base"]; base != "compared-against" {
		t.Fatalf("data.base = %v, want compared-against", base)
	}
	byName := map[string]map[string]any{}
	for _, c := range envelopeChecks(t, env) {
		byName[c["name"].(string)] = c
	}
	if got := byName["commands.test"]["attribution"]; got != "newly_failing" {
		t.Fatalf("commands.test attribution = %v, want newly_failing", got)
	}
	if got := byName["commands.build"]["attribution"]; got != "passed" {
		t.Fatalf("commands.build attribution = %v, want passed", got)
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
	if !strings.Contains(r.stdout, "jai_faust grant --allow checks/declared") {
		t.Fatalf("exit-5 message must name the narrow runnable grant command: %q", r.stdout)
	}
	if namesGrantAll(r.stdout) {
		t.Fatalf("exit-5 message must not name `jai_faust grant --all`, which grants every capability the repository resolves (S28.1): %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "nothing was executed") {
		t.Fatalf("exit-5 message must say nothing ran: %q", r.stdout)
	}
	// S25.3: the gate asks only for the declared check set. This repository
	// declares a service too, and the message must not turn running the tests
	// into pressure to grant it.
	if strings.Contains(r.stdout, "services/api") {
		t.Fatalf("exit-5 message must not ask for the service: running checks is no reason to grant it: %q", r.stdout)
	}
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
	// executed both. A cloned jai_faust.yml running arbitrary shell with no consent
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
		if !strings.Contains(r.stdout, "jai_faust grant --allow checks/declared") {
			t.Fatalf("%s exit-5 message must name the narrow runnable grant command: %q", cmd, r.stdout)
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
	writeRepoFile(t, filepath.Join(repo, "jai_faust.yml"), drifted)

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
	writeRepoFile(t, filepath.Join(repo, "jai_faust.yml"),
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
	if !strings.Contains(r.stdout, "jai_faust delta") {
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
	if j.exit != 4 {
		// Second delta replays the recorded identity; S25.2 makes a replay exit
		// 4 even when every recorded check passed, because nothing was measured
		// now.
		t.Fatalf("second delta exit = %d, want 4 (replay is not a green) (stdout: %q)", j.exit, j.stdout)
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
	if cmd, _ := entry["command"].(string); cmd != "jai_faust delta" {
		t.Fatalf("next command = %v, want jai_faust delta", entry["command"])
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

	// Text mode: one short line per check naming the verdict. --remeasure is
	// passed because the JSON run above already recorded this identity, and a
	// replay does not re-print a verdict it did not measure.
	text := runBaselineCLI(t, bin, repo, state, "delta", "--remeasure")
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

// ── S25.1: --only never turns a declared red into a green ────────────────

const onlyManifest = `version: 1
name: demo
short: demo
purpose: One passing and one failing declared check.
path: "."
commands:
  build: printf x >> counter.txt
  test: echo boom; exit 3
`

func TestDeltaOnlyNeverExitsZeroWithAnUnmeasuredDeclaredCheck(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, onlyManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	// Record the base at the clean identity: build passes, test fails.
	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	initial := counterLines(t, repo)
	writeRepoFile(t, filepath.Join(repo, "src.txt"), "changed\n")

	r := runBaselineCLI(t, bin, repo, state, "delta", "--only", "commands.build", "--json")
	if r.exit != 4 {
		t.Fatalf("delta --only exit = %d, want 4: a declared check was not measured (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	checks := envelopeChecks(t, env)
	if len(checks) != 2 {
		t.Fatalf("delta --only reported %d checks, want the 2 declared: %v", len(checks), checks)
	}
	byName := map[string]map[string]any{}
	for _, c := range checks {
		byName[c["name"].(string)] = c
	}
	if got := byName["commands.build"]["attribution"]; got != "passed" {
		t.Fatalf("commands.build attribution = %v, want passed", got)
	}
	excluded := byName["commands.test"]
	if excluded == nil {
		t.Fatalf("the declared check outside --only is missing from the report: %v", checks)
	}
	if excluded["attribution"] != "not_measured" || excluded["measured"] != false {
		t.Fatalf("excluded check = %v, want not_measured and not measured (never green)", excluded)
	}
	if detail, _ := excluded["detail"].(string); !strings.Contains(detail, "--only") {
		t.Fatalf("excluded check detail = %q, want the filter named", detail)
	}
	counts, _ := env["data"].(map[string]any)["counts"].(map[string]any)
	if int(counts["not_measured"].(float64)) != 1 || int(counts["passed"].(float64)) != 1 {
		t.Fatalf("counts = %v, want one passed and one not_measured", counts)
	}
	if n := counterLines(t, repo); n != initial+1 {
		t.Fatalf("--only measured %d check(s) against the base, want exactly 1", n-initial)
	}

	// Text mode: one short line per declared check, the unmeasured one named.
	text := runBaselineCLI(t, bin, repo, state, "delta", "--only", "commands.build")
	if text.exit != 4 {
		t.Fatalf("text delta --only exit = %d, want 4 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "commands.test: not_measured") {
		t.Fatalf("text must report the unmeasured declared check: %q", text.stdout)
	}
	if n := counterLines(t, repo); n != initial+2 {
		t.Fatalf("the text run measured %d check(s) more, want exactly 1", n-initial-1)
	}
}

func TestOnlyMatchingNothingExits2AndNamesTheFilter(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	for _, cmd := range []string{"baseline", "delta"} {
		r := runBaselineCLI(t, bin, repo, state, cmd, "--only", "no-such-check")
		if r.exit != 2 {
			t.Fatalf("%s --only no-such-check exit = %d, want 2 (stdout: %q stderr: %q)", cmd, r.exit, r.stdout, r.stderr)
		}
		if !strings.Contains(r.stdout, "no-such-check") {
			t.Fatalf("%s must name the filter that matched nothing: %q", cmd, r.stdout)
		}
		if strings.Contains(r.stdout, "declares no checks") {
			t.Fatalf("%s reported an empty filter as a manifest with no checks: %q", cmd, r.stdout)
		}
		if n := counterLines(t, repo); n != 0 {
			t.Fatalf("%s --only no-such-check executed a check (%d appends)", cmd, n)
		}
		if files := stateFiles(t, state); len(files) != 0 {
			t.Fatalf("%s --only no-such-check wrote state: %v", cmd, files)
		}

		j := runBaselineCLI(t, bin, repo, state, cmd, "--only", "no-such-check", "--json")
		if j.exit != 2 {
			t.Fatalf("%s --json exit = %d, want 2 (stdout: %q)", cmd, j.exit, j.stdout)
		}
		env := oneEnvelope(t, j)
		errObj, _ := env["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "config_invalid" {
			t.Fatalf("%s error = %v, want config_invalid", cmd, env["error"])
		}
		if msg, _ := errObj["message"].(string); !strings.Contains(msg, "no-such-check") {
			t.Fatalf("%s error message = %q, want the filter named", cmd, msg)
		}
	}
}

// ── S25.2: a replay is not a green ───────────────────────────────────────

func TestBaselineExitZeroMeansABaseExistsAndSaysWhich(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, onlyManifest) // build passes, test fails
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	measured := counterLines(t, repo)
	r := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if r.exit != 0 {
		t.Fatalf("baseline exit = %d, want 0: the record exists, its contract is \"there is a base\" (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	if env["ok"] != true || env["error"] != nil {
		t.Fatalf("envelope = %v, want ok:true and no error: the base was recorded", env)
	}
	data := env["data"].(map[string]any)
	if data["recorded"] != true || data["replayed"] != false {
		t.Fatalf("data = %v, want recorded:true replayed:false", data)
	}
	checks := envelopeChecks(t, env)
	if checks[1]["status"] != "failed" {
		t.Fatalf("the failing check was not reported as failed: %v", checks[1])
	}
	if n := counterLines(t, repo); n != measured+1 {
		t.Fatalf("baseline measured %d check(s), want 1", n-measured)
	}
	text := runBaselineCLI(t, bin, repo, state, "baseline")
	if text.exit != 0 {
		t.Fatalf("text baseline exit = %d, want 0 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "recorded") {
		t.Fatalf("text must say the base was recorded now: %q", text.stdout)
	}

	// The same identity replays: still exit 0, and it says nothing was
	// measured now.
	replay := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if replay.exit != 0 {
		t.Fatalf("replay exit = %d, want 0 (stdout: %q)", replay.exit, replay.stdout)
	}
	rdata := oneEnvelope(t, replay)["data"].(map[string]any)
	if rdata["replayed"] != true || rdata["recorded"] != false {
		t.Fatalf("replay data = %v, want replayed:true recorded:false", rdata)
	}
	rtext := runBaselineCLI(t, bin, repo, state, "baseline")
	if !strings.Contains(rtext.stdout, "replayed") || !strings.Contains(rtext.stdout, "nothing was measured now") {
		t.Fatalf("replay text must say it replayed and measured nothing now: %q", rtext.stdout)
	}
	if n := counterLines(t, repo); n != measured+1 {
		t.Fatalf("replay executed the checks (%d appends)", n)
	}

	// --remeasure forces execution even when the identity is recorded.
	again := runBaselineCLI(t, bin, repo, state, "baseline", "--remeasure", "--json")
	if again.exit != 0 {
		t.Fatalf("--remeasure exit = %d (stdout: %q)", again.exit, again.stdout)
	}
	adata := oneEnvelope(t, again)["data"].(map[string]any)
	if adata["recorded"] != true || adata["replayed"] != false {
		t.Fatalf("--remeasure data = %v, want recorded:true replayed:false", adata)
	}
	if n := counterLines(t, repo); n != measured+2 {
		t.Fatalf("--remeasure did not execute the checks (%d appends, want %d)", n, measured+2)
	}
}

func TestDeltaReplayExits4AndRemeasureForcesExecution(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest) // both checks pass
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	measured := counterLines(t, repo)

	r := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if r.exit != 4 {
		t.Fatalf("delta replay exit = %d, want 4: a replay is not a green (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	data := env["data"].(map[string]any)
	if data["replayed"] != true {
		t.Fatalf("data.replayed = %v, want true", data["replayed"])
	}
	if n := counterLines(t, repo); n != measured {
		t.Fatalf("the replay executed the checks (%d appends)", n-measured)
	}
	if len(envelopeChecks(t, env)) != 2 {
		t.Fatalf("the replay did not report the recorded per-check verdicts")
	}

	text := runBaselineCLI(t, bin, repo, state, "delta")
	if text.exit != 4 {
		t.Fatalf("text delta replay exit = %d, want 4 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "nothing was measured now") {
		t.Fatalf("text must say nothing was measured now: %q", text.stdout)
	}
	if !strings.Contains(text.stdout, "--remeasure") {
		t.Fatalf("text must name the flag that measures again: %q", text.stdout)
	}

	// --remeasure measures now, and then the declared checks decide the exit.
	again := runBaselineCLI(t, bin, repo, state, "delta", "--remeasure", "--json")
	if again.exit != 0 {
		t.Fatalf("delta --remeasure exit = %d, want 0 when every declared check passes now (stdout: %q)", again.exit, again.stdout)
	}
	adata := oneEnvelope(t, again)["data"].(map[string]any)
	if adata["replayed"] != false {
		t.Fatalf("data.replayed = %v after --remeasure, want false", adata["replayed"])
	}
	if n := counterLines(t, repo); n != measured+1 {
		t.Fatalf("--remeasure measured %d check(s), want 1", n-measured)
	}
}

// ── S25.3: the gate requires only the declared check set ─────────────────

const gateWithOtherCapabilitiesManifest = `version: 1
name: demo
short: demo
purpose: Checks plus a service and an MCP server.
path: "."
commands:
  build: printf x >> counter.txt
services:
  - name: api
    cmd: "sleep 30"
    readiness:
      port: 45873
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
`

func TestBaselineGateRequiresOnlyTheDeclaredCheckSet(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, gateWithOtherCapabilitiesManifest)
	state := t.TempDir()
	grants := filepath.Join(t.TempDir(), "grants.yml")
	env := []string{"FAUST_GRANTS=" + grants}

	// Nothing granted: exit 5, and the only capability named is the check set.
	r := runFaustExtra(t, bin, repo, env, "--state", state, "baseline")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "checks/declared") {
		t.Fatalf("the message must name the declared check set: %q", r.stdout)
	}
	for _, unwanted := range []string{"services/api", "mcp/demo"} {
		if strings.Contains(r.stdout, unwanted) {
			t.Fatalf("running the checks must not ask for %s: %q", unwanted, r.stdout)
		}
	}

	// Granting only the check set is enough to run the checks.
	if g := runFaustExtra(t, bin, repo, env, "grant", "--allow", "checks/declared"); g.exit != 0 {
		t.Fatalf("grant --allow checks/declared exit = %d (stdout: %q stderr: %q)", g.exit, g.stdout, g.stderr)
	}
	after := runFaustExtra(t, bin, repo, env, "--state", state, "baseline")
	if after.exit != 0 {
		t.Fatalf("baseline exit = %d with only the check set granted, want 0 (stdout: %q)", after.exit, after.stdout)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("the checks ran %d times, want 1", n)
	}
	// The check run did not grant anything else behind the human's back.
	list := runFaustExtra(t, bin, repo, env, "grant", "--list")
	if list.exit != 0 {
		t.Fatalf("grant --list exit = %d (stdout: %q)", list.exit, list.stdout)
	}
	if !strings.Contains(list.stdout, "checks/declared") {
		t.Fatalf("grant --list does not show the granted check set: %q", list.stdout)
	}
}

// ── S25.4: --dry-run precedes replay and always prints the plan ──────────

func TestDryRunPrecedesReplayInBothCommands(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	measured := counterLines(t, repo)

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("baseline --dry-run exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := oneEnvelope(t, r)["data"].(map[string]any)
	if data["dry_run"] != true || data["replayed"] != false || data["recorded"] != false {
		t.Fatalf("baseline --dry-run data = %v, want dry_run:true replayed:false recorded:false", data)
	}
	for _, c := range envelopeChecks(t, oneEnvelope(t, r)) {
		if c["status"] != "planned" {
			t.Fatalf("dry-run check status = %v, want planned (the plan, not the record)", c["status"])
		}
	}

	text := runBaselineCLI(t, bin, repo, state, "baseline", "--dry-run")
	lines := strings.Split(strings.TrimRight(text.stdout, "\n"), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "would run") {
		t.Fatalf("baseline --dry-run text = %q, want the plan (one line per check)", text.stdout)
	}

	d := runBaselineCLI(t, bin, repo, state, "delta", "--dry-run", "--json")
	if d.exit != 0 {
		t.Fatalf("delta --dry-run exit = %d (stdout: %q)", d.exit, d.stdout)
	}
	ddata := oneEnvelope(t, d)["data"].(map[string]any)
	if ddata["dry_run"] != true || ddata["replayed"] != false {
		t.Fatalf("delta --dry-run data = %v, want dry_run:true replayed:false", ddata)
	}
	for _, c := range envelopeChecks(t, oneEnvelope(t, d)) {
		if c["attribution"] != "planned" {
			t.Fatalf("delta dry-run entry = %v, want planned", c)
		}
	}
	if n := counterLines(t, repo); n != measured {
		t.Fatalf("a dry run executed the checks (%d appends)", n-measured)
	}
}

// ── S25.5: a partial record is never replayed and never a base ───────────

func TestPartialOnlyRecordIsNeitherReplayedNorABase(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	partial := runBaselineCLI(t, bin, repo, state, "baseline", "--only", "commands.build", "--json")
	if partial.exit != 0 {
		t.Fatalf("baseline --only exit = %d, want 0 (stdout: %q)", partial.exit, partial.stdout)
	}
	if checks := envelopeChecks(t, oneEnvelope(t, partial)); len(checks) != 1 {
		t.Fatalf("baseline --only reported %d checks, want 1: %v", len(checks), checks)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("baseline --only measured %d check(s), want 1", n)
	}

	// The same identity, now without --only: the partial record must not be
	// replayed; every declared check is measured.
	full := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if full.exit != 0 {
		t.Fatalf("full baseline exit = %d (stdout: %q)", full.exit, full.stdout)
	}
	fdata := oneEnvelope(t, full)["data"].(map[string]any)
	if fdata["replayed"] != false || fdata["recorded"] != true {
		t.Fatalf("full baseline data = %v, want recorded:true replayed:false (the partial record is not eligible)", fdata)
	}
	if checks := envelopeChecks(t, oneEnvelope(t, full)); len(checks) != 2 {
		t.Fatalf("full baseline reported %d checks, want the 2 declared: %v", len(checks), checks)
	}
	if n := counterLines(t, repo); n != 2 {
		t.Fatalf("the full run measured %d check(s) total, want 2 (the partial record cannot stand in)", n)
	}

	// A partial record is never another check's base either.
	other := attributionRepo(t, attributionManifest)
	state2 := t.TempDir()
	grantAllCLI(t, bin, other, state2)
	if r := runBaselineCLI(t, bin, other, state2, "baseline", "--only", "commands.build"); r.exit != 0 {
		t.Fatalf("partial baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	writeRepoFile(t, filepath.Join(other, "src.txt"), "changed\n")
	d := runBaselineCLI(t, bin, other, state2, "delta", "--json")
	if d.exit != 3 {
		t.Fatalf("delta against a partial record exit = %d, want 3 (registered a usable base) (stdout: %q)", d.exit, d.stdout)
	}
	ddata := oneEnvelope(t, d)["data"].(map[string]any)
	if ddata["registered"] != true {
		t.Fatalf("delta data = %v, want registered:true", ddata)
	}
	if checks := envelopeChecks(t, oneEnvelope(t, d)); len(checks) != 2 {
		t.Fatalf("registration reported %d checks, want the 2 declared: %v", len(checks), checks)
	}
	if n := counterLines(t, other); n != 2 {
		t.Fatalf("the registration measured %d check(s) total, want 2 (the partial record was used as a base)", n)
	}
}

// ── S25.6: truncation is reported and never looks like the same output ───

const truncationManifest = `version: 1
name: demo
short: demo
purpose: Output beyond the declared cap.
path: "."
commands:
  test:
    cmd: cat big.txt; exit 3
    max_output_bytes: 1024
`

func bigOutput(tail string) string {
	return strings.Repeat("A", 2000) + "\n" + tail + "\n"
}

func TestTruncatedOutputIsReportedAndNeverSameOutput(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, truncationManifest)
	writeRepoFile(t, filepath.Join(repo, "big.txt"), bigOutput("TAIL-A"))
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	base := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if base.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", base.exit, base.stdout)
	}
	warnings := oneEnvelope(t, base)["warnings"].([]any)
	if !warningsMention(warnings, "truncat") || !warningsMention(warnings, "commands.test") {
		t.Fatalf("baseline warnings = %v, want the truncation of commands.test reported", warnings)
	}

	writeRepoFile(t, filepath.Join(repo, "big.txt"), bigOutput("TAIL-B"))
	r := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if r.exit != 4 {
		t.Fatalf("delta exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	checks := envelopeChecks(t, env)
	if len(checks) != 1 {
		t.Fatalf("delta reported %d checks, want 1: %v", len(checks), checks)
	}
	c := checks[0]
	if c["base_output_digest"] != c["head_output_digest"] {
		t.Fatalf("the fixture no longer reproduces the truncation trap: digests differ (base %v head %v)",
			c["base_output_digest"], c["head_output_digest"])
	}
	if got := c["attribution"]; got != "still_failing_output_truncated" {
		t.Fatalf("attribution = %v, want still_failing_output_truncated (the digests match but the output was cut)", got)
	}
	if mentions := env["warnings"].([]any); !warningsMention(mentions, "truncat") {
		t.Fatalf("delta warnings = %v, want the truncation reported", mentions)
	}
	text := runBaselineCLI(t, bin, repo, state, "delta")
	if !strings.Contains(text.stdout, "still_failing_output_truncated") {
		t.Fatalf("text delta = %q, want the truncated verdict named", text.stdout)
	}
}

func TestUndeclaredCapDoesNotCutAHundredKilobytes(t *testing.T) {
	// The documented default used to be 65536 while the code capped at 4 MiB.
	// The real default is what ships, and this pins it.
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: Output with no declared cap.
path: "."
commands:
  test:
    cmd: cat big.txt; exit 3
`)
	writeRepoFile(t, filepath.Join(repo, "big.txt"), strings.Repeat("B", 100000))
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "baseline", "--json")
	if r.exit != 0 {
		t.Fatalf("baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	if warningsMention(env["warnings"].([]any), "truncat") {
		t.Fatalf("a 100 KB output was truncated with no declared cap: %v", env["warnings"])
	}
	c := envelopeChecks(t, env)[0]
	if c["output_truncated"] == true {
		t.Fatalf("output_truncated = true for 100 KB with no declared cap: %v", c)
	}
}

func warningsMention(warnings []any, substr string) bool {
	for _, w := range warnings {
		if s, ok := w.(string); ok && strings.Contains(s, substr) {
			return true
		}
	}
	return false
}

// ── S25.9: the registration at exit 3 compared nothing ───────────────────

func TestDeltaRegistrationCarriesNoAttribution(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "delta", "--json")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	for _, c := range envelopeChecks(t, oneEnvelope(t, r)) {
		if _, present := c["attribution"]; present {
			t.Fatalf("registration entry carries an attribution although nothing was compared: %v", c)
		}
		if detail, _ := c["detail"].(string); !strings.Contains(detail, "nothing was compared") {
			t.Fatalf("registration detail = %q, want it to say nothing was compared", detail)
		}
	}
}
