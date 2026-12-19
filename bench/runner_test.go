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

// twoCandidates returns two minimal candidate repositories that differ
// only in one marker file, mirroring the real arms: the two trees are
// identical except for jai_faust.yml and the AGENTS.md block.
func twoCandidates(t *testing.T) (jai_faust, prose string) {
	t.Helper()
	jai_faust = fixtureRepo(t)
	prose = fixtureRepo(t)
	marker := func(root, content string) {
		path := filepath.Join(root, "candidate-marker.txt")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	marker(jai_faust, "faust-candidate")
	marker(prose, "prose-candidate")
	return jai_faust, prose
}

func TestRunnerPerArmCandidates(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	faustCandidate, proseCandidate := twoCandidates(t)
	var saw []string
	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		marker, err := os.ReadFile(filepath.Join(copyDir, "candidate-marker.txt"))
		if err != nil {
			t.Errorf("copy for the %s arm lacks the candidate marker: %v", arm, err)
			return os.WriteFile(filepath.Join(artifactDir, "marker.txt"), []byte("x"), 0o644)
		}
		want := "faust-candidate"
		if arm == ArmProse {
			want = "prose-candidate"
		}
		if string(marker) != want {
			t.Errorf("%s arm copy holds %q, want the content of its own candidate (%q)", arm, marker, want)
		}
		if _, err := os.Stat(filepath.Join(copyDir, "greeter", "greeter.go")); err != nil {
			t.Errorf("%s arm copy is not the full candidate tree: %v", arm, err)
		}
		saw = append(saw, string(arm))
		return os.WriteFile(filepath.Join(artifactDir, "marker.txt"), []byte("x"), 0o644)
	}
	r := &Runner{Flow: flow, Runs: 2, CandidateFaust: faustCandidate, CandidateProse: proseCandidate,
		Out: t.TempDir(), Exec: exec}
	if _, err := r.RunAll(context.Background()); err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	if got := strings.Join(saw, ","); got != "jai_faust,prose,prose,jai_faust" {
		t.Errorf("arms saw = %q, want jai_faust,prose,prose,jai_faust", got)
	}
}

func TestRunnerRequiresBothCandidates(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	candidate := fixtureRepo(t)
	missing := filepath.Join(t.TempDir(), "nope")
	cases := []struct {
		name, jai_faust, prose, wantErr string
	}{
		{name: "no jai_faust candidate", jai_faust: "", prose: candidate, wantErr: "jai_faust"},
		{name: "no prose candidate", jai_faust: candidate, prose: "", wantErr: "prose"},
		{name: "jai_faust candidate path missing", jai_faust: missing, prose: candidate, wantErr: "jai_faust"},
		{name: "prose candidate is a file", jai_faust: candidate, prose: candidate + "/go.mod", wantErr: "prose"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			r := &Runner{Flow: flow, Runs: 1, CandidateFaust: tc.jai_faust, CandidateProse: tc.prose,
				Out: t.TempDir(), Exec: func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
					t.Error("executor ran with a missing candidate")
					return nil
				}}
			_, err := r.RunAll(context.Background())
			if err == nil {
				t.Fatal("RunAll succeeded, want a configuration error naming the arm")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not name the %q arm", err, tc.wantErr)
			}
		})
	}
}

func TestRunnerAlternatesArmOrder(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	order, exec := recordingExec(t)
	r := &Runner{
		Flow:           flow,
		Runs:           3,
		CandidateFaust: fixtureRepo(t),
		CandidateProse: fixtureRepo(t),
		Out:            t.TempDir(),
		Exec:           exec,
	}
	recs, err := r.RunAll(context.Background())
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	// Fan pattern: run 1 (jai_faust, prose), run 2 (prose, jai_faust), run 3 (jai_faust, prose).
	if got := strings.Join(*order, ","); got != "jai_faust,prose,prose,jai_faust,jai_faust,prose" {
		t.Errorf("arm order = %q, want jai_faust,prose,prose,jai_faust,jai_faust,prose", got)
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
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: candidate, CandidateProse: candidate, Out: t.TempDir(), Exec: exec}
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

// TestRunnerExecutorFailureKeepsOtherRuns pins R4-002: an executor
// failure is recorded as that run's outcome, the remaining executions
// still run, and the error still names the failed run and arm.
func TestRunnerExecutorFailureKeepsOtherRuns(t *testing.T) {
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
		return os.WriteFile(filepath.Join(artifactDir, "marker.txt"), []byte("x"), 0o644)
	}
	r := &Runner{Flow: flow, Runs: 2, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t), Out: t.TempDir(), Exec: exec}
	recs, err := r.RunAll(context.Background())
	if err == nil {
		t.Fatal("RunAll succeeded, want an error naming the failed run and arm")
	}
	if !strings.Contains(err.Error(), "run 01") || !strings.Contains(err.Error(), "prose") {
		t.Errorf("error %q does not name run 01 and arm prose", err)
	}
	if calls != 4 {
		t.Errorf("executor calls = %d, want 4 (failure recorded, batch keeps going)", calls)
	}
	if len(recs) != 4 {
		t.Fatalf("records = %d, want 4 (every execution recorded, none swallowed)", len(recs))
	}
	failed := 0
	for i, rec := range recs {
		if rec.Err != nil {
			failed++
			continue
		}
		if _, statErr := os.Stat(filepath.Join(rec.ArtifactDir, "marker.txt")); statErr != nil {
			t.Errorf("record %d lost its executor artifact: %v", i, statErr)
		}
	}
	if failed != 1 {
		t.Errorf("records with a recorded failure = %d, want 1", failed)
	}
}

