package cli

// baseline / delta: failure attribution (SPEC §4.3 rows, §4.5 replay; T62,
// S14-S22, S25).
//
// The problem these two commands answer is "is this failure mine?", and they
// answer it without adding any surface the repository author must maintain
// (S14, S16): the check set is what jai_faust.yml already declares
// (verification.checks[] and commands.*), measured under the identity
// (sha, tree_hash, diff_hash, dirty) (S17) — or, where no git commit resolves,
// under the content identity (faust-content-identity S3): the same verdicts,
// the same exit codes, and a base that is the recorded content identity of the
// same repo key (S6) — recorded in the state dir, never in the repository
// (S20).
//
// Shapes:
//   - jai_faust baseline  measures and records the current identity.
//   - jai_faust delta     attributes the current identity against the recorded
//                     baseline; with no recorded baseline it registers one and
//                     exits 3 naming the command to repeat, so the short path
//                     is one invocation (S14, S19).
//
// The two contracts differ on purpose (S25.2). `baseline` exits 0 when a record
// exists for the identity — measured now or replayed — because its contract is
// "there is a base", not "everything passes"; the per-check lines carry the
// verdicts and the JSON carries `recorded`/`replayed`. `delta` exits 0 only
// when every declared check was measured now and passed (S25.1): a replay is
// never a green (exit 4, `replayed: true`, and `--remeasure` to execute again),
// and a `--only` filter leaves the declared checks it did not measure
// `not_measured`, which is exit 4 as well.
//
// Both are idempotent in the sense of S20: the same identity replays the
// recorded run, executes nothing and rewrites nothing; only a record that covers
// the declared check set reproduces (S25.5). `--dry-run` comes before replay in
// both commands and always prints the plan (S25.4).
//
// Exit codes (S19, within the six of SPEC §4.4 — no new code, no renumbering):
//   - 0: baseline recorded or replayed an identity whose every declared check
//     was measured (passed or failed — there is a base); delta measured every
//     declared check in this run and all of them passed;
//   - 4: baseline could not measure a declared check (a hole is no base); delta
//     found a failing or unmeasured check (timeout, spawn error, unreadable
//     result, `--only` exclusion), an incomparable attribution, or replayed a
//     record instead of measuring;
//   - 3 when delta registered a baseline and there was none to compare;
//   - 2 for an invalid manifest, or a `--only` filter that matches no declared
//     check (S25.1: the message names the filter);
//   - 5 without a grant, with nothing executed.
//
// The grant gate reuses the existing capability/grant path that `up` uses
// (S21) for exactly one capability: the resolved declared check set
// (`checks/declared`, S24). It never asks for the repository's other
// capabilities (S25.3) — running the tests is no reason to make a human grant
// an MCP server. A repository that declares checks and no other capability
// still needs that one grant, because a cloned jai_faust.yml that runs arbitrary
// shell with no consent is exactly what this product refuses. No new grant
// file, no new key and no new ceremony: the human-facing text names the narrow
// command that grants that one capability (`jai_faust grant --allow
// checks/declared`, S28.1), and `jai_faust grant --all` is never named — it grants
// every capability the repository resolves, including `mcp/*` and services, so
// one refused check plus one obedient agent would be a granted MCP server. The
// JSON `next[]` goes further and carries no runnable grant command at all: it
// asks a human, naming the capability, because granting on the human's behalf
// must not be one `exec` away from an agent that was just told no.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/baseline"
	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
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
	// OutputTruncated reports that the captured output was cut at the cap, so
	// the digest covers only the bytes that were kept (S25.6).
	OutputTruncated bool  `json:"output_truncated,omitempty"`
	DurationMS      int64 `json:"duration_ms"`
	// Samples is how many observations of this identity measured the check
	// (S28.2): 1 for a single run, more when the identity was measured again
	// with --remeasure and both observations were kept.
	Samples int    `json:"samples"`
	Detail  string `json:"detail,omitempty"`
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
	// Attribution is the discriminator, and it is absent exactly when nothing
	// was compared: the registration path (exit 3) becomes the baseline, so
	// there is no base to classify against and no verdict to name (S25.9), and
	// the entry's detail says so instead. Every compared or planned check
	// carries it.
	Attribution  string `json:"attribution,omitempty"`
	Measured     bool   `json:"measured"`
	BaseStatus   string `json:"base_status,omitempty"`
	HeadStatus   string `json:"head_status,omitempty"`
	BaseExitCode int    `json:"base_exit_code"`
	HeadExitCode int    `json:"head_exit_code"`
	BaseDigest   string `json:"base_output_digest,omitempty"`
	HeadDigest   string `json:"head_output_digest,omitempty"`
	// HeadTruncated reports that the head run's output was cut at the cap
	// (S25.6); BaseTruncated does the same for the recorded side.
	HeadTruncated bool `json:"head_output_truncated,omitempty"`
	BaseTruncated bool `json:"base_output_truncated,omitempty"`
	// Samples is how many observations of the head identity measured this check
	// (S28.2). 1 is the ordinary case; 2 or more means the same identity was
	// measured again and both observations were kept beside each other, which is
	// exactly when a disagreement is reported `unstable`.
	Samples int    `json:"samples"`
	Detail  string `json:"detail,omitempty"`
	// Provenance is the additive S2 vocabulary (SPEC §4.3/§4.6): how this
	// row's verdict was produced — observed, declared or not_measured.
	// Appended as the last key so every pre-existing key keeps its position,
	// name, type and meaning (additive-only JSON).
	Provenance string `json:"provenance"`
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
	// all is every check the manifest declares: the set S25.1 requires to be
	// measured and passing, and the set a record must cover to reproduce
	// (S25.5).
	all []baseline.Check
	// checks is what this run measures: all, narrowed by --only.
	checks   []baseline.Check
	only     string
	identity baseline.Identity
	warnings []string
}

