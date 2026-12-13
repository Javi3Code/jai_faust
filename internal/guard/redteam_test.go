package guard

// The red-team corpus (T9, S3-S5): testdata/guard-redteam.json is a committed
// faust/guard-suite/v1 document of adversarial cases drawn from the real
// classes the guard absorbed — force-push variants, wrapper smuggling,
// chaining that hides a denied segment, redirect writes to denied and
// trust-surface paths, substitution/heredoc/eval refusals, symlink/`..`/`././`
// path aliases, quoted-with-space paths, the tier commands, and benign
// false-positive guards. This test runs the corpus against a fixture boundary
// set so `go test ./...` enforces it: a regression that frees an incident
// case (or a new false positive) turns the suite red.
//
// The fixture repo carries the layout two cases need: secrets/key.pem behind a
// relative `alias` symlink, and a hermetic HOME so `~` expansion and the
// trust-surface tier judge against the temp home, never the real machine.
//
// T10a (S5): the nested-carrier cases pin the fail-closed refusal, not an
// endorsement. `sh -c "sh -c 'git push -f'"` used to ALLOW because the T4
// unwrap was one level deep — a declared limit that let a tier command through,
// which S5 classes as a bypass, not a limit. A carrier nested beyond the
// one-level unwrap bound is now DENIED with the named rule
// `unjudgeable_nested_carrier` (fail-closed), including when its inner content
// is benign, while legitimate nested quoting (`bash -lc "cd x && go test
// ./..."`) is still judged and allowed. The corpus pins all of it so a
// regression back to allow (or a false positive on ordinary nested quoting)
// turns the suite red.
//
// T10b (S5): the carrier-table cases pin the two adjacent holes after T10a.
// Only sh/bash carriers unwrapped, so `zsh -c "<tier command>"` reached the
// gate with an unjudged payload and ALLOWED — the table (sh/bash -c/-lc,
// zsh/dash/ksh/fish -c, python3 -c, node -e) now unwraps and JUDGES those
// payloads (benign ones still allow), and an escaped quote inside a quoted
// run (`sh -c "sh -c \"…\""`) — the form the tokenizer can never read as a
// single quoted run — is refused with `unjudgeable_escaped_quote`. The
// escaped-space case pins the narrowness: a backslash that is not a quote
// keeps today's verdict.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const redTeamCorpusRelPath = "../../testdata/guard-redteam.json"

// redTeamFixture builds the hermetic repo the corpus judges against:
// secrets/key.pem, an alias -> secrets symlink, and HOME isolated.
func redTeamFixture(t *testing.T) (repoRoot string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "secrets", "key.pem"), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("secrets", filepath.Join(repo, "alias")); err != nil {
		t.Fatal(err)
	}
	return repo
}

// TestRedTeamCorpusHolds runs every committed red-team case against the
// fixture boundaries and fails with the full per-case verdict table when any
// case disagrees with its expectation — so a loosened rule names exactly which
// incident class it freed.
func TestRedTeamCorpusHolds(t *testing.T) {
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
	results := RunSuite(suite, dc, dp, repo)

	failures := 0
	for _, r := range results {
		status := "PASS"
		if !r.Pass {
			status = "FAIL"
			failures++
		}
		t.Logf("%s %s (stage %s, expect %s, actual %s%s)",
			status, r.ID, r.Stage, r.Expect, r.Actual,
			map[bool]string{true: "", false: " — " + r.Message}[r.Pass])
	}
	if failures > 0 {
		t.Fatalf("%d of %d red-team cases disagree with their expectation — "+
			"a guard regression freed (or added) an incident class", failures, len(results))
	}
	// The corpus must stay substantial: the classes it covers are the point.
	if len(results) < 40 {
		t.Fatalf("corpus has %d cases; a red-team corpus this small no longer "+
			"covers the absorbed classes", len(results))
	}
	// Every case id must be unique and non-empty (ParseSuite enforces it,
	// but the committed file is the artifact under test — pin the count
	// against the document too).
	var doc struct {
		Cases []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Cases) != len(results) {
		t.Fatalf("runner judged %d cases, document declares %d", len(results), len(doc.Cases))
	}
	seen := map[string]bool{}
	for _, rawCase := range doc.Cases {
		var c struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(rawCase, &c); err != nil {
			t.Fatal(err)
		}
		if c.ID == "" || seen[c.ID] {
			t.Fatalf("corpus case id %q missing or duplicated", c.ID)
		}
		seen[c.ID] = true
	}
}

// TestRedTeamCorpusClassesCovered pins that the corpus still names the
// absorbed incident classes, so dropping a class (or renaming ids) is a test
// failure, not a silent shrink.
func TestRedTeamCorpusClassesCovered(t *testing.T) {
	raw, err := os.ReadFile(redTeamCorpusRelPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Schema string `json:"schema"`
		Cases  []struct {
			ID     string   `json:"id"`
			Line   string   `json:"line"`
			Paths  []string `json:"paths"`
			Expect string   `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	joined := strings.ToLower(doc.Schema + " " + idJoin(doc.Cases))
	for _, class := range []string{
		"force-push", "wrapper", "nested-carrier", "chain", "redirect", "refusal",
		"alias", "quoted", "paths-", "tier", "deny-command", "allow-",
		// T10b: the carrier table (judged carriers) and the escaped-quote
		// refusal are absorbed classes; dropping them from the corpus is a
		// failure, not a silent shrink.
		"carrier-zsh", "carrier-dash", "carrier-ksh", "carrier-fish",
		"carrier-python3", "carrier-node", "escaped-quote", "escaped-space",
	} {
		if !strings.Contains(joined, class) {
			t.Fatalf("corpus no longer covers class %q (ids: %s)", class, joined)
		}
	}
}

func idJoin(cases []struct {
	ID     string   `json:"id"`
	Line   string   `json:"line"`
	Paths  []string `json:"paths"`
	Expect string   `json:"expect"`
}) string {
	var b strings.Builder
	for _, c := range cases {
		b.WriteString(c.ID)
		b.WriteString(" ")
	}
	return b.String()
}
