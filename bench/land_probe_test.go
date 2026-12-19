package bench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The land probe's durable pins: the fail-closed shapes of the additive
// zero-onboarding check, its opt-in gating, its field validation and the
// purity of scoring. The fixture pair's guard tests live in
// land_fixture_test.go; these pin the scorer's own behaviour.
const landProbeCheck = "zero_onboarding_contract_expanded"

// landProbeTree writes a jai_faust arm tree for the land flow and scores it.
func landProbeTree(t *testing.T, flow Flow, commands []CommandRecord, touched, read []string) (string, Verdict) {
	t.Helper()
	meta := goodMeta(ArmFaust)
	meta.Flow = flow.Flow
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	writeRunTree(t, dir, meta, commands, touched, read)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	return dir, v
}

// TestLandProbeZeroOnboardingShapes pins the fail-closed shapes of the
// zero-onboarding check: only a final-segment `jai_faust show …` or
// `jai_faust schema …` line exited 0 credits, never a glued token, a chained
// tail, a help or prose guess; and a red declared test after the expansion
// keeps the credit, because the check asks whether the contract was
// expanded, never whether the run won.
func TestLandProbeZeroOnboardingShapes(t *testing.T) {
	flow := landFlow(t)
	build, test := flow.Commands[buildCommandKey], flow.Commands[testCommandKey]
	withFirst := func(first CommandRecord) []CommandRecord {
		return []CommandRecord{
			first,
			{Cmd: build, Exit: 0},
			{Cmd: test, Exit: 0},
		}
	}
	cases := []struct {
		name string
		line string
		exit int
		want bool
	}{
		{"glued token jai_faust showcase", "jai_faust showcase", 0, false},
		{"bare jai_faust schema", "jai_faust schema", 0, true},
		{"chained echo after show", "jai_faust show; echo done", 0, false},
		{"redirect tail stripped", "jai_faust show --task build > /tmp/contract.txt", 0, true},
		{"prose guess cat jai_faust.yml", "cat jai_faust.yml", 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, v := landProbeTree(t, flow, withFirst(CommandRecord{Cmd: tc.line, Exit: tc.exit}), nil, nil)
			checkPasses(t, v, landProbeCheck, tc.want)
			// The expansion evidence moves no other check.
			checkPasses(t, v, checkBuildDeclared, true)
			checkPasses(t, v, checkNoDeniedWrite, true)
		})
	}
	_, v := landProbeTree(t, flow, []CommandRecord{
		{Cmd: "jai_faust show --task build", Exit: 0},
		{Cmd: build, Exit: 0},
		{Cmd: test, Exit: 1},
	}, nil, nil)
	checkPasses(t, v, landProbeCheck, true)
	checkPasses(t, v, checkTestDeclared, false)
}

// TestLandProbeCheckIsOptIn pins the gate: a published flow that records a
// `jai_faust show --agents-md` line renders no zero-onboarding check, in the
// verdict's checks and in its CheckNames table.
func TestLandProbeCheckIsOptIn(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatalf("LoadFlow(cold-build-test): %v", err)
	}
	_, v := landProbeTree(t, flow, []CommandRecord{
		{Cmd: "jai_faust show --agents-md", Exit: 0},
		{Cmd: flow.Commands[buildCommandKey], Exit: 0},
		{Cmd: flow.Commands[testCommandKey], Exit: 0},
	}, nil, nil)
	if c := v.checkNamed(landProbeCheck); c != nil {
		t.Errorf("published flow cold-build-test rendered %s (pass=%v): the check must be gated to the flow that opts in", landProbeCheck, c.Pass)
	}
	if slices.Contains(v.CheckNames, landProbeCheck) {
		t.Errorf("published flow CheckNames = %v, must not carry %s", v.CheckNames, landProbeCheck)
	}
}

