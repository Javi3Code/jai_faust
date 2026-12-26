package cli

// launch implements `jai_faust launch <name>` (v5 provisioning W4a of
// odd/tasks/faust-v5-provisioning.md, decisions D1/D2, S1-S5): the grant-gated
// spawn of one declared agent. The runtime lives in internal/runtime
// (faust-external-review-consolidation T4/S5): this command is a thin
// delegation through runtimeHost, so the CLI keeps the command tree and the
// exit-code contract while the runtime stays an optional package.

import (
	"io"

	"github.com/Javi3Code/jai_faust/v2/internal/runtime"
)

func runLaunch(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	h := &runtimeHost{f: f, prog: prog, stdout: stdout, stderr: stderr}
	return runtime.Launch(h, positional)
}
