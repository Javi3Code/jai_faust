package cli

// guard implements jai_faust guard (SPEC §4.3, v2 acceptance criterion 5).
// It is an advisory boundary check: it inspects a command line and/or file
// paths against the manifest's boundaries.deny_paths and deny_commands and
// reports violations. Guard never blocks, modifies, or spawns anything
// (invariant 9: reads never execute). The real security boundary
// is the grant (invariant 6, L9). The only write the guard makes is the
// audit event of a pre-tool verdict (U3, SPEC §8.7): one append-only JSONL
// line in the machine state dir, carrying the sha256 fingerprint of the
// command line (never the command text — no secrets in clear) plus the
// verdict fields. Under the DEFAULT policy (fail_open) an audit-write failure
// warns on stderr and never changes the verdict or its exit code: the audit
// log is observability, never a gate. Under audit.policy: fail_closed (audit
// priority 3) a failed audit write aborts the operation and exits 4
// (external_failure) — the audit event is written BEFORE the verdict is
// served, so the abort leaves no verdict on stdout.
//
// Input modes (mutually exclusive):
//
//   --stdin  : read a command line from stdin, check against deny_commands
//   --paths  : read file paths from stdin (one per line), check against deny_paths
//   --batch  : pre-tool batch mode (U2): JSONL stdin in (one JSON string per
//              line, the command line to judge), JSONL stdout out (one faust/v1
//              envelope per input line, byte-identical to the single-mode
//              verdict for that line), aggregated exit (5 when any line denies,
//              a malformed line fails closed with guard_unreadable_input, 0
//              otherwise). Requires --stage pre-tool and --json (exit 1 usage
//              otherwise); spawns nothing, and its only write is the audit
//              event per judged line in the machine state dir (§8.7), which
//              never changes a verdict.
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
//                        silently downgraded. The verdict is a function of
//                        the repository's own manifest only: --manifest
//                        naming a different manifest than the one discovered
//                        from the working directory is exit 1 usage (no
//                        flag-based escape, S53); pointing it at the same
//                        discovered file stays allowed. A command line the
//                        reader cannot read (over the documented 1 MiB cap
//                        or a read error) fails closed: decision deny,
//                        exit 5 — unknown never looks clean. Pure verdict:
//                        it executes nothing, has no flag-based escape
//                        (S53), and its only write is the audit event in the
//                        machine state dir (§8.7); the verdict declares its
//                        lexical limits in data.limits (S50). Exit 5 on
//                        deny, 0 on allow; jai_faust never wraps or kills the
//                        process — the harness decides.
//
// Exit codes: 0 (clean, no violations), 5 (violations detected, advisory).
//
// Enforcement mode (guard.mode, faust-open-loops T3/S3): the manifest's
// optional guard.mode member selects how a verdict is enforced. enforce (the
// default, byte-identical to absent) serves today's behavior. observe keeps
// the verdict computed and audited, but enforcement does not deny: a
// manifest-boundary deny serves exit 0 annotated would_deny (the audit event
// tail and the guard JSON data). The always-blocked tier and the fail-closed
// refusals (unjudgeable_*, unreadable input) still deny in observe mode —
// the mode never changes grants, fingerprints or the tier.
//
// Idempotency: same input, same verdict, byte-identical output on repeat.

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Javi3Code/jai_faust/internal/audit"
	"github.com/Javi3Code/jai_faust/internal/guard"
	"github.com/Javi3Code/jai_faust/internal/hook"
	"github.com/Javi3Code/jai_faust/internal/index"
	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/schema"
	"github.com/Javi3Code/jai_faust/internal/validate"
)

// guardData is the data payload of the guard envelope.
type guardData struct {
	Path       string            `json:"path"`
	Violations []guard.Violation `json:"violations"`
	// Provenance is the additive S2 vocabulary (SPEC §4.6): a guard verdict is
	// a manifest-declared boundary verdict, so it is `declared`. Appended as
	// the last key (additive-only JSON).
	Provenance string `json:"provenance"`
	// WouldDeny is the additive observe-mode annotation (faust-open-loops
	// T3/S3): true when guard.mode is observe and the computed verdict was a
	// manifest-boundary deny that enforcement did not serve (the guard exit
	// stayed 0). Omitted (omitempty) on every other verdict, so the bytes of
	// every pre-existing envelope are unchanged. Appended as the last key
	// (additive-only JSON).
	WouldDeny bool `json:"would_deny,omitempty"`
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
	// Next is the additive S4 surface (faust-agent-contract-ergonomics):
	// remediation text as plain strings, derived from the violations' reason
	// text (the manifest's why rides inside it) on a deny verdict. Omitted
	// when there is nothing to say, so an allow's bytes do not move. No
	// verdict logic change, no process spawn, no state change, no prompt.
	Next []string `json:"next,omitempty"`
	// Provenance is the additive S2 vocabulary (SPEC §4.6): the pre-tool
	// verdict is a manifest-declared boundary verdict (or the gate's
	// fail-closed refusal), so it is `declared`, appended as the last key.
	Provenance string `json:"provenance"`
	// WouldDeny is the additive observe-mode annotation (faust-open-loops
	// T3/S3): true when guard.mode is observe and the computed verdict was a
	// manifest-boundary deny that enforcement did not serve (the guard exit
	// stayed 0). The decision field keeps the computed verdict; would_deny is
	// what marks it as not served. Omitted (omitempty) on every other verdict,
	// so the bytes of every pre-existing envelope are unchanged. Appended as
	// the last key (additive-only JSON).
	WouldDeny bool `json:"would_deny,omitempty"`
}

