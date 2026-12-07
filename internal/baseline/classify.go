package baseline

// Classification (S18, S25.6, S28.2). Exactly this vocabulary, and no other:
//
//	newly_failing                  the base run passed and the head run fails
//	still_failing_same_output      both failed, same output digest
//	still_failing_changed_output   both failed, different output digest
//	still_failing_output_truncated both failed, the captured output was cut
//	fixed                          the base run failed and the head run passes
//	not_measured                   not executed, timed out or never started
//	incomparable                   the two runs cannot be compared at all
//	unstable                       the same identity measured twice, disagreeing
//
// Plus "passed" for the green case, which the S18 list does not name because
// it classifies failures and non-measurements; a green check still needs a
// word of its own and inventing a fancier one would be vocabulary drift.
//
// Three invariants are structural, not conventions:
//   - newly_failing is only reachable when the base run's status is passed;
//   - a check that was not measured in head comes out not_measured, never
//     newly_failing and never green;
//   - an identity measured twice is compared with itself, and a disagreement
//     is `unstable` — a fact about the measurement, never a cause: the tree did
//     not move between the two observations, so neither newly_failing nor fixed
//     nor still_failing_changed_output can be true of it (S28.2/S28.3).
//
// Truncation is a fourth (S25.6): the digest covers only the bytes that were
// kept, so two failed runs whose digests match cannot be called
// still_failing_same_output when either side was truncated. That case is
// still_failing_output_truncated, which is not clean either: equal digests over
// cut output prove nothing about the tail that changed.

import "fmt"

// The classification vocabulary (S18).
const (
	// Passed is the green case: measured and passing in both runs.
	Passed = "passed"
	// NewlyFailing: the base run passed, the head run fails.
	NewlyFailing = "newly_failing"
	// StillFailingSameOutput: both runs failed with the same output digest.
	StillFailingSameOutput = "still_failing_same_output"
	// StillFailingChangedOutput: both runs failed with different digests.
	StillFailingChangedOutput = "still_failing_changed_output"
	// StillFailingOutputTruncated: both runs failed and at least one of them
	// had its captured output cut at the cap, so equal digests cannot prove
	// the output is unchanged. Never clean (S25.6).
	StillFailingOutputTruncated = "still_failing_output_truncated"
	// Fixed: the base run failed, the head run passes.
	Fixed = "fixed"
	// NotMeasured: not executed, timed out, or never started. Never green.
	NotMeasured = "not_measured"
	// Incomparable: the two runs cannot be compared (different command, no
	// identity).
	Incomparable = "incomparable"
	// Unstable: the same identity was measured twice and the two observations
	// disagree. It is a fact about the measurement, not a cause: nothing in the
	// tree changed between them, so no edit can be blamed (S28.2/S28.3). Never
	// clean.
	Unstable = "unstable"
)

// Clean reports whether an attribution is a head pass measured in this run: the
// only thing a delta may exit 0 on (S25.1). `passed` and `fixed` qualify;
// everything else — a failure, an unmeasured check, an incomparable pair, equal
// digests over truncated output, or two disagreeing observations of one
// identity (S28.2) — does not.
func Clean(attribution string) bool {
	return attribution == Passed || attribution == Fixed
}

// Verdict is one check's attribution.
type Verdict struct {
	// Name is the check's declaration address.
	Name string
	// Cmd is the command the head run measured.
	Cmd string
	// Attribution is the S18 vocabulary term.
	Attribution string
	// Measured reports whether both runs were actually measured. A check that
	// is not measured is never green.
	Measured bool
	// Base and Head are the compared runs; either may be nil when absent.
	Base *CheckRecord
	Head *CheckRecord
	// Detail explains not_measured and incomparable verdicts.
	Detail string
}

