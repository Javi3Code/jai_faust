package cli

// runtimeHost adapts the CLI command surface to the runtime.Host seam
// (faust-external-review-consolidation T4/S5): the runtime package owns the
// launch/job/service orchestration and never imports the CLI, so every CLI
// surface the runtime needs — manifest loading, the exit-code rendering
// contract and the execution audit stream — is delegated back through this
// adapter. The adapter adds no logic: each method calls the existing CLI
// function it replaces, so the runtime commands behave byte-identically to
// the code they replaced.

import (
	"errors"
	"io"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/runtime"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

type runtimeHost struct {
	f      flags
	prog   string
	stdout io.Writer
	stderr io.Writer
}

func (h *runtimeHost) Flags() runtime.Flags {
	return runtime.Flags{
		JSON:          h.f.JSON,
		DryRun:        h.f.DryRun,
		Task:          h.f.Task,
		HasTask:       h.f.HasTask,
		Config:        h.f.Config,
		State:         h.f.State,
		RtAll:         h.f.RtAll,
		RtTimeout:     h.f.RtTimeout,
		RtFollow:      h.f.RtFollow,
		RtSignal:      h.f.RtSignal,
		RtWatch:       h.f.RtWatch,
		RtServiceName: h.f.RtServiceName,
	}
}

func (h *runtimeHost) Stdout() io.Writer { return h.stdout }

// LoadManifest delegates to the CLI's own manifest-loading pipeline
// (loadMutation), so the runtime never re-implements manifest discovery or
// its refusals.
func (h *runtimeHost) LoadManifest(cmdName string) (*runtime.Loaded, int) {
	ctx, m, code := loadMutation(h.f, cmdName, h.stdout)
	if code != 0 {
		return nil, code
	}
	return &runtime.Loaded{ManifestPath: ctx.mp, RepoRoot: ctx.repoRoot, Manifest: m}, 0
}

func (h *runtimeHost) Usage(msg, cmdName string) int {
	return usageError(h.prog, h.f, msg, cmdName, h.stdout, h.stderr)
}

// MutationError routes a runtime failure through the CLI's mutation error
// taxonomy. The runtime only produces *runtime.NotFoundError (exit 3); the
// other branches stay with the CLI, which owns them.
func (h *runtimeHost) MutationError(cmdName string, ld *runtime.Loaded, err error) int {
	var nf *runtime.NotFoundError
	if errors.As(err, &nf) {
		return mutationNotFound(h.f, cmdName, nf.Msg, h.stdout)
	}
	ctx := &mutationCtx{mp: ld.ManifestPath, repoRoot: ld.RepoRoot}
	return mutationError(h.f, cmdName, h.prog, ctx, err, h.stdout, h.stderr)
}

func (h *runtimeHost) MutationNotFound(cmdName, msg string) int {
	return mutationNotFound(h.f, cmdName, msg, h.stdout)
}

func (h *runtimeHost) ManifestFailure(cmdName string, res *validate.Result) int {
	return manifestFailure(cmdName, h.f, res, h.stdout)
}

func (h *runtimeHost) GrantsModeError(cmdName string, err *grant.ErrGrantsMode, warnings []string) int {
	return grantsModeError(h.f, cmdName, err, warnings, h.stdout)
}

func (h *runtimeHost) GrantExpiredExit(cmdName string, items []runtime.ExpiredGrantItem) int {
	legacy := make([]expiredGrantItem, len(items))
	for i, it := range items {
		legacy[i] = expiredGrantItem{id: it.ID, fingerprint: it.Fingerprint, expiresAt: it.ExpiresAt}
	}
	return grantExpiredExit(h.f, cmdName, legacy, h.stdout)
}

func (h *runtimeHost) AuditPolicy(m *manifest.Manifest) string {
	return auditPolicyOf(m)
}

// runtimeExternal is the exit-4 external_failure refusal shared with the
// runtime commands; the renderer lives in internal/runtime (the envelope
// contract), the CLI delegates (faust-external-review-consolidation T4/S5).
func runtimeExternal(f flags, cmdName, msg string, retryable bool, stdout io.Writer) int {
	return runtime.WriteExternalFailure(f.JSON, cmdName, msg, retryable, stdout)
}

// Audit appends one execution event through the CLI's existing audit stream
// (U6, SPEC §8.7), mapping the runtime grant state onto the CLI's.
func (h *runtimeHost) Audit(command string, cap suite.Capability, code int, state runtime.GrantState, policy string) error {
	return appendExecutionAudit(h.f, h.stderr, command, cap, code, gateStateOf(state), policy)
}

func gateStateOf(s runtime.GrantState) executionGrantState {
	switch s {
	case runtime.GrantStateNone:
		return gateStateNone
	case runtime.GrantStateGranted:
		return gateStateGranted
	case runtime.GrantStateExpired:
		return gateStateExpired
	default:
		return gateStateUnknown
	}
}
