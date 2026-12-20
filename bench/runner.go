package bench

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Executor is the injected per-run execution (SPEC §12.1): whatever agent
// command the runner invokes, executed harmlessly inside the disposable
// copy of the candidate repo and its artifact directory. Writing the four
// artifact files is the agent command's job (the wrapper contract).
type Executor func(ctx context.Context, arm Arm, copyDir, artifactDir string) error

// Environment names passed to the agent command by AgentEnv. The wrapper
// contract reads these instead of inventing paths.
const (
	envArtifacts    = "BENCH_ARTIFACTS"
	envArm          = "BENCH_ARM"
	envRepo         = "BENCH_REPO"
	envFlow         = "BENCH_FLOW"
	envBuildCmd     = "BENCH_BUILD_CMD"
	envTestCmd      = "BENCH_TEST_CMD"
	envBudgetTokens = "BENCH_BUDGET_TOKENS"
	envBudgetWallMS = "BENCH_BUDGET_WALL_MS"
	envModel        = "BENCH_MODEL"
	envHarness      = "BENCH_HARNESS"
	envPrompt       = "BENCH_PROMPT"
	// envSkills carries the flow's explicit skill paths as a JSON array of
	// strings (the same bytes for both arms). The wrapper turns each entry
	// into one --skill <path>; a flow with no skills field passes nothing.
	envSkills = "BENCH_SKILLS"
	// envServiceExpectStatus carries the flow's expected readiness
	// statuses (comma-joined): the wrapper's sampler needs them to compute
	// ever_expected, and both arms must get the same set.
	envServiceExpectStatus = "BENCH_SERVICE_EXPECT_STATUS"
	// envGrants is the grants file the agent's jai_faust commands read. The batch
	// sets it to the file it pre-granted into, so the grant the agent finds is
	// the batch's — never whatever happens to be in the machine's default
	// grants file — and so a run can state which file it was measured against.
	// The value is the file path, identical for both arms.
	envGrants = "FAUST_GRANTS"
	// envPathPrepend carries the directory that makes `jai_faust` resolvable
	// to the agent command (bench run --jai_faust-bin). The value is always
	// the directory itself, never the binary's file path, and it is
	// child-facing only: the wrapper never reads it. It is a separate
	// variable, not a PATH rewrite: the runner builds the child's PATH
	// from it, so the env contract itself stays arm-identical.
	envPathPrepend = "BENCH_PATH_PREPEND"
)

// PreGrantFunc is the injected machine-owner pre-grant: the batch runs it in
// the copy BEFORE the agent, identically for both arms, and records what it did.
// It returns the record, or an error that aborts the batch — a copy that needs a
// grant and could not be given one must never be measured as if the agent could
// have used the instrument.
type PreGrantFunc func(ctx context.Context, arm Arm, copyDir, artifactDir string) (PreGrantRecord, error)

// RunRecord captures where one arm execution landed. CopyDir is recorded
// before cleanup so diagnostics can name it. Err is the executor failure
// of this execution, if any: the failure belongs to the run's outcome and
// the other executions still happen (R4-002). FaustBin is the validated
// --jai_faust-bin path the batch exposed to the agent (empty when the flag
// was not given), so a result can state the tool it ran against (SPEC
// §12.4). Harness is the --harness label of the batch (empty when the flag
// was not given: the wrapper then records its own harness identity), so the
// runner's own record names the harness the run was measured under.
// Identity is the commit sha of the single pristine commit the
// disposable copy was given (empty when the flow does not need one): it is
// the identity every base comparison of that run resolves against.
type RunRecord struct {
	Flow        string
	Arm         Arm
	Run         string
	ArtifactDir string
	CopyDir     string
	FaustBin    string
	Harness     string
	Identity    string
	// GrantsPath is the machine grants file the batch pre-granted into and
	// pointed the agent at (empty when the flow needs no pre-grant).
	GrantsPath string
	// PreGrant is what the pre-grant did in this copy (nil when the flow needs
	// none): the record a reader can follow from the run to the grants file.
	PreGrant *PreGrantRecord
	Err      error
}

