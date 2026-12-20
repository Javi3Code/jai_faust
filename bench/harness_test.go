package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ── S3: harness-agnostic measurement ─────────────────────────────────────
//
// These tests pin the additive harness plumbing: the --harness label is
// recorded in the run metadata (run.json via BENCH_HARNESS and the runner's
// run line), the wrapper launch command stays configurable through --agent,
// and the judge-leg launcher is configurable per harness through
// --judge-agent / BENCH_JUDGE_AGENT without touching the default Pi path.

// TestCLIHarnessLabelRecordedInRunMetadata runs one flow with an explicit
// --harness label: the label must reach the agent through BENCH_HARNESS (the
// fake agent records it in run.json) and the runner's run line must name it.
func TestCLIHarnessLabelRecordedInRunMetadata(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(fakeAgentScript), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	stdout, stderr, code := runCLI(t, "run",
		"--flow", "cold-build-test",
		"--runs", "1",
		"--agent", "sh "+fakeAgent,
		"--candidate-jai_faust", fixtureRepo(t), "--candidate-prose", fixtureRepo(t),
		"--model", "model-x", "--harness", "codex 9.9.9",
		"--out", out,
	)
	if code != 0 {
		t.Fatalf("run exit = %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "harness=codex 9.9.9") {
		t.Errorf("run line does not record the harness label: %q", stdout)
	}
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		path := filepath.Join(out, "cold-build-test", string(arm), "01", "run.json")
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var meta map[string]any
		if err := json.Unmarshal(raw, &meta); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
		if got := meta["harness"]; got != "codex 9.9.9" {
			t.Errorf("%s harness = %v, want %q (BENCH_HARNESS must reach the agent)", path, got, "codex 9.9.9")
		}
	}
}

// TestCLIHarnessDefaultUnchanged pins the default: with no --harness the run
// line carries no harness token and BENCH_HARNESS is not set, so the Pi
// wrapper keeps resolving its own Pi label exactly as before.
func TestCLIHarnessDefaultUnchanged(t *testing.T) {
	fakeAgent := filepath.Join(t.TempDir(), "agent.sh")
	if err := os.WriteFile(fakeAgent, []byte(fakeAgentScript), 0o755); err != nil {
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
	if code != 0 {
		t.Fatalf("run exit = %d, stderr: %s", code, stderr)
	}
	if strings.Contains(stdout, "harness=") {
		t.Errorf("default run line must not carry a harness token: %q", stdout)
	}
	path := filepath.Join(out, "cold-build-test", string(ArmFaust), "01", "run.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if got := meta["harness"]; got != "" {
		t.Errorf("default run.json harness = %v, want the empty value (BENCH_HARNESS unset)", got)
	}
}

// TestAgentEnvHarnessPassthrough pins the env edge: a harness label becomes
// BENCH_HARNESS verbatim, and an empty label sets no BENCH_HARNESS at all.
func TestAgentEnvHarnessPassthrough(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	env := AgentEnv(flow, ArmFaust, "/repo", "/art", 1000, 5000, "model-x", "codex 9.9.9", "")
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "BENCH_HARNESS=") {
			found = true
			if kv != "BENCH_HARNESS=codex 9.9.9" {
				t.Errorf("BENCH_HARNESS = %q, want the label verbatim", kv)
			}
		}
	}
	if !found {
		t.Errorf("BENCH_HARNESS missing from the agent env: %v", env)
	}
	env = AgentEnv(flow, ArmFaust, "/repo", "/art", 1000, 5000, "model-x", "", "")
	for _, kv := range env {
		if strings.HasPrefix(kv, "BENCH_HARNESS=") {
			t.Errorf("empty harness must set no BENCH_HARNESS, got %q", kv)
		}
	}
}

// ── judge-leg launcher ────────────────────────────────────────────────────

// judgeLauncherScript writes a shell launcher that counts its invocations,
// records the model/harness identity it was handed, consumes the prompt from
// stdin and prints one strict judge answer. The path and counter file are
// baked in so the test can assert both the call count and the identity.
func judgeLauncherScript(counterPath, identityPath string) string {
	return fmt.Sprintf(`#!/bin/sh
cat > /dev/null
n=$(cat "%s" 2>/dev/null || echo 0)
echo $((n+1)) > "%s"
printf '%%s|%%s\n' "$BENCH_JUDGE_MODEL" "$BENCH_JUDGE_HARNESS" > "%s"
printf '%%s' '{"clarity":5,"wrong_guesses":0,"recovery_minutes":2,"notes":"launcher answer"}'
`, counterPath, counterPath, identityPath)
}

