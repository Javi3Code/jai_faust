package cli

// check: one verb for the daily question (SPEC §4.3 `check` row, §4.5; S27.1).
//
// `baseline` answers "what is the base" and `delta` answers "what changed". The
// question an agent actually asks — "is this failure mine?" — is both at once,
// and requiring two invocations with two concepts was measured to lose the tool
// altogether: in a six-run agentic measurement the contract arm reached for it
// in one run of six. `check` composes the pair — it measures the declared check
// set now and attributes it against the recorded base in one invocation —
// without replacing or moving either of them: `baseline` and `delta` keep their
// contract, their output and their exit codes byte for byte.
//
// Shape of one run (S27.1):
//   - no base for this identity: measure the declared set, record it as the
//     base, exit 3 and name both honest continuations — after editing files,
//     `jai_faust check`; on the unchanged tree, `jai_faust check --remeasure` — so the
//     short path is one invocation (S14) and the base is measured against the
//     tree the agent was handed, dirty or clean (S17); a plain re-run on the
//     unchanged tree lands on the replay (honest, S25.2, but a wasted call),
//     so the envelope never invites only that;
//   - a base exists: measure the head run now, compare, and exit 0 only when
//     every declared check was measured now, passed and compared;
//   - the identity is already recorded: replay it and exit 4, saying nothing was
//     measured now and offering `--remeasure`. A replay is never a green
//     (S25.2), and the convenient verb is no exception to that rule;
//   - a declared check that cannot be measured is a hole: never a pass, never
//     green, and never a usable base (S14/S25).
//
// Exit codes stay within the six (invariant 2): 0, 2 (invalid manifest or an
// empty `--only`), 3 (registered the base now), 4 (a failing, unmeasured,
// incomparable or replayed check, or unreadable state), 5 (no grant, nothing
// executed).
//
// It is idempotent in the documented sense (SPEC §4.3/§4.5): the second
// identical invocation replays the record, executes nothing, rewrites nothing
// and exits 4; `--dry-run` comes before the replay, prints the plan, executes
// nothing and needs no grant.

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/baseline"
	"github.com/Javi3Code/jai_faust/v2/internal/schema"
)

// data.base values (S27.1): which of the three things this run did with the
// base. Empty when nothing was measured at all (--dry-run, or a manifest that
// declares no check).
const (
	checkBaseRecordedNow = "recorded-now"
	checkBaseReplayed    = "replayed"
	checkBaseCompared    = "compared-against"
)

// The provenance vocabulary every verdict-bearing row carries (SPEC §4.6, S2):
// how the row was produced, never what it claims. `observed` is a declared check
// command actually measured in this invocation; `declared` is a recorded or
// replayed result, a manifest-declared boundary verdict or a receipt proof
// entry; `not_measured` is a check excluded by --only or otherwise unmeasured.
// `inferred` is reserved by the vocabulary and MUST never be emitted by any
// current command.
const (
	provenanceObserved    = "observed"
	provenanceDeclared    = "declared"
	provenanceNotMeasured = "not_measured"
)

// checkRowProvenance derives the provenance class of one check/delta row: a
// row excluded by --only is not_measured whatever else is true of it; a
// replayed (recorded) result is declared; a check measured in this invocation
// is observed; anything else unmeasured (a hole, a dry-run plan) is
// not_measured.
func checkRowProvenance(excluded, replayed, measured bool) string {
	switch {
	case excluded:
		return provenanceNotMeasured
	case replayed:
		return provenanceDeclared
	case measured:
		return provenanceObserved
	default:
		return provenanceNotMeasured
	}
}

// checkData is the faust/v1 data member of `check`. It is deltaData plus the one
// fact delta leaves the reader to infer: whether the base was recorded now, was
// replayed, or was compared against (S27.1).
type checkData struct {
	Path         string             `json:"path"`
	StatePath    string             `json:"state_path"`
	Short        string             `json:"short"`
	Identity     baseline.Identity  `json:"identity"`
	BaseIdentity *baseline.Identity `json:"base_identity"`
	Ref          string             `json:"ref,omitempty"`
	DryRun       bool               `json:"dry_run"`
	// Base is recorded-now, replayed or compared-against.
	Base string `json:"base"`
	// Checks carries one entry per declared check, with the S18 attribution
	// vocabulary and the truncation markers (S25.6). A run that registered the
	// base compared nothing, so its rows carry no attribution (S25.9).
	Checks []deltaCheckData `json:"checks"`
	Counts map[string]int   `json:"counts"`
	// Next is the additive S4 surface (faust-agent-contract-ergonomics):
	// remediation text as plain strings, one entry per finding row (a check
	// measured and failed, a hole, an --only exclusion, an incomparable or
	// unstable row), derived from the finding's reason text — the row's
	// detail, falling back to the row's name and status. Omitted when the
	// run produces no finding, so a clean run's bytes do not move. No verdict
	// logic change, no process spawn, no state change, no prompt.
	Next []string `json:"next,omitempty"`
	// ContractGeneration is the additive S1 surface (SPEC §4.3): the
	// deterministic identifier of the contract generation this binary
	// serves, the same value `schema --json` carries in its data, as the last
	// key of data so every pre-existing key keeps its position, name, type
	// and meaning (additive-only JSON). It rides every check envelope that
	// carries data — the --dry-run plan, the base registration and the
	// attributed run — never the data-null failure envelopes.
	ContractGeneration string `json:"contract_generation"`
}

