package baseline

// Unit tests for T68/S28.2 and S28.3's ground truth: the record must not let a
// second observation destroy the first one, and two observations of one
// identity that disagree are a fact (`unstable`), never a cause
// (`newly_failing`, `fixed`).
//
// Everything here is state and classification, so it is tested here rather than
// through the binary; the CLI-level shape (samples in the JSON row, the text
// line, the exit code) is pinned in cmd/jai_faust/t68_test.go.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cleanID is the clean identity of one commit: the state an edit is attributed
// against, and the identity a `--remeasure` on a clean tree compares with
// itself.
func cleanID() Identity {
	return Identity{Sha: strings.Repeat("a", 40), TreeHash: strings.Repeat("b", 40)}
}

// otherCommit is a clean identity of a different commit.
func otherCommit() Identity {
	return Identity{Sha: strings.Repeat("c", 40), TreeHash: strings.Repeat("d", 40)}
}

func declaredAB() []Check { return []Check{{Name: "a"}, {Name: "b"}} }

func evalEntry(id Identity, recs ...CheckRecord) Entry {
	return entryOf(id, recs...)
}

// ── S28.2: a base is immutable, and a second observation is kept ─────────

func TestT68PutKeepsTheBaseEligibleObservationBesideTheNewOne(t *testing.T) {
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	id := cleanID()
	declared := declaredAB()

	base := evalEntry(id,
		rec("a", "cmd-a", StatusPassed, "sha256:a1", 0),
		rec("b", "cmd-b", StatusPassed, "sha256:b1", 0))
	if _, err := st.Put(base, declared); err != nil {
		t.Fatalf("Put base: %v", err)
	}

	// The same identity observed again, and this time b fails: the observation
	// that already serves as a base must not be replaced by it (S28.2), or a
	// flake would destroy the only evidence that b ever passed.
	second := evalEntry(id,
		rec("a", "cmd-a", StatusPassed, "sha256:a1", 0),
		rec("b", "cmd-b", StatusFailed, "sha256:b2", 1))
	if _, err := st.Put(second, declared); err != nil {
		t.Fatalf("Put second observation: %v", err)
	}

	reopened, warns, err := Open(state, "/repo/root", "demo")
	if err != nil || len(warns) != 0 {
		t.Fatalf("Open: err=%v warns=%v", err, warns)
	}
	entries := reopened.Entries()
	if len(entries) != 2 {
		t.Fatalf("stored %d entries for one identity observed twice, want 2 (kept beside each other)", len(entries))
	}
	for i, e := range entries {
		if !e.Identity.Equal(id) {
			t.Fatalf("entry %d carries identity %+v, want %+v", i, e.Identity, id)
		}
	}
	// Find returns the original observation: the base stays the base.
	found := reopened.Find(id)
	if found == nil {
		t.Fatal("Find lost the recorded identity")
	}
	if found.Checks[1].Status != StatusPassed {
		t.Fatalf("Find returned the later observation (%q); the first one is the base", found.Checks[1].Status)
	}
	if got := reopened.Observations(id, "b"); got != 2 {
		t.Fatalf("Observations(%q) = %d, want 2", "b", got)
	}
	if got := reopened.Observations(id, "a"); got != 2 {
		t.Fatalf("Observations(%q) = %d, want 2", "a", got)
	}
	if got := reopened.Observations(otherCommit(), "b"); got != 0 {
		t.Fatalf("Observations for another identity = %d, want 0", got)
	}
}

func TestT68PutReplacesARecordThatWasNeverABase(t *testing.T) {
	// A `--only` record is partial, so it is never eligible as a base (S25.5)
	// and nothing is lost by replacing it with the record of a full run
	// (S28.2): the base-immutability rule protects bases, not every byte ever
	// written.
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	id := cleanID()

	partial := evalEntry(id, rec("a", "cmd-a", StatusPassed, "sha256:a1", 0))
	if _, err := st.Put(partial, declaredAB()); err != nil {
		t.Fatal(err)
	}
	full := evalEntry(id,
		rec("a", "cmd-a", StatusPassed, "sha256:a1", 0),
		rec("b", "cmd-b", StatusPassed, "sha256:b1", 0))
	if _, err := st.Put(full, declaredAB()); err != nil {
		t.Fatal(err)
	}

	entries := st.Entries()
	if len(entries) != 1 {
		t.Fatalf("stored %d entries, want 1: the partial record was never a base", len(entries))
	}
	if len(entries[0].Checks) != 2 {
		t.Fatalf("kept %d checks, want the full record's 2: %+v", len(entries[0].Checks), entries[0].Checks)
	}
}

