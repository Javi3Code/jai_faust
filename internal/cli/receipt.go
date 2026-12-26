package cli

// receipt implements `jai_faust receipt verify` (T2 of the agent-toolbox
// batch, SPEC §4.3): the read-only validation of a committed work-unit
// receipt. It reads the receipt JSON (default: faust-receipt.json at the
// repository root, overridable by argument), validates it strictly against
// the receipt contract (unknown fields are errors), and cross-checks what
// the manifest can: every proof entry whose command jai_faust.yml declares
// (a key of commands) must record status passed.
//
// It NEVER executes anything (invariant 9: reads never execute): the
// recorded results are validated, not re-run. It writes nothing, so two
// invocations are byte-identical (idempotency).
//
// Exit codes from the existing six: 0 verified, 1 usage, 2 invalid receipt
// or config, 3 not found (receipt or jai_faust.yml missing).

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/receipt"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// receiptProofRow is one proof entry of the receipt contract plus the additive
// S2 provenance key (SPEC §4.6), appended last so every pre-existing key keeps
// its position, name, type and meaning (additive-only JSON).
type receiptProofRow struct {
	Command    string `json:"command"`
	Status     string `json:"status"`
	Note       string `json:"note,omitempty"`
	Provenance string `json:"provenance"`
}

// receiptProofRows renders the recorded proof entries as the served rows: a
// receipt proof entry is a recorded result, so every row is `declared` (S2) —
// never `observed` (receipt verify executes nothing) and never `inferred`.
func receiptProofRows(proof []receipt.Proof) []receiptProofRow {
	rows := make([]receiptProofRow, 0, len(proof))
	for _, p := range proof {
		rows = append(rows, receiptProofRow{
			Command: p.Command, Status: p.Status, Note: p.Note,
			Provenance: provenanceDeclared,
		})
	}
	return rows
}

// receiptVerifyData is the data payload of the success envelope: the
// receipt as read, plus the manifest it was cross-checked against.
type receiptVerifyData struct {
	Path         string            `json:"path"`
	Manifest     string            `json:"manifest"`
	Schema       string            `json:"schema"`
	Task         string            `json:"task"`
	Changed      []string          `json:"changed"`
	Proof        []receiptProofRow `json:"proof"`
	Assumptions  []string          `json:"assumptions"`
	OpenLoops    []string          `json:"open_loops"`
	Handoff      []string          `json:"handoff"`
	CrossChecked []string          `json:"cross_checked"`
}

// runReceipt dispatches the receipt command family. Today the only
// subcommand is verify.
func runReceipt(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "receipt requires a subcommand: verify", "receipt", stdout, stderr)
	}
	if positional[1] != "verify" {
		return usageError(prog, f, fmt.Sprintf("unknown receipt subcommand %q: must be verify", positional[1]), "receipt", stdout, stderr)
	}
	if len(positional) > 3 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "receipt", stdout, stderr)
	}
	return runReceiptVerify(f, prog, positional, stdout, stderr)
}

