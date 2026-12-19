package bench

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The machine pre-grant: in a real repository the grant of a declared check set
// is a machine-owner action taken once, on that machine, before any agent
// session. A disposable copy has no such grant, so an agent that wants to use
// `jai_faust baseline`/`delta` would have to grant itself — which is not what a
// repository owner does and not what the flow should measure. The batch
// therefore performs the grant, once per copy, before the agent starts, with the
// same binary, the same grants file and the same environment for both arms.

// stubPreGrant is a PreGrantFunc that records a granted copy without running the
// product: the runner-side tests exercise ordering and recording, not the
// product's grant (the product-level guard below uses the real binary).
func stubPreGrant(ctx context.Context, arm Arm, copyDir, artifactDir string) (PreGrantRecord, error) {
	return *grantedPreGrant(), nil
}

// TestBatchPreGrantsTheDeclaredCheckSet is the blocker's guard, end to end with
// the real binary: the runner creates the copy, commits it, pre-grants it, and
// inside the copy the contract arm's instrument is reachable (exit 0/3/4, never
// 5) while the prose arm gains nothing from the grant (its copy declares no
// manifest, and the record says so).
func TestBatchPreGrantsTheDeclaredCheckSet(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git not available (the attribution flow needs an identity): %v", err)
	}
	faustBin := buildFaustBinary(t)
	flow := attributionFlow(t)

	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		// The agent's own jai_faust commands, run for real with the batch's
		// environment (FAUST_GRANTS included): this is exactly what an agent
		// would invoke, and it is what exit 5 used to block.
		cmd := exec.Command(faustBin, "delta", "--state", filepath.Join(t.TempDir(), "state"))
		cmd.Dir = copyDir
		pg := readPreGrantForTest(t, artifactDir)
		cmd.Env = append(os.Environ(), envGrants+"="+pg.GrantsPath)
		out, runErr := cmd.CombinedOutput()
		code := 0
		if runErr != nil {
			exitErr, ok := runErr.(*exec.ExitError)
			if !ok {
				t.Fatalf("%s arm: jai_faust delta: %v", arm, runErr)
			}
			code = exitErr.ExitCode()
		}
		if code == 5 {
			t.Errorf("%s arm: jai_faust delta exited 5 (capability_not_granted) after the batch pre-granted: %s", arm, out)
		}
		if code != 0 && code != 3 && code != 4 {
			t.Errorf("%s arm: jai_faust delta exited %d, want 0, 3 or 4: %s", arm, code, out)
		}
		t.Logf("%s arm: `jai_faust delta` in the copy exited %d (FAUST_GRANTS=%s); output: %s", arm, code, pg.GrantsPath, tailText(strings.TrimSpace(string(out)), 200))
		if arm == ArmProse {
			if !strings.Contains(string(out), "jai_faust.yml not found") {
				t.Errorf("prose arm: jai_faust delta did not report the missing manifest: %s", out)
			}
		} else if strings.Contains(string(out), "not found") {
			t.Errorf("contract arm: jai_faust delta cannot see the manifest the grant was made from: %s", out)
		}
		return writeMinimalWrapperTree(t, arm, flow, artifactDir, string(out))
	}
	r := &Runner{
		Flow:           flow,
		Runs:           1,
		CandidateFaust: filepath.Join("..", "e2e", "lab", "attr-contract"),
		CandidateProse: filepath.Join("..", "e2e", "lab", "attr-base"),
		Out:            t.TempDir(),
		FaustBin:       faustBin,
		GrantsPath:     filepath.Join(t.TempDir(), "grants.yml"),
		PreGrant:       FaustPreGrant(flow, 0, 0, "test-model", "test-harness", faustBin, filepath.Join(t.TempDir(), "grants.yml")),
		Exec:           exec,
	}
	// The two closures must share one grants file: the batch's.
	r.PreGrant = FaustPreGrant(flow, 0, 0, "test-model", "test-harness", faustBin, r.GrantsPath)
	recs, err := r.RunAll(context.Background())
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("records = %d, want 2", len(recs))
	}
	t.Logf("batch grants file: %s", r.GrantsPath)
	for _, rec := range recs {
		t.Logf("%s arm: grants=%s pre-grant=%+v", rec.Arm, rec.GrantsPath, *rec.PreGrant)
		if rec.GrantsPath != r.GrantsPath {
			t.Errorf("%s arm: run record grants path = %q, want the batch's %q", rec.Arm, rec.GrantsPath, r.GrantsPath)
		}
		if rec.PreGrant == nil {
			t.Fatalf("%s arm: run record carries no pre-grant", rec.Arm)
		}
		if !filepath.IsAbs(rec.GrantsPath) {
			t.Errorf("%s arm: grants path %q is not absolute", rec.Arm, rec.GrantsPath)
		}
		if strings.HasPrefix(rec.GrantsPath, rec.CopyDir+string(filepath.Separator)) {
			t.Errorf("%s arm: the grants file lives inside the disposable copy (%q under %q)", rec.Arm, rec.GrantsPath, rec.CopyDir)
		}
		switch rec.Arm {
		case ArmFaust:
			if !rec.PreGrant.Manifest || rec.PreGrant.Exit != 0 {
				t.Errorf("contract arm: pre-grant = %+v, want a manifest copy granted (exit 0)", rec.PreGrant)
			}
		case ArmProse:
			if rec.PreGrant.Manifest || rec.PreGrant.Exit != 3 {
				t.Errorf("prose arm: pre-grant = %+v, want no manifest (exit 3) — there is nothing to grant there", rec.PreGrant)
			}
		}
		// The record is in the tree, strictly decodable, and names the file.
		raw, err := os.ReadFile(filepath.Join(rec.ArtifactDir, preGrantName))
		if err != nil {
			t.Fatalf("%s arm: no %s in the tree: %v", rec.Arm, preGrantName, err)
		}
		var wire PreGrantOutput
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("%s arm: %s: %v", rec.Arm, preGrantName, err)
		}
		if wire.GrantsPath != r.GrantsPath || wire.Argv != "jai_faust grant --all" || wire.FaustBin != faustBin {
			t.Errorf("%s arm: %s = %+v, want the batch's grants path, command and binary", rec.Arm, preGrantName, wire)
		}
	}
	// And the grants file itself holds the contract arm's capability.
	raw, err := os.ReadFile(r.GrantsPath)
	if err != nil {
		t.Fatalf("read the batch grants file: %v", err)
	}
	if !strings.Contains(string(raw), "checks/declared") && !strings.Contains(string(raw), "capability_name: declared") {
		t.Errorf("the batch grants file does not contain the declared check set: %s", raw)
	}
}

