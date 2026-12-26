package cli

// audit show (faust-audit-followups S2): the read surface of the append-only
// audit log (internal/audit, U3/U6, SPEC §8.7) — the supported way to
// inspect the machine audit log and verify its additive hash chain, closing
// the external audit §6 gap ("no existe un comando específico audit show").
//
// The contract (SPEC §8.7, §10.17):
//
//   - observational read (invariant 9: reads never execute): reads the log
//     from the machine state dir through auditStateDir — the SAME path
//     resolution audit.Appender writes through — and includes the rotated
//     generations in chain order when they are readable, because the hash
//     chain continues across generations by design. It writes nothing,
//     spawns nothing, makes no network call, and never creates the state
//     dir: a missing log is the normal fresh case, not a failure.
//   - payload: the events (the existing audit.Event / audit.ExecutionEvent
//     structs, decoded per line — the two kinds share the file and are
//     distinguished by the kind field) plus the chain verification result
//     (audit.VerifyChainResult, the structured sibling of audit.VerifyChain —
//     the same walk): valid, verified count, broken_at (the 1-based event
//     number of the first broken link, null when the chain holds).
//   - --json: exactly one faust/v1 document on stdout (invariant 1). Text
//     mode: one line per event (timestamp, kind, verdict, capability or
//     fingerprint summary — never raw command text, the log stores hashes by
//     design) plus a chain summary line.
//   - exit codes (no new codes, SPEC §4.4): 0 when the log was read — chain
//     valid OR broken, the broken state is reported in the data, it is not a
//     verdict; 1 usage/flag errors (the standard usage class: error.code
//     "usage", the same refusal every other command serves); 4 read/IO
//     failure (an unreadable state dir): the six-code contract already
//     assigns 4 to a failed invoked operation, and the log read is failed I/O
//     on the machine state dir.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
)

// auditShowData is the data payload of `audit show`: the events plus the
// chain verification result. Events is never null: an empty log serves an
// empty array (the envelope convention).
type auditShowData struct {
	Events []any             `json:"events"`
	Chain  audit.ChainResult `json:"chain"`
}

// runAudit dispatches the audit command group. The group owns one subcommand
// today (show); the dispatch shape follows the suite/hooks/memory groups.
// Usage errors are the standard usage class (exit 1, error.code "usage"),
// served through usageError like every other command.
func runAudit(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "audit requires the show subcommand: jai_faust audit show", "audit", stdout, stderr)
	}
	if positional[1] != "show" {
		return usageError(prog, f, fmt.Sprintf("unknown audit subcommand %q: must be show", positional[1]), "audit", stdout, stderr)
	}
	if len(positional) > 2 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "audit show", stdout, stderr)
	}
	return runAuditShow(f, stdout, stderr)
}

// runAuditShow reads the audit log and serves the events plus the chain
// verification result. Exit 0 whenever the log was read — a broken chain is
// reported in the data, it is not a verdict; exit 4 only when the read
// itself fails.
func runAuditShow(f flags, stdout, stderr io.Writer) int {
	lines, err := readAuditLog(auditStateDir(f))
	if err != nil {
		return auditReadFailure(f, err, stdout, stderr)
	}
	// The structured result carries every fact the payload serves; the error
	// is VerifyChain's surface over the same walk and stays with it.
	res, _ := audit.VerifyChainResult(lines)
	events := decodeAuditEvents(lines)

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "audit show",
			OK:       true,
			Data:     auditShowData{Events: events, Chain: res},
			Warnings: []string{},
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	renderAuditShowText(events, res, stdout)
	return 0
}

// readAuditLog reads the audit log from the machine state dir in chain
// order: the rotated generations oldest first (audit-<Keep> … audit-1), then
// the live file — the order the chain was written in, because the chain
// continues across generations (the prev of the first event of a new
// generation links to the last event of the previous one). A missing
// generation, or a missing live file, is the normal case (a fresh log, or
// generations rotated away): skipped. Any other read failure is returned —
// the caller serves exit 4. Pure read (invariant 9): the log is never
// written and no directory is created.
func readAuditLog(dir string) ([]string, error) {
	names := make([]string, 0, audit.Keep+1)
	for i := audit.Keep; i >= 1; i-- {
		names = append(names, fmt.Sprintf("audit-%d.jsonl", i))
	}
	names = append(names, audit.FileName)
	var lines []string
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			if os.IsNotExist(err) {
				continue // a missing generation is the normal case
			}
			return nil, err
		}
		text := strings.TrimSuffix(string(data), "\n")
		if text == "" {
			continue
		}
		for _, line := range strings.Split(text, "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines, nil
}

