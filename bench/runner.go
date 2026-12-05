package bench

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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
)

// RunRecord captures where one arm execution landed. CopyDir is recorded
// before cleanup so diagnostics can name it.
type RunRecord struct {
	Flow        string
	Arm         Arm
	Run         string
	ArtifactDir string
	CopyDir     string
}

// Runner executes the two-arm loop of SPEC §12.1 for one flow: each run
// executes both arms, with the arm order alternating per run index so
// within-session learning effects are not confounded, and every arm
// receives the same budget (the caller passes one budget to the executor
// it injects, never per-arm budgets).
type Runner struct {
	Flow      Flow
	Runs      int
	Candidate string
	Out       string
	Exec      Executor
}

// RunAll performs every run in order and returns where each arm execution
// landed. It fails fast: an executor error is returned from RunAll naming
// the run and arm, not swallowed.
func (r *Runner) RunAll(ctx context.Context) ([]RunRecord, error) {
	if r.Exec == nil {
		return nil, fmt.Errorf("bench: Runner.Exec is nil: no injected per-run execution")
	}
	if r.Runs < 1 {
		return nil, fmt.Errorf("bench: Runner.Runs = %d, want at least 1", r.Runs)
	}
	info, err := os.Stat(r.Candidate)
	if err != nil {
		return nil, fmt.Errorf("bench: candidate %s: %w", r.Candidate, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("bench: candidate %s is not a directory", r.Candidate)
	}
	var records []RunRecord
	for run := 1; run <= r.Runs; run++ {
		label := fmt.Sprintf("%02d", run)
		for _, arm := range armOrder(run) {
			rec, err := r.runOne(ctx, arm, label)
			if err != nil {
				return records, fmt.Errorf("bench: run %s arm %s: %w", label, arm, err)
			}
			records = append(records, rec)
		}
	}
	return records, nil
}

// runOne prepares the disposable copy and the artifact directory for one
// arm execution, invokes the executor and removes the copy afterwards.
func (r *Runner) runOne(ctx context.Context, arm Arm, label string) (RunRecord, error) {
	artifactDir := filepath.Join(r.Out, r.Flow.Flow, string(arm), label)
	isEmpty, err := ensureFreshDir(artifactDir)
	if err != nil {
		return RunRecord{}, err
	}
	if !isEmpty {
		return RunRecord{}, fmt.Errorf("artifact directory %s already has content; remove it before rerunning", artifactDir)
	}
	copyDir, err := os.MkdirTemp("", "faust-bench-repo-")
	if err != nil {
		return RunRecord{}, fmt.Errorf("disposable copy dir: %w", err)
	}
	defer os.RemoveAll(copyDir)
	if err := copyTree(r.Candidate, copyDir); err != nil {
		return RunRecord{}, fmt.Errorf("copy %s into %s: %w", r.Candidate, copyDir, err)
	}
	rec := RunRecord{
		Flow:        r.Flow.Flow,
		Arm:         arm,
		Run:         label,
		ArtifactDir: artifactDir,
		CopyDir:     copyDir,
	}
	if err := r.Exec(ctx, arm, copyDir, artifactDir); err != nil {
		return rec, err
	}
	return rec, nil
}

// armOrder alternates per run index (SPEC §12.1): odd runs are
// faust-first, even runs prose-first, so the pattern over the run
// sequence is faust, prose, prose, faust, faust, prose, ...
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
// source of truth: the flow definition), and the budget the caller fixed
// for both arms. Model and harness identity are passed through when set.
func AgentEnv(flow Flow, arm Arm, copyDir, artifactDir string, budgetTokens, budgetWallMS int64, model, harness string) []string {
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
	if model != "" {
		env = append(env, envModel+"="+model)
	}
	if harness != "" {
		env = append(env, envHarness+"="+harness)
	}
	return env
}

// AgentExecutor returns the real Executor for an agent command: the
// command runs via `sh -c` inside the disposable repo copy with
// AgentEnv's environment, output passed through, and returns exactly when
// the process exits. Both arms receive the same budget because one
// closure is shared, never one budget per arm.
func AgentExecutor(flow Flow, agent string, budgetTokens, budgetWallMS int64, model, harness string) Executor {
	return func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		cmd := exec.CommandContext(ctx, "sh", "-c", agent)
		cmd.Dir = copyDir
		cmd.Env = append(os.Environ(), AgentEnv(flow, arm, copyDir, artifactDir, budgetTokens, budgetWallMS, model, harness)...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("agent command %q in %s: %w", agent, copyDir, err)
		}
		return nil
	}
}

// copyTree copies the candidate repository into dst: directories and
// regular files with their permissions, excluding .git directories and
// everything that is not a regular file (symlinks, sockets), because a
// disposable probe copy needs the working tree, not history.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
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
			if info, statErr := d.Info(); statErr == nil {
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
		if info, statErr := d.Info(); statErr == nil {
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