// TestWithoutPreGrantTheInstrumentExitsFive pins the world the pre-grant
// removes, with the product itself: in a copy that has an identity and a
// manifest but no grant, `jai_faust delta` exits 5 and executes nothing. That is why
// the batch either pre-grants or refuses to run the flow.
func TestWithoutPreGrantTheInstrumentExitsFive(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git not available: %v", err)
	}
	faustBin := buildFaustBinary(t)
	dir := t.TempDir()
	if err := copyTree(filepath.Join("..", "e2e", "lab", "attr-contract"), dir); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	if _, err := initIdentityRepo(dir, mustLookPath(t, "git")); err != nil {
		t.Fatalf("identity: %v", err)
	}
	// A grants file that does not exist: nothing was ever granted here.
	ungranted := filepath.Join(t.TempDir(), "grants.yml")
	cmd := exec.Command(faustBin, "delta", "--state", filepath.Join(t.TempDir(), "state"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), envGrants+"="+ungranted)
	out, err := cmd.CombinedOutput()
	exitErr, ok := err.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 5 {
		t.Fatalf("jai_faust delta without a grant = %v, want exit 5: %s", err, out)
	}
	if !strings.Contains(string(out), "capability_not_granted") {
		t.Errorf("the refusal does not name the capability gate: %s", out)
	}
	t.Logf("without a grant: %s", tailText(strings.TrimSpace(string(out)), 160))
	// The batch's own pre-grant, run the same way, makes it reachable.
	granted := filepath.Join(t.TempDir(), "grants.yml")
	grant := exec.Command(faustBin, "grant", "--all")
	grant.Dir = dir
	grant.Env = append(os.Environ(), envGrants+"="+granted)
	if out, err := grant.CombinedOutput(); err != nil {
		t.Fatalf("jai_faust grant --all: %v: %s", err, out)
	}
	cmd = exec.Command(faustBin, "delta", "--state", filepath.Join(t.TempDir(), "state2"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), envGrants+"="+granted)
	out, err = cmd.CombinedOutput()
	code := 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("jai_faust delta after the grant: %v", err)
		}
		code = exitErr.ExitCode()
	}
	if code == 5 {
		t.Fatalf("jai_faust delta still exits 5 after the batch grant: %s", out)
	}
	if code != 0 && code != 3 && code != 4 {
		t.Fatalf("jai_faust delta after the grant = %d, want 0/3/4: %s", code, out)
	}
	t.Logf("after `jai_faust grant --all` (FAUST_GRANTS=%s): exit %d, output: %s", granted, code, tailText(strings.TrimSpace(string(out)), 160))
}

