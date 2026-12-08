package cli

// guard implements faust guard (SPEC §4.3, v2 acceptance criterion 5).
// It is an advisory boundary check: it inspects a command line and/or file
// paths against the manifest's boundaries.deny_paths and deny_commands and
// reports violations. Guard never blocks, modifies, spawns, or writes
// anything (invariant 9: reads never execute). The real security boundary
// is the grant (invariant 6, L9).
//
// Input modes (mutually exclusive):
//
//   --stdin  : read a command line from stdin, check against deny_commands
//   --paths  : read file paths from stdin (one per line), check against deny_paths
//
// Stage shorthand (optional):
//
//   --stage pre-commit : auto-selects --paths
//   --stage pre-push   : auto-selects --stdin
//   --stage pre-tool   : read ONE command line from stdin and judge BOTH
//                        sides of boundaries (deny_commands token-prefix and
//                        deny_paths against the lexical path tokens the line
//                        names). Mutually exclusive with --stdin/--paths: the
//                        conflict is exit 1 usage, so the gate is never
//                        silently downgraded. Pure verdict: it executes nothing, writes
//                        nothing, and has no flag-based escape (S53); the
//                        verdict declares its lexical limits in data.limits
//                        (S50). Exit 5 on deny, 0 on allow; faust never
//                        wraps or kills the process — the harness decides.
//
// Exit codes: 0 (clean, no violations), 5 (violations detected, advisory).
//
// Idempotency: same input, same verdict, byte-identical output on repeat.

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/faust/internal/guard"
	"github.com/Javi3Code/faust/internal/hook"
	"github.com/Javi3Code/faust/internal/manifest"
	"github.com/Javi3Code/faust/internal/validate"
)

// guardData is the data payload of the guard envelope.
type guardData struct {
	Path       string           `json:"path"`
	Violations []guard.Violation `json:"violations"`
}

// preToolData is the data payload of the `--stage pre-tool` verdict (S51):
// one faust/v1 document whose data carries the decision, the stage, the
// violations (each naming the exact manifest boundary field) and the
// declared lexical limits (S50). Unlike the advisory --stdin/--paths deny
// envelope (which nulls data), the pre-tool verdict always carries data.
type preToolData struct {
	Stage      string            `json:"stage"`
	Decision   string            `json:"decision"`
	Violations []guard.Violation `json:"violations"`
	Limits     []string          `json:"limits"`
}

// hookData is the data payload of the guard --hook envelope (SPEC §4.2):
// one document carrying the generated script text.
type hookData struct {
	Hook string `json:"hook"` // the --hook value (git | ci)
	Kind string `json:"kind"` // what the artifact is (pre-commit | ci-job)
	Body string `json:"body"` // the script text (identical to text-mode stdout)
}

func runGuard(f flags, prog string, stdout, stderr io.Writer) int {
	// --hook: deterministic script generator (T41/S11). Pure read: no
	// spawn, no network, no write (invariant 9). Gated on a valid manifest
	// (exit 2 invalid, 3 missing) but the template embeds no repo data.
	if f.GuardHook != "" {
		return runGuardHook(f, prog, stdout, stderr)
	}
	// Validate flag combinations.
	if f.GuardStdin && f.GuardPaths {
		return usageError(prog, f, "flags --stdin and --paths are mutually exclusive", "guard", stdout, stderr)
	}
	// pre-tool reads the command line from stdin itself: combining it with
	// an explicit input mode would silently run the weaker mode and hand the
	// caller a pass that is not the gate's verdict, so the conflict is a
	// usage error instead. The other stages keep today's precedence (an
	// explicit --stdin/--paths wins over --stage) byte-for-byte.
	if f.GuardStage == "pre-tool" && (f.GuardStdin || f.GuardPaths) {
		return usageError(prog, f, "flags --stage pre-tool and --stdin/--paths are mutually exclusive: pre-tool reads the command line from stdin itself", "guard", stdout, stderr)
	}
	// Determine input mode from flags or stage.
	inputMode := "" // "" | "stdin" | "paths" | "pre-tool"
	if f.GuardStdin {
		inputMode = "stdin"
	} else if f.GuardPaths {
		inputMode = "paths"
	} else if f.GuardStage != "" {
		switch f.GuardStage {
		case "pre-commit":
			inputMode = "paths"
		case "pre-push":
			inputMode = "stdin"
		case "pre-tool":
			inputMode = "pre-tool"
		default:
			return usageError(prog, f, fmt.Sprintf("unknown stage %q: must be pre-commit, pre-push or pre-tool", f.GuardStage), "guard", stdout, stderr)
		}
	} else {
		return usageError(prog, f, "guard requires --stdin, --paths, or --stage", "guard", stdout, stderr)
	}

	// Load and validate manifest.
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("guard", f, res, stdout); code != 0 {
		return code
	}
	m := res.Manifest
	if m == nil {
		// Should not happen after manifestFailure, but guard against nil.
		return usageError(prog, f, "internal: manifest is nil after validation", "guard", stdout, stderr)
	}

	boundaries := m.Boundaries
	if boundaries == nil {
		boundaries = &manifest.Boundaries{}
	}

	// pre-tool is its own verdict shape (S51): it judges both sides of
	// boundaries for one command line and serves the verdict only.
	if inputMode == "pre-tool" {
		return runGuardPreTool(f, prog, mp, boundaries, stdout, stderr)
	}

	// Read input.
	var violations []guard.Violation
	var warnings []string

	switch inputMode {
	case "stdin":
		cmdline, err := readStdline(os.Stdin)
		if err != nil {
			return usageError(prog, f, fmt.Sprintf("guard --stdin: %v", err), "guard", stdout, stderr)
		}
		if cmdline == "" {
			// Empty input: no violations, exit 0.
			writeGuardSuccess(f, "guard", guardData{Path: mp, Violations: []guard.Violation{}}, warnings, stdout)
			return 0
		}
		violations = guard.CheckCommands(cmdline, boundaries.DenyCommands)

	case "paths":
		paths, err := readStdLines(os.Stdin)
		if err != nil {
			return usageError(prog, f, fmt.Sprintf("guard --paths: %v", err), "guard", stdout, stderr)
		}
		if len(paths) == 0 {
			writeGuardSuccess(f, "guard", guardData{Path: mp, Violations: []guard.Violation{}}, warnings, stdout)
			return 0
		}
		violations = guard.CheckPaths(paths, boundaries.DenyPaths)
	}

	data := guardData{Path: mp, Violations: violations}

	if len(violations) > 0 {
		// Advisory: report violations, exit 5.
		writeGuardViolations(f, "guard", data, stdout)
		return 5
	}

	writeGuardSuccess(f, "guard", data, warnings, stdout)
	return 0
}

