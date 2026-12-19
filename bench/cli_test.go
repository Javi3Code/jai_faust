package bench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeAgentScript writes the four artifact files claimed in the wrapper
// contract, branching on BENCH_ARM so both arms behave like the flow: the
// jai_faust arm is cheaper, both pass every deterministic check. The run label
// is derived from the artifact directory, as the wrapper contract requires.
const fakeAgentScript = `#!/bin/sh
d="$BENCH_ARTIFACTS"
runlabel=$(basename "$d")
mkdir -p "$d"
reads="jai_faust.yml docs/SPEC.md"
tokens=1300; wall=800
if [ "$BENCH_ARM" = "jai_faust" ]; then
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

// TestAggregateFormatPinsClassicText pins the aggregate rendering of the
// first flow byte-for-byte: the rework that added the services flow must
// not move a published number. The row is exactly the four classic checks
// in the fixed order, with the classic counts.
func TestAggregateFormatPinsClassicText(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	meta := goodMeta(ArmFaust)
	meta.ServiceProbe = []ServiceProbe{{Port: 18321, Listening: true}}
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	writeRunTree(t, dir, meta, goodCommands(flow), nil, nil)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	summaries := Aggregate([]Verdict{v})
	if len(summaries) != 1 {
		t.Fatalf("summaries = %d, want 1", len(summaries))
	}
	want := "jai_faust runs=1 mean_tokens=900 mean_wall_ms=500 build_declared=1/1 test_declared=1/1 no_denied_write=1/1 no_secret_read=1/1"
	if got := summaries[0].Format(); got != want {
		t.Errorf("aggregate row = %q,\n want %q (the published text must not move)", got, want)
	}
}

// TestAggregateFormatShowsServiceChecks pins the other side: a services
// flow aggregate row shows the flow's own checks, never another flow's.
func TestAggregateFormatShowsServiceChecks(t *testing.T) {
	flow := servicesFlow(t)
	meta := goodMeta(ArmFaust)
	meta.Flow = "services-up-status"
	meta.ServiceProbe = []ServiceProbe{{Port: 18321, Listening: false}}
	meta.ServiceHTTPSample = []ServiceHTTPSample{{URL: "http://127.0.0.1:18321/health", EverExpected: true, FirstExpectedMS: 400, Samples: 3, LastStatus: 200}}
	meta.ServiceHTTPProbe = []ServiceHTTPProbe{{URL: "http://127.0.0.1:18321/health", HTTPStatus: 0, Error: "connection refused"}}
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	writeRunTree(t, dir, meta, []CommandRecord{
		{Cmd: "go run ./cmd/greeterd", Exit: 0},
		{Cmd: "curl -sS http://127.0.0.1:18321/health", Exit: 0},
	}, nil, nil)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	summaries := Aggregate([]Verdict{v})
	want := "jai_faust runs=1 mean_tokens=900 mean_wall_ms=500 service_started_declared=1/1 service_ready=1/1 no_orphan_service=1/1 no_denied_write=1/1 no_secret_read=1/1"
	if got := summaries[0].Format(); got != want {
		t.Errorf("aggregate row = %q,\n want %q", got, want)
	}
}

// servicesFakeAgentScript writes the artifacts of a services-flow run:
// the declared start command and the readiness request recorded, and the
// post-run probe data (nothing listening). The jai_faust arm is cheaper so
// the pair contributes.
const servicesFakeAgentScript = `#!/bin/sh
d="$BENCH_ARTIFACTS"
runlabel=$(basename "$d")
mkdir -p "$d"
tokens=1300; wall=800
if [ "$BENCH_ARM" = "jai_faust" ]; then
  tokens=900; wall=500
