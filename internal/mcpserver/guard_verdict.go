package mcpserver

// guard_verdict.go — the read-only guard verdict tool (N3/S5,
// odd/tasks/faust-open-loops.md): `jai_faust mcp --serve` exposes the guard
// verdict over MCP. Given one command line or one repo-relative path, the
// `guard_verdict` tool returns the decision (allow/deny) and the rule that
// fired, computed by the same guard checks the CLI verdict paths run
// (guard.Compile + CheckCommandLine / CheckAlwaysBlockedPath + CheckPaths,
// the always-blocked tier firing first and deny-wins). It never executes
// anything: reads never execute (invariant 9) — no spawn, no write, no state
// change, no network.
//
// The tool is declarative knowledge of the server, never a capability
// (manifest.go:57-60 pattern for non-granted declarative members): it is
// never granted, never fingerprinted, creates no grant surface and changes
// no fingerprint. It is registered on every server this package builds —
// including the capability-less one — because it judges the repository's
// own boundaries, which exist whether or not any MCP capability is declared.
//
// The manifest is re-read at call time (the same freshness the grant re-stat
// gives at S4.1): the verdict is a function of the committed manifest NOW,
// not of a snapshot taken at server start. An unreadable or invalid manifest
// refuses the verdict fail-closed — unknown never looks clean. "Invalid"
// means the full validation depth the CLI guard runs (validate.Run: strict
// decode plus the §3.5 semantic checks), not decode alone: verdict surfaces
// must agree, so a manifest that decodes but fails validation never yields a
// verdict here either (Q5, odd/tasks/faust-v2.0.0.md — the same fail-closed
// reading `guard --stage pre-tool` serves with exit 2 and no verdict).
// session/ stays decode-only because it is a composition surface, not a
// verdict surface (SPEC §8, per-surface validation-depth contract).

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/jai_faust/v2/internal/guard"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// GuardVerdictToolName is the name of the read-only guard verdict tool.
const GuardVerdictToolName = "guard_verdict"

// GuardVerdictParams is the request for guard_verdict: exactly one of
// command (a command line) or path (a repo-relative file path) must be
// given; both or neither is a refusal, never a verdict.
type GuardVerdictParams struct {
	Command string `json:"command,omitempty"`
	Path    string `json:"path,omitempty"`
}

// GuardVerdictOutput is the verdict guard_verdict serves: the decision
// (allow | deny) and the violations that fired — each naming the exact
// manifest boundary field (boundary), the stable rule id (rule), the
// pattern, the judged input and the failure-as-instruction reason. The
// violations slice is never nil on the wire: an allow carries an empty list.
type GuardVerdictOutput struct {
	Decision   string            `json:"decision"`
	Violations []guard.Violation `json:"violations"`
}

// registerGuardVerdictTool registers the read-only guard verdict tool on
// srv. manifestPath is the manifest the tool judges against — the same
// discovered manifest the server was started with; the tool derives the repo
// root from it (filepath.Dir), the same derivation the CLI serve path uses
// (repoRoot := filepath.Dir(res.ManifestPath)). Registration never reads the
// manifest and never fails on it: the verdict fails closed per call instead.
func registerGuardVerdictTool(srv *mcp.Server, manifestPath string) {
	mcp.AddTool[GuardVerdictParams, GuardVerdictOutput](srv, &mcp.Tool{
		Name: GuardVerdictToolName,
		Description: "jai_faust guard verdict (read-only): judge ONE command line or ONE " +
			"repo-relative path against the repository's boundary rules (boundaries.deny_commands, " +
			"boundaries.deny_paths) and the hardcoded always-blocked tier, and return the verdict — " +
			"decision allow/deny plus the rule that fired — without executing anything. The same " +
			"lexical rules `jai_faust guard --stage pre-tool` judges with: a lexical gate, not a " +
			"sandbox and not a shell parser. Exactly one of command or path is required. Pure read: " +
			"no spawn, no write, no state change; the verdict is advisory, the harness decides.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, params GuardVerdictParams) (*mcp.CallToolResult, GuardVerdictOutput, error) {
		return judgeGuardVerdict(manifestPath, params)
	})
}

