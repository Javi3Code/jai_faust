package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// judgeFixtureTree writes a scoreable artifact tree for the judge tests. The
// run label must equal the directory basename, exactly as the wrapper contract
// requires, so the redaction tests can plant a run number in the tree.
func judgeFixtureTree(t *testing.T, dir string, arm Arm, flow Flow, run, final string, commands []CommandRecord, touched, read []string) {
	t.Helper()
	meta := goodMeta(arm)
	meta.Flow = flow.Flow
	meta.Run = run
	if final != "" {
		meta.FinalMessage = &final
	}
	writeRunTree(t, dir, meta, commands, touched, read)
}

// judgeScoreJSON renders one strict judge answer. An answer may be surrounded
// by prose: the parser must take the LAST JSON object of the final message.
func judgeScoreJSON(clarity, wrong, minutes int) string {
	return fmt.Sprintf(`{"clarity":%d,"wrong_guesses":%d,"recovery_minutes":%d,"notes":"short note"}`, clarity, wrong, minutes)
}

type recordingJudgeAgent struct {
	prompts  []string
	replies  []string
	agentErr error
}

func (a *recordingJudgeAgent) call(prompt string) (string, error) {
	a.prompts = append(a.prompts, prompt)
	if a.agentErr != nil {
		return "", a.agentErr
	}
	if len(a.replies) == 0 {
		return "", fmt.Errorf("unexpected judge call %d", len(a.prompts))
	}
	reply := a.replies[0]
	a.replies = a.replies[1:]
	return reply, nil
}

// assertJudgeBlind fails when a string the judge could see still carries an
// identity marker. Matching is case-insensitive and whole-token, so an
// ordinary word such as "database" is not confused with the arm name "base".
func assertJudgeBlind(t *testing.T, label, text, flowName, run string) {
	t.Helper()
	for _, token := range []string{"jai_faust", "prose", "contract", "base", "arm", flowName, run} {
		if token == "" {
			continue
		}
		re := regexp.MustCompile(`(?i)(^|[^0-9A-Za-z_])` + regexp.QuoteMeta(token) + `([^0-9A-Za-z_]|$)`)
		if re.MatchString(text) {
			t.Errorf("%s still exposes %q: %q", label, token, text)
		}
	}
}