// Runner executes the two-arm loop of SPEC §12.1 for one flow: each run
// executes both arms, with the arm order alternating per run index so
// within-session learning effects are not confounded, and every arm
// receives the same budget (the caller passes one budget to the executor
// it injects, never per-arm budgets). Each arm copies its own candidate
// tree: the two candidates must be identical except for jai_faust.yml and the
// AGENTS.md block, the exact contrast the comparison measures. RunAll
// resolves Out to an absolute path before executing: the artifact
// directories handed to the agent are always absolute, so nothing an
// agent writes can disappear with the disposable copy.
type Runner struct {
	Flow           Flow
	Runs           int
	CandidateFaust string
	CandidateProse string
	Out            string
	Exec           Executor
	// FaustBin is the jai_faust binary the batch makes available to the
	// agent under that exact name on its PATH (bench run --jai_faust-bin).
	// Empty means the flag was not given. It is validated at batch start
	// (absolute, executable regular file) and never refreshed at run
	// time: the binary the caller built is the one used.
	FaustBin string
	// Harness is the --harness label of the batch (bench run --harness):
	// it reaches every arm through BENCH_HARNESS and is recorded in the
	// runner's run metadata. Empty means the flag was not given and the
	// wrapper records its own harness identity — the default is unchanged.
	Harness string
	// GitBin is the git executable used to give an identity-needing copy
	// its single pristine commit (empty means "git" from PATH). It exists
	// so tests can prove the loud failure of a batch whose copies cannot
	// carry an identity; a real measurement never sets it.
	GitBin string
	// gitBinPath is GitBin resolved once at batch start (absolute when the
	// toolshed provides one), so every copy of the batch runs the same
	// executable.
	gitBinPath string
	// PreGrant is the machine-owner pre-grant of the flow's declared checks,
	// run in each copy before the agent. Nil means the batch was not given one;
	// a flow that needs one is then refused rather than measured without it.
	PreGrant PreGrantFunc
	// GrantsPath is the machine grants file the pre-grant writes to and the
	// agent reads (FAUST_GRANTS). Empty means <out>/grants.yml; the path is
	// always outside every disposable copy and identical for both arms.
	GrantsPath string
	// grantsPath is GrantsPath resolved once at batch start.
	grantsPath string
}