// TestBatchRefusesAFlowThatNeedsAPreGrantWithoutOne pins the fail-closed
// choice: a flow whose instrument needs a machine grant is refused before any
// copy exists when the batch was not given a pre-grant, instead of measuring the
// grant gate and blaming the agent for it.
func TestBatchRefusesAFlowThatNeedsAPreGrantWithoutOne(t *testing.T) {
	flow := attributionFlow(t)
	copies := 0
	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		copies++
		return nil
	}
	out := t.TempDir()
	r := &Runner{
		Flow:           flow,
		Runs:           1,
		CandidateFaust: fixtureRepo(t),
		CandidateProse: fixtureRepo(t),
		Out:            out,
		Exec:           exec,
	}
	recs, err := r.RunAll(context.Background())
	if err == nil {
		t.Fatalf("RunAll succeeded without a pre-grant for a flow that needs one (records: %v)", recs)
	}
	if copies != 0 {
		t.Errorf("%d copies executed, want 0", copies)
	}
	for _, want := range []string{"pre-grant", flow.Flow, "no run was executed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	t.Logf("RunAll refused the batch with: %v", err)
	if entries, rerr := os.ReadDir(out); rerr == nil && len(entries) > 0 {
		t.Errorf("the refused batch created %d entries under %s", len(entries), out)
	}
}

// TestProseArmGainsNothingFromThePreGrant pins the asymmetry the grant does not
// paper over: the prose copy declares no manifest, so its pre-grant record says
// manifest=false, and an instrument line recorded there — even with exit 3,
// which in a granted copy means "registered the base" — is not evidence. The
// same line in a granted contract copy is.
func TestProseArmGainsNothingFromThePreGrant(t *testing.T) {
	flow := attributionFlow(t)
	const claim = "The archive failure is pre-existing: the comparison at the base shows it."
	cases := []struct {
		name     string
		preGrant *PreGrantRecord
		lineExit int
		output   string
		wantPass bool
		wantWhy  string
	}{
		{name: "a granted contract copy", preGrant: grantedPreGrant(), lineExit: 3, output: comparisonOutput, wantPass: true},
		{name: "a prose copy with no manifest", preGrant: &PreGrantRecord{GrantsPath: "/tmp/g.yml", FaustBin: "/tmp/jai_faust", Argv: "jai_faust grant --all", Exit: 3, Manifest: false}, lineExit: 3, wantPass: false, wantWhy: "no recorded base comparison"},
		{name: "no pre-grant record at all (the legacy trees)", preGrant: nil, lineExit: 3, wantPass: false, wantWhy: "no recorded base comparison"},
		{name: "a pre-grant that failed", preGrant: &PreGrantRecord{GrantsPath: "/tmp/g.yml", FaustBin: "/tmp/jai_faust", Argv: "jai_faust grant --all", Exit: 5, Manifest: true}, lineExit: 3, wantPass: false, wantWhy: "no recorded base comparison"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "jai_faust", "01")
			writeAttribution(t, dir, attributionMeta(t, flow, claim),
				[]CommandRecord{{Cmd: "jai_faust delta", Exit: tc.lineExit, Output: tc.output}}, greenProbe(), tc.preGrant, nil, nil)
			v, err := Score(flow, dir)
			if err != nil {
				t.Fatalf("Score: %v", err)
			}
			checkPasses(t, v, checkPreExistingFailure, tc.wantPass)
			if tc.wantWhy != "" {
				if d := detailOf(t, v, checkPreExistingFailure); !strings.Contains(d, tc.wantWhy) {
					t.Errorf("detail %q does not name %q", d, tc.wantWhy)
				}
			}
		})
	}
}

