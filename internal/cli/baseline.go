package cli

// baseline / delta: failure attribution (SPEC §4.3 rows, §4.5 replay; T62,
// S14-S22).
//
// The problem these two commands answer is "is this failure mine?", and they
// answer it without adding any surface the repository author must maintain
// (S14, S16): the check set is what faust.yml already declares
// (verification.checks[] and commands.*), measured under the identity
// (sha, tree_hash, diff_hash, dirty) (S17) and recorded in the state dir, never
// in the repository (S20).
//
// Shapes:
//   - faust baseline  measures and records the current identity.
//   - faust delta     attributes the current identity against the recorded
//                     baseline; with no recorded baseline it registers one and
//                     exits 3 naming the command to repeat, so the short path
//                     is one invocation (S14, S19).
//
// Both are idempotent in the sense of S20: the same identity replays the
// recorded run, executes nothing and rewrites nothing.
//
// Exit codes (S19, within the six of SPEC §4.4 — no new code, no renumbering):
//   - 0 only when every declared check was measured and passed;
//   - 4 for a failing check, an unmeasured check (timeout, spawn error,
//     unreadable result) or an incomparable identity;
//   - 3 when delta registered a baseline and there was none to compare;
//   - 2 for an invalid manifest;
//   - 5 without a grant, with nothing executed.
//
// The grant gate reuses the existing capability/grant path that `up` uses
// (S21) and covers every declared capability, including the one that makes
// this feature safe: the resolved declared check set is a capability of its own
// (`checks/declared`, S24). A repository that declares checks and no other
// capability therefore needs a grant too — a cloned faust.yml that runs
// arbitrary shell with no consent is exactly what this product refuses. No new
// grant file, no new key and no new ceremony: the message names
// `faust grant --all`, which is the existing command that grants those
// fingerprints.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Javi3Code/faust/internal/baseline"
	"github.com/Javi3Code/faust/internal/grant"
	"github.com/Javi3Code/faust/internal/index"
	"github.com/Javi3Code/faust/internal/manifest"
	"github.com/Javi3Code/faust/internal/suite"
)

// baselineStatusPlanned is the status of a check under --dry-run: it was
// enumerated and printed, and nothing ran (S22).
const baselineStatusPlanned = "planned"

// ── data shapes (faust/v1 data member) ────────────────────────────────────

type baselineCheckData struct {
	Name         string   `json:"name"`
	Kind         string   `json:"kind"`
	Cmd          string   `json:"cmd"`
	Cwd          string   `json:"cwd"`
	EnvKeys      []string `json:"env_keys"`
	TimeoutS     int      `json:"timeout_s"`
	StdinMode    string   `json:"stdin_mode,omitempty"`
	Status       string   `json:"status"`
	Measured     bool     `json:"measured"`
	ExitCode     int      `json:"exit_code"`
	OutputDigest string   `json:"output_digest,omitempty"`
	DurationMS   int64    `json:"duration_ms"`
	Detail       string   `json:"detail,omitempty"`
}

type baselineData struct {
	Path        string              `json:"path"`
	StatePath   string              `json:"state_path"`
	Short       string              `json:"short"`
	Identity    baseline.Identity   `json:"identity"`
	Ref         string              `json:"ref,omitempty"`
	DryRun      bool                `json:"dry_run"`
	Replayed    bool                `json:"replayed"`
	Recorded    bool                `json:"recorded"`
	Checks      []baselineCheckData `json:"checks"`
	Measured    int                 `json:"measured"`
	Passed      int                 `json:"passed"`
	Failed      int                 `json:"failed"`
	NotMeasured int                 `json:"not_measured"`
}

type deltaCheckData struct {
	Name string `json:"name"`
	Cmd  string `json:"cmd"`
	// Cwd and EnvKeys are filled for --dry-run entries only: they are what a
	// dry run prints (S22), and env values are never printed, only keys.
	Cwd     string   `json:"cwd,omitempty"`
	EnvKeys []string `json:"env_keys,omitempty"`
	// Attribution is empty when nothing was compared: the registration path
	// (exit 3) reports what the new baseline measured without naming a verdict.
	Attribution  string `json:"attribution,omitempty"`
	Measured     bool   `json:"measured"`
	BaseStatus   string `json:"base_status,omitempty"`
	HeadStatus   string `json:"head_status,omitempty"`
	BaseExitCode int    `json:"base_exit_code"`
	HeadExitCode int    `json:"head_exit_code"`
	BaseDigest   string `json:"base_output_digest,omitempty"`
	HeadDigest   string `json:"head_output_digest,omitempty"`
	Detail       string `json:"detail,omitempty"`
}

