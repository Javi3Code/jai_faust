package manifest

// SPEC §14 capability lifecycle states (faust-review-consolidation T2/S3).
//
// A capability is not a single boolean: §14 formalizes the six distinct states
// it passes through — declared, resolved, authorized, exposed, applied,
// verified. The JSON faces that serve capabilities (plan, session, show) tag
// each capability with the current §14 state alongside the grant status the
// grant store computes (granted|not_granted|expired), so a consumer can tell a
// merely declared capability from one a grant has authorized. The vocabulary
// lives here — the core data layer every capability-serving face builds on —
// so the faces can never drift from one another or from §14.
//
// The mapping from grant status to §14 state is a policy decision stated once
// here: a granted capability has reached authorized; a not_granted or expired
// one is resolved (declared and composed into the effective config, but no
// grant currently permits it — an expired grant no longer authorizes). The
// exposed/applied/verified states are consumption states the faces never tag
// (§14.1: faust provides applied only for the guard and the audit append;
// every other applied claim belongs to a consumer), and exposed is a property
// of the face itself — every capability a face serves is exposed, so tagging
// it would be constant and carry no information.
const (
	// LifecycleDeclared is §14's declared: the capability is present in a
	// manifest.
	LifecycleDeclared = "declared"
	// LifecycleResolved is §14's resolved: composition+inheritance resolved it
	// to an effective config.
	LifecycleResolved = "resolved"
	// LifecycleAuthorized is §14's authorized: a grant permits it.
	LifecycleAuthorized = "authorized"
	// LifecycleExposed is §14's exposed: surfaced on a public interface.
	LifecycleExposed = "exposed"
	// LifecycleApplied is §14's applied: actually enforced or executed by a
	// consumer (the external review's "Enforced" maps here).
	LifecycleApplied = "applied"
	// LifecycleVerified is §14's verified: observed evidence (audit, receipt).
	LifecycleVerified = "verified"
)

// LifecycleStateForGrant maps a grant status — the grant store's vocabulary
// (granted|not_granted|expired, the one the plan/session/show faces serve) —
// to the current §14 lifecycle state a capability on a public face has reached:
//
//   - granted        → authorized (a grant permits it);
//   - not_granted    → resolved (declared and composed, no grant yet);
//   - expired        → resolved (the grant lapsed; it no longer authorizes).
//
// Any other status (an empty or unknown value) maps to resolved, the
// fail-closed default: a capability whose grant state the store does not
// vouch for is never presented as authorized.
func LifecycleStateForGrant(grantStatus string) string {
	if grantStatus == "granted" {
		return LifecycleAuthorized
	}
	return LifecycleResolved
}
