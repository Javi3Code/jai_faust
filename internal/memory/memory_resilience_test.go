package memory

// Resilience tests for the file memory backend: concurrent put/get under
// -race, corrupted/half-written record files, and leftover atomicfs temp
// litter from an interrupted write. Every assertion goes through the public
// API (Put/Get/List/RecordPath/FileName) and pins the contract the package
// already documents: a corrupt record fails closed (Get/List return an
// error, never read as missing), a Put over a corrupt-but-readable record
// overwrites it, and List ignores the dot-prefixed atomicfs temp/lock litter.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestConcurrentPutGetDistinctAndSameKeys hammers the store from many
// goroutines: each puts its own distinct key, all put the same key with the
// same value (the idempotent path), and a second group puts the same key
// with different values (serialized by the atomicfs advisory lock, so the
// final state is one of the written values — never lost or corrupted).
// After the storm, Get and List must return every record intact.
func TestConcurrentPutGetDistinctAndSameKeys(t *testing.T) {
	root := t.TempDir()

	const workers = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers*3)

	// Distinct keys: one per worker.
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			key := fmt.Sprintf("key-%d", g)
			if _, err := Put(root, Record{Key: key, Value: fmt.Sprintf("value-%d", g)}); err != nil {
				errCh <- fmt.Errorf("put %s: %w", key, err)
			}
		}(g)
	}
	// Same key, same value: the idempotent path must stay race-free.
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Put(root, Record{Key: "shared", Value: "shared-value"}); err != nil {
				errCh <- fmt.Errorf("put shared: %w", err)
			}
		}()
	}
	// Same key, different values: last writer wins, but the record must be
	// one of the written values and stay valid.
	contested := make(map[string]bool, workers)
	for g := 0; g < workers; g++ {
		val := fmt.Sprintf("contested-%d", g)
		contested[val] = true
		wg.Add(1)
		go func(val string) {
			defer wg.Done()
			if _, err := Put(root, Record{Key: "contested", Value: val}); err != nil {
				errCh <- fmt.Errorf("put contested: %w", err)
			}
		}(val)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	// List: every distinct key plus the two shared keys, sorted by key.
	recs, err := List(root)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := workers + 2
	if len(recs) != want {
		t.Fatalf("List returned %d records, want %d", len(recs), want)
	}
	for i := 1; i < len(recs); i++ {
		if recs[i-1].Key >= recs[i].Key {
			t.Fatalf("List not sorted by key: %q before %q", recs[i-1].Key, recs[i].Key)
		}
	}

	// Get each distinct key back intact.
	for g := 0; g < workers; g++ {
		key := fmt.Sprintf("key-%d", g)
		rec, found, err := Get(root, key)
		if err != nil {
			t.Fatalf("Get %s: %v", key, err)
		}
		if !found {
			t.Fatalf("Get %s: not found", key)
		}
		if rec.Key != key || rec.Value != fmt.Sprintf("value-%d", g) {
			t.Fatalf("Get %s = %+v, want key %q value %q", key, rec, key, fmt.Sprintf("value-%d", g))
		}
	}

	// The shared key holds the single written value.
	rec, found, err := Get(root, "shared")
	if err != nil || !found || rec.Value != "shared-value" {
		t.Fatalf("Get shared = %+v, found %v, err %v", rec, found, err)
	}

	// The contested key holds one of the written values, never a mix.
	rec, found, err = Get(root, "contested")
	if err != nil || !found {
		t.Fatalf("Get contested: found %v, err %v", found, err)
	}
	if rec.Key != "contested" {
		t.Fatalf("contested record key = %q", rec.Key)
	}
	if !contested[rec.Value] {
		t.Fatalf("contested value %q is not one of the written values", rec.Value)
	}
}

