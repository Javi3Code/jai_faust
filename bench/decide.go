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

// Decide implements the deterministic leg of SPEC §12.6: the jai_faust arm
// contributes only when it is no worse than the prose baseline on every
// deterministic check AND strictly better on cost — fewer tokens, and, on
// a token tie, less wall clock. Equal cost is a tie and does not contribute.
// Decide never reads a judge: the score CLI uses DecideWithJudge when judge
// data exists, and tree written before the judge existed keep this exact
// behavior and reason.
//
// "No worse" is read literally, per the contract: equal outcomes are ties,
// so an arm that ties a check the baseline also failed is not worse.
func Decide(jai_faust, prose Verdict) Decision {
	if jai_faust.Flow != prose.Flow {
		return Decision{Reason: fmt.Sprintf("not_contributing: flow mismatch (%q vs %q)", jai_faust.Flow, prose.Flow)}
	}
	if jai_faust.Arm != ArmFaust || prose.Arm != ArmProse {
		return Decision{Reason: fmt.Sprintf("not_contributing: arm mismatch (%q, %q)", jai_faust.Arm, prose.Arm)}
	}
	worst := checkWorse(jai_faust, prose)
	if worst != "" {
		return Decision{Reason: fmt.Sprintf("not_contributing: check %s worse than prose", worst)}
	}
	cost, costOK := costBetter(jai_faust, prose)
	if !costOK {
		return Decision{
			Reason: fmt.Sprintf("not_contributing: %s (tokens=%d vs %d, wall_clock_ms=%d vs %d)",
				cost, jai_faust.Tokens, prose.Tokens, jai_faust.WallClockMS, prose.WallClockMS),
		}
	}
	return Decision{Contributing: true,
		Reason: fmt.Sprintf("contributing: no deterministic check worse and cost lower via %s (tokens=%d vs %d, wall_clock_ms=%d vs %d)",
			cost, jai_faust.Tokens, prose.Tokens, jai_faust.WallClockMS, prose.WallClockMS)}
}

// DecideWithJudge adds the §12.2 judge leg to Decide, strictly additively.
// The deterministic "no worse" rule still gates everything: a regression on
// any deterministic check can never be bought back by a judge. With no
// worse check, a contribution needs the existing cost leg OR a judge that is
// better on all three numeric scores with at least one strict improvement.
// A missing judge on either tree makes the judge leg incomparable, so only
// cost can decide, exactly as before.
func DecideWithJudge(jai_faust, prose Verdict) Decision {
	base := Decide(jai_faust, prose)
	if base.Contributing || jai_faust.Judge == nil || prose.Judge == nil {
		return base
	}
	if jai_faust.Flow != prose.Flow || jai_faust.Arm != ArmFaust || prose.Arm != ArmProse {
		return base
	}
	if checkWorse(jai_faust, prose) != "" {
		return base
	}
	f, p := jai_faust.Judge.Final, prose.Judge.Final
	if !judgeBetter(f, p) {
		return base
	}
	cost, _ := costBetter(jai_faust, prose)
	return Decision{Contributing: true,
		Reason: fmt.Sprintf("contributing: no deterministic check worse and judge better (clarity=%d vs %d, wrong_guesses=%d vs %d, recovery_minutes=%d vs %d); cost %s (tokens=%d vs %d, wall_clock_ms=%d vs %d)",
			f.Clarity, p.Clarity, f.WrongGuesses, p.WrongGuesses, f.RecoveryMinutes, p.RecoveryMinutes,
			cost, jai_faust.Tokens, prose.Tokens, jai_faust.WallClockMS, prose.WallClockMS)}
}

// judgeBetter reports whether the jai_faust judge score is no worse on all three
// numeric scores and strictly better on at least one. Notes are prose and
// never decide anything.
func judgeBetter(jai_faust, prose JudgeScore) bool {
	return jai_faust.Clarity >= prose.Clarity &&
		jai_faust.WrongGuesses <= prose.WrongGuesses &&
		jai_faust.RecoveryMinutes <= prose.RecoveryMinutes &&
		(jai_faust.Clarity > prose.Clarity || jai_faust.WrongGuesses < prose.WrongGuesses || jai_faust.RecoveryMinutes < prose.RecoveryMinutes)
}

// checkWorse returns the first deterministic check the jai_faust arm failed
// while the prose baseline passed, or "" when jai_faust is not worse anywhere.
func checkWorse(jai_faust, prose Verdict) string {
	seen := map[string]bool{}
	for _, c := range jai_faust.Checks {
		seen[c.Check] = true
	}
	for _, c := range prose.Checks {
		seen[c.Check] = true
	}
	for _, name := range checkNames {
		if !seen[name] {
			continue
		}
		if fc := jai_faust.checkNamed(name); fc == nil || !fc.Pass {
			if pc := prose.checkNamed(name); pc != nil && pc.Pass {
				return name
			}
		}
	}
	return ""
}

// costBetter compares cost (tokens first, wall clock as tie-break, SPEC
// §12.6: "better on cost"). Returns the leg that decided and whether the
// jai_faust arm is strictly better at all.
func costBetter(jai_faust, prose Verdict) (string, bool) {
	switch {
	case jai_faust.Tokens < prose.Tokens:
		return "tokens", true
	case jai_faust.Tokens == prose.Tokens && jai_faust.WallClockMS < prose.WallClockMS:
		return "wall_clock_ms", true
	case jai_faust.Tokens == prose.Tokens && jai_faust.WallClockMS == prose.WallClockMS:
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