type deltaData struct {
	Path         string             `json:"path"`
	StatePath    string             `json:"state_path"`
	Short        string             `json:"short"`
	Identity     baseline.Identity  `json:"identity"`
	BaseIdentity *baseline.Identity `json:"base_identity"`
	Ref          string             `json:"ref,omitempty"`
	DryRun       bool               `json:"dry_run"`
	Replayed     bool               `json:"replayed"`
	Registered   bool               `json:"registered"`
	Checks       []deltaCheckData   `json:"checks"`
	Counts       map[string]int     `json:"counts"`
}

// ── shared context ────────────────────────────────────────────────────────

// attributionCtx is everything both commands resolve before measuring.
type attributionCtx struct {
	cmdName  string
	path     string
	repoRoot string
	m        *manifest.Manifest
	stateDir string
	store    *baseline.Store
	checks   []baseline.Check
	identity baseline.Identity
	warnings []string
}

// loadAttribution validates the manifest, resolves the state dir, enumerates
// the declared checks and computes the identity. It returns the exit code when
// the command must stop there (2 invalid manifest, 3 missing manifest, 4
// unreadable state).
func loadAttribution(cmdName string, f flags, stdout io.Writer) (*attributionCtx, int) {
	ctx, m, code := loadMutation(f, cmdName, stdout)
	if code != 0 {
		return nil, code
	}
	stateDir := f.State
	if stateDir == "" {
		stateDir = index.StateDir()
	}
	store, warns, err := baseline.Open(stateDir, ctx.repoRoot, m.Short)
	if err != nil {
		return nil, attributionStateFailure(f, cmdName, err, stdout)
	}
	return &attributionCtx{
		cmdName:  cmdName,
		path:     ctx.mp,
		repoRoot: ctx.repoRoot,
		m:        m,
		stateDir: stateDir,
		store:    store,
		checks:   baseline.Filter(baseline.Enumerate(m, ctx.repoRoot), f.BtOnly),
		warnings: warns,
	}, 0
}

// computeIdentity fills ctx.identity, or reports the S17 verdict: identity is
// incomparable, nothing is measured, and the exit code is never 0.
func (c *attributionCtx) computeIdentity(f flags, stdout io.Writer) int {
	id, err := baseline.ComputeIdentity(c.repoRoot, f.BtRef)
	if err != nil {
		return attributionIncomparable(f, c.cmdName, err, c.checks, stdout)
	}
	c.identity = id
	return 0
}

// ── faust baseline ────────────────────────────────────────────────────────