// TestCorruptRecordFailsClosed pins the documented contract for a corrupt
// record file on disk: Get and List fail closed with an error (never report
// the key as missing, never crash), a Put of an unrelated key still works,
// and a Put over the corrupt key overwrites it (the corrupt bytes are
// readable, so the fail-closed read guard does not apply — the package only
// fails closed when the existing record cannot be read at all).
func TestCorruptRecordFailsClosed(t *testing.T) {
	root := t.TempDir()

	// A half-written (truncated) record file, as a crash mid-write could
	// leave if a record were ever written in place.
	badPath := RecordPath(root, "bad")
	if err := os.WriteFile(badPath, []byte(`{"key": "bad", "valu`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Get fails closed: an error, not a silent miss.
	rec, found, err := Get(root, "bad")
	if err == nil {
		t.Fatalf("Get on a corrupt record must fail closed, got rec %+v found %v", rec, found)
	}
	if found {
		t.Fatalf("Get on a corrupt record must not report found, got %+v", rec)
	}
	if !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("Get error = %v, want a corrupt-record error", err)
	}

	// List fails closed too: the corrupt record is not skipped silently.
	if _, err := List(root); err == nil {
		t.Fatal("List with a corrupt record must fail closed")
	} else if !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("List error = %v, want a corrupt-record error", err)
	}

	// A Put of an unrelated key still works despite the corrupt neighbour.
	changed, err := Put(root, Record{Key: "good", Value: "v"})
	if err != nil {
		t.Fatalf("Put good next to a corrupt record: %v", err)
	}
	if !changed {
		t.Fatal("Put good: changed = false, want true")
	}
	if _, found, err := Get(root, "good"); err != nil || !found {
		t.Fatalf("Get good: found %v, err %v", found, err)
	}
	// List still fails closed while the corrupt record is present.
	if _, err := List(root); err == nil {
		t.Fatal("List must still fail closed while the corrupt record exists")
	}

	// Put over the corrupt key overwrites it (the bytes differ, so the
	// idempotent guard does not fire and the atomic write replaces them).
	changed, err = Put(root, Record{Key: "bad", Value: "fixed"})
	if err != nil {
		t.Fatalf("Put over corrupt record: %v", err)
	}
	if !changed {
		t.Fatal("Put over corrupt record: changed = false, want true")
	}
	rec, found, err = Get(root, "bad")
	if err != nil || !found || rec.Value != "fixed" {
		t.Fatalf("Get bad after repair = %+v, found %v, err %v", rec, found, err)
	}
	recs, err := List(root)
	if err != nil {
		t.Fatalf("List after repair: %v", err)
	}
	if len(recs) != 2 {
		t.Fatalf("List after repair returned %d records, want 2", len(recs))
	}

	// A record file that is not JSON at all behaves the same: fail closed.
	otherPath := RecordPath(root, "junk")
	if err := os.WriteFile(otherPath, []byte("not json at all\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Get(root, "junk"); err == nil {
		t.Fatal("Get on a non-JSON record must fail closed")
	}
	if _, err := List(root); err == nil {
		t.Fatal("List with a non-JSON record must fail closed")
	}
}

// TestAtomicWriteCrashSafetyIgnoresTempLitter simulates an interrupted
// atomic write: a temp file (and its lock file) left behind in the store
// root by a writer that died before the rename. Get and List must ignore
// the litter and the committed record must stay intact; a later Put must
// still succeed and replace the committed record.
func TestAtomicWriteCrashSafetyIgnoresTempLitter(t *testing.T) {
	root := t.TempDir()

	// Commit one good record first.
	if _, err := Put(root, Record{Key: "committed", Value: "v1"}); err != nil {
		t.Fatal(err)
	}

	// Litter a crashed writer would leave behind: a partial temp file and
	// an inert lock file, both dot-prefixed per atomicfs naming.
	committedName := FileName("committed")
	tmpPath := filepath.Join(root, "."+committedName+".tmp424242")
	if err := os.WriteFile(tmpPath, []byte(`{"key": "committed", "val`), 0o600); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(root, "."+committedName+".lock")
	if err := os.WriteFile(lockPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// Litter for a key that was never committed.
	ghostTmp := filepath.Join(root, "."+FileName("ghost")+".tmp999999")
	if err := os.WriteFile(ghostTmp, []byte("partial"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The committed record is intact.
	rec, found, err := Get(root, "committed")
	if err != nil || !found || rec.Value != "v1" {
		t.Fatalf("Get committed = %+v, found %v, err %v", rec, found, err)
	}

	// List ignores the temp/lock litter: only the committed record.
	recs, err := List(root)
	if err != nil {
		t.Fatalf("List with temp litter: %v", err)
	}
	if len(recs) != 1 || recs[0].Key != "committed" || recs[0].Value != "v1" {
		t.Fatalf("List = %+v, want exactly the committed record", recs)
	}

	// The never-committed key is still missing; the temp litter is not a
	// record.
	if _, found, err := Get(root, "ghost"); err != nil || found {
		t.Fatalf("Get ghost: found %v, err %v, want not found", found, err)
	}

	// A later Put still works with the litter present and replaces the
	// committed record atomically.
	changed, err := Put(root, Record{Key: "committed", Value: "v2"})
	if err != nil {
		t.Fatalf("Put with temp litter present: %v", err)
	}
	if !changed {
		t.Fatal("Put committed v2: changed = false, want true")
	}
	rec, found, err = Get(root, "committed")
	if err != nil || !found || rec.Value != "v2" {
		t.Fatalf("Get committed after rewrite = %+v, found %v, err %v", rec, found, err)
	}
	recs, err = List(root)
	if err != nil {
		t.Fatalf("List after rewrite: %v", err)
	}
	if len(recs) != 1 || recs[0].Value != "v2" {
		t.Fatalf("List after rewrite = %+v, want exactly the rewritten record", recs)
	}
}