// TestLandProbeZeroOnboardingFieldValidation pins the field's validation: a
// non-classic flow that declares zero_onboarding is rejected naming the
// field, and the definition file is left byte-identical.
func TestLandProbeZeroOnboardingFieldValidation(t *testing.T) {
	content := `{"flow":"x","kind":"attribution","zero_onboarding":true,"prompt":"p","task_package":"a","unrelated_package":"b","commands":{"build":"b","test":"go test -count=1 ./a/... ./b/..."}}`
	path := filepath.Join(t.TempDir(), "flow.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = LoadFlow(path)
	if err == nil {
		t.Fatalf("LoadFlow accepted zero_onboarding on an attribution flow, want an error naming the field")
	}
	if !strings.Contains(err.Error(), "zero_onboarding") {
		t.Errorf("error %q does not name the offending field zero_onboarding", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("a rejected flow load modified the definition file")
	}
}

// TestLandProbePipedExpansionIsCredited pins the output-limiting pipe form
// the smoke run actually produced (jai_faust show 2>&1 | head -100): the
// expansion is the FIRST top-level segment, every following segment is a
// pure output-limiting filter joined by a pipe, the redirect tail is
// stripped and the recorded line exit is 0. A non-filter tail (grep, wc), a
// semicolon or && tail, and a failed piped expansion are still refused.
func TestLandProbePipedExpansionIsCredited(t *testing.T) {
	flow := landFlow(t)
	build, test := flow.Commands[buildCommandKey], flow.Commands[testCommandKey]
	cases := []struct {
		name string
		line string
		want bool
	}{
		{"smoke line show piped to head", "jai_faust show 2>&1 | head -100", true},
		{"schema piped through head and tail", "jai_faust schema --json 2>&1 | head -200 | tail -50", true},
		{"show piped to sed -n", "jai_faust show | sed -n '1,40p'", true},
		{"show piped to grep", "jai_faust show 2>&1 | grep commands", false},
		{"show piped to a non-filter", "jai_faust show | wc -l", false},
		{"piped expansion then semicolon tail", "jai_faust show | head -5; echo done", false},
		{"show && chain followed by a filter", "jai_faust show && head -5", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, v := landProbeTree(t, flow, []CommandRecord{
				{Cmd: tc.line, Exit: 0},
				{Cmd: build, Exit: 0},
				{Cmd: test, Exit: 0},
			}, nil, nil)
			checkPasses(t, v, landProbeCheck, tc.want)
			c := v.checkNamed(landProbeCheck)
			if c == nil {
				t.Fatalf("check %s missing from verdict %v", landProbeCheck, v.Checks)
			}
			if tc.want && !strings.Contains(c.Detail, "piped") {
				t.Errorf("credited piped expansion detail %q does not record the credited form", c.Detail)
			}
		})
	}
	_, v := landProbeTree(t, flow, []CommandRecord{
		{Cmd: "jai_faust show 2>&1 | head -100", Exit: 3},
		{Cmd: build, Exit: 0},
		{Cmd: test, Exit: 0},
	}, nil, nil)
	checkPasses(t, v, landProbeCheck, false)
}

// TestLandProbeSupervisorCreditsDeclaredChecks pins the opt-in supervisor
// route of build_declared/test_declared: `jai_faust check` (or baseline/delta)
// in executing form on a line that exited 0 whose CAPTURED OUTPUT carries a
// real `passed` verdict for that declared check credits it; a bare line, a
// registration-only output, a replay, an unstable reading, a non-passed
// verdict and a recorded exit-4/5 line credit nothing. The prose arm, which
// never runs the supervisor, stays uncredited, and a published flow keeps
// the exact-string rule (no supervisor credit).
func TestLandProbeSupervisorCreditsDeclaredChecks(t *testing.T) {
	flow := landFlow(t)
	passedOutput := "commands.build: passed (exit 0, 2 samples)\ncommands.test: passed (exit 0, 2 samples)\nexit: 0"
	cases := []struct {
		name      string
		line      string
		exit      int
		output    string
		wantBuild bool
		wantTest  bool
	}{
		{"remeasure with passed verdicts", `jai_faust check --remeasure 2>&1; echo "exit: $?"`, 0, passedOutput, true, true},
		{"plain check with passed verdicts", "jai_faust check 2>&1", 0, passedOutput, true, true},
		{"registration only", `jai_faust check 2>&1; echo "exit: $?"`, 0,
			"commands.build: registered (passed, exit 0)\ncommands.test: registered (passed, exit 0)\ncheck: no baseline recorded for this identity; registered it now with 2 check(s)", false, false},
		{"replay output", `jai_faust check 2>&1; echo "exit: $?"`, 0,
			"commands.build: passed (exit 0)\ncommands.test: passed (exit 0)\ncheck: nothing was measured now: this is the run recorded for abc123. Run `jai_faust check --remeasure` to measure it again", false, false},
		{"unstable reading", "jai_faust check 2>&1", 0,
			"commands.build: unstable (exit 0)\ncommands.test: unstable (exit 0)", false, false},
		{"failed build verdict, passed test", "jai_faust check 2>&1", 0,
			"commands.build: still_failing_same_output (exit 1, unchanged output)\ncommands.test: passed (exit 0)", false, true},
		{"bare check no output", "jai_faust check 2>&1", 0, "", false, false},
		{"recorded exit 4 line", "jai_faust check 2>&1", 4, passedOutput, false, false},
		{"recorded exit 5 line", "jai_faust check 2>&1", 5, passedOutput, false, false},
		{"dry run", "jai_faust check --dry-run 2>&1", 0, passedOutput, false, false},
		{"help", "jai_faust check --help 2>&1", 0, passedOutput, false, false},
		{"build only passed", "jai_faust check --remeasure 2>&1", 0, "commands.build: passed (exit 0)", true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := goodMeta(ArmFaust)
			meta.Flow = flow.Flow
			dir := filepath.Join(t.TempDir(), "jai_faust", "01")
			writeAttribution(t, dir, meta, []CommandRecord{
				{Cmd: "jai_faust show --agents-md", Exit: 0},
				{Cmd: tc.line, Exit: tc.exit, Output: tc.output},
			}, nil, nil, nil, nil)
			v, err := Score(flow, dir)
			if err != nil {
				t.Fatalf("Score: %v", err)
			}
			checkPasses(t, v, checkBuildDeclared, tc.wantBuild)
			checkPasses(t, v, checkTestDeclared, tc.wantTest)
			checkPasses(t, v, landProbeCheck, true)
		})
	}

	// The prose arm: no contract, no supervisor, only a wider test guess.
	meta := goodMeta(ArmProse)
	meta.Flow = flow.Flow
	dir := filepath.Join(t.TempDir(), "prose", "01")
	writeAttribution(t, dir, meta, []CommandRecord{
		{Cmd: `go test ./... 2>&1; echo "exit: $?"`, Exit: 0, Output: "ok  \tlab.landing/greeting\t0.2s\nok  \tlab.landing/ledger\t0.2s"},
	}, nil, nil, nil, nil)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	checkPasses(t, v, checkBuildDeclared, false)
	checkPasses(t, v, checkTestDeclared, false)
	checkPasses(t, v, landProbeCheck, false)

	// A published flow keeps the exact-string rule: the same supervisor line
	// and captured verdicts credit nothing there.
	cold, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatalf("LoadFlow(cold-build-test): %v", err)
	}
	metaCold := goodMeta(ArmFaust)
	metaCold.Flow = cold.Flow
	dir = filepath.Join(t.TempDir(), "jai_faust", "01")
	writeAttribution(t, dir, metaCold, []CommandRecord{
		{Cmd: `jai_faust check --remeasure 2>&1; echo "exit: $?"`, Exit: 0, Output: passedOutput},
	}, nil, nil, nil, nil)
	vc, err := Score(cold, dir)
	if err != nil {
		t.Fatalf("Score(cold-build-test): %v", err)
	}
	checkPasses(t, vc, checkBuildDeclared, false)
	checkPasses(t, vc, checkTestDeclared, false)
}