// hookData is the data payload of the guard --hook envelope (SPEC §4.2):
// one document carrying the generated script text.
type hookData struct {
	Hook string `json:"hook"` // the --hook value (git | ci)
	Kind string `json:"kind"` // what the artifact is (pre-commit | ci-job)
	Body string `json:"body"` // the script text (identical to text-mode stdout)
}

func runGuard(f flags, prog string, stdout, stderr io.Writer) int {
	// --suite: the committed policy suite (T9, S3-S5). It judges, it never
	// executes: every case is run through the same guard checks as the verdict
	// paths. Conflicts with every other input mode are exit 1 usage, checked
	// first so the suite can never be silently downgraded to another mode.
	if f.GuardSuite {
		if f.GuardStdin || f.GuardPaths || f.GuardStage != "" || f.GuardHook != "" || f.GuardBatch {
			return usageError(prog, f, "flags --suite and --stdin/--paths/--stage/--hook/--batch are mutually exclusive: the suite judges its own cases", "guard", stdout, stderr)
		}
		return runGuardSuite(f, prog, stdout, stderr)
	}
	// --hook: deterministic script generator (T41/S11). Pure read: no
	// spawn, no network, no write (invariant 9). Gated on a valid manifest
	// (exit 2 invalid, 3 missing) but the template embeds no repo data.
	if f.GuardHook != "" {
		if f.GuardStdin || f.GuardPaths || f.GuardStage != "" || f.GuardBatch {
			return usageError(prog, f, "flags --hook and --stdin/--paths/--stage/--batch are mutually exclusive", "guard", stdout, stderr)
		}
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
	// --batch is the pre-tool JSONL surface (U2): it requires --stage pre-tool
	// (batch judges one command line per stdin line with the pre-tool verdict —
	// no other stage has a per-line verdict shape) and --json (batch serves
	// JSONL stdout, one faust/v1 envelope per input line). Both are usage
	// errors, checked before stdin is read, so the gate is never silently
	// downgraded to another mode.
	if f.GuardBatch {
		if f.GuardStage != "pre-tool" {
			return usageError(prog, f, "flags --batch requires --stage pre-tool: batch judges one command line per stdin line with the pre-tool verdict", "guard", stdout, stderr)
		}
		if !f.JSON {
			return usageError(prog, f, "flags --batch requires --json: batch serves JSONL stdout, one faust/v1 envelope per input line", "guard", stdout, stderr)
		}
	}
	// No flag-based escape (S53): the pre-tool verdict must be a function of
	// the repository's own manifest only. --manifest naming a different
	// manifest than the one discovered from the working directory would let
	// the caller swap the contract for a benign one and escape the verdict,
	// so it is a usage error naming why. Pointing --manifest at the same
	// discovered file stays allowed. The other guard modes keep today's
	// behavior: --manifest still selects the judged manifest there.
	if f.GuardStage == "pre-tool" && f.Manifest != "" {
		discovered := resolveManifestPath(flags{}, nil)
		if !sameManifestFile(f.Manifest, discovered) {
			return usageError(prog, f, fmt.Sprintf("--manifest %s: guard --stage pre-tool judges only the manifest discovered from the working directory (%s); a different manifest is not the repository's contract and cannot change the verdict — point --manifest at the discovered manifest or omit it", f.Manifest, discovered), "guard", stdout, stderr)
		}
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
	// boundaries for one command line and serves the verdict only. --batch is
	// the JSONL surface of the same verdict (U2): one input line in, one
	// byte-identical envelope out, aggregated exit.
	//
	// The boundary rules are compiled ONCE per invocation (S2, the
	// faust-scalability-pass): the batch loop judges every line through this
	// single compiled rule set — tokenized deny_commands entries,
	// pre-parsed deny_paths patterns and the limits captured once — instead
	// of rebuilding them for every JSONL line. Verdicts and envelopes are
	// byte-identical to the per-line rebuild (the existing guard suite, the
	// 87-case corpus and the redteam pins pass unedited).
	if inputMode == "pre-tool" {
		policy := auditPolicyOf(m)
		guardMode := guardModeOf(m)
		compiled := guard.Compile(
			boundaryRules(boundaries.DenyCommands, boundaries.DenyCommandWhys),
			boundaryRules(boundaries.DenyPaths, boundaries.DenyPathWhys))
		if f.GuardBatch {
			return runGuardPreToolBatch(f, prog, mp, compiled, policy, guardMode, stdout, stderr)
		}
		return runGuardPreTool(f, prog, mp, compiled, policy, guardMode, stdout, stderr)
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
		// The always-blocked tier (T3, S5-S6) fires first and deny-wins: a
		// tier command short-circuits with the tier violations, so the
		// manifest boundaries are never consulted and no manifest content can
		// allow it. The tier check reads no manifest beyond what this verdict
		// path already loaded.
		if tv := guard.CheckAlwaysBlockedCommand(cmdline, filepath.Dir(mp)); len(tv) > 0 {
			violations = tv
		} else {
			violations = guard.CheckCommands(cmdline, boundaryRules(boundaries.DenyCommands, boundaries.DenyCommandWhys))
		}

	case "paths":
		paths, err := readStdLines(os.Stdin)
		if err != nil {
			return usageError(prog, f, fmt.Sprintf("guard --paths: %v", err), "guard", stdout, stderr)
		}
		if len(paths) == 0 {
			writeGuardSuccess(f, "guard", guardData{Path: mp, Violations: []guard.Violation{}}, warnings, stdout)
			return 0
		}
		// The always-blocked tier (T3, S5-S6) fires first and deny-wins on the
		// path side too: a tier path (jai_faust trust surface, the repo .git) is
		// judged before deny_paths, so no manifest content can allow it.
		for _, p := range paths {
			violations = append(violations, guard.CheckAlwaysBlockedPath(p, filepath.Dir(mp))...)
		}
		if len(violations) == 0 {
			violations = guard.CheckPaths(paths, boundaryRules(boundaries.DenyPaths, boundaries.DenyPathWhys))
		}
	}

	data := guardData{Path: mp, Violations: violations}

	if len(violations) > 0 {
		// guard.mode observe (faust-open-loops T3/S3): enforcement does not
		// deny — the guard exit stays 0 and the would-deny verdict is annotated
		// additively (would_deny in the JSON data). Only manifest-boundary
		// violations are suppressed: the always-blocked tier and the
		// fail-closed refusals still deny.
		if guardModeOf(m) == manifest.GuardModeObserve && guardModeObserveSuppresses(violations) {
			data.WouldDeny = true
			writeGuardSuccess(f, "guard", data, warnings, stdout)
			return 0
		}
		// Advisory: report violations, exit 5.
		writeGuardViolations(f, "guard", data, stdout)
		return 5
	}

	writeGuardSuccess(f, "guard", data, warnings, stdout)
	return 0
}

// runGuardPreTool implements `jai_faust guard --stage pre-tool` (T84,
// S47-S53): read ONE command line from stdin and serve a deterministic
// verdict judging both sides of boundaries — deny_commands with the
// token-prefix rule and deny_paths against the lexical path tokens the
// command line names (S50). It executes nothing, writes nothing, makes no
// network call and calls no LLM (invariant 9): the same bytes with the same
// manifest always produce the same verdict. jai_faust never wraps, spawns or
// kills the process; the harness that wires the gate decides. Exit 5 on
// deny, 0 on allow (no new exit code, invariant 2). There is no --force and
// no flag-based escape (S53): a boundary deny is revisable only through the
// committed manifest — and runGuard has already rejected a --manifest that
// is not the manifest discovered from the working directory — while the
// always-blocked tier is hardcoded in code and no manifest, grant or flag
// lifts it (invariant 13). A command line
// the reader cannot read never fails open: the verdict fails closed with
// decision deny and exit 5 under error code guard_unreadable_input.
//
// The audit event is written BEFORE the verdict is served: under
// audit.policy fail_closed a failed audit write aborts the operation with
// exit 4 (external_failure) and no verdict reaches stdout; under fail_open
// (the default) the warning on stderr is the only signal and the verdict is
// served as before.
func runGuardPreTool(f flags, prog string, manifestPath string, compiled *guard.Compiled, policy string, guardMode string, stdout, stderr io.Writer) int {
	cmdline, err := readPreToolLine(os.Stdin)
	if err != nil {
		// Fail closed: over the scanner cap, a CRLF edge or a read error —
		// unknown input is never judged clean. The fail-closed decision is
		// audited too (one event per decision); the command line could not be
		// read, so its fingerprint is of the bytes the reader received (the
		// empty string). Under fail_closed a failed audit write aborts before
		// any verdict is served.
		unreadable := preToolData{
			Stage:      "pre-tool",
			Decision:   "deny",
			Violations: []guard.Violation{},
			Limits:     compiled.Limits(),
		}
		if werr := writeAuditEvent(f, preToolAuditEvent("", unreadable, 5, "guard_unreadable_input"), policy, stderr); werr != nil {
			return auditAbortExit
		}
		code := writePreToolUnreadable(f, err, compiled.Limits(), stdout)
		return code
	}
	data, code := judgePreToolLine(cmdline, compiled, manifestPath)
	// guard.mode observe (faust-open-loops T3/S3): the verdict is still
	// computed and audited, but enforcement does not deny — a
	// manifest-boundary deny serves exit 0 annotated would_deny. The
	// always-blocked tier and the fail-closed refusals still deny.
	if guardMode == manifest.GuardModeObserve && code == 5 && guardModeObserveSuppresses(data.Violations) {
		data.WouldDeny = true
		code = 0
	}
	if werr := writeAuditEvent(f, preToolAuditEvent(cmdline, data, code, preToolVerdictErrorCode(data)), policy, stderr); werr != nil {
		return auditAbortExit
	}
	writePreToolVerdict(f, data, stdout)
	return code
}

// preToolVerdictErrorCode names the envelope error code an audit event
// carries for a judged pre-tool verdict: "" on allow, guard_violations on a
// boundary deny (the same code the envelope carries). Fail-closed refusals
// pass guard_unreadable_input explicitly.
func preToolVerdictErrorCode(data preToolData) string {
	if data.Decision == "deny" {
		return "guard_violations"
	}
	return ""
}

// preToolAuditEvent builds the audit event for one pre-tool decision. The
// command line itself is never logged — guard command lines can carry
// secrets — only its sha256 fingerprint (audit.Fingerprint of the exact
// judged command line; for a fail-closed refusal, of the bytes the reader
// received) plus the jai_faust-generated verdict fields: decision, rule and
// reason texts, error code, exit code, timestamp and stage (SPEC §8.7).
func preToolAuditEvent(cmdline string, data preToolData, code int, errorCode string) audit.Event {
	ev := audit.Event{
		Timestamp: time.Now().UTC().Format(time.RFC3339),
		Stage:     "pre-tool",
		Decision:  data.Decision,
		CmdSHA256: audit.Fingerprint(cmdline),
		Rules:     []string{},
		Reasons:   []string{},
		ErrorCode: errorCode,
		ExitCode:  code,
		WouldDeny: data.WouldDeny,
	}
	for _, v := range data.Violations {
		if v.Rule != "" {
			ev.Rules = append(ev.Rules, v.Rule)
		}
		if v.Reason != "" {
			ev.Reasons = append(ev.Reasons, v.Reason)
		}
	}
	return ev
}

// auditStateDir resolves the machine state dir the audit log lives in:
// --state when given, else the canonical state dir (index.StateDir,
// $FAUST_STATE_DIR override). The audit log is a machine-state artifact:
// writes stay inside the manifest/lockfile/state/grants surfaces, never the
// repo tree and never home config.
func auditStateDir(f flags) string {
	if f.State != "" {
		return f.State
	}
	return index.StateDir()
}

// writeAuditEvent appends one audit event for a pre-tool verdict. Under
// fail_open (the DEFAULT) the audit log is observability, never a gate: a
// write failure warns on stderr and changes nothing — the verdict, its exit
// code and stdout are untouched, and no new exit code is introduced
// (invariant 2); the return is nil. Under fail_closed the write error is
// returned so the caller aborts the operation with exit 4
// (external_failure): the audit log is then part of the operation's
// contract, and a failed write fails the operation.
func writeAuditEvent(f flags, ev audit.Event, policy string, stderr io.Writer) error {
	if err := audit.Append(auditStateDir(f), ev); err != nil {
		if policy == manifest.AuditPolicyFailClosed {
			fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): audit.policy is fail_closed — the operation aborts with exit 4 (external_failure)\n", err)
			return err
		}
		fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): the verdict stands — the audit log is observability, never a gate\n", err)
	}
	return nil
}