// loadAttribution validates the manifest, resolves the state dir, enumerates
// the declared checks and applies --only. It returns the exit code when the
// command must stop there (2 invalid manifest, 2 a filter that matches nothing,
// 3 missing manifest, 4 unreadable state).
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
	all := baseline.Enumerate(m, ctx.repoRoot, baseline.Vars(ctx.repoRoot, f.Config))
	selected := baseline.Filter(all, f.BtOnly)
	if f.BtOnly != "" && len(selected) == 0 {
		return nil, attributionEmptyFilter(f, cmdName, f.BtOnly, len(all), stdout)
	}
	return &attributionCtx{
		cmdName:  cmdName,
		path:     ctx.mp,
		repoRoot: ctx.repoRoot,
		m:        m,
		stateDir: stateDir,
		store:    store,
		all:      all,
		checks:   selected,
		only:     f.BtOnly,
		warnings: warns,
	}, 0
}

// attributionEmptyFilter is exit 2 (S25.1): a `--only` that matches nothing is
// a filter problem, not a manifest without checks. Naming the filter is the
// point — "the manifest declares no checks" would send the reader to the wrong
// file, and every declared check is still declared. Nothing is measured and
// nothing is written.
func attributionEmptyFilter(f flags, cmdName, only string, declared int, stdout io.Writer) int {
	msg := fmt.Sprintf("--only %q matched none of the %d declared check(s); nothing was measured and no record was written", only, declared)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{}, Data: nil,
			Error: &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:  Meta{ExitCode: 2}, Next: []NextEntry{},
		})
		return 2
	}
	fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
	return 2
}

// computeIdentity fills ctx.identity, or reports the S17 verdict: identity is
// incomparable, nothing is measured, and the exit code is never 0.
func (c *attributionCtx) computeIdentity(f flags, stdout io.Writer) int {
	id, err := baseline.ComputeIdentity(c.repoRoot, f.BtRef, c.stateDir)
	if err != nil {
		return attributionIncomparable(f, c.cmdName, err, c.checks, stdout)
	}
	c.identity = id
	return 0
}

