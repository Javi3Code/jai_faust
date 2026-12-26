package validate

// Core hot-path benchmarks (faust-v2.0.0 Q4, gap 5): validate.Run — the
// library face of `jai_faust validate` and the pkg/faust Validate facade —
// on a small and a large generated manifest, each in a hermetic temp repo
// (the isolation pattern of validate_test.go: a temp HOME/FAUST_CONFIG_DIR
// so the machine config is never the real one, and a temp repo dir with a
// .git marker so the path field's repo-root check passes).
//
// The large document is generated programmatically by the shared
// internal/testgen generator (many commands, services and boundaries
// entries), never read from a fixture file, and is built to validate
// CLEAN: the measured path is the full rule set over a valid document, not
// early-exit error paths. The same document feeds the manifest benchmarks.
//
// Determinism contract (same as internal/acp/acp_bench_test.go): these
// benchmarks only report ns/op and allocs — no wall-clock assertions, no
// thresholds. Fixed synthetic content (no clock, no randomness), so a run
// is reproducible up to the usual scheduler noise. Run reads real files
// (Lstat/ReadFile/Stat) from the temp repo per iteration: that is the
// validator's actual per-invocation cost; the temp dirs are removed by the
// testing framework in teardown.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/testgen"
)

// benchSink keeps the benchmark results observable so the compiler cannot
// elide any of the measured work.
var benchSink any

// benchHermetic isolates the benchmark from the real machine config and
// home dir (the *testing.B face of hermetic in validate_test.go).
func benchHermetic(b *testing.B) {
	b.Helper()
	home := b.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		b.Fatalf("mkdir config: %v", err)
	}
	b.Setenv("HOME", home)
	b.Setenv("FAUST_CONFIG_DIR", cfg)
}

// benchRepo creates a hermetic repo dir (with .git so the path checks pass)
// and writes jai_faust.yml with the given content (the *testing.B face of
// fixtureRepo in validate_test.go).
func benchRepo(b *testing.B, manifestYAML string) string {
	b.Helper()
	dir := b.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		b.Fatalf("mkdir .git: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYAML), 0o644); err != nil {
		b.Fatalf("write manifest: %v", err)
	}
	return dir
}

// benchRunClean runs validate.Run on the manifest in dir and fails the
// benchmark on any violation or warning: the measured path is the full
// rule set over a valid document.
func benchRunClean(b *testing.B, manifestPath string) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res := Run(Options{ManifestPath: manifestPath})
		if res.NotFound {
			b.Fatal("unexpected NotFound")
		}
		if len(res.Violations) != 0 || len(res.Warnings) != 0 {
			b.Fatalf("expected a clean run, got violations %v warnings %v", res.Violations, res.Warnings)
		}
		benchSink = res
	}
}

// BenchmarkRunSmall measures validate.Run on the small base manifest: the
// per-invocation cost of `jai_faust validate` on a minimal repo.
func BenchmarkRunSmall(b *testing.B) {
	benchHermetic(b)
	dir := benchRepo(b, baseManifest)
	benchRunClean(b, filepath.Join(dir, "jai_faust.yml"))
}

// BenchmarkRunLarge measures validate.Run on the large generated document:
// the full rule set (commands, services, boundaries, tooling) over a valid
// manifest with hundreds of entries.
func BenchmarkRunLarge(b *testing.B) {
	benchHermetic(b)
	dir := benchRepo(b, string(testgen.LargeManifest()))
	benchRunClean(b, filepath.Join(dir, "jai_faust.yml"))
}
