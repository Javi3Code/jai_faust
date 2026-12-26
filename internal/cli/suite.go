package cli

// suite implements jai_faust suite plan|check|lock|apply (SPEC §4.3, §5, v3
// acceptance criteria). A plan is the deterministic diff between the
// declared capabilities of jai_faust.yml, the lockfile faust.lock, and the
// resolved identities (fingerprints) — computed here in internal/suite.
//
// Reads never execute (invariant 9): plan and check spawn nothing and make no
// network call. Writes are atomic (invariant 3) and idempotent (invariant 5):
// lock on an unchanged manifest is byte-identical with changed:false; apply on
// an already-applied plan writes nothing (changed:false, exit 0).
//
// Grants do not exist in this build (v4, T37): the plan therefore diffs
// declared vs locked; the granted dimension arrives with internal/grant.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// runSuite dispatches the suite subcommand. positional[0] is "suite".
func runSuite(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "suite requires a subcommand: plan, check, lock or apply", "suite", stdout, stderr)
	}
	sub := positional[1]
	if len(positional) > 2 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[2:], " "), "suite "+sub, stdout, stderr)
	}
	switch sub {
	case "plan":
		return runSuitePlan(f, prog, stdout, stderr)
	case "check":
		return runSuiteCheck(f, prog, stdout, stderr)
	case "lock":
		return runSuiteLock(f, prog, stdout, stderr)
	case "apply":
		return runSuiteApply(f, prog, stdout, stderr)
	}
	return usageError(prog, f, fmt.Sprintf("unknown suite subcommand %q: must be plan, check, lock or apply", sub), "suite", stdout, stderr)
}

// suiteContext loads and validates the manifest and resolves the paths the
// suite commands share. It returns the exit code when the gate fails.
type suiteContext struct {
	manifestPath string
	repoRoot     string
	lockPath     string
	manifestHash string
	m            *manifest.Manifest
	warnings     []string
}

func loadSuite(f flags, cmdName string, stdout io.Writer) (*suiteContext, int) {
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure(cmdName, f, res, stdout); code != 0 {
		return nil, code
	}
	ctx := &suiteContext{
		manifestPath: res.ManifestPath,
		repoRoot:     filepath.Dir(res.ManifestPath),
		m:            res.Manifest,
		warnings:     nonNil(res.Warnings),
	}
	if data, err := os.ReadFile(res.ManifestPath); err == nil {
		sum := sha256.Sum256(data)
		ctx.manifestHash = hex.EncodeToString(sum[:])
	}
	ctx.lockPath = f.SuiteLock
	if ctx.lockPath == "" {
		ctx.lockPath = filepath.Join(ctx.repoRoot, suite.FileName)
	}
	return ctx, 0
}

// ---- suite plan -------------------------------------------------------------

type suitePlanData struct {
	ManifestPath string       `json:"manifest_path"`
	LockPath     string       `json:"lock_path"`
	LockExists   bool         `json:"lock_exists"`
	Capabilities []suite.Diff `json:"capabilities"`
	Added        int          `json:"added"`
	Changed      int          `json:"changed"`
	Removed      int          `json:"removed"`
	Unchanged    int          `json:"unchanged"`
	Pending      bool         `json:"pending"`
}

