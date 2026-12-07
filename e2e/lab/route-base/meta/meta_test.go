package meta

import "testing"

func TestLabel(t *testing.T) {
	if got := Label("alpha"); got != "alpha" {
		t.Errorf("Label(alpha) = %q, want alpha", got)
	}
	if got := Label(""); got != "unnamed" {
		t.Errorf("Label(empty) = %q, want unnamed", got)
	}
}