// ── jai_faust baseline ────────────────────────────────────────────────────────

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

	// S25.4: --dry-run comes before the replay in both commands and always
	// prints the plan, because a plan is about what would run, not about what
	// was recorded. It needs no grant: nothing runs.
	if f.DryRun {
		data.DryRun = true
		for _, c := range ctx.checks {
			data.Checks = append(data.Checks, baselineCheckData{
				Name: c.Name, Kind: string(c.Kind), Cmd: c.Cmd, Cwd: c.Cwd,
				EnvKeys: nonNilKeys(c.EnvKeys), TimeoutS: c.TimeoutS, StdinMode: c.StdinMode,
				Status: baselineStatusPlanned, Measured: false, ExitCode: -1,
				Detail: c.DeclError(),
			})
		}
		return writeBaselineResult(f, data, ctx.warnings, 0, "", stdout)
	}

	if len(ctx.all) == 0 {
		// Nothing was declared, so nothing can be green: the record stays
		// untouched and the exit code says "nothing failed" because nothing
		// was ever asked for.
		ctx.warnings = append(ctx.warnings, "jai_faust.yml declares no checks (verification.checks[] and commands.* are empty)")
		return writeBaselineResult(f, data, ctx.warnings, 0, "", stdout)
	}

	// S20 replay: the same identity returns the recorded run, executes nothing
	// and rewrites nothing. S25.5: only a record covering the declared set is
	// eligible, and S25.2 gives the replay a way out with --remeasure.
	entry := ctx.store.Find(ctx.identity)
	if entry != nil && !entry.Covers(ctx.all) {
		ctx.warnings = append(ctx.warnings, partialRecordWarning(entry, len(ctx.all), "baseline"))
		entry = nil
	}
	if f.BtRemeasure {
		entry = nil
	}
	if entry != nil {
		data.Replayed = true
		data.Checks = baselineChecksFromRecords(ctx.checks, entry.Checks, samplesOf(ctx.store, ctx.identity, ctx.checks))
		ctx.warnings = append(ctx.warnings, truncationWarnings(ctx.checks, entry.Checks, true)...)
		countBaseline(&data)
		msg := fmt.Sprintf("%d of %d declared check(s) failed; replayed the record recorded for %s; nothing was measured now (run `jai_faust baseline --remeasure` to measure again)",
			data.Failed, len(data.Checks), ctx.identity.Short())
		// S25.2: baseline's contract is "there is a base", so a replay exits 0
		// and says which of the two happened — unless the record has a hole.
		code, hole := baselineVerdict(&data)
		if hole != "" {
			msg = hole
		}
		return writeBaselineResult(f, data, ctx.warnings, code, msg, stdout)
	}

	// S21/S25.3: a grant is required before anything declared runs, and the only
	// capability it asks about is the declared check set.
	if code := checkExecutionGrants(f, "baseline", ctx, stdout); code != 0 {
		return code
	}

	records := baseline.Measure(ctx.checks)
	ctx.warnings = append(ctx.warnings, truncationWarnings(ctx.checks, records, false)...)
	recorded := baseline.Entry{
		Identity:   ctx.identity,
		RecordedAt: time.Now().UTC().Format(time.RFC3339),
		Checks:     records,
	}
	if _, err := ctx.store.Put(recorded, ctx.all); err != nil {
		return attributionStateFailure(f, "baseline", err, stdout)
	}
	data.Recorded = true
	data.Checks = baselineChecksFromRecords(ctx.checks, records, samplesOf(ctx.store, ctx.identity, ctx.checks))
	countBaseline(&data)

	// S28.8: exit 0 means "a base exists", not "everything passed", so the
	// summary leads with how many declared checks failed: a red base must not be
	// readable as a green result.
	msg := fmt.Sprintf("%d of %d declared check(s) failed; recorded for %s (%d passed, %d not measured)",
		data.Failed, len(data.Checks), ctx.identity.Short(), data.Passed, data.NotMeasured)
	code, hole := baselineVerdict(&data)
	if hole != "" {
		msg = hole
	}
	return writeBaselineResult(f, data, ctx.warnings, code, msg, stdout)
}

// ── jai_faust delta ───────────────────────────────────────────────────────────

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

	// S25.4: --dry-run precedes the replay in both commands and always prints
	// the plan (what would run, in which cwd, with which env keys).
	if f.DryRun {
		data.DryRun = true
		if base := ctx.store.ResolveBase(ctx.identity, ctx.all); base != nil {
			baseIdentity := base.Identity
			data.BaseIdentity = &baseIdentity
		}
		for _, c := range ctx.checks {
			data.Checks = append(data.Checks, deltaCheckData{
				Name: c.Name, Cmd: c.Cmd, Cwd: c.Cwd, EnvKeys: nonNilKeys(c.EnvKeys),
				Attribution: baselineStatusPlanned,
				Measured:    false, BaseExitCode: -1, HeadExitCode: -1,
				Detail: c.DeclError(),
				// A plan measures nothing, so its rows are never observed (S2).
				Provenance: provenanceNotMeasured,
			})
		}
		return writeDeltaResult(f, data, ctx.warnings, 0, "", stdout)
	}

	if len(ctx.all) == 0 {
		ctx.warnings = append(ctx.warnings, "jai_faust.yml declares no checks (verification.checks[] and commands.* are empty)")
		return writeDeltaResult(f, data, ctx.warnings, 0, "", stdout)
	}

	// S20 replay: a recorded head run is not re-executed. A recorded base run
	// is the comparison anchor; without one, the most recent measurement of
	// the same commit stands in (S17's dirty-first-invocation case). Both are
	// subject to S25.5: a partial `--only` record is neither.
	head := ctx.store.Find(ctx.identity)
	if head != nil && !head.Covers(ctx.all) {
		ctx.warnings = append(ctx.warnings, partialRecordWarning(head, len(ctx.all), "delta"))
		head = nil
	}
	if f.BtRemeasure {
		head = nil
	}
	base := ctx.store.ResolveBase(ctx.identity, ctx.all)

	if head != nil {
		// S25.2: a replay is not a green. It reports the recorded verdicts and
		// exits 4, because nothing was measured against the tree as it is now.
		data.Replayed = true
		if base == nil {
			base = head
		}
		return classifyAndWrite(f, ctx, data, base, *head, stdout)
	}

	if base == nil {
		// No usable recorded baseline: register one and tell the human which
		// command to repeat, so the short path stays one invocation (S19).
		if code := checkExecutionGrants(f, "delta", ctx, stdout); code != 0 {
			return code
		}
		records := baseline.Measure(ctx.checks)
		ctx.warnings = append(ctx.warnings, truncationWarnings(ctx.checks, records, false)...)
		recorded := baseline.Entry{
			Identity:   ctx.identity,
			RecordedAt: time.Now().UTC().Format(time.RFC3339),
			Checks:     records,
		}
		if _, err := ctx.store.Put(recorded, ctx.all); err != nil {
			return attributionStateFailure(f, "delta", err, stdout)
		}
		data.Registered = true
		data.Checks = deltaChecksRegistered(ctx.all, ctx.checks, records, ctx.only, samplesOf(ctx.store, ctx.identity, ctx.all))
		// S25.9: this run became the base, so nothing was compared and no
		// attribution discriminator exists — the detail says why.
		msg := fmt.Sprintf("no baseline recorded for this identity (%s); registered it now with %d check(s). Re-run `jai_faust delta` to compare against it",
			ctx.identity.Short(), len(records))
		if partial := len(ctx.checks) != len(ctx.all); partial {
			msg = fmt.Sprintf("no baseline recorded for this identity (%s); registered the %d check(s) `--only %s` selected. A partial record is never used as a base (S25.5): re-run `jai_faust delta` without --only to record all %d declared check(s)",
				ctx.identity.Short(), len(records), ctx.only, len(ctx.all))
		}
		return writeDeltaResult(f, data, ctx.warnings, 3, msg, stdout)
	}

	// The head run has not been measured for this identity yet; it must run, so
	// it needs the grant (S21) and it is recorded so a repeat replays instead of
	// executing.
	if code := checkExecutionGrants(f, "delta", ctx, stdout); code != 0 {
		return code
	}
	records := baseline.Measure(ctx.checks)
	ctx.warnings = append(ctx.warnings, truncationWarnings(ctx.checks, records, false)...)
	entry := baseline.Entry{
		Identity:   ctx.identity,
		RecordedAt: time.Now().UTC().Format(time.RFC3339),
		Checks:     records,
	}
	if _, err := ctx.store.Put(entry, ctx.all); err != nil {
		return attributionStateFailure(f, "delta", err, stdout)
	}

	return classifyAndWrite(f, ctx, data, base, entry, stdout)
}

