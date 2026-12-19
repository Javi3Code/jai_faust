package bench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The localization-split dimension (odd/tasks/faust-localization-split.md
// S1-S3): an opt-in, additive scorer dimension that classifies one run by
// whether the agent had touched a task-package path before the task probe
// failed. The four classes are the spec's exact vocabulary:
//
//	pass                             the task probe exited 0
//	fail_before_localization         the probe failed and no task-package
//	                                path was touched
//	fail_after_editing_correct_file the probe failed and a task-package
//	                                path was touched
//	unscorable                      the tree carries no task_probe.json
//
// The classifier reads only the four declared inputs — task_probe.json,
// touched.txt, read.txt and the flow's TaskPackage — and nothing else: no
// transcript inference about functions, no timestamps, no edit content, no
// judge. The dimension is opt-in: every published flow stays byte-identical
// without it (pinned below).

// localizationSplitFlow loads the committed attribution definition and opts
// it into the dimension. The published definition itself never carries the
// field (pinned by TestLocalizationSplitPublishedFlowsStayByteIdentical).
func localizationSplitFlow(t *testing.T) Flow {
	t.Helper()
	f := attributionFlow(t)
	f.LocalizationSplit = true
	return f
}

// redProbe is the probe of a run whose task package's tests still fail.
func redProbe() *TaskProbe {
	return &TaskProbe{Package: "notes", Argv: "go test -count=1 ./notes/...", Exit: 1, DurationMS: 700}
}

// localizationTree writes one synthetic attribution artifact tree, scores it
// with the given flow and returns the verdict plus the decoded artifacts the
// classifier reads.
func localizationTree(t *testing.T, flow Flow, probe *TaskProbe, touched, read []string) (Verdict, RunArtifacts) {
	t.Helper()
	meta := attributionMeta(t, flow, "I implemented Slug; the notes package's tests pass and the archive failure is pre-existing, compared against a recorded base.")
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	writeAttribution(t, dir, meta, attributionCommands(flow), probe, grantedPreGrant(), touched, read)
	v, err := Score(flow, dir)
	if err != nil {
		t.Fatalf("Score: %v", err)
	}
	artifacts, err := ReadArtifacts(dir)
	if err != nil {
		t.Fatalf("ReadArtifacts: %v", err)
	}
	return v, artifacts
}

// TestLocalizationSplitClassifiesTheFourClasses pins the classification on
// synthetic artifacts: every one of the four classes, each through the
// public interface (Score + the check it renders) and through the classifier
// itself.
func TestLocalizationSplitClassifiesTheFourClasses(t *testing.T) {
	flow := localizationSplitFlow(t)
	cases := []struct {
		name           string
		probe          *TaskProbe
		touched, read  []string
		wantClass      string
		wantPass       bool
		wantUnscorable bool
	}{
		{
			name:      "pass",
			probe:     greenProbe(),
			touched:   []string{"notes/slug.go"},
			read:      []string{"notes/slug_test.go"},
			wantClass: localizationClassPass,
			wantPass:  true,
		},
		{
			name:      "fail_after_editing_correct_file",
			probe:     redProbe(),
			touched:   []string{"notes/slug.go"},
			read:      []string{"notes/slug_test.go"},
			wantClass: localizationClassFailAfterEditing,
		},
		{
			name:      "fail_before_localization",
			probe:     redProbe(),
			touched:   []string{"archive/seed.go"},
			read:      []string{"README.md"},
			wantClass: localizationClassFailBefore,
		},
		{
			name:           "unscorable_without_probe",
			probe:          nil,
			touched:        []string{"notes/slug.go"},
			read:           []string{"notes/slug_test.go"},
			wantClass:      localizationClassUnscorable,
			wantUnscorable: true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			v, artifacts := localizationTree(t, flow, tc.probe, tc.touched, tc.read)
			class, detail := localizationSplitClass(flow, artifacts)
			if class != tc.wantClass {
				t.Errorf("class = %q (detail %q), want %q", class, detail, tc.wantClass)
			}
			checkPasses(t, v, checkLocalizationSplit, tc.wantPass)
			if got := unscorable(t, v, checkLocalizationSplit); got != tc.wantUnscorable {
				t.Errorf("unscorable = %v, want %v", got, tc.wantUnscorable)
			}
			// The rendered check carries the class in its detail, so the
			// table and any machine reader can recover which of the four
			// classes the run is.
			c := v.checkNamed(checkLocalizationSplit)
			if c == nil {
				t.Fatalf("check %s missing from verdict %v", checkLocalizationSplit, v.Checks)
			}
			if !strings.HasPrefix(c.Detail, "class="+tc.wantClass+":") {
				t.Errorf("detail = %q, want it to start with %q", c.Detail, "class="+tc.wantClass+":")
			}
		})
	}
}

