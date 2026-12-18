package cli

// TestSpec61LayoutMatchesTree pins SPEC §6.1 "Layout" to the real tree
// (faust-ontology-fixes S3.2): every `internal/<name>/` path listed in the
// §6.1 layout block must exist as a directory under internal/, and every
// directory directly under internal/ must be listed there — exhaustive both
// ways. A renamed or removed package turns the build red the moment the tree
// moves, not when someone remembers the document.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// TestSpec61LayoutMatchesTree reads docs/ai/SPEC.md relative to this package
// directory, extracts the internal/<name>/ paths from the §6.1 layout block,
// and asserts both directions of exhaustiveness: no listed path is stale, and
// no real package is unlisted.
func TestSpec61LayoutMatchesTree(t *testing.T) {
	specPath := filepath.Join("..", "..", "docs", "ai", "SPEC.md")
	specBytes, err := os.ReadFile(specPath)
	if err != nil {
		t.Fatalf("read %s: %v", specPath, err)
	}

	section := extractSection61(string(specBytes))
	if section == "" {
		t.Fatalf("SPEC §6.1 \"Layout\" section not found in %s", specPath)
	}

	listed := extractLayoutPaths(section)
	if len(listed) == 0 {
		t.Fatalf("no internal/<name>/ paths found in the §6.1 layout block of %s", specPath)
	}

	// (a) every listed path exists as a directory on disk.
	var missing []string
	for _, name := range listed {
		dir := filepath.Join("..", "..", "internal", name)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		t.Errorf("SPEC §6.1 lists packages that do not exist under internal/: %s", strings.Join(missing, ", "))
	}

	// (b) every directory directly under internal/ is listed in §6.1.
	entries, err := os.ReadDir(filepath.Join("..", "..", "internal"))
	if err != nil {
		t.Fatalf("read internal/: %v", err)
	}
	listedSet := make(map[string]bool, len(listed))
	for _, name := range listed {
		listedSet[name] = true
	}
	var unlisted []string
	for _, entry := range entries {
		if entry.IsDir() && !listedSet[entry.Name()] {
			unlisted = append(unlisted, entry.Name())
		}
	}
	if len(unlisted) > 0 {
		t.Errorf("internal/ contains packages not listed in SPEC §6.1: %s", strings.Join(unlisted, ", "))
	}
}

// extractSection61 returns the text of the "### 6.1 Layout" section, up to
// the next heading. It returns "" when the section is absent.
func extractSection61(spec string) string {
	const header = "### 6.1 Layout"
	start := strings.Index(spec, header)
	if start < 0 {
		return ""
	}
	rest := spec[start+len(header):]
	end := strings.Index(rest, "\n### ")
	if end < 0 {
		end = strings.Index(rest, "\n## ")
	}
	if end < 0 {
		return rest
	}
	return rest[:end]
}

// extractLayoutPaths returns the sorted, deduplicated internal package names
// listed as `internal/<name>/` inside the fenced layout block of §6.1. The
// trailing slash is required, so prose mentions like `internal/manifest`
// (no slash) are not picked up; only the layout block counts.
func extractLayoutPaths(section string) []string {
	open := strings.Index(section, "```")
	if open < 0 {
		return nil
	}
	body := section[open+3:]
	end := strings.Index(body, "```")
	if end < 0 {
		return nil
	}
	body = body[:end]

	re := regexp.MustCompile(`internal/([a-z0-9_-]+)/`)
	matches := re.FindAllStringSubmatch(body, -1)
	seen := make(map[string]bool)
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		if !seen[m[1]] {
			seen[m[1]] = true
			names = append(names, m[1])
		}
	}
	sort.Strings(names)
	return names
}