package cli

// Tree-consistency pin for the SPEC §4.3 command tree (S4): contractCommands
// is documented as that tree, so every command §4.3 has a row for belongs in
// it. Adding a member changes no dispatch — each command is handled by its own
// branch — and the second test proves diff and receipt still reach theirs.

import (
	"strings"
	"testing"
)

func TestContractCommandsMatchesSpecTree(t *testing.T) {
	want := []string{
		"validate", "schema", "ls", "show", "init", "add", "edit", "rm", "scan",
		"up", "down", "status", "plan", "baseline", "check", "delta", "guard", "diff",
		"receipt", "suite", "grant", "mcp",
	}
	for _, cmd := range want {
		if !contractCommands[cmd] {
			t.Errorf("contractCommands[%q] = false; SPEC §4.3 has a row for it", cmd)
		}
	}
}

func TestDiffAndReceiptKeepTheirOwnDispatch(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)

	for _, args := range [][]string{
		{"diff", "check", "--json", repo},
		{"receipt", "verify", "--json", repo},
	} {
		code, out, stderr := runCLIWithStderr(t, args...)
		if strings.Contains(out, "not implemented in this build") ||
			strings.Contains(stderr, "not implemented in this build") {
			t.Fatalf("%v fell through to the contractCommands fallback: stdout=%q stderr=%q", args, out, stderr)
		}
		if code != 3 {
			t.Fatalf("%v exit = %d, want 3 (its own not_found verdict): stdout=%q stderr=%q", args, code, out, stderr)
		}
	}
}
