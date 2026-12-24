package manifest

// Core hot-path benchmarks (faust-v2.0.0 Q4, gap 5): the data-layer
// functions every manifest reader runs per invocation — Parse (strict
// decode), Encode (canonical render), ResolveComposition (the composition
// resolver over a local refs chain) and the defensive deep copy the
// composition boundary performs.
//
// The large document is generated programmatically (many commands,
// services and boundaries entries), never read from a fixture file: the
// generator keeps the benchmark self-contained and the shape explicit.
//
// Determinism contract (same as internal/acp/acp_bench_test.go): these
// benchmarks only report ns/op and allocs — no wall-clock assertions, no
// thresholds. Fixed synthetic content (no clock, no randomness), so a run
// is reproducible up to the usual scheduler noise. The composition
// benchmarks read real files from b.TempDir() (the resolver's actual hot
// path is read+parse per ref); the temp dir is removed by the testing
// framework in teardown.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

// benchLargeManifestYAML generates the large benchmark document
// programmatically: 150 object-form commands, 80 services with port
// readiness, 120 deny_paths (a third in the {pattern, why} object form),
// 60 deny_commands, 40 protected_paths, both deny classes, 20 http MCP
// servers and 30+30 permissions entries. Every entry is valid: Parse must
// report no issues on it.
func benchLargeManifestYAML() []byte {
	var b strings.Builder
	b.WriteString("version: 1\n")
	b.WriteString("name: bench-large\n")
	b.WriteString("short: bench\n")
	b.WriteString("purpose: A large programmatically generated benchmark manifest.\n")
	b.WriteString("path: \".\"\n")
	b.WriteString("stack:\n  - go\n  - node\n  - x-bench\n")
	b.WriteString("commands:\n")
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&b, "  x-bench-cmd-%03d:\n    cmd: echo cmd-%03d\n    timeout_s: 60\n    env:\n      BENCH_VAR_%03d: \"value-%03d\"\n", i, i, i, i)
	}
	b.WriteString("services:\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "  - name: bench-svc-%03d\n    cmd: serve-%03d\n    readiness:\n      port: %d\n    env:\n      SVC_ENV_%03d: \"v-%03d\"\n", i, i, 5000+i, i, i)
	}
	b.WriteString("boundaries:\n  deny_paths:\n")
	for i := 0; i < 120; i++ {
		if i%3 == 0 {
			fmt.Fprintf(&b, "    - pattern: \"gen/deny-%03d/**\"\n      why: \"generated deny path %03d\"\n", i, i)
		} else {
			fmt.Fprintf(&b, "    - \"gen/deny-%03d/**\"\n", i)
		}
	}
	b.WriteString("  deny_commands:\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "    - \"gen-cmd-%03d*\"\n", i)
	}
	b.WriteString("  deny_classes:\n    - git_hooks\n    - ci_workflows\n")
	b.WriteString("  protected_paths:\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "    - \"gen/protected-%03d/**\"\n", i)
	}
	b.WriteString("tooling:\n  mcp:\n")
	for i := 0; i < 20; i++ {
		fmt.Fprintf(&b, "    - name: bench-mcp-%03d\n      transport: http\n      url: https://mcp-%03d.bench.invalid\n", i, i)
	}
	b.WriteString("  permissions:\n    allow:\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "      - \"bench.allow.%03d\"\n", i)
	}
	b.WriteString("    deny:\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "      - \"bench.deny.%03d\"\n", i)
	}
	return []byte(b.String())
}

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
	large := benchLargeManifestYAML()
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
	large := benchParseFixture(b, benchLargeManifestYAML())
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

// benchWriteRef writes one composition layer manifest into dir and returns
// its absolute path.
func benchWriteRef(b *testing.B, dir, name, yaml string) string {
	b.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		b.Fatalf("write %s: %v", name, err)
	}
	return path
}

// BenchmarkResolveComposition measures the composition resolver over a
// local refs chain written to a temp dir: the identity path (no refs —
// the documented byte-identical default) and a 3-manifest chain (root
// refs layer1+layer2, layer1 transitively refs leaf — one transitive
// resolution per iteration, each ref read and parsed per iteration, which
// is the resolver's real per-invocation cost).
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

	benchWriteRef(b, dir, "leaf.yml", leafYAML)
	benchWriteRef(b, dir, "layer1.yml", layer1YAML)
	benchWriteRef(b, dir, "layer2.yml", layer2YAML)
	rootPath := benchWriteRef(b, dir, "jai_faust.yml", rootYAML)

	b.Run("identity_no_refs", func(b *testing.B) {
		m := benchParseFixture(b, []byte(`version: 1
name: bench-identity
short: ident
purpose: A manifest without the composition member.
path: "."
`))
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			composed, issues := ResolveComposition(m, rootPath)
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
		m := benchParseFixture(b, []byte(rootYAML))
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
	m := benchParseFixture(b, benchLargeManifestYAML())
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
