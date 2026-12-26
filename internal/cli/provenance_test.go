package cli

// Unit tests for the S2 provenance vocabulary (SPEC §4.6): the derivation
// helper, the exact class strings, the reserved `inferred` class that is never
// emitted, and the additive key order of every wrapped row.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/guard"
	"github.com/Javi3Code/jai_faust/v2/internal/receipt"
)

// TestProvenanceVocabularyExact pins the three emittable class strings.
func TestProvenanceVocabularyExact(t *testing.T) {
	if provenanceObserved != "observed" {
		t.Fatalf("provenanceObserved = %q, want observed", provenanceObserved)
	}
	if provenanceDeclared != "declared" {
		t.Fatalf("provenanceDeclared = %q, want declared", provenanceDeclared)
	}
	if provenanceNotMeasured != "not_measured" {
		t.Fatalf("provenanceNotMeasured = %q, want not_measured", provenanceNotMeasured)
	}
}

// TestCheckRowProvenanceClasses pins every derivation combination: excluded by
// --only is not_measured, a replayed result is declared, a check measured in
// this invocation is observed, anything else unmeasured is not_measured — and
// `inferred` is never returned.
func TestCheckRowProvenanceClasses(t *testing.T) {
	cases := []struct {
		name     string
		excluded bool
		replayed bool
		measured bool
		want     string
	}{
		{"measured now", false, false, true, "observed"},
		{"recorded replay", false, true, true, "declared"},
		{"recorded replay hole", false, true, false, "declared"},
		{"excluded by --only", true, false, false, "not_measured"},
		{"excluded by --only even in replay", true, true, true, "not_measured"},
		{"hole", false, false, false, "not_measured"},
	}
	for _, tc := range cases {
		got := checkRowProvenance(tc.excluded, tc.replayed, tc.measured)
		if got != tc.want {
			t.Fatalf("%s: checkRowProvenance(%v,%v,%v) = %q, want %q",
				tc.name, tc.excluded, tc.replayed, tc.measured, got, tc.want)
		}
		if got == "inferred" {
			t.Fatalf("%s: helper emitted the reserved inferred class", tc.name)
		}
	}
}

// TestDeltaCheckRowProvenanceIsLastKey: provenance is appended as the last key
// of a check/delta row.
func TestDeltaCheckRowProvenanceIsLastKey(t *testing.T) {
	row := deltaCheckData{
		Name: "commands.build", Cmd: "go build ./...",
		Attribution: "passed", Measured: true, Samples: 1,
		BaseExitCode: 0, HeadExitCode: 0,
		Provenance: provenanceObserved,
	}
	b, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(b), `,"provenance":"observed"}`) {
		t.Fatalf("delta check row JSON = %s, want provenance as the last key", b)
	}
}

// TestSuiteCaseRowsCarryDeclaredProvenance: every guard --suite case row is
// wrapped with the additive provenance class declared, last key included.
func TestSuiteCaseRowsCarryDeclaredProvenance(t *testing.T) {
	results := []guard.CaseResult{
		{ID: "allow-test", Stage: "pre-tool", Expect: "allow", Actual: "allow", Pass: true},
		{ID: "miss", Stage: "pre-tool", Expect: "deny", Actual: "allow",
			Pass: false, Message: "expected deny, actual allow"},
	}
	rows := suiteCaseRows(results)
	if len(rows) != 2 {
		t.Fatalf("suiteCaseRows returned %d rows, want 2", len(rows))
	}
	for _, row := range rows {
		if row.Provenance != provenanceDeclared {
			t.Fatalf("suite case row %s provenance = %q, want declared", row.ID, row.Provenance)
		}
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(b), `,"provenance":"declared"}`) {
			t.Fatalf("suite case row JSON = %s, want provenance as the last key", b)
		}
	}
}

// TestReceiptProofRowsCarryDeclaredProvenance: every receipt proof row is
// wrapped with the additive provenance class declared, last key included.
func TestReceiptProofRowsCarryDeclaredProvenance(t *testing.T) {
	proof := []receipt.Proof{
		{Command: "test", Status: "passed"},
		{Command: "go vet ./...", Status: "skipped", Note: "local only"},
	}
	rows := receiptProofRows(proof)
	if len(rows) != 2 {
		t.Fatalf("receiptProofRows returned %d rows, want 2", len(rows))
	}
	for _, row := range rows {
		if row.Provenance != provenanceDeclared {
			t.Fatalf("receipt proof row %s provenance = %q, want declared", row.Command, row.Provenance)
		}
	}
	b, err := json.Marshal(rows[1])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(b), `"note":"local only","provenance":"declared"}`) {
		t.Fatalf("receipt proof row JSON = %s, want note then provenance last", b)
	}
}

// TestGuardVerdictTypesProvenanceIsLastKey: the guard verdict objects carry
// provenance as their last key.
func TestGuardVerdictTypesProvenanceIsLastKey(t *testing.T) {
	pre, err := json.Marshal(preToolData{
		Stage: "pre-tool", Decision: "allow",
		Violations: []guard.Violation{}, Limits: []string{},
		Provenance: provenanceDeclared,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(pre), `,"provenance":"declared"}`) {
		t.Fatalf("preToolData JSON = %s, want provenance as the last key", pre)
	}
	adv, err := json.Marshal(guardData{
		Path: "jai_faust.yml", Violations: []guard.Violation{},
		Provenance: provenanceDeclared,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(adv), `,"provenance":"declared"}`) {
		t.Fatalf("guardData JSON = %s, want provenance as the last key", adv)
	}
}
