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
//   - fail-open exactly like U3 under the DEFAULT policy (fail_open): an
//     audit-write failure (unwritable dir, rotation error) warns on stderr
//     and NEVER changes the command's verdict or exit code. The configurable
//     audit.policy member (audit priority 3) can flip this per manifest:
//     fail_closed aborts the operation on a failed audit write and exits 4
//     (external_failure) — the six-code contract already assigns 4 to a
//     failed invoked operation, and the audit write is failed I/O on the
//     machine state dir (no new exit code, no new envelope code).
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

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// auditAbortExit is the exit code a fail_closed audit-write failure serves:
// 4 external_failure. The six-code contract (SPEC §4.4) already assigns 4 to
// a failed invoked operation, and the audit write is failed I/O on the
// machine state dir — no new exit code, no new envelope code (invariant 2).
// The runtime commands share the same constant (internal/runtime).
const auditAbortExit = runtime.AuditAbortExit

// auditPolicyOf resolves the audit policy of a manifest: the declared
// audit.policy, defaulting to fail_open when the section, the member or the
// manifest itself is absent. Every audit-writing caller resolves the policy
// through this one function, so the default is decided in exactly one place.
func auditPolicyOf(m *manifest.Manifest) string {
	if m == nil {
		return manifest.AuditPolicyFailOpen
	}
	return m.Audit.PolicyOrDefault()
}

// executionGrantState is the grant state an execution audit event records.
// gateStateUnknown covers the grants-mode refusal: the grants file could not
// be read, so no grant state was decided and the event omits grant_state.
type executionGrantState int

const (
	gateStateUnknown executionGrantState = iota
	gateStateNone                        // no entry for the fingerprint
	gateStateGranted                     // the entry exists and is active
	gateStateExpired                     // the entry exists but has expired
)

// appendExecutionAudit appends one execution event for a grant-gated
// execution invocation. Under fail_open (the DEFAULT) the audit log is
// observability, never a gate: a write failure warns on stderr and changes
// nothing — the verdict, its exit code and stdout are untouched, and no new
// exit code is introduced (invariant 2); the return is nil. Under
// fail_closed the write error is returned so the caller aborts the operation
// with exit 4 (external_failure): the audit log is then part of the
// operation's contract, and a failed write fails the operation. Fail-open
// exactly like the U3 pre-tool audit (guard.go).
func appendExecutionAudit(f flags, stderr io.Writer, command string, cap suite.Capability, code int, state executionGrantState, policy string) error {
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
		if policy == manifest.AuditPolicyFailClosed {
			fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): audit.policy is fail_closed — the operation aborts with exit 4 (external_failure)\n", err)
			return err
		}
		fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): the verdict stands — the audit log is observability, never a gate\n", err)
	}
	return nil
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
