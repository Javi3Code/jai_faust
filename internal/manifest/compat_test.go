package manifest_test

// Historical compatibility suite (odd/tasks/faust-lts-consolidation T3, S5):
// a fixture per released version line under testdata/compat/vX.Y/manifest.yml,
// each a representative manifest of the shape the code at that tag accepted.
// The contract under test: the CURRENT code accepts every historical
// compatible document, validates it clean, and preserves its meaning —
// decode → validate → encode → re-decode yields the same parsed structure and
// a byte-stable re-encode. The external review's goal (S5): "comprobar que la
// v2 puede interpretar los documentos históricos compatibles sin cambiar su
// significado".
//
// The suite lives in the external test package because it drives the public
// surface (manifest.Parse/Encode + validate.Run); importing validate from
// package manifest would be an import cycle.

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// compatFixture is one historical fixture: the version line it represents and
// its directory under testdata/compat.
type compatFixture struct {
	version string // version line, e.g. "1.0"
	dir     string // fixture directory under testdata/compat, e.g. "v1.0"
}

// compatFixtures covers every released version line v1.0.0 … v1.8.0.
// v1.1 and v1.2 carry the same manifest shape as v1.0 (the internal/manifest
// package is identical across those tags), and v1.5 the same as v1.4; their
// fixtures still differ in content and exercise additional era-appropriate
// forms, so every line has its own committed document.
var compatFixtures = []compatFixture{
	{"1.0", "v1.0"},
	{"1.1", "v1.1"},
	{"1.2", "v1.2"},
	{"1.3", "v1.3"},
	{"1.4", "v1.4"},
	{"1.5", "v1.5"},
	{"1.6", "v1.6"},
	{"1.7", "v1.7"},
	{"1.8", "v1.8"},
}

func compatFixturePath(dir string) string {
	return filepath.Join("..", "..", "testdata", "compat", dir, "manifest.yml")
}

// TestCompatFixturesPreserveMeaning is the core assertion: the current code
// accepts, validates and preserves every historical compatible manifest.
func TestCompatFixturesPreserveMeaning(t *testing.T) {
	for _, fx := range compatFixtures {
		t.Run("v"+fx.version, func(t *testing.T) {
			data, err := os.ReadFile(compatFixturePath(fx.dir))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}

			// 1. The current parser accepts the historical document.
			m, issues := manifest.Parse(data)
			if len(issues) != 0 {
				t.Fatalf("Parse issues for %s fixture: %+v", fx.dir, issues)
			}
			if m == nil {
				t.Fatalf("Parse returned no manifest for %s fixture", fx.dir)
			}

			// 2. The semantic validation layer accepts it too. Run it in a
			// hermetic repo dir: the fixture copied as jai_faust.yml (which
			// also satisfies the path field's repo-root check) plus every
			// path the document declares that validate judges for existence.
			home := t.TempDir()
			cfg := filepath.Join(home, "config")
			if err := os.MkdirAll(cfg, 0o755); err != nil {
				t.Fatalf("mkdir config: %v", err)
			}
			t.Setenv("HOME", home)
			t.Setenv("FAUST_CONFIG_DIR", cfg)

			repo := t.TempDir()
			manifestPath := filepath.Join(repo, "jai_faust.yml")
			if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
				t.Fatalf("write fixture into repo dir: %v", err)
			}
			materializeDeclaredPaths(t, repo, m)

			res := validate.Run(validate.Options{ManifestPath: manifestPath})
			if len(res.Violations) != 0 {
				t.Fatalf("validate violations for %s fixture: %+v", fx.dir, res.Violations)
			}

			// 3. Re-encode: the document round-trips through the canonical
			// encoder without losing meaning.
			encoded, err := manifest.Encode(m)
			if err != nil {
				t.Fatalf("Encode: %v", err)
			}
			m2, issues := manifest.Parse(encoded)
			if len(issues) != 0 {
				t.Fatalf("re-Parse issues for %s fixture:\n%v\nencoded:\n%s", fx.dir, issues, encoded)
			}

			// 4. Semantic content preserved: the re-decoded document is the
			// same parsed structure.
			if !reflect.DeepEqual(m, m2) {
				t.Fatalf("re-decoded manifest differs from the original for %s fixture:\norig:  %+v\nround: %+v", fx.dir, m, m2)
			}

			// 5. The re-encode is byte-stable (idempotent canonical form).
			encoded2, err := manifest.Encode(m2)
			if err != nil {
				t.Fatalf("re-Encode: %v", err)
			}
			if string(encoded2) != string(encoded) {
				t.Fatalf("re-encode not byte-stable for %s fixture:\nfirst:\n%s\nsecond:\n%s", fx.dir, encoded, encoded2)
			}
		})
	}
}

// TestCompatFixturesRejectUnknownFields pins the strict-decode side on
// current code: an unknown top-level member is rejected with unknown_field
// for every historical fixture. The historical fixtures themselves use only
// fields that existed at their version, so acceptance (above) and strictness
// (here) together state the compatibility contract: current code accepts
// exactly the documented historical shapes and nothing more.
func TestCompatFixturesRejectUnknownFields(t *testing.T) {
	for _, fx := range compatFixtures {
		t.Run("v"+fx.version, func(t *testing.T) {
			data, err := os.ReadFile(compatFixturePath(fx.dir))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			poisoned := append(append([]byte{}, data...), []byte("\ncompat_unknown_member: 1\n")...)
			_, issues := manifest.Parse(poisoned)
			found := false
			for _, iss := range issues {
				if iss.Code == "unknown_field" {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("strict decode did not reject the unknown member for %s fixture; issues: %+v", fx.dir, issues)
			}
		})
	}
}

// materializeDeclaredPaths creates, inside the hermetic repo dir, every path
// the manifest declares that validate.Run judges for existence: context.docs,
// procedures[].path, hooks script paths (the shorthand form), tooling.skills
// and tooling.subagents[].path. The composition.refs member is deliberately
// not materialized: validate does not judge it, and the suite never resolves
// composition.
func materializeDeclaredPaths(t *testing.T, repo string, m *manifest.Manifest) {
	t.Helper()
	var paths []string
	if m.Context != nil {
		paths = append(paths, m.Context.Docs...)
	}
	for _, p := range m.Procedures {
		if p.Path != "" {
			paths = append(paths, p.Path)
		}
	}
	if m.Hooks != nil {
		for _, e := range []*manifest.HookEntry{m.Hooks.PreCommit, m.Hooks.PrePush, m.Hooks.Ci} {
			if e != nil && e.Shorthand != "" {
				paths = append(paths, e.Shorthand)
			}
		}
	}
	if m.Tooling != nil {
		paths = append(paths, m.Tooling.Skills...)
		for _, sa := range m.Tooling.Subagents {
			if sa.Path != "" {
				paths = append(paths, sa.Path)
			}
		}
	}
	for _, rel := range paths {
		full := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir for declared path %q: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte("# fixture placeholder\n"), 0o644); err != nil {
			t.Fatalf("write declared path %q: %v", rel, err)
		}
	}
}