// ── jai_faust check ───────────────────────────────────────────────────────────

func runCheck(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) > 1 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional[1:], " "), "check", stdout, stderr)
	}
	ctx, code := loadAttribution("check", f, stdout)
	if code != 0 {
		return code
	}
	if code := ctx.computeIdentity(f, stdout); code != 0 {
		return code
	}

	data := checkData{
		Path:               ctx.path,
		StatePath:          ctx.store.Path(),
		Short:              ctx.m.Short,
		Identity:           ctx.identity,
		Ref:                f.BtRef,
		Checks:             []deltaCheckData{},
		Counts:             map[string]int{},
		ContractGeneration: schema.ContractGeneration(),
	}

	// S25.4: --dry-run comes before the replay, prints the plan and executes
	// nothing; it needs no grant because nothing runs.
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
		return writeCheckResult(f, data, ctx.warnings, 0, "", stdout)
	}

	if len(ctx.all) == 0 {
		// Nothing is declared, so there is nothing to measure and nothing to
		// attribute: check says so and writes no record. It is not a green
		// either — the warning is the whole answer.
		ctx.warnings = append(ctx.warnings, "jai_faust.yml declares no checks (verification.checks[] and commands.* are empty)")
		return writeCheckResult(f, data, ctx.warnings, 0, "", stdout)
	}

	// S20 replay, under S25.5: only a record covering the declared set is
	// replayed, and --remeasure is the way out of a replay.
	head := ctx.store.Find(ctx.identity)
	if head != nil && !head.Covers(ctx.all) {
		ctx.warnings = append(ctx.warnings, partialRecordWarning(head, len(ctx.all), "check"))
		head = nil
	}
	if f.BtRemeasure {
		head = nil
	}
	base := ctx.store.ResolveBase(ctx.identity, ctx.all)

	if head != nil {
		// S25.2: a replay is not a green. The recorded verdicts are reported
		// and the exit is 4, because nothing was measured against the tree as
		// it is now.
		data.Base = checkBaseReplayed
		if base == nil {
			base = head
		}
		return classifyCheck(f, ctx, data, base, *head, true, stdout)
	}

	if base == nil {
		// No usable base: measure the declared set, record it as the base and
		// name both honest continuations (S27.1, S14): a plain re-run on the
		// unchanged tree replays, so the envelope names the --remeasure path
		// beside the after-an-edit path.
		if code := checkExecutionGrants(f, "check", ctx, stdout); code != 0 {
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
			return attributionStateFailure(f, "check", err, stdout)
		}
		data.Base = checkBaseRecordedNow
		data.Checks = checkRowsRegistered(ctx.all, ctx.checks, records, ctx.only, samplesOf(ctx.store, ctx.identity, ctx.all))
		msg := fmt.Sprintf("no baseline recorded for this identity (%s); registered it now with %d check(s). Re-run `jai_faust check` after editing files to measure and attribute against it, or `jai_faust check --remeasure` on the unchanged tree for a verdict against this base",
			ctx.identity.Short(), len(records))
		code := 3
		if partial := len(ctx.checks) != len(ctx.all); partial {
			msg = fmt.Sprintf("no baseline recorded for this identity (%s); registered the %d check(s) `--only %s` selected. A partial record is never used as a base (S25.5): re-run `jai_faust check` without --only to record all %d declared check(s), then `jai_faust check` after editing files, or `jai_faust check --remeasure` on the unchanged tree for a verdict against that base",
				ctx.identity.Short(), len(records), ctx.only, len(ctx.all))
		}
		if holes := unmeasuredRecords(records); holes > 0 {
			// A hole is not a base (S14/S25): repeating the command cannot make
			// this identity attributable, so the exit is 4 and the message says
			// why instead of inviting another registration.
			code = 4
			msg = fmt.Sprintf("%d of %d declared check(s) could not be measured, so this identity has no base for them; fix the cause and run `jai_faust check --remeasure`",
				holes, len(ctx.all))
		}
		return writeCheckResult(f, data, ctx.warnings, code, msg, stdout)
	}

	// A base exists and this identity has not been measured: measure the head
	// run now, record it (so a repeat replays instead of executing), compare.
	if code := checkExecutionGrants(f, "check", ctx, stdout); code != 0 {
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
		return attributionStateFailure(f, "check", err, stdout)
	}
	data.Base = checkBaseCompared
	return classifyCheck(f, ctx, data, base, entry, false, stdout)
}