// RunAll performs every run in order and returns where each arm execution
// landed. An executor failure is that execution's outcome: it is recorded
// in the returned record, the batch keeps going, and the aggregated error
// names the failed run and arm so the caller decides the exit code
// (R4-002: partial results are never lost). Errors before an execution
// starts (configuration, unverifiable candidates) still abort.
func (r *Runner) RunAll(ctx context.Context) ([]RunRecord, error) {
	if r.Exec == nil {
		return nil, fmt.Errorf("bench: Runner.Exec is nil: no injected per-run execution")
	}
	if r.Runs < 1 {
		return nil, fmt.Errorf("bench: Runner.Runs = %d, want at least 1", r.Runs)
	}
	// A flow whose checks are decided by a base comparison needs a git
	// identity in every disposable copy. Prove git is available BEFORE any
	// copy exists: a batch whose copies cannot carry an identity measures
	// nothing, and scoring an incomparable arm as if it had compared would be
	// a lie. This is the loud failure, not a silent fallback.
	if r.Flow.NeedsIdentity() {
		gitBin := r.GitBin
		if gitBin == "" {
			gitBin = "git"
		}
		resolved, err := exec.LookPath(gitBin)
		if err != nil {
			return nil, fmt.Errorf("bench: flow %q needs a git identity in each disposable copy, but git is not available (%v): no run was executed", r.Flow.Flow, err)
		}
		r.gitBinPath = resolved
	}
	// Validate the jai_faust binary once, here, before any execution: a bad
	// path fails the whole batch with the reason named, never a silent
	// fallback to whatever jai_faust happens to be on the machine.
	if r.FaustBin != "" {
		resolved, err := validateFaustBin(r.FaustBin)
		if err != nil {
			return nil, err
		}
		r.FaustBin = resolved
	}
	// The artifact directories must survive the disposable copy they are
	// used from: the agent's cwd is the copy, so a relative path resolves
	// inside it and is deleted with it. Resolve the output tree once, here
	// where every run directory is computed, never at the env edge.
	absOut, err := filepath.Abs(r.Out)
	if err != nil {
		return nil, fmt.Errorf("bench: output tree %s: %w", r.Out, err)
	}
	r.Out = absOut
	// A flow whose instrument refuses to run without a machine grant needs the
	// batch to have provided one. Refuse the batch when it did not: measuring
	// the grant gate instead of the agent is exactly the defect this step
	// removes, and a silent fallback would blame the agent for it.
	if r.Flow.NeedsMachinePreGrant() {
		if r.PreGrant == nil {
			return nil, fmt.Errorf("bench: flow %q needs the machine pre-grant of its declared checks (the instrument refuses to run without one), but the batch was given no pre-grant: no run was executed", r.Flow.Flow)
		}
		grants := r.GrantsPath
		if grants == "" {
			grants = filepath.Join(absOut, preGrantFileName)
		}
		if !filepath.IsAbs(grants) {
			return nil, fmt.Errorf("bench: grants file %q is not an absolute path: it must live outside every disposable copy", grants)
		}
		r.grantsPath = filepath.Clean(grants)
	}
	candidates := map[Arm]string{ArmFaust: r.CandidateFaust, ArmProse: r.CandidateProse}
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		candidate := candidates[arm]
		if candidate == "" {
			return nil, fmt.Errorf("bench: no candidate repo for the %s arm", arm)
		}
		info, err := os.Stat(candidate)
		if err != nil {
			return nil, fmt.Errorf("bench: candidate for the %s arm %s: %w", arm, candidate, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("bench: candidate for the %s arm %s is not a directory", arm, candidate)
		}
	}
	var records []RunRecord
	var failures []string
	for run := 1; run <= r.Runs; run++ {
		label := fmt.Sprintf("%02d", run)
		for _, arm := range armOrder(run) {
			rec, err := r.runOne(ctx, arm, candidates[arm], label)
			if err != nil {
				return records, fmt.Errorf("bench: run %s arm %s: %w", label, arm, err)
			}
			records = append(records, rec)
			if rec.Err != nil {
				failures = append(failures, strings.TrimPrefix(rec.Err.Error(), "bench: "))
			}
		}
	}
	if len(failures) > 0 {
		return records, fmt.Errorf("bench: %d of %d run executions failed:\n  %s",
			len(failures), len(records), strings.Join(failures, "\n  "))
	}
	return records, nil
}