// judgePreToolLine judges ONE command line with the pre-tool rule and returns
// the verdict data plus the exit code the single-line surface serves for it
// (0 allow, 5 deny). Shared by `--stage pre-tool` and `--stage pre-tool
// --batch` (U2) so a batch line is byte-identical to the single-mode verdict
// for the same command line: the verdict semantics never change between the
// two surfaces. The boundary rules arrive precompiled (compiled, S2): the
// batch surface builds it once before its loop and every line judges through
// it; the limits ride on the same capture.
func judgePreToolLine(cmdline string, compiled *guard.Compiled, manifestPath string) (preToolData, int) {
	limits := compiled.Limits()
	if cmdline == "" {
		// Empty input: nothing to judge, allow (same reading as --stdin).
		return preToolData{
			Stage:      "pre-tool",
			Decision:   "allow",
			Violations: []guard.Violation{},
			Limits:     limits,
		}, 0
	}
	violations := compiled.CheckCommandLine(cmdline, filepath.Dir(manifestPath))
	if len(violations) > 0 {
		return preToolData{
			Stage:      "pre-tool",
			Decision:   "deny",
			Violations: violations,
			Limits:     limits,
		}, 5
	}
	return preToolData{
		Stage:      "pre-tool",
		Decision:   "allow",
		Violations: []guard.Violation{},
		Limits:     limits,
	}, 0
}

