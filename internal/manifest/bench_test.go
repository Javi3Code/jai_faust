package manifest

// Core hot-path benchmarks (faust-v2.0.0 Q4, gap 5): the data-layer
// functions every manifest reader runs per invocation — Parse (strict
// decode), Encode (canonical render), ResolveComposition (the composition
// resolver over a local refs chain) and the defensive deep copy the
// composition boundary performs.
//
// The large document is generated programmatically by the shared
// internal/testgen generator (many commands, services and boundaries
// entries), never read from a fixture file: the generator keeps the
// benchmark self-contained and the shape explicit, and the same document
// feeds the validate benchmarks.
//
// Determinism contract (same as internal/acp/acp_bench_test.go): these
// benchmarks only report ns/op and allocs — no wall-clock assertions, no
// thresholds. Fixed synthetic content (no clock, no randomness), so a run
// is reproducible up to the usual scheduler noise. The composition
// benchmarks read real files from b.TempDir() (the resolver's actual hot
// path is read+parse per ref); the temp dir is removed by the testing
// framework in teardown.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/testgen"
)

// benchSink keeps the benchmark results observable so the compiler cannot
// elide any of the measured work.
var benchSink any

// benchSmallManifestYAML is a small but representative manifest: shorthand
// and object command forms, two services, both boundary entry forms.
const benchSmallManifestYAML = `version: 1
name: bench-small
short: bench
purpose: A small benchmark manifest.
path: "."
stack:
  - go
commands:
  build: go build ./...
  test:
    cmd: go test ./...
    timeout_s: 120
  lint: golangci-lint run
services:
  - name: db
    cmd: postgres
    readiness:
      port: 5432
  - name: cache
    cmd: redis-server
    readiness:
      port: 6379
boundaries:
  deny_paths:
    - "secrets/**"
    - pattern: "ops/prod/**"
      why: "production deploys are owned by the release pipeline"
  deny_commands:
    - "git push --force*"
`

// benchParseFixture parses data once and fails the benchmark on any issue:
// every benchmark document must decode clean, so a generator bug surfaces
// as a benchmark failure, not as silently measured error paths.
func benchParseFixture(b *testing.B, data []byte) *Manifest {
	b.Helper()
	m, issues := Parse(data)
	if m == nil || len(issues) != 0 {
		b.Fatalf("fixture did not parse clean: %v", issues)
	}
	return m
}

// BenchmarkParse measures the strict decode (Parse) on the small and the
// large generated document: the first CPU-bound step of every manifest
// reader.
func BenchmarkParse(b *testing.B) {
	small := []byte(benchSmallManifestYAML)
	large := testgen.LargeManifest()
	b.Run("small", func(b *testing.B) {
		benchParseFixture(b, small)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			m, issues := Parse(small)
			if m == nil || len(issues) != 0 {
				b.Fatalf("Parse issues: %v", issues)
			}
			benchSink = m
		}
	})
	b.Run("large", func(b *testing.B) {
		benchParseFixture(b, large)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			m, issues := Parse(large)
			if m == nil || len(issues) != 0 {
				b.Fatalf("Parse issues: %v", issues)
			}
			benchSink = m
		}
	})
}

// BenchmarkEncode measures the canonical render (Encode) on the small and
// the large document: the second CPU-bound half of the round-trip and the
// input of every fingerprint.
func BenchmarkEncode(b *testing.B) {
	small := benchParseFixture(b, []byte(benchSmallManifestYAML))
	large := benchParseFixture(b, testgen.LargeManifest())
	b.Run("small", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			data, err := Encode(small)
			if err != nil {
				b.Fatalf("Encode: %v", err)
			}
			benchSink = data
		}
	})
	b.Run("large", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			data, err := Encode(large)
			if err != nil {
				b.Fatalf("Encode: %v", err)
			}
			benchSink = data
		}
	})
}