// auditEventUnion is the single-decode union of the two audit event kinds
// (faust-scalability-pass T4): every field of audit.Event and
// audit.ExecutionEvent in one struct, so each log line is decoded ONCE and
// the kind field dispatches the conversion into the concrete struct. The
// shared fields (ts, prev_sha256) carry the same JSON name and Go type in
// both kinds, so a line that decodes into the union decodes into the
// concrete struct its kind names. The union is decode-only: it is never
// serialized — the payload carries the concrete structs, as before.
type auditEventUnion struct {
	// pre-tool event fields (audit.Event)
	Stage     string   `json:"stage"`
	Decision  string   `json:"decision"`
	CmdSHA256 string   `json:"cmd_sha256"`
	Rules     []string `json:"rules"`
	Reasons   []string `json:"reasons"`
	ErrorCode string   `json:"error_code"`
	ExitCode  int      `json:"exit_code"`
	// execution event fields (audit.ExecutionEvent)
	Kind        string `json:"kind"`
	Command     string `json:"command"`
	Capability  string `json:"capability"`
	Fingerprint string `json:"fingerprint"`
	Verdict     string `json:"verdict"`
	GrantState  string `json:"grant_state"`
	// fields shared by both kinds
	Timestamp  string `json:"ts"`
	PrevSHA256 string `json:"prev_sha256"`
}

// event converts the union into the concrete event struct its kind was
// written as: execution events carry the kind field, every other line is a
// pre-tool event — the same dispatch the probe decode served.
func (u auditEventUnion) event() any {
	if u.Kind == "execution" {
		return audit.ExecutionEvent{
			Kind:        u.Kind,
			Timestamp:   u.Timestamp,
			Command:     u.Command,
			Capability:  u.Capability,
			Fingerprint: u.Fingerprint,
			Verdict:     u.Verdict,
			GrantState:  u.GrantState,
			PrevSHA256:  u.PrevSHA256,
		}
	}
	return audit.Event{
		Timestamp:  u.Timestamp,
		Stage:      u.Stage,
		Decision:   u.Decision,
		CmdSHA256:  u.CmdSHA256,
		Rules:      u.Rules,
		Reasons:    u.Reasons,
		ErrorCode:  u.ErrorCode,
		ExitCode:   u.ExitCode,
		PrevSHA256: u.PrevSHA256,
	}
}

// decodeAuditEvents decodes each line ONCE into the union of the two event
// kinds and dispatches on the kind field (faust-scalability-pass T4): the
// pre-refactor code decoded every line 2-3 times (a probe decode for the
// kind field, then a full struct decode). A line the union decode rejects
// falls back to the per-kind decode, which preserves the malformed-line
// behavior exactly: a line can fail the union yet still decode into one
// kind when it carries a wrongly-typed field of the OTHER kind (that kind's
// struct ignores the foreign field). A line that cannot be decoded into
// either struct rides as the raw line string, so the payload never loses
// data — the chain result already reports it as broken.
func decodeAuditEvents(lines []string) []any {
	events := make([]any, 0, len(lines))
	for _, line := range lines {
		var u auditEventUnion
		if err := json.Unmarshal([]byte(line), &u); err == nil {
			events = append(events, u.event())
			continue
		}
		events = append(events, decodeAuditEventPerKind(line))
	}
	return events
}

// decodeAuditEventPerKind is the pre-refactor per-line decode, kept as the
// fallback for lines the union decode rejects: probe the kind field, then
// decode into the named struct. A line that cannot be decoded into either
// struct rides as the raw line string.
func decodeAuditEventPerKind(line string) any {
	var probe struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(line), &probe); err != nil {
		return line
	}
	if probe.Kind == "execution" {
		var ev audit.ExecutionEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return line
		}
		return ev
	}
	var ev audit.Event
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		return line
	}
	return ev
}

// renderAuditShowText serves the text face: one line per event — timestamp,
// kind, verdict, capability or fingerprint summary, never raw command text
// (the log stores hashes by design) — plus the chain summary line.
func renderAuditShowText(events []any, res audit.ChainResult, stdout io.Writer) {
	for _, ev := range events {
		switch e := ev.(type) {
		case audit.Event:
			fmt.Fprintf(stdout, "%s pre-tool %s cmd=%s\n", e.Timestamp, e.Decision, fingerprintSummary(e.CmdSHA256))
		case audit.ExecutionEvent:
			fmt.Fprintf(stdout, "%s execution %s %s verdict=%s\n", e.Timestamp, e.Command, e.Capability, e.Verdict)
		default:
			// An undecodable line: the raw line is the only honest summary.
			fmt.Fprintf(stdout, "%v\n", ev)
		}
	}
	if res.Valid {
		fmt.Fprintf(stdout, "chain: valid (%d events)\n", res.Verified)
		return
	}
	brokenAt := 0
	if res.BrokenAt != nil {
		brokenAt = *res.BrokenAt
	}
	fmt.Fprintf(stdout, "chain: BROKEN at event %d (%d events verified)\n", brokenAt, res.Verified)
}

// fingerprintSummary is the text-mode fingerprint summary: the leading 16
// hex characters of the sha256 — enough to tell events apart at a glance,
// the full fingerprint rides in the --json face.
func fingerprintSummary(fp string) string {
	if len(fp) > 16 {
		return fp[:16]
	}
	return fp
}

// auditReadFailure serves a read/IO failure of the audit log: exit 4
// (external_failure) — the six-code contract already assigns 4 to a failed
// invoked operation, and the log read is failed I/O on the machine state dir
// (no new exit code, no new envelope code).
func auditReadFailure(f flags, err error, stdout, stderr io.Writer) int {
	msg := fmt.Sprintf("audit log read failed: %v", err)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "audit show",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "external_failure", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 4},
			Next:     []NextEntry{},
		})
	} else {
		fmt.Fprintf(stderr, "jai_faust: %s\n", msg)
	}
	return 4
}