// runGuardPreToolBatch implements `jai_faust guard --stage pre-tool --batch`
// (U2 of odd/tasks/faust-backlog-sweep.md): JSONL stdin in, JSONL stdout out.
// Each input line is one JSON string — the command line to judge — and each
// output line is the faust/v1 envelope the single-line surface serves for that
// command line, byte-identical (same rule, reason and data.next fields), built
// through the same judgePreToolLine/preToolEnvelope path. Aggregated exit:
// 5 when any line denies (including a malformed line failing closed), 0
// otherwise; usage/config errors (1/2/3) were served before stdin was read, so
// the loop only ever yields 0 or 5 — the same code single mode uses for a
// deny, no new exit code (invariant 2).
//
// A malformed input line fails closed for that line, consistent with the
// existing "unreadable input denies" behavior: a line that is not a JSON
// string (including a JSON number, object or null), an empty or
// whitespace-only line, or a line over the documented 1 MiB reader limit
// serves the fail-closed verdict — decision deny, error code
// guard_unreadable_input, exit 5 contribution — and the stream continues with
// the next line. A read error mid-stream makes the remainder unreadable: one
// fail-closed verdict line names the error and the stream stops. Empty stdin
// serves zero verdict lines and exits 0. Batch spawns nothing (invariant 9):
// it judges with the same guard checks as the verdict paths and never
// executes a judged line. Its only write is the audit event per judged line
// in the machine state dir (§8.7) — one event per judged line, malformed
// lines included — which never changes a verdict under fail_open. Under
// fail_closed a failed audit write aborts the batch at the failing line with
// exit 4 (external_failure): the audit event is written BEFORE the line's
// envelope, so the abort leaves no envelope for that line or any later one.
func runGuardPreToolBatch(f flags, prog string, manifestPath string, compiled *guard.Compiled, policy string, guardMode string, stdout, stderr io.Writer) int {
	exit := 0
	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadString('\n')
		switch {
		case err == nil:
			// A complete line (trailing newline included): judge it.
			if code := judgeBatchLine(f, strings.TrimSuffix(line, "\n"), compiled, manifestPath, policy, guardMode, stdout, stderr); code != 0 {
				if code == auditAbortExit {
					// fail_closed: the audit write failed; abort the batch.
					return auditAbortExit
				}
				exit = 5
			}
		case err == io.EOF:
			// End of stream: a final line without a trailing newline is still
			// a line; an empty tail is not.
			if line != "" {
				if code := judgeBatchLine(f, line, compiled, manifestPath, policy, guardMode, stdout, stderr); code != 0 {
					if code == auditAbortExit {
						return auditAbortExit
					}
					exit = 5
				}
			}
			return exit
		default:
			// Read error: the remainder of the stream is unreadable. Fail
			// closed with one verdict line naming the error, then stop —
			// unknown never looks clean.
			writeJSON(stdout, preToolUnreadableEnvelope(f, fmt.Errorf("stdin read error: %v", err), compiled.Limits()))
			return 5
		}
	}
}

