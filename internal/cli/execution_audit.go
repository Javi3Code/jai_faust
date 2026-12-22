package cli

// execution audit (U6, human decision 2026-12-22, "Extender el audit log"):
// the automatic run-receipt of a grant-gated execution command is one
// "execution" event in the EXISTING append-only audit stream (internal/audit,
// U3, SPEC §8.7) — not a new file and not a new faust-receipt.json. One
// event per invocation, appended AFTER the verdict is decided so the recorded
// verdict is the real one — including exit-5 refusals (capability id +
// fingerprint + verdict not_granted).
//
// The contract (SPEC §8.7, execution events):
//
//   - wired into the grant-gated execution commands only: `launch`,
//     `memory put|get|list`, `acp connect`;
//   - fields: kind ("execution"), ts (UTC RFC3339), command, capability id,
//     the sha256 fingerprint of the canonical capability document (the same
//     suite.Fingerprint the gate uses), verdict ("not_granted",
//     "grant_expired", or the exit code as a decimal string) and grant state
//     ("granted"/"expired"/"none") when the grant gate ran;
//   - NEVER store raw values, raw request bodies or memory contents —
//     fingerprint and ids only, the U3 privacy rule;
//   - fail-open exactly like U3: an audit-write failure (unwritable dir,
//     rotation error) warns on stderr and NEVER changes the command's
//     verdict or exit code;
//   - shared rotation and file layout: the same 1 MiB / 5-generation
//     idempotent rotation as U3, the same file, events distinguished by the
//     kind field;
//   - --dry-run performs no write of any kind: no audit event; the pre-tool
//     shorthand scope (no events for --stdin/--paths/pre-commit/pre-push) is
//     untouched;
//   - the audit stream is a side file, never stdout: the --json faces are
//     unchanged.

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/Javi3Code/jai_faust/internal/audit"
	"github.com/Javi3Code/jai_faust/internal/suite"
)

// executionGrantState is the grant state an execution audit event records.
// gateStateUnknown covers the grants-mode refusal: the grants file could not
// be read, so no grant state was decided and the event omits grant_state.
type executionGrantState int

const (
	gateStateUnknown executionGrantState = iota
	gateStateNone                          // no entry for the fingerprint
	gateStateGranted                       // the entry exists and is active
	gateStateExpired                       // the entry exists but has expired
)

// appendExecutionAudit appends one execution event for a grant-gated
// execution invocation. The audit log is observability, never a gate: a
// write failure warns on stderr and changes nothing — the verdict, its exit
// code and stdout are untouched, and no new exit code is introduced
// (invariant 2). Fail-open exactly like the U3 pre-tool audit (guard.go).
func appendExecutionAudit(f flags, stderr io.Writer, command string, cap suite.Capability, code int, state executionGrantState) {
	ev := audit.ExecutionEvent{
		Kind:        "execution",
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
		Command:     command,
		Capability:  cap.ID,
		Fingerprint: cap.Fingerprint,
		Verdict:     executionVerdict(code, state),
	}
	switch state {
	case gateStateGranted:
		ev.GrantState = "granted"
	case gateStateExpired:
		ev.GrantState = "expired"
	case gateStateNone:
		ev.GrantState = "none"
	}
	if err := audit.AppendExecution(auditStateDir(f), ev); err != nil {
		fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): the verdict stands — the audit log is observability, never a gate\n", err)
	}
}

// executionVerdict names the recorded verdict: "not_granted" or
// "grant_expired" on an exit-5 refusal, otherwise the exit code the command
// served as a decimal string.
func executionVerdict(code int, state executionGrantState) string {
	if code == 5 {
		if state == gateStateExpired {
			return "grant_expired"
		}
		return "not_granted"
	}
	return strconv.Itoa(code)
}