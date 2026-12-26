package cli

import (
	"io"

	"github.com/Javi3Code/jai_faust/v2/internal/schema"
)

// runSchema serves the whole contract as exactly one faust/v1 envelope on
// stdout (SPEC §4.3): command tree, exit-code registry, error/violation-code
// registry, and the JSON Schema of jai_faust.yml. Pure read: reads no manifest,
// needs no repository, spawns nothing, and is byte-identical on repeat. The
// dispatcher enforces --json, so stdout is always the envelope.
func runSchema(stdout io.Writer) int {
	writeJSON(stdout, Envelope{
		Schema:   "faust/v1",
		Command:  "schema",
		OK:       true,
		Data:     schema.Build(),
		Warnings: []string{},
		Error:    nil,
		Meta:     Meta{ExitCode: 0},
		Next:     []NextEntry{},
	})
	return 0
}
