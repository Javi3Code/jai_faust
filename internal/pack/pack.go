// Package pack owns language pack definitions for `jai_faust init --pack <lang>`.
// Packs are pure data: no prose, no generation, only observable facts about
// what commands a typical repo in each ecosystem runs. Each pack declares:
//   - a stack token (e.g. "go", "python")
//   - marker files that must exist in the repo (honest rule: the pack must match
//     observable evidence, or we exit 2 with a clear message)
//   - build/test commands (factual, not aspirational)
//   - lint commands when the ecosystem has a canonical tool
//
// Packs are used by init to generate a scaffold without relying solely on
// go.mod sniffing: a fresh repo gets a factual scaffold in one command.
package pack

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Pack is a language pack definition: stack token, marker files (must exist),
// and the commands the scaffold should carry. All fields are data, not prose.
type Pack struct {
	Name     string   // stack token, e.g. "go"
	Markers  []string // marker files that must exist in the repo root (any one is sufficient)
	Build    string   // build command
	Test     string   // test command
	Lint     string   // lint command (optional; omitted when empty)
	Comments string   // setup hint (not emitted; informational only)
}

// packs is the registry of known packs. The keys are the --pack values.
var packs = map[string]*Pack{
	"go": {
		Name:     "go",
		Markers:  []string{"go.mod"},
		Build:    "go build ./...",
		Test:     "go test ./...",
		Lint:     "", // golangci-lint is common but not universal; omitted to stay factual
		Comments: "Uses go build/test. Add lint command if you use golangci-lint.",
	},
	"python": {
		Name:     "python",
		Markers:  []string{"pyproject.toml", "requirements.txt", "setup.py"},
		Build:    "python -m build",
		Test:     "python -m pytest",
		Lint:     "", // linters vary (black, ruff, flake8); omitted to stay factual
		Comments: "Uses pytest for testing. Add lint command if you use a linter.",
	},
	"node": {
		Name:     "node",
		Markers:  []string{"package.json"},
		Build:    "npm install",
		Test:     "npm test",
		Lint:     "", // linters vary (eslint, prettier); omitted to stay factual
		Comments: "Uses npm for package management and testing.",
	},
	"rust": {
		Name:     "rust",
		Markers:  []string{"Cargo.toml"},
		Build:    "cargo build",
		Test:     "cargo test",
		Lint:     "", // clippy is common but not always configured; omitted
		Comments: "Uses cargo build/test.",
	},
}

// Names returns the sorted list of valid pack names for error messages.
func Names() []string {
	names := make([]string, 0, len(packs))
	for name := range packs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Get returns the pack with the given name, or nil if it does not exist.
func Get(name string) *Pack {
	return packs[name]
}

// Valid reports whether name is a known pack name.
func Valid(name string) bool {
	_, ok := packs[name]
	return ok
}

// CheckMarkers reports whether the pack's marker files exist in repoRoot.
// At least one of the markers must exist for the pack to be valid. Returns
// the marker that was found, or "" if none were found.
func CheckMarkers(p *Pack, repoRoot string) string {
	for _, marker := range p.Markers {
		path := filepath.Join(repoRoot, marker)
		if _, err := os.Stat(path); err == nil {
			return marker
		}
	}
	return ""
}

// MarkerErrorMessage returns the error message when no markers are found.
func MarkerErrorMessage(p *Pack, repoRoot string) string {
	foundMarkers := []string{}
	for _, marker := range p.Markers {
		path := filepath.Join(repoRoot, marker)
		if _, err := os.Stat(path); err == nil {
			foundMarkers = append(foundMarkers, marker)
		}
	}
	if len(foundMarkers) == 0 {
		return fmt.Sprintf("pack %q requires at least one of these files to exist: %s",
			p.Name, strings.Join(p.Markers, ", "))
	}
	return ""
}