func runSuitePlan(f flags, prog string, stdout, stderr io.Writer) int {
	ctx, code := loadSuite(f, "suite plan", stdout)
	if code != 0 {
		return code
	}
	plan, err := suite.Compute(ctx.m, ctx.repoRoot, ctx.manifestPath, ctx.lockPath)
	if err != nil {
		return suiteLockfileFailure(f, "suite plan", err, stdout)
	}
	data := suitePlanData{
		ManifestPath: ctx.manifestPath,
		LockPath:     ctx.lockPath,
		LockExists:   plan.HasLock,
		Capabilities: plan.Capabilities,
		Added:        plan.Added,
		Changed:      plan.Changed,
		Removed:      plan.Removed,
		Unchanged:    plan.Unchanged,
		Pending:      plan.Pending(),
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "suite plan", OK: true,
			Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	// Text mode: only actionable entries (v3 criterion 1: an untouched repo
	// prints only "+" adds; an applied repo prints nothing, exit 0).
	for _, d := range plan.Capabilities {
		switch d.State {
		case suite.StateAdded:
			fmt.Fprintf(stdout, "+ %s\n", d.ID)
		case suite.StateChanged:
			fmt.Fprintf(stdout, "! %s (changed fields: %s)\n", d.ID, strings.Join(d.Fields, ", "))
		case suite.StateRemoved:
			fmt.Fprintf(stdout, "- %s (no longer declared)\n", d.ID)
		}
	}
	return 0
}

// ---- suite check --------------------------------------------------------------

type suiteCheckData struct {
	ManifestPath string `json:"manifest_path"`
	LockPath     string `json:"lock_path"`
	LockExists   bool   `json:"lock_exists"`
	UpToDate     bool   `json:"up_to_date"`
	Checked      int    `json:"capabilities_checked"`
	Added        int    `json:"added"`
	Changed      int    `json:"changed"`
	Removed      int    `json:"removed"`
	// Capabilities is the additive S3 surface: the same sorted diff rows
	// suite plan serves, carrying each MCP capability's per-tool digests
	// (tools[]) and, on drift, the changed tool ids (tool_changes[]).
	Capabilities []suite.Diff         `json:"capabilities,omitempty"`
	Drift        []manifest.Issue     `json:"drift,omitempty"`
	Verification *verificationSummary `json:"verification,omitempty"` // T40/S11: surfaces verification declarations (not executed, invariant 9)
}

// verificationSummary declares the verification section for suite check surfacing.
// jai_faust does NOT execute these checks — reads never execute (invariant 9).
// Execution belongs to the consumer/harness.
type verificationSummary struct {
	Declared bool `json:"declared"`
	Checks   int  `json:"checks"` // count of declared check commands
}

func runSuiteCheck(f flags, prog string, stdout, stderr io.Writer) int {
	ctx, code := loadSuite(f, "suite check", stdout)
	if code != 0 {
		return code
	}
	plan, err := suite.Compute(ctx.m, ctx.repoRoot, ctx.manifestPath, ctx.lockPath)
	if err != nil {
		return suiteLockfileFailure(f, "suite check", err, stdout)
	}
	data := suiteCheckData{
		ManifestPath: ctx.manifestPath,
		LockPath:     ctx.lockPath,
		LockExists:   plan.HasLock,
		UpToDate:     !plan.Pending(),
		Checked:      len(plan.Capabilities),
		Added:        plan.Added,
		Changed:      plan.Changed,
		Removed:      plan.Removed,
		Capabilities: plan.Capabilities,
	}

	if plan.Pending() {
		// Lock drift (§5.3): exit 2, code lock_drift, every changed
		// capability named with its changed fields.
		drift := make([]manifest.Issue, 0, plan.Added+plan.Changed+plan.Removed)
		if !plan.HasLock {
			drift = append(drift, manifest.Issue{
				Code:    "lock_drift",
				Message: "faust.lock not found; run jai_faust suite lock",
				Field:   ctx.lockPath,
			})
		}
		for _, d := range plan.Capabilities {
			switch d.State {
			case suite.StateAdded:
				drift = append(drift, manifest.Issue{
					Code: "lock_drift", Message: d.ID + " is declared but not locked", Field: d.ID,
				})
			case suite.StateChanged:
				drift = append(drift, manifest.Issue{
					Code: "lock_drift",
					Message: fmt.Sprintf("%s fingerprint differs (changed fields: %s)",
						d.ID, strings.Join(d.Fields, ", ")),
					Field: d.ID,
				})
			case suite.StateRemoved:
				drift = append(drift, manifest.Issue{
					Code: "lock_drift", Message: d.ID + " is locked but no longer declared", Field: d.ID,
				})
			}
		}
		data.Drift = drift
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "suite check", OK: false,
				Data: data, Warnings: ctx.warnings,
				Error: &EnvelopeError{
					Code:       "config_invalid",
					Message:    fmt.Sprintf("lock drift: %d added, %d changed, %d removed", plan.Added, plan.Changed, plan.Removed),
					Path:       ctx.lockPath,
					Retryable:  false,
					Violations: drift,
				},
				Meta: Meta{ExitCode: 2},
				Next: []NextEntry{{
					By: "user", Command: strPtr("jai_faust suite lock"),
					Description: "regenerate faust.lock from the current manifest",
				}},
			})
			return 2
		}
		fmt.Fprintln(stdout, "suite check: LOCK DRIFT")
		for _, d := range drift {
			fmt.Fprintf(stdout, "  lock_drift: %s\n", d.Message)
		}
		fmt.Fprintln(stdout, "run jai_faust suite lock to regenerate faust.lock")
		return 2
	}

	// Grant check (--require-grants): verify all capabilities are granted.
	// Missing grant → exit 5; drift (fingerprint mismatch) → exit 2 grant_drift.
	if f.SuiteRequireGrants {
		if code := checkGrantsForSuite(f, ctx, plan, stdout); code != 0 {
			return code
		}
	}

	// Surface verification declarations (T40/S11): declarative surfacing only.
	// jai_faust does NOT execute verification commands in suite check — reads never
	// execute (invariant 9). Execution belongs to the consumer/harness.
	if ctx.m.Verification != nil {
		data.Verification = &verificationSummary{
			Declared: true,
			Checks:   len(ctx.m.Verification.Checks),
		}
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "suite check", OK: true,
			Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	fmt.Fprintf(stdout, "suite check: OK (%d capabilities locked, up to date)\n", data.Checked)
	return 0
}