func TestT68RetentionDropsTheOldestEntryAndTheNextRunRegistersAgain(t *testing.T) {
	// Retention stays bounded (MaxEntries). When it has to drop an entry it
	// drops the oldest observation, and a dropped base is not a lost truth: the
	// next comparison finds nothing to attribute against and registers a fresh
	// base, exactly as it would with no record at all (S20/S28.2).
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	declared := declaredAB()
	base := cleanID()
	if _, err := st.Put(evalEntry(base,
		rec("a", "cmd-a", StatusPassed, "sha256:a1", 0),
		rec("b", "cmd-b", StatusPassed, "sha256:b1", 0)), declared); err != nil {
		t.Fatal(err)
	}

	// MaxEntries-1 unrelated identities, then one more: the oldest entry (the
	// base) is the one retention drops.
	for i := 0; i < MaxEntries; i++ {
		id := Identity{Sha: strings.Repeat("e", 40), TreeHash: strings.Repeat("f", 40),
			DiffHash: "sha256:" + strings.Repeat("0", 2) + string(rune('a'+i)), Dirty: true}
		if _, err := st.Put(evalEntry(id, rec("a", "cmd-a", StatusPassed, "sha256:x", 0)), declared); err != nil {
			t.Fatal(err)
		}
	}

	entries := st.Entries()
	if len(entries) != MaxEntries {
		t.Fatalf("retained %d entries, want the bound %d", len(entries), MaxEntries)
	}
	for _, e := range entries {
		if e.Identity.Equal(base) {
			t.Fatalf("the oldest entry survived retention: %+v", e.Identity)
		}
	}
	// The surviving record is still readable state, and the next comparison
	// against that commit has no base to attribute against.
	if _, _, err := Open(state, "/repo/root", "demo"); err != nil {
		t.Fatalf("a trimmed record must still be readable state: %v", err)
	}
	dirty := Identity{Sha: base.Sha, TreeHash: base.TreeHash, DiffHash: "sha256:zz", Dirty: true}
	if base := st.ResolveBase(dirty, declared); base != nil {
		t.Fatalf("ResolveBase found %+v after the only base was dropped: the caller must register a new one", base.Identity)
	}
}

// ── S28.2 / S28.3: one identity measured twice is a fact, not a cause ────

func TestT68ClassifySameIdentityDisagreementIsUnstable(t *testing.T) {
	id := cleanID()
	checks := []Check{{Name: "flaky", Cmd: "cmd"}}

	cases := []struct {
		name string
		base CheckRecord
		head CheckRecord
		want string
	}{
		{
			name: "passed then failed",
			base: rec("flaky", "cmd", StatusPassed, "sha256:1", 0),
			head: rec("flaky", "cmd", StatusFailed, "sha256:2", 1),
			want: Unstable,
		},
		{
			name: "failed then passed",
			base: rec("flaky", "cmd", StatusFailed, "sha256:1", 1),
			head: rec("flaky", "cmd", StatusPassed, "sha256:2", 0),
			want: Unstable,
		},
		{
			name: "failed with different output",
			base: rec("flaky", "cmd", StatusFailed, "sha256:1", 1),
			head: rec("flaky", "cmd", StatusFailed, "sha256:2", 1),
			want: Unstable,
		},
		{
			name: "agreeing passes are still green",
			base: rec("flaky", "cmd", StatusPassed, "sha256:1", 0),
			head: rec("flaky", "cmd", StatusPassed, "sha256:1", 0),
			want: Passed,
		},
		{
			name: "agreeing failures keep the same output",
			base: rec("flaky", "cmd", StatusFailed, "sha256:1", 1),
			head: rec("flaky", "cmd", StatusFailed, "sha256:1", 1),
			want: StillFailingSameOutput,
		},
	}

	for _, tc := range cases {
		verdicts := Classify(checks, evalEntry(id, tc.base), evalEntry(id, tc.head))
		if len(verdicts) != 1 {
			t.Fatalf("%s: verdicts = %+v", tc.name, verdicts)
		}
		v := verdicts[0]
		if v.Attribution != tc.want {
			t.Fatalf("%s: attribution = %q, want %q (detail %q)", tc.name, v.Attribution, tc.want, v.Detail)
		}
		if tc.want == Unstable {
			// The verdict is a fact about the measurement, never a cause: the
			// tree did not move between the two observations.
			for _, never := range []string{NewlyFailing, Fixed, StillFailingChangedOutput, Passed} {
				if v.Attribution == never {
					t.Fatalf("%s: attribution = %q, which attributes to an edit that never happened", tc.name, never)
				}
			}
			if Clean(v.Attribution) {
				t.Fatalf("%s: unstable must never be clean (never exit 0)", tc.name)
			}
			if v.Detail == "" {
				t.Fatalf("%s: unstable must carry the reason in detail", tc.name)
			}
		}
	}
}