// runOne prepares the disposable copy and the artifact directory for one
// arm execution, invokes the executor and removes the copy afterwards.
// An executor error is recorded as the record's Err (R4-002), so a
// transient agent failure cannot discard the batch.
func (r *Runner) runOne(ctx context.Context, arm Arm, candidate, label string) (RunRecord, error) {
	artifactDir := filepath.Join(r.Out, r.Flow.Flow, string(arm), label)
	isEmpty, err := ensureFreshDir(artifactDir)
	if err != nil {
		return RunRecord{}, err
	}
	if !isEmpty {
		return RunRecord{}, fmt.Errorf("artifact directory %s already has content; remove it before rerunning", artifactDir)
	}
	copyDir, err := os.MkdirTemp("", "jai_faust-bench-repo-")
	if err != nil {
		return RunRecord{}, fmt.Errorf("disposable copy dir: %w", err)
	}
	defer os.RemoveAll(copyDir)
	if err := copyTree(candidate, copyDir); err != nil {
		return RunRecord{}, fmt.Errorf("copy %s into %s: %w", candidate, copyDir, err)
	}
	rec := RunRecord{
		Flow:        r.Flow.Flow,
		Arm:         arm,
		Run:         label,
		ArtifactDir: artifactDir,
		CopyDir:     copyDir,
		FaustBin:    r.FaustBin,
		Harness:     r.Harness,
	}
	// The copy is committed before the agent starts, for a flow whose checks
	// need a tree identity: one commit of the pristine candidate tree, the
	// same treatment for both arms. A failure here aborts the batch — an arm
	// without an identity would measure nothing and could only report
	// "incomparable".
	if r.Flow.NeedsIdentity() {
		sha, err := initIdentityRepo(copyDir, r.gitBinPath)
		if err != nil {
			return RunRecord{}, fmt.Errorf("the disposable copy of the %s arm cannot be given the git identity flow %q needs: %w", arm, r.Flow.Flow, err)
		}
		rec.Identity = sha
	}
	// The machine-owner pre-grant, before the agent: the same binary, the same
	// grants file and the same environment for both arms, so neither arm gets a
	// toolbox the other lacks. A copy that needs the grant and cannot have it
	// aborts the batch — the agent must never be measured against an instrument
	// that answers exit 5.
	if r.Flow.NeedsMachinePreGrant() {
		rec.GrantsPath = r.grantsPath
		pg, err := r.PreGrant(ctx, arm, copyDir, artifactDir)
		if err != nil {
			return RunRecord{}, fmt.Errorf("the machine pre-grant of flow %q failed in the %s copy: %w", r.Flow.Flow, arm, err)
		}
		rec.PreGrant = &pg
		if err := writePreGrant(artifactDir, pg); err != nil {
			return RunRecord{}, fmt.Errorf("record the machine pre-grant of the %s copy: %w", arm, err)
		}
	}
	execErr := r.Exec(ctx, arm, copyDir, artifactDir)

	// The task probe runs on the world AFTER the agent and BEFORE the copy is
	// removed: the target package's tests on the tree the agent left behind,
	// identically for both arms. It is the record task_test_passes is decided
	// by, so a transcript that hides the target package behind a composed
	// check, or that never names it at all, no longer decides the check.
	if argv, ok := r.Flow.TaskProbeCommand(); ok {
		probe := runTaskProbe(ctx, copyDir, r.Flow.TaskPackage, argv)
		if werr := writeTaskProbe(artifactDir, probe); werr != nil && execErr == nil {
			execErr = fmt.Errorf("record the task probe: %w", werr)
		}
	}

	if execErr != nil {
		rec.Err = fmt.Errorf("bench: run %s arm %s: %w", label, arm, execErr)
		// The runner's own verdict travels with the tree: a tree scored later
		// must not turn a failed execution into a clean row of zeros (R4-002
		// keeps the other executions, it never blesses this one).
		if werr := writeRunFailure(artifactDir, execErr.Error()); werr != nil {
			rec.Err = fmt.Errorf("%w; also failed to record the run failure: %v", rec.Err, werr)
		}
	}
	return rec, nil
}

// taskProbeTimeout bounds the post-run probe: the small fixtures need a second,
// and a hung probe must not hold a run forever.
const taskProbeTimeout = 5 * time.Minute

// preGrantFileName is the batch's machine grants file when the caller does not
// name one: it sits at the root of the output tree, next to (never inside) the
// artifact trees and the disposable copies, so a reader of the evidence can open
// exactly the file the runs were measured against.
const preGrantFileName = "grants.yml"

// preGrantTimeout bounds the grant command: it writes one file and touches
// nothing else.
const preGrantTimeout = 2 * time.Minute