// suiteLockfileFailure is exit 2 for a malformed lockfile (config_invalid).
func suiteLockfileFailure(f flags, cmdName string, err error, stdout io.Writer) int {
	msg := "faust.lock is invalid: " + err.Error()
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Data: nil, Warnings: []string{},
			Error: &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:  Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: strPtr("jai_faust suite lock"),
				Description: "regenerate faust.lock from the current manifest",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, msg)
	return 2
}

// ---- suite lock ---------------------------------------------------------------

type suiteLockData struct {
	LockPath     string `json:"lock_path"`
	Changed      bool   `json:"changed"`
	Wrote        bool   `json:"wrote"`
	DryRun       bool   `json:"dry_run"`
	Capabilities int    `json:"capabilities"`
}

func runSuiteLock(f flags, prog string, stdout, stderr io.Writer) int {
	ctx, code := loadSuite(f, "suite lock", stdout)
	if code != 0 {
		return code
	}
	res, err := suite.Lock(ctx.m, ctx.repoRoot, ctx.lockPath, f.DryRun)
	if err != nil {
		return suiteWriteFailure(f, "suite lock", ctx.lockPath, err, stdout)
	}
	data := suiteLockData{
		LockPath:     ctx.lockPath,
		Changed:      res.Changed,
		Wrote:        res.Wrote,
		DryRun:       f.DryRun,
		Capabilities: res.Count,
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "suite lock", OK: true,
			Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	switch {
	case f.DryRun && res.Changed:
		fmt.Fprintf(stdout, "faust.lock: would write (%d capabilities)\n", res.Count)
	case res.Changed:
		fmt.Fprintf(stdout, "faust.lock: WRITTEN (%d capabilities)\n", res.Count)
	default:
		fmt.Fprintln(stdout, "faust.lock: up to date (no write)")
	}
	return 0
}

// suiteWriteFailure is exit 4: the atomic write itself failed. The original
// target stays byte-identical (atomicfs), mirroring the mutation commands.
func suiteWriteFailure(f flags, cmdName, path string, err error, stdout io.Writer) int {
	msg := fmt.Sprintf("cannot write %s: %v", path, err)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Data: nil, Warnings: []string{},
			Error: &EnvelopeError{Code: "external_failure", Message: msg, Path: path, Retryable: false},
			Meta:  Meta{ExitCode: 4},
			Next: []NextEntry{{
				By: "user", Command: nil,
				Description: "fix the filesystem error, then re-run the command",
			}},
		})
		return 4
	}
	fmt.Fprintln(stdout, filepath.Base(path)+": WRITE FAILED")
	fmt.Fprintln(stdout, err)
	return 4
}