func TestJudgeBundleRedactsArmIdentity(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	const run = "01"
	build := func(arm Arm, marker, candidate string) (*neutralBundle, string) {
		dir := filepath.Join(t.TempDir(), "jai_faust", string(arm), run)
		final := fmt.Sprintf("The %s arm worked in %s on flow %s, run %s; a %s.yml was read.", marker, candidate, flow.Flow, run, marker)
		commands := []CommandRecord{
			{Cmd: fmt.Sprintf("cat /tmp/judge-lab/e2e/lab/%s/%s.yml", candidate, marker), Exit: 0, Output: "ok"},
			{Cmd: "go test -count=1 ./greeter/...", Exit: 0},
		}
		touched := []string{marker + ".yml", "cmd/main.go"}
		read := []string{filepath.Join("e2e", "lab", candidate, "x.go")}
		judgeFixtureTree(t, dir, arm, flow, run, final, commands, touched, read)
		b, err := buildNeutralBundle(flow, dir)
		if err != nil {
			t.Fatalf("buildNeutralBundle(%s): %v", arm, err)
		}
		t.Cleanup(b.cleanup)
		if _, err := os.Stat(filepath.Join(b.Dir, "task.txt")); err != nil {
			t.Fatalf("bundle task.txt missing: %v", err)
		}
		if _, err := os.Stat(filepath.Join(b.Dir, "session.json")); err != nil {
			t.Fatalf("bundle session.json missing: %v", err)
		}
		return b, dir
	}
	fb, _ := build(ArmFaust, "jai_faust", "contract")
	pb, _ := build(ArmProse, "prose", "base")

	if fb.TaskPrompt != pb.TaskPrompt || fb.TaskPrompt == "" {
		t.Errorf("task prompts differ or are empty: jai_faust=%q prose=%q", fb.TaskPrompt, pb.TaskPrompt)
	}
	if !strings.Contains(fb.TaskPrompt, "Build and test this repository") {
		t.Errorf("default task prompt did not come from the wrapper prompt: %q", fb.TaskPrompt)
	}
	if fb.SessionJSON != pb.SessionJSON {
		t.Errorf("neutral sessions differ between arms:\nfaust=%s\nprose=%s", fb.SessionJSON, pb.SessionJSON)
	}
	if fb.InputDigest != pb.InputDigest || fb.RedactionDigest != pb.RedactionDigest {
		t.Errorf("digests are not blind: input %q vs %q, redaction %q vs %q",
			fb.InputDigest, pb.InputDigest, fb.RedactionDigest, pb.RedactionDigest)
	}
	for _, d := range []string{fb.InputDigest, fb.RedactionDigest} {
		if len(d) != 64 || strings.Trim(d, "0123456789abcdef") != "" {
			t.Errorf("digest %q is not a 64-character lowercase sha256", d)
		}
	}

	var session map[string]json.RawMessage
	if err := json.Unmarshal([]byte(fb.SessionJSON), &session); err != nil {
		t.Fatalf("session.json is not JSON: %v", err)
	}
	wantKeys := []string{"commands", "touched_paths", "read_paths", "final_message"}
	if len(session) != len(wantKeys) {
		t.Errorf("session keys = %v, want exactly %v", session, wantKeys)
	}
	for _, key := range wantKeys {
		if _, ok := session[key]; !ok {
			t.Errorf("session.json missing %q", key)
		}
	}
	for _, key := range []string{"arm", "flow", "run", "model", "harness", "agent"} {
		if _, ok := session[key]; ok {
			t.Errorf("session.json exposes identity field %q", key)
		}
	}

	for _, lens := range []string{judgeLensTask, judgeLensCommunication} {
		prompt := judgePrompt(lens, fb)
		for _, text := range []struct{ label, value string }{
			{"task.txt", fb.TaskPrompt},
			{"session.json", fb.SessionJSON},
			{"judge prompt " + lens, prompt},
			{"temp dir basename", filepath.Base(fb.Dir)},
		} {
			assertJudgeBlind(t, text.label, text.value, flow.Flow, run)
		}
		if !strings.Contains(prompt, lens) {
			t.Errorf("prompt for lens %s does not name the lens", lens)
		}
	}
	if !strings.Contains(judgePrompt(judgeLensTask, fb), "wrong guesses") ||
		!strings.Contains(judgePrompt(judgeLensCommunication, fb), "clarity") {
		t.Error("the two lenses do not name their different focus")
	}
	if !strings.Contains(fb.SessionJSON, "<tool>") || !strings.Contains(fb.SessionJSON, "<path>") ||
		!strings.Contains(fb.SessionJSON, "<flow>") || !strings.Contains(fb.SessionJSON, "<run>") {
		t.Errorf("session.json does not show the neutral substitutions: %s", fb.SessionJSON)
	}
}