// judgeGuardVerdict computes the verdict for one request: the manifest is
// re-read at call time and validated at the CLI guard's depth (validate.Run:
// strict decode plus the §3.5 semantic checks) before any boundary is
// compiled — a manifest that cannot be read or that fails validation refuses
// the verdict fail-closed, never a verdict; the command line is judged
// through the compiled rules (the always-blocked tier first, deny-wins, then
// both boundary sides — the pre-tool rule); the path is judged through the
// tier's path targets first, then deny_paths. Nothing is executed: the judged
// input is data, never a process.
func judgeGuardVerdict(manifestPath string, params GuardVerdictParams) (*mcp.CallToolResult, GuardVerdictOutput, error) {
	hasCommand := params.Command != ""
	hasPath := params.Path != ""
	if hasCommand == hasPath {
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict requires exactly one of command or path")
	}

	// The manifest is re-read at call time (freshness, S4.1 precedent): the
	// verdict is a function of the committed manifest now. It is validated at
	// the same depth the CLI guard runs (validate.Run — strict decode plus the
	// §3.5 semantic checks), so verdict surfaces agree: an unreadable or
	// invalid manifest refuses the verdict fail-closed — unknown never looks
	// clean, and a refusal is never an allow. A manifest that decodes but
	// fails validation is refused here exactly as `guard --stage pre-tool`
	// refuses it (exit 2, no verdict); only a manifest that passes the full
	// validation depth reaches the boundary compilation below.
	res := validate.Run(validate.Options{ManifestPath: manifestPath})
	if res.NotFound {
		// validate.Run does not expose the read cause, so classify the
		// refusal here from the stat result alone: the error result names
		// the concrete cause (missing, unreadable, or a directory) instead
		// of dropping it (R1-001), without re-reading the manifest
		// (R3-missing-manifest-cause-extra-read).
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict: manifest %s: %v", manifestPath, manifestReadCause(manifestPath))
	}
	if res.Manifest == nil || len(res.Violations) > 0 {
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict: manifest %s is not valid: %v", manifestPath, res.Violations)
	}
	m := res.Manifest

	repoRoot := filepath.Dir(manifestPath)
	// RulesFromBoundaries is nil-safe: a nil Boundaries section yields the
	// same empty (non-nil) rule slices an empty section yields, so no
	// normalization is needed at this call site.
	denyCommands, denyPaths := guard.RulesFromBoundaries(m.Boundaries)
	compiled := guard.Compile(denyCommands, denyPaths)

	if hasCommand {
		cmdline := strings.TrimSpace(params.Command)
		if cmdline == "" {
			// Empty input: nothing to judge, allow — the same reading the
			// guard --stdin and --stage pre-tool surfaces serve.
			return nil, allowVerdict(), nil
		}
		return nil, verdictOf(compiled.CheckCommandLine(cmdline, repoRoot)), nil
	}

	p := strings.TrimSpace(params.Path)
	if p == "" {
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict: path must not be empty")
	}
	// The always-blocked tier fires first and deny-wins on the path side,
	// exactly as the guard --paths surface judges it: a tier path (the trust
	// surfaces, the repo .git) is judged before deny_paths, so no manifest
	// content can allow it.
	if tv := guard.CheckAlwaysBlockedPath(p, repoRoot); len(tv) > 0 {
		return nil, verdictOf(tv), nil
	}
	return nil, verdictOf(compiled.CheckPaths([]string{p})), nil
}

// manifestReadCause classifies why validate.Run reported the manifest as
// NotFound, so the refusal can name the concrete cause from the stat result
// alone — no second read of the manifest (R3-missing-manifest-cause-extra-read):
// a stat failure means the manifest is missing (or its parent is unreadable)
// and the stat error is the cause; a directory is named as such. A stat that
// succeeds on a regular file while validate.Run reported NotFound means the
// manifest changed between the two observations (it was missing or a
// directory when validate.Run ran); that race is named without re-reading.
// A stat-ok-but-read-fails case never reaches here: validate.Run reports a
// read failure as a decode_error violation (which already carries the read
// error, e.g. "permission denied"), not as NotFound.
func manifestReadCause(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return fmt.Errorf("is a directory")
	}
	// validate.Run saw NotFound for a path that now stats as a regular
	// file: the manifest changed between the two observations. Do not
	// re-read; name the refusal without a second observation.
	return fmt.Errorf("unreadable")
}

// verdictOf renders violations as the verdict: deny when any violation
// fired, allow otherwise.
func verdictOf(violations []guard.Violation) GuardVerdictOutput {
	if len(violations) > 0 {
		return GuardVerdictOutput{Decision: "deny", Violations: violations}
	}
	return allowVerdict()
}

// allowVerdict is the allow verdict: no violations, never a nil slice on
// the wire.
func allowVerdict() GuardVerdictOutput {
	return GuardVerdictOutput{Decision: "allow", Violations: []guard.Violation{}}
}