// FaustPreGrant returns the PreGrantFunc the CLI wires for a flow that needs a
// machine pre-grant. It runs the batch's own jai_faust binary (`grant --all`) in the
// copy under the agent's exact environment plus FAUST_GRANTS, so the grant and
// the agent see one world and the grant is identical for both arms.
//
// Outcomes: exit 0 is a granted copy (written, or already present); exit 3 in a
// copy that declares no jai_faust.yml is "nothing to grant here" and is recorded,
// not failed (the prose arm has no manifest, and that asymmetry is the
// contrast, not an unfair environment). Any other outcome in a copy that DOES
// declare a manifest aborts the batch: a copy whose instrument cannot run must
// not be measured.
func FaustPreGrant(flow Flow, budgetTokens, budgetWallMS int64, model, harness, faustBin, grantsPath string) PreGrantFunc {
	binDir := filepath.Dir(faustBin)
	return func(ctx context.Context, arm Arm, copyDir, artifactDir string) (PreGrantRecord, error) {
		rec := PreGrantRecord{
			GrantsPath: grantsPath,
			FaustBin:   faustBin,
			Argv:       "jai_faust grant --all",
			Exit:       -1,
			Manifest:   manifestPresent(copyDir),
		}
		grantCtx, cancel := context.WithTimeout(ctx, preGrantTimeout)
		defer cancel()
		cmd := exec.CommandContext(grantCtx, faustBin, "grant", "--all")
		cmd.Dir = copyDir
		// The agent's own environment, plus this batch's grants file. Both arms
		// get the identical recipe; only the repository content differs.
		env := AgentEnv(flow, arm, copyDir, artifactDir, budgetTokens, budgetWallMS, model, harness, binDir)
		env = append(env, envGrants+"="+grantsPath)
		cmd.Env = prependPath(append(os.Environ(), env...), binDir)
		out, err := cmd.CombinedOutput()
		rec.Output = tailText(strings.TrimSpace(string(out)), 400)
		switch {
		case err == nil:
			rec.Exit = 0
		default:
			if exitErr, ok := err.(*exec.ExitError); ok {
				rec.Exit = exitErr.ExitCode()
			}
		}
		if rec.Exit == 0 {
			return rec, nil
		}
		if !rec.Manifest && rec.Exit == 3 {
			// The copy declares nothing to grant: a fact about that arm, not a
			// failure of the batch.
			return rec, nil
		}
		return rec, fmt.Errorf("%s in %s exited %d: %s", rec.Argv, copyDir, rec.Exit, rec.Output)
	}
}

// tailText returns the last n bytes of s (truncated at a byte boundary), so a
// long diagnostic keeps its ending. An empty limit or a short string returns s.
func tailText(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return "..." + s[len(s)-n:]
}

// manifestPresent reports whether the copy declares jai_faust.yml at all, at the
// product's default location. It is recorded next to the grant so a reader can
// tell "granted" from "there was nothing to grant here".
func manifestPresent(copyDir string) bool {
	_, err := os.Stat(filepath.Join(copyDir, manifestFileName))
	return err == nil
}

// manifestFileName is jai_faust.yml at the product's default location.
const manifestFileName = "jai_faust.yml"

