// footprint_bench_test.go — reproducible footprint benchmarks for the public
// facade (b.ReportAllocs + b.Loop, no timing thresholds): consumer init and
// the composition→profiles chain on a small fixture and the generated large
// document. Filesystem setup stays out of the measured loop; every iteration
// verifies the result actually composed and profiled.
package faust_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/testgen"
	"github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

// footprintBenchSink keeps the measured work observable.
var footprintBenchSink any

// BenchmarkFootprintConsumerInit measures the minimal load/parse step of
// consumer initialization: strict-decoding a small manifest.
func BenchmarkFootprintConsumerInit(b *testing.B) {
	small := []byte(profilesFixtureManifest)
	if _, issues := faust.ParseManifest(small); len(issues) != 0 {
		b.Fatalf("fixture did not parse clean: %v", issues)
	}
	b.ReportAllocs()
	for b.Loop() {
		m, issues := faust.ParseManifest(small)
		if len(issues) != 0 {
			b.Fatalf("ParseManifest issues: %v", issues)
		}
		footprintBenchSink = m
	}
}

// footprintChainBench measures the public composition→profiles chain over
// the chainFacadeNearest root (refs base/jai_faust.yml, profile "dev"):
// refData is written to the ref location in setup; each iteration verifies
// the result composed and profiled — profile name effective, ref deny paths
// survive selection (wantDenyPaths), commands replaced (lint only).
func footprintChainBench(b *testing.B, refData []byte, wantDenyPaths int) {
	b.Helper()
	dir := b.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "base"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "base", "jai_faust.yml"), refData, 0o644); err != nil {
		b.Fatal(err)
	}
	rootPath := filepath.Join(dir, "jai_faust.yml")
	if err := os.WriteFile(rootPath, []byte(chainFacadeNearest), 0o644); err != nil {
		b.Fatal(err)
	}
	m, issues := faust.ParseManifest([]byte(chainFacadeNearest))
	if len(issues) != 0 {
		b.Fatalf("root fixture did not parse clean: %v", issues)
	}
	b.ReportAllocs()
	for b.Loop() {
		final, issues := faust.ResolveCompositionProfiles(m, rootPath, []string{"dev"})
		if len(issues) != 0 {
			b.Fatalf("ResolveCompositionProfiles issues: %v", issues)
		}
		if final == nil {
			b.Fatal("ResolveCompositionProfiles returned a nil manifest with no issues")
		}
		if final.Name != "dev" {
			b.Fatalf("composed name = %q, want dev (the active profile's name)", final.Name)
		}
		n := 0
		if final.Boundaries != nil {
			n = len(final.Boundaries.DenyPaths)
		}
		if n != wantDenyPaths {
			b.Fatalf("composed deny_paths = %d, want %d (the ref's boundaries survive profile selection)", n, wantDenyPaths)
		}
		if len(final.Commands) != 1 || final.Commands["lint"] == nil {
			b.Fatalf("composed commands = %v, want exactly the profile's lint (commands replaced wholesale)", final.Commands)
		}
		footprintBenchSink = final
	}
}

// BenchmarkFootprintResolveCompositionProfilesSmall runs the chain over the
// small layered fixture (chainFacadeRef).
func BenchmarkFootprintResolveCompositionProfilesSmall(b *testing.B) {
	footprintChainBench(b, []byte(chainFacadeRef), 1)
}

// Derive the expected inheritance from the fixture outside the measured loop.
func BenchmarkFootprintResolveCompositionProfilesLarge(b *testing.B) {
	data := testgen.LargeManifest()
	ref, issues := faust.ParseManifest(data)
	if len(issues) != 0 || ref == nil || ref.Boundaries == nil || len(ref.Boundaries.DenyPaths) == 0 {
		b.Fatalf("expected a large reference with deny paths: %v", issues)
	}
	footprintChainBench(b, data, len(ref.Boundaries.DenyPaths))
}