// judgeBatchLine serves the verdict envelope for ONE batch input line and
// returns the exit code it contributes to the aggregate (0 allow, 5 deny or
// malformed, auditAbortExit when a fail_closed audit write aborts the
// batch). A malformed line fails closed with the guard_unreadable_input
// verdict; a valid JSON string is judged through the shared pre-tool path, so
// the envelope is byte-identical to the single-mode verdict for the same
// command line. Every judged line — malformed included — writes one audit
// event (SPEC §8.7): the fingerprint is of the exact judged command line for
// a valid line, and of the exact raw input line for a malformed one (the
// bytes the reader received). The audit event is written BEFORE the line's
// envelope: under fail_open a failed audit write warns on stderr and never
// changes the line's verdict or the aggregate exit; under fail_closed the
// failed write aborts the batch (the caller serves exit 4) with no envelope
// for this line.
func judgeBatchLine(f flags, line string, compiled *guard.Compiled, manifestPath string, policy string, guardMode string, stdout, stderr io.Writer) int {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		// Empty or whitespace-only line: not a JSON string — fail closed.
		if werr := writeAuditEvent(f, preToolAuditEvent(line, preToolBatchUnreadableData(compiled.Limits()), 5, "guard_unreadable_input"), policy, stderr); werr != nil {
			return auditAbortExit
		}
		writeJSON(stdout, preToolUnreadableEnvelope(f, errors.New("input line is empty: a batch line must be one JSON string, the command line to judge"), compiled.Limits()))
		return 5
	}
	if len(line) > preToolScannerCap {
		// Over the documented reader limit: unreadable, fail closed.
		if werr := writeAuditEvent(f, preToolAuditEvent(line, preToolBatchUnreadableData(compiled.Limits()), 5, "guard_unreadable_input"), policy, stderr); werr != nil {
			return auditAbortExit
		}
		writeJSON(stdout, preToolUnreadableEnvelope(f, fmt.Errorf("input line exceeds the %d-byte reader limit", preToolScannerCap), compiled.Limits()))
		return 5
	}
	var doc any
	if err := json.Unmarshal([]byte(line), &doc); err != nil {
		if werr := writeAuditEvent(f, preToolAuditEvent(line, preToolBatchUnreadableData(compiled.Limits()), 5, "guard_unreadable_input"), policy, stderr); werr != nil {
			return auditAbortExit
		}
		writeJSON(stdout, preToolUnreadableEnvelope(f, fmt.Errorf("input line is not valid JSON (%v)", err), compiled.Limits()))
		return 5
	}
	cmdline, ok := doc.(string)
	if !ok {
		// Valid JSON but not a string (number, object, array, null): the
		// batch input is JSONL of command lines, so this fails closed.
		if werr := writeAuditEvent(f, preToolAuditEvent(line, preToolBatchUnreadableData(compiled.Limits()), 5, "guard_unreadable_input"), policy, stderr); werr != nil {
			return auditAbortExit
		}
		writeJSON(stdout, preToolUnreadableEnvelope(f, errors.New("input line is not a JSON string: a batch line must be one JSON string, the command line to judge"), compiled.Limits()))
		return 5
	}
	data, code := judgePreToolLine(strings.TrimSpace(cmdline), compiled, manifestPath)
	// guard.mode observe (faust-open-loops T3/S3): the same suppression as the
	// single-line surface — a manifest-boundary deny serves exit 0 annotated
	// would_deny; the tier and the fail-closed refusals still deny.
	if guardMode == manifest.GuardModeObserve && code == 5 && guardModeObserveSuppresses(data.Violations) {
		data.WouldDeny = true
		code = 0
	}
	if werr := writeAuditEvent(f, preToolAuditEvent(strings.TrimSpace(cmdline), data, code, preToolVerdictErrorCode(data)), policy, stderr); werr != nil {
		return auditAbortExit
	}
	writeJSON(stdout, preToolEnvelope(f, data))
	return code
}

// preToolBatchUnreadableData is the verdict data of a fail-closed batch
// line: the same deny shape the guard_unreadable_input envelope serves.
// The limits ride on the invocation's single capture (S2) instead of being
// rebuilt per malformed line.
func preToolBatchUnreadableData(limits []string) preToolData {
	return preToolData{
		Stage:      "pre-tool",
		Decision:   "deny",
		Violations: []guard.Violation{},
		Limits:     limits,
	}
}

// preToolScannerCap is the documented command-line size the pre-tool reader
// accepts (SPEC §3.2): one line of up to 1 MiB (1048576 bytes). A line over
// the cap — or any read error — is unreadable input, and unreadable input
// fails closed (decision deny, exit 5, guard_unreadable_input); it is never
// judged allow. The advisory --stdin reader keeps its own documented
// behavior byte-for-byte.
const preToolScannerCap = 1 << 20 // 1 MiB

// readPreToolLine reads the ONE command line for `--stage pre-tool` with the
// documented cap. Unlike readStdline (shared with --stdin, whose behavior is
// preserved byte-for-byte), a scan failure is reported so the caller can
// fail closed instead of downgrading to a usage error or an allow.
func readPreToolLine(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), preToolScannerCap)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return "", err
		}
		return "", nil // EOF with no data
	}
	return strings.TrimSpace(scanner.Text()), nil
}

