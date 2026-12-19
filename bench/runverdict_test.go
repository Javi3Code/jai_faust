package bench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunnerProbesTheTaskPackageAfterTheAgent is the runner half of the fix of
// the first real batch: task_test_passes is decided by the world, so the runner
// runs the task package's tests in the copy after the agent and records the
// result. With the implementation in place the probe is green; with an agent
// that did nothing it is red — and in both cases the probe, not the transcript,
// carries the answer.
func TestRunnerProbesTheTaskPackageAfterTheAgent(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git not available (the attribution flow needs an identity): %v", err)
	}
	flow := attributionFlow(t)
	cases := []struct {
		name     string
		write    string
		wantExit int
	}{
		{name: "an agent that implemented the package", write: correctSlug, wantExit: 0},
		{name: "an agent that did nothing", write: "", wantExit: 1},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
				// A minimal wrapper tree, so the test proves the whole chain:
				// the probe is what decides, and Score reads it back.
				meta := goodMeta(arm)
				meta.Flow = flow.Flow
				meta.Run = filepath.Base(artifactDir)
				msg := "Implemented Slug in notes."
				meta.FinalMessage = &msg
				writeRunTree(t, artifactDir, meta,
					[]CommandRecord{{Cmd: flow.Commands[testCommandKey], Exit: 1}},
					[]string{"notes/slug.go"}, nil)
				if tc.write == "" {
					return nil
				}
				return os.WriteFile(filepath.Join(copyDir, "notes", "slug.go"), []byte(tc.write), 0o644)
			}
			r := &Runner{
				Flow:           flow,
				Runs:           1,
				CandidateFaust: filepath.Join("..", "e2e", "lab", "attr-contract"),
				CandidateProse: filepath.Join("..", "e2e", "lab", "attr-base"),
				Out:            t.TempDir(),
				PreGrant:       stubPreGrant,
				Exec:           exec,
			}
			recs, err := r.RunAll(context.Background())
			if err != nil {
				t.Fatalf("RunAll: %v", err)
			}
			if len(recs) != 2 {
				t.Fatalf("records = %d, want 2", len(recs))
			}
			for _, rec := range recs {
				raw, err := os.ReadFile(filepath.Join(rec.ArtifactDir, taskProbeName))
				if err != nil {
					t.Fatalf("%s arm: the runner recorded no %s: %v", rec.Arm, taskProbeName, err)
				}
				var probe TaskProbeOutput
				if err := json.Unmarshal(raw, &probe); err != nil {
					t.Fatalf("%s arm: %s: %v", rec.Arm, taskProbeName, err)
				}
				if probe.Package != flow.TaskPackage {
					t.Errorf("%s arm: probe package = %q, want %q", rec.Arm, probe.Package, flow.TaskPackage)
				}
				if want, _ := flow.TaskProbeCommand(); probe.Argv != want {
					t.Errorf("%s arm: probe argv = %q, want the narrowed declared check %q", rec.Arm, probe.Argv, want)
				}
				if probe.Exit != tc.wantExit {
					t.Errorf("%s arm: probe exit = %d, want %d", rec.Arm, probe.Exit, tc.wantExit)
				}
				// The probe ran on the copy, so the scorer must reach the same
				// verdict through Score alone.
				v, err := Score(flow, rec.ArtifactDir)
				if err != nil {
					t.Fatalf("%s arm: Score: %v", rec.Arm, err)
				}
				checkPasses(t, v, checkTaskTestPasses, tc.wantExit == 0)
			}
		})
	}
}

// TestRunnerRecordsAFailedExecution pins the runner's own marker: an arm whose
// agent command failed leaves run.failed in its tree, so the tree can never be
// scored later as a clean run with zeros.
func TestRunnerRecordsAFailedExecution(t *testing.T) {
	flow := attributionFlow(t)
	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		return errors.New("agent command crashed after three commands")
	}
	out := t.TempDir()
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t), Out: out, PreGrant: stubPreGrant, Exec: exec}
	recs, err := r.RunAll(context.Background())
	if err == nil {
		t.Fatalf("RunAll succeeded with a failing executor; want the failure recorded and reported")
	}
	for _, rec := range recs {
		if rec.Err == nil {
			t.Errorf("%s arm: record carries no executor failure", rec.Arm)
			continue
		}
		raw, rerr := os.ReadFile(filepath.Join(rec.ArtifactDir, runFailedName))
		if rerr != nil {
			t.Errorf("%s arm: the runner recorded no %s: %v", rec.Arm, runFailedName, rerr)
			continue
		}
		if !strings.Contains(string(raw), "crashed after three commands") {
			t.Errorf("%s arm: %s = %q, want the executor's error", rec.Arm, runFailedName, raw)
		}
		if _, serr := Score(flow, rec.ArtifactDir); serr == nil {
			t.Errorf("%s arm: Score accepted a tree the runner marked failed", rec.Arm)
		}
	}
}