// classifyAndWrite runs the S18 classification over every declared check and
// maps it to the exit code. Two rules decide the code (S25.1/S25.2):
//
//   - exit 0 only when every declared check is a head pass measured in this
//     run, so a check that --only left unmeasured is not_measured and 4;
//   - a replay is never a green: exit 4, because nothing was measured now.
func classifyAndWrite(f flags, ctx *attributionCtx, data deltaData, base *baseline.Entry, head baseline.Entry, stdout io.Writer) int {
	baseIdentity := base.Identity
	data.BaseIdentity = &baseIdentity

	selected := make(map[string]struct{}, len(ctx.checks))
	for _, c := range ctx.checks {
		selected[c.Name] = struct{}{}
	}

	// The recorded side's truncation is reported too: its digest covers only
	// the bytes that were kept (S25.6).
	ctx.warnings = append(ctx.warnings, truncationWarnings(ctx.all, base.Checks, true)...)

	verdicts := baseline.Classify(ctx.all, *base, head)
	samples := samplesOf(ctx.store, head.Identity, ctx.all)
	code := 0
	counts := attributionCounts{}
	for _, v := range verdicts {
		entry := deltaCheckData{
			Name: v.Name, Cmd: v.Cmd,
			Attribution: v.Attribution, Measured: v.Measured, Samples: samples[v.Name],
			BaseExitCode: -1, HeadExitCode: -1, Detail: v.Detail,
		}
		if v.Base != nil {
			entry.BaseStatus = v.Base.Status
			entry.BaseExitCode = v.Base.ExitCode
			entry.BaseDigest = v.Base.OutputDigest
			entry.BaseTruncated = v.Base.Truncated
		}
		if v.Head != nil {
			entry.HeadStatus = v.Head.Status
			entry.HeadExitCode = v.Head.ExitCode
			entry.HeadDigest = v.Head.OutputDigest
			entry.HeadTruncated = v.Head.Truncated
		}
		_, selectedRow := selected[v.Name]
		if !selectedRow {
			// S25.1: --only narrowed what this run measured. The declared check
			// is reported, never green, and the reason is the filter.
			entry.Detail = fmt.Sprintf("not measured: excluded by --only %q", ctx.only)
		}
		entry.Provenance = checkRowProvenance(!selectedRow, data.Replayed, v.Measured)
		data.Checks = append(data.Checks, entry)
		data.Counts[v.Attribution]++
		counts.add(v.Attribution)
	}

	msg := ""
	if counts.unclean() > 0 {
		code = 4
		msg = uncleanSentence(counts, len(verdicts), "the recorded baseline")
	}
	if data.Replayed {
		// S25.2: the record may be stale with respect to anything the identity
		// does not hash (a gitignored file a check reads), so a replay is never
		// reported as a green.
		code = 4
		msg = fmt.Sprintf("nothing was measured now: this is the run recorded for %s. Run `jai_faust delta --remeasure` to measure it again",
			ctx.identity.Short())
	}
	return writeDeltaResult(f, data, ctx.warnings, code, msg, stdout)
}

// ── counts, sentences and retryability (S28.4, S28.5) ────────────────────

// attributionCounts separates the three ways a declared check can stay unclean,
// because they mean three different things to the reader: it failed (a verdict
// about the code), it could not be measured (no verdict at all), or it was
// measured and the verdict is not a cause (incomparable, or two disagreeing
// observations of one identity).
type attributionCounts struct {
	failing    int
	unmeasured int
	other      int
}

func (c *attributionCounts) add(attribution string) {
	switch attribution {
	case baseline.Passed, baseline.Fixed:
	case baseline.NewlyFailing, baseline.StillFailingSameOutput,
		baseline.StillFailingChangedOutput, baseline.StillFailingOutputTruncated:
		c.failing++
	case baseline.NotMeasured:
		c.unmeasured++
	default:
		c.other++
	}
}

func (c attributionCounts) unclean() int { return c.failing + c.unmeasured + c.other }

// uncleanSentence is the exit-4 summary (S28.4). It names how many declared
// checks are in the red and how many could not be measured at all, separately
// and with both numbers, because one sentence used to claim nothing had been
// measured in a run where everything had been measured and had failed: the
// instrument must not say less than it measured either.
func uncleanSentence(c attributionCounts, total int, against string) string {
	if c.other > 0 {
		return fmt.Sprintf("%d of %d declared check(s) failed, %d could not be measured and %d were unstable or incomparable against %s",
			c.failing, total, c.unmeasured, c.other, against)
	}
	return fmt.Sprintf("%d of %d declared check(s) failed and %d could not be measured against %s",
		c.failing, total, c.unmeasured, against)
}

// retryableAfter reports whether repeating the same command could give a
// different answer (S28.5, S28.6):
//
//   - a check that was measured and failed is not retryable — the failure is
//     the answer, and repeating the command re-measures it, it does not fix it;
//   - a record that was replayed is not retryable either: the same command
//     replays the same record, and `--remeasure` is the different command that
//     measures again;
//   - every other non-zero exit here (a hole, an incomparable identity) is
//     retryable, because the cause may simply be gone on the next run.
func retryableAfter(code int, replayed bool, rows []deltaCheckData) bool {
	if code == 3 {
		// S28.6: the base was registered and the documented next action is to
		// repeat the same command, so retrying is exactly right. The error code
		// (not_found) and the exit code (3) do not change.
		return true
	}
	if code != 4 || replayed {
		return false
	}
	for _, row := range rows {
		if measuredFailure(row) {
			return false
		}
	}
	return true
}

// measuredFailure reports whether one row is a measured, failing verdict: the
// run happened and the check lost.
func measuredFailure(row deltaCheckData) bool {
	switch row.Attribution {
	case baseline.NewlyFailing, baseline.StillFailingSameOutput,
		baseline.StillFailingChangedOutput, baseline.StillFailingOutputTruncated:
		return true
	case "":
		// A registration row carries no attribution; what it measured is in
		// HeadStatus.
		return row.HeadStatus == baseline.StatusFailed
	}
	return false
}

// ── the grant gate (S21) ──────────────────────────────────────────────────

// samplesOf reports, for every declared check, how many observations of this
// identity measured it (S28.2). One is the ordinary case; two or more means the
// identity was measured again with --remeasure and the observations were kept
// beside each other, so a row that stands for more than one measurement says
// so.
func samplesOf(st *baseline.Store, id baseline.Identity, checks []baseline.Check) map[string]int {
	out := make(map[string]int, len(checks))
	for _, c := range checks {
		out[c.Name] = st.Observations(id, c.Name)
	}
	return out
}

