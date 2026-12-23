package manifest

// SPEC §14 capability lifecycle vocabulary drift pin (finding 5.2): the six
// lifecycle states live in capability_state.go "so the faces can never drift"
// — this table pins the exact string value of every constant, so a rename or a
// value change that would desync the faces from §14 fails the build. The
// constants are legitimate §14 documentation even where no face emits them
// yet (exposed/applied/verified are consumption states, §14.1); the test
// guards the vocabulary, not the emission.

import "testing"

func TestLifecycleVocabularyPinsSection14States(t *testing.T) {
	cases := []struct {
		constant string
		got      string
		want     string
	}{
		{"LifecycleDeclared", LifecycleDeclared, "declared"},
		{"LifecycleResolved", LifecycleResolved, "resolved"},
		{"LifecycleAuthorized", LifecycleAuthorized, "authorized"},
		{"LifecycleExposed", LifecycleExposed, "exposed"},
		{"LifecycleApplied", LifecycleApplied, "applied"},
		{"LifecycleVerified", LifecycleVerified, "verified"},
	}
	seen := map[string]bool{}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s = %q, want %q (the §14 vocabulary must not drift)", tc.constant, tc.got, tc.want)
		}
		if seen[tc.want] {
			t.Errorf("duplicate §14 state %q: the six states must be distinct", tc.want)
		}
		seen[tc.want] = true
	}
}