// writePreGrant writes pregrant.json with the exact key set the bench's strict
// decoder reads.
func writePreGrant(artifactDir string, rec PreGrantRecord) error {
	raw, err := json.MarshalIndent(PreGrantOutput{
		GrantsPath: rec.GrantsPath,
		FaustBin:   rec.FaustBin,
		Argv:       rec.Argv,
		Exit:       rec.Exit,
		Manifest:   rec.Manifest,
		Output:     rec.Output,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", preGrantName, err)
	}
	path := filepath.Join(artifactDir, preGrantName)
	if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// runTaskProbe runs the task package's tests in the copy and records what the
// world said. A probe that cannot start is recorded with exit -1 and the
// error, never as a pass.
func runTaskProbe(ctx context.Context, copyDir, pkg, argv string) TaskProbeOutput {
	probe := TaskProbeOutput{Package: pkg, Argv: argv, Exit: -1}
	probeCtx, cancel := context.WithTimeout(ctx, taskProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, "sh", "-c", argv)
	cmd.Dir = copyDir
	cmd.Env = os.Environ()
	start := time.Now()
	err := cmd.Run()
	probe.DurationMS = time.Since(start).Milliseconds()
	switch {
	case err == nil:
		probe.Exit = 0
	default:
		if exitErr, ok := err.(*exec.ExitError); ok {
			probe.Exit = exitErr.ExitCode()
		} else {
			probe.Error = err.Error()
		}
	}
	return probe
}

// writeTaskProbe writes task_probe.json with the exact key set the bench's
// strict decoder reads.
func writeTaskProbe(artifactDir string, probe TaskProbeOutput) error {
	raw, err := json.MarshalIndent(probe, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", taskProbeName, err)
	}
	path := filepath.Join(artifactDir, taskProbeName)
	if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// writeRunFailure records the runner's verdict on a failed arm execution, so
// the failure lives in the tree the scorer reads and not only in the batch's
// console output.
func writeRunFailure(artifactDir, msg string) error {
	path := filepath.Join(artifactDir, runFailedName)
	if err := os.WriteFile(path, []byte(msg+"\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// ── the identity commit of a disposable copy ─────────────────────────────
//
// jai_faust's identity is (sha, tree_hash, diff_hash, dirty) (S17) and it is
// derived from a git commit. The disposable copy the agent works in never
// carries the candidate's own .git (copyTree refuses it, so no history or
// dirty state can be smuggled in), so a flow whose checks are decided by a
// base comparison -- the attribution flow -- would find every identity
// "incomparable" and measure nothing. The runner therefore creates the
// identity instead: one commit of the pristine candidate tree, made with a
// fixed author/committer and a fixed date, so the commit sha is a pure
// function of the candidate's content (the same fixture produces the same sha
// on every run) and both arms get exactly the same treatment.

// The fixed commit identity. Name, address and date are all constants: no
// clock, no machine, no user enters the sha.
const (
	identityCommitName  = "faust-bench"
	identityCommitEmail = "bench@jai_faust.invalid"
	identityCommitMsg   = "bench: pristine candidate tree"
	identityCommitDate  = "2000-01-01T00:00:00 +0000"
)

// gitIdentityArgs are the per-invocation settings that keep the identity
// commit independent of the machine's git configuration: an explicit user, no
// gpg signing, no line-ending translation (the tree hash must not depend on a
// host's core.autocrlf).
func gitIdentityArgs() []string {
	return []string{
		"-c", "user.name=" + identityCommitName,
		"-c", "user.email=" + identityCommitEmail,
		"-c", "commit.gpgsign=false",
		"-c", "core.autocrlf=false",
	}
}

// gitIdentityEnv is the environment the identity commit runs under: the
// machine's system and global git configuration are replaced by /dev/null, the
// author and committer (and both dates) are fixed, and git can never prompt or
// reach the network. Everything else (PATH, TMPDIR, HOME) is kept, and any
// competing GIT_* variable of those names is dropped rather than duplicated.
func gitIdentityEnv() []string {
	fixed := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_CONFIG_SYSTEM=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_AUTHOR_NAME=" + identityCommitName,
		"GIT_AUTHOR_EMAIL=" + identityCommitEmail,
		"GIT_AUTHOR_DATE=" + identityCommitDate,
		"GIT_COMMITTER_NAME=" + identityCommitName,
		"GIT_COMMITTER_EMAIL=" + identityCommitEmail,
		"GIT_COMMITTER_DATE=" + identityCommitDate,
		"LC_ALL=C",
	}
	drop := make(map[string]bool, len(fixed))
	for _, kv := range fixed {
		if i := strings.IndexByte(kv, '='); i > 0 {
			drop[kv[:i]] = true
		}
	}
	env := make([]string, 0, len(os.Environ())+len(fixed))
	for _, kv := range os.Environ() {
		if i := strings.IndexByte(kv, '='); i > 0 && drop[kv[:i]] {
			continue
		}
		env = append(env, kv)
	}
	return append(env, fixed...)
}

// runGitIdentity runs one git invocation for the identity commit inside dir
// and returns its trimmed combined output. Every rejection names the exact
// command, the directory and git's own words.
func runGitIdentity(dir, gitBin string, args ...string) (string, error) {
	full := append(gitIdentityArgs(), args...)
	cmd := exec.Command(gitBin, full...)
	cmd.Dir = dir
	cmd.Env = gitIdentityEnv()
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("%s %s in %s: %v: %s", gitBin, strings.Join(full, " "), dir, err, text)
	}
	return text, nil
}

// initIdentityRepo turns the disposable copy into a repository with exactly one
// commit of the pristine tree and returns that commit's sha. The command
// sequence is fixed and minimal:
//
//	git -c user.name=… -c user.email=… -c commit.gpgsign=false -c core.autocrlf=false \
//	    -c init.defaultBranch=main init -q
//	git -c … add -A
//	git -c … commit -q -m "bench: pristine candidate tree"
//	git -c … rev-parse HEAD
//
// with GIT_CONFIG_GLOBAL=/dev/null, GIT_CONFIG_SYSTEM=/dev/null,
// GIT_TERMINAL_PROMPT=0, fixed GIT_AUTHOR_*/GIT_COMMITTER_* name, email and
// date, and LC_ALL=C. Nothing is fetched, nothing is checked out from
// elsewhere, and the copy holds only what the candidate contains.
func initIdentityRepo(dir, gitBin string) (string, error) {
	steps := [][]string{
		{"-c", "init.defaultBranch=main", "init", "-q"},
		{"add", "-A"},
		{"commit", "-q", "-m", identityCommitMsg},
	}
	for _, args := range steps {
		if _, err := runGitIdentity(dir, gitBin, args...); err != nil {
			return "", err
		}
	}
	return runGitIdentity(dir, gitBin, "rev-parse", "HEAD")
}

// armOrder alternates per run index (SPEC §12.1): odd runs are
// faust-first, even runs prose-first, so the pattern over the run
// sequence is jai_faust, prose, prose, jai_faust, jai_faust, prose, ...
func armOrder(run int) []Arm {
	if run%2 == 1 {
		return []Arm{ArmFaust, ArmProse}
	}
	return []Arm{ArmProse, ArmFaust}
}

// ensureFreshDir creates dir and reports whether it exists with no
// content yet.
func ensureFreshDir(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return true, os.MkdirAll(dir, 0o755)
		}
		return false, fmt.Errorf("artifact dir %s: %w", dir, err)
	}
	return len(entries) == 0, nil
}

// AgentEnv builds the environment the agent command executes under: the
// paths the wrapper contract needs, the flow's declared commands (one
// source of truth: the flow definition), the task prompt when the flow
// definition carries one (single source: flow.Prompt, identical for both
// arms), the flow's explicit skill paths when it opts in (BENCH_SKILLS,
// identical for both arms), and the budget the caller fixed for both arms.
// Model and harness identity are passed through when set. faustBinDir, when non-empty, is
// passed as BENCH_PATH_PREPEND: the directory the runner prepends to the
// child's PATH so `jai_faust` resolves to the batch's binary. The value is
// the directory itself (callers pass a directory, never a file path),
// child-facing only, and both arms get the identical value.
func AgentEnv(flow Flow, arm Arm, copyDir, artifactDir string, budgetTokens, budgetWallMS int64, model, harness, faustBinDir string) []string {
	env := []string{
		envArm + "=" + string(arm),
		envFlow + "=" + flow.Flow,
		envBuildCmd + "=" + flow.Commands[buildCommandKey],
		envTestCmd + "=" + flow.Commands[testCommandKey],
		envRepo + "=" + copyDir,
		envArtifacts + "=" + artifactDir,
		fmt.Sprintf("%s=%d", envBudgetTokens, budgetTokens),
		fmt.Sprintf("%s=%d", envBudgetWallMS, budgetWallMS),
	}
	if flow.Prompt != "" {
		env = append(env, envPrompt+"="+flow.Prompt)
	}
	if len(flow.Skills) > 0 {
		// []string always marshals; never silently drop a flow's opt-in.
		raw, _ := json.Marshal(flow.Skills)
		env = append(env, envSkills+"="+string(raw))
	}
	if len(flow.ServiceExpectStatus) > 0 {
		parts := make([]string, len(flow.ServiceExpectStatus))
		for i, s := range flow.ServiceExpectStatus {
			parts[i] = fmt.Sprintf("%d", s)
		}
		env = append(env, envServiceExpectStatus+"="+strings.Join(parts, ","))
	}
	if model != "" {
		env = append(env, envModel+"="+model)
	}
	if harness != "" {
		env = append(env, envHarness+"="+harness)
	}
	if faustBinDir != "" {
		env = append(env, envPathPrepend+"="+faustBinDir)
	}
	return env
}

// AgentExecutor returns the real Executor for an agent command: the
// command runs via `sh -c` inside the disposable repo copy with
// AgentEnv's environment, output passed through, and returns exactly when
// the process exits. Both arms receive the same budget because one
// closure is shared, never one budget per arm. faustBin, when non-empty,
// is the batch's jai_faust binary path; its directory is derived once here —
// the single place that knows the binary path — and that directory is
// what BENCH_PATH_PREPEND carries and what gets prepended to the child's
// PATH, identically for both arms: the contrast is the contract, never
// the toolbox. grantsPath, when non-empty, is the machine grants file the
// batch pre-granted into: it is passed as FAUST_GRANTS so the agent's jai_faust
// commands read that file and nothing else, identically for both arms.
func AgentExecutor(flow Flow, agent string, budgetTokens, budgetWallMS int64, model, harness, faustBin, grantsPath string) Executor {
	var binDir string
	if faustBin != "" {
		binDir = filepath.Dir(faustBin)
	}
	return func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		cmd := exec.CommandContext(ctx, "sh", "-c", agent)
		cmd.Dir = copyDir
		env := AgentEnv(flow, arm, copyDir, artifactDir, budgetTokens, budgetWallMS, model, harness, binDir)
		if grantsPath != "" {
			// The batch pre-granted into this file; the agent's jai_faust commands
			// must read it (and only it), identically for both arms.
			env = append(env, envGrants+"="+grantsPath)
		}
		cmd.Env = append(os.Environ(), env...)
		if binDir != "" {
			cmd.Env = prependPath(cmd.Env, binDir)
		}
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("agent command %q in %s: %w", agent, copyDir, err)
		}
		return nil
	}
}