// classifyCheck attributes every declared check (S18) and maps it to the exit
// code. Exit 0 requires all three of S27.1's conditions at once: every declared
// check measured, passing in head, and compared against a real base. A replay
// is never a green (S25.2); a `--only` exclusion and a hole are `not_measured`,
// which is never green either (S25.1).
func classifyCheck(f flags, ctx *attributionCtx, data checkData, base *baseline.Entry, head baseline.Entry, replayed bool, stdout io.Writer) int {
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
	counts := attributionCounts{}
	for _, v := range verdicts {
		row := checkRow(v, samples[v.Name])
		_, selectedRow := selected[v.Name]
		if !selectedRow {
			// S25.1: --only narrowed what this run measured. The declared check
			// is reported, never green, and the reason is the filter.
			row.Detail = fmt.Sprintf("not measured: excluded by --only %q", ctx.only)
		}
		row.Provenance = checkRowProvenance(!selectedRow, replayed, v.Measured)
		data.Checks = append(data.Checks, row)
		data.Counts[v.Attribution]++
		counts.add(v.Attribution)
	}

	code := 0
	msg := ""
	if counts.unclean() > 0 {
		code = 4
		msg = uncleanSentence(counts, len(verdicts), "the recorded base")
	}
	if replayed {
		code = 4
		msg = fmt.Sprintf("nothing was measured now: this is the run recorded for %s. Run `jai_faust check --remeasure` to measure it again",
			ctx.identity.Short())
	}
	return writeCheckResult(f, data, ctx.warnings, code, msg, stdout)
}

// checkRow maps one S18 verdict to its JSON row: the attribution vocabulary
// plus the truncation markers, which are the discriminator S27.1 requires.
// samples is how many observations of this identity measured the check (S28.2).
func checkRow(v baseline.Verdict, samples int) deltaCheckData {
	row := deltaCheckData{
		Name: v.Name, Cmd: v.Cmd,
		Attribution: v.Attribution, Measured: v.Measured, Samples: samples,
		BaseExitCode: -1, HeadExitCode: -1, Detail: v.Detail,
	}
	if v.Base != nil {
		row.BaseStatus = v.Base.Status
		row.BaseExitCode = v.Base.ExitCode
		row.BaseDigest = v.Base.OutputDigest
		row.BaseTruncated = v.Base.Truncated
	}
	if v.Head != nil {
		row.HeadStatus = v.Head.Status
		row.HeadExitCode = v.Head.ExitCode
		row.HeadDigest = v.Head.OutputDigest
		row.HeadTruncated = v.Head.Truncated
	}
	return row
}

// checkRowsRegistered renders the run that just became the base: nothing was
// compared, so no row carries an attribution (S25.9), and a check that could
// not be measured keeps its own cause, because the hole is what the reader has
// to act on (S27.1).
func checkRowsRegistered(declared, measured []baseline.Check, records []baseline.CheckRecord, only string, samples map[string]int) []deltaCheckData {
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
		row := deltaCheckData{
			Name: c.Name, Cmd: c.Cmd, Samples: samples[c.Name],
			Measured: false, BaseExitCode: -1, HeadExitCode: -1,
			Detail: "nothing was compared: this run registered the base",
		}
		if _, ok := selected[c.Name]; !ok {
			row.Detail = fmt.Sprintf("not measured: excluded by --only %q", only)
			row.Provenance = checkRowProvenance(true, false, false)
			out = append(out, row)
			continue
		}
		if r, ok := byName[c.Name]; ok {
			row.HeadStatus = r.Status
			row.HeadExitCode = r.ExitCode
			row.HeadDigest = r.OutputDigest
			row.HeadTruncated = r.Truncated
			row.Measured = r.Measured()
			if r.Detail != "" {
				row.Detail = r.Detail
			}
		}
		// The registration run measured the selected checks now (S2).
		row.Provenance = checkRowProvenance(false, false, row.Measured)
		out = append(out, row)
	}
	return out
}

// checkRowLine is one short line per check (S14, S27.1). The compared rows use
// the delta vocabulary verbatim; a registration row says it registered, and a
// hole says not_measured with its cause.
func checkRowLine(c deltaCheckData) string {
	if c.Attribution == "" {
		if c.HeadStatus == baseline.StatusNotMeasured {
			detail := c.Detail
			if detail == "" {
				detail = "not measured"
			}
			return fmt.Sprintf("%s: not_measured (%s)", c.Name, detail)
		}
		line := fmt.Sprintf("%s: registered (%s", c.Name, orNotMeasured(c.HeadStatus))
		if c.HeadExitCode >= 0 {
			line += fmt.Sprintf(", exit %d", c.HeadExitCode)
		}
		return line + ")"
	}
	return deltaCheckLine(c)
}

