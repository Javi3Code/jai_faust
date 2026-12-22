package main

// job command tests (v5 provisioning W4b of odd/tasks/faust-v5-provisioning.md,
// S1-S5): `jai_faust job <id>` is the grant-gated on-demand run of one declared job.
//
// The rules pinned here (J1/J2 of the W4b delegation):
//   - resolve the declared jobs[].id == <id>; an unknown id or an invalid
//     manifest is exit 2 (invalid configuration), never a silent no-op;
//   - the jobs/<id> capability grant gates BEFORE any side effect: absent,
//     stale or expired grant exits 5 with no spawn, no pidfile, no state-dir
//     write and no runnable grant text in next (S28.1);
//   - the declared cmd runs verbatim via sh -c (invariant 11) in the declared
//     cwd with the whitelisted env; the depends_on closure runs first, in
//     dependency order, on demand — no scheduler, no resident process;
//   - pidfile + command fingerprint idempotency (the up/launch precedent): a
//     second run with a matching fingerprint is a no-op exit 0 that spawns
//     nothing; a changed declaration is refused (exit 5) until re-granted;
//   - spawn failure exits 4; --dry-run renders the job commands with no spawn,
//     no state-dir write and no network, exit 0, and needs no grant;
//   - --json is one JSON document with meta.exit_code mirroring the exit code.
//
// J3/J4 pins: the served command tree carries launch and job, and the plan
// capability rows for jobs state the jai_faust job invocation.
//
// Hermetic: every test gets its own HOME, config dir, state dir and repo temp
// dir. Real processes are spawned only through the manifest's own cmd strings
// (sh exists per invariant 11); pid liveness is verified with kill -0.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// jobManifest builds a manifest declaring two jobs: lint (a long-running
// marker writer) and test (which copies lint's marker, proving it ran after
// lint — the depends_on order). outDir is where the markers land.
func jobManifest(t *testing.T, outDir string) string {
	t.Helper()
	return fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust job tests.
path: "."
jobs:
  - id: lint
    cmd: echo lint > %s/lint.txt; sleep 60
    cwd: "."
    env:
      MODE: test
  - id: test
    cmd: cp %s/lint.txt %s/test.txt
    cwd: "."
    depends_on: [lint]
`, outDir, outDir, outDir)
}

// jobRepo builds the fixture repo with the job manifest.
func jobRepo(t *testing.T, outDir string) string {
	t.Helper()
	return fixtureRepo(t, jobManifest(t, outDir))
}

// jobStateFiles lists the files under <state>/jobs (the job state dir).
func jobStateFiles(t *testing.T, env []string) []string {
	t.Helper()
	dir := filepath.Join(stateDirOf(env), "jobs")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// jobRanRows pulls data.ran out of a job envelope.
func jobRanRows(t *testing.T, r runResult) []map[string]any {
	t.Helper()
	data := envelopeData(t, r)
	rows, _ := data["ran"].([]any)
	var out []map[string]any
	for _, row := range rows {
		m, _ := row.(map[string]any)
		out = append(out, m)
	}
	return out
}

// ---- J1: a granted job run spawns the cmd, writes pidfile -----------------

func TestJobGrantedRunsCmdWritesPidfile(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "job", "lint", "--json")
	if r.exit != 0 {
		t.Fatalf("job lint exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["job"] != "lint" {
		t.Fatalf("data.job = %v, want lint", data["job"])
	}
	if data["action"] != "started" {
		t.Fatalf("data.action = %v, want started: %v", data["action"], data)
	}
	if data["changed"] != true {
		t.Fatalf("data.changed must be true on a fresh run: %v", data)
	}
	pid := data["pid"].(float64)
	if pid <= 0 {
		t.Fatalf("pid must be > 0: %v", data)
	}
	if !pidAlive(int(pid)) {
		t.Fatalf("process %d not alive after job run", int(pid))
	}
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// The child actually ran: the marker file exists (the cmd ran via sh -c).
	waitFor(t, func() bool { return fileExists(filepath.Join(out, "lint.txt")) }, "job cmd must run (marker file)")

	// The pidfile lives under <state>/jobs.
	files := jobStateFiles(t, env)
	pidCount := 0
	for _, f := range files {
		if strings.HasSuffix(f, ".pid") {
			pidCount++
		}
	}
	if pidCount != 1 {
		t.Fatalf("expected exactly 1 pidfile, got %v", files)
	}

	// data.ran carries the single job with its declared cmd.
	ran := jobRanRows(t, r)
	if len(ran) != 1 || ran[0]["id"] != "lint" || ran[0]["action"] != "started" {
		t.Fatalf("data.ran wrong: %v", ran)
	}
	if cmd, _ := ran[0]["cmd"].(string); !strings.Contains(cmd, "lint.txt") {
		t.Fatalf("data.ran[0].cmd must carry the declared cmd: %v", ran[0])
	}
}

// ---- J1: the declared cwd and env reach the child -------------------------

func TestJobRunsInDeclaredCwdWithEnv(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	// The job writes the value of its declared env var and its cwd into files
	// under a declared subdirectory, proving cwd and env reach the child.
	manifest := fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: job cwd/env proof.
path: "."
jobs:
  - id: probe
    cmd: pwd > %s/cwd.txt; echo $MODE > %s/mode.txt
    cwd: sub
    env:
      MODE: jobtest
`, out, out)
	repo := fixtureRepo(t, manifest)
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "job", "probe", "--json")
	if r.exit != 0 {
		t.Fatalf("job probe exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	pid := envelopeData(t, r)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	waitFor(t, func() bool {
		return fileExists(filepath.Join(out, "cwd.txt")) && fileExists(filepath.Join(out, "mode.txt"))
	}, "job cmd must run in the declared cwd with the declared env")
	cwdRaw, err := os.ReadFile(filepath.Join(out, "cwd.txt"))
	if err != nil {
		t.Fatal(err)
	}
	// pwd reports the resolved cwd: the declared "sub" under the repo root.
	if !strings.HasSuffix(strings.TrimSpace(string(cwdRaw)), string(filepath.Join("sub"))) &&
		!strings.Contains(string(cwdRaw), "sub") {
		t.Fatalf("cwd.txt = %q, want the declared sub directory", cwdRaw)
	}
	modeRaw, err := os.ReadFile(filepath.Join(out, "mode.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(modeRaw)) != "jobtest" {
		t.Fatalf("mode.txt = %q, want jobtest (the declared env)", modeRaw)
	}
}