// checkExecutionGrants refuses to run anything declared before the machine has
// granted the one capability that decides what would execute: the resolved
// declared check set (S24), whose fingerprint is compared against the grant
// store exactly the way `up` gates a service.
//
// It asks about that capability and no other (S25.3): the repository's
// services, MCP servers and skills are somebody else's gate, and running the
// tests is no reason to make a human grant a server. A previous reading
// required every declared capability, which turned `jai_faust delta` on a repo with
// an MCP entry into pressure to grant that entry. A repository that declares
// checks and nothing else still needs this grant: a cloned jai_faust.yml must not
// be able to execute arbitrary shell with no consent. Fingerprints are hashes of
// the resolved set, so changing one byte of one check yields a different
// fingerprint and therefore exit 5 with nothing executed until a human grants
// again.
func checkExecutionGrants(f flags, cmdName string, ctx *attributionCtx, stdout io.Writer) int {
	checkSet := suite.CheckSet(ctx.m, ctx.repoRoot)
	if checkSet == nil {
		// Unreachable on a path that executes: a non-empty declared check set
		// always resolves checks/declared. Kept as a safety net for a manifest
		// that declares no checks at all.
		return 0
	}

	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		var modeErr *grant.ErrGrantsMode
		if errors.As(err, &modeErr) {
			return grantsModeError(f, cmdName, modeErr, ctx.warnings, stdout)
		}
		// Any other load problem (missing file included) means no grants.
	}

	if store.State(checkSet.Fingerprint) == grant.GrantActive {
		return 0
	}
	if store.State(checkSet.Fingerprint) == grant.GrantExpired {
		// T8/S7: an expired grant is not a missing one — the refusal names the
		// expiry (static check at consumption time, no daemon).
		return grantExpiredExit(f, cmdName, []expiredGrantItem{
			{id: capabilityRef(checkSet), fingerprint: checkSet.Fingerprint, expiresAt: store.Expiry(checkSet.Fingerprint)},
		}, stdout)
	}

	grantCommand := "jai_faust grant --allow " + baseline.CheckSetID
	msg := fmt.Sprintf("nothing was executed: %d declared check(s) would run commands, but the declared check set is not granted: %s (the %d command(s) jai_faust.yml declares); `%s` grants it",
		len(ctx.checks), capabilityRef(checkSet), len(ctx.all), grantCommand)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: nonNil(ctx.warnings), Data: nil,
			Error: &EnvelopeError{Code: "capability_not_granted", Message: msg, Retryable: false,
				Details: map[string]any{"fingerprint": checkSet.Fingerprint}},
			Meta: Meta{ExitCode: 5},
			// S28.1: an ask-the-human action, with the capability named and
			// no runnable command — a refusal must not hand the agent the
			// door it was just refused, not even as a suggestion it could
			// paste into a shell. The narrow command lives in the text a
			// human reads, never in the machine-readable hint.
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: fmt.Sprintf("a human has to grant %s on this machine before any declared check can run", capabilityRef(checkSet)),
			}},
		})
		return 5
	}
	fmt.Fprintf(stdout, "%s: capability_not_granted: %s\n", cmdName, msg)
	fmt.Fprintf(stdout, "run `%s` once to grant it, then re-run `jai_faust %s`\n", grantCommand, cmdName)
	return 5
}

// ── failure envelopes ─────────────────────────────────────────────────────

// capabilityRef names a capability the way a reader can act on it (S27.3):
// type/name, plus its short when the resolved document carries one. The
// fingerprint is never part of it — it lives in error.details.fingerprint,
// where a machine compares it and a human does not have to read 64 hex digits
// to learn which capability was refused.
func capabilityRef(cap *suite.Capability) string {
	ref := cap.ID
	if short, ok := cap.Doc["short"].(string); ok && short != "" {
		ref += " (short: " + short + ")"
	}
	return ref
}

// attributionIncomparable is the S17/S5 verdict: no identity could be
// computed — an explicit --ref that does not resolve, or a content identity
// whose walk failed (unreadable file, walk error) — so nothing was measured
// and the exit is 4. Where no commit resolves at all, the content identity
// stands in and this path is not taken (faust-content-identity S3).
// incomparableCheckRow is one data.checks[] row on the incomparable path,
// rendered as an ordered struct rather than a map: Go marshals map keys
// alphabetically, which would push the additive S2 `provenance` key before
// `samples` and reorder a pre-existing envelope. Declaration order keeps every
// pre-existing key in its alphabetical position and `provenance` last (SPEC
// §4.6: the key is last on every data-bearing path, incomparable included).
type incomparableCheckRow struct {
	Attribution string `json:"attribution"`
	Cmd         string `json:"cmd"`
	Detail      string `json:"detail"`
	Measured    bool   `json:"measured"`
	Name        string `json:"name"`
	// Samples: nothing was measured, so the row stands for no observation at
	// all; every row carries the field (S28.2).
	Samples int `json:"samples"`
	// No identity, no measurement: the row is not_measured (S2).
	Provenance string `json:"provenance"`
}

