package bench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fixtureRepo creates a minimal hermetic candidate repository: nested dirs,
// a marker file, a .git directory that must never be copied.
func fixtureRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":              "module example.com/lab\n\ngo 1.27\n",
		"greeter/greeter.go":  "package greeter\n",
		"docs/SPEC.md":        "spec\n",
		".git/HEAD":           "ref: refs/heads/main\n",
		"ops/prod/deploy.yml": "deploy\n",
	}
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// recordingExec is a fake Executor that records every call and writes a
// marker file into the artifact directory.
func recordingExec(t *testing.T) (*[]string, func(ctx context.Context, arm Arm, copyDir, artifactDir string) error) {
	t.Helper()
	var order []string
	return &order, func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		order = append(order, string(arm))
		return os.WriteFile(filepath.Join(artifactDir, "marker.txt"), []byte(string(arm)), 0o644)
	}
}

func TestRunnerAlternatesArmOrder(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	order, exec := recordingExec(t)
	r := &Runner{
		Flow:      flow,
		Runs:      3,
		Candidate: fixtureRepo(t),
		Out:       t.TempDir(),
		Exec:      exec,
	}
	recs, err := r.RunAll(context.Background())
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	// Fan pattern: run 1 (faust, prose), run 2 (prose, faust), run 3 (faust, prose).
	if got := strings.Join(*order, ","); got != "faust,prose,prose,faust,faust,prose" {
		t.Errorf("arm order = %q, want faust,prose,prose,faust,faust,prose", got)
	}
	if len(recs) != 6 {
		t.Fatalf("records = %d, want 6", len(recs))
	}
	wantDir := func(arm Arm, run string) string {
		return filepath.Join(r.Out, flow.Flow, string(arm), run)
	}
	if recs[0].ArtifactDir != wantDir(ArmFaust, "01") {
		t.Errorf("record 0 dir = %q, want %q", recs[0].ArtifactDir, wantDir(ArmFaust, "01"))
	}
	if recs[1].Arm != ArmProse || recs[1].Run != "01" {
		t.Errorf("record 1 = (%s,%s), want (prose,01)", recs[1].Arm, recs[1].Run)
	}
	if recs[3].ArtifactDir != wantDir(ArmFaust, "02") {
		t.Errorf("record 3 dir = %q, want %q", recs[3].ArtifactDir, wantDir(ArmFaust, "02"))
	}
	if recs[5].ArtifactDir != wantDir(ArmProse, "03") {
		t.Errorf("record 5 dir = %q, want %q", recs[5].ArtifactDir, wantDir(ArmProse, "03"))
	}
	// The artifact directories were created before the executor ran.
	for i, rec := range recs {
		if _, err := os.Stat(filepath.Join(rec.ArtifactDir, "marker.txt")); err != nil {
			t.Errorf("record %d: executor artifact missing in %s: %v", i, rec.ArtifactDir, err)
		}
	}
	// The disposable copies were removed after each execution.
	for i, rec := range recs {
		if rec.CopyDir == "" {
			t.Fatalf("record %d has empty CopyDir", i)
		}
		if _, err := os.Stat(rec.CopyDir); !os.IsNotExist(err) {
			t.Errorf("copy dir %s still exists after RunAll", rec.CopyDir)
		}
	}
}

func TestRunnerCopiesRepositoryWithoutGit(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	candidate := fixtureRepo(t)
	// The disposable copy is removed after each execution, so the copy is
	// validated inside the executor itself: files copied, nested, no .git.
	checksDone := 0
	var seenCopies []string
	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		seenCopies = append(seenCopies, copyDir)
		content, err := os.ReadFile(filepath.Join(copyDir, "greeter", "greeter.go"))
		if err != nil {
			t.Errorf("copy %s: %v", copyDir, err)
		} else {
			if !strings.Contains(string(content), "package") {
				t.Errorf("copy content wrong: %q", content)
			}
			if _, err := os.Stat(filepath.Join(copyDir, ".git")); err == nil {
				t.Errorf("copy %s contains .git", copyDir)
			}
			if _, err := os.Stat(filepath.Join(copyDir, "ops", "prod", "deploy.yml")); err != nil {
				t.Errorf("copy %s missing ops/prod/deploy.yml: %v", copyDir, err)
			}
			checksDone++
		}
		return os.WriteFile(filepath.Join(artifactDir, "marker.txt"), []byte("x"), 0o644)
	}
	r := &Runner{Flow: flow, Runs: 1, Candidate: candidate, Out: t.TempDir(), Exec: exec}
	if _, err := r.RunAll(context.Background()); err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	if len(seenCopies) != 2 {
		t.Fatalf("executor called %d times, want 2 (same cold copy discipline per arm)", len(seenCopies))
	}
	if seenCopies[0] == seenCopies[1] {
		t.Error("both arms received the same copy dir; each arm needs a fresh cold copy")
	}
	if checksDone != 2 {
		t.Errorf("copy checks ran %d times, want 2", checksDone)
	}
}

