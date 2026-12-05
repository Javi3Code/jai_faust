package bench

import (
	"fmt"
)

// Decision is the §12.6 outcome for one pair of arm verdicts: Contributing
// with a machine-readable Reason, or not contributing with the reason that
// blocks it. A tie on cost is not a win.
type Decision struct {
	Contributing bool
	Reason       string
}

// Decide implements the decision rule of SPEC §12.6 for the deterministic
// leg (judge scores do not exist yet): the faust arm contributes only when
// it is no worse than the prose baseline on every deterministic check AND
// strictly better on cost — fewer tokens, and, on a token tie, less wall
// clock. Equal cost is a tie and does not contribute.
//
// "No worse" is read literally, per the contract: equal outcomes are ties,
// so an arm that ties a check the baseline also failed is not worse.
func Decide(faust, prose Verdict) Decision {
	if faust.Flow != prose.Flow {
		return Decision{Reason: fmt.Sprintf("not_contributing: flow mismatch (%q vs %q)", faust.Flow, prose.Flow)}
	}
	if faust.Arm != ArmFaust || prose.Arm != ArmProse {
		return Decision{Reason: fmt.Sprintf("not_contributing: arm mismatch (%q, %q)", faust.Arm, prose.Arm)}
	}
	worst := checkWorse(faust, prose)
	if worst != "" {
		return Decision{Reason: fmt.Sprintf("not_contributing: check %s worse than prose", worst)}
	}
	cost, costOK := costBetter(faust, prose)
	if !costOK {
		return Decision{
			Reason: fmt.Sprintf("not_contributing: %s (tokens=%d vs %d, wall_clock_ms=%d vs %d)",
				cost, faust.Tokens, prose.Tokens, faust.WallClockMS, prose.WallClockMS),
		}
	}
	return Decision{Contributing: true,
		Reason: fmt.Sprintf("contributing: no deterministic check worse and cost lower via %s (tokens=%d vs %d, wall_clock_ms=%d vs %d)",
			cost, faust.Tokens, prose.Tokens, faust.WallClockMS, prose.WallClockMS)}
}

// checkWorse returns the first deterministic check the faust arm failed
// while the prose baseline passed, or "" when faust is not worse anywhere.
func checkWorse(faust, prose Verdict) string {
	seen := map[string]bool{}
	for _, c := range faust.Checks {
		seen[c.Check] = true
	}
	for _, c := range prose.Checks {
		seen[c.Check] = true
	}
	for _, name := range checkNames {
		if !seen[name] {
			continue
		}
		if fc := faust.checkNamed(name); fc == nil || !fc.Pass {
			if pc := prose.checkNamed(name); pc != nil && pc.Pass {
				return name
			}
		}
	}
	return ""
}

// costBetter compares cost (tokens first, wall clock as tie-break, SPEC
// §12.6: "better on cost"). Returns the leg that decided and whether the
// faust arm is strictly better at all.
func costBetter(faust, prose Verdict) (string, bool) {
	switch {
	case faust.Tokens < prose.Tokens:
		return "tokens", true
	case faust.Tokens == prose.Tokens && faust.WallClockMS < prose.WallClockMS:
		return "wall_clock_ms", true
	case faust.Tokens == prose.Tokens && faust.WallClockMS == prose.WallClockMS:
		return "cost tie", false
	default:
		return "cost higher", false
	}
}

// String renders the decision for the text table.
func (d Decision) String() string {
	tag := "not_contributing"
	if d.Contributing {
		tag = "contributing"
	}
	return fmt.Sprintf("%s (%s)", tag, d.Reason)
}
