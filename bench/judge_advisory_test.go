package bench

// Advisory findings from review lineage review-a74e9301eb7575e2 (S6),
// test-first:
//
//   R3-A: --judge-timeout / BENCH_JUDGE_TIMEOUT_MS was validated then
//   discarded on the default Pi judge path (no launcher configured); the
//   resolved deadline now bounds the default Pi judge call too.
//   R3-B: rejectJudgeOnlyFlags keyed off non-empty values, so
//   `bench run|score --judge-agent ""` was accepted and ignored; the
//   judge-only flags are now rejected by PRESENCE, empty value included.
//   R4-judge-stdout-silent-truncation: cappedStream silently dropped output
//   past the cap, so an over-cap judge stdout was scored as if complete;
//   stdout overflow now fails the tree as unjudgeable (exit 4) naming the
//   truncation (stderr tail behavior is unchanged).
//   R4-judge-timeout-orphaned-grandchildren: covered by the unix-tagged
//   judge_procmgr_unix_test.go (the whole process group dies on expiry).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestCLIJudgeDefaultPiDeadlineApplies closes R3-A end to end: the resolved
// deadline bounds the default Pi judge call too. A hung PI_BIN judge with no
// launcher configured is killed at the deadline and its tree fails
// unjudgeable (exit 4) — the configured timeout is no longer validated then
// discarded. The published Pi numbers are unaffected: every completed run
// finishes far inside the default 30-minute deadline.
func TestCLIJudgeDefaultPiDeadlineApplies(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	hungPi := filepath.Join(tmp, "hung-pi")
	// The fake pi consumes its argv and then sleeps far past any deadline.
	if err := os.WriteFile(hungPi, []byte("#!/bin/sh\nsleep 35\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_BIN", hungPi)
	t.Setenv("BENCH_JUDGE_AGENT", "")
	t.Setenv("BENCH_JUDGE_TIMEOUT_MS", "500")
	out := filepath.Join(tmp, "bench")
	judgeOneTree(t, flow, out)
	start := time.Now()
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h")
	elapsed := time.Since(start)
	if code != 4 {
		t.Fatalf("judge with hung default Pi judge exit = %d, want 4; stderr: %s", code, stderr)
	}
	if elapsed > 30*time.Second {
		t.Errorf("hung default Pi judge was not killed promptly: elapsed %s", elapsed)
	}
	if !strings.Contains(stderr, "timed out") {
		t.Errorf("stderr does not report the deadline kill: %q", stderr)
	}
	if !strings.Contains(stderr, "unjudgeable") {
		t.Errorf("stderr does not report unjudgeable trees: %q", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, flow.Flow, string(ArmFaust), "01", judgeFileName)); err == nil {
		t.Errorf("a timed-out judge must not leave a judge.json behind")
	}
}

// TestResolveJudgeAgentPassesDeadlineToDefaultFactory pins the R3-A wiring:
// the resolved deadline reaches the default Pi factory — the flag value when
// --judge-timeout is given, the environment value when only
// BENCH_JUDGE_TIMEOUT_MS is set, and the safe default when neither is — so
// the deadline is never validated then discarded on the default path.
func TestResolveJudgeAgentPassesDeadlineToDefaultFactory(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()

	oldFactory := judgeAgentFactory
	t.Cleanup(func() { judgeAgentFactory = oldFactory })
	var seen []int64
	judgeAgentFactory = func(model, harness string, timeoutMS int64) JudgeAgent {
		seen = append(seen, timeoutMS)
		return func(string) (string, error) { return judgeScoreJSON(5, 0, 2), nil }
	}
	t.Setenv("BENCH_JUDGE_AGENT", "")

	for _, tc := range []struct {
		name    string
		args    []string
		wantEnv string
		want    int64
	}{
		{"flag wins over env", []string{"--judge-timeout", "1234"}, "300", 1234},
		{"env when flag absent", nil, "300", 300},
		{"safe default when neither", nil, "", defaultJudgeTimeoutMS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BENCH_JUDGE_TIMEOUT_MS", tc.wantEnv)
			out := filepath.Join(tmp, strings.ReplaceAll(tc.name, " ", "-"))
			judgeOneTree(t, flow, out)
			seen = nil
			args := append([]string{"judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h"}, tc.args...)
			if _, stderr, code := runCLI(t, args...); code != 0 {
				t.Fatalf("judge exit = %d, stderr: %s", code, stderr)
			}
			if len(seen) == 0 {
				t.Fatalf("default factory was never called")
			}
			for _, ms := range seen {
				if ms != tc.want {
					t.Errorf("default factory got deadline %d, want %d", ms, tc.want)
				}
			}
		})
	}
}

