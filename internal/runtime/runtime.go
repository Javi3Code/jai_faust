// Package runtime is the optional provisioning runtime of jai_faust
// (faust-external-review-consolidation T4/S5): launch, jobs and services
// (up/down/status) as one isolated implementation that consumes the standard
// — internal/manifest, internal/grant, internal/schema and their companions —
// and never imports the CLI. The CLI layer (internal/cli) keeps thin commands
// that delegate here through the Host seam below.
//
// The runtime owns the process lifecycle: the grant-gated spawn via sh -c
// (invariant 11), pidfile + command fingerprint tracking, the provisioning
// document handed to the child via FAUST_PROVISIONING, readiness probes, stop
// with signal escalation and status inspection. The lifecycle primitives live
// in the subpackage runtime/service; this package owns the command
// orchestration and the faust/v1 refusal/success rendering the runtime
// commands emit (the envelope contract itself lives in envelope.go, shared
// with the CLI through type aliases).
package runtime

import (
	"io"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// Flags is the subset of the CLI command flags the runtime reads. The CLI
// builds one per invocation from its own flags; the runtime never sees the
// CLI flag struct.
type Flags struct {
	JSON    bool
	DryRun  bool
	Task    string // --task <s>: the launch-time prompt selection input
	HasTask bool
	Config  string // --config: the machine config path (${VAR} whitelist)
	State   string // --state: the state dir override

	// runtime-only flags (up/down/status; rejected by every other command)
	RtAll         bool
	RtTimeout     int
	RtFollow      bool
	RtSignal      string
	RtWatch       string
	RtServiceName string
}

// Loaded is the manifest a runtime command resolved before running: the
// absolute manifest path, the repo root that contains it and the decoded
// manifest. The CLI produces it through its own manifest-loading pipeline
// (loadMutation), so the runtime never re-implements manifest discovery.
type Loaded struct {
	ManifestPath string
	RepoRoot     string
	Manifest     *manifest.Manifest
}

// Host is the CLI surface the runtime delegates to. internal/cli implements
// it with a thin adapter; the runtime never imports the CLI, so the runtime
// stays an optional package that consumes the standard. Every method renders
// or resolves through the CLI's existing contract — the same envelopes, the
// same exit codes, the same audit stream — so the runtime commands behave
// byte-identically to the code they replaced.
type Host interface {
	// Flags exposes the parsed command flags the runtime reads.
	Flags() Flags
	// Stdout is the command's stdout writer (the envelope or text face).
	Stdout() io.Writer

	// LoadManifest resolves and validates the manifest for a runtime
	// command, rendering any refusal through the CLI's error contract. The
	// returned exit code is non-zero when the command must stop.
	LoadManifest(cmdName string) (*Loaded, int)
	// Usage is the exit-1 usage refusal.
	Usage(msg, cmdName string) int
	// MutationError maps a runtime failure onto the documented exit codes
	// (a *NotFoundError is exit 3; the other taxonomy branches stay with the
	// CLI, which owns them).
	MutationError(cmdName string, ld *Loaded, err error) int
	// MutationNotFound is the exit-3 refusal for an unknown address.
	MutationNotFound(cmdName, msg string) int
	// ManifestFailure renders a validate.Result as the exit-3 (not_found) or
	// exit-2 (config_invalid) refusal.
	ManifestFailure(cmdName string, res *validate.Result) int
	// GrantsModeError is the exit-2 refusal for an unusable grants file mode.
	GrantsModeError(cmdName string, err *grant.ErrGrantsMode, warnings []string) int
	// GrantExpiredExit is the exit-5 refusal for expired grants.
	GrantExpiredExit(cmdName string, items []ExpiredGrantItem) int

	// AuditPolicy resolves the audit policy of a manifest (the declared
	// audit.policy, defaulting to fail_open).
	AuditPolicy(m *manifest.Manifest) string
	// Audit appends one execution audit event (U6, SPEC §8.7). Under
	// fail_closed a write error is returned so the caller aborts with
	// AuditAbortExit.
	Audit(command string, cap suite.Capability, code int, state GrantState, policy string) error
}

// GrantState is the grant state an execution audit event records.
// GrantStateUnknown covers the grants-mode refusal: the grants file could not
// be read, so no grant state was decided and the event omits grant_state.
type GrantState int

const (
	GrantStateUnknown GrantState = iota
	GrantStateNone               // no entry for the fingerprint
	GrantStateGranted            // the entry exists and is active
	GrantStateExpired            // the entry exists but has expired
)

// AuditAbortExit is the exit code a fail_closed audit-write failure serves:
// 4 external_failure. The six-code contract (SPEC §4.4) already assigns 4 to
// a failed invoked operation, and the audit write is failed I/O on the
// machine state dir — no new exit code, no new envelope code (invariant 2).
const AuditAbortExit = 4

// ExpiredGrantItem names one expired grant for the grant_expired refusal.
type ExpiredGrantItem struct {
	ID          string
	Fingerprint string
	ExpiresAt   string
}

// NotFoundError is the exit-3 refusal for an address the manifest does not
// declare (an unknown service name): services are addressed by name, never
// by position ("No indices as identity"). The CLI renders it through its own
// not_found contract.
type NotFoundError struct{ Msg string }

func (e *NotFoundError) Error() string { return e.Msg }