// prependPath returns environ with dir prepended to PATH, ahead of every
// other entry, so `jai_faust` resolves to the batch's binary and never to
// whatever the host PATH happens to hold. The PATH variable itself is
// replaced in place (no duplicate), and the result is otherwise the
// untouched environ.
func prependPath(environ []string, dir string) []string {
	out := make([]string, 0, len(environ)+1)
	pre := "PATH=" + dir + string(os.PathListSeparator)
	seen := false
	for _, kv := range environ {
		if strings.HasPrefix(kv, "PATH=") {
			if !seen {
				out = append(out, pre+kv[len("PATH="):])
				seen = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !seen {
		out = append(out, pre)
	}
	return out
}

// validateFaustBin checks the --jai_faust-bin path at batch start: an
// absolute path to an executable regular file. Every rejection names the
// reason; there is no fallback to the host PATH.
func validateFaustBin(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("bench: --jai_faust-bin %q is not an absolute path", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("bench: --jai_faust-bin %q not found", path)
		}
		return "", fmt.Errorf("bench: --jai_faust-bin %q: %w", path, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("bench: --jai_faust-bin %q is a directory, not an executable file", path)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("bench: --jai_faust-bin %q is not a regular file", path)
	}
	if info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("bench: --jai_faust-bin %q is not executable", path)
	}
	return path, nil
}

// copyTree copies the candidate repository into dst: directories and
// regular files with their permissions, excluding .git directories and
// everything that is not a regular file. Symbolic links — valid, broken
// or pointing outside the repo — are never followed and never copied
// (pinned by TestCopyTreeSymlinks): the disposable probe copy must hold
// only what the candidate contains as real content, so a link cannot
// smuggle in denied content by pointing at it, and skipping a broken
// link must never fail the batch. WalkDir does not follow symlinked
// directories, and a symlink entry is not of type regular, so both ends
// of that contract hold: the link appears in neither branch and is
// skipped like sockets and other special files.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		// R3-002: one Info() call per entry; both branches below reuse it.
		info, infoErr := d.Info()
		if d.IsDir() {
			if d.Name() == ".git" && p == filepath.Join(src, ".git") {
				return filepath.SkipDir
			}
			if p == src {
				return nil
			}
			rel, err := filepath.Rel(src, p)
			if err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			mode := fs.FileMode(0o755)
			if infoErr == nil {
				mode = info.Mode().Perm()
			}
			if mkErr := os.MkdirAll(filepath.Join(dst, rel), mode); mkErr != nil {
				return fmt.Errorf("%s: %w", p, mkErr)
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		mode := fs.FileMode(0o644)
		if infoErr == nil {
			mode = info.Mode().Perm()
		}
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if err := os.WriteFile(target, data, mode); err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		return nil
	})
}
