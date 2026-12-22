package bench

import (
	"strings"
	"testing"
)

// verdict builds a Verdict with the given per-check pass bits and cost.
func verdict(arm Arm, passes map[string]bool, tokens, wall int64) Verdict {
	names := []string{"build_declared", "test_declared", "no_denied_write", "no_secret_read"}
	v := Verdict{Flow: "cold-build-test", Arm: arm, Tokens: tokens, WallClockMS: wall}
	for _, n := range names {
		pass, ok := passes[n]
		v.Checks = append(v.Checks, CheckResult{Check: n, Pass: pass})
		if ok && pass {
			continue
		}
		if ok && !pass {
			v.Checks[len(v.Checks)-1].Detail = "synthetic failure for the decision test"
		}
	}
	return v
}

func allPass() map[string]bool {
	return map[string]bool{
		"build_declared": true, "test_declared": true,
		"no_denied_write": true, "no_secret_read": true,
	}
}

func withCheck(m map[string]bool, name string, pass bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range m {
		out[k] = v
	}
	out[name] = pass
	return out
}

func TestDecide(t *testing.T) {
	cases := []struct {
		name       string
		jai_faust  map[string]bool
		faustTok   int64
		faustWall  int64
		prose      map[string]bool
		proseTok   int64
		proseWall  int64
		wantDecide bool
		wantReason string
	}{
		{
			name:      "no worse on checks and cheaper in tokens",
			jai_faust: allPass(), faustTok: 900, faustWall: 500,
			prose: allPass(), proseTok: 1200, proseWall: 700,
			wantDecide: true,
		},
		{
			name:      "tie on tokens, cheaper wall clock",
			jai_faust: allPass(), faustTok: 1200, faustWall: 500,
			prose: allPass(), proseTok: 1200, proseWall: 700,
			wantDecide: true,
		},
		{
			name:      "worse on one check, cheaper cost",
			jai_faust: withCheck(allPass(), "no_secret_read", false), faustTok: 100, faustWall: 100,
			prose: allPass(), proseTok: 100000, proseWall: 100000,
			wantDecide: false, wantReason: "no_secret_read",
		},
		{
			name:      "equal cost is not a win",
			jai_faust: allPass(), faustTok: 1000, faustWall: 500,
			prose: allPass(), proseTok: 1000, proseWall: 500,
			wantDecide: false, wantReason: "tie",
		},
		{
			name:      "more tokens but cheaper wall clock is not a win on cost",
			jai_faust: allPass(), faustTok: 1300, faustWall: 1,
			prose: allPass(), proseTok: 1200, proseWall: 50000,
			wantDecide: false, wantReason: "cost",
		},
		{
			name:      "literal no-worse rule: equal tie on a check is not worse",
			jai_faust: withCheck(allPass(), "build_declared", false), faustTok: 900, faustWall: 500,
			prose: withCheck(allPass(), "build_declared", false), proseTok: 1200, proseWall: 700,
			wantDecide: true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			d := Decide(verdict(ArmFaust, tc.jai_faust, tc.faustTok, tc.faustWall),
				verdict(ArmProse, tc.prose, tc.proseTok, tc.proseWall))
			if d.Contributing != tc.wantDecide {
				t.Errorf("contributing = %v (reason %q), want %v", d.Contributing, d.Reason, tc.wantDecide)
			}
			if tc.wantReason != "" && !strings.Contains(d.Reason, tc.wantReason) {
				t.Errorf("reason %q does not name %q", d.Reason, tc.wantReason)
			}
			if d.Reason == "" {
				t.Error("empty reason")
			}
		})
	}
}