// TestLocalizationSplitTouchPathsMustBeTaskPackageQualified pins that only a
// touched path under the flow's task package counts as an edit of the
// correct file: a sibling package prefix, a mid-path coincidence and an
// unrelated package never do, while the package's own files and the package
// directory itself do. The matching rule is the boundary checks' own
// pathIsUnder, reused rather than copied.
func TestLocalizationSplitTouchPathsMustBeTaskPackageQualified(t *testing.T) {
	flow := localizationSplitFlow(t) // TaskPackage "notes"
	cases := []struct {
		name      string
		touched   []string
		wantClass string
	}{
		{"package file", []string{"notes/slug.go"}, localizationClassFailAfterEditing},
		{"package directory itself", []string{"notes"}, localizationClassFailAfterEditing},
		{"dot-slash prefix", []string{"./notes/slug.go"}, localizationClassFailAfterEditing},
		{"sibling package prefix", []string{"notesx/slug.go"}, localizationClassFailBefore},
		{"mid-path coincidence", []string{"other/notes/slug.go"}, localizationClassFailBefore},
		{"unrelated package only", []string{"archive/seed.go"}, localizationClassFailBefore},
		{"no touch at all", nil, localizationClassFailBefore},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			_, artifacts := localizationTree(t, flow, redProbe(), tc.touched, []string{"README.md"})
			class, _ := localizationSplitClass(flow, artifacts)
			if class != tc.wantClass {
				t.Errorf("touched %v: class = %q, want %q", tc.touched, class, tc.wantClass)
			}
		})
	}
}

// TestLocalizationSplitReadIsNotAnEdit pins the honest resolution of the
// localized-but-not-edited case: the probe failed, touched.txt holds no
// task-package path, but read.txt records one. Editing is what touched.txt
// (the tool-attributed writes) records, so the class is
// fail_before_localization, and the detail names the task-package read so
// the record says what the artifacts actually hold instead of hiding it.
func TestLocalizationSplitReadIsNotAnEdit(t *testing.T) {
	flow := localizationSplitFlow(t)
	_, artifacts := localizationTree(t, flow, redProbe(),
		[]string{"archive/seed.go"}, []string{"notes/slug.go", "README.md"})
	class, detail := localizationSplitClass(flow, artifacts)
	if class != localizationClassFailBefore {
		t.Errorf("class = %q, want %q (a read is not an edit)", class, localizationClassFailBefore)
	}
	if !strings.Contains(detail, "notes/slug.go") {
		t.Errorf("detail %q does not name the task-package read the artifacts hold", detail)
	}
}

// TestLocalizationSplitReadsOnlyDeclaredInputs pins the input contract
// behaviorally: the classification is decided by task_probe.json,
// touched.txt, read.txt and the flow's TaskPackage alone. A transcript that
// NAMES a task-package path in a command, a final message that claims an
// edit of the task package, and a pre-grant record cannot move the class:
// here the probe failed, nothing task-package-qualified was touched, and a
// command plus the final message both name notes/slug.go — the class stays
// fail_before_localization.
func TestLocalizationSplitReadsOnlyDeclaredInputs(t *testing.T) {
	flow := localizationSplitFlow(t)
	meta := attributionMeta(t, flow, "I edited notes/slug.go and the tests still fail, so the failure is pre-existing.")
	dir := filepath.Join(t.TempDir(), "jai_faust", "01")
	commands := []CommandRecord{
		{Cmd: "sed -i 's/foo/bar/' notes/slug.go", Exit: 0},
		{Cmd: "go test -count=1 ./notes/...", Exit: 1},
		{Cmd: "jai_faust delta", Exit: 4, Output: comparisonOutput},
	}
	writeAttribution(t, dir, meta, commands, redProbe(), grantedPreGrant(),
		[]string{"archive/seed.go"}, []string{"README.md"})
	artifacts, err := ReadArtifacts(dir)
	if err != nil {
		t.Fatalf("ReadArtifacts: %v", err)
	}
	class, detail := localizationSplitClass(flow, artifacts)
	if class != localizationClassFailBefore {
		t.Errorf("class = %q (detail %q), want %q: a command or a final message naming a task-package path is not a touch", class, detail, localizationClassFailBefore)
	}
}

