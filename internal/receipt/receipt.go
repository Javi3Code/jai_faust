// Package receipt owns the work-unit receipt document (T2 of the
// agent-toolbox batch): the JSON document an agent fills at the end of a
// work unit and commits, and the strict validation `jai_faust receipt verify`
// serves. The package parses and validates only — it never executes
// anything recorded in a receipt (invariant 9: reads never execute) and
// writes nothing.
package receipt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// SchemaVersion is the receipt contract version this build serves. A
// receipt whose `schema` field names any other version is invalid.
const SchemaVersion = "faust/receipt/v1"

// DefaultFileName is the conventional committed location of the receipt:
// `faust-receipt.json` at the repository root.
const DefaultFileName = "faust-receipt.json"

// Stable violation codes reported by Parse/Validate/CrossCheck (registered
// in the schema violation registry).
const (
	IssueReceiptInvalid = "receipt_invalid"
	IssueProofNotPassed = "proof_not_passed"
)

// Proof is one recorded verification result. Status is one of passed,
// failed, skipped; Note is optional free text.
type Proof struct {
	Command string `json:"command"`
	Status  string `json:"status"`
	Note    string `json:"note,omitempty"`
}

// Receipt is the work-unit receipt document. Required: schema, task,
// proof. Optional: changed, assumptions, open_loops, handoff.
type Receipt struct {
	Schema      string   `json:"schema"`
	Task        string   `json:"task"`
	Changed     []string `json:"changed"`
	Proof       []Proof  `json:"proof"`
	Assumptions []string `json:"assumptions"`
	OpenLoops   []string `json:"open_loops"`
	Handoff     []string `json:"handoff"`
}

// Parse strictly decodes a receipt document: unknown fields are errors and
// trailing content after the document is rejected. It returns the parsed
// receipt (possibly nil) and the stable issues found; an empty issue list
// means the document parses and validates.
func Parse(data []byte) (*Receipt, []manifest.Issue) {
	var issues []manifest.Issue
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Receipt
	if err := dec.Decode(&r); err != nil {
		return nil, append(issues, manifest.Issue{
			Code:    IssueReceiptInvalid,
			Message: fmt.Sprintf("receipt is not a valid JSON document: %v", err),
		})
	}
	if dec.More() {
		issues = append(issues, manifest.Issue{
			Code:    IssueReceiptInvalid,
			Message: "trailing content after the receipt document: one JSON document, nothing else",
		})
	}
	issues = append(issues, Validate(&r)...)
	if len(issues) > 0 {
		return &r, issues
	}
	return &r, nil
}

// Validate reports the contract issues of an already-parsed receipt.
func Validate(r *Receipt) []manifest.Issue {
	var issues []manifest.Issue
	add := func(msg, field string) {
		issues = append(issues, manifest.Issue{
			Code:    IssueReceiptInvalid,
			Message: msg,
			Field:   field,
		})
	}
	if r.Schema == "" {
		add("missing required field \"schema\"", "schema")
	} else if r.Schema != SchemaVersion {
		add(fmt.Sprintf("schema %q is not supported; this build serves %q", r.Schema, SchemaVersion), "schema")
	}
	if strings.TrimSpace(r.Task) == "" {
		add("missing required field \"task\" (non-empty string)", "task")
	}
	if len(r.Proof) == 0 {
		add("missing required field \"proof\" (at least one entry)", "proof")
	}
	for i, p := range r.Proof {
		if strings.TrimSpace(p.Command) == "" {
			add(fmt.Sprintf("proof[%d]: command is empty", i), fmt.Sprintf("proof[%d].command", i))
		}
		switch p.Status {
		case "passed", "failed", "skipped":
		default:
			add(fmt.Sprintf("proof[%d]: status %q is not one of passed, failed, skipped", i, p.Status),
				fmt.Sprintf("proof[%d].status", i))
		}
	}
	return issues
}

// CrossCheck reports proof_not_passed for every proof entry whose command
// is declared in jai_faust.yml (a key of commands) but does not record status
// passed. Proof entries for commands the manifest does not declare are
// recorded facts and are never cross-checked.
func CrossCheck(r *Receipt, declared []string) []manifest.Issue {
	set := declaredSet(declared)
	var issues []manifest.Issue
	for _, p := range r.Proof {
		if !set[p.Command] {
			continue
		}
		if p.Status != "passed" {
			issues = append(issues, manifest.Issue{
				Code: IssueProofNotPassed,
				Message: fmt.Sprintf("proof for declared command %q records status %q; "+
					"a receipt verifies only when every declared command it proves passed", p.Command, p.Status),
				Field: p.Command,
			})
		}
	}
	return issues
}

// CrossChecked returns the sorted declared commands the receipt proves
// (each once, even if proven by several entries).
func CrossChecked(r *Receipt, declared []string) []string {
	set := declaredSet(declared)
	seen := map[string]bool{}
	var out []string
	for _, p := range r.Proof {
		if set[p.Command] && !seen[p.Command] {
			seen[p.Command] = true
			out = append(out, p.Command)
		}
	}
	sort.Strings(out)
	return out
}

func declaredSet(declared []string) map[string]bool {
	set := make(map[string]bool, len(declared))
	for _, k := range declared {
		set[k] = true
	}
	return set
}
