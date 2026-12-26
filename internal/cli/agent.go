package cli

// agent implements `jai_faust agent [path]` (harness-major T4 of
// odd/tasks/faust-harness-major.md, Spec S4): the minimal, ISOLATED,
// NON-RESIDENT companion surface that helps with faust install/config. It
// derives the guidance from the current manifest (read-only) and prints it:
// it never starts a daemon, never spawns a long-lived process, never writes
// into .git/ (invariant 11), never touches grants, capabilities or
// fingerprints, and makes no network call (invariant 9).
//
// The surface is additive: a manifest without any companion config still
// works (minimal guidance, exit 0), no existing output changes, and the
// exit codes come from the existing six (SPEC §4.4): 0 ok, 1 usage (too many
// arguments), 2 config_invalid (invalid manifest), 3 not_found (no manifest).
// Idempotency: a pure read — two runs against the same manifest are
// byte-identical and the repository tree never changes.

import (
	"fmt"
	"io"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/agent"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// runAgent resolves and validates the manifest, derives the companion
// guidance and serves it: text by default, one faust/v1 envelope with --json.
// positional holds at most one path (the manifest location or a repository
// directory; default: ./jai_faust.yml), the same resolution `validate` uses;
// the command token is already stripped by the dispatcher.
func runAgent(f flags, prog string, positional []string, stdout, stderr io.Writer) int {
	if len(positional) > 1 {
		return usageError(prog, f, "too many arguments: "+strings.Join(positional, " "), "agent", stdout, stderr)
	}
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure("agent", f, res, stdout); code != 0 {
		return code
	}
	m := res.Manifest
	if m == nil {
		return usageError(prog, f, "internal: manifest is nil after validation", "agent", stdout, stderr)
	}

	guide := agent.Derive(m)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "agent",
			OK:       true,
			Data:     guide,
			Warnings: nonNil(res.Warnings),
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	fmt.Fprint(stdout, agent.RenderText(guide))
	return 0
}