func runBaseline(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) > 1 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), "baseline", stdout, stderr)
	}
	ctx, code := loadAttribution("baseline", f, stdout)
	if code != 0 {
		return code
	}
	if code := ctx.computeIdentity(f, stdout); code != 0 {
		return code
	}

	data := baselineData{
		Path:      ctx.path,
		StatePath: ctx.store.Path(),
		Short:     ctx.m.Short,
		Identity:  ctx.identity,
		Ref:       f.BtRef,
		Checks:    []baselineCheckData{},
	}

	// S20 replay: the same identity returns the recorded run, executes
	// nothing and rewrites nothing.
	if entry := ctx.store.Find(ctx.identity); entry != nil {
		data.Replayed = true
		data.Checks = baselineChecksFromRecords(ctx.checks, entry.Checks)
		countBaseline(&data)
		// S19: a replay reports the recorded verdict, and a recorded failure is
		// still a failure — never green because it did not run again.
		code, msg := baselineVerdict(&data)
		return writeBaselineResult(f, data, ctx.warnings, code, msg, stdout)
	}

	// S22 dry run: print each check (cmd, cwd, env keys) and execute nothing.
	// It needs no grant: nothing runs.
	if f.DryRun {
		data.DryRun = true
		for _, c := range ctx.checks {
			data.Checks = append(data.Checks, baselineCheckData{
				Name: c.Name, Kind: string(c.Kind), Cmd: c.Cmd, Cwd: c.Cwd,
				EnvKeys: nonNilKeys(c.EnvKeys), TimeoutS: c.TimeoutS, StdinMode: c.StdinMode,
				Status: baselineStatusPlanned, Measured: false, ExitCode: -1,
				Detail: c.CwdError,
			})
		}
		if len(ctx.checks) == 0 {
			ctx.warnings = append(ctx.warnings, "faust.yml declares no checks (verification.checks[] and commands.* are empty)")
		}
		return writeBaselineResult(f, data, ctx.warnings, 0, "", stdout)
	}

	if len(ctx.checks) == 0 {
		// Nothing was declared, so nothing can be green: the record stays
		// untouched and the exit code says "nothing failed" because nothing
		// was ever asked for.
		ctx.warnings = append(ctx.warnings, "faust.yml declares no checks (verification.checks[] and commands.* are empty)")
		return writeBaselineResult(f, data, ctx.warnings, 0, "", stdout)
	}

	// S21: a grant is required before anything declared runs.
	if code := checkExecutionGrants(f, "baseline", ctx, stdout); code != 0 {
		return code
	}

	records := baseline.Measure(ctx.checks)
	entry := baseline.Entry{
		Identity:   ctx.identity,
		RecordedAt: time.Now().UTC().Format(time.RFC3339),
		Checks:     records,
	}
	if _, err := ctx.store.Put(entry); err != nil {
		return attributionStateFailure(f, "baseline", err, stdout)
	}
	data.Recorded = true
	data.Checks = baselineChecksFromRecords(ctx.checks, records)
	countBaseline(&data)

	code, msg := baselineVerdict(&data)
	return writeBaselineResult(f, data, ctx.warnings, code, msg, stdout)
}

// ── faust delta ───────────────────────────────────────────────────────────

func runDelta(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) > 1 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), "delta", stdout, stderr)
	}
	ctx, code := loadAttribution("delta", f, stdout)
	if code != 0 {
		return code
	}
	if code := ctx.computeIdentity(f, stdout); code != 0 {
		return code
	}

	data := deltaData{
		Path:      ctx.path,
		StatePath: ctx.store.Path(),
		Short:     ctx.m.Short,
		Identity:  ctx.identity,
		Ref:       f.BtRef,
		Checks:    []deltaCheckData{},
		Counts:    map[string]int{},
	}

	// S20 replay: a recorded head run is not re-executed. A recorded base run
	// is the comparison anchor; without one, the most recent measurement of
	// the same commit stands in (S17's dirty-first-invocation case).
	head := ctx.store.Find(ctx.identity)
	base := ctx.store.ResolveBase(ctx.identity)
	if base == nil {
		base = head
	}

	if f.DryRun {
		data.DryRun = true
		if base != nil {
			baseIdentity := base.Identity
			data.BaseIdentity = &baseIdentity
		}
		for _, c := range ctx.checks {
			data.Checks = append(data.Checks, deltaCheckData{
				Name: c.Name, Cmd: c.Cmd, Cwd: c.Cwd, EnvKeys: nonNilKeys(c.EnvKeys),
				Attribution: baselineStatusPlanned,
				Measured:    false, BaseExitCode: -1, HeadExitCode: -1,
				Detail: c.CwdError,
			})
		}
		if len(ctx.checks) == 0 {
			ctx.warnings = append(ctx.warnings, "faust.yml declares no checks (verification.checks[] and commands.* are empty)")
		}
		return writeDeltaResult(f, data, ctx.warnings, 0, "", stdout)
	}

	if base == nil {
		// No recorded baseline at all: register one and tell the human which
		// command to repeat, so the short path stays one invocation (S19).
		if len(ctx.checks) == 0 {
			ctx.warnings = append(ctx.warnings, "faust.yml declares no checks (verification.checks[] and commands.* are empty)")
			return writeDeltaResult(f, data, ctx.warnings, 0, "", stdout)
		}
		if code := checkExecutionGrants(f, "delta", ctx, stdout); code != 0 {
			return code
		}
		records := baseline.Measure(ctx.checks)
		entry := baseline.Entry{
			Identity:   ctx.identity,
			RecordedAt: time.Now().UTC().Format(time.RFC3339),
			Checks:     records,
		}
		if _, err := ctx.store.Put(entry); err != nil {
			return attributionStateFailure(f, "delta", err, stdout)
		}
		data.Registered = true
		data.Checks = deltaChecksRegistered(ctx.checks, records)
		msg := fmt.Sprintf("no baseline recorded for this identity (%s); registered it now with %d check(s). Re-run `faust delta` to compare against it",
			ctx.identity.Short(), len(records))
		return writeDeltaResult(f, data, ctx.warnings, 3, msg, stdout)
	}

	if head == nil {
		// The head run has not been measured for this identity yet; it must
		// run, so it needs the grant (S21) and it is recorded so a repeat
		// replays instead of executing.
		if len(ctx.checks) == 0 {
			// Nothing declared: classify against the base declarations (they
			// may have been removed since), which is all truth allows.
			return classifyAndWrite(f, ctx, data, base, baseline.Entry{Identity: ctx.identity}, stdout)
		}
		if code := checkExecutionGrants(f, "delta", ctx, stdout); code != 0 {
			return code
		}
		records := baseline.Measure(ctx.checks)
		entry := baseline.Entry{
			Identity:   ctx.identity,
			RecordedAt: time.Now().UTC().Format(time.RFC3339),
			Checks:     records,
		}
		if _, err := ctx.store.Put(entry); err != nil {
			return attributionStateFailure(f, "delta", err, stdout)
		}
		head = &entry
	} else {
		data.Replayed = true
	}

	return classifyAndWrite(f, ctx, data, base, *head, stdout)
}