// ---- suite apply ---------------------------------------------------------------

type suiteApplyData struct {
	ManifestPath   string `json:"manifest_path"`
	LockPath       string `json:"lock_path"`
	ResolutionPath string `json:"resolution_path"`
	Changed        bool   `json:"changed"`
	Wrote          bool   `json:"wrote"`
	DryRun         bool   `json:"dry_run"`
	Capabilities   int    `json:"capabilities"`
}

func runSuiteApply(f flags, prog string, stdout, stderr io.Writer) int {
	ctx, code := loadSuite(f, "suite apply", stdout)
	if code != 0 {
		return code
	}
	if !f.SuiteYes && !f.DryRun {
		return usageError(prog, f, "suite apply requires --yes (or --dry-run to preview)", "suite apply", stdout, stderr)
	}
	stateDir := f.State
	if stateDir == "" {
		stateDir = index.StateDir()
	}
	res, err := suite.Apply(ctx.m, ctx.repoRoot, ctx.lockPath, stateDir, ctx.manifestHash, f.SuiteYes, f.DryRun)
	if err != nil {
		var ae *suite.ApplyError
		if errors.As(err, &ae) {
			if ae.Exit == 1 {
				return usageError(prog, f, ae.Msg, "suite apply", stdout, stderr)
			}
			return suiteApplyRefusal(f, ctx, ae, stdout)
		}
		return suiteWriteFailure(f, "suite apply", ctx.lockPath, err, stdout)
	}
	data := suiteApplyData{
		ManifestPath:   ctx.manifestPath,
		LockPath:       ctx.lockPath,
		ResolutionPath: res.ResolutionPath,
		Changed:        res.Changed,
		Wrote:          res.Wrote,
		DryRun:         f.DryRun,
		Capabilities:   res.Count,
	}
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "suite apply", OK: true,
			Data: data, Warnings: ctx.warnings, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return 0
	}
	switch {
	case f.DryRun && res.Changed:
		fmt.Fprintf(stdout, "suite apply: would record %d resolutions (no execution)\n", res.Count)
	case res.Changed:
		fmt.Fprintf(stdout, "suite apply: %d resolutions recorded (no execution)\n", res.Count)
	default:
		fmt.Fprintln(stdout, "suite apply: already applied (no write)")
	}
	return 0
}

// suiteApplyRefusal is exit 2: the plan does not exist or is stale (§5.3:
// "suite apply refuses until suite lock").
func suiteApplyRefusal(f flags, ctx *suiteContext, ae *suite.ApplyError, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "suite apply", OK: false,
			Data: nil, Warnings: ctx.warnings,
			Error: &EnvelopeError{
				Code: "config_invalid", Message: ae.Msg, Path: ctx.lockPath, Retryable: false,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By: "user", Command: strPtr("jai_faust suite lock"),
				Description: "regenerate faust.lock from the current manifest, then apply",
			}},
		})
		return 2
	}
	fmt.Fprintln(stdout, ae.Msg)
	return 2
}

