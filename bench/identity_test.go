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

// The attribution flow's evidence is a base comparison, and jai_faust's identity is
// (sha, tree_hash, diff_hash, dirty) derived from a git commit. The runner is
// therefore responsible for giving every disposable copy of such a flow exactly
// one commit of the pristine candidate tree — deterministically, with no
// dependence on the machine's git configuration, identically for both arms.
// These tests pin that contract through the same code path the real run uses,
// plus the product's own view of it (`jai_faust baseline --dry-run --json`).

// identityFixture is one disposable copy of the contract arm plus the product's
// answer about its identity.
type identityFixture struct {
	arm      Arm
	copyDir  string
	sha      string
	baseline baselineIdentityJSON
}

// baselineIdentityJSON is the identity the product reports for a copy: the
// (sha, tree_hash, diff_hash, dirty) tuple of S17.
type baselineIdentityJSON struct {
	Sha      string `json:"sha"`
	TreeHash string `json:"tree_hash"`
	DiffHash string `json:"diff_hash"`
	Dirty    bool   `json:"dirty"`
}

// buildFaustBinary builds the jai_faust binary of this tree once, so the guard can
// ask the product itself whether the copy's identity is computable.
func buildFaustBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "jai_faust")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/Javi3Code/jai_faust/v2/cmd/jai_faust")
	cmd.Dir = ".."
	// GOTOOLCHAIN=local: build with the toolchain already installed, never with
	// one fetched from the network.
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build jai_faust: %v\n%s", err, out)
	}
	return bin
}