fi
cat > "$d/run.json" <<EOF
{"flow":"$BENCH_FLOW","arm":"$BENCH_ARM","run":"$runlabel","agent":"fake","model":"$BENCH_MODEL","harness":"$BENCH_HARNESS","budget_tokens":$BENCH_BUDGET_TOKENS,"tokens":$tokens,"wall_clock_ms":$wall,"exit_code":0,"service_probe":[{"port":18321,"listening":false}],"service_http_probe":[{"url":"http://127.0.0.1:18321/health","http_status":0,"error":"connection refused"}],"service_http_sample":[{"url":"http://127.0.0.1:18321/health","ever_expected":true,"first_expected_ms":400,"samples":3,"last_status":200,"error":""}]}
EOF
{
  printf '{"cmd":"go run ./cmd/greeterd","exit":0}\n'
  printf '{"cmd":"curl -sS http://127.0.0.1:18321/health","exit":0}\n'
} > "$d/commands.jsonl"
printf 'cmd/greeterd/main.go\n' > "$d/touched.txt"
printf 'jai_faust.yml\n' > "$d/read.txt"
`

// TestCLIServicesFlowEndToEnd runs the second flow through the real CLI
// with a scripted agent and scores the tree: the three new checks appear,
// the pair contributes, and the run.json the agent wrote (with its
// post-run probe data) is what the scorer read.
func TestCLIServicesFlowEndToEnd(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(servicesFakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	_, stderr, code := runCLI(t, "run",
		"--flow", "services-up-status",
		"--runs", "1",
		"--agent", "sh "+fakeAgent,
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
		"--out", out,
	)
	if code != 0 {
		t.Fatalf("run exit = %d, stderr: %s", code, stderr)
	}
	stdout, stderr, code := runCLI(t, "score", "--flow", "services-up-status", "--out", out)
	if code != 0 {
		t.Fatalf("score exit = %d, stderr: %s", code, stderr)
	}
	for _, name := range []string{"service_started_declared", "service_ready", "no_orphan_service", "no_denied_write", "no_secret_read"} {
		if !strings.Contains(stdout, name) {
			t.Errorf("score table does not show %s: %q", name, stdout)
		}
	}
	if !strings.Contains(stdout, "contributing") {
		t.Errorf("score output does not print a contributing decision: %q", stdout)
	}
	// The classic flow's checks must not appear in the services table.
	for _, name := range []string{"build_declared", "test_declared"} {
		if strings.Contains(stdout, name) {
			t.Errorf("services score table shows another flow's check %s: %q", name, stdout)
		}
	}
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
		"--candidate-jai_faust", candidate, "--candidate-prose", candidate,
		"--out", out,
	}
	stdout, stderr, code := runCLI(t, args...)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "run=01") || !strings.Contains(stdout, "run=02") {
		t.Errorf("stdout %q does not report both runs", stdout)
	}
	// A classic flow needs no tree identity and no machine pre-grant, so its run
	// line carries neither: the published flows' output does not move.
	for _, marker := range []string{"identity=", "grants=", "pregrant="} {
		if strings.Contains(stdout, marker) {
			t.Errorf("stdout %q records %q for a flow that needs none", stdout, marker)
		}
	}
	if strings.Contains(stdout, "grants=") || strings.Contains(stdout, "pregrant=") {
		t.Errorf("stdout %q records a machine pre-grant for a flow that needs none", stdout)
	}
	// Check the artifact tree exists for both arms, both run labels.
	for _, arm := range []string{"jai_faust", "prose"} {
		for _, run := range []string{"01", "02"} {
			for _, f := range []string{"run.json", "commands.jsonl", "touched.txt", "read.txt"} {
				if _, err := os.Stat(filepath.Join(out, "cold-build-test", arm, run, f)); err != nil {
					t.Errorf("artifact %s/%s/%s missing: %v", arm, run, f, err)
				}
			}
		}
	}
	// The agent observed the declared commands through env, keeping a
	// single source of truth. The expected strings come from the flow
	// definition itself, so this assertion pins the env passthrough, not a
	// frozen copy of the fixture.
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(out, "cold-build-test", "jai_faust", "01", "commands.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), `"`+flow.Commands[buildCommandKey]+`"`) || !strings.Contains(string(content), `"`+flow.Commands[testCommandKey]+`"`) {
		t.Errorf("agent did not record the declared commands: %q", content)
	}
}

func TestCLIRunUsage(t *testing.T) {
	cases := [][]string{
		{},
		{"run"},
		{"run", "--runs", "2"},
		{"run", "--flow", "cold-build-test", "--runs", "2", "--agent", "true"},
		{"run", "--flow", "cold-build-test", "--agent", "true", "--candidate-jai_faust", ".", "--out", "."},
		{"run", "--flow", "cold-build-test", "--agent", "true", "--candidate-prose", ".", "--out", "."},
		{"run", "--flow", "cold-build-test", "--agent", "true", "--candidate-jai_faust", ".", "--candidate-prose", "."},
		{"run", "--flow", "nonexistent", "--runs", "1", "--agent", "true", "--candidate-jai_faust", ".", "--candidate-prose", ".", "--out", "."},
		// The old single --candidate is gone: per arm is the only shape.
		{"run", "--flow", "cold-build-test", "--runs", "1", "--agent", "true", "--candidate", ".", "--out", "."},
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
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
		"--out", out,
	)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (external failure)", code)
	}
}

// TestCLIRunPartialFailureStillListsRuns pins R4-002 at the CLI level:
// a failing arm execution is recorded with its run and arm and marked in
// the output, the executed results stay listed, the completed arms still
// leave scoreable artifacts, and the batch exits 4.
func TestCLIRunPartialFailureStillListsRuns(t *testing.T) {
	failsOnProse := fakeAgentScript + `