// ---- J1: unknown job id is exit 2, never a silent no-op -------------------

func TestJobUnknownIDExit2(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "job", "nosuch", "--json")
	if r.exit != 2 {
		t.Fatalf("job nosuch exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 2 {
		t.Fatalf("meta.exit_code must mirror 2: %v", envDoc["meta"])
	}
	if fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("unknown job must not spawn anything")
	}
}

func TestJobMissingIDExit1(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "job", "--json")
	if r.exit != 1 {
		t.Fatalf("job without id exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
	}
}

func TestJobTooManyArgsExit1(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "job", "lint", "extra", "--json")
	if r.exit != 1 {
		t.Fatalf("job with extra args exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- grant gate: absent grant exits 5 with no side effect -----------------

func TestJobAbsentGrantExit5NoSideEffects(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	// No grant: the jobs/lint capability is not granted.

	r := runIn(t, bin, repo, env, "job", "lint", "--json")
	if r.exit != 5 {
		t.Fatalf("job without grant exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v", err)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "jobs/lint") {
		t.Fatalf("refusal must name jobs/lint: %q", msg)
	}
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 5 {
		t.Fatalf("meta.exit_code must mirror 5: %v", envDoc["meta"])
	}
	// S28.1: next carries an ask-the-human entry with NO runnable command.
	next, _ := envDoc["next"].([]any)
	if len(next) == 0 {
		t.Fatalf("next must carry the ask-the-human entry: %v", envDoc["next"])
	}
	for _, n := range next {
		row, _ := n.(map[string]any)
		if row["command"] != nil {
			t.Fatalf("a refusal must not hand a runnable grant command in next: %v", row)
		}
		if row["by"] != "user" {
			t.Fatalf("next entry must be by user: %v", row)
		}
	}
	// No child process, no pidfile, no state-dir write.
	waitFor(t, func() bool { return !fileExists(filepath.Join(out, "lint.txt")) }, "marker must stay absent")
	if fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("job must NOT run without a grant")
	}
	if files := jobStateFiles(t, env); len(files) != 0 {
		t.Fatalf("absent grant must write no pidfile and no state, got %v", files)
	}
}

// ---- grant gate: an expired grant exits 5 grant_expired -------------------

func TestJobExpiredGrantExit5(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	g := runIn(t, bin, repo, env, "grant", "--allow", "jobs/lint", "--expires-in", "1ns", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow jobs/lint exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	r := runIn(t, bin, repo, env, "job", "lint", "--json")
	if r.exit != 5 {
		t.Fatalf("job with expired grant exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "grant_expired" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "jobs/lint") {
		t.Fatalf("grant_expired message %q does not name jobs/lint", msg)
	}
	if fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("job must NOT run with an expired grant")
	}
	if files := jobStateFiles(t, env); len(files) != 0 {
		t.Fatalf("expired grant must write no state, got %v", files)
	}
}

// ---- J1: --dry-run renders the commands, spawns nothing, needs no grant ---

func TestJobDryRunSpawnsNothingAndWritesNothing(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "job", "lint", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run job exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["dry_run"] != true {
		t.Fatalf("data.dry_run must be true: %v", data)
	}
	if data["action"] != "would_start" {
		t.Fatalf("dry-run action = %v, want would_start: %v", data["action"], data)
	}
	if data["changed"] != false {
		t.Fatalf("dry-run changed must be false: %v", data)
	}
	// The declared cmd is rendered (no spawn).
	ran := jobRanRows(t, r)
	if len(ran) != 1 || ran[0]["action"] != "would_start" {
		t.Fatalf("dry-run data.ran wrong: %v", ran)
	}
	if cmd, _ := ran[0]["cmd"].(string); !strings.Contains(cmd, "lint.txt") {
		t.Fatalf("dry-run must render the declared job cmd: %v", ran[0])
	}
	// No spawn, no pidfile, no state-dir write.
	if fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("dry-run must NOT spawn the job")
	}
	if files := jobStateFiles(t, env); len(files) != 0 {
		t.Fatalf("dry-run must write no state, got %v", files)
	}
}

func TestJobDryRunNeedsNoGrant(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	// No grant: --dry-run still renders (it needs no grant, the up precedent).

	r := runIn(t, bin, repo, env, "job", "lint", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run without grant exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	if data["dry_run"] != true || data["action"] != "would_start" {
		t.Fatalf("dry-run data wrong: %v", data)
	}
	if fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("dry-run must NOT spawn the job")
	}
	if files := jobStateFiles(t, env); len(files) != 0 {
		t.Fatalf("dry-run must write nothing, got %v", files)
	}
}

func TestJobDryRunTextRendersCmd(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "job", "lint", "--dry-run")
	if r.exit != 0 {
		t.Fatalf("dry-run text exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "would_start") {
		t.Fatalf("dry-run text must say would_start: %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "lint.txt") {
		t.Fatalf("dry-run text must render the declared cmd: %q", r.stdout)
	}
	if fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("dry-run must NOT spawn the job")
	}
}

// ---- J2: depends_on closure runs first, in dependency order ---------------

func TestJobDependsOnRunsClosureInOrder(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	// `jai_faust job test`: the closure is [lint, test] — lint (the dependency)
	// runs first, test copies lint's marker, so test.txt exists only if lint
	// ran before test.
	r := runIn(t, bin, repo, env, "job", "test", "--json")
	if r.exit != 0 {
		t.Fatalf("job test exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	ran := jobRanRows(t, r)
	if len(ran) != 2 {
		t.Fatalf("data.ran must carry the whole closure, got %v", ran)
	}
	if ran[0]["id"] != "lint" || ran[1]["id"] != "test" {
		t.Fatalf("closure order must be dependencies first [lint test], got %v %v", ran[0], ran[1])
	}
	if ran[0]["dependency"] != true {
		t.Fatalf("lint ran as a dependency: %v", ran[0])
	}
	if _, present := ran[1]["dependency"]; present {
		t.Fatalf("the requested job must not be marked a dependency: %v", ran[1])
	}
	// lint ran first: its marker existed when test's cmd ran (cp succeeded).
	waitFor(t, func() bool { return fileExists(filepath.Join(out, "test.txt")) }, "test.txt proves lint ran before test")
	if !fileExists(filepath.Join(out, "lint.txt")) {
		t.Fatal("lint.txt must exist")
	}
	// Both pids alive (lint sleeps; test's cp finished but the pidfile is the
	// handle until it is reaped — check the requested job's pid only).
	pid := envelopeData(t, r)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })
}

// ---- J2: a missing dependency grant refuses the whole closure -------------

func TestJobDepGrantMissingRefusesWholeClosure(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	// Grant only the requested job, not its dependency.
	g := runIn(t, bin, repo, env, "grant", "--allow", "jobs/test", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow jobs/test exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	r := runIn(t, bin, repo, env, "job", "test", "--json")
	if r.exit != 5 {
		t.Fatalf("job test with ungranted dependency exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "jobs/lint") {
		t.Fatalf("refusal must name the ungranted dependency jobs/lint: %q", msg)
	}
	// No side effect at all: neither job ran, no pidfile, no state.
	if fileExists(filepath.Join(out, "lint.txt")) || fileExists(filepath.Join(out, "test.txt")) {
		t.Fatal("an ungranted closure must run nothing")
	}
	if files := jobStateFiles(t, env); len(files) != 0 {
		t.Fatalf("refused closure must write no state, got %v", files)
	}
}

// ---- J2: idempotency — a second run with a matching fingerprint is a no-op

func TestJobTwiceIsNoOpWhileRunning(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	first := runIn(t, bin, repo, env, "job", "lint", "--json")
	if first.exit != 0 {
		t.Fatalf("first job exit = %d (stdout: %q)", first.exit, first.stdout)
	}
	pid1 := envelopeData(t, first)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })

	second := runIn(t, bin, repo, env, "job", "lint", "--json")
	if second.exit != 0 {
		t.Fatalf("second job exit = %d, want 0 (stdout: %q)", second.exit, second.stdout)
	}
	data := envelopeData(t, second)
	if data["action"] != "already_running" {
		t.Fatalf("second job action = %v, want already_running: %v", data["action"], data)
	}
	if data["changed"] != false {
		t.Fatalf("second job changed must be false: %v", data)
	}
	if data["pid"].(float64) != pid1 {
		t.Fatalf("second job pid = %v, want the same pid %v", data["pid"], pid1)
	}
	// Still exactly one pidfile: nothing was spawned a second time.
	pidCount := 0
	for _, f := range jobStateFiles(t, env) {
		if strings.HasSuffix(f, ".pid") {
			pidCount++
		}
	}
	if pidCount != 1 {
		t.Fatalf("expected 1 pidfile after two runs, got %d: %v", pidCount, jobStateFiles(t, env))
	}
}

// ---- J2: a changed declaration is refused (exit 5) until re-granted -------

func TestJobChangedDeclarationRefusedUntilRegranted(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	first := runIn(t, bin, repo, env, "job", "lint", "--json")
	if first.exit != 0 {
		t.Fatalf("first job exit = %d (stdout: %q)", first.exit, first.stdout)
	}
	pid1 := envelopeData(t, first)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })

	// Change the job command: the jobs/lint fingerprint changes, so the
	// existing grant no longer matches and the run is refused (fail-closed).
	changed := strings.Replace(jobManifest(t, out), "echo lint >", "echo CHANGED >", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "job", "lint", "--json")
	if r.exit != 5 {
		t.Fatalf("job after cmd change exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	// The old child is untouched (not signalled): still alive.
	if !pidAlive(int(pid1)) {
		t.Fatalf("the running job %d must NOT be signalled on a declaration change", int(pid1))
	}
}

// ---- spawn failure exits 4 (a cwd that cannot be entered) -----------------

func TestJobSpawnFailureExit4(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: job whose cwd cannot be entered.
path: "."
jobs:
  - id: lost
    cmd: echo lost
    cwd: no-such-dir
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "job", "lost", "--json")
	if r.exit != 4 {
		t.Fatalf("job with bad cwd exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	// No pidfile left behind.
	if files := jobStateFiles(t, env); len(files) != 0 {
		t.Fatalf("failed job must leave no pidfile, got %v", files)
	}
}

// ---- J1: --json meta.exit_code mirrors the exit code ----------------------

func TestJobJSONMetaExitCodeMirrors(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	// Absent grant: exit 5, meta.exit_code 5.
	r := runIn(t, bin, repo, env, "job", "lint", "--json")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5", r.exit)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != float64(r.exit) {
		t.Fatalf("meta.exit_code %v must mirror exit %d", meta["exit_code"], r.exit)
	}
}

// ---- J3: the served command tree carries launch and job -------------------

func TestSchemaServesLaunchAndJobCommands(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	env := requireEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	byName := map[string]map[string]any{}
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if cm == nil {
			continue
		}
		name, _ := cm["name"].(string)
		byName[name] = cm
	}
	launch, ok := byName["launch"]
	if !ok {
		t.Fatalf("the served command tree must carry launch (the real CLI surface): %v", commands)
	}
	if launch["class"] != "write" {
		t.Fatalf("launch class = %v, want write", launch["class"])
	}
	job, ok := byName["job"]
	if !ok {
		t.Fatalf("the served command tree must carry job (the real CLI surface): %v", commands)
	}
	if job["class"] != "write" {
		t.Fatalf("job class = %v, want write", job["class"])
	}
	jobFlags, _ := job["flags"].([]any)
	flagSet := map[string]bool{}
	for _, fl := range jobFlags {
		s, _ := fl.(string)
		flagSet[s] = true
	}
	if !flagSet["--json"] || !flagSet["--dry-run"] {
		t.Fatalf("job flags must include --json and --dry-run: %v", jobFlags)
	}
}