// runReceiptVerify implements `jai_faust receipt verify [path]`.
func runReceiptVerify(f flags, prog string, positional []string, stdout, stderr io.Writer) int {
	const cmdName = "receipt verify"
	// Resolve the receipt path and the manifest it is judged against. A
	// directory argument names the repository: the receipt is its
	// faust-receipt.json and the manifest its jai_faust.yml. A file argument
	// names the receipt; the manifest comes from --manifest or ./jai_faust.yml.
	receiptPath := receipt.DefaultFileName
	manifestPath := resolveManifestPath(f, nil)
	if len(positional) == 3 {
		p := positional[2]
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			receiptPath = filepath.Join(p, receipt.DefaultFileName)
			manifestPath = filepath.Join(p, "jai_faust.yml")
		} else {
			receiptPath = p
		}
	}

	// Read the receipt (never execute anything recorded in it).
	data, err := os.ReadFile(receiptPath)
	if err != nil {
		return receiptNotFound(f, cmdName, receiptPath, stdout)
	}
	r, issues := receipt.Parse(data)
	if len(issues) > 0 {
		return receiptInvalid(f, cmdName, receiptPath, issues, stdout)
	}

	// Load and validate the manifest: the cross-check needs it.
	res := validate.Run(validate.Options{ManifestPath: manifestPath, ConfigPath: f.Config})
	if code := manifestFailure(cmdName, f, res, stdout); code != 0 {
		return code
	}
	declared := make([]string, 0, len(res.Manifest.Commands))
	for k := range res.Manifest.Commands {
		declared = append(declared, k)
	}

	// Cross-check: every declared command the receipt proves must have
	// passed.
	if issues := receipt.CrossCheck(r, declared); len(issues) > 0 {
		return receiptInvalid(f, cmdName, receiptPath, issues, stdout)
	}

	crossChecked := receipt.CrossChecked(r, declared)
	writeReceiptVerified(f, cmdName, receiptVerifyData{
		Path:         receiptPath,
		Manifest:     res.ManifestPath,
		Schema:       r.Schema,
		Task:         r.Task,
		Changed:      nonNil(r.Changed),
		Proof:        receiptProofRows(r.Proof),
		Assumptions:  nonNil(r.Assumptions),
		OpenLoops:    nonNil(r.OpenLoops),
		Handoff:      nonNil(r.Handoff),
		CrossChecked: nonNil(crossChecked),
	}, stdout)
	return 0
}

// receiptNotFound serves the exit-3 envelope (or one text line) for a
// missing receipt.
func receiptNotFound(f flags, cmdName, receiptPath string, stdout io.Writer) int {
	msg := fmt.Sprintf("receipt not found at %s", receiptPath)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "not_found",
				Message:   msg,
				Path:      receiptPath,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 3},
			Next: []NextEntry{{
				By:          "agent",
				Command:     nil,
				Description: "commit a work-unit receipt (" + receipt.DefaultFileName + ") at the repository root, or pass its path",
			}},
		})
		return 3
	}
	fmt.Fprintf(stdout, "%s\n", msg)
	return 3
}

// receiptInvalid serves the exit-2 envelope (or tight text lines) for a
// receipt that fails the contract or the proof cross-check. The structured
// reason is the violations array: each row carries the stable code
// (receipt_invalid | proof_not_passed), the message and the field.
func receiptInvalid(f flags, cmdName, receiptPath string, issues []manifest.Issue, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:       "config_invalid",
				Message:    fmt.Sprintf("%d issue(s) in %s", len(issues), filepath.Base(receiptPath)),
				Path:       receiptPath,
				Retryable:  false,
				Violations: issues,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "agent",
				Command:     nil,
				Description: "fix the receipt (strict contract: no unknown fields, required schema/task/proof, proof status passed|failed|skipped) and re-run jai_faust receipt verify",
			}},
		})
		return 2
	}
	fmt.Fprintf(stdout, "receipt: INVALID (%s)\n", receiptPath)
	for _, is := range issues {
		if is.Field != "" {
			fmt.Fprintf(stdout, "%s: %s (field: %s)\n", is.Code, is.Message, is.Field)
		} else {
			fmt.Fprintf(stdout, "%s: %s\n", is.Code, is.Message)
		}
	}
	return 2
}

// writeReceiptVerified writes the success envelope (exit 0) or the tight
// text rendering.
func writeReceiptVerified(f flags, cmdName string, data receiptVerifyData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  cmdName,
			OK:       true,
			Data:     data,
			Warnings: []string{},
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return
	}
	fmt.Fprintf(stdout, "receipt: OK (%s)\n", data.Path)
	fmt.Fprintf(stdout, "task: %s\n", data.Task)
	fmt.Fprintf(stdout, "proof: %d recorded, %d cross-checked against jai_faust.yml (all passed)\n",
		len(data.Proof), len(data.CrossChecked))
}
