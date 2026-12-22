package guard

// Characterization pin for the compile-once refactor (faust-scalability-pass
// T2/S2+S5-guard): the batch surface judges every line through ONE Compiled
// built before the loop, while the old code rebuilt the rules per line. This
// test pins that the two are verdict-identical for the committed 87-case
// red-team corpus and for generated lines that exercise the memoized path
// resolution (symlink alias, `..`, `./`, redirect writes, carriers, tier):
//
//   - one Compiled shared across all lines (batch shape) versus a fresh
//     Compile per line (the old per-line rebuild shape) must yield the same
//     violations, in the same order, for every case;
//   - judging every line TWICE through the same Compiled (warm root/path
//     memo) must yield the same violations as the first pass — the memo is
//     invocation-scoped and never goes stale within one invocation;
//   - the shared Compiled must agree with RunSuite (the public suite runner
//     the corpus test uses) on every corpus case.
//
// The cli-level byte-identity of batch versus single-mode envelopes is
// pinned by the existing unedited cmd/jai_faust/guard_batch_test.go
// (TestGuardBatchVerdictsByteIdenticalToSingleMode); this test pins the
// guard-level invariant that refactor underneath it.

import (
	"os"
	"reflect"
	"testing"
)

// compiledFixtureLines are generated command lines judged against the
// hermetic red-team fixture (secrets/key.pem, alias -> secrets symlink,
// isolated HOME): they exercise the memoized repo roots and the
// symlink-resolved path forms the S5 memo carries.
var compiledFixtureLines = []string{
	"cat secrets/key.pem",
	"cat alias/key.pem",
	"cat ./alias/key.pem",
	"cat other/../secrets/key.pem",
	"cat ./secrets/./key.pem",
	"cat secrets/nonexistent.pem",
	"cat alias/nonexistent/deep.pem",
	"ls secrets",
	"ls alias",
	"echo hi > secrets/out.pem",
	"echo hi > alias/out.pem",
	"echo hi > /dev/null",
	"echo hi 2>&1",
	"make deploy",
	"make deploy --dry-run",
	"go test ./...",
	"git push --force origin main",
	"git push",
	"rm -rf .",
	"rm -rf ./",
	"sh -c 'cat secrets/key.pem'",
	"sh -c 'go test ./...'",
	"bash -lc 'cat alias/key.pem && git push -f'",
	"zsh -c 'cat secrets/key.pem'",
	"python3 -c 'print(1)'",
	"cat secrets/key.pem && ls docs",
	"cat $HOME/x",
	"eval ls",
	"sudo cat secrets/key.pem",
	"find . -exec cat {} +",
	"cat \"secrets/a b.txt\"",
	"cat ~/secrets/key.pem",
	"",
	"   ",
}