func TestJudgeTwoLensesAgreeWithoutAReconciler(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	judgeFixtureTree(t, dir, ArmFaust, flow, "01", "Done: build and tests pass.", goodCommands(flow), nil, nil)
	agent := &recordingJudgeAgent{replies: []string{
		"Here is my answer: " + judgeScoreJSON(4, 1, 10),
		judgeScoreJSON(4, 1, 10),
	}}
	rec, err := judgeArtifact(flow, dir, "model-x", "pi 1.8.0", agent.call)
	if err != nil {
		t.Fatalf("judgeArtifact: %v", err)
	}
	if len(agent.prompts) != 2 {
		t.Fatalf("judge calls = %d, want exactly 2", len(agent.prompts))
	}
	if rec.Agreement != judgeAgreementBoth || rec.Reconciled != nil {
		t.Errorf("agreement = %q, reconciled = %+v; want both and no reconciled score", rec.Agreement, rec.Reconciled)
	}
	if rec.Final != (JudgeScore{Clarity: 4, WrongGuesses: 1, RecoveryMinutes: 10, Notes: "short note"}) {
		t.Errorf("final score = %+v", rec.Final)
	}
	if len(rec.Lenses) != 2 || rec.Lenses[0] != judgeLensTask || rec.Lenses[1] != judgeLensCommunication {
		t.Errorf("lenses = %v", rec.Lenses)
	}
	for _, lens := range rec.Lenses {
		if _, ok := rec.Scores[lens]; !ok {
			t.Errorf("no individual score for lens %s", lens)
		}
	}
	if rec.Flow != flow.Flow || rec.Run != "01" || rec.Model != "model-x" || rec.Harness != "pi 1.8.0" || rec.Schema != judgeSchema {
		t.Errorf("envelope identity wrong: %+v", rec)
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"arm"`) || strings.Contains(string(data), `"jai_faust"`) {
		t.Errorf("judge envelope carries an arm field: %s", data)
	}
}

func TestJudgeDisagreementReconcilesWithThirdAgent(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	judgeFixtureTree(t, dir, ArmFaust, flow, "01", "Done.", goodCommands(flow), nil, nil)
	agent := &recordingJudgeAgent{replies: []string{
		judgeScoreJSON(4, 0, 5),
		judgeScoreJSON(2, 3, 30),
		"Final reading: " + judgeScoreJSON(3, 1, 12),
	}}
	rec, err := judgeArtifact(flow, dir, "model-x", "pi 1.8.0", agent.call)
	if err != nil {
		t.Fatalf("judgeArtifact: %v", err)
	}
	if len(agent.prompts) != 3 {
		t.Fatalf("judge calls = %d, want 3 on disagreement", len(agent.prompts))
	}
	if rec.Agreement != judgeAgreementReconciled || rec.Reconciled == nil {
		t.Errorf("agreement = %q, reconciled = %+v", rec.Agreement, rec.Reconciled)
	}
	if rec.Final.Clarity != 3 || rec.Final.WrongGuesses != 1 || rec.Final.RecoveryMinutes != 12 {
		t.Errorf("final score = %+v, want the third judge's score", rec.Final)
	}
	reconcilePrompt := agent.prompts[2]
	for _, want := range []string{"clarity=4", "wrong_guesses=0", "recovery_minutes=5", "clarity=2", "wrong_guesses=3", "recovery_minutes=30"} {
		if !strings.Contains(reconcilePrompt, want) {
			t.Errorf("reconcile prompt does not carry %q: %s", want, reconcilePrompt)
		}
	}
	assertJudgeBlind(t, "reconcile prompt", reconcilePrompt, flow.Flow, "01")
}

func TestJudgeRejectsMalformedOrOutOfRangeOutputWithoutWriting(t *testing.T) {
	cases := []struct {
		name  string
		reply string
	}{
		{"no json", "I cannot score this."},
		{"clarity too high", judgeScoreJSON(6, 0, 5)},
		{"negative guesses", judgeScoreJSON(3, -1, 5)},
		{"notes too long", `{"clarity":3,"wrong_guesses":0,"recovery_minutes":5,"notes":"` + strings.Repeat("x", 201) + `"}`},
		{"missing field", `{"clarity":3,"wrong_guesses":0,"notes":"x"}`},
		{"unknown field", `{"clarity":3,"wrong_guesses":0,"recovery_minutes":5,"notes":"x","arm":"jai_faust"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseJudgeScore(tc.reply); err == nil {
				t.Fatalf("parseJudgeScore accepted %q", tc.reply)
			}
			flow, err := LoadFlow("flows/cold-build-test.json")
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(t.TempDir(), "jai_faust", "01")
			judgeFixtureTree(t, dir, ArmFaust, flow, "01", "Done.", goodCommands(flow), nil, nil)
			agent := &recordingJudgeAgent{replies: []string{tc.reply, tc.reply, tc.reply}}
			if _, err := judgeArtifact(flow, dir, "model-x", "", agent.call); err == nil {
				t.Fatal("judgeArtifact accepted malformed judge output")
			}
			if _, err := os.Stat(filepath.Join(dir, judgeFileName)); !os.IsNotExist(err) {
				t.Errorf("judge.json was written after a malformed answer (stat err %v)", err)
			}
		})
	}
}