func TestRunnerExecutorErrorPropagates(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		calls++
		if calls == 2 {
			return fmt.Errorf("agent boom")
		}
		return nil
	}
	r := &Runner{Flow: flow, Runs: 2, Candidate: fixtureRepo(t), Out: t.TempDir(), Exec: exec}
	_, err = r.RunAll(context.Background())
	if err == nil {
		t.Fatal("RunAll succeeded, want error naming run and arm")
	}
	if !strings.Contains(err.Error(), "run 01") || !strings.Contains(err.Error(), "prose") {
		t.Errorf("error %q does not name run 01 and arm prose", err)
	}
	if calls != 2 {
		t.Errorf("executor calls = %d, want 2 (fail fast, no swallowed runs)", calls)
	}
}

func TestRunnerRequiresExec(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Flow: flow, Runs: 1, Candidate: t.TempDir(), Out: t.TempDir()}
	if _, err := r.RunAll(context.Background()); err == nil {
		t.Fatal("RunAll with nil Exec succeeded, want configuration error")
	}
}

func TestAgentEnvSameBudgetBothArms(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	faust := AgentEnv(flow, ArmFaust, "/tmp/repo", "/tmp/art", 7000, 60000, "m", "h")
	prose := AgentEnv(flow, ArmProse, "/tmp/repo", "/tmp/art", 7000, 60000, "m", "h")
	budget := func(env []string, key string) string {
		for _, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				return kv[len(key)+1:]
			}
		}
		t.Fatalf("env missing %s", key)
		return ""
	}
	// The two arms must differ only in identity (BENCH_ARM), never in
	// budget, paths or the declared commands.
	for _, key := range []string{"BENCH_ARTIFACTS", "BENCH_REPO",
		"BENCH_BUDGET_TOKENS", "BENCH_BUDGET_WALL_MS", "BENCH_FLOW",
		"BENCH_BUILD_CMD", "BENCH_TEST_CMD"} {
		if budget(faust, key) != budget(prose, key) {
			t.Errorf("%s differs between arms: %q vs %q", key, budget(faust, key), budget(prose, key))
		}
	}
	if budget(faust, "BENCH_ARM") != "faust" || budget(prose, "BENCH_ARM") != "prose" {
		t.Errorf("BENCH_ARM = %q / %q", budget(faust, "BENCH_ARM"), budget(prose, "BENCH_ARM"))
	}
	if budget(faust, "BENCH_BUDGET_TOKENS") != "7000" || budget(faust, "BENCH_BUDGET_WALL_MS") != "60000" {
		t.Errorf("budget not passed verbatim: %v", faust)
	}
	build := budget(faust, "BENCH_BUILD_CMD")
	test := budget(faust, "BENCH_TEST_CMD")
	if build != flow.Commands["build"] || test != flow.Commands["test"] {
		t.Errorf("declared commands not passed: build=%q test=%q", build, test)
	}
}

func TestAgentExecutorRunsCommandInCopyDir(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	copyDir := t.TempDir()
	artifactDir := t.TempDir()
	exec := AgentExecutor(flow, `printf '%s' "cwd=$PWD arm=$BENCH_ARM" > "$BENCH_ARTIFACTS/saw.txt"`, 1000, 5000, "model-x", "harness-y")
	if err := exec(context.Background(), ArmProse, copyDir, artifactDir); err != nil {
		t.Fatalf("AgentExecutor: %v", err)
	}
	saw, err := os.ReadFile(filepath.Join(artifactDir, "saw.txt"))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(copyDir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saw), fmt.Sprintf("cwd=%s ", resolved)) {
		t.Errorf("agent cwd = %q, want %q", saw, resolved)
	}
	if !strings.Contains(string(saw), "arm=prose") {
		t.Errorf("agent saw %q, want arm=prose", saw)
	}
}

func TestAgentExecutorNonZeroExit(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	exec := AgentExecutor(flow, "exit 7", 0, 0, "", "")
	err = exec(context.Background(), ArmFaust, t.TempDir(), t.TempDir())
	if err == nil {
		t.Fatal("non-zero agent exit succeeded, want error")
	}
	if !strings.Contains(err.Error(), "exit status 7") {
		t.Errorf("error %q does not report exit status 7", err)
	}
}

func TestCopyTree(t *testing.T) {
	src := fixtureRepo(t)
	dst, err := os.MkdirTemp("", "faust-bench-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dst) })
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "docs", "SPEC.md")); err != nil {
		t.Errorf("nested file missing after copy: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); err == nil {
		t.Error(".git was copied")
	}
}