// productIdentity asks the built jai_faust binary what identity it computes for the
// copy, through `baseline --dry-run --json`: a dry run executes no check and
// needs no grant, and it is the exact call the agent's instrument makes.
func productIdentity(t *testing.T, faustBin, copyDir string) baselineIdentityJSON {
	t.Helper()
	cmd := exec.Command(faustBin, "baseline", "--dry-run", "--json",
		"--state", filepath.Join(t.TempDir(), "state"))
	cmd.Dir = copyDir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("jai_faust baseline --dry-run --json in %s: %v\n%s", copyDir, err, out)
	}
	var envelope struct {
		Schema string `json:"schema"`
		OK     bool   `json:"ok"`
		Data   struct {
			DryRun   bool                  `json:"dry_run"`
			Identity *baselineIdentityJSON `json:"identity"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &envelope); err != nil {
		t.Fatalf("baseline --json is not one JSON document: %v\n%s", err, out)
	}
	if envelope.Schema != "faust/v1" || !envelope.OK {
		t.Fatalf("baseline --json envelope = %q ok=%v, want faust/v1 and ok: %s", envelope.Schema, envelope.OK, out)
	}
	if !envelope.Data.DryRun {
		t.Errorf("baseline --json reports dry_run=%v, want true", envelope.Data.DryRun)
	}
	if envelope.Data.Identity == nil {
		t.Fatalf("baseline --json carries no identity: %s", out)
	}
	return *envelope.Data.Identity
}

// TestRunnerGivesEachCopyAComputableIdentity is the blocker's guard: run the
// real fixture through the real runner and assert, inside the copy the agent
// would get, that (a) the tree is a git repository with exactly one commit,
// (b) that commit is made with the fixed author, committer and date, (c) the
// worktree is pristine, (d) the product's own `jai_faust baseline --dry-run --json`
// reports a computable identity whose sha is that commit, and (e) two batches
// of the same fixture produce the same commit sha (determinism). Both arms get
// the same treatment; their shas differ only because their trees do.
func TestRunnerGivesEachCopyAComputableIdentity(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git not available: %v", err)
	}
	flow := attributionFlow(t)
	faustBin := buildFaustBinary(t)
	var batches [][]identityFixture
	for batch := 0; batch < 2; batch++ {
		var seen []identityFixture
		exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
			sha := mustGitIdentity(t, copyDir, "rev-parse", "HEAD")
			if len(sha) != 40 || strings.Trim(sha, "0123456789abcdef") != "" {
				t.Errorf("%s copy: rev-parse HEAD = %q, want a 40-hex commit", arm, sha)
			}
			if got := mustGitIdentity(t, copyDir, "rev-list", "--count", "HEAD"); got != "1" {
				t.Errorf("%s copy: %s commits, want exactly 1", arm, got)
			}
			if got := mustGitIdentity(t, copyDir, "status", "--porcelain"); got != "" {
				t.Errorf("%s copy: worktree is not pristine: %q", arm, got)
			}
			// The fixed author, committer and date: the sha is a function of
			// the tree alone, so two runs of the same fixture agree.
			who := mustGitIdentity(t, copyDir, "log", "-1", "--format=%an|%ae|%cn|%ce|%aI|%cI")
			wantWho := identityCommitName + "|" + identityCommitEmail + "|" +
				identityCommitName + "|" + identityCommitEmail + "|2000-01-01T00:00:00Z|2000-01-01T00:00:00Z"
			if who != wantWho {
				t.Errorf("%s copy: commit identity = %q, want %q", arm, who, wantWho)
			}
			fixture := identityFixture{arm: arm, copyDir: copyDir, sha: sha}
			// Only the contract arm carries the manifest the product reads, so
			// only there can the product's identity be asked for. The prose
			// arm is proved the same way at the git level: no manifest, no
			// instrument, and that is the whole contrast.
			if _, err := os.Stat(filepath.Join(copyDir, "jai_faust.yml")); err == nil {
				fixture.baseline = productIdentity(t, faustBin, copyDir)
				t.Logf("%s copy: git rev-parse HEAD = %s; baseline --dry-run --json identity = {sha:%s tree_hash:%s diff_hash:%q dirty:%v}",
					arm, sha, fixture.baseline.Sha, fixture.baseline.TreeHash, fixture.baseline.DiffHash, fixture.baseline.Dirty)
				if fixture.baseline.Sha != sha {
					t.Errorf("%s copy: baseline identity sha = %q, but HEAD is %q", arm, fixture.baseline.Sha, sha)
				}
				if len(fixture.baseline.TreeHash) != 40 {
					t.Errorf("%s copy: baseline tree_hash = %q, want a 40-hex tree", arm, fixture.baseline.TreeHash)
				}
				if fixture.baseline.Dirty || fixture.baseline.DiffHash != "" {
					t.Errorf("%s copy: baseline identity = %+v, want a clean tree (dirty=false, diff_hash empty)", arm, fixture.baseline)
				}
			}
			if fixture.baseline.Sha == "" {
				t.Logf("%s copy: git rev-parse HEAD = %s (no jai_faust.yml, so no manifest-backed identity to ask for: the prose arm has no instrument)", arm, sha)
			}
			seen = append(seen, fixture)
			return nil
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
			t.Fatalf("RunAll (batch %d): %v", batch, err)
		}
		if len(recs) != 2 || len(seen) != 2 {
			t.Fatalf("batch %d: %d records, %d copies, want 2 of each", batch, len(recs), len(seen))
		}
		for _, rec := range recs {
			if rec.Identity == "" {
				t.Errorf("batch %d: run record for the %s arm carries no identity", batch, rec.Arm)
			}
			for _, f := range seen {
				if f.arm == rec.Arm && rec.Identity != f.sha {
					t.Errorf("batch %d: run record identity %q != the %s copy's HEAD %q", batch, rec.Identity, rec.Arm, f.sha)
				}
			}
		}
		batches = append(batches, seen)
	}
	// Determinism: the same fixture commits to the same sha on every run, and
	// the two arms commit their own (different) trees.
	first, second := batches[0], batches[1]
	if len(first) != 2 || len(second) != 2 {
		t.Fatalf("batches = %d and %d copies, want 2 each", len(first), len(second))
	}
	for i := range first {
		if first[i].arm != second[i].arm {
			t.Fatalf("batch order differs: %s vs %s", first[i].arm, second[i].arm)
		}
		if first[i].sha != second[i].sha {
			t.Errorf("%s arm: commit sha moved between runs (%q then %q): the identity must be a function of the tree", first[i].arm, first[i].sha, second[i].sha)
		}
	}
	if first[0].sha == first[1].sha {
		t.Errorf("both arms committed the same sha %q: the arms no longer differ in their trees", first[0].sha)
	}
}

// mustGitIdentity runs one git query in dir under the same deterministic
// environment the runner commits with, and returns its trimmed output.
func mustGitIdentity(t *testing.T, dir string, args ...string) string {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skipf("git not available: %v", err)
	}
	out, err := runGitIdentity(dir, gitBin, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// TestInitIdentityRepoIsReproducible pins determinism at its narrowest: two
// copies of the same fixture, committed separately, get the same commit sha.
func TestInitIdentityRepoIsReproducible(t *testing.T) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skipf("git not available: %v", err)
	}
	var shas []string
	for i := 0; i < 2; i++ {
		dir := t.TempDir()
		if err := copyTree(filepath.Join("..", "e2e", "lab", "attr-base"), dir); err != nil {
			t.Fatalf("copy fixture: %v", err)
		}
		sha, err := initIdentityRepo(dir, gitBin)
		if err != nil {
			t.Fatalf("initIdentityRepo: %v", err)
		}
		shas = append(shas, sha)
	}
	if shas[0] != shas[1] {
		t.Errorf("commit sha is not reproducible: %q then %q", shas[0], shas[1])
	}
}

// TestRunnerLeavesClassicCopiesWithoutARepository pins the scope of the fix:
// the two published flows keep the copy they always had (no repository), so
// their environment does not move. Only an identity-needing flow gets the
// pristine commit.
func TestRunnerLeavesClassicCopiesWithoutARepository(t *testing.T) {
	flow, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatal(err)
	}
	if flow.NeedsIdentity() {
		t.Fatal("cold-build-test NeedsIdentity() = true: the published flow's environment must not move")
	}
	checked := 0
	exec := func(ctx context.Context, arm Arm, copyDir, artifactDir string) error {
		checked++
		if _, err := os.Stat(filepath.Join(copyDir, ".git")); !os.IsNotExist(err) {
			t.Errorf("%s copy carries a repository (%v): a classic flow keeps the copy it always had", arm, err)
		}
		return nil
	}
	r := &Runner{Flow: flow, Runs: 1, CandidateFaust: fixtureRepo(t), CandidateProse: fixtureRepo(t), Out: t.TempDir(), Exec: exec}
	recs, err := r.RunAll(context.Background())
	if err != nil {
		t.Fatalf("RunAll: %v", err)
	}
	if checked != 2 {
		t.Fatalf("executed %d copies, want 2", checked)
	}
	for _, rec := range recs {
		if rec.Identity != "" {
			t.Errorf("%s copy recorded identity %q for a flow that needs none", rec.Arm, rec.Identity)
		}
	}
}

// TestRunnerFailsLoudlyWhenGitIsMissing pins the other half of the contract: a
// batch whose copies cannot be given the identity the flow needs must fail
// before any run, naming git, instead of scoring an incomparable arm as if it
// had compared.
func TestRunnerFailsLoudlyWhenGitIsMissing(t *testing.T) {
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
		CandidateFaust: filepath.Join("..", "e2e", "lab", "attr-contract"),
		CandidateProse: filepath.Join("..", "e2e", "lab", "attr-base"),
		Out:            out,
		// A binary that cannot exist: the batch must refuse to run.
		GitBin: filepath.Join(t.TempDir(), "no-git-here"),
		Exec:   exec,
	}
	recs, err := r.RunAll(context.Background())
	if err == nil {
		t.Fatalf("RunAll succeeded with an unusable git; want a loud failure before any run (records: %v)", recs)
	}
	if copies != 0 {
		t.Errorf("%d copies executed, want 0: no arm may be scored without the identity it needs", copies)
	}
	t.Logf("RunAll refused the batch with: %v", err)
	for _, want := range []string{"git", "no run was executed", flow.Flow} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
	if entries, err := os.ReadDir(out); err == nil && len(entries) > 0 {
		t.Errorf("the failed batch created %d entries under %s: nothing may be prepared", len(entries), out)
	}
}
