package guard

// Corpus count evidence (T7, S7; extended by faust-advisory-final T8/S10):
// README.md documents a red-team corpus of 87 adversarial cases. This test
// pins that documented count against the committed artifact itself — it
// parses testdata/guard-redteam.json and asserts the schema id and the case
// count — and, since S10, it ALSO parses the number README.md documents and
// compares it with the corpus count, so editing the README number alone
// turns the suite red (the drift the earlier artifact→constant pin could not
// catch). The corpus is never edited here; only the assertion is the
// contract.

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"testing"
)

// redTeamCorpusCaseCount is the count README.md documents for
// testdata/guard-redteam.json. Changing it means changing the README claim
// in the same commit.
const redTeamCorpusCaseCount = 87

// readmeRelPath is the repository README, the human record whose documented
// corpus count this test parses.
const readmeRelPath = "../../README.md"

// readmeCorpusCountPattern matches the count README.md documents for the
// red-team corpus: "A red-team corpus of <N> adversarial cases".
var readmeCorpusCountPattern = regexp.MustCompile(`red-team corpus of (\d+) adversarial cases`)

func TestRedTeamCorpusCount(t *testing.T) {
	raw, err := os.ReadFile(redTeamCorpusRelPath)
	if err != nil {
		t.Fatalf("reading the committed corpus: %v", err)
	}
	var doc struct {
		Schema string            `json:"schema"`
		Cases  []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("the committed corpus must be valid JSON: %v", err)
	}
	if doc.Schema != SuiteSchemaID {
		t.Fatalf("corpus schema = %q, want %q", doc.Schema, SuiteSchemaID)
	}
	if len(doc.Cases) != redTeamCorpusCaseCount {
		t.Fatalf("corpus has %d cases, README documents %d — update README.md "+
			"and this constant together", len(doc.Cases), redTeamCorpusCaseCount)
	}
	// S10: the README claim itself is parsed and compared with the corpus,
	// so editing the documented number alone — without touching the artifact
	// or this constant — turns the suite red.
	readme, err := os.ReadFile(readmeRelPath)
	if err != nil {
		t.Fatalf("reading README.md: %v", err)
	}
	m := readmeCorpusCountPattern.FindSubmatch(readme)
	if m == nil {
		t.Fatalf("README.md does not document the red-team corpus count with the pattern %q — "+
			"the drift claim needs a parseable number", readmeCorpusCountPattern.String())
	}
	readmeCount, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatalf("parsing the README corpus count %q: %v", string(m[1]), err)
	}
	if readmeCount != len(doc.Cases) {
		t.Fatalf("README documents %d adversarial cases but the committed corpus has %d — "+
			"editing the README number alone turns the suite red", readmeCount, len(doc.Cases))
	}
	if readmeCount != redTeamCorpusCaseCount {
		t.Fatalf("README documents %d cases, this test pins %d — keep the README claim, the "+
			"constant and the artifact in one commit", readmeCount, redTeamCorpusCaseCount)
	}
	// The parsed suite must also be the canonical one: strict decode accepts
	// the document and reports the same count through the public interface.
	suite, err := ParseSuite(raw)
	if err != nil {
		t.Fatalf("ParseSuite on the committed corpus: %v", err)
	}
	if suite.Schema != SuiteSchemaID {
		t.Fatalf("parsed schema = %q, want %q", suite.Schema, SuiteSchemaID)
	}
	if len(suite.Cases) != redTeamCorpusCaseCount {
		t.Fatalf("ParseSuite reports %d cases, want %d", len(suite.Cases), redTeamCorpusCaseCount)
	}
}
