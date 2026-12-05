package bench

import (
	"fmt"
	"slices"
)

// ArmSummary aggregates the deterministic checks and the cost of one arm
// across every scored run. Numbers come from verdicts only; the bench
// never invents a run.
type ArmSummary struct {
	Arm          Arm
	Runs         int
	ChecksPassed map[string]int
	MeanTokens   float64
	MeanWallMS   float64
}

// Aggregate collapses verdicts into per-arm summaries, faust before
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
		s := &ArmSummary{Arm: arm, ChecksPassed: map[string]int{}}
		arms = append(arms, s)
		return s
	}
	for _, v := range verdicts {
		s := upsert(v.Arm)
		s.Runs++
		s.MeanTokens += float64(v.Tokens)
		s.MeanWallMS += float64(v.WallClockMS)
		for _, n := range checkNames {
			if c := v.checkNamed(n); c != nil && c.Pass {
				s.ChecksPassed[n]++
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

// Format renders one aggregate row for the text table.
func (s ArmSummary) Format() string {
	checks := ""
	for _, n := range checkNames {
		checks += fmt.Sprintf(" %s=%d/%d", n, s.ChecksPassed[n], s.Runs)
	}
	return fmt.Sprintf("%s runs=%d mean_tokens=%.0f mean_wall_ms=%.0f%s",
		s.Arm, s.Runs, s.MeanTokens, s.MeanWallMS, checks)
}
