package testgen

// generator_test.go — pins the validity contract of LargeManifest with a
// plain (non-bench) test, so the contract the generator documents — every
// entry valid, manifest.Parse reports no issues, validate.Run reports no
// violations and no warnings — is enforced by the normal test run, not only
// inside the bench-only helpers that consume it (internal/validate's
// BenchmarkRunLarge).
//
// The hermetic setup mirrors internal/validate/validate_test.go: a temp
// HOME and FAUST_CONFIG_DIR so the machine config is never the real one, and
// a temp repo dir with a .git marker so the path field's repo-root check
// passes. It is cheap (three temp dirs, one file write) and non-circular:
// internal/validate does not import internal/testgen outside its own test
// files, so this test exercises the generator through the public faces
// (manifest.Parse and validate.Run) exactly as a consumer would.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// TestLargeManifestParsesClean asserts the generator's first documented
// contract: manifest.Parse reports zero issues on LargeManifest's bytes.
func TestLargeManifestParsesClean(t *testing.T) {
	if _, issues := manifest.Parse(LargeManifest()); len(issues) != 0 {
		t.Fatalf("LargeManifest must parse with zero issues, got %+v", issues)
	}
}

// TestLargeManifestValidatesClean asserts the generator's second documented
// contract: validate.Run reports no violations and no warnings on the
// generated document in a hermetic temp repo (the *testing.T face of the
// bench-only benchRunClean check).
func TestLargeManifestValidatesClean(t *testing.T) {
	// Hermetic machine config and home dir (validate_test.go's hermetic()).
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("FAUST_CONFIG_DIR", cfg)

	// Hermetic repo with a .git marker (validate_test.go's fixtureRepo()).
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), LargeManifest(), 0o644); err != nil {
		t.Fatal(err)
	}

	res := validate.Run(validate.Options{ManifestPath: filepath.Join(dir, "jai_faust.yml")})
	if res.NotFound {
		t.Fatal("unexpected NotFound")
	}
	if len(res.Violations) != 0 {
		t.Fatalf("LargeManifest must validate with zero violations, got %+v", res.Violations)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("LargeManifest must validate with zero warnings, got %+v", res.Warnings)
	}
}