// benchWriteManifest writes one composition layer manifest (a ref or the
// referring root) into dir and returns its absolute path.
func benchWriteManifest(b *testing.B, dir, name, yaml string) string {
	b.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		b.Fatalf("write %s: %v", name, err)
	}
	return path
}

// BenchmarkResolveComposition measures the composition resolver over a
// local refs chain written to a temp dir: the identity path (a refs-free
// manifest resolved against its own refs-free path — the documented
// byte-identical default) and a 3-manifest chain (root refs layer1+layer2,
// layer1 transitively refs leaf — one transitive resolution per iteration,
// each ref read and parsed per iteration, which is the resolver's real
// per-invocation cost).
//
// The resolver takes the referring manifest parsed in memory and reads
// only the refs from disk (it never re-reads the root file), so both
// sub-benchmarks parse their root document from the bytes on disk — the
// product's actual path (read, parse, resolve) — instead of a duplicated
// in-memory copy.
func BenchmarkResolveComposition(b *testing.B) {
	dir := b.TempDir()

	leafYAML := `version: 1
name: bench-leaf
short: leaf
purpose: The farthest composition layer.
path: "."
stack:
  - go
commands:
  build: go build ./...
`
	layer1YAML := `version: 1
name: bench-layer1
short: layer1
purpose: The middle composition layer, itself composing leaf.
path: "."
composition:
  refs:
    - leaf.yml
boundaries:
  deny_paths:
    - "layer1/**"
`
	layer2YAML := `version: 1
name: bench-layer2
short: layer2
purpose: The nearer sibling layer.
path: "."
services:
  - name: layer2-svc
    cmd: serve
    readiness:
      port: 5432
`
	rootYAML := `version: 1
name: bench-root
short: root
purpose: The referring manifest composing two layers.
path: "."
composition:
  refs:
    - layer1.yml
    - layer2.yml
commands:
  test: go test ./...
`

	benchWriteManifest(b, dir, "leaf.yml", leafYAML)
	benchWriteManifest(b, dir, "layer1.yml", layer1YAML)
	benchWriteManifest(b, dir, "layer2.yml", layer2YAML)
	rootPath := benchWriteManifest(b, dir, "jai_faust.yml", rootYAML)

	b.Run("identity_no_refs", func(b *testing.B) {
		identityPath := benchWriteManifest(b, dir, "identity.yml", `version: 1
name: bench-identity
short: ident
purpose: A manifest without the composition member.
path: "."
`)
		data, err := os.ReadFile(identityPath)
		if err != nil {
			b.Fatalf("read identity manifest: %v", err)
		}
		m := benchParseFixture(b, data)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			composed, issues := ResolveComposition(m, identityPath)
			if len(issues) != 0 {
				b.Fatalf("ResolveComposition issues: %v", issues)
			}
			if composed != m {
				b.Fatal("identity path must return the caller's own document")
			}
			benchSink = composed
		}
	})

	b.Run("chain_3_manifests", func(b *testing.B) {
		data, err := os.ReadFile(rootPath)
		if err != nil {
			b.Fatalf("read root manifest: %v", err)
		}
		m := benchParseFixture(b, data)
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			composed, issues := ResolveComposition(m, rootPath)
			if len(issues) != 0 {
				b.Fatalf("ResolveComposition issues: %v", issues)
			}
			if composed.Name != "bench-root" {
				b.Fatalf("nearest-wins violated: composed name %q", composed.Name)
			}
			benchSink = composed
		}
	})
}

// BenchmarkDeepCopyManifest measures the defensive deep copy the
// composition boundary performs on every merged layer: the cost of the
// never-alias guarantee on the large document (every section populated).
func BenchmarkDeepCopyManifest(b *testing.B) {
	m := benchParseFixture(b, testgen.LargeManifest())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := deepCopyManifest(m)
		if c == m {
			b.Fatal("deep copy aliased the source")
		}
		benchSink = c
	}
}