// writePreToolUnreadable serves the fail-closed verdict for a command line
// that could not be read (S51 shape, exit 5): one faust/v1 document with
// data.decision "deny" under error code guard_unreadable_input naming the
// reason, or one text line saying deny and why. Unknown never looks clean.
func writePreToolUnreadable(f flags, reason error, limits []string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, preToolUnreadableEnvelope(f, reason, limits))
		return 5
	}
	fmt.Fprintf(stdout, "guard pre-tool: deny (unreadable input: %v)\n", reason)
	return 5
}

// preToolUnreadableEnvelope builds the fail-closed envelope for a command line
// that could not be read (error code guard_unreadable_input, exit 5). Shared
// by the single-line surface and the batch surface (U2): a malformed batch
// line carries the same named verdict the single-line unreadable path serves.
func preToolUnreadableEnvelope(f flags, reason error, limits []string) Envelope {
	data := preToolData{
		Stage:      "pre-tool",
		Decision:   "deny",
		Violations: []guard.Violation{},
		Limits:     limits,
		Provenance: provenanceDeclared,
	}
	return Envelope{
		Schema:   "faust/v1",
		Command:  "guard",
		OK:       false,
		Data:     data,
		Warnings: []string{},
		Error: &EnvelopeError{
			Code:      "guard_unreadable_input",
			Message:   fmt.Sprintf("pre-tool: command line could not be read (%v); the verdict fails closed — unknown input is never clean", reason),
			Retryable: false,
		},
		Meta: Meta{ExitCode: 5},
		Next: []NextEntry{{
			By:      "user",
			Command: nil,
			Description: "feed one command line within the reader's limit (1 MiB); " +
				"jai_faust serves the verdict, the harness that wires the gate decides",
		}},
	}
}

// sameManifestFile reports whether two manifest paths name the same file:
// absolute-cleaned comparison first, symlink-resolved comparison as the
// fallback (a symlinked path to the discovered manifest is the discovered
// manifest). Pointing --manifest at the same discovered file stays allowed.
func sameManifestFile(given, discovered string) bool {
	gAbs, err1 := filepath.Abs(given)
	dAbs, err2 := filepath.Abs(discovered)
	if err1 != nil || err2 != nil {
		return false
	}
	if filepath.Clean(gAbs) == filepath.Clean(dAbs) {
		return true
	}
	// Symlinked paths: compare the resolved forms (both absolute —
	// EvalSymlinks on a relative path returns it unchanged).
	gRes, err1 := filepath.EvalSymlinks(gAbs)
	dRes, err2 := filepath.EvalSymlinks(dAbs)
	return err1 == nil && err2 == nil && filepath.Clean(gRes) == filepath.Clean(dRes)
}

// writePreToolVerdict writes the pre-tool verdict envelope (JSON: one
// faust/v1 document with data.decision/stage/violations/limits, S51) or,
// in text mode, one tight line per violation carrying rule, pattern, input
// and the failure-as-instruction reason (never a dump, S4).
func writePreToolVerdict(f flags, data preToolData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, preToolEnvelope(f, data))
		return
	}
	if data.Decision == "allow" {
		fmt.Fprintln(stdout, "guard pre-tool: allow (no violations)")
		return
	}
	if data.WouldDeny {
		// guard.mode observe (faust-open-loops T3/S3): the verdict is
		// annotated, enforcement does not deny — the served text says so (the
		// served text is contract).
		fmt.Fprintf(stdout, "guard pre-tool: would deny (%d violation(s); guard.mode observe — the verdict is annotated, enforcement does not deny)\n", len(data.Violations))
		for _, v := range data.Violations {
			fmt.Fprintln(stdout, v.TextLine())
		}
		return
	}
	fmt.Fprintf(stdout, "guard pre-tool: deny (%d violation(s))\n", len(data.Violations))
	for _, v := range data.Violations {
		fmt.Fprintln(stdout, v.TextLine())
	}
}

// preToolEnvelope builds the faust/v1 envelope for a pre-tool verdict — the
// exact document the single-line surface serves (provenance last, the additive
// data.next remediation text on a deny, the guard_violations error on a deny).
// Shared by the single-line surface and the batch surface (U2) so a batch line
// is byte-identical to the single-mode verdict for the same command line.
func preToolEnvelope(f flags, data preToolData) Envelope {
	data.Provenance = provenanceDeclared
	// S4 (agent contract ergonomics): the deny verdict carries the additive
	// data.next remediation text, one entry per violation reason (the
	// manifest's why rides inside it). Text only: the verdict, the exit code
	// and the violations are unchanged, and nothing is spawned or written.
	if data.Decision == "deny" && !data.WouldDeny {
		for _, v := range data.Violations {
			if v.Reason != "" {
				data.Next = append(data.Next, v.Reason)
			}
		}
	}
	env := Envelope{
		Schema:  "faust/v1",
		Command: "guard",
		// ok tracks the enforcement outcome: allow, or a boundary deny that
		// guard.mode observe suppressed (the guard did not deny, the exit is
		// 0 — the data carries the annotated verdict).
		OK:       data.Decision == "allow" || data.WouldDeny,
		Data:     data,
		Warnings: []string{},
		Meta:     Meta{ExitCode: 0},
		Next:     []NextEntry{},
	}
	// guard.mode observe (faust-open-loops T3/S3): a suppressed boundary deny
	// serves the allow-shaped envelope — the guard did not deny, the exit is
	// 0 — while the data carries the annotated verdict (decision deny,
	// would_deny true, the computed violations). The would_deny field is what
	// disambiguates the ok/decision pair: ok tracks the enforcement outcome,
	// decision+would_deny describe the computed verdict.
	if data.Decision == "deny" && !data.WouldDeny {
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
			Description: "the verdict is served, never enforced by jai_faust: the harness decides; " +
				"a boundary deny is revisable through the committed manifest (edit boundaries or do not declare the boundary); " +
				"an always_blocked tier command is hardcoded in code: no manifest, grant or flag lifts it",
		}}
	}
	return env
}