// TestCLIJudgeOnlyFlagsRejectedWhenPresentEmpty closes R3-B: the judge-only
// flags are rejected by PRESENCE, not by value — `--judge-agent ""` on bench
// run or bench score is a usage error (exit 1) naming the flag, while bench
// judge still accepts the flag with an empty value (it resolves to the
// environment, then the default Pi path).
func TestCLIJudgeOnlyFlagsRejectedWhenPresentEmpty(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"run --judge-agent empty", []string{"run", "--judge-agent", ""}},
		{"score --judge-agent empty", []string{"score", "--judge-agent", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr, code := runCLI(t, tc.args...)
			if code != 1 {
				t.Errorf("%s: exit = %d, want 1 (usage)", tc.name, code)
			}
			if !strings.Contains(stderr, "--judge-agent") {
				t.Errorf("%s: stderr does not name the rejected flag: %q", tc.name, stderr)
			}
		})
	}

	// The accepted case: bench judge takes --judge-agent with an empty value;
	// it falls through to the environment (unset) and the default path.
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	judgeOneTree(t, flow, out)
	oldFactory := judgeAgentFactory
	t.Cleanup(func() { judgeAgentFactory = oldFactory })
	called := 0
	judgeAgentFactory = func(model, harness string, timeoutMS int64) JudgeAgent {
		called++
		return func(string) (string, error) { return judgeScoreJSON(5, 0, 2), nil }
	}
	t.Setenv("BENCH_JUDGE_AGENT", "")
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "")
	if code != 0 {
		t.Fatalf("judge with empty --judge-agent exit = %d, want 0; stderr: %s", code, stderr)
	}
	if called == 0 {
		t.Errorf("empty --judge-agent on bench judge must fall through to the default judge path")
	}
}

// TestCLIJudgeStdoutOverflowUnjudgeable closes the silent-truncation finding
// end to end: a launcher whose stdout exceeds the 4 MiB capture cap fails the
// tree as unjudgeable (exit 4) naming the truncation, instead of the capped
// (incomplete) stdout being scored as a complete judge answer. The production
// cap stays at 4 MiB; the launcher floods 5 MB and then exits 0.
func TestCLIJudgeStdoutOverflowUnjudgeable(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	launcher := filepath.Join(tmp, "flood-stdout-agent.sh")
	script := "#!/bin/sh\ncat > /dev/null\nhead -c 5000000 /dev/zero | tr '\\0' 'x'\n"
	if err := os.WriteFile(launcher, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "bench")
	judgeOneTree(t, flow, out)
	_, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "m", "--harness", "h",
		"--judge-agent", "sh "+launcher, "--judge-timeout", "60000")
	if code != 4 {
		t.Fatalf("judge with over-cap stdout exit = %d, want 4; stderr: %s", code, stderr)
	}
	if !strings.Contains(stderr, "unjudgeable") || !strings.Contains(stderr, launcher) {
		t.Errorf("stderr does not report the unjudgeable overflow launcher: %q", stderr)
	}
	if !strings.Contains(stderr, "truncat") {
		t.Errorf("stderr does not name the stdout truncation: %q", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, flow.Flow, string(ArmFaust), "01", judgeFileName)); err == nil {
		t.Errorf("an over-cap stdout must not leave a judge.json behind")
	}
}