// writeCheckResult renders the document (one faust/v1 envelope) or the text:
// one line per check, plus one line when the run has something the per-check
// lines cannot say — that it registered the base, that it replayed one, or how
// many declared checks stayed unclean.
func writeCheckResult(f flags, data checkData, warnings []string, code int, msg string, stdout io.Writer) int {
	// S4 (agent contract ergonomics): the additive data.next remediation
	// text rides every check envelope that carries data, derived from the
	// findings the run produced. Text only: the verdict, the exit code and
	// the rows are unchanged.
	data.Next = checkFindingsNext(data.Checks)
	if f.JSON {
		var envErr *EnvelopeError
		switch code {
		case 3:
			// S28.6: the continuations named by the registration are the
			// documented next actions, so the envelope is retryable — with the
			// same error.code (not_found) and the same exit code (3).
			envErr = &EnvelopeError{Code: "not_found", Message: msg, Retryable: true}
		case 4:
			// S28.5: a check that was measured and failed is not retryable.
			envErr = &EnvelopeError{Code: "external_failure", Message: msg,
				Retryable: retryableAfter(code, data.Base == checkBaseReplayed, data.Checks)}
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: "check", OK: code == 0,
			Data: data, Warnings: nonNil(warnings), Error: envErr,
			Meta: Meta{ExitCode: code}, Next: checkNext(code, data.Base),
		})
		return code
	}
	for _, c := range data.Checks {
		fmt.Fprintln(stdout, checkRowLine(c))
	}
	if len(data.Checks) == 0 && len(warnings) > 0 {
		fmt.Fprintln(stdout, "check: "+warnings[len(warnings)-1])
	}
	if code != 0 && msg != "" {
		fmt.Fprintln(stdout, "check: "+msg)
	}
	return code
}

// checkFindingsNext derives the additive data.next remediation text (S4 of
// faust-agent-contract-ergonomics): one entry per finding row — a check
// measured and failed, a hole (not measured), an --only exclusion, an
// incomparable pair or two disagreeing observations (unstable). The entry
// carries the finding's own reason text when the row has one — the verdict's
// cause detail for not_measured/incomparable/unstable rows and for holes —
// and falls back to the row's name and status for a measured failure (the
// registration boilerplate is not the finding's reason). A finding-free run
// yields nil, so the additive key stays out and a clean run's bytes do not
// move.
func checkFindingsNext(rows []deltaCheckData) []string {
	var out []string
	for _, r := range rows {
		finding := r.HeadStatus == baseline.StatusFailed ||
			r.HeadStatus == baseline.StatusNotMeasured ||
			r.Attribution == baseline.NotMeasured ||
			r.Attribution == baseline.Incomparable ||
			r.Attribution == baseline.Unstable
		if !finding {
			continue
		}
		var text string
		switch {
		case r.Attribution == baseline.NotMeasured || r.Attribution == baseline.Incomparable || r.Attribution == baseline.Unstable:
			// The verdict's own cause text explains the finding.
			text = r.Detail
		case r.HeadStatus == baseline.StatusNotMeasured:
			// A hole carries its cause (a registration run overrides the
			// boilerplate with it); fall back to name and status.
			text = r.Detail
			if text == "" {
				text = r.Name + ": " + r.HeadStatus
			}
		default:
			// A measured failure: name and status.
			text = r.Name + ": " + r.HeadStatus
		}
		if text == "" {
			text = r.Name
		}
		out = append(out, text)
	}
	return out
}

// checkNext is the remediation hint: after a registration name both honest
// continuations instead of inviting a plain re-run that lands on the replay,
// measure again instead of replaying, or look at the JSON after a failure.
func checkNext(code int, base string) []NextEntry {
	switch {
	case base == checkBaseReplayed:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("jai_faust check --remeasure"),
			Description: "nothing was measured now: --remeasure measures the declared checks against the recorded base instead of replaying the record",
		}}
	case code == 3:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("jai_faust check"),
			Description: "a base is now recorded for this identity: after editing files, run `jai_faust check` to measure and attribute in one invocation; on the unchanged tree, run `jai_faust check --remeasure` for a verdict against this base",
		}}
	case code == 4:
		return []NextEntry{{
			By:          "agent",
			Command:     strPtr("jai_faust check --json"),
			Description: "re-run check after the next edit to see whether the failure moved",
		}}
	}
	return []NextEntry{}
}

// unmeasuredRecords counts the declared checks this run could not measure: a
// hole, which is never a base (S14/S25).
func unmeasuredRecords(records []baseline.CheckRecord) int {
	holes := 0
	for _, r := range records {
		if !r.Measured() {
			holes++
		}
	}
	return holes
}