// boundaryRules converts a manifest boundary list plus its optional why
// documentation (T1) into the guard rules the checks judge. A pattern
// without why carries an empty Why, which the reason text then omits.
func boundaryRules(patterns []string, whys map[string]string) []guard.Rule {
	rules := make([]guard.Rule, 0, len(patterns))
	for _, p := range patterns {
		rules = append(rules, guard.Rule{Pattern: p, Why: whys[p]})
	}
	return rules
}

// guardModeOf resolves the guard enforcement mode of a manifest: the declared
// guard.mode, defaulting to enforce when the section, the member or the
// manifest itself is absent. Every guard-verdict caller resolves the mode
// through this one function, so the default is decided in exactly one place
// (the same recipe auditPolicyOf follows for audit.policy).
func guardModeOf(m *manifest.Manifest) string {
	if m == nil {
		return manifest.GuardModeEnforce
	}
	return m.Guard.ModeOrDefault()
}

// guardModeObserveSuppresses reports whether a deny verdict is a
// manifest-boundary deny that guard.mode: observe suppresses: every violation
// must be a manifest boundary violation (deny_command / deny_path). The
// always-blocked tier (rule always_blocked) and the code-enforced fail-closed
// refusals (unjudgeable_*) still deny under observe — the mode never changes
// the tier and never fails open on unjudgeable or unreadable input. An empty
// violation list is not a deny and is never suppressed.
func guardModeObserveSuppresses(violations []guard.Violation) bool {
	if len(violations) == 0 {
		return false
	}
	for _, v := range violations {
		if v.Code != "deny_command" && v.Code != "deny_path" {
			return false
		}
	}
	return true
}

// runGuardHook implements `jai_faust guard --hook <git|ci>`: prints the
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
	// `jai_faust guard`, which fails without a valid manifest.
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("guard", f, res, stdout); code != 0 {
		return code
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "guard", OK: true,
			Data:     hookData{Hook: art.Hook, Kind: art.Kind, Body: art.Body},
			Warnings: []string{},
			Meta:     Meta{ExitCode: 0},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "install the printed script: jai_faust guard --hook " + art.Hook + " > <hook path> && chmod +x <hook path>",
			}},
		})
		return 0
	}
	// Text mode: the script is the entire stdout, byte-for-byte, nothing
	// else. Logs (none needed here) would go to stderr.
	io.WriteString(stdout, art.Body)
	return 0
}

// guardDefaultSuitePath is the committed suite location `--suite` falls back
// to when no path is given: the repository root, discovered like the manifest.
const guardDefaultSuitePath = "faust-guard-suite.json"

// suiteData is the data payload of the `guard --suite` envelope: the suite and
// manifest judged, the pass/fail counts, and one row per case (T9).
// suiteCaseRow is one per-case row of `guard --suite --json`: guard.CaseResult
// plus the additive S2 provenance key, appended last (additive-only JSON).
type suiteCaseRow struct {
	ID         string            `json:"id"`
	Stage      string            `json:"stage"`
	Expect     string            `json:"expect"`
	Actual     string            `json:"actual"`
	Rule       string            `json:"rule"`
	Pass       bool              `json:"pass"`
	Message    string            `json:"message"`
	Violations []guard.Violation `json:"violations,omitempty"`
	Provenance string            `json:"provenance"`
}

// suiteCaseRows renders guard's case results as the served rows: every case is
// a manifest-declared boundary verdict, so every row is `declared` (S2).
func suiteCaseRows(results []guard.CaseResult) []suiteCaseRow {
	if results == nil {
		return nil
	}
	rows := make([]suiteCaseRow, 0, len(results))
	for _, r := range results {
		rows = append(rows, suiteCaseRow{
			ID: r.ID, Stage: r.Stage, Expect: r.Expect, Actual: r.Actual,
			Rule: r.Rule, Pass: r.Pass, Message: r.Message, Violations: r.Violations,
			Provenance: provenanceDeclared,
		})
	}
	return rows
}

type suiteData struct {
	Suite    string         `json:"suite"`
	Manifest string         `json:"manifest"`
	Total    int            `json:"total"`
	Passed   int            `json:"passed"`
	Failed   int            `json:"failed"`
	Cases    []suiteCaseRow `json:"cases"`
	// ContractGeneration is the additive S1 surface (SPEC §4.3): the
	// deterministic identifier of the contract generation this binary serves,
	// the same value `schema --json` carries in its data, as the last key of
	// data so every pre-existing key keeps its position, name, type and
	// meaning (additive-only JSON). The data-null failure envelopes (not
	// found, malformed, usage conflict) carry no data and stay byte-identical.
	ContractGeneration string `json:"contract_generation"`
}

