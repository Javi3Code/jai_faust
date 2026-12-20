package guard

// Corpus count evidence (T7, S7): README.md documents a red-team corpus of
// 77 adversarial cases. This test pins that documented count against the
// committed artifact itself — it parses testdata/guard-redteam.json and
// asserts the schema id and the case count — so the number in the README is
// test-enforced, not prose: adding or dropping a case without updating the
// README turns the suite red. The corpus is never edited here; only the
// assertion is the contract.

import (
	"encoding/json"
	"os"
	"testing"
)

// redTeamCorpusCaseCount is the count README.md documents for
// testdata/guard-redteam.json. Changing it means changing the README claim
// in the same commit.
const redTeamCorpusCaseCount = 77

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