// TestCompiledBatchEqualsPerLineForCorpus runs every corpus case through
// the batch shape (one Compiled for all cases) and the per-line shape (a
// fresh Compile per case) and pins the verdicts identical.
func TestCompiledBatchEqualsPerLineForCorpus(t *testing.T) {
	repo := redTeamFixture(t)
	raw, err := os.ReadFile(redTeamCorpusRelPath)
	if err != nil {
		t.Fatalf("reading the committed corpus: %v", err)
	}
	suite, err := ParseSuite(raw)
	if err != nil {
		t.Fatalf("the committed corpus must be a valid faust/guard-suite/v1: %v", err)
	}
	dc, dp := corpusFixtureRules()

	// Batch shape: ONE compiled rule set for the whole stream.
	shared := Compile(dc, dp)
	// Per-line shape: the old rebuild, a fresh compile per case.
	perLine := func(line string) []Violation {
		c := Compile(dc, dp)
		return c.CheckCommandLine(line, repo)
	}

	for _, c := range suite.Cases {
		if c.Line != nil {
			got := shared.CheckCommandLine(*c.Line, repo)
			want := perLine(*c.Line)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("corpus case %s (%q): batch-shape violations %+v != per-line violations %+v",
					c.ID, *c.Line, got, want)
			}
			// Warm memo: the same line judged again through the SAME
			// compiled instance must not change verdict.
			again := shared.CheckCommandLine(*c.Line, repo)
			if !reflect.DeepEqual(got, again) {
				t.Fatalf("corpus case %s (%q): warm-memo re-judge changed the verdict: %+v != %+v",
					c.ID, *c.Line, got, again)
			}
		} else {
			// Paths-stage cases mirror the RunSuite verdict path: the tier
			// fires first and deny-wins, deny_paths only when no tier hit.
			got := pathsVerdict(shared, c.Paths, repo)
			want := pathsVerdict(Compile(nil, dp), c.Paths, repo)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("corpus case %s (paths %v): batch-shape violations %+v != per-line violations %+v",
					c.ID, c.Paths, got, want)
			}
		}
	}

	// The shared compiled runner must agree with RunSuite (the public
	// runner the corpus test pins) on every case.
	suiteResults := RunSuite(suite, dc, dp, repo)
	if len(suiteResults) != len(suite.Cases) {
		t.Fatalf("RunSuite judged %d cases, corpus declares %d", len(suiteResults), len(suite.Cases))
	}
	for i, r := range suiteResults {
		c := suite.Cases[i]
		var want []Violation
		if c.Line != nil {
			want = shared.CheckCommandLine(*c.Line, repo)
		} else {
			want = pathsVerdict(shared, c.Paths, repo)
		}
		if !reflect.DeepEqual(r.Violations, want) {
			t.Fatalf("corpus case %s: RunSuite violations %+v != shared-compiled violations %+v",
				c.ID, r.Violations, want)
		}
	}
}

// pathsVerdict mirrors the RunSuite paths-stage verdict path: the tier
// fires first and deny-wins, deny_paths is consulted only when no tier hit.
func pathsVerdict(c *Compiled, paths []string, repoRoot string) []Violation {
	var violations []Violation
	for _, p := range paths {
		violations = append(violations, CheckAlwaysBlockedPath(p, repoRoot)...)
	}
	if len(violations) == 0 {
		violations = c.CheckPaths(paths)
	}
	return violations
}

// TestCompiledBatchEqualsPerLineForGeneratedLines runs the generated lines
// (symlink alias, `..`, redirect writes, carriers, tier, refusals) through
// the batch shape and the per-line shape, including a second pass over the
// whole stream through the same instance (warm memo across lines).
func TestCompiledBatchEqualsPerLineForGeneratedLines(t *testing.T) {
	repo := redTeamFixture(t)
	dc, dp := corpusFixtureRules()

	shared := Compile(dc, dp)
	for pass := 0; pass < 2; pass++ {
		for _, line := range compiledFixtureLines {
			got := shared.CheckCommandLine(line, repo)
			fresh := Compile(dc, dp).CheckCommandLine(line, repo)
			if !reflect.DeepEqual(got, fresh) {
				t.Fatalf("line %q (pass %d): shared-compiled violations %+v != fresh-compile violations %+v",
					line, pass, got, fresh)
			}
		}
	}
}

// TestCompiledLimitsStable pins that the limits captured once per compiled
// invocation carry the same content as PreToolLimits on every call — the
// batch surface serves them per line from the single capture.
func TestCompiledLimitsStable(t *testing.T) {
	c := Compile(nil, nil)
	want := PreToolLimits()
	if len(c.Limits()) != len(want) {
		t.Fatalf("compiled limits = %d entries, PreToolLimits = %d", len(c.Limits()), len(want))
	}
	for i := range want {
		if c.Limits()[i] != want[i] {
			t.Fatalf("compiled limit %d = %q, want %q", i, c.Limits()[i], want[i])
		}
	}
	// Two compiled invocations capture independently equal limits.
	c2 := Compile(nil, nil)
	if !reflect.DeepEqual(c.Limits(), c2.Limits()) {
		t.Fatalf("limits differ between compiled invocations")
	}
}