// runGuardSuite implements `jai_faust guard --suite [path]` (T9, S3-S5): run every
// case of a committed faust/guard-suite/v1 document against the current
// manifest and the code tier, and report per-case pass/fail. Exit 0 when every
// case holds; exit 4 when any case fails (a check that ran and disagreed with
// its expectation is a failing check, not a config error); exit 2 for a
// malformed suite or an invalid manifest; exit 3 when the suite or the manifest
// is not found; exit 1 for the input-mode conflicts runGuard already rejects.
// Read-only (invariant 9): it judges with the same guard checks as the verdict
// paths and never executes any judged line. --json carries one faust/v1
// envelope with a per-case row (id, stage, expect, actual, rule, pass).
func runGuardSuite(f flags, prog string, stdout, stderr io.Writer) int {
	suitePath := f.GuardSuitePath
	if suitePath == "" {
		suitePath = guardDefaultSuitePath
	}
	raw, err := os.ReadFile(suitePath)
	if err != nil {
		if os.IsNotExist(err) {
			return writeSuiteNotFound(f, suitePath, stdout)
		}
		return writeSuiteFailure(f, suitePath, "config_invalid",
			fmt.Sprintf("guard suite %s: %v", suitePath, err), stdout)
	}
	suite, err := guard.ParseSuite(raw)
	if err != nil {
		return writeSuiteFailure(f, suitePath, "config_invalid", err.Error(), stdout)
	}

	// The manifest gates the run exactly like every other guard mode: 3 not
	// found, 2 invalid.
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("guard", f, res, stdout); code != 0 {
		return code
	}
	m := res.Manifest
	if m == nil {
		return usageError(prog, f, "internal: manifest is nil after validation", "guard", stdout, stderr)
	}
	boundaries := m.Boundaries
	if boundaries == nil {
		boundaries = &manifest.Boundaries{}
	}

	results := guard.RunSuite(suite,
		boundaryRules(boundaries.DenyCommands, boundaries.DenyCommandWhys),
		boundaryRules(boundaries.DenyPaths, boundaries.DenyPathWhys),
		filepath.Dir(mp))

	passed, failed := 0, 0
	for _, r := range results {
		if r.Pass {
			passed++
		} else {
			failed++
		}
	}

	if f.JSON {
		env := Envelope{
			Schema:   "faust/v1",
			Command:  "guard",
			OK:       failed == 0,
			Data:     suiteData{Suite: suitePath, Manifest: mp, Total: len(results), Passed: passed, Failed: failed, Cases: suiteCaseRows(results), ContractGeneration: schema.ContractGeneration()},
			Warnings: []string{},
			Meta:     Meta{ExitCode: 0},
			Next: []NextEntry{{
				By:      "user",
				Command: nil,
				Description: "run the committed suite in CI: exit 0 means every expected decision " +
					"holds against the current manifest and the code tier",
			}},
		}
		if failed > 0 {
			env.OK = false
			env.Meta = Meta{ExitCode: 4}
			env.Error = &EnvelopeError{
				Code:      "guard_suite_mismatch",
				Message:   fmt.Sprintf("guard suite %s: %d of %d case(s) disagree with their expectation", suitePath, failed, len(results)),
				Path:      suitePath,
				Retryable: false,
			}
			env.Next = []NextEntry{{
				By:      "user",
				Command: nil,
				Description: "a disagreeing case is a failing check, not a config error: " +
					"review the per-case rows (id, expect, actual, rule), then fix the rule that changed " +
					"or the expectation the incident case documented",
			}}
		}
		writeJSON(stdout, env)
		return env.Meta.ExitCode
	}

	// Text mode: one tight line per failing case, then the summary (S4).
	for _, r := range results {
		if r.Pass {
			continue
		}
		fmt.Fprintf(stdout, "guard suite: FAIL %s (expect %s, actual %s): %s\n", r.ID, r.Expect, r.Actual, r.Message)
	}
	fmt.Fprintf(stdout, "guard suite: %d/%d cases pass\n", passed, len(results))
	if failed > 0 {
		return 4
	}
	return 0
}

// writeSuiteNotFound serves the exit-3 envelope (or one text line) for a suite
// file that does not exist.
func writeSuiteNotFound(f flags, suitePath string, stdout io.Writer) int {
	msg := fmt.Sprintf("guard suite not found at %s", suitePath)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "guard",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "not_found",
				Message:   msg,
				Path:      suitePath,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 3},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "commit a faust/guard-suite/v1 suite (default " + guardDefaultSuitePath + ") or name one with --suite <path>",
			}},
		})
		return 3
	}
	fmt.Fprintln(stdout, msg)
	return 3
}

// writeSuiteFailure serves an exit-2 envelope (or one text line) for a suite
// that is malformed or a manifest-side failure, naming the code.
func writeSuiteFailure(f flags, suitePath, code, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "guard",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      code,
				Message:   msg,
				Path:      suitePath,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "a malformed suite is exit 2, never a silent pass: fix the named case or field",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, msg)
	return 2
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
	// The advisory verdict object carries the additive S2 provenance last.
	data.Provenance = provenanceDeclared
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
		fmt.Fprintln(stdout, v.TextLine())
	}
}

// writeGuardViolations writes the violation envelope (exit 5, advisory).
func writeGuardViolations(f flags, cmdName string, data guardData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Data: nil, Warnings: []string{},
			Error: &EnvelopeError{
				Code:       "guard_violations",
				Message:    fmt.Sprintf("%d violation(s) detected (advisory)", len(data.Violations)),
				Path:       data.Path,
				Retryable:  false,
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
		fmt.Fprintln(stdout, v.TextLine())
	}
}

// guardViolationsToIssues converts guard violations to manifest.Issue for
// the envelope's violations array. The additive T1 fields (rule, reason,
// pattern, input, boundary) ride along so every guard mode carries the
// same explainability pair; code, message and field keep their existing
// shape.
func guardViolationsToIssues(vs []guard.Violation) []manifest.Issue {
	issues := make([]manifest.Issue, 0, len(vs))
	for _, v := range vs {
		issues = append(issues, manifest.Issue{
			Code:     v.Code,
			Message:  fmt.Sprintf("%s matched deny pattern %q (input: %s)", v.Code, v.Pattern, v.Input),
			Field:    v.Pattern,
			Rule:     v.Rule,
			Reason:   v.Reason,
			Pattern:  v.Pattern,
			Input:    v.Input,
			Boundary: v.Boundary,
		})
	}
	return issues
}
