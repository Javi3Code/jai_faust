// Package memory implements the execution half of the declared `memory`
// surface (E2 of odd/tasks/faust-execution-halves.md, S1+S3): the storage
// and capability identity behind `jai_faust memory put|get|list`.
//
// The surface itself ({backend, endpoint?, scope?, ttl_seconds?}) is declared
// in the manifest and decoded by internal/manifest (SPEC §10.13). This
// package turns that declaration into the two things the command needs:
//
//   - the capability identity `memory/<backend>` (SPEC §10.15): the canonical
//     document of the declared surface and its suite.Fingerprint, the same
//     fingerprint machinery every other capability uses, so the grant gate
//     and the grant command paths can never disagree;
//   - the file-backend store (the only backend v1 ships, S3): one record per
//     key, a small JSON document, written through internal/atomicfs
//     (temp + fsync + validate + rename, advisory lock per target —
//     invariant 3). The store root is the declared `endpoint` when present,
//     else <state dir>/memory/ (the same machine state dir that carries
//     index.json and audit.jsonl).
//
// ttl_seconds is advisory data stored with the record. It is NEVER a reaper:
// there is no daemon, no watcher and no background expiry (invariant 11) —
// an expired record is simply still there until it is overwritten.
//
// Write-boundary exception (SPEC §10.15): jai_faust writes memory ONLY
// through the declared backend endpoint; nothing else writes.
package memory

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// Backend names v1 ships and the documented no-op. The backend string is
// free (SPEC §10.13); jai_faust only implements the backends it ships, and
// an unimplemented backend is a config error at the command, never a silent
// success.
const (
	// BackendNone is the documented no-op backend: every verb exits 0 with
	// no I/O of any kind. It aliases suite.MemoryBackendNone so the skip rule
	// in suite.MemorySet and this package share one source.
	BackendNone = suite.MemoryBackendNone
	// BackendFile is the only storage backend v1 ships (S3).
	BackendFile = "file"
	// CapType is the capability type of the memory surface.
	CapType = "memory"
)

// Record is one stored memory document: one record per key. TTLSeconds is
// the advisory retention hint declared on the surface, stored with the
// record and never enforced (no reaper, invariant 11). The field order below
// is the wire order: encoding/json marshals struct fields in declaration
// order, so the same put always produces byte-identical bytes (invariant 5).
type Record struct {
	Key        string `json:"key"`
	Value      string `json:"value"`
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
}

// Capability resolves the memory/<backend> capability of the declared memory
// surface: the canonical document is built by the one suite.MemoryCapabilityDoc
// function (the same builder suite.Resolve uses, so the gate, the grant paths
// and the display faces can never disagree), carrying the declared forms only
// (backend, and endpoint/scope/ttl_seconds when declared), so a change to any
// declared member produces a new fingerprint and therefore needs a new grant
// (fail-closed drift, the agents/<name> precedent). The fingerprint is the
// one suite.Fingerprint computes for every other capability.
func Capability(mem *manifest.Memory) suite.Capability {
	doc := suite.MemoryCapabilityDoc(mem)
	return suite.Capability{
		ID:          "memory/" + mem.Backend,
		Type:        CapType,
		Name:        mem.Backend,
		Fingerprint: suite.Fingerprint(doc),
		Doc:         doc,
	}
}

// RootDir resolves the file-backend store root: the declared `endpoint` when
// present (the write-boundary exception: faust writes memory only through
// the declared backend endpoint), else <state dir>/memory/ — the same
// machine state dir that carries index.json and audit.jsonl.
func RootDir(mem *manifest.Memory, stateDir string) string {
	if mem.Endpoint != "" {
		return filepath.Clean(mem.Endpoint)
	}
	return filepath.Join(stateDir, "memory")
}

// FileName maps a key to its record file name: the sha256 of the key plus
// ".json". Hashing (not sanitizing) keeps the mapping collision-free and
// path-traversal-free for any key string; the original key rides inside the
// record, which is what list and get read back.
func FileName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:]) + ".json"
}

// RecordPath is the full path of the record file for a key under a store
// root.
func RecordPath(root, key string) string {
	return filepath.Join(root, FileName(key))
}

// Put writes one record atomically (invariant 3: temp + fsync + validate +
// rename through internal/atomicfs, with its advisory lock per target) and
// reports whether a write was needed. It is idempotent (invariant 5): when
// the existing record is byte-identical to the one that would be written,
// nothing is written and changed is false — the same put twice leaves
// byte-identical state. An existing record that cannot be read fails closed
// (the error is returned; the caller reports exit 4) rather than being
// silently overwritten.
func Put(root string, rec Record) (bool, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return false, fmt.Errorf("cannot create memory store %s: %w", root, err)
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return false, fmt.Errorf("cannot encode memory record %q: %w", rec.Key, err)
	}
	data = append(data, '\n')
	path := RecordPath(root, rec.Key)
	if existing, rerr := os.ReadFile(path); rerr == nil {
		if bytes.Equal(existing, data) {
			// Idempotent: the record already holds exactly these bytes.
			return false, nil
		}
	} else if !os.IsNotExist(rerr) {
		return false, fmt.Errorf("cannot read existing record %s: %w", path, rerr)
	}
	if err := atomicfs.Write(path, data, 0o600, validateRecord(rec)); err != nil {
		return false, err
	}
	return true, nil
}

// Get reads one record. found is false when the key does not exist (the
// caller reports exit 3); a read or decode error is returned (the caller
// reports exit 4 — a corrupt record fails closed, never reads as missing).
func Get(root, key string) (Record, bool, error) {
	data, err := os.ReadFile(RecordPath(root, key))
	if err != nil {
		if os.IsNotExist(err) {
			return Record{}, false, nil
		}
		return Record{}, false, fmt.Errorf("cannot read record %s: %w", key, err)
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return Record{}, false, fmt.Errorf("record %s is corrupt: %w", key, err)
	}
	return rec, true, nil
}

// List reads every record in the store, sorted by key. An absent store root
// is an empty store (an empty slice, never nil). A corrupt record fails
// closed (the error is returned; the caller reports exit 4).
func List(root string) ([]Record, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return []Record{}, nil
		}
		return nil, fmt.Errorf("cannot read memory store %s: %w", root, err)
	}
	recs := []Record{}
	for _, e := range entries {
		name := e.Name()
		// Only record files: *.json, never the atomicfs lock/temp litter
		// (dot-prefixed, .lock/.tmp suffixes).
		if e.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			return nil, fmt.Errorf("cannot read record %s: %w", name, err)
		}
		var rec Record
		if err := json.Unmarshal(data, &rec); err != nil {
			return nil, fmt.Errorf("record %s is corrupt: %w", name, err)
		}
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Key < recs[j].Key })
	return recs, nil
}

// validateRecord re-reads the staged temp file and checks it carries the
// requested record (invariant 3 validates the staged bytes, never the live
// original).
func validateRecord(want Record) atomicfs.ValidateFunc {
	return func(staged string) error {
		data, err := os.ReadFile(staged)
		if err != nil {
			return err
		}
		var got Record
		if err := json.Unmarshal(data, &got); err != nil {
			return err
		}
		if got.Key != want.Key || got.Value != want.Value {
			return fmt.Errorf("staged record %q does not match the requested record", want.Key)
		}
		return nil
	}
}