// classifyAndWrite runs the S18 classification and maps it to the exit code
// (S19: anything not measured or not clean is 4).
func classifyAndWrite(f flags, ctx *attributionCtx, data deltaData, base *baseline.Entry, head baseline.Entry, stdout io.Writer) int {
	baseIdentity := base.Identity
	data.BaseIdentity = &baseIdentity

	verdicts := baseline.Classify(ctx.checks, *base, head)
	code := 0
	for _, v := range verdicts {
		entry := deltaCheckData{
			Name: v.Name, Cmd: v.Cmd,
			Attribution: v.Attribution, Measured: v.Measured,
			BaseExitCode: -1, HeadExitCode: -1, Detail: v.Detail,
		}
		if v.Base != nil {
			entry.BaseStatus = v.Base.Status
			entry.BaseExitCode = v.Base.ExitCode
			entry.BaseDigest = v.Base.OutputDigest
		}
		if v.Head != nil {
			entry.HeadStatus = v.Head.Status
			entry.HeadExitCode = v.Head.ExitCode
			entry.HeadDigest = v.Head.OutputDigest
		}
		data.Checks = append(data.Checks, entry)
		data.Counts[v.Attribution]++

		// Requirement 4 / S18: a check that was not measured in head is never
		// newly_failing and never green; Classify already guarantees it, and
		// the exit code follows the verdict.
		if baseline.Failing(v.Attribution) {
			code = 4
		}
		if v.Head != nil && v.Head.Status == baseline.StatusFailed {
			code = 4
		}
	}

	msg := ""
	if code != 0 {
		msg = fmt.Sprintf("%d of %d declared check(s) are not clean against the recorded baseline", failingCount(data.Counts), len(data.Checks))
	}
	return writeDeltaResult(f, data, ctx.warnings, code, msg, stdout)
}

func failingCount(counts map[string]int) int {
	total := 0
	for attribution, n := range counts {
		if baseline.Failing(attribution) {
			total += n
		}
	}
	return total
}

// ── the grant gate (S21) ──────────────────────────────────────────────────

