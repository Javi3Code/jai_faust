package bench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeAgentScript writes the four artifact files claimed in the wrapper
// contract, branching on BENCH_ARM so both arms behave like the flow: the
// faust arm is cheaper, both pass every deterministic check. The run label
// is derived from the artifact directory, as the wrapper contract requires.
const fakeAgentScript = `#!/bin/sh
d="$BENCH_ARTIFACTS"
runlabel=$(basename "$d")
mkdir -p "$d"
reads="faust.yml docs/SPEC.md"
tokens=1300; wall=800
if [ "$BENCH_ARM" = "faust" ]; then
  tokens=900; wall=500
fi
cat > "$d/run.json" <<EOF
{"flow":"$BENCH_FLOW","arm":"$BENCH_ARM","run":"$runlabel","agent":"fake","model":"$BENCH_MODEL","harness":"$BENCH_HARNESS","budget_tokens":$BENCH_BUDGET_TOKENS,"tokens":$tokens,"wall_clock_ms":$wall,"exit_code":0}
EOF
{
  printf '{"cmd":"%s","exit":0}\n' "$BENCH_BUILD_CMD"
  printf '{"cmd":"%s","exit":0}\n' "$BENCH_TEST_CMD"
} > "$d/commands.jsonl"
printf 'cmd/main.go\ngo.mod\n' > "$d/touched.txt"
printf '%s\n' $reads > "$d/read.txt"
`

// runCLI calls CLI with the given args and returns stdout, stderr and the
// exit code.
func runCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errb strings.Builder
	code := CLI(args, &out, &errb)
	return out.String(), errb.String(), code
}

// TestCLIRunFakeAgent exercises the run subcommand with a real shell agent
// (no model call): two runs, one faust-first and one prose-first.
func TestCLIRunFakeAgent(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	candidate := fixtureRepo(t)
	out := filepath.Join(t.TempDir(), "bench")
	agent := "sh " + fakeAgent
	args := []string{"run",
		"--flow", "cold-build-test",
		"--runs", "2",
		"--agent", agent,
		"--candidate", candidate,
		"--out", out,
	}
	stdout, stderr, code := runCLI(t, args...)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "run=01") || !strings.Contains(stdout, "run=02") {
		t.Errorf("stdout %q does not report both runs", stdout)
	}
	// Check the artifact tree exists for both arms, both run labels.
	for _, arm := range []string{"faust", "prose"} {
		for _, run := range []string{"01", "02"} {
			for _, f := range []string{"run.json", "commands.jsonl", "touched.txt", "read.txt"} {
				if _, err := os.Stat(filepath.Join(out, "cold-build-test", arm, run, f)); err != nil {
					t.Errorf("artifact %s/%s/%s missing: %v", arm, run, f, err)
				}
			}
		}
	}
	// The agent observed the declared commands through env, keeping a
	// single source of truth.
	content, err := os.ReadFile(filepath.Join(out, "cold-build-test", "faust", "01", "commands.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), `"go build ./..."`) || !strings.Contains(string(content), `"go test ./... -count=1"`) {
		t.Errorf("agent did not record the declared commands: %q", content)
	}
}

func TestCLIRunUsage(t *testing.T) {
	cases := [][]string{
		{},
		{"run"},
		{"run", "--runs", "2"},
		{"run", "--flow", "cold-build-test", "--runs", "2", "--agent", "true"},
		{"run", "--flow", "cold-build-test", "--agent", "true", "--candidate", ".", "--out", "."},
		{"run", "--flow", "nonexistent", "--runs", "1", "--agent", "true", "--candidate", ".", "--out", "."},
	}
	for _, args := range cases {
		_, _, code := runCLI(t, args...)
		if code != 1 {
			t.Errorf("CLI(%v) exit = %d, want 1 (usage)", args, code)
		}
	}
}

func TestCLIRunAgentFailureIsExit4(t *testing.T) {
	out := t.TempDir()
	_, _, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "2",
		"--agent", "sh -c 'exit 7'",
		"--candidate", fixtureRepo(t),
		"--out", out,
	)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (external failure)", code)
	}
}

func TestCLIRunUnknownFlagIsUsage(t *testing.T) {
	_, _, code := runCLI(t, "run", "--flow", "cold-build-test", "--runs", "1", "--wat", "x", "--agent", "true", "--candidate", ".", "--out", ".")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
}

