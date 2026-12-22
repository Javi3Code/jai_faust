package manifest

// The additive audit policy member (audit priority 3): the optional
// top-level audit section {policy} declares how the audit log participates
// in the operations that write it. The member follows the established
// additive recipe: optional and omitempty, so a manifest without the section
// decodes and encodes exactly as before; the strict decoder rejects an
// unknown member under audit (unknown_field) and an unknown policy value
// (invalid_enum, exit 2 at every manifest reader, fail-closed at decode).
//
// The two documented values:
//
//   - fail_open (the DEFAULT, byte-identical to absent): the audit log is
//     observability, never a gate — an audit-write failure warns on stderr
//     and never changes a verdict or its exit code (the current behavior,
//     SPEC §8.7).
//   - fail_closed: an audit-write failure aborts the operation and exits 4
//     (external_failure) — the six-code contract already assigns 4 to a
//     failed invoked operation, and the audit write is failed I/O on the
//     machine state dir. No new exit code, no new envelope code.

import (
	"fmt"
	"strings"
)

const (
	// AuditPolicyFailOpen is the default audit policy: an audit-write failure
	// warns on stderr and never changes the verdict or its exit code. It is
	// byte-identical to an absent audit section.
	AuditPolicyFailOpen = "fail_open"

	// AuditPolicyFailClosed aborts the operation on an audit-write failure
	// and exits 4 (external_failure): the audit log is then part of the
	// operation's contract, and a failed write fails the operation.
	AuditPolicyFailClosed = "fail_closed"
)

// AuditPolicyOrder is the documented audit-policy set. The list lives in
// code and the served schema derives its enum from it, so the schema cannot
// drift from the decoder; a manifest can use a value, never invent one (an
// outside value is invalid_enum, exit 2 at decode).
var AuditPolicyOrder = []string{AuditPolicyFailOpen, AuditPolicyFailClosed}

// Audit is the optional top-level audit section: {policy} declares the audit
// policy of the operations that write the audit log. Every member is
// optional; the absence of the section, or of the member, means fail_open —
// the current behavior, byte-identical everywhere.
type Audit struct {
	Policy string `yaml:"policy,omitempty"`
}

// PolicyOrDefault returns the declared audit policy, defaulting to
// AuditPolicyFailOpen when the section, the member or the receiver is
// absent. It is the one accessor every audit-writing caller uses, so the
// default is decided in exactly one place.
func (a *Audit) PolicyOrDefault() string {
	if a == nil || a.Policy == "" {
		return AuditPolicyFailOpen
	}
	return a.Policy
}

// validateAudit fails closed at decode time like the rest of the document:
// a policy outside AuditPolicyOrder is invalid_enum, reported as an Issue so
// every manifest reader (validate, show, guard, …) exits 2 on it. An absent
// section or member is the default and reports nothing.
func validateAudit(a *Audit) []Issue {
	if a == nil || a.Policy == "" {
		return nil
	}
	for _, p := range AuditPolicyOrder {
		if a.Policy == p {
			return nil
		}
	}
	return []Issue{{
		Code: "invalid_enum",
		Message: fmt.Sprintf("audit policy %q is not one of the documented values: %s",
			a.Policy, strings.Join(AuditPolicyOrder, ", ")),
		Field: "audit.policy",
	}}
}