func TestT68DifferentIdentitiesKeepAttributing(t *testing.T) {
	// PRESERVE: a genuinely different base identity (an edited tree, or another
	// commit) keeps today's vocabulary — the fix is about an identity compared
	// against itself, not about attribution in general.
	base := cleanID()
	head := Identity{Sha: base.Sha, TreeHash: base.TreeHash, DiffHash: "sha256:beef", Dirty: true}
	checks := []Check{{Name: "a", Cmd: "cmd"}, {Name: "b", Cmd: "cmd"}}

	verdicts := Classify(checks,
		evalEntry(base,
			rec("a", "cmd", StatusPassed, "sha256:1", 0),
			rec("b", "cmd", StatusFailed, "sha256:2", 1)),
		evalEntry(head,
			rec("a", "cmd", StatusFailed, "sha256:3", 2),
			rec("b", "cmd", StatusPassed, "sha256:4", 0)))
	if verdicts[0].Attribution != NewlyFailing {
		t.Fatalf("edited tree: attribution = %q, want %q", verdicts[0].Attribution, NewlyFailing)
	}
	if verdicts[1].Attribution != Fixed {
		t.Fatalf("edited tree: attribution = %q, want %q", verdicts[1].Attribution, Fixed)
	}
}

// The report's numbers must survive the new vocabulary: an unstable verdict is
// a recorded record, so it is measured (both runs happened) and never green.
func TestT68UnstableIsMeasuredAndNeverClean(t *testing.T) {
	id := cleanID()
	verdicts := Classify([]Check{{Name: "a", Cmd: "cmd"}},
		evalEntry(id, rec("a", "cmd", StatusPassed, "sha256:1", 0)),
		evalEntry(id, rec("a", "cmd", StatusFailed, "sha256:2", 1)))
	v := verdicts[0]
	if !v.Measured {
		t.Fatal("an unstable check was measured twice: measured must be true")
	}
	if Clean(v.Attribution) {
		t.Fatalf("Clean(%q) = true: an unstable check must never exit 0", v.Attribution)
	}
}