// runGuardPreTool implements `faust guard --stage pre-tool` (T84,
// S47-S53): read ONE command line from stdin (the same reader as --stdin)
// and serve a deterministic verdict judging both sides of boundaries —
// deny_commands with the token-prefix rule and deny_paths against the
// lexical path tokens the command line names (S50). It executes nothing,
// writes nothing, makes no network call and calls no LLM (invariant 9):
// the same bytes with the same manifest always produce the same verdict.
// faust never wraps, spawns or kills the process; the harness that wires
// the gate decides. Exit 5 on deny, 0 on allow (no new exit code,
// invariant 2). There is no --force and no flag-based escape (S53): the
// only way to change the verdict is the committed manifest.
func runGuardPreTool(f flags, prog string, manifestPath string, boundaries *manifest.Boundaries, stdout, stderr io.Writer) int {
	cmdline, err := readStdline(os.Stdin)
	if err != nil {
		return usageError(prog, f, fmt.Sprintf("guard --stage pre-tool: %v", err), "guard", stdout, stderr)
	}
	limits := guard.PreToolLimits()
	if cmdline == "" {
		// Empty input: nothing to judge, allow (same reading as --stdin).
		writePreToolVerdict(f, preToolData{
			Stage:      "pre-tool",
			Decision:   "allow",
			Violations: []guard.Violation{},
			Limits:     limits,
		}, stdout)
		return 0
	}
	violations := guard.CheckCommandLine(cmdline, boundaries.DenyCommands, boundaries.DenyPaths, filepath.Dir(manifestPath))
	if len(violations) > 0 {
		writePreToolVerdict(f, preToolData{
			Stage:      "pre-tool",
			Decision:   "deny",
			Violations: violations,
			Limits:     limits,
		}, stdout)
		return 5
	}
	writePreToolVerdict(f, preToolData{
		Stage:      "pre-tool",
		Decision:   "allow",
		Violations: []guard.Violation{},
		Limits:     limits,
	}, stdout)
	return 0
}

// writePreToolVerdict writes the pre-tool verdict envelope (JSON: one
// faust/v1 document with data.decision/stage/violations/limits, S51) or,
// in text mode, one line per violation carrying rule, pattern, input and
// the exact manifest field (never a dump).
func writePreToolVerdict(f flags, data preToolData, stdout io.Writer) {
	if f.JSON {
		env := Envelope{
			Schema:   "faust/v1",
			Command:  "guard",
			OK:       data.Decision == "allow",
			Data:     data,
			Warnings: []string{},
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		}
		if data.Decision == "deny" {
			env.OK = false
			env.Meta = Meta{ExitCode: 5}
			env.Error = &EnvelopeError{
				Code:      "guard_violations",
				Message:   fmt.Sprintf("pre-tool: %d violation(s) detected (advisory)", len(data.Violations)),
				Retryable: false,
			}
			env.Next = []NextEntry{{
				By:      "user",
				Command: nil,
				Description: "the verdict is served, never enforced by faust: the harness decides; " +
					"the only way to change it is the committed manifest (edit boundaries or do not declare the boundary)",
			}}
		}
		writeJSON(stdout, env)
		return
	}
	if data.Decision == "allow" {
		fmt.Fprintln(stdout, "guard pre-tool: allow (no violations)")
		return
	}
	fmt.Fprintf(stdout, "guard pre-tool: deny (%d violation(s))\n", len(data.Violations))
	for _, v := range data.Violations {
		fmt.Fprintf(stdout, "  %s: %s (pattern: %s, boundary: %s)\n", v.Code, v.Input, v.Pattern, v.Boundary)
	}
}

