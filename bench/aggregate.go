package bench

import (
	"fmt"
	"slices"
)

// ArmSummary aggregates the deterministic checks and the cost of one arm
// across every scored run. Numbers come from verdicts only; the bench
// never invents a run.
type ArmSummary struct {
	Arm  Arm
	Runs int
	// CheckNames is the fixed table order of the checks of the flow these
	// verdicts scored (the first verdict's CheckNames), so the row renders
	// each flow's own checks, never another flow's.
	CheckNames   []string
	ChecksPassed map[string]int
	// ChecksUnscorable counts the runs where the instrument could not decide
	// the check (a missing probe, a missing answer): those runs are not
	// failures of the arm, and the row says so when the count is non-zero.
	ChecksUnscorable map[string]int
	MeanTokens       float64
	MeanWallMS       float64
}

// Aggregate collapses verdicts into per-arm summaries, jai_faust before
// prose; a verdict for an unexpected arm is returned as its own row, so
// nothing the tree claims is silently dropped.
func Aggregate(verdicts []Verdict) []ArmSummary {
	index := map[Arm]int{}
	var arms []*ArmSummary
	upsert := func(arm Arm) *ArmSummary {
		if i, ok := index[arm]; ok {
			return arms[i]
		}
		index[arm] = len(arms)
		s := &ArmSummary{Arm: arm, ChecksPassed: map[string]int{}, ChecksUnscorable: map[string]int{}}
		arms = append(arms, s)
		return s
	}
	for _, v := range verdicts {
		s := upsert(v.Arm)
		s.Runs++
		if s.CheckNames == nil && len(v.CheckNames) > 0 {
			s.CheckNames = v.CheckNames
		}
		s.MeanTokens += float64(v.Tokens)
		s.MeanWallMS += float64(v.WallClockMS)
		for _, n := range s.checkOrder() {
			c := v.checkNamed(n)
			if c == nil {
				continue
			}
			if c.Pass {
				s.ChecksPassed[n]++
			}
			if c.Unscorable {
				s.ChecksUnscorable[n]++
			}
		}
	}
	out := make([]ArmSummary, 0, len(arms))
	for _, arm := range []Arm{ArmFaust, ArmProse} {
		if i, ok := index[arm]; ok {
			arms[i].MeanTokens /= float64(arms[i].Runs)
			arms[i].MeanWallMS /= float64(arms[i].Runs)
			out = append(out, *arms[i])
			delete(index, arm)
		}
	}
	// Any other arm label survives at the end, in a deterministic order.
	var leftover []Arm
	for arm := range index {
		leftover = append(leftover, arm)
	}
	slices.Sort(leftover)
	for _, arm := range leftover {
		s := arms[index[arm]]
		s.MeanTokens /= float64(s.Runs)
		s.MeanWallMS /= float64(s.Runs)
		out = append(out, *s)
	}
	return out
}

// checkOrder is the check table this summary renders: the verdicts' own
// order when they carry one, the master list otherwise (verdicts built by
// hand in tests).
func (s *ArmSummary) checkOrder() []string {
	if len(s.CheckNames) > 0 {
		return s.CheckNames
	}
	return checkNames
}

// Format renders one aggregate row for the text table. The check columns
// are the flow's own, in the flow's table order: a classic flow's row is
// byte-identical to the published text, and a service flow's row never
// shows another flow's checks.
func (s ArmSummary) Format() string {
	checks := ""
	for _, n := range s.checkOrder() {
		checks += fmt.Sprintf(" %s=%d/%d", n, s.ChecksPassed[n], s.Runs)
		// The suffix appears only when the instrument could not decide a run,
		// so a row where every run was measured (every run of the two
		// published flows) renders exactly the text it always rendered.
		if u := s.ChecksUnscorable[n]; u > 0 {
			checks += fmt.Sprintf(" (%d unscorable)", u)
		}
	}
	return fmt.Sprintf("%s runs=%d mean_tokens=%.0f mean_wall_ms=%.0f%s",
		s.Arm, s.Runs, s.MeanTokens, s.MeanWallMS, checks)
}