// judgeLauncherTrees writes the two-arm fixture trees the judge walk needs
// (runs 01 and 02, both arms), the same shape the Pi-judge end-to-end test
// uses.
func judgeLauncherTrees(t *testing.T, flow Flow, out string) {
	t.Helper()
	for _, run := range []string{"01", "02"} {
		for _, arm := range []Arm{ArmFaust, ArmProse} {
			dir := filepath.Join(out, flow.Flow, string(arm), run)
			tokens, wall := int64(2000), int64(900)
			if arm == ArmProse {
				tokens, wall = 1000, 400
			}
			meta := goodMeta(arm)
			meta.Flow, meta.Run, meta.Tokens, meta.WallClockMS = flow.Flow, run, tokens, wall
			msg := "Done."
			meta.FinalMessage = &msg
			writeRunTree(t, dir, meta, goodCommands(flow), nil, nil)
		}
	}
}

// TestCLIJudgeAgentLauncherEndToEnd proves a non-Pi harness can supply the
// judge leg with no code change: --judge-agent replaces the Pi judge, the
// launcher receives the prompt on stdin and its stdout answer becomes the
// judge record, and the record names the model and harness of the leg.
func TestCLIJudgeAgentLauncherEndToEnd(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	counter := filepath.Join(tmp, "calls")
	identity := filepath.Join(tmp, "identity")
	launcher := filepath.Join(tmp, "judge-agent.sh")
	if err := os.WriteFile(launcher, []byte(judgeLauncherScript(counter, identity)), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeLauncherTrees(t, flow, out)
	stdout, stderr, code := runCLI(t, "judge",
		"--flow", flow.Flow, "--out", out,
		"--model", "model-x", "--harness", "codex 9.9.9",
		"--judge-agent", "sh "+launcher,
	)
	if code != 0 {
		t.Fatalf("judge exit = %d, stderr: %s", code, stderr)
	}
	if !strings.Contains(stdout, "model=model-x harness=codex 9.9.9") {
		t.Errorf("judge output does not name the leg identity: %q", stdout)
	}
	raw, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("launcher counter missing: %v", err)
	}
	if got := strings.TrimSpace(string(raw)); got != "8" {
		t.Errorf("launcher calls = %s, want 8 (two lenses per tree, four trees)", got)
	}
	idRaw, err := os.ReadFile(identity)
	if err != nil {
		t.Fatalf("launcher identity file missing: %v", err)
	}
	if got := strings.TrimSpace(string(idRaw)); got != "model-x|codex 9.9.9" {
		t.Errorf("launcher identity = %q, want %q", got, "model-x|codex 9.9.9")
	}
	path := filepath.Join(out, flow.Flow, string(ArmFaust), "01", judgeFileName)
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing %s: %v", path, err)
	}
	var rec JudgeRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if rec.Model != "model-x" || rec.Harness != "codex 9.9.9" {
		t.Errorf("judge.json identity = %q/%q, want model-x/codex 9.9.9", rec.Model, rec.Harness)
	}
}

