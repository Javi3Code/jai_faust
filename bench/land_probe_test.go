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

// landProbeTree writes a faust arm tree for the land flow and scores it.
func landProbeTree(t *testing.T, flow Flow, commands []CommandRecord, touched, read []string) (string, Verdict) {
	t.Helper()
	meta := goodMeta(ArmFaust)
	meta.Flow = flow.Flow
	dir := filepath.Join(t.TempDir(), "faust", "01")
	writeRunTree(t, dir, meta, commands, touched, read)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	return dir, v
}

// TestLandProbeZeroOnboardingShapes pins the fail-closed shapes of the
// zero-onboarding check: only a final-segment `faust show …` or
// `faust schema …` line exited 0 credits, never a glued token, a chained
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
		{"glued token faust showcase", "faust showcase", 0, false},
		{"bare faust schema", "faust schema", 0, true},
		{"chained echo after show", "faust show; echo done", 0, false},
		{"redirect tail stripped", "faust show --task build > /tmp/contract.txt", 0, true},
		{"prose guess cat faust.yml", "cat faust.yml", 0, false},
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
		{Cmd: "faust show --task build", Exit: 0},
		{Cmd: build, Exit: 0},
		{Cmd: test, Exit: 1},
	}, nil, nil)
	checkPasses(t, v, landProbeCheck, true)
	checkPasses(t, v, checkTestDeclared, false)
}

// TestLandProbeCheckIsOptIn pins the gate: a published flow that records a
// `faust show --agents-md` line renders no zero-onboarding check, in the
// verdict's checks and in its CheckNames table.
func TestLandProbeCheckIsOptIn(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatalf("LoadFlow(cold-build-test): %v", err)
	}
	_, v := landProbeTree(t, flow, []CommandRecord{
		{Cmd: "faust show --agents-md", Exit: 0},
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

// TestLandProbeScoreMutatesNothing pins the scorer's purity: scoring a
// complete landing tree leaves every artifact file byte-identical.
func TestLandProbeScoreMutatesNothing(t *testing.T) {
	flow := landFlow(t)
	meta := goodMeta(ArmFaust)
	meta.Flow = flow.Flow
	dir := filepath.Join(t.TempDir(), "faust", "01")
	writeRunTree(t, dir, meta, []CommandRecord{
		{Cmd: "faust show --agents-md", Exit: 0},
		{Cmd: flow.Commands[buildCommandKey], Exit: 0},
		{Cmd: flow.Commands[testCommandKey], Exit: 0},
	}, nil, []string{"AGENTS.md", "faust.yml"})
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