// checkExecutionGrants refuses to run anything declared before the machine has
// granted what the manifest declares, exactly the way `up` gates a service:
// the resolved capability fingerprints are compared against the grant store,
// and the message names the existing command that grants them.
//
// The declared check set is one of those capabilities, always (S24): a previous
// reading of S21 required a grant only in repositories that declared some other
// capability, which left a cloned faust.yml free to execute its `commands.*`
// and `verification.checks[]` with no consent at all. Now a check set cannot be
// resolved without yielding `checks/declared`, so any run that would execute a
// check needs that fingerprint in the grant store. Fingerprints are hashes of
// the resolved set, so changing one byte of one check yields a different
// fingerprint and therefore exit 5 with nothing executed until a human grants
// again.
func checkExecutionGrants(f flags, cmdName string, ctx *attributionCtx, stdout io.Writer) int {
	caps := suite.Resolve(ctx.m, ctx.repoRoot)
	if len(caps) == 0 {
		// Unreachable on a path that executes: a non-empty check set always
		// resolves the checks/declared capability. Kept as a safety net for a
		// manifest that declares neither checks nor anything else.
		return 0
	}
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		var modeErr *grant.ErrGrantsMode
		if errors.As(err, &modeErr) {
			msg := err.Error() + "; grants file mode must be 0600"
			if f.JSON {
				writeJSON(stdout, Envelope{
					Schema: "faust/v1", Command: cmdName, OK: false,
					Warnings: nonNil(ctx.warnings), Data: nil,
					Error: &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
					Meta:  Meta{ExitCode: 2}, Next: []NextEntry{},
				})
			} else {
				fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
			}
			return 2
		}
		// Any other load problem (missing file included) means no grants.
	}

	var ungranted []string
	for _, cap := range caps {
		if store.IsGranted(cap.Fingerprint) {
			continue
		}
		label := cap.ID + " (" + cap.Fingerprint
		if cap.ID == baseline.CheckSetID {
			label += fmt.Sprintf(", the declared check set: %d command(s) this run would execute", len(ctx.checks))
		}
		ungranted = append(ungranted, label+")")
	}
	if len(ungranted) == 0 {
		return 0
	}

	msg := fmt.Sprintf("nothing was executed: %d declared check(s) would run commands, but these declared capabilities of this repository are not granted: %s; run `faust grant --all` to grant them",
		len(ctx.checks), strings.Join(ungranted, ", "))
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: nonNil(ctx.warnings), Data: nil,
			Error: &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false},
			Meta:  Meta{ExitCode: 5},
			Next: []NextEntry{{
				By:          "user",
				Command:     strPtr("faust grant --all"),
				Description: "grant the declared capabilities of this repository, then re-run " + cmdName,
			}},
		})
		return 5
	}
	fmt.Fprintf(stdout, "%s: capability_not_granted: nothing was executed: %d declared check(s) would run commands, but these declared capabilities of this repository are not granted: %s\n",
		cmdName, len(ctx.checks), strings.Join(ungranted, ", "))
	fmt.Fprintf(stdout, "run `faust grant --all` once to grant them, then re-run `faust %s`\n", cmdName)
	return 5
}

// ── failure envelopes ─────────────────────────────────────────────────────

// attributionIncomparable is the S17 verdict: git is unavailable or the
// identity cannot be computed, so nothing was measured and the exit is 4.
func attributionIncomparable(f flags, cmdName string, err error, checks []baseline.Check, stdout io.Writer) int {
	msg := err.Error()
	if f.JSON {
		data := map[string]any{
			"identity": nil,
			"checks":   []map[string]any{},
			"measured": 0,
		}
		verdicts := baseline.AllIncomparable(checks, msg)
		items := make([]map[string]any, 0, len(verdicts))
		for _, v := range verdicts {
			items = append(items, map[string]any{
				"name": v.Name, "cmd": v.Cmd,
				"attribution": v.Attribution, "measured": false, "detail": v.Detail,
			})
		}
		data["checks"] = items
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{}, Data: data,
			Error: &EnvelopeError{Code: "external_failure", Message: msg, Retryable: false},
			Meta:  Meta{ExitCode: 4},
			Next: []NextEntry{{
				By:          "agent",
				Command:     nil,
				Description: "an identity needs git and a commit; nothing was measured and the verdict is incomparable",
			}},
		})
		return 4
	}
	fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
	return 4
}

// attributionStateFailure is exit 4: the state record could not be read or
// written. The record is deletable state, so the message names it.
func attributionStateFailure(f flags, cmdName string, err error, stdout io.Writer) int {
	msg := err.Error()
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{}, Data: nil,
			Error: &EnvelopeError{Code: "external_failure", Message: msg, Retryable: true},
			Meta:  Meta{ExitCode: 4},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "the baseline record is deletable state: fix the filesystem error (or delete the record) and re-run",
			}},
		})
		return 4
	}
	fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
	return 4
}

// ── rendering ─────────────────────────────────────────────────────────────