// TestCLIJudgeAgentLauncherEnvVar pins the environment form and its
// precedence: BENCH_JUDGE_AGENT configures the launcher with no flag, and an
// explicit --judge-agent wins over the environment value.
func TestCLIJudgeAgentLauncherEnvVar(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	write := func(name, marker string) string {
		path := filepath.Join(tmp, name)
		script := fmt.Sprintf("#!/bin/sh\ncat > /dev/null\nprintf '%%s' '%s' > \"%s/used\"\nprintf '%%s' '%s'\n", marker, tmp, judgeScoreJSON(5, 0, 2))
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	envLauncher := write("env-agent.sh", "env")
	flagLauncher := write("flag-agent.sh", "flag")

	// Environment form: no --judge-agent, BENCH_JUDGE_AGENT set.
	t.Setenv("BENCH_JUDGE_AGENT", "sh "+envLauncher)
	out := filepath.Join(tmp, "bench")
	judgeLauncherTrees(t, flow, out)
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h")
	if code != 0 {
		t.Fatalf("judge with BENCH_JUDGE_AGENT exit = %d, stderr: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(out, flow.Flow, string(ArmFaust), "01", judgeFileName)); err != nil {
		t.Errorf("env-configured judge leg wrote no judge.json: %v", err)
	}

	// Precedence: the flag wins over the environment value.
	oldFactory := judgeAgentFactory
	t.Cleanup(func() { judgeAgentFactory = oldFactory })
	judgeAgentFactory = func(model, harness string, timeoutMS int64) JudgeAgent {
		t.Errorf("default Pi factory must not run when a launcher is configured")
		return func(string) (string, error) { return "", nil }
	}
	out2 := filepath.Join(tmp, "bench2")
	judgeLauncherTrees(t, flow, out2)
	_, stderr, code = runCLI(t, "judge", "--flow", flow.Flow, "--out", out2, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+flagLauncher)
	if code != 0 {
		t.Fatalf("judge with --judge-agent exit = %d, stderr: %s", code, stderr)
	}
	used, err := os.ReadFile(filepath.Join(tmp, "used"))
	if err != nil {
		t.Fatalf("no launcher ran: %v", err)
	}
	if string(used) != "flag" {
		t.Errorf("launcher used = %q, want %q (the flag must win over BENCH_JUDGE_AGENT)", string(used), "flag")
	}
}

// TestCLIJudgeLauncherIdempotent pins idempotency: rerunning the judge leg
// with the same model/harness skips every tree and the launcher is never
// invoked a second time.
func TestCLIJudgeLauncherIdempotent(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	counter := filepath.Join(tmp, "calls")
	launcher := filepath.Join(tmp, "judge-agent.sh")
	if err := os.WriteFile(launcher, []byte(judgeLauncherScript(counter, filepath.Join(tmp, "identity"))), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeLauncherTrees(t, flow, out)
	args := []string{"judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h", "--judge-agent", "sh " + launcher}
	if _, stderr, code := runCLI(t, args...); code != 0 {
		t.Fatalf("first judge exit = %d, stderr: %s", code, stderr)
	}
	first, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("launcher counter missing: %v", err)
	}
	if _, stderr, code := runCLI(t, args...); code != 0 {
		t.Fatalf("second judge exit = %d, stderr: %s", code, stderr)
	}
	second, err := os.ReadFile(counter)
	if err != nil {
		t.Fatalf("launcher counter missing after rerun: %v", err)
	}
	if string(first) != string(second) {
		t.Errorf("rerun invoked the launcher again: %s -> %s", strings.TrimSpace(string(first)), strings.TrimSpace(string(second)))
	}
}

// TestCLIJudgeLauncherFailure reports a failing launcher as an unjudgeable
// tree (exit 4), never as a silent pass: the error names the launcher.
func TestCLIJudgeLauncherFailure(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	launcher := filepath.Join(tmp, "bad-agent.sh")
	if err := os.WriteFile(launcher, []byte("#!/bin/sh\ncat > /dev/null\necho boom >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeLauncherTrees(t, flow, out)
	stdout, stderr, code := runCLI(t, "judge",
		"--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+launcher,
	)
	if code != 4 {
		t.Fatalf("judge exit = %d, want 4; stdout: %q stderr: %q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "unjudgeable") {
		t.Errorf("stderr does not report unjudgeable trees: %q", stderr)
	}
	if !strings.Contains(stderr, launcher) {
		t.Errorf("stderr does not name the launcher: %q", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, flow.Flow, string(ArmFaust), "01", judgeFileName)); err == nil {
		t.Errorf("a failed launcher must not leave a judge.json behind")
	}
}

// TestCLIJudgeDefaultPathUnchanged pins the PRESERVE rule: with no
// --judge-agent and no BENCH_JUDGE_AGENT, the judge leg goes through
// judgeAgentFactory — the default Pi judge resolution is untouched — and the
// factory now receives the resolved deadline (R3-A): with neither flag nor
// environment it is the safe default, so completed default-path calls are
// exactly as before and a hung one fails at the deadline.
func TestCLIJudgeDefaultPathUnchanged(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	judgeLauncherTrees(t, flow, out)
	oldFactory := judgeAgentFactory
	t.Cleanup(func() { judgeAgentFactory = oldFactory })
	called := 0
	judgeAgentFactory = func(model, harness string, timeoutMS int64) JudgeAgent {
		if model != "model-x" || harness != "pi 1.8.0" {
			t.Errorf("default judge factory got model=%q harness=%q", model, harness)
		}
		if timeoutMS != defaultJudgeTimeoutMS {
			t.Errorf("default judge factory got deadline %d, want the safe default %d", timeoutMS, defaultJudgeTimeoutMS)
		}
		called++
		return func(string) (string, error) { return judgeScoreJSON(5, 0, 2), nil }
	}
	t.Setenv("BENCH_JUDGE_AGENT", "")
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "model-x", "--harness", "pi 1.8.0")
	if code != 0 {
		t.Fatalf("default judge exit = %d, stderr: %s", code, stderr)
	}
	if called != 1 {
		t.Errorf("judgeAgentFactory calls = %d, want 1 (the default path is the factory)", called)
	}
}

// TestJudgeLaunchCommandPrecedence pins the resolution order: the flag wins,
// then the environment, then empty (the default Pi path).
func TestJudgeLaunchCommandPrecedence(t *testing.T) {
	env := map[string]string{"BENCH_JUDGE_AGENT": "sh env-agent"}
	getenv := func(k string) string { return env[k] }
	if got := judgeLaunchCommand("sh flag-agent", getenv); got != "sh flag-agent" {
		t.Errorf("flag precedence: got %q", got)
	}
	if got := judgeLaunchCommand("", getenv); got != "sh env-agent" {
		t.Errorf("env fallback: got %q", got)
	}
	if got := judgeLaunchCommand("", func(string) string { return "" }); got != "" {
		t.Errorf("empty default: got %q, want the empty string (Pi path)", got)
	}
}

// ── S6: judge launcher hardening ──────────────────────────────────────────
//
// R1-003/R3-002/R4-judge-launcher-no-timeout: the judge launcher runs under
// a wall-clock deadline (--judge-timeout / BENCH_JUDGE_TIMEOUT_MS, flag
// wins) with bounded output capture; a hung launcher fails as unjudgeable
// (exit 4) after the deadline. R3-003: the judge-leg flags are rejected on
// the subcommands that ignore them. R2-005: this file ends with a newline.

// judgeOneTree writes a single artifact tree (the faust arm, run 01): the
// timeout tests need exactly one tree so a hung launcher costs one deadline,
// not the four judgeLauncherTrees writes.
func judgeOneTree(t *testing.T, flow Flow, out string) {
	t.Helper()
	dir := filepath.Join(out, flow.Flow, string(ArmFaust), "01")
	meta := goodMeta(ArmFaust)
	meta.Flow, meta.Run = flow.Flow, "01"
	meta.Tokens, meta.WallClockMS = int64(2000), int64(900)
	msg := "Done."
	meta.FinalMessage = &msg
	writeRunTree(t, dir, meta, goodCommands(flow), nil, nil)
}

// hungLauncherScript is the realistic hang: the launcher consumes the prompt
// and then sleeps far longer than any test deadline.
const hungLauncherScript = "#!/bin/sh\ncat > /dev/null\nsleep 60\n"

// assertHungLauncherFailed pins every observable effect of a killed launcher:
// exit 4, the prompt failure reported promptly, the error naming the launcher
// and the timeout, and no judge.json left behind.
func assertHungLauncherFailed(t *testing.T, stderr string, code int, elapsed time.Duration, launcher, out string, flow Flow) {
	t.Helper()
	if code != 4 {
		t.Fatalf("judge exit = %d, want 4 (unjudgeable); stderr: %s", code, stderr)
	}
	if elapsed > 30*time.Second {
		t.Errorf("hung launcher was not killed promptly: elapsed %s", elapsed)
	}
	if !strings.Contains(stderr, "unjudgeable") {
		t.Errorf("stderr does not report unjudgeable trees: %q", stderr)
	}
	if !strings.Contains(stderr, launcher) {
		t.Errorf("stderr does not name the launcher: %q", stderr)
	}
	if !strings.Contains(stderr, "timed out") {
		t.Errorf("stderr does not report the timeout: %q", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, flow.Flow, string(ArmFaust), "01", judgeFileName)); err == nil {
		t.Errorf("a timed-out launcher must not leave a judge.json behind")
	}
}

// TestCLIJudgeTimeoutKillsHungLauncher proves a launcher that sleeps longer
// than the deadline is killed and its tree fails as unjudgeable (exit 4),
// through both configuration forms: the --judge-timeout flag and the
// BENCH_JUDGE_TIMEOUT_MS environment.
func TestCLIJudgeTimeoutKillsHungLauncher(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	launcher := filepath.Join(tmp, "hung-agent.sh")
	if err := os.WriteFile(launcher, []byte(hungLauncherScript), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("flag", func(t *testing.T) {
		out := filepath.Join(tmp, "bench-flag")
		judgeOneTree(t, flow, out)
		start := time.Now()
		_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
			"--judge-agent", "sh "+launcher, "--judge-timeout", "500")
		assertHungLauncherFailed(t, stderr, code, time.Since(start), launcher, out, flow)
	})

	t.Run("env", func(t *testing.T) {
		t.Setenv("BENCH_JUDGE_TIMEOUT_MS", "500")
		out := filepath.Join(tmp, "bench-env")
		judgeOneTree(t, flow, out)
		start := time.Now()
		_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
			"--judge-agent", "sh "+launcher)
		assertHungLauncherFailed(t, stderr, code, time.Since(start), launcher, out, flow)
	})
}

// TestCLIJudgeTimeoutFlagWinsOverEnv pins the precedence in the same style
// as --judge-agent: the flag wins, so a long flag timeout survives a tiny
// environment value that would otherwise kill the launcher.
func TestCLIJudgeTimeoutFlagWinsOverEnv(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	counter := filepath.Join(tmp, "calls")
	identity := filepath.Join(tmp, "identity")
	launcher := filepath.Join(tmp, "judge-agent.sh")
	if err := os.WriteFile(launcher, []byte(judgeLauncherScript(counter, identity)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BENCH_JUDGE_TIMEOUT_MS", "300")
	out := filepath.Join(tmp, "bench")
	judgeLauncherTrees(t, flow, out)
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+launcher, "--judge-timeout", "60000")
	if code != 0 {
		t.Fatalf("judge with flag timeout over env exit = %d, stderr: %s", code, stderr)
	}
}

// TestCLIJudgeTimeoutInvalidEnv fails loudly on an unparseable environment
// value (exit 1, naming the variable) instead of silently falling back.
func TestCLIJudgeTimeoutInvalidEnv(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BENCH_JUDGE_TIMEOUT_MS", "abc")
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", filepath.Join(t.TempDir(), "bench"), "--model", "m", "--harness", "h")
	if code != 1 {
		t.Fatalf("judge with invalid BENCH_JUDGE_TIMEOUT_MS exit = %d, want 1; stderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "BENCH_JUDGE_TIMEOUT_MS") {
		t.Errorf("stderr does not name the variable: %q", stderr)
	}
}

// TestResolveJudgeTimeoutMS pins the resolution order of the deadline: the
// flag wins, then the environment, then the safe default; an unparseable or
// non-positive environment value is an error, never a silent fallback.
func TestResolveJudgeTimeoutMS(t *testing.T) {
	env := map[string]string{"BENCH_JUDGE_TIMEOUT_MS": "2000"}
	getenv := func(k string) string { return env[k] }
	if got, err := resolveJudgeTimeoutMS(1000, getenv); err != nil || got != 1000 {
		t.Errorf("flag precedence: got %d, %v; want 1000", got, err)
	}
	if got, err := resolveJudgeTimeoutMS(0, getenv); err != nil || got != 2000 {
		t.Errorf("env fallback: got %d, %v; want 2000", got, err)
	}
	if got, err := resolveJudgeTimeoutMS(0, func(string) string { return "" }); err != nil || got != defaultJudgeTimeoutMS {
		t.Errorf("default: got %d, %v; want %d", got, err, defaultJudgeTimeoutMS)
	}
	for _, bad := range []string{"abc", "0", "-5"} {
		env["BENCH_JUDGE_TIMEOUT_MS"] = bad
		if _, err := resolveJudgeTimeoutMS(0, getenv); err == nil {
			t.Errorf("env %q: want an error, got none", bad)
		}
	}
	// A flag still wins over an unparseable environment value.
	env["BENCH_JUDGE_TIMEOUT_MS"] = "abc"
	if got, err := resolveJudgeTimeoutMS(1000, getenv); err != nil || got != 1000 {
		t.Errorf("flag over invalid env: got %d, %v; want 1000", got, err)
	}
}

// TestCappedStreamBoundsCapture pins the output bound (R1-003) and the
// overflow record (R4-judge-stdout-silent-truncation): a stream captures at
// most its cap bytes; overflow is dropped from the capture (every Write
// reports the full length with no error) so a chatty launcher never breaks
// the child's pipe and never grows the judge's memory without limit, but the
// overflowed flag is set so an over-cap stdout can fail the tree as
// unjudgeable instead of being scored silently.
func TestCappedStreamBoundsCapture(t *testing.T) {
	c := &cappedStream{cap: 10}
	payload := []byte("0123456789ABCDEFGHIJ") // 20 bytes
	n, err := c.Write(payload)
	if err != nil || n != len(payload) {
		t.Errorf("Write = %d, %v; want %d, nil (overflow is dropped silently)", n, err, len(payload))
	}
	if c.String() != "0123456789" {
		t.Errorf("captured %q, want the first 10 bytes", c.String())
	}
	if !c.overflowed {
		t.Errorf("overflowed flag not set after a truncated write")
	}
	if _, err := c.Write([]byte("more")); err != nil {
		t.Errorf("Write at cap: %v", err)
	}
	if c.String() != "0123456789" {
		t.Errorf("capture grew past the cap: %q", c.String())
	}
	if !c.overflowed {
		t.Errorf("overflowed flag lost after a write at cap")
	}
	// A stream that stayed within its cap never reports overflow.
	fresh := &cappedStream{cap: 10}
	if _, err := fresh.Write([]byte("0123456789")); err != nil {
		t.Errorf("Write within cap: %v", err)
	}
	if fresh.overflowed {
		t.Errorf("overflowed set on a stream that stayed within its cap")
	}
}

// TestCLIJudgeLauncherOutputCapBounded proves the capture bound end to end:
// a launcher that floods stderr (5 MB, past the 4 MiB per-stream cap) and
// then fails leaves an error carrying only the bounded stderr tail — the CLI
// stderr stays small and the tree is unjudgeable (exit 4).
func TestCLIJudgeLauncherOutputCapBounded(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	launcher := filepath.Join(tmp, "flood-agent.sh")
	script := "#!/bin/sh\ncat > /dev/null\nhead -c 5000000 /dev/zero | tr '\\0' 'x' >&2\nexit 3\n"
	if err := os.WriteFile(launcher, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeOneTree(t, flow, out)
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+launcher, "--judge-timeout", "60000")
	if code != 4 {
		t.Fatalf("judge exit = %d, want 4; stderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "unjudgeable") || !strings.Contains(stderr, launcher) {
		t.Errorf("stderr does not report the unjudgeable flood launcher: %q", stderr)
	}
	if len(stderr) > 100_000 {
		t.Errorf("stderr carries %d bytes; the launcher error must stay bounded to the stderr tail", len(stderr))
	}
}

// TestCLIJudgeOnlyFlagsRejectedOutsideJudge closes R3-003: flagsOf is
// shared, so --judge-agent (and --judge-timeout) would otherwise be silently
// accepted and ignored on bench run and bench score. Both are usage errors
// (exit 1) outside bench judge, and bench judge still accepts them.
func TestCLIJudgeOnlyFlagsRejectedOutsideJudge(t *testing.T) {
	tmp := t.TempDir()
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"run --judge-agent", []string{"run", "--judge-agent", "sh /bin/true"}},
		{"run --judge-timeout", []string{"run", "--judge-timeout", "5000"}},
		{"score --judge-agent", []string{"score", "--judge-agent", "sh /bin/true"}},
		{"score --judge-timeout", []string{"score", "--judge-timeout", "5000"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := runCLI(t, tc.args...)
			if code != 1 {
				t.Errorf("%s: exit = %d, want 1 (usage)", tc.name, code)
			}
			flag := tc.args[1]
			if !strings.Contains(stderr, flag) {
				t.Errorf("%s: stderr does not name the rejected flag %q: %q", tc.name, flag, stderr)
			}
		})
	}

	// The accepted case: bench judge takes the same flags.
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	counter := filepath.Join(tmp, "calls")
	identity := filepath.Join(tmp, "identity")
	launcher := filepath.Join(tmp, "judge-agent.sh")
	if err := os.WriteFile(launcher, []byte(judgeLauncherScript(counter, identity)), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeLauncherTrees(t, flow, out)
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+launcher, "--judge-timeout", "60000")
	if code != 0 {
		t.Fatalf("judge --judge-agent --judge-timeout exit = %d, stderr: %s", code, stderr)
	}
}
