package memory

// Benchmarks for the file-backend memory hot paths: Put (the atomic write
// path through internal/atomicfs), Get (one record read + decode) and List
// (the O(K) scan + sort) over K records at several store sizes.
//
// Determinism contract: these benchmarks only report ns/op — no wall-clock
// assertions, no thresholds. Every store root is b.TempDir() (removed by the
// testing framework); nothing is ever written into the repo tree. Records
// are fixed synthetic documents (no clock, no randomness), so a run is
// reproducible up to the usual scheduler noise.

import (
	"fmt"
	"strings"
	"testing"
)

// benchSizes are the store sizes the benchmarks run at (SCALING.md §6.2
// names the O(K) List scan as the documented scaling candidate).
var benchSizes = []int{10, 1_000, 10_000}

// seedRecords fills the store with k deterministic records through the
// public Put (the same path the command serves), so the measured operations
// run against a realistic store. Setup is not measured.
func seedRecords(b *testing.B, root string, k int) {
	b.Helper()
	for i := 0; i < k; i++ {
		rec := Record{
			Key:   fmt.Sprintf("seed-%06d", i),
			Value: strings.Repeat("v", 64),
		}
		if _, err := Put(root, rec); err != nil {
			b.Fatalf("seeding record %d: %v", i, err)
		}
	}
}

// BenchmarkPut measures the write path over a store of K records: one Put of
// a NEW record per iteration (unique key), so every iteration pays the full
// cost — marshal, the idempotence read (a miss for a new key), and the
// atomicfs write (temp + fsync + validate re-read + rename + dir sync, with
// its advisory lock). The store grows by b.N records over the run; the K
// seeded records stay put, so the read-miss probe runs against a realistic
// directory.
func BenchmarkPut(b *testing.B) {
	for _, k := range benchSizes {
		b.Run(fmt.Sprintf("records=%d", k), func(b *testing.B) {
			root := b.TempDir()
			seedRecords(b, root, k)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rec := Record{
					Key:   fmt.Sprintf("bench-%d", i),
					Value: strings.Repeat("v", 64),
				}
				if _, err := Put(root, rec); err != nil {
					b.Fatalf("put: %v", err)
				}
			}
		})
	}
}

// BenchmarkGet measures the read path over a store of K records: one Get of
// a present key per iteration — the file read plus the JSON decode. (A miss
// is a failed ReadFile with no decode; it is the trivial syscall path and is
// not measured.)
func BenchmarkGet(b *testing.B) {
	for _, k := range benchSizes {
		b.Run(fmt.Sprintf("records=%d", k), func(b *testing.B) {
			root := b.TempDir()
			seedRecords(b, root, k)
			key := "seed-000000"
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rec, found, err := Get(root, key)
				if err != nil {
					b.Fatalf("get: %v", err)
				}
				if !found {
					b.Fatal("get: seeded record not found")
				}
				if rec.Key != key {
					b.Fatalf("get: decoded key %q, want %q", rec.Key, key)
				}
			}
		})
	}
}

// BenchmarkList measures the O(K) scan over a store of K records: one List
// per iteration — ReadDir, the per-record file read + decode (skipping the
// lock/temp litter filter), and the key sort. This is the path SCALING.md
// §6.2 names as the candidate for an index if a profile ever shows it.
func BenchmarkList(b *testing.B) {
	for _, k := range benchSizes {
		b.Run(fmt.Sprintf("records=%d", k), func(b *testing.B) {
			root := b.TempDir()
			seedRecords(b, root, k)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				recs, err := List(root)
				if err != nil {
					b.Fatalf("list: %v", err)
				}
				if len(recs) != k {
					b.Fatalf("list: got %d records, want %d", len(recs), k)
				}
			}
		})
	}
}