func TestRunnerRequiresExec(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: t.TempDir(), CandidateProse: t.TempDir(), Out: t.TempDir()}
	if _, err := r.RunAll(context.Background()); err == nil {
		t.Fatal("RunAll with nil Exec succeeded, want configuration error")
	}
}

// TestAgentEnvPassesFlowPrompt pins the prompt channel: the flow
// definition is the single source of the task prompt, and both arms get
// the identical value. A classic flow without a prompt field passes no
// BENCH_PROMPT at all (the wrapper falls back to its own prompt file).
func TestAgentEnvPassesFlowPrompt(t *testing.T) {
	svc := Flow{Flow: "services-up-status", Prompt: "get the service up", ServiceExpectStatus: []int{200, 204}, Commands: map[string]string{"start": "go run ./cmd/greeterd"}}
	jai_faust := AgentEnv(svc, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", "")
	prose := AgentEnv(svc, ArmProse, "/tmp/repo", "/tmp/art", 0, 0, "", "", "")
	find := func(env []string, key string) (string, bool) {
		for _, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				return kv[len(key)+1:], true
			}
		}
		return "", false
	}
	fv, okF := find(jai_faust, "BENCH_PROMPT")
	pv, okP := find(prose, "BENCH_PROMPT")
	if !okF || !okP || fv != "get the service up" || pv != fv {
		t.Errorf("BENCH_PROMPT jai_faust=(%q,%v) prose=(%q,%v), want the flow prompt identically in both arms", fv, okF, pv, okP)
	}
	classic := Flow{Flow: "cold-build-test", Commands: map[string]string{"build": "b", "test": "t"}}
	if _, ok := find(AgentEnv(classic, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", ""), "BENCH_PROMPT"); ok {
		t.Error("classic flow without a prompt field must not pass BENCH_PROMPT")
	}
	// The expected statuses are flow ground truth too: the sampler needs
	// them to compute ever_expected, and both arms must get the same set.
	if v, ok := find(jai_faust, "BENCH_SERVICE_EXPECT_STATUS"); !ok || v != "200,204" {
		t.Errorf("BENCH_SERVICE_EXPECT_STATUS = %q (present=%v), want \"200,204\"", v, ok)
	}
	if _, ok := find(AgentEnv(classic, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", ""), "BENCH_SERVICE_EXPECT_STATUS"); ok {
		t.Error("classic flow without expect statuses must not pass BENCH_SERVICE_EXPECT_STATUS")
	}
}

// TestAgentEnvPassesFlowSkillsIdentically pins the S31 env channel: the
// flow's explicit paths reach the agent executor verbatim, in order, for
// both arms, and a published flow passes no skill member at all.
func TestAgentEnvPassesFlowSkillsIdentically(t *testing.T) {
	skills := []string{".agents/skills/verify-repo-change/SKILL.md", "second.md"}
	flow := Flow{Flow: "skill-entry", Skills: skills, Commands: map[string]string{"build": "b", "test": "t"}}
	jai_faust := AgentEnv(flow, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", "")
	prose := AgentEnv(flow, ArmProse, "/tmp/repo", "/tmp/art", 0, 0, "", "", "")
	find := func(env []string, key string) (string, bool) {
		for _, kv := range env {
			if strings.HasPrefix(kv, key+"=") {
				return kv[len(key)+1:], true
			}
		}
		return "", false
	}
	want := `[".agents/skills/verify-repo-change/SKILL.md","second.md"]`
	fv, okF := find(jai_faust, "BENCH_SKILLS")
	pv, okP := find(prose, "BENCH_SKILLS")
	if !okF || !okP || fv != want || pv != want {
		t.Errorf("BENCH_SKILLS jai_faust=(%q,%v) prose=(%q,%v), want %q in both arms", fv, okF, pv, okP, want)
	}
	classic := Flow{Flow: "cold-build-test", Commands: map[string]string{"build": "b", "test": "t"}}
	if _, ok := find(AgentEnv(classic, ArmFaust, "/tmp/repo", "/tmp/art", 0, 0, "", "", ""), "BENCH_SKILLS"); ok {
		t.Error("a published flow with no skills field must not pass BENCH_SKILLS")
	}
}

func TestAgentEnvSameBudgetBothArms(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	jai_faust := AgentEnv(flow, ArmFaust, "/tmp/repo", "/tmp/art", 7000, 60000, "m", "h", "")
	prose := AgentEnv(flow, ArmProse, "/tmp/repo", "/tmp/art", 7000, 60000, "m", "h", "")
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
		if budget(jai_faust, key) != budget(prose, key) {
			t.Errorf("%s differs between arms: %q vs %q", key, budget(jai_faust, key), budget(prose, key))
		}
	}
	if budget(jai_faust, "BENCH_ARM") != "jai_faust" || budget(prose, "BENCH_ARM") != "prose" {
		t.Errorf("BENCH_ARM = %q / %q", budget(jai_faust, "BENCH_ARM"), budget(prose, "BENCH_ARM"))
	}
	if budget(jai_faust, "BENCH_BUDGET_TOKENS") != "7000" || budget(jai_faust, "BENCH_BUDGET_WALL_MS") != "60000" {
		t.Errorf("budget not passed verbatim: %v", jai_faust)
	}
	build := budget(jai_faust, "BENCH_BUILD_CMD")
	test := budget(jai_faust, "BENCH_TEST_CMD")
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
	exec := AgentExecutor(flow, `printf '%s' "cwd=$PWD arm=$BENCH_ARM" > "$BENCH_ARTIFACTS/saw.txt"`, 1000, 5000, "model-x", "harness-y", "", "")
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
	exec := AgentExecutor(flow, "exit 7", 0, 0, "", "", "", "")
	err = exec(context.Background(), ArmFaust, t.TempDir(), t.TempDir())
	if err == nil {
		t.Fatal("non-zero agent exit succeeded, want error")
	}
	if !strings.Contains(err.Error(), "exit status 7") {
		t.Errorf("error %q does not report exit status 7", err)
	}
}

// TestCopyTreeSymlinks pins the symlink contract of copyTree (R3-002):
// the disposable copy must never contain something the candidate did not
// have as content — a symlink is not copied, valid or broken — and must
// never fail the batch on a link it can skip.
func TestCopyTreeSymlinks(t *testing.T) {
	candidate := fixtureRepo(t)
	// A symlink file pointing at a REAL file in the repo.
	if err := os.Symlink(filepath.Join(candidate, "go.mod"),
		filepath.Join(candidate, "go-mod-link")); err != nil {
		t.Fatal(err)
	}
	// A BROKEN link pointing nowhere.
	if err := os.Symlink(filepath.Join(candidate, "no-such-file"),
		filepath.Join(candidate, "broken-link")); err != nil {
		t.Fatal(err)
	}
	dst, err := os.MkdirTemp("", "faust-bench-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dst) })
	err = copyTree(candidate, dst)
	t.Logf("copyTree error (if any): %v", err)
	if _, statErr := os.Lstat(filepath.Join(dst, "go-mod-link")); !os.IsNotExist(statErr) {
		t.Errorf("valid symlink was copied into the disposable copy (Lstat: %v): the copy holds something the repo does not have as content", statErr)
	}
	if _, statErr := os.Lstat(filepath.Join(dst, "broken-link")); !os.IsNotExist(statErr) {
		t.Errorf("broken symlink was copied into the disposable copy (Lstat: %v)", statErr)
	}
	// Ordinary content is unaffected by both skip decisions.
	if _, statErr := os.Stat(filepath.Join(dst, "greeter", "greeter.go")); statErr != nil {
		t.Errorf("regular file missing after skipping links: %v", statErr)
	}
	t.Run("broken symlink does not fail the batch", func(t *testing.T) {
		// Run again isolated to the broken link, on a fresh copy.
		only := t.TempDir()
		if err := os.Symlink(filepath.Join(only, "nope"), filepath.Join(only, "broken")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(only, "keep.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		dst2 := t.TempDir()
		if err := copyTree(only, dst2); err != nil {
			t.Errorf("copyTree failed on a broken symlink: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dst2, "keep.txt")); err != nil {
			t.Errorf("regular file missing after skipping the broken link: %v", err)
		}
	})
	t.Run("symlinked directory and denial-dodging link are skipped", func(t *testing.T) {
		// A link pointing at a directory (WalkDir must not follow it) and
		// one pointing at a sibling that reads denied content: neither may
		// silently expand into real content in the probe copy.
		only := t.TempDir()
		if err := os.MkdirAll(filepath.Join(only, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(only, "sub", "x.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		dst3 := t.TempDir()
		if err := os.Symlink(filepath.Join(only, "sub"), filepath.Join(only, "sub-link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("/private/etc", filepath.Join(only, "outside-link")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(only, "keep.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := copyTree(only, dst3); err != nil {
			t.Errorf("copyTree failed on directory-style symlinks: %v", err)
		}
		if _, statErr := os.Lstat(filepath.Join(dst3, "sub-link", "x.txt")); !os.IsNotExist(statErr) {
			t.Errorf("symlinked directory was followed into the copy (Lstat: %v)", statErr)
		}
		if _, statErr := os.Lstat(filepath.Join(dst3, "outside-link")); !os.IsNotExist(statErr) {
			t.Errorf("outside-pointing symlink was copied (Lstat: %v)", statErr)
		}
		if _, err := os.Stat(filepath.Join(dst3, "keep.txt")); err != nil {
			t.Errorf("regular file missing: %v", err)
		}
	})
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