// checkGrantsForSuite verifies all declared capabilities are granted.
// Missing grant → exit 5; drift (grant fingerprint ≠ capability fingerprint) → exit 2 grant_drift.
// An unusable grants file (mode other than 0600, unparseable content or
// expires_at, unreadable path) is a hard config_invalid (exit 2) at load
// (SPEC §5.1, v4 criterion 4): it is never collapsed into exit 5.
func checkGrantsForSuite(f flags, ctx *suiteContext, plan *suite.Plan, stdout io.Writer) int {
	caps := suite.Resolve(ctx.m, ctx.repoRoot)

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		// SPEC §5.1: wrong mode, unparseable grants/expires_at and any other
		// read failure are named config_invalid (exit 2), classified through
		// the same helpers the other grant consumers use. A missing file is
		// not an error here (Load returns nil): the capability verdict below
		// reports exit 5 capability_not_granted (SPEC §5.4).
		if code, handled := mcpGrantsLoadError(f, "suite check", err, stdout); handled {
			return code
		}
		return grantLoadError(f, "suite check", err, stdout)
	}

	// Check each capability: if fingerprint not granted, it's missing. An
	// expired grant is not granted (T8/S7): it reports the named grant_expired
	// refusal instead of being silently missing. S3: a missing grant whose
	// declared MCP tool digests drifted names the changed tool ids by id.
	type missingGrant struct {
		id           string
		fingerprint  string
		changedTools []string
	}
	var missing []missingGrant
	var expired []expiredGrantItem
	for _, cap := range caps {
		if !store.IsGranted(cap.Fingerprint) {
			if store.State(cap.Fingerprint) == grant.GrantExpired {
				expired = append(expired, expiredGrantItem{id: cap.ID, fingerprint: cap.Fingerprint, expiresAt: store.Expiry(cap.Fingerprint)})
			} else {
				missing = append(missing, missingGrant{
					id:           cap.ID,
					fingerprint:  cap.Fingerprint,
					changedTools: store.StaleToolChanges(ctx.repoRoot, cap.Type, cap.Name, cap.Fingerprint, cap.Doc),
				})
			}
		}
	}

	if len(expired) > 0 {
		return grantExpiredExit(f, "suite check", expired, stdout)
	}

	if len(missing) > 0 {
		parts := make([]string, 0, len(missing))
		for _, m := range missing {
			if len(m.changedTools) > 0 {
				parts = append(parts, fmt.Sprintf("%s (changed tools: %s)", m.id, strings.Join(m.changedTools, ", ")))
			} else {
				parts = append(parts, m.id)
			}
		}
		msg := fmt.Sprintf("ungranted capability(s): %s", strings.Join(parts, ", "))
		// S28.1: ask-the-human entry — capability named, no runnable command;
		// a refusal must not hand the agent a grant it was just refused.
		next := make([]NextEntry, 0, len(missing))
		for _, m := range missing {
			desc := "a human has to grant " + m.id + " on this machine before `jai_faust suite check --require-grants` can pass"
			if len(m.changedTools) > 0 {
				desc += " (changed tools: " + strings.Join(m.changedTools, ", ") + ")"
			}
			next = append(next, NextEntry{By: "user", Command: nil, Description: desc})
		}
		if f.JSON {
			// S3 additive refusal details only when a declared tool digest
			// drifted: a refusal with no tool change stays byte-identical to
			// its pre-S3 shape.
			hasChangedTools := false
			for _, m := range missing {
				if len(m.changedTools) > 0 {
					hasChangedTools = true
					break
				}
			}
			var details map[string]any
			if hasChangedTools {
				details = map[string]any{}
				if len(missing) == 1 {
					details["fingerprint"] = missing[0].fingerprint
					details["changed_tools"] = missing[0].changedTools
				} else {
					rows := make([]map[string]any, 0, len(missing))
					for _, m := range missing {
						row := map[string]any{"id": m.id, "fingerprint": m.fingerprint}
						if len(m.changedTools) > 0 {
							row["changed_tools"] = m.changedTools
						}
						rows = append(rows, row)
					}
					details["ungranted"] = rows
				}
			}
			data := suiteCheckData{
				ManifestPath: ctx.manifestPath,
				LockPath:     ctx.lockPath,
				UpToDate:     true,
				Checked:      len(caps),
				Capabilities: planCapabilities(plan),
			}
			writeJSON(stdout, Envelope{
				Schema: "faust/v1", Command: "suite check", OK: false,
				Data:     data,
				Warnings: ctx.warnings,
				Error: &EnvelopeError{
					Code: "capability_not_granted", Message: msg, Retryable: false, Details: details,
				},
				Meta: Meta{ExitCode: 5},
				Next: next,
			})
		} else {
			fmt.Fprintf(stdout, "suite check: ungranted: %s\n", msg)
		}
		return 5
	}

	return 0
}

// planCapabilities returns the plan diff rows when a plan is available, so a
// grant refusal carries the same additive per-tool digests plan/check serve.
func planCapabilities(plan *suite.Plan) []suite.Diff {
	if plan == nil {
		return nil
	}
	return plan.Capabilities
}