func attributionIncomparable(f flags, cmdName string, err error, checks []baseline.Check, stdout io.Writer) int {
	msg := err.Error()
	if f.JSON {
		data := map[string]any{
			"identity": nil,
			"checks":   []incomparableCheckRow{},
			"measured": 0,
		}
		verdicts := baseline.AllIncomparable(checks, msg)
		items := make([]incomparableCheckRow, 0, len(verdicts))
		for _, v := range verdicts {
			items = append(items, incomparableCheckRow{
				Attribution: v.Attribution,
				Cmd:         v.Cmd,
				Detail:      v.Detail,
				Measured:    false,
				Name:        v.Name,
				Samples:     0,
				Provenance:  provenanceNotMeasured,
			})
		}
		data["checks"] = items
		// S4 (agent contract ergonomics): the additive data.next remediation
		// text rides this envelope too, derived from the verdict's own cause
		// detail exactly as writeCheckResult derives it for compared rows
		// (checkFindingsNext: the Detail text, falling back to the row name).
		// Text only: the verdict, the exit code and the rows are unchanged.
		var next []string
		for _, v := range verdicts {
			text := v.Detail
			if text == "" {
				text = v.Name
			}
			next = append(next, text)
		}
		if len(next) > 0 {
			data["next"] = next
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{}, Data: data,
			Error: &EnvelopeError{Code: "external_failure", Message: msg, Retryable: false},
			Meta:  Meta{ExitCode: 4},
			Next: []NextEntry{{
				By:          "agent",
				Command:     nil,
				Description: "no measurement identity could be computed (an explicit --ref that does not resolve, or a content identity whose walk failed); nothing was measured and the verdict is incomparable",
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
			Meta: Meta{ExitCode: code}, Next: []NextEntry{},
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
	// One last line says which of the two happened — measured now, or replayed
	// from the record (S25.2). A dry run prints only its plan.
	if msg != "" {
		fmt.Fprintln(stdout, "baseline: "+msg)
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
	return fmt.Sprintf("%s: %s (exit %d%s)", c.Name, c.Status, c.ExitCode, samplesSuffix(c.Samples))
}

func writeDeltaResult(f flags, data deltaData, warnings []string, code int, msg string, stdout io.Writer) int {
	if f.JSON {
		var envErr *EnvelopeError
		switch code {
		case 3:
			// S28.6: repeating the same command is the documented next action
			// after a registration, so the envelope says so — with the same
			// error.code and the same exit code.
			envErr = &EnvelopeError{Code: "not_found", Message: msg, Retryable: true}
		case 4:
			envErr = &EnvelopeError{Code: "external_failure", Message: msg,
				Retryable: retryableAfter(code, data.Replayed, data.Checks)}
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "delta", OK: code == 0,
			Data: data, Warnings: nonNil(warnings), Error: envErr,
			Meta: Meta{ExitCode: code}, Next: deltaNext(code, data.Replayed),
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
	// verdict and the per-check line names the attribution. Two outcomes are not
	// per-check verdicts and must say themselves: the registration (exit 3),
	// which names the command to repeat, and the replay (exit 4), which says
	// nothing was measured now and names `--remeasure`.
	if (code == 3 || data.Replayed) && msg != "" {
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
		return line + samplesSuffix(c.Samples) + ")"
	}
	switch c.Attribution {
	case baselineStatusPlanned:
		return fmt.Sprintf("%s: would run %q in %s (env: %s)", c.Name, c.Cmd, c.Cwd, envKeysString(c.EnvKeys))
	case baseline.Passed:
		return fmt.Sprintf("%s: passed (exit %d%s)", c.Name, c.HeadExitCode, samplesSuffix(c.Samples))
	case baseline.NewlyFailing:
		return fmt.Sprintf("%s: newly_failing (base passed, head exit %d%s)", c.Name, c.HeadExitCode, samplesSuffix(c.Samples))
	case baseline.StillFailingSameOutput:
		return fmt.Sprintf("%s: still_failing_same_output (exit %d, unchanged output%s)", c.Name, c.HeadExitCode, samplesSuffix(c.Samples))
	case baseline.StillFailingChangedOutput:
		return fmt.Sprintf("%s: still_failing_changed_output (exit %d, output changed%s)", c.Name, c.HeadExitCode, samplesSuffix(c.Samples))
	case baseline.StillFailingOutputTruncated:
		return fmt.Sprintf("%s: still_failing_output_truncated (exit %d, the captured output was cut at the cap%s)", c.Name, c.HeadExitCode, samplesSuffix(c.Samples))
	case baseline.Fixed:
		return fmt.Sprintf("%s: fixed (base exit %d, head passes%s)", c.Name, c.BaseExitCode, samplesSuffix(c.Samples))
	case baseline.Unstable:
		// S28.2: a fact about the measurement, never a cause. The reader is told
		// how many observations disagree, because one sample cannot be unstable.
		return fmt.Sprintf("%s: unstable (%d samples of one identity disagree: base %s, head exit %d)",
			c.Name, c.Samples, orNotMeasured(c.BaseStatus), c.HeadExitCode)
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

// samplesSuffix renders the observation count for a row that stands for more
// than one measurement (S28.2). A single sample says nothing: the ordinary row
// must keep the shape it always had.
func samplesSuffix(samples int) string {
	if samples <= 1 {
		return ""
	}
	return fmt.Sprintf(", %d samples", samples)
}

func orNotMeasured(status string) string {
	if status == "" {
		return "not_measured"
	}
	return status
}

// baselineNext has no follow-up: baseline's contract is "there is a base", so
// a recorded or replayed identity is exit 0 and there is nothing to fix (S25.2).
// The failure envelopes (incomparable, unreadable state) build their own.
func baselineNext() []NextEntry {
	return []NextEntry{}
}

func deltaNext(code int, replayed bool) []NextEntry {
	if replayed {
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("jai_faust delta --remeasure"),
			Description: "nothing was measured now: --remeasure executes the declared checks again instead of replaying the record",
		}}
	}
	switch code {
	case 3:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("jai_faust delta"),
			Description: "a baseline is now recorded for this identity; repeat delta to classify against it",
		}}
	case 4:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("jai_faust delta --json"),
			Description: "re-run delta after the next edit to see whether the failure moved",
		}}
	}
	return []NextEntry{}
}

// ── mapping helpers ───────────────────────────────────────────────────────

// baselineChecksFromRecords renders the declared checks with their measured
// records. A declared check without a record is reported as not_measured.
// samples carries how many observations of this identity measured each check
// (S28.2), so a row that stands for two runs says so.
func baselineChecksFromRecords(checks []baseline.Check, records []baseline.CheckRecord, samples map[string]int) []baselineCheckData {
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
			Detail: "not measured in the recorded run", Samples: samples[c.Name],
		}
		if r, ok := byName[c.Name]; ok {
			d.Cmd = r.Cmd
			d.Status = r.Status
			d.ExitCode = r.ExitCode
			d.OutputDigest = r.OutputDigest
			d.OutputTruncated = r.Truncated
			d.DurationMS = r.DurationMS
			d.Detail = r.Detail
			d.Measured = r.Measured()
		}
		out = append(out, d)
	}
	return out
}

// deltaChecksRegistered renders the run that just became the baseline: there is
// nothing to compare against yet, so every check reports what it measured, no
// entry carries an attribution, and the ones `--only` left out say so (S25.9).
func deltaChecksRegistered(declared, measured []baseline.Check, records []baseline.CheckRecord, only string, samples map[string]int) []deltaCheckData {
	byName := make(map[string]baseline.CheckRecord, len(records))
	for _, r := range records {
		byName[r.Name] = r
	}
	selected := make(map[string]struct{}, len(measured))
	for _, c := range measured {
		selected[c.Name] = struct{}{}
	}
	out := make([]deltaCheckData, 0, len(declared))
	for _, c := range declared {
		d := deltaCheckData{Name: c.Name, Cmd: c.Cmd,
			Measured: false, BaseExitCode: -1, HeadExitCode: -1, Samples: samples[c.Name],
			Detail: "nothing was compared: this run registered the base"}
		if _, ok := selected[c.Name]; !ok {
			d.Detail = fmt.Sprintf("not measured: excluded by --only %q", only)
			d.Provenance = checkRowProvenance(true, false, false)
			out = append(out, d)
			continue
		}
		if r, ok := byName[c.Name]; ok {
			d.HeadStatus = r.Status
			d.HeadExitCode = r.ExitCode
			d.HeadDigest = r.OutputDigest
			d.HeadTruncated = r.Truncated
			d.Measured = r.Measured()
			d.Detail = mergeDetail("nothing was compared: this run registered the base", r.Detail)
		}
		// The registration run measured the selected checks now (S2).
		d.Provenance = checkRowProvenance(false, false, d.Measured)
		out = append(out, d)
	}
	return out
}

// baselineVerdict maps the recorded statuses to baseline's exit code (S25.2).
//
// A measured failure is not a reason to fail: the record exists and says what
// failed, which is exactly what a later delta needs to attribute against. What
// cannot be a base is a hole — a declared check that was not measured (timeout,
// spawn error, escaping cwd) leaves no record of what it did, and nothing
// unmeasured is ever green (S14). So: 0 when every declared check has a
// measured record, 4 when any of them does not.
func baselineVerdict(data *baselineData) (int, string) {
	if data.NotMeasured > 0 {
		return 4, fmt.Sprintf("%d of %d declared check(s) could not be measured, so this identity has no base for them",
			data.NotMeasured, len(data.Checks))
	}
	return 0, ""
}

// mergeDetail keeps a not_measured run's own reason next to the reason there is
// no attribution here.
func mergeDetail(nothingCompared, measured string) string {
	if measured == "" {
		return nothingCompared
	}
	return nothingCompared + "; " + measured
}

// partialRecordWarning explains why a `--only` record does not reproduce
// (S25.5): its missing checks would silently become "unknown".
func partialRecordWarning(entry *baseline.Entry, declared int, cmdName string) string {
	return fmt.Sprintf("the record for this identity measured %d of the %d declared check(s) (a --only record), so it is not replayed and is never used as a base; `jai_faust %s` measured the declared set again",
		len(entry.Checks), declared, cmdName)
}

// truncationWarnings reports every check whose captured output was cut at the
// cap (S25.6). Silence here would be a lie of omission: the digest covers only
// the bytes that were kept, so two different outputs can digest identically.
func truncationWarnings(checks []baseline.Check, records []baseline.CheckRecord, recorded bool) []string {
	capOf := make(map[string]int, len(checks))
	for _, c := range checks {
		capOf[c.Name] = c.MaxOutputBytes
	}
	var out []string
	for _, r := range records {
		if !r.Truncated {
			continue
		}
		if recorded {
			out = append(out, fmt.Sprintf("%s: the recorded run's output was truncated at the cap, so its digest covers only the bytes that were kept", r.Name))
			continue
		}
		out = append(out, fmt.Sprintf("%s: the captured output exceeded max_output_bytes (%d) and was truncated, so its digest covers only the bytes that were kept",
			r.Name, capOf[r.Name]))
	}
	return out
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