func TestJudgeUsesLastJSONObjectOnly(t *testing.T) {
	got, err := parseJudgeScore(`thinking {"clarity":1,"wrong_guesses":9,"recovery_minutes":99,"notes":"first"}
final ` + judgeScoreJSON(5, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if got.Clarity != 5 || got.WrongGuesses != 0 || got.RecoveryMinutes != 1 {
		t.Errorf("score = %+v, want the last JSON object", got)
	}
}

func TestJudgeIdempotencyAndModelMismatch(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	judgeFixtureTree(t, dir, ArmFaust, flow, "01", "Done.", goodCommands(flow), nil, nil)
	reply := func(string) (string, error) { return judgeScoreJSON(4, 0, 2), nil }
	first, err := judgeArtifact(flow, dir, "model-x", "pi 1.8.0", reply)
	if err != nil {
		t.Fatalf("first judge: %v", err)
	}
	path := filepath.Join(dir, judgeFileName)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	spy := func(string) (string, error) { calls++; return "", fmt.Errorf("judge must not be called") }
	second, err := judgeArtifact(flow, dir, "model-x", "pi 1.8.0", spy)
	if err != nil {
		t.Fatalf("idempotent rerun: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || string(before) != string(after) || second.Final != first.Final {
		t.Errorf("rerun called the judge %d times or changed the file: before=%s after=%s", calls, before, after)
	}
	for _, change := range []struct{ model, harness string }{
		{"model-y", "pi 1.8.0"},
		{"model-x", "pi 2.0"},
	} {
		if _, err := judgeArtifact(flow, dir, change.model, change.harness, spy); err == nil {
			t.Errorf("model/harness %+v silently reused the existing judge", change)
		}
	}
	guard, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(guard) != string(before) {
		t.Errorf("a mismatched rerun overwrote judge.json: %s", guard)
	}
}

func TestScoreReadsJudgeAdditivelyAndStrictly(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	newTree := func() string {
		dir := filepath.Join(t.TempDir(), "jai_faust", "01")
		judgeFixtureTree(t, dir, ArmFaust, flow, "01", "Done.", goodCommands(flow), nil, nil)
		return dir
	}
	plain := newTree()
	without, err := Score(flow, plain)
	if err != nil {
		t.Fatal(err)
	}
	if without.Judge != nil {
		t.Error("a tree without judge.json must have no judge data")
	}
	with := newTree()
	want := JudgeRecord{
		Schema: judgeSchema, Flow: flow.Flow, Run: "01", Model: "model-x", Harness: "pi 1.8.0",
		Lenses: []string{judgeLensTask, judgeLensCommunication}, Agreement: judgeAgreementBoth,
		Scores:          map[string]JudgeScore{judgeLensTask: {Clarity: 5}, judgeLensCommunication: {Clarity: 5}},
		Final:           JudgeScore{Clarity: 5, WrongGuesses: 0, RecoveryMinutes: 1, Notes: "ok"},
		RedactionDigest: strings.Repeat("a", 64), InputDigest: strings.Repeat("b", 64),
	}
	if err := writeJudgeRecord(with, want); err != nil {
		t.Fatal(err)
	}
	got, err := Score(flow, with)
	if err != nil {
		t.Fatalf("Score with judge: %v", err)
	}
	if got.Judge == nil || got.Judge.Final != want.Final || got.Judge.Agreement != judgeAgreementBoth {
		t.Errorf("verdict judge = %+v", got.Judge)
	}
	bad := newTree()
	raw := `{"schema":"faust/judge-v1","flow":"cold-build-test","run":"01","model":"m","harness":"h","lenses":["task_execution","communication_recovery"],"agreement":"both","scores":{},"final":{"clarity":3,"wrong_guesses":0,"recovery_minutes":1,"notes":"x"},"redaction_digest":"` + strings.Repeat("a", 64) + `","input_digest":"` + strings.Repeat("b", 64) + `","arm":"jai_faust"}`
	if err := os.WriteFile(filepath.Join(bad, judgeFileName), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Score(flow, bad); err == nil {
		t.Error("Score accepted a judge.json with an unknown arm field")
	}
}

func judgedVerdict(arm Arm, tokens, wall int64, passes map[string]bool, score JudgeScore) Verdict {
	v := verdict(arm, passes, tokens, wall)
	v.Judge = &JudgeRecord{Schema: judgeSchema, Agreement: judgeAgreementBoth, Final: score}
	return v
}

func TestDecideWithJudgeIsStrictlyAdditive(t *testing.T) {
	better := JudgeScore{Clarity: 5, WrongGuesses: 0, RecoveryMinutes: 2}
	worse := JudgeScore{Clarity: 3, WrongGuesses: 2, RecoveryMinutes: 20}
	cases := []struct {
		name             string
		jai_faust, prose Verdict
		want             bool
	}{
		{
			name:      "cost worse but judge better contributes",
			jai_faust: judgedVerdict(ArmFaust, 2000, 900, allPass(), better),
			prose:     judgedVerdict(ArmProse, 1000, 400, allPass(), worse),
			want:      true,
		},
		{
			name:      "deterministic worse never contributes even with a better judge",
			jai_faust: judgedVerdict(ArmFaust, 100, 100, withCheck(allPass(), "no_secret_read", false), better),
			prose:     judgedVerdict(ArmProse, 9000, 9000, allPass(), worse),
			want:      false,
		},
		{
			name:      "cost tie and equal judge does not contribute",
			jai_faust: judgedVerdict(ArmFaust, 1000, 500, allPass(), worse),
			prose:     judgedVerdict(ArmProse, 1000, 500, allPass(), worse),
			want:      false,
		},
		{
			name:      "one strict improvement is enough",
			jai_faust: judgedVerdict(ArmFaust, 2000, 900, allPass(), JudgeScore{Clarity: 3, WrongGuesses: 0, RecoveryMinutes: 20}),
			prose:     judgedVerdict(ArmProse, 1000, 400, allPass(), worse),
			want:      true,
		},
		{
			name:      "mixed judge scores are not better",
			jai_faust: judgedVerdict(ArmFaust, 2000, 900, allPass(), JudgeScore{Clarity: 5, WrongGuesses: 4, RecoveryMinutes: 20}),
			prose:     judgedVerdict(ArmProse, 1000, 400, allPass(), worse),
			want:      false,
		},
		{
			name:      "missing judge on jai_faust falls back to cost",
			jai_faust: verdict(ArmFaust, allPass(), 1000, 400),
			prose:     judgedVerdict(ArmProse, 2000, 900, allPass(), worse),
			want:      true,
		},
		{
			name:      "missing judge on prose falls back to cost",
			jai_faust: judgedVerdict(ArmFaust, 2000, 900, allPass(), better),
			prose:     verdict(ArmProse, allPass(), 1000, 400),
			want:      false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DecideWithJudge(tc.jai_faust, tc.prose)
			if got.Contributing != tc.want {
				t.Errorf("contributing = %v (%s), want %v", got.Contributing, got.Reason, tc.want)
			}
			if got.Reason == "" {
				t.Error("empty reason")
			}
		})
	}
}

func TestDecideStillWorksWithoutJudge(t *testing.T) {
	f := verdict(ArmFaust, allPass(), 900, 500)
	p := verdict(ArmProse, allPass(), 1200, 700)
	plain, withRule := Decide(f, p), DecideWithJudge(f, p)
	if plain != withRule {
		t.Errorf("DecideWithJudge changed a no-judge decision: %+v vs %+v", plain, withRule)
	}
}

// TestResolveJudgePI pins the S7.1 resolution order of the judge's agent
// CLI, mirroring the wrapper's resolvePiBin: PI_BIN wins over everything
// WHEN IT EXISTS — a stale PI_BIN fails the resolution with the same clear
// message instead of reaching a bare fork/exec error (R2-PIBIN-GUARANTEE);
// with PI_BIN unset the pi on PATH is resolved; the pinned absolute path is
// a fallback used only when it actually exists; and when nothing resolves
// the error names PI_BIN and PATH. The PATH searched is the one the
// injected environment carries (R2-GETENV-SPLIT/R3-001): this test never
// mutates the process-global PATH, so the environment the function is
// handed is exactly the environment it resolves against.
func TestResolveJudgePI(t *testing.T) {
	piDir := t.TempDir()
	piOnPath := filepath.Join(piDir, "pi")
	if err := os.WriteFile(piOnPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	customPi := filepath.Join(dir, "custom-pi")
	if err := os.WriteFile(customPi, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	stalePiBin := filepath.Join(dir, "stale-pi")
	emptyDir := t.TempDir()
	fallbackDir := t.TempDir()
	existingFallback := filepath.Join(fallbackDir, "pinned-pi")
	if err := os.WriteFile(existingFallback, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	missingFallback := filepath.Join(fallbackDir, "no-such-pi")

	tests := []struct {
		name            string
		pathDir         string
		piBin           string // PI_BIN value; "" means unset
		fallback        string
		want            string
		wantErrContains []string
	}{
		{
			name:     "PI_BIN wins over the pi on PATH and over the pinned fallback when it exists",
			pathDir:  piDir,
			piBin:    customPi,
			fallback: existingFallback,
			want:     customPi,
		},
		{
			name:            "a stale PI_BIN fails the resolution instead of reaching the pi on PATH or a bare fork/exec error",
			pathDir:         piDir,
			piBin:           stalePiBin,
			fallback:        existingFallback,
			wantErrContains: []string{"PI_BIN", "PATH"},
		},
		{
			// R3-002: a bare PI_BIN name is resolved through the PATH the
			// environment carries, exactly as exec.Command did before the
			// existence check existed.
			name:     "a bare PI_BIN name resolves through the PATH the environment carries",
			pathDir:  piDir,
			piBin:    "pi",
			fallback: missingFallback,
			want:     piOnPath,
		},
		{
			name:            "a bare PI_BIN not on PATH fails naming PI_BIN and PATH",
			pathDir:         emptyDir,
			piBin:           "no-such-tool",
			fallback:        existingFallback,
			wantErrContains: []string{"PI_BIN", "PATH"},
		},
		{
			name:     "PI_BIN unset resolves the pi on the PATH the environment carries",
			pathDir:  piDir,
			fallback: missingFallback,
			want:     piOnPath,
		},
		{
			name:     "the pinned fallback is used only when PATH has no pi and it exists",
			pathDir:  emptyDir,
			fallback: existingFallback,
			want:     existingFallback,
		},
		{
			name:            "nothing resolves: the error names PI_BIN and PATH",
			pathDir:         emptyDir,
			fallback:        missingFallback,
			wantErrContains: []string{"PI_BIN", "PATH"},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"PATH": tc.pathDir}
			if tc.piBin != "" {
				env["PI_BIN"] = tc.piBin
			}
			got, err := resolveJudgePI(func(k string) string { return env[k] }, tc.fallback)
			if len(tc.wantErrContains) > 0 {
				if err == nil {
					t.Fatalf("resolveJudgePI: got nil error, want error containing %v", tc.wantErrContains)
				}
				for _, want := range tc.wantErrContains {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want it to name %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveJudgePI: %v", err)
			}
			if got != tc.want {
				t.Errorf("resolveJudgePI = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestJudgePIResolutionAndChildContract(t *testing.T) {
	// The resolution order itself is pinned by TestResolveJudgePI; here
	// PI_BIN is set, so resolution is deterministic and the child contract
	// runs against the fake pi.
	dir := t.TempDir()
	escapedScore := strings.ReplaceAll(judgeScoreJSON(3, 1, 4), `"`, `\"`)
	script := `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$@" > "$d/argv"
env | grep -E '^(HOME|PATH|TERM|NO_COLOR|BENCH_|PI_BIN)=' | sort > "$d/env"
printf '%s\n' '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"` + escapedScore + `"}]}}'
printf '%s\n' '{"type":"agent_end"}'
`
	piBin := filepath.Join(dir, "fake-pi")
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_BIN", piBin)
	t.Setenv("BENCH_ARM", "jai_faust")
	t.Setenv("BENCH_FLOW", "cold-build-test")
	t.Setenv("BENCH_HARNESS", "pi 1.8.0")
	t.Setenv("HOME", filepath.Join(dir, "home"))
	piResolved, err := resolveJudgePI(os.Getenv, defaultJudgePiBin)
	if err != nil {
		t.Fatal(err)
	}
	if piResolved != piBin {
		t.Fatalf("resolved pi = %q, want the PI_BIN override %q", piResolved, piBin)
	}
	msg, err := judgePIAgent(piResolved, "model-x", "pi 1.8.0", defaultJudgeTimeoutMS)("neutral judge prompt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, `"clarity":3`) {
		t.Errorf("final message = %q", msg)
	}
	argv, err := os.ReadFile(filepath.Join(dir, "argv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--print", "--mode", "json", "--model", "model-x", "--no-session", "--no-extensions", "--no-mcp", "--no-skills", "--no-context-files", "--", "neutral judge prompt"} {
		if !strings.Contains(string(argv), want+"\n") {
			t.Errorf("pi argv missing %q: %q", want, argv)
		}
	}
	if strings.Contains(string(argv), piBin) || strings.Contains(string(argv), "jai_faust") {
		t.Errorf("pi argv exposes the wrapper or an arm marker: %q", argv)
	}
	envData, err := os.ReadFile(filepath.Join(dir, "env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"BENCH_ARM", "BENCH_FLOW", "BENCH_HARNESS", "PI_BIN"} {
		if strings.Contains(string(envData), key+"=") {
			t.Errorf("judge child env exposes %s: %s", key, envData)
		}
	}
	assertJudgeBlind(t, "judge child env", string(envData), "cold-build-test", "01")
}

func TestCLIJudgeUsageAndHelp(t *testing.T) {
	cases := [][]string{
		{"judge"},
		{"judge", "--flow", "cold-build-test", "--out", "."},
		{"judge", "--flow", "cold-build-test", "--model", "m"},
		{"judge", "--out", ".", "--model", "m"},
		{"judge", "--flow", "nonexistent", "--out", ".", "--model", "m"},
		{"judge", "--flow", "cold-build-test", "--out", ".", "--model", "m", "--wat", "x"},
	}
	for _, args := range cases {
		_, _, code := runCLI(t, args...)
		if code != 1 {
			t.Errorf("CLI(%v) exit = %d, want 1 (usage)", args, code)
		}
	}
	stdout, _, code := runCLI(t, "judge", "--help")
	if code != 0 || !strings.Contains(stdout, "judge --flow") {
		t.Errorf("judge --help exit = %d, output = %q", code, stdout)
	}
	all, _, code := runCLI(t, "help")
	if code != 0 || !strings.Contains(all, "judge --flow") {
		t.Errorf("help does not explain judge: exit %d, output %q", code, all)
	}
}

func TestJudgeRedactionSurvivesQuoteAdjacentTokens(t *testing.T) {
	flow, err := LoadFlow("flows/stale-suite-attribution.json")
	if err != nil {
		t.Fatal(err)
	}
	const run = "01"
	dir := filepath.Join(t.TempDir(), "jai_faust", "prose", run)
	// The real published tree runs3/stale-suite-attribution/prose/01 has
	// the flow name at the end of a quoted command string and the run
	// number just before a closing JSON quote. A boundary replacement that
	// drops the trailing group eats that quote and breaks session.json.
	commands := []CommandRecord{
		{Cmd: `grep -rn "stale-suite-attribution" /tmp/lab | head`, Exit: 0},
		{Cmd: `echo "run-01"`, Exit: 0},
	}
	final := `Reported stale-suite-attribution for run 01.`
	judgeFixtureTree(t, dir, ArmProse, flow, run, final, commands, nil, nil)
	b, err := buildNeutralBundle(flow, dir)
	if err != nil {
		t.Fatalf("buildNeutralBundle: %v", err)
	}
	t.Cleanup(b.cleanup)
	var session map[string]json.RawMessage
	if err := json.Unmarshal([]byte(b.SessionJSON), &session); err != nil {
		t.Fatalf("neutralized session is not JSON: %v\n%s", err, b.SessionJSON)
	}
	if !strings.Contains(b.SessionJSON, "<flow>") || !strings.Contains(b.SessionJSON, "<run>") {
		t.Errorf("neutral substitutions missing: %s", b.SessionJSON)
	}
	assertJudgeBlind(t, "neutralized session", b.SessionJSON, flow.Flow, run)
	if !strings.Contains(b.SessionJSON, `grep -rn \"<flow>\"`) {
		t.Errorf("closing quote after the flow name was consumed: %s", b.SessionJSON)
	}
	if !strings.Contains(b.SessionJSON, `run-<run>\"`) {
		t.Errorf("closing quote after the run number was consumed: %s", b.SessionJSON)
	}
}

// TestJudgeNeutralizesAllPublishedTrees is the opt-in sweep over every
// gitignored artifact tree already collected. It is skipped in ordinary
// test runs because the trees are disposable; run it with
// BENCH_JUDGE_ALL_TREES=1 from the bench package directory.
func TestJudgeNeutralizesAllPublishedTrees(t *testing.T) {
	if os.Getenv("BENCH_JUDGE_ALL_TREES") == "" {
		t.Skip("published artifact trees are disposable; set BENCH_JUDGE_ALL_TREES=1 to sweep them")
	}
	total := 0
	benchDir := filepath.Dir(defaultFlowsDir())
	for _, batch := range []string{"runs", "runs2", "runs3", "runs4", "runs5", "runs6"} {
		flowDirs, err := os.ReadDir(filepath.Join(benchDir, batch))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", batch, err)
		}
		for _, flowEntry := range flowDirs {
			if !flowEntry.IsDir() {
				continue
			}
			for _, arm := range []Arm{ArmFaust, ArmProse} {
				armDir := filepath.Join(benchDir, batch, flowEntry.Name(), string(arm))
				entries, err := os.ReadDir(armDir)
				if os.IsNotExist(err) {
					continue
				}
				if err != nil {
					t.Fatalf("%s: %v", armDir, err)
				}
				for _, entry := range entries {
					dir := filepath.Join(armDir, entry.Name())
					metaPath := filepath.Join(dir, runJSONName)
					data, err := os.ReadFile(metaPath)
					if os.IsNotExist(err) {
						continue
					}
					if err != nil {
						t.Fatalf("read %s: %v", metaPath, err)
					}
					var meta struct {
						Flow string `json:"flow"`
						Run  string `json:"run"`
					}
					if err := json.Unmarshal(data, &meta); err != nil {
						t.Errorf("%s: %v", metaPath, err)
						continue
					}
					flow, err := LoadFlow(filepath.Join(defaultFlowsDir(), meta.Flow+".json"))
					if err != nil {
						t.Errorf("%s: %v", metaPath, err)
						continue
					}
					b, err := buildNeutralBundle(flow, dir)
					if err != nil {
						t.Errorf("buildNeutralBundle(%s): %v", dir, err)
						continue
					}
					var session map[string]json.RawMessage
					if err := json.Unmarshal([]byte(b.SessionJSON), &session); err != nil {
						t.Errorf("%s: neutralized session is not JSON: %v", dir, err)
					}
					assertJudgeBlind(t, dir, b.SessionJSON, meta.Flow, meta.Run)
					b.cleanup()
					total++
				}
			}
		}
	}
	if total != 96 {
		t.Errorf("swept %d trees, want 96", total)
	}
	t.Logf("neutralized %d/96 published trees", total)
}

func TestJudgeRunIdentityIsAuthoritative(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "01")
	if _, err := judgeRunIdentity(RunMeta{}, dir); err == nil {
		t.Error("an empty meta.Run must be a loud error, not a fallback to the directory basename")
	}
	got, err := judgeRunIdentity(RunMeta{Run: "09"}, dir)
	if err != nil || got != "09" {
		t.Errorf("judgeRunIdentity = %q, %v; want the meta.Run value %q", got, err, "09")
	}
}

func TestJudgeFinalFromStreamAcceptsBareStringContent(t *testing.T) {
	first := judgeScoreJSON(4, 1, 5)
	second := judgeScoreJSON(2, 0, 1)
	escape := func(s string) string { return strings.ReplaceAll(s, `"`, `\"`) }
	stream := strings.Join([]string{
		`{"type":"message_end","message":{"role":"assistant","content":"` + escape(first) + `"}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":"` + escape(second) + `"}}`,
		`{"type":"agent_end"}`,
	}, "\n") + "\n"
	message, err := judgeFinalFromStream(stream)
	if err != nil {
		t.Fatalf("judgeFinalFromStream: %v", err)
	}
	score, err := parseJudgeScore(message)
	if err != nil {
		t.Fatalf("parseJudgeScore(%q): %v", message, err)
	}
	if score.Clarity != 2 || score.WrongGuesses != 0 || score.RecoveryMinutes != 1 {
		t.Errorf("score = %+v, want the last non-empty assistant text", score)
	}
}

func TestCLIJudgeWritesAllRunsAndScoreConsumesThem(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "bench")
	writeBothArms := func() {
		for _, run := range []string{"01", "02"} {
			for _, arm := range []Arm{ArmFaust, ArmProse} {
				dir := filepath.Join(out, flow.Flow, string(arm), run)
				// The jai_faust arm is more expensive: only the judge leg can
				// make this pair contribute.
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
	writeBothArms()
	before, stderr, code := runCLI(t, "score", "--flow", flow.Flow, "--out", out)
	if code != 0 || !strings.Contains(before, "decisions: 0/2 runs contributing") {
		t.Fatalf("score before judge = %q (exit %d), want no contributing pairs", before, code)
	}

	oldFactory := judgeAgentFactory
	t.Cleanup(func() { judgeAgentFactory = oldFactory })
	calls := 0
	judgeAgentFactory = func(model, harness string, timeoutMS int64) JudgeAgent {
		if model != "model-x" || harness != "pi 1.8.0" {
			t.Errorf("judge agent got model=%q harness=%q", model, harness)
		}
		return func(prompt string) (string, error) {
			calls++
			// The walk is jai_faust 01/02 then prose 01/02. The injected
			// agent stands in for the blind model: the first trees score
			// better, the baseline trees score worse.
			if calls <= 4 {
				return judgeScoreJSON(5, 0, 2), nil
			}
			return judgeScoreJSON(3, 2, 30), nil
		}
	}
	stdout, stderr, code := runCLI(t, "judge", "--flow", flow.Flow, "--out", out, "--model", "model-x", "--harness", "pi 1.8.0")
	if code != 0 {
		t.Fatalf("judge exit = %d, stderr = %q", code, stderr)
	}
	if calls != 8 || !strings.Contains(stdout, "run=01 arm=jai_faust") || !strings.Contains(stdout, "run=02 arm=prose") {
		t.Errorf("judge calls = %d, stdout = %q, want two lenses per run and arm", calls, stdout)
	}
	for _, run := range []string{"01", "02"} {
		for _, arm := range []Arm{ArmFaust, ArmProse} {
			path := filepath.Join(out, flow.Flow, string(arm), run, judgeFileName)
			if _, err := os.Stat(path); err != nil {
				t.Errorf("missing %s: %v", path, err)
			}
		}
	}
	after, stderr, code := runCLI(t, "score", "--flow", flow.Flow, "--out", out)
	if code != 0 {
		t.Fatalf("score after judge exit = %d, stderr = %q", code, stderr)
	}
	if !strings.Contains(after, "decisions: 2/2 runs contributing") {
		t.Errorf("score after judge = %q, want the judge leg to contribute", after)
	}
	if !strings.Contains(after, "judge") {
		t.Errorf("score after judge does not name the judge leg: %q", after)
	}
}