// runGuardHook implements `faust guard --hook <git|ci>`: prints the
// generated integration script. Text mode: the script is the ENTIRE stdout
// (nothing else, so piping works). --json: one faust/v1 envelope with
// data.hook/kind/body. Exit codes: 0 ok, 1 usage (unknown kind or input
// mode flags combined), 2 config_invalid, 3 not_found. Idempotent and
// deterministic: same inputs, byte-identical script, no timestamps.
func runGuardHook(f flags, prog string, stdout, stderr io.Writer) int {
	if f.GuardStdin || f.GuardPaths || f.GuardStage != "" {
		return usageError(prog, f, "flags --hook and --stdin/--paths/--stage are mutually exclusive", "guard", stdout, stderr)
	}
	// Unknown hook kind is a usage error (exit 1), checked before the
	// manifest gate so the message does not depend on repository state.
	art, err := hook.Generate(f.GuardHook)
	if err != nil {
		return usageError(prog, f, "guard: "+err.Error(), "guard", stdout, stderr)
	}
	// The manifest must exist and validate (exit 3 / 2) even though the
	// template embeds no repo data: the generated scripts call
	// `faust guard`, which fails without a valid manifest.
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("guard", f, res, stdout); code != 0 {
		return code
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1", Command: "guard", OK: true,
			Data:     hookData{Hook: art.Hook, Kind: art.Kind, Body: art.Body},
			Warnings: []string{},
			Meta:     Meta{ExitCode: 0},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "install the printed script: faust guard --hook " + art.Hook + " > <hook path> && chmod +x <hook path>",
			}},
		})
		return 0
	}
	// Text mode: the script is the entire stdout, byte-for-byte, nothing
	// else. Logs (none needed here) would go to stderr.
	io.WriteString(stdout, art.Body)
	return 0
}

// readStdline reads a single line from stdin (the command line for --stdin).
func readStdline(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", err
		}
		return "", nil // EOF with no data
	}
	return strings.TrimSpace(scanner.Text()), nil
}

// readStdLines reads lines from stdin (file paths for --paths), one per line.
func readStdLines(r io.Reader) ([]string, error) {
	var lines []string
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			lines = append(lines, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return lines, nil
}

// writeGuardSuccess writes the success envelope (exit 0, no violations).
func writeGuardSuccess(f flags, cmdName string, data guardData, warnings []string, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data: data, Warnings: nonNil(warnings), Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	if len(data.Violations) == 0 {
		fmt.Fprintln(stdout, "guard: OK (no violations)")
		return
	}
	// Should not reach here (violations go through writeGuardViolations),
	// but handle gracefully.
	for _, v := range data.Violations {
		fmt.Fprintf(stdout, "%s: %s (pattern: %s, input: %s)\n", v.Code, v.Input, v.Pattern, v.Input)
	}
}

// writeGuardViolations writes the violation envelope (exit 5, advisory).
func writeGuardViolations(f flags, cmdName string, data guardData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Data: nil, Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "guard_violations",
				Message:   fmt.Sprintf("%d violation(s) detected (advisory)", len(data.Violations)),
				Path:      data.Path,
				Retryable: false,
				Violations: guardViolationsToIssues(data.Violations),
			},
			Meta: Meta{ExitCode: 5},
			Next: []NextEntry{{
				By:          "agent",
				Command:     nil,
				Description: "review the denied paths and commands; guard is advisory — the real boundary is the grant (invariant 6)",
			}},
		})
		return
	}
	fmt.Fprintf(stdout, "guard: %d violation(s) detected (advisory)\n", len(data.Violations))
	for _, v := range data.Violations {
		fmt.Fprintf(stdout, "  %s: %s (pattern: %s)\n", v.Code, v.Input, v.Pattern)
	}
}

// guardViolationsToIssues converts guard violations to manifest.Issue for
// the envelope's violations array.
func guardViolationsToIssues(vs []guard.Violation) []manifest.Issue {
	issues := make([]manifest.Issue, 0, len(vs))
	for _, v := range vs {
		issues = append(issues, manifest.Issue{
			Code:    v.Code,
			Message: fmt.Sprintf("%s matched deny pattern %q (input: %s)", v.Code, v.Pattern, v.Input),
			Field:   v.Pattern,
		})
	}
	return issues
}