package guard

import (
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// RulesFromBoundaries converts a manifest's boundaries section into the guard
// rules the checks judge: the deny_commands and deny_paths lists plus their
// optional why documentation (T1) become the []Rule slices Compile,
// CheckCommands and CheckPaths consume. A pattern without why carries an
// empty Why, which the reason text then omits.
//
// This is the SINGLE SOURCE of the manifest-boundaries-to-rules conversion
// for the deny_commands and deny_paths sides: the CLI guard paths
// (internal/cli/guard.go and internal/cli/diff.go) and the MCP guard-verdict
// tool (internal/mcpserver/guard_verdict.go) all convert those two sides
// through this one function, so the surfaces cannot drift in how a
// deny_commands or deny_paths entry becomes a judged rule. It does NOT
// convert the other boundary sides: boundaries.deny_classes expansion (with
// its git_hooks hooksPath resolution) and boundaries.protected_paths
// matching remain at their call sites (internal/cli/diff.go).
//
// The pointer is nil-safe: a nil *manifest.Boundaries yields the same empty
// (non-nil) rule slices an empty Boundaries yields, so callers never need to
// normalize a nil section themselves.
func RulesFromBoundaries(b *manifest.Boundaries) (denyCommands, denyPaths []Rule) {
	if b == nil {
		b = &manifest.Boundaries{}
	}
	denyCommands = make([]Rule, 0, len(b.DenyCommands))
	for _, p := range b.DenyCommands {
		denyCommands = append(denyCommands, Rule{Pattern: p, Why: b.DenyCommandWhys[p]})
	}
	denyPaths = make([]Rule, 0, len(b.DenyPaths))
	for _, p := range b.DenyPaths {
		denyPaths = append(denyPaths, Rule{Pattern: p, Why: b.DenyPathWhys[p]})
	}
	return denyCommands, denyPaths
}