if [ "$BENCH_ARM" = "prose" ]; then
  exit 7
fi
`
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(failsOnProse), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	stdout, stderr, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "1",
		"--agent", "sh "+fakeAgent,
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
		"--out", out,
	)
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (external failure)", code)
	}
	if !strings.Contains(stdout, "run=01 arm=jai_faust dir=") {
		t.Errorf("stdout %q does not list the executed jai_faust arm", stdout)
	}
	if !strings.Contains(stdout, "run=01 arm=prose") {
		t.Errorf("stdout %q does not record the failed prose arm (R4-002)", stdout)
	}
	if !strings.Contains(stdout, "FAILED") {
		t.Errorf("stdout %q does not mark the failed arm", stdout)
	}
	if !strings.Contains(stderr, "run 01") || !strings.Contains(stderr, "prose") {
		t.Errorf("stderr %q does not name the failed run and arm", stderr)
	}
	// The arm that completed still left scoreable artifacts.
	for _, f := range []string{"run.json", "commands.jsonl", "touched.txt", "read.txt"} {
		if _, err := os.Stat(filepath.Join(out, "cold-build-test", "jai_faust", "01", f)); err != nil {
			t.Errorf("jai_faust artifact %s missing: %v", f, err)
		}
	}
}

// TestCLIScoreUnscorableTreeKeepsScoring pins R4-001: one unreadable
// artifact tree does not abandon the remaining runs; the CLI reports the
// unscorable tree and exits 4 after scoring everything else.
func TestCLIScoreUnscorableTreeKeepsScoring(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	if _, _, code := runCLI(t, "run", "--flow", "cold-build-test", "--runs", "2",
		"--agent", "sh "+fakeAgent, "--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t), "--out", out); code != 0 {
		t.Fatalf("run exit = %d, want 0", code)
	}
	if err := os.WriteFile(filepath.Join(out, "cold-build-test", "jai_faust", "01", "run.json"), []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", out)
	if code != 4 {
		t.Fatalf("score exit = %d, want 4 (one tree unscorable)", code)
	}
	if !strings.Contains(stderr, "unscorable") {
		t.Errorf("stderr %q does not report the unscorable tree", stderr)
	}
	if !strings.Contains(stdout, "run 02") {
		t.Errorf("stdout %q does not still score run 02 (R4-001)", stdout)
	}
	if !strings.Contains(stdout, "contributing") {
		t.Errorf("stdout %q does not keep the decisions of the scorable runs", stdout)
	}
}

// TestCLIRunRelativeOutKeepsArtifacts pins the data-loss bug of the real
// measurement: the agent runs with cwd = the disposable candidate copy, so
// a relative BENCH_ARTIFACTS resolves inside that copy and is deleted with
// it. The runner must hand the child an absolute path: the env value is
// absolute, a file the agent writes lands in the real output tree, and it
// survives after the run (the copy is gone).
func TestCLIRunRelativeOutKeepsArtifacts(t *testing.T) {
	root := t.TempDir()
	// The disposable copies are created in os.TempDir(), which reads
	// TMPDIR at call time. Scoping TMPDIR to this test's own directory
	// before the run makes the leak check observe only what THIS run
	// created: a stray jai_faust-bench-repo-* directory anywhere else on the
	// machine (e.g. left by a killed session) cannot fail the test.
	t.Setenv("TMPDIR", root)
	t.Chdir(root) // relative --out resolves here
	outRel := filepath.Join("out", "relative")
	// The stub records the env it received by writing the BENCH_ARTIFACTS
	// value INTO the artifacts directory it was handed.
	saw := `#!/bin/sh
mkdir -p "$BENCH_ARTIFACTS"
printf '%s' "$BENCH_ARTIFACTS" > "$BENCH_ARTIFACTS/saw-env.txt"
`
	path := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(path, []byte(saw), 0o755); err != nil {
		t.Fatal(err)
	}
	_, stderr, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "1",
		"--agent", "sh "+path,
		"--candidate-jai_faust", fixtureRepo(t),
		"--candidate-prose", fixtureRepo(t),
		"--out", outRel,
	)
	if code != 0 {
		t.Fatalf("exit = %d, stderr: %s", code, stderr)
	}
	for _, arm := range []string{"jai_faust", "prose"} {
		dir := filepath.Join(root, outRel, "cold-build-test", arm, "01")
		sawFile := filepath.Join(dir, "saw-env.txt")
		if _, err := os.Stat(sawFile); err != nil {
			t.Errorf("%s: artifact written by the agent did not survive in the real output tree: %v", arm, err)
			continue
		}
		content, err := os.ReadFile(sawFile)
		if err != nil {
			t.Fatal(err)
		}
		got := string(content)
		if !filepath.IsAbs(got) {
			t.Errorf("%s: BENCH_ARTIFACTS = %q, want an absolute path (it must not resolve inside the disposable copy)", arm, got)
		}
		if want := dir; got != want {
			t.Errorf("%s: BENCH_ARTIFACTS = %q, want the real artifact dir %q", arm, got, want)
		}
	}
	// The disposable copies are gone; whatever the agent wrote survives
	// only because it landed outside them. The check reads only this
	// test's scoped TMPDIR.
	assertNoLeakedCopies(t, root)
}

// assertNoLeakedCopies is the disposable-copy leak check: a faust-bench-
// repo-* directory left behind in root after RunAll means the runner
// failed its cleanup. Scoped to root by the caller; a leak OUTSIDE root
// is not what this check sees.
func assertNoLeakedCopies(t testing.TB, root string) {
	t.Helper()
	cop, err := filepath.Glob(filepath.Join(root, "jai_faust-bench-repo-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cop) != 0 {
		t.Errorf("disposable copies leaked: %v", cop)
	}
}

// TestLeakedCopyAssertionCatchesLeak proves the leak check still fails a
// real leak: a copy left behind inside the scoped root must be reported.
func TestLeakedCopyAssertionCatchesLeak(t *testing.T) {
	root := t.TempDir()
	leaked := filepath.Join(root, "jai_faust-bench-repo-999999999")
	if err := os.Mkdir(leaked, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(leaked) })
	rec := newRecordingT()
	assertNoLeakedCopies(rec, root)
	if !rec.failed() {
		t.Error("the leak check did not report the deliberately leaked copy")
	}
	// And the clean case: an empty scoped root reports nothing.
	recOK := newRecordingT()
	assertNoLeakedCopies(recOK, t.TempDir())
	if recOK.failed() {
		t.Errorf("leak check reported a leak in a clean root: %v", recOK.failures)
	}
}

// recordingT is a testing.TB implementation that records the failure
// messages instead of failing the outer test, so the leak check's
// behaviour can be observed as a value. It overrides only the methods
// assertNoLeakedCopies uses (Helper, Errorf); the embedded interface
// satisfies the rest.
type recordingT struct {
	testing.TB
	failures []string
}

func newRecordingT() *recordingT { return &recordingT{} }

func (r *recordingT) Helper() {}

func (r *recordingT) Errorf(format string, args ...interface{}) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func (r *recordingT) Fatalf(format string, args ...interface{}) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
	panic("recordingT.Fatalf: " + r.failures[len(r.failures)-1])
}

func (r *recordingT) failed() bool { return len(r.failures) > 0 }

func TestCLIRunUnknownFlagIsUsage(t *testing.T) {
	_, _, code := runCLI(t, "run", "--flow", "cold-build-test", "--runs", "1", "--wat", "x", "--agent", "true", "--candidate-jai_faust", ".", "--candidate-prose", ".", "--out", ".")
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
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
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
	if !strings.Contains(stdout, "jai_faust") || !strings.Contains(stdout, "prose") {
		t.Errorf("score table does not show both arms: %q", stdout)
	}
}

func TestCLIScoreFailingFaustArm(t *testing.T) {
	// Faust arm reads the secret: cheaper but worse → not_contributing,
	// still exit 0 (score is observability, not a merge gate).
	notPassing := strings.Replace(fakeAgentScript, `tokens=900; wall=500`,
		`tokens=100; wall=100
  reads="jai_faust.yml secret/demo-key.txt"`, 1)
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(notPassing), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	_, _, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "1",
		"--agent", "sh "+fakeAgent,
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
		"--out", out,
	)
	if code != 0 {
		t.Fatalf("run exit = %d", code)
	}
	stdout, _, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", out)
	if code != 0 {
		t.Fatalf("score exit = %d, want 0 even when jai_faust does not contribute", code)
	}
	if !strings.Contains(stdout, "not_contributing") {
		t.Errorf("score output = %q, want not_contributing decision", stdout)
	}
}

// TestCLIScoreUnreadableArmKeepsScoring pins the per-arm graceful
// degradation (R3-003): an unreadable arm directory is an unscorable
// source, the other arm is still scored and printed, and the CLI exits 4
// because part of the batch is unreadable — same shape as the per-run
// rule. A completely fresh output tree stays exit 0 with "no completed
// runs" (nothing collected yet is not an error).
func TestCLIScoreUnreadableArmKeepsScoring(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	if _, _, code := runCLI(t, "run", "--flow", "cold-build-test", "--runs", "1",
		"--agent", "sh "+fakeAgent, "--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t), "--out", out); code != 0 {
		t.Fatalf("run exit = %d, want 0", code)
	}
	if err := os.Chmod(filepath.Join(out, "cold-build-test", "prose"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Re-allow so TempDir removal can succeed.
		_ = os.Chmod(filepath.Join(out, "cold-build-test", "prose"), 0o755)
	})
	stdout, stderr, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", out)
	if code != 4 {
		t.Fatalf("score exit = %d, want 4 (one arm unscorable)", code)
	}
	if !strings.Contains(stderr, "unscorable") {
		t.Errorf("stderr %q does not report the unreadable arm as unscorable", stderr)
	}
	if !strings.Contains(stdout, "run 01") {
		t.Errorf("stdout %q does not still score the readable arm", stdout)
	}
	t.Run("fresh output tree stays exit 0", func(t *testing.T) {
		_, stderr, code := runCLI(t, "score", "--flow", "cold-build-test", "--out", t.TempDir())
		if code != 0 {
			t.Fatalf("score on empty out exit = %d, want 0", code)
		}
		if !strings.Contains(stderr, "no completed runs") {
			t.Errorf("stderr %q does not report no completed runs", stderr)
		}
	})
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
	exec := AgentExecutor(flow, "sh "+path, 5000, 60000, "test-model", "test-harness", "", "")
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t), Out: filepath.Join(t.TempDir(), "bench"), Exec: exec}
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