// Classify attributes each declared check by comparing the recorded base run
// with the recorded head run.
func Classify(checks []Check, base, head Entry) []Verdict {
	baseByName := indexRecords(base.Checks)
	headByName := indexRecords(head.Checks)

	verdicts := make([]Verdict, 0, len(checks))
	for _, c := range checks {
		v := Verdict{Name: c.Name, Cmd: c.Cmd}
		b, hasBase := baseByName[c.Name]
		h, hasHead := headByName[c.Name]

		switch {
		case !hasBase:
			v.Attribution = NotMeasured
			v.Detail = "no base run recorded for this check"
		case b.Cmd != c.Cmd:
			// The declaration changed since the baseline was recorded:
			// comparing two different commands would attribute a failure to
			// an edit that never touched it.
			v.Attribution = Incomparable
			v.Detail = fmt.Sprintf("the base run measured a different command (%q); re-record the baseline", b.Cmd)
		case !hasHead:
			v.Attribution = NotMeasured
			v.Detail = "not measured in head"
		case !b.Measured():
			v.Attribution = NotMeasured
			v.Detail = "the base run was not measured" + detailSuffix(b.Detail)
		case !h.Measured():
			v.Attribution = NotMeasured
			v.Detail = "not measured in head" + detailSuffix(h.Detail)
		case base.Identity.Equal(head.Identity):
			// S28.2/S28.3: the two observations are of the same identity, so the
			// tree did not move between them. Agreement is still a verdict;
			// disagreement is instability, and no edit can be blamed for it.
			switch {
			case b.Status == StatusPassed && h.Status == StatusPassed:
				v.Attribution = Passed
			case b.Truncated || h.Truncated:
				v.Attribution = StillFailingOutputTruncated
				v.Detail = "the captured output was truncated on " + truncatedSide(b.Truncated, h.Truncated) +
					", so equal output digests cannot prove the output is unchanged"
			case b.Status == h.Status && b.OutputDigest == h.OutputDigest:
				v.Attribution = StillFailingSameOutput
			default:
				v.Attribution = Unstable
				v.Detail = fmt.Sprintf("two observations of the same identity disagree (base %s, head %s); nothing in the tree changed between them, so this is instability, not a cause",
					b.Status, h.Status)
			}
		case b.Status == StatusPassed && h.Status == StatusPassed:
			v.Attribution = Passed
		case b.Status == StatusPassed && h.Status == StatusFailed:
			// Requirement 4 / S18: reachable only because the base passed.
			v.Attribution = NewlyFailing
		case b.Status == StatusFailed && h.Status == StatusPassed:
			v.Attribution = Fixed
		case b.Truncated || h.Truncated:
			// S25.6: the digests only cover the bytes that were kept, so equal
			// digests over cut output cannot prove the output is unchanged.
			v.Attribution = StillFailingOutputTruncated
			v.Detail = "the captured output was truncated on " + truncatedSide(b.Truncated, h.Truncated) +
				", so equal output digests cannot prove the output is unchanged"
		case b.OutputDigest == h.OutputDigest:
			v.Attribution = StillFailingSameOutput
		default:
			v.Attribution = StillFailingChangedOutput
		}

		v.Measured = v.Attribution != NotMeasured && v.Attribution != Incomparable
		if hasBase {
			bCopy := b
			v.Base = &bCopy
		}
		if hasHead {
			hCopy := h
			v.Head = &hCopy
		}
		verdicts = append(verdicts, v)
	}
	return verdicts
}

// AllIncomparable attributes every declared check as incomparable: no identity
// could be computed, so nothing was measured and nothing may be green (S17).
func AllIncomparable(checks []Check, detail string) []Verdict {
	verdicts := make([]Verdict, 0, len(checks))
	for _, c := range checks {
		verdicts = append(verdicts, Verdict{
			Name: c.Name, Cmd: c.Cmd,
			Attribution: Incomparable, Measured: false, Detail: detail,
		})
	}
	return verdicts
}

func indexRecords(records []CheckRecord) map[string]CheckRecord {
	out := make(map[string]CheckRecord, len(records))
	for _, r := range records {
		out[r.Name] = r
	}
	return out
}

func detailSuffix(detail string) string {
	if detail == "" {
		return ""
	}
	return ": " + detail
}

// truncatedSide names which of the two compared runs had its output cut.
func truncatedSide(base, head bool) string {
	switch {
	case base && head:
		return "both sides"
	case base:
		return "the base run"
	default:
		return "the head run"
	}
}