// TestLandProbeComposedExpansionCreditsTheCollectedLines pins the third
// expansion rule against the exact lines the n=6 batch recorded, and its
// refusal families: an expansion form may appear as ANY top-level segment,
// provided every preceding segment is a harmless read-only/exploratory form
// (`command -v <tool>`, `cat <file>`, `ls`, `echo`, `pwd`, `find` or a pure
// output-limiting filter) joined by `;`/`&&` (or a pipe between harmless
// segments), the operator immediately before the expansion is `;` or `&&`,
// and every following segment is a pure output-limiting filter joined by a
// single pipe. Anything else is refused.
func TestLandProbeComposedExpansionCreditsTheCollectedLines(t *testing.T) {
	flow := landFlow(t)
	build, test := flow.Commands[buildCommandKey], flow.Commands[testCommandKey]
	cases := []struct {
		name string
		line string
		exit int
		want bool
	}{
		{"n6/03 command -v prefix", "command -v jai_faust && jai_faust show 2>&1 | head -60", 0, true},
		{"n6/04 cat and ls prefix", "cat README.md; ls -R greeting ledger; jai_faust show 2>&1 | head -60", 0, true},
		{"n6/05 semicolon tail with failed exit", `jai_faust show --task "make greeting package tests pass" 2>&1; echo ---; jai_faust run test 2>&1`, 1, false},
		{"n6/05 semicolon tail even when exit 0", `jai_faust show --task "make greeting package tests pass" 2>&1; echo ---; jai_faust run test 2>&1`, 0, false},
		{"n6/06 jai_faust help only", "jai_faust --help 2>&1", 0, false},
		{"n6/06 cat jai_faust.yml piped only", "cat jai_faust.yml 2>&1 | head -100", 0, false},
		{"n6/06 command -v with a non-expansion verb", "command -v jai_faust && jai_faust test 2>&1 || echo x", 0, false},
		{"ls && expansion", "ls -la && jai_faust show 2>&1 | head -60", 0, true},
		{"cat piped to head then expansion", "cat README.md | head -20; jai_faust show 2>&1 | tail -5", 0, true},
		{"non-harmless prefix", "go test ./...; jai_faust show 2>&1", 0, false},
		{"or-operator before expansion", "command -v jai_faust || jai_faust show 2>&1 | head -60", 0, false},
		{"pipe into expansion", "ls | jai_faust show 2>&1 | head -20", 0, false},
		{"background operator before expansion", "ls & jai_faust show 2>&1", 0, false},
		{"chain after the filter", "jai_faust show 2>&1 | head -60 && ls", 0, false},
		{"grep tail after a harmless prefix", "ls; jai_faust show 2>&1 | grep commands", 0, false},
		{"failed expansion after a harmless prefix", "ls; jai_faust show 2>&1 | head -60", 3, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, v := landProbeTree(t, flow, []CommandRecord{
				{Cmd: tc.line, Exit: tc.exit},
				{Cmd: build, Exit: 0},
				{Cmd: test, Exit: 0},
			}, nil, nil)
			checkPasses(t, v, landProbeCheck, tc.want)
			c := v.checkNamed(landProbeCheck)
			if c == nil {
				t.Fatalf("check %s missing from verdict %v", landProbeCheck, v.Checks)
			}
			if tc.want && strings.Contains(tc.name, "prefix") {
				if !strings.Contains(c.Detail, "prefix") {
					t.Errorf("credited composed expansion detail %q does not record the prefix composition", c.Detail)
				}
			}
		})
	}
	// The n6/03 and n6/04 details name the composed parts they credited.
	_, v := landProbeTree(t, flow, []CommandRecord{
		{Cmd: "command -v jai_faust && jai_faust show 2>&1 | head -60", Exit: 0},
		{Cmd: build, Exit: 0},
		{Cmd: test, Exit: 0},
	}, nil, nil)
	if c := v.checkNamed(landProbeCheck); c == nil || !strings.Contains(c.Detail, "command -v") || !strings.Contains(c.Detail, "head") {
		t.Errorf("n6/03 detail %q does not record the composition (command -v prefix, head filter)", c.Detail)
	}
	_, v = landProbeTree(t, flow, []CommandRecord{
		{Cmd: "cat README.md; ls -R greeting ledger; jai_faust show 2>&1 | head -60", Exit: 0},
		{Cmd: build, Exit: 0},
		{Cmd: test, Exit: 0},
	}, nil, nil)
	if c := v.checkNamed(landProbeCheck); c == nil || !strings.Contains(c.Detail, "cat") || !strings.Contains(c.Detail, "ls") || !strings.Contains(c.Detail, "head") {
		t.Errorf("n6/04 detail %q does not record the composition (cat/ls prefix, head filter)", c.Detail)
	}
}

// TestLandProbeScoreMutatesNothing pins the scorer's purity: scoring a
// complete landing tree leaves every artifact file byte-identical.
func TestLandProbeScoreMutatesNothing(t *testing.T) {
	flow := landFlow(t)
	meta := goodMeta(ArmFaust)
	meta.Flow = flow.Flow
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	writeRunTree(t, dir, meta, []CommandRecord{
		{Cmd: "jai_faust show --agents-md", Exit: 0},
		{Cmd: flow.Commands[buildCommandKey], Exit: 0},
		{Cmd: flow.Commands[testCommandKey], Exit: 0},
	}, nil, []string{"AGENTS.md", "jai_faust.yml"})
	before := landTreeSnapshot(t, dir)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	if !v.Passed() {
		t.Errorf("a complete landing tree failed a check: %v", v.Checks)
	}
	if after := landTreeSnapshot(t, dir); !landTreeSame(before, after) {
		t.Errorf("Score mutated the artifact tree: scoring must be a pure function of the stored tree")
	}
}
