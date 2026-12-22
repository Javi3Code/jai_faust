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
// refuses the verdict fail-closed — unknown never looks clean.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Javi3Code/jai_faust/internal/guard"
	"github.com/Javi3Code/jai_faust/internal/manifest"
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
// re-read at call time and fails closed when it cannot be read or decoded;
// the command line is judged through the compiled rules (the always-blocked
// tier first, deny-wins, then both boundary sides — the pre-tool rule); the
// path is judged through the tier's path targets first, then deny_paths.
// Nothing is executed: the judged input is data, never a process.
func judgeGuardVerdict(manifestPath string, params GuardVerdictParams) (*mcp.CallToolResult, GuardVerdictOutput, error) {
	hasCommand := params.Command != ""
	hasPath := params.Path != ""
	if hasCommand == hasPath {
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict requires exactly one of command or path")
	}

	// The manifest is re-read at call time (freshness, S4.1 precedent): the
	// verdict is a function of the committed manifest now. Unreadable or
	// invalid: fail closed — unknown never looks clean, and a refusal is
	// never an allow.
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict: cannot read manifest %s: %v", manifestPath, err)
	}
	m, issues := manifest.Parse(data)
	if m == nil || len(issues) > 0 {
		return nil, GuardVerdictOutput{}, fmt.Errorf("guard_verdict: manifest %s is not valid: %v", manifestPath, issues)
	}

	repoRoot := filepath.Dir(manifestPath)
	b := m.Boundaries
	if b == nil {
		b = &manifest.Boundaries{}
	}
	compiled := guard.Compile(
		boundaryRules(b.DenyCommands, b.DenyCommandWhys),
		boundaryRules(b.DenyPaths, b.DenyPathWhys))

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

// boundaryRules converts a manifest boundary list plus its optional why
// documentation (T1) into the guard rules the checks judge — the same
// conversion the CLI guard surface performs (cli.boundaryRules); this
// package cannot import the CLI, so the five-line conversion lives here.
func boundaryRules(patterns []string, whys map[string]string) []guard.Rule {
	rules := make([]guard.Rule, 0, len(patterns))
	for _, p := range patterns {
		rules = append(rules, guard.Rule{Pattern: p, Why: whys[p]})
	}
	return rules
}