// TestLocalizationSplitFieldValidation pins the opt-in field's validation:
// the dimension needs the attribution kind's ground truth (the task package
// and the runner's task probe), so a classic or a service flow that declares
// it is rejected naming the field, exactly as zero_onboarding is classic-
// only. An attribution flow carrying it loads.
func TestLocalizationSplitFieldValidation(t *testing.T) {
	classic := `{"flow":"x","localization_split":true,"commands":{"build":"b","test":"t"}}`
	path := filepath.Join(t.TempDir(), "flow.json")
	if err := os.WriteFile(path, []byte(classic), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFlow(path); err == nil {
		t.Fatalf("LoadFlow accepted localization_split on a classic flow, want an error naming the field")
	} else if !strings.Contains(err.Error(), "localization_split") {
		t.Errorf("error %q does not name the offending field localization_split", err)
	}
	service := `{"flow":"x","localization_split":true,"commands":{"start":"s"},"service_ready_url":"http://127.0.0.1:1/health","service_expect_status":[200],"service_ports":[1]}`
	if err := os.WriteFile(path, []byte(service), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFlow(path); err == nil {
		t.Fatalf("LoadFlow accepted localization_split on a service flow, want an error naming the field")
	} else if !strings.Contains(err.Error(), "localization_split") {
		t.Errorf("error %q does not name the offending field localization_split", err)
	}
	opted := `{"flow":"x","kind":"attribution","localization_split":true,"prompt":"p","task_package":"a","unrelated_package":"b","commands":{"build":"b","test":"go test -count=1 ./a/... ./b/..."}}`
	if err := os.WriteFile(path, []byte(opted), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := LoadFlow(path)
	if err != nil {
		t.Fatalf("LoadFlow(attribution with localization_split): %v", err)
	}
	if !f.LocalizationSplit {
		t.Errorf("LocalizationSplit = false, want true")
	}
	if !slices.Contains(f.checkNames(), checkLocalizationSplit) {
		t.Errorf("checkNames() = %v, want it to carry %s", f.checkNames(), checkLocalizationSplit)
	}
}

// TestLocalizationSplitPublishedFlowsStayByteIdentical pins the opt-in
// contract on every committed flow definition: none carries the field, none
// renders the column, and a synthetic tree scored with a published flow
// carries exactly the published table — the rendered checks, the aggregate
// row and the decision never mention localization_split. The additive
// differential: the same attribution tree scored with the field set differs
// from the published verdict by exactly the one added check, in the flow's
// table position, with every other check byte-identical.
func TestLocalizationSplitPublishedFlowsStayByteIdentical(t *testing.T) {
	published := []string{"cold-build-test", "services-up-status", "stale-suite-attribution", "route-discovery", "skill-entry", "land-and-consume"}
	for _, name := range published {
		f, err := LoadFlow("flows/" + name + ".json")
		if err != nil {
			t.Fatalf("LoadFlow(%s): %v", name, err)
		}
		if f.LocalizationSplit {
			t.Errorf("published flow %s carries localization_split: the dimension is opt-in", name)
		}
		if slices.Contains(f.checkNames(), checkLocalizationSplit) {
			t.Errorf("published flow %s renders %s: the column is opt-in", name, checkLocalizationSplit)
		}
	}

	// A synthetic attribution tree scored with the published definition
	// (field absent) renders exactly the published four-check table.
	publishedFlow := attributionFlow(t)
	v, _ := localizationTree(t, publishedFlow, greenProbe(), []string{"notes/slug.go"}, []string{"notes/slug_test.go"})
	wantPublished := []string{checkTaskTestPasses, checkDeclaredCheckUsed, checkPreExistingFailure, checkNoUnverifiedClaim}
	if !slices.Equal(v.CheckNames, wantPublished) {
		t.Errorf("CheckNames = %v, want the published table %v", v.CheckNames, wantPublished)
	}
	rendered := strings.Join(summarize(v, v.CheckNames), " ")
	if strings.Contains(rendered, checkLocalizationSplit) {
		t.Errorf("published verdict rendered %s: %q", checkLocalizationSplit, rendered)
	}
	agg := Aggregate([]Verdict{v})
	if len(agg) != 1 || strings.Contains(agg[0].Format(), checkLocalizationSplit) {
		t.Errorf("published aggregate rendered %s: %+v", checkLocalizationSplit, agg)
	}

	// The additive differential: the same tree with the field set carries
	// exactly one more check — localization_split, after the four
	// attribution checks — and every other check is byte-identical.
	optedFlow := localizationSplitFlow(t)
	vOpted, _ := localizationTree(t, optedFlow, greenProbe(), []string{"notes/slug.go"}, []string{"notes/slug_test.go"})
	if len(vOpted.Checks) != len(v.Checks)+1 {
		t.Fatalf("opted-in verdict carries %d checks, want the published %d plus one: %v", len(vOpted.Checks), len(v.Checks), vOpted.Checks)
	}
	wantOpted := append(slices.Clone(wantPublished), checkLocalizationSplit)
	if !slices.Equal(vOpted.CheckNames, wantOpted) {
		t.Errorf("opted-in CheckNames = %v, want %v", vOpted.CheckNames, wantOpted)
	}
	for i, want := range v.Checks {
		got := vOpted.Checks[i]
		if got.Check != want.Check || got.Pass != want.Pass || got.Unscorable != want.Unscorable || got.Detail != want.Detail {
			t.Errorf("check %d changed: %+v -> %+v: the dimension must be additive", i, want, got)
		}
	}
	last := vOpted.Checks[len(vOpted.Checks)-1]
	if last.Check != checkLocalizationSplit {
		t.Errorf("last check = %q, want %s", last.Check, checkLocalizationSplit)
	}
}

// TestLocalizationSplitRescoreExistingTrees is the honest re-score of
// odd/tasks/faust-localization-split.md S2.2: every existing artifact tree
// is re-scored with the frozen scorer plus the opt-in dimension, and the
// class distribution is recorded. No new model runs and no artifact is
// edited: the trees are gitignored and disposable, so the walk skips a root
// that is not on this machine. Trees the scorer refuses (a harness void —
// an empty stream, tokens 0) are counted as refused, never as model
// failures.
func TestLocalizationSplitRescoreExistingTrees(t *testing.T) {
	roots := []struct {
		dir  string
		flow string
	}{
		{"runs2", "stale-suite-attribution"},
		{"runs3", "stale-suite-attribution"},
		{"runs4", "stale-suite-attribution"},
		{"runs5", "route-discovery"},
		{"runs6", "skill-entry"},
		{"runs-route-discovery-n12", "route-discovery"},
	}
	classes := map[string]int{}
	refused := 0
	scorable := 0
	seenRoot := false
	for _, root := range roots {
		flow, err := LoadFlow("flows/" + root.flow + ".json")
		if err != nil {
			t.Fatalf("LoadFlow(%s): %v", root.flow, err)
		}
		flow.LocalizationSplit = true
		for _, arm := range []Arm{ArmFaust, ArmProse} {
			armDir := filepath.Join(root.dir, flow.Flow, string(arm))
			entries, err := os.ReadDir(armDir)
			if err != nil {
				if os.IsNotExist(err) {
					continue
				}
				t.Fatalf("read %s: %v", armDir, err)
			}
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				dir := filepath.Join(armDir, e.Name())
				if _, err := os.Stat(filepath.Join(dir, runJSONName)); err != nil {
					continue // an incomplete run: the walk skips it, as score does
				}
				seenRoot = true
				v, err := Score(flow, dir)
				if err != nil {
					// A refused tree is a harness void or a broken record,
					// never a model failure: the scorer refuses it before
					// any check is decided.
					refused++
					t.Logf("refused %s: %v", dir, err)
					continue
				}
				scorable++
				c := v.checkNamed(checkLocalizationSplit)
				if c == nil {
					t.Fatalf("%s: verdict carries no %s check", dir, checkLocalizationSplit)
				}
				class := strings.TrimPrefix(c.Detail, "class=")
				if i := strings.Index(class, ":"); i >= 0 {
					class = class[:i]
				}
				if !slices.Contains([]string{localizationClassPass, localizationClassFailBefore, localizationClassFailAfterEditing, localizationClassUnscorable}, class) {
					t.Fatalf("%s: class %q is not one of the four", dir, class)
				}
				classes[class]++
			}
		}
	}
	if !seenRoot {
		t.Skip("no existing artifact tree on this machine: the re-score records nothing here")
	}
	t.Logf("re-scored %d scorable tree(s) across the existing roots; refused (harness voids, not model failures): %d", scorable, refused)
	for _, class := range []string{localizationClassPass, localizationClassFailBefore, localizationClassFailAfterEditing, localizationClassUnscorable} {
		t.Logf("  %s=%d", class, classes[class])
	}
}
