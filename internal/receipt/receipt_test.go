package receipt

// Unit tests of the receipt contract: strict parse (unknown fields are
// errors), required fields, the proof status enum, and the manifest
// cross-check. Behavior-level tests through `jai_faust receipt verify` live in
// internal/cli/receipt_test.go.

import (
	"strings"
	"testing"
)

const validReceipt = `{
  "schema": "faust/receipt/v1",
  "task": "implement the thing",
  "changed": ["internal/x.go"],
  "proof": [{"command": "test", "status": "passed"}],
  "assumptions": ["none"],
  "open_loops": [],
  "handoff": ["next: review"]
}`

func TestParseValid(t *testing.T) {
	r, issues := Parse([]byte(validReceipt))
	if len(issues) != 0 {
		t.Fatalf("valid receipt reported issues: %+v", issues)
	}
	if r == nil {
		t.Fatal("Parse returned no receipt")
	}
	if r.Schema != SchemaVersion || r.Task != "implement the thing" {
		t.Fatalf("receipt fields wrong: %+v", r)
	}
	if len(r.Proof) != 1 || r.Proof[0].Command != "test" || r.Proof[0].Status != "passed" {
		t.Fatalf("proof wrong: %+v", r.Proof)
	}
	if len(r.Changed) != 1 || r.Changed[0] != "internal/x.go" {
		t.Fatalf("changed wrong: %+v", r.Changed)
	}
	if len(r.Handoff) != 1 || r.Handoff[0] != "next: review" {
		t.Fatalf("handoff wrong: %+v", r.Handoff)
	}
}

func TestParseUnknownFieldRejected(t *testing.T) {
	_, issues := Parse([]byte(`{"schema":"faust/receipt/v1","task":"x","taks":"typo","proof":[{"command":"test","status":"passed"}]}`))
	if len(issues) == 0 {
		t.Fatal("unknown field accepted; strict decode must reject it")
	}
	found := false
	for _, is := range issues {
		if is.Code != IssueReceiptInvalid || !strings.Contains(is.Message, "taks") {
			t.Fatalf("issue wrong for unknown field: %+v", is)
		}
		found = true
	}
	if !found {
		t.Fatalf("no receipt_invalid issue naming the unknown field: %+v", issues)
	}
}

func TestParseMissingRequiredRejected(t *testing.T) {
	cases := []struct {
		name  string
		doc   string
		field string
	}{
		{"no schema", `{"task":"x","proof":[{"command":"test","status":"passed"}]}`, "schema"},
		{"no task", `{"schema":"faust/receipt/v1","proof":[{"command":"test","status":"passed"}]}`, "task"},
		{"no proof", `{"schema":"faust/receipt/v1","task":"x"}`, "proof"},
		{"empty proof", `{"schema":"faust/receipt/v1","task":"x","proof":[]}`, "proof"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.doc))
			if len(issues) == 0 {
				t.Fatalf("missing required field %q accepted", tc.field)
			}
			found := false
			for _, is := range issues {
				if is.Code == IssueReceiptInvalid && is.Field == tc.field {
					found = true
				}
			}
			if !found {
				t.Fatalf("no issue for field %q: %+v", tc.field, issues)
			}
		})
	}
}

func TestParseBadSchemaVersionRejected(t *testing.T) {
	_, issues := Parse([]byte(`{"schema":"faust/receipt/v0","task":"x","proof":[{"command":"test","status":"passed"}]}`))
	if len(issues) == 0 {
		t.Fatal("unknown schema version accepted")
	}
}

func TestParseBadStatusRejected(t *testing.T) {
	_, issues := Parse([]byte(`{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"test","status":"ok"}]}`))
	if len(issues) == 0 {
		t.Fatal("status outside passed|failed|skipped accepted")
	}
}

func TestParseEmptyProofCommandRejected(t *testing.T) {
	_, issues := Parse([]byte(`{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"","status":"passed"}]}`))
	if len(issues) == 0 {
		t.Fatal("empty proof command accepted")
	}
}

func TestParseNotJSONRejected(t *testing.T) {
	_, issues := Parse([]byte(`not json at all`))
	if len(issues) == 0 {
		t.Fatal("non-JSON document accepted")
	}
}

func TestParseTrailingContentRejected(t *testing.T) {
	_, issues := Parse([]byte(validReceipt + `{"extra":true}`))
	if len(issues) == 0 {
		t.Fatal("trailing content after the receipt document accepted")
	}
}

func TestCrossCheck(t *testing.T) {
	declared := []string{"build", "test"}
	r, issues := Parse([]byte(validReceipt))
	if len(issues) != 0 {
		t.Fatalf("fixture receipt invalid: %+v", issues)
	}
	// passed declared command: no issue.
	if got := CrossCheck(r, declared); len(got) != 0 {
		t.Fatalf("passed proof cross-checked as failure: %+v", got)
	}
	// failed declared command: proof_not_passed naming the command.
	r.Proof = []Proof{{Command: "test", Status: "failed"}}
	got := CrossCheck(r, declared)
	if len(got) != 1 || got[0].Code != IssueProofNotPassed || got[0].Field != "test" {
		t.Fatalf("failed proof not reported: %+v", got)
	}
	// skipped declared command: also a failure to verify.
	r.Proof = []Proof{{Command: "test", Status: "skipped"}}
	got = CrossCheck(r, declared)
	if len(got) != 1 || got[0].Code != IssueProofNotPassed {
		t.Fatalf("skipped proof not reported: %+v", got)
	}
	// undeclared command: recorded fact, never cross-checked.
	r.Proof = []Proof{{Command: "go vet ./...", Status: "failed"}}
	if got := CrossCheck(r, declared); len(got) != 0 {
		t.Fatalf("undeclared proof command cross-checked: %+v", got)
	}
}

func TestCrossChecked(t *testing.T) {
	r, _ := Parse([]byte(`{"schema":"faust/receipt/v1","task":"x","proof":[
		{"command":"test","status":"passed"},
		{"command":"go vet ./...","status":"passed"},
		{"command":"build","status":"passed"}]}`))
	got := CrossChecked(r, []string{"build", "test"})
	if len(got) != 2 || got[0] != "build" || got[1] != "test" {
		t.Fatalf("CrossChecked = %v, want [build test] sorted", got)
	}
}