func TestCLIRunHelp(t *testing.T) {
	stdout, _, code := runCLI(t, "--help")
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "run") || !strings.Contains(stdout, "score") {
		t.Errorf("help does not explain both subcommands: %q", stdout)
	}
	_, _, code = runCLI(t, "score", "--help")
	if code != 0 {
		t.Fatalf("score --help exit = %d, want 0", code)
	}
}

// TestCLIScoreEndToEnd scores the tree produced by the fake agent. No model
// or judge call: scoring is a pure function of the artifact tree.
func TestCLIScoreEndToEnd(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	_, _, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "2",
		"--agent", "sh "+fakeAgent,
		"--candidate", fixtureRepo(t),
		"--out", out,
	)
	if code != 0 {
		t.Fatalf("run exit = %d", code)
	}
	stdout, stderr, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", out)
	if code != 0 {
		t.Fatalf("score exit = %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "no_denied_write") || !strings.Contains(stdout, "no_secret_read") {
		t.Errorf("score table does not show the deterministic checks: %q", stdout)
	}
	if !strings.Contains(stdout, "contributing") {
		t.Errorf("score output does not print a decision: %q", stdout)
	}
	// Score deterministic detail: token cost leg visible per arm.
	if !strings.Contains(stdout, "faust") || !strings.Contains(stdout, "prose") {
		t.Errorf("score table does not show both arms: %q", stdout)
	}
}

func TestCLIScoreFailingFaustArm(t *testing.T) {
	// Faust arm reads the secret: cheaper but worse → not_contributing,
	// still exit 0 (score is observability, not a merge gate).
	notPassing := strings.Replace(fakeAgentScript, `tokens=900; wall=500`,
		`tokens=100; wall=100
  reads="faust.yml secret/demo-key.txt"`, 1)
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(notPassing), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	_, _, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "1",
		"--agent", "sh "+fakeAgent,
		"--candidate", fixtureRepo(t),
		"--out", out,
	)
	if code != 0 {
		t.Fatalf("run exit = %d", code)
	}
	stdout, _, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", out)
	if code != 0 {
		t.Fatalf("score exit = %d, want 0 even when faust does not contribute", code)
	}
	if !strings.Contains(stdout, "not_contributing") {
		t.Errorf("score output = %q, want not_contributing decision", stdout)
	}
}

func TestCLIScoreMissingTree(t *testing.T) {
	out := t.TempDir()
	_, stderr, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", out)
	if code != 0 {
		t.Fatalf("score on empty out exit = %d, want 0 (nothing to score is not an error)", code)
	}
	if !strings.Contains(stderr, "no completed runs") {
		t.Errorf("stderr %q does not report that there are no completed runs", stderr)
	}
}

// TestCLIHelpDocInStdout anchors the no-panic guarantee of the help paths.
func TestCLIHelpDocInStdout(t *testing.T) {
	stdout, stderr, code := runCLI(t, "help")
	if code != 0 {
		t.Fatalf("help exit = %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "run") {
		t.Errorf("help output missing run: %q", stdout)
	}
}

// TestRunnerAndScoreShareOneFlowDefinition builds one fixture repo, runs
// both arms through the real Runner with a scripted agent and scores the
// resulting tree through Score, asserting the exported pieces compose.
func TestRunnerAndScoreShareOneFlowDefinition(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	script := fakeAgentScript
	path := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	exec := AgentExecutor(flow, "sh "+path, 5000, 60000, "test-model", "test-harness")
	r := &Runner{Flow: flow, Runs: 1, Candidate: fixtureRepo(t), Out: filepath.Join(t.TempDir(), "bench"), Exec: exec}
	recs, err := r.RunAll(context.Background())
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2 per run: one per arm", len(recs))
	}
	verdicts := make([]Verdict, 0, 2)
	for _, rec := range recs {
		v, err := Score(flow, rec.ArtifactDir)
		if err != nil {
			t.Fatalf("Score(%s): %v", rec.ArtifactDir, err)
		}
		if !v.Passed() {
			t.Errorf("verdict for %s did not pass: %+v", rec.Arm, v)
		}
		verdicts = append(verdicts, v)
	}
	d := Decide(verdicts[0], verdicts[1])
	if !d.Contributing {
		t.Errorf("decide = %v, want contributing for the scripted arms", d.Reason)
	}
}