// The state file carries both observations on disk, not only in memory: the
// evidence a flake destroys is the evidence the next invocation needs.
func TestT68BothObservationsSurviveTheAtomicWrite(t *testing.T) {
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	id := cleanID()
	for _, r := range [][]CheckRecord{
		{rec("a", "cmd", StatusPassed, "sha256:1", 0)},
		{rec("a", "cmd", StatusFailed, "sha256:2", 1)},
	} {
		if _, err := st.Put(evalEntry(id, r...), []Check{{Name: "a"}}); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(st.Path())
	if err != nil {
		t.Fatal(err)
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("state file is not readable JSON: %v", err)
	}
	if len(f.Entries) != 2 {
		t.Fatalf("state file holds %d entries, want both observations: %s", len(f.Entries), raw)
	}
	statuses := []string{f.Entries[0].Checks[0].Status, f.Entries[1].Checks[0].Status}
	if statuses[0] != StatusPassed || statuses[1] != StatusFailed {
		t.Fatalf("state file holds %v, want the pass first and the failure beside it", statuses)
	}
}

// ── S28.7: ${VAR} resolves, and the fingerprint does not move ─────────────

func TestT68EnumerateResolvesVarsButFingerprintsTheDeclaration(t *testing.T) {
	repo := t.TempDir()
	m := parseManifest(t, `version: 1
name: demo
short: demo
purpose: A declared cwd and value built from whitelisted variables.
path: "."
commands:
  build:
    cmd: test -f marker.txt
    cwd: ${REPO_ROOT}/sub
    env:
      TAG: ${HOME}/tag
`)
	vars := map[string]string{"REPO_ROOT": repo, "HOME": "/home/someone"}
	checks := Enumerate(m, repo, vars)
	if len(checks) != 1 {
		t.Fatalf("enumerated %d checks, want 1", len(checks))
	}
	c := checks[0]
	if c.Cwd != filepath.Join(repo, "sub") {
		t.Fatalf("resolved cwd = %q, want %q (${REPO_ROOT} resolves as it does in services)", c.Cwd, filepath.Join(repo, "sub"))
	}
	if c.CwdError != "" {
		t.Fatalf("a whitelisted ${REPO_ROOT} was reported unusable: %q", c.CwdError)
	}
	if c.Env["TAG"] != "/home/someone/tag" {
		t.Fatalf("resolved env TAG = %q, want %q", c.Env["TAG"], "/home/someone/tag")
	}
	// The declaration is preserved for the capability document, so the
	// fingerprint committed to faust.lock is the same on every machine.
	if c.DeclaredCwd != "${REPO_ROOT}/sub" {
		t.Fatalf("DeclaredCwd = %q, want the declared form", c.DeclaredCwd)
	}
	if c.DeclaredEnv["TAG"] != "${HOME}/tag" {
		t.Fatalf("DeclaredEnv TAG = %q, want the declared form", c.DeclaredEnv["TAG"])
	}
	doc := SetDoc([]Check{c})
	item := doc["checks"].([]any)[0].(map[string]any)
	if item["cwd"] != "${REPO_ROOT}/sub" {
		t.Fatalf("set doc cwd = %v, want the declared form (a resolved path would differ per machine)", item["cwd"])
	}
	envDoc, _ := item["env"].(map[string]any)
	if envDoc["TAG"] != "${HOME}/tag" {
		t.Fatalf("set doc env TAG = %v, want the declared form", envDoc["TAG"])
	}

	// A name this machine cannot resolve is not silently left literal: the
	// check is not_measured with its own cause.
	nilVars := Enumerate(m, repo, nil)
	if got := nilVars[0].DeclError(); !strings.Contains(got, "REPO_ROOT") {
		t.Fatalf("unresolved ${REPO_ROOT} detail = %q, want it named", got)
	}
	if res := Run(nilVars[0]); res.Status != StatusNotMeasured {
		t.Fatalf("a check with an unresolvable cwd ran anyway: %+v", res)
	}
}

func TestT68ResolvedCwdIsStillContainmentChecked(t *testing.T) {
	// Resolution happens before the containment check, so a variable cannot be
	// used to declare a cwd that looks contained and resolves outside.
	repo := t.TempDir()
	m := parseManifest(t, `version: 1
name: demo
short: demo
purpose: A cwd that resolves outside the repository.
path: "."
commands:
  build:
    cmd: "true"
    cwd: ${ESCAPE}
`)
	checks := Enumerate(m, repo, map[string]string{"REPO_ROOT": repo, "ESCAPE": filepath.Join(repo, "..", "outside")})
	if checks[0].CwdError == "" {
		t.Fatalf("a cwd resolving outside the repository was accepted: %+v", checks[0])
	}
	if res := Run(checks[0]); res.Status != StatusNotMeasured {
		t.Fatalf("escaping resolved cwd status = %q, want not_measured", res.Status)
	}
}