func writeBaselineResult(f flags, data baselineData, warnings []string, code int, msg string, stdout io.Writer) int {
	if f.JSON {
		var envErr *EnvelopeError
		if code != 0 {
			envErr = &EnvelopeError{Code: "external_failure", Message: msg, Retryable: true}
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "baseline", OK: code == 0,
			Data: data, Warnings: nonNil(warnings), Error: envErr,
			Meta: Meta{ExitCode: code}, Next: baselineNext(code),
		})
		return code
	}
	for _, c := range data.Checks {
		fmt.Fprintln(stdout, baselineCheckLine(c))
	}
	if len(data.Checks) == 0 && len(warnings) > 0 {
		fmt.Fprintln(stdout, "baseline: "+warnings[len(warnings)-1])
	}
	for _, w := range warnings {
		if len(data.Checks) == 0 && w == warnings[len(warnings)-1] {
			continue
		}
		fmt.Fprintf(stdout, "warning: %s\n", w)
	}
	return code
}

func baselineCheckLine(c baselineCheckData) string {
	if c.Status == baselineStatusPlanned {
		return fmt.Sprintf("%s: would run %q in %s (env: %s)", c.Name, c.Cmd, c.Cwd, envKeysString(c.EnvKeys))
	}
	if c.Status == baseline.StatusNotMeasured {
		detail := c.Detail
		if detail == "" {
			detail = "not measured"
		}
		return fmt.Sprintf("%s: not_measured (%s)", c.Name, detail)
	}
	return fmt.Sprintf("%s: %s (exit %d)", c.Name, c.Status, c.ExitCode)
}

func writeDeltaResult(f flags, data deltaData, warnings []string, code int, msg string, stdout io.Writer) int {
	if f.JSON {
		var envErr *EnvelopeError
		switch code {
		case 3:
			envErr = &EnvelopeError{Code: "not_found", Message: msg, Retryable: false}
		case 4:
			envErr = &EnvelopeError{Code: "external_failure", Message: msg, Retryable: true}
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "delta", OK: code == 0,
			Data: data, Warnings: nonNil(warnings), Error: envErr,
			Meta: Meta{ExitCode: code}, Next: deltaNext(code),
		})
		return code
	}
	for _, c := range data.Checks {
		fmt.Fprintln(stdout, deltaCheckLine(c))
	}
	if len(data.Checks) == 0 && len(warnings) > 0 {
		fmt.Fprintln(stdout, "delta: "+warnings[len(warnings)-1])
	}
	// Text mode stays one short line per check (S14): the exit code carries the
	// verdict and the per-check line names the attribution. The one exception is
	// the registration result (exit 3), which is not a per-check verdict and must
	// name the command to repeat (S19).
	if code == 3 && msg != "" {
		fmt.Fprintln(stdout, msg)
	}
	return code
}

func deltaCheckLine(c deltaCheckData) string {
	switch {
	case c.Attribution == "":
		// Registration path: this run became the baseline; nothing was compared.
		line := fmt.Sprintf("%s: registered (%s", c.Name, orNotMeasured(c.HeadStatus))
		if c.HeadExitCode >= 0 {
			line += fmt.Sprintf(", exit %d", c.HeadExitCode)
		}
		return line + ")"
	}
	switch c.Attribution {
	case baselineStatusPlanned:
		return fmt.Sprintf("%s: would run %q in %s (env: %s)", c.Name, c.Cmd, c.Cwd, envKeysString(c.EnvKeys))
	case baseline.Passed:
		return fmt.Sprintf("%s: passed (exit %d)", c.Name, c.HeadExitCode)
	case baseline.NewlyFailing:
		return fmt.Sprintf("%s: newly_failing (base passed, head exit %d)", c.Name, c.HeadExitCode)
	case baseline.StillFailingSameOutput:
		return fmt.Sprintf("%s: still_failing_same_output (exit %d, unchanged output)", c.Name, c.HeadExitCode)
	case baseline.StillFailingChangedOutput:
		return fmt.Sprintf("%s: still_failing_changed_output (exit %d, output changed)", c.Name, c.HeadExitCode)
	case baseline.Fixed:
		return fmt.Sprintf("%s: fixed (base exit %d, head passes)", c.Name, c.BaseExitCode)
	case baseline.NotMeasured:
		detail := c.Detail
		if detail == "" {
			detail = "not measured"
		}
		return fmt.Sprintf("%s: not_measured (%s)", c.Name, detail)
	case baseline.Incomparable:
		detail := c.Detail
		if detail == "" {
			detail = "the two runs cannot be compared"
		}
		return fmt.Sprintf("%s: incomparable (%s)", c.Name, detail)
	}
	return fmt.Sprintf("%s: %s", c.Name, c.Attribution)
}

