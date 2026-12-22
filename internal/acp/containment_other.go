//go:build !unix

package acp

// Non-unix branch of the descendant containment (SPEC §10.16, SECURITY.md
// "ACP stdio connector risk model"): NO descendant containment runs on
// non-unix platforms. This is NOT a silent no-op claim: the outcome reports
// Supported=false and carries the documented limitation in Note, and the reap
// keeps exactly the previous behavior (process-group kill + bounded reap).
//
// Note: the package itself is unix-only today (Setpgid in acp.go and
// internal/atomicfs), so this branch is structural — it pins the contract the
// platform split must keep if the package ever becomes portable.

// containStdioDescendants is the non-unix phase 1: no snapshot, no BFS, no
// SIGTERM — the outcome reports the limitation instead.
func containStdioDescendants(childPid int) ContainmentOutcome {
	return ContainmentOutcome{
		Supported: false,
		Note:      "descendant containment is unix-only: this platform keeps the process-group kill and bounded reap only (documented limitation, SECURITY.md)",
	}
}

// finishContainment is the non-unix phase 2: the identity — nothing was
// contained, so nothing is verified or killed here.
func finishContainment(childPid int, outcome ContainmentOutcome) ContainmentOutcome {
	return outcome
}
