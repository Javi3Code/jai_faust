package cli

// Index-level §3.5 uniqueness checks for read commands (T32/S10): when the
// machine index exists, validate and ls compare the manifest against the
// other indexed manifests and report name_not_unique / short_not_unique
// (SPEC §3.5). The index is a cache (invariant 10): when it is absent — or
// unreadable, in which case a warning is reported — the checks are skipped
// and the manifest is judged on its own. short_changed belongs to `jai_faust
// edit --force` (T33) and is not emitted here.

import (
	"fmt"
	"path/filepath"

	"github.com/Javi3Code/jai_faust/v2/internal/index"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// applyIndexUniqueness appends index-level uniqueness violations to res and
// returns any warnings. It mutates res.Violations/res.Warnings so the
// existing manifestFailure path reports exit 2 with the stable codes.
func applyIndexUniqueness(f flags, res *validate.Result) {
	if res.Manifest == nil || res.NotFound {
		return
	}
	idxPath := f.Index
	if idxPath == "" {
		idxPath = index.DefaultIndexPath()
	}
	idx, err := index.Load(idxPath)
	if err != nil {
		res.Warnings = append(res.Warnings,
			fmt.Sprintf("index_unreadable: %s: %s; uniqueness checks skipped", idxPath, err))
		return
	}
	if idx == nil {
		return // no index: the cache is empty, nothing to compare against
	}
	m := res.Manifest
	ownRoot := filepath.Dir(res.ManifestPath)
	if resolved, err := filepath.EvalSymlinks(ownRoot); err == nil {
		ownRoot = resolved
	}
	var issues []manifest.Issue
	for _, e := range idx.Entries {
		if e.Path == ownRoot {
			continue // the manifest's own entry is not a collision
		}
		if m.Short != "" && e.Short == m.Short {
			issues = append(issues, manifest.Issue{
				Code:    "short_not_unique",
				Message: fmt.Sprintf("short %q is also used by the manifest at %s", m.Short, e.Path),
				Field:   "short",
			})
		}
		if m.Name != "" && e.Name == m.Name {
			issues = append(issues, manifest.Issue{
				Code:    "name_not_unique",
				Message: fmt.Sprintf("name %q is also used by the manifest at %s", m.Name, e.Path),
				Field:   "name",
			})
		}
	}
	res.Violations = append(res.Violations, issues...)
}