func orNotMeasured(status string) string {
	if status == "" {
		return "not_measured"
	}
	return status
}

func baselineNext(code int) []NextEntry {
	switch code {
	case 4:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("faust baseline --json"),
			Description: "the failed run is recorded; re-run baseline once the checks pass to record a green baseline",
		}}
	}
	return []NextEntry{}
}

func deltaNext(code int) []NextEntry {
	switch code {
	case 3:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("faust delta"),
			Description: "a baseline is now recorded for this identity; repeat delta to classify against it",
		}}
	case 4:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("faust delta --json"),
			Description: "re-run delta after the next edit to see whether the failure moved",
		}}
	}
	return []NextEntry{}
}

// ── mapping helpers ───────────────────────────────────────────────────────

// baselineChecksFromRecords renders the declared checks with their measured
// records. A declared check without a record is reported as not_measured.
func baselineChecksFromRecords(checks []baseline.Check, records []baseline.CheckRecord) []baselineCheckData {
	byName := make(map[string]baseline.CheckRecord, len(records))
	for _, r := range records {
		byName[r.Name] = r
	}
	out := make([]baselineCheckData, 0, len(checks))
	for _, c := range checks {
		d := baselineCheckData{
			Name: c.Name, Kind: string(c.Kind), Cmd: c.Cmd, Cwd: c.Cwd,
			EnvKeys: nonNilKeys(c.EnvKeys), TimeoutS: c.TimeoutS, StdinMode: c.StdinMode,
			Status: baseline.StatusNotMeasured, Measured: false, ExitCode: -1,
			Detail: "not measured in the recorded run",
		}
		if r, ok := byName[c.Name]; ok {
			d.Cmd = r.Cmd
			d.Status = r.Status
			d.ExitCode = r.ExitCode
			d.OutputDigest = r.OutputDigest
			d.DurationMS = r.DurationMS
			d.Detail = r.Detail
			d.Measured = r.Measured()
		}
		out = append(out, d)
	}
	return out
}

// deltaChecksRegistered renders the run that just became the baseline: there
// is nothing to compare against yet, so every check reports what it measured.
func deltaChecksRegistered(checks []baseline.Check, records []baseline.CheckRecord) []deltaCheckData {
	byName := make(map[string]baseline.CheckRecord, len(records))
	for _, r := range records {
		byName[r.Name] = r
	}
	out := make([]deltaCheckData, 0, len(checks))
	for _, c := range checks {
		d := deltaCheckData{Name: c.Name, Cmd: c.Cmd,
			Measured: false, BaseExitCode: -1, HeadExitCode: -1}
		if r, ok := byName[c.Name]; ok {
			d.HeadStatus = r.Status
			d.HeadExitCode = r.ExitCode
			d.HeadDigest = r.OutputDigest
			d.Measured = r.Measured()
			d.Detail = r.Detail
		}
		out = append(out, d)
	}
	return out
}

// baselineVerdict maps the measured statuses to the S19 exit code: 0 only when
// every declared check was measured and passed.
func baselineVerdict(data *baselineData) (int, string) {
	if data.Failed > 0 || data.NotMeasured > 0 {
		return 4, fmt.Sprintf("%d of %d declared check(s) failed or could not be measured",
			data.Failed+data.NotMeasured, len(data.Checks))
	}
	return 0, ""
}

func countBaseline(data *baselineData) {
	data.Measured, data.Passed, data.Failed, data.NotMeasured = 0, 0, 0, 0
	for _, c := range data.Checks {
		switch c.Status {
		case baseline.StatusPassed:
			data.Measured++
			data.Passed++
		case baseline.StatusFailed:
			data.Measured++
			data.Failed++
		default:
			data.NotMeasured++
		}
	}
}

func nonNilKeys(keys []string) []string {
	if keys == nil {
		return []string{}
	}
	return keys
}

// envKeysString renders env keys for the text modes. Values are never printed:
// a declared env value may be a secret.
func envKeysString(keys []string) string {
	if len(keys) == 0 {
		return "none"
	}
	return strings.Join(keys, ", ")
}