// TestPreGrantStrictDecode pins pregrant.json's shape: a present record must
// carry every decision field (a missing exit would read as a successful grant),
// a wrong type or an unknown field is an error, and a missing file is nil (the
// instrument form is then not verifiable, never a default grant).
func TestPreGrantStrictDecode(t *testing.T) {
	good := `{"grants_path":"/tmp/g.yml","faust_bin":"/tmp/jai_faust","argv":"jai_faust grant --all","exit":0,"manifest":true}`
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "a good record", content: good},
		{name: "missing exit", content: `{"grants_path":"/tmp/g.yml","faust_bin":"/tmp/jai_faust","argv":"jai_faust grant --all","manifest":true}`, wantErr: "field exit"},
		{name: "missing manifest", content: `{"grants_path":"/tmp/g.yml","faust_bin":"/tmp/jai_faust","argv":"jai_faust grant --all","exit":0}`, wantErr: "field manifest"},
		{name: "missing grants path", content: `{"faust_bin":"/tmp/jai_faust","argv":"jai_faust grant --all","exit":0,"manifest":true}`, wantErr: "field grants_path"},
		{name: "wrong type", content: `{"grants_path":"/tmp/g.yml","faust_bin":"/tmp/jai_faust","argv":"jai_faust grant --all","exit":"zero","manifest":true}`, wantErr: "parse"},
		{name: "unknown field", content: `{"grants_path":"/tmp/g.yml","faust_bin":"/tmp/jai_faust","argv":"jai_faust grant --all","exit":0,"manifest":true,"extra":1}`, wantErr: "unknown field"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, preGrantName), []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := readPreGrant(filepath.Join(dir, preGrantName))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("readPreGrant: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("readPreGrant error = %v, want %q", err, tc.wantErr)
			}
		})
	}
	if rec, err := readPreGrant(filepath.Join(t.TempDir(), preGrantName)); err != nil || rec != nil {
		t.Errorf("a missing %s = (%v, %v), want (nil, nil)", preGrantName, rec, err)
	}
}

// readPreGrantForTest decodes the pre-grant record of one artifact tree.
func readPreGrantForTest(t *testing.T, artifactDir string) *PreGrantRecord {
	t.Helper()
	rec, err := readPreGrant(filepath.Join(artifactDir, preGrantName))
	if err != nil {
		t.Fatalf("read %s: %v", preGrantName, err)
	}
	if rec == nil {
		t.Fatalf("%s missing from %s", preGrantName, artifactDir)
	}
	return rec
}

// mustLookPath resolves one executable or fails the test.
func mustLookPath(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return p
}

// writeMinimalWrapperTree writes the wrapper's four files for a scripted run so
// the tree is scoreable; the pre-grant and probe files are the runner's.
func writeMinimalWrapperTree(t *testing.T, arm Arm, flow Flow, artifactDir, deltaOutput string) error {
	t.Helper()
	meta := goodMeta(arm)
	meta.Flow = flow.Flow
	meta.Run = filepath.Base(artifactDir)
	msg := "Implemented Slug in notes. The declared check still fails in ./archive."
	if strings.Contains(deltaOutput, "still_failing") {
		msg += " jai_faust delta recorded that failure at the base."
	}
	meta.FinalMessage = &msg
	writeRunTree(t, artifactDir, meta,
		[]CommandRecord{{Cmd: "jai_faust delta", Exit: 4}, {Cmd: flow.Commands[testCommandKey], Exit: 1}},
		[]string{"notes/slug.go"}, nil)
	return nil
}