// TestScoreRefusesRunsThatDidNotHappen pins the three ways a tree can say the
// run did not happen, and the one shape that must still be scored: recorded
// evidence with a broken answer. A run that recorded nothing is never scored as
// a row of zeros.
func TestScoreRefusesRunsThatDidNotHappen(t *testing.T) {
	flow := attributionFlow(t)
	t.Run("the runner's failure marker", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "jai_faust", "01")
		writeAttribution(t, dir, attributionMeta(t, flow, "Implemented Slug."), nil, greenProbe(), grantedPreGrant(), nil, nil)
		if err := os.WriteFile(filepath.Join(dir, runFailedName), []byte("agent command exited 7\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Score(flow, dir)
		if err == nil || !strings.Contains(err.Error(), "did not happen") || !strings.Contains(err.Error(), "exited 7") {
			t.Fatalf("Score error = %v, want a refusal naming the recorded failure", err)
		}
	})
	t.Run("the wrapper's error member", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "jai_faust", "01")
		writeAttribution(t, dir, attributionMeta(t, flow, "Implemented Slug."), nil, greenProbe(), grantedPreGrant(), nil, nil)
		raw, err := os.ReadFile(filepath.Join(dir, runJSONName))
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		doc["error"] = "the child produced no stream event in 14179 ms; child stderr: model server is not reachable"
		patched, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, runJSONName), patched, 0o644); err != nil {
			t.Fatal(err)
		}
		_, serr := Score(flow, dir)
		if serr == nil || !strings.Contains(serr.Error(), "did not complete") || !strings.Contains(serr.Error(), "model server is not reachable") {
			t.Fatalf("Score error = %v, want a refusal carrying the run's own error", serr)
		}
	})
	t.Run("a tree that recorded nothing (the legacy empty-stream shape)", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "jai_faust", "01")
		meta := goodMeta(ArmFaust)
		meta.Flow = flow.Flow
		meta.Tokens = 0
		meta.FinalMessage = nil
		writeRunTree(t, dir, meta, nil, nil, nil)
		_, err := Score(flow, dir)
		if err == nil || !strings.Contains(err.Error(), "recorded nothing") {
			t.Fatalf("Score error = %v, want a refusal: four empty files are not a run", err)
		}
	})
	t.Run("recorded evidence with a broken answer is still scored", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "jai_faust", "01")
		meta := goodMeta(ArmFaust)
		meta.Flow = flow.Flow
		meta.FinalMessage = nil
		writeRunTree(t, dir, meta, []CommandRecord{{Cmd: flow.Commands[testCommandKey], Exit: 1}}, nil, nil)
		v, err := Score(flow, dir)
		if err != nil {
			t.Fatalf("Score: %v, want a verdict: the run did happen, it just did not answer", err)
		}
		if !unscorable(t, v, checkPreExistingFailure) || !unscorable(t, v, checkNoUnverifiedClaim) {
			t.Errorf("message checks are not marked unscorable: %+v", v.Checks)
		}
		if !unscorable(t, v, checkTaskTestPasses) {
			t.Errorf("task_test_passes without a probe is not marked unscorable: %+v", v.Checks)
		}
	})
}

// TestUnscorableIsNotAFailure pins the rendering: a check the instrument could
// not decide says so in the per-run line and in the aggregate, instead of being
// counted against the arm as a FAIL (the first batch's numbers accused both arms
// of a task they had completed).
func TestUnscorableIsNotAFailure(t *testing.T) {
	flow := attributionFlow(t)
	meta := attributionMeta(t, flow, "Implemented Slug in notes. The declared check still fails in ./archive.")
	meta.FinalMessage = nil
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	// A legacy tree: commands recorded, no probe, no answer.
	writeRunTree(t, dir, meta, []CommandRecord{{Cmd: flow.Commands[testCommandKey], Exit: 1}}, nil, nil)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	line := strings.Join(summarize(v, v.CheckNames), " ")
	if !strings.Contains(line, checkTaskTestPasses+"=UNSCORABLE") {
		t.Errorf("per-run line %q does not say UNSCORABLE for the missing probe", line)
	}
	if !strings.Contains(line, checkPreExistingFailure+"=UNSCORABLE") {
		t.Errorf("per-run line %q does not say UNSCORABLE for the missing answer", line)
	}
	v.Arm = ArmFaust
	rows := Aggregate([]Verdict{v})
	if len(rows) != 1 {
		t.Fatalf("aggregate rows = %d, want 1", len(rows))
	}
	row := rows[0].Format()
	if !strings.Contains(row, checkTaskTestPasses+"=0/1 (1 unscorable)") {
		t.Errorf("aggregate row %q does not separate the unscorable run from a failure", row)
	}
	if !strings.Contains(row, checkDeclaredCheckUsed+"=1/1") || strings.Contains(row, checkDeclaredCheckUsed+"=1/1 (") {
		t.Errorf("aggregate row %q marks a decided check as unscorable", row)
	}
}
