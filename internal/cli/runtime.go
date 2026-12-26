package cli

// up / down / status manage the declared services of jai_faust.yml (T34/S10,
// SPEC §4.3 rows). The runtime lives in internal/runtime
// (faust-external-review-consolidation T4/S5): these commands are thin
// delegations through runtimeHost, so the CLI keeps the command tree and the
// exit-code contract while the runtime stays an optional package.

import (
	"io"

	"github.com/Javi3Code/jai_faust/v2/internal/runtime"
)

func runUp(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	h := &runtimeHost{f: f, prog: prog, stdout: stdout, stderr: stderr}
	return runtime.Up(h, positional)
}

func runDown(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	h := &runtimeHost{f: f, prog: prog, stdout: stdout, stderr: stderr}
	return runtime.Down(h, positional)
}

func runStatus(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	h := &runtimeHost{f: f, prog: prog, stdout: stdout, stderr: stderr}
	return runtime.Status(h, positional)
}