// ---- J4: the plan capability rows for jobs state the jai_faust job invocation --

func TestPlanJobsCapabilitySummaryAndHow(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	// Ungranted: the jobs/lint row carries the jobs summary (not the generic
	// "never loads or invokes" fallback) and no how.
	r := runIn(t, bin, repo, env, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	var lintRow map[string]any
	for _, c := range caps {
		row, _ := c.(map[string]any)
		if row["id"] == "jobs/lint" {
			lintRow = row
		}
	}
	if lintRow == nil {
		t.Fatalf("jobs/lint capability missing: %v", caps)
	}
	summary, _ := lintRow["summary"].(string)
	if !strings.Contains(summary, "jai_faust job") {
		t.Fatalf("jobs summary must name the jai_faust job invocation, got %q", summary)
	}
	if strings.Contains(summary, "never loads or invokes") {
		t.Fatalf("jobs must not keep the generic declaration fallback: %q", summary)
	}
	if _, present := lintRow["how"]; present {
		t.Fatalf("an ungranted capability must carry no how: %v", lintRow)
	}

	// Granted: the row carries how = "jai_faust job lint".
	g := runIn(t, bin, repo, env, "grant", "--allow", "jobs/lint", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow jobs/lint exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	r2 := runIn(t, bin, repo, env, "plan", "--json")
	if r2.exit != 0 {
		t.Fatalf("plan exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	data2 := envelopeData(t, r2)
	caps2, _ := data2["capabilities"].([]any)
	var lintRow2 map[string]any
	for _, c := range caps2 {
		row, _ := c.(map[string]any)
		if row["id"] == "jobs/lint" {
			lintRow2 = row
		}
	}
	if lintRow2 == nil {
		t.Fatalf("jobs/lint capability missing after grant: %v", caps2)
	}
	if lintRow2["status"] != "granted" {
		t.Fatalf("jobs/lint status = %v, want granted", lintRow2["status"])
	}
	if how, _ := lintRow2["how"].(string); how != "jai_faust job lint" {
		t.Fatalf("granted jobs how = %q, want %q", how, "jai_faust job lint")
	}
}

// ---- PRESERVE: job owns no flags of its siblings --------------------------

func TestJobTaskFlagRejected(t *testing.T) {
	bin := faustBin(t)
	out := t.TempDir()
	repo := jobRepo(t, out)
	env := runtimeEnv(t)

	// --task belongs to show/plan/launch alone: job refuses it (exit 1).
	r := runIn(t, bin, repo, env, "job", "lint", "--task", "x", "--json")
	if r.exit != 1 {
		t.Fatalf("job --task exit = %d, want 1 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

func TestPlanCapabilitySummaryAgentsUnchanged(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: plan summary preserve test.
path: "."
tooling:
  agents:
    - name: worker
      cmd: echo hi
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	var row map[string]any
	for _, c := range caps {
		m, _ := c.(map[string]any)
		if m["id"] == "agents/worker" {
			row = m
		}
	}
	if row == nil {
		t.Fatalf("agents/worker capability missing: %v", caps)
	}
	summary, _ := row["summary"].(string)
	if !strings.Contains(summary, "jai_faust launch") {
		t.Fatalf("agents summary must still name jai_faust launch: %q", summary)
	}
}
