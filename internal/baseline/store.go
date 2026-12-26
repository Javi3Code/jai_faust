package baseline

// The record (S20). One JSON document per repository at
// <state dir>/baseline/<repo-key>.json, written through the existing atomic
// path (internal/atomicfs: temp + fsync + validate + rename), holding at most
// MaxEntries entries per repository, most recent last.
//
// It is state, not truth: deleting it loses attribution history and nothing
// else. A corrupt or unreadable record therefore starts a fresh history with a
// warning instead of blocking the command (invariant 10's spirit), and a
// missing file is simply an empty history.
//
// Replay is a pure read: the same identity returns the recorded run, executes
// nothing and rewrites nothing, so a second invocation leaves the file
// byte-identical. Only a record that covers the checks declared now reproduces
// (S25.5): a partial `--only` record is skipped, so the missing checks are
// measured instead of reported as unknown.
//
// An entry is immutable once it can serve as a base (S28.2). Measuring one
// identity twice therefore keeps two entries: the second observation is kept
// beside the first instead of overwriting it, because the first one is the
// evidence a comparison is made against and a flake must not be able to destroy
// it. Two observations of one identity that disagree are classified `unstable`
// (classify.go), a fact about the measurement rather than a cause.
//
// Retention stays bounded at MaxEntries entries — not MaxEntries identities,
// because observations of one identity now occupy more than one slot. When the
// bound is reached the oldest entry is dropped, which can drop the base of a
// commit that was measured long ago: nothing is lost but history, and the next
// comparison finds no base and registers a fresh one (S20, invariant 10).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
)

const (
	// Version is the record format version.
	Version = 1
	// MaxEntries bounds the retention per repository: the 8 most recent
	// entries (observations), not the 8 most recent identities — an identity
	// measured twice occupies two slots (S20/S28.2).
	MaxEntries = 8
	// DirName is the directory inside the state dir.
	DirName = "baseline"
	// FileExt is the record file extension.
	FileExt = ".json"
)

// Entry is one measured identity: the four-tuple plus what it measured.
// RecordedAt is RFC 3339 UTC and exists only to order retention; it is never
// part of the identity.
type Entry struct {
	Identity   Identity      `json:"identity"`
	RecordedAt string        `json:"recorded_at"`
	Checks     []CheckRecord `json:"checks"`
}

// File is the whole per-repo record.
type File struct {
	Version  int     `json:"version"`
	RepoRoot string  `json:"repo_root"`
	Short    string  `json:"short"`
	Entries  []Entry `json:"entries"`
}

// Store is one repository's record, open for reading and (separately) for
// recording.
type Store struct {
	path string
	file File
}

// RepoKey is the record file's basename: the manifest short for readability
// plus a digest of the canonical repository root, so two repositories with the
// same short never share a record.
func RepoKey(repoRoot, short string) string {
	sum := sha256.Sum256([]byte(canonicalRoot(repoRoot)))
	base := sanitize(short)
	if base == "" {
		base = "repo"
	}
	return base + "-" + hex.EncodeToString(sum[:])[:12]
}

// Path is the record location for one repository.
func Path(stateDir, repoRoot, short string) string {
	return filepath.Join(stateDir, DirName, RepoKey(repoRoot, short)+FileExt)
}

// Open reads the record for one repository. A missing file is an empty record;
// a corrupt one yields a warning and an empty record. Only an unreadable file
// (permissions, I/O) is an error.
func Open(stateDir, repoRoot, short string) (*Store, []string, error) {
	path := Path(stateDir, repoRoot, short)
	st := &Store{
		path: path,
		file: File{Version: Version, RepoRoot: canonicalRoot(repoRoot), Short: short, Entries: []Entry{}},
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return st, nil, nil
		}
		return nil, nil, fmt.Errorf("cannot read %s: %w", path, err)
	}

	var f File
	if jerr := json.Unmarshal(data, &f); jerr != nil {
		return st, []string{fmt.Sprintf("%s is not a readable baseline record (%v); starting a new record", path, jerr)}, nil
	}
	if f.Version != Version {
		return st, []string{fmt.Sprintf("%s has baseline version %d, want %d; starting a new record", path, f.Version, Version)}, nil
	}
	if f.Entries == nil {
		f.Entries = []Entry{}
	}
	f.RepoRoot = canonicalRoot(repoRoot)
	f.Short = short
	st.file = f
	return st, nil, nil
}

// Path is the record file this store reads and writes.
func (s *Store) Path() string { return s.path }

// Entries returns the recorded identities, oldest first.
func (s *Store) Entries() []Entry { return s.file.Entries }

// Find returns the first entry recorded for exactly this identity, or nil.
// Identity equality includes dirty and the diff digest (S17). When an identity
// was measured more than once (S28.2) the first observation answers: it is the
// one a comparison resolves to, and the later ones are reported beside it as
// `unstable` when they disagree.
func (s *Store) Find(id Identity) *Entry {
	for i := range s.file.Entries {
		if s.file.Entries[i].Identity.Equal(id) {
			entry := s.file.Entries[i]
			return &entry
		}
	}
	return nil
}

// Observations counts how many recorded observations of this identity measured
// the named check. It is what `samples` reports (S28.2): one for a check
// measured once, two or more when the same identity was measured again with
// `--remeasure` and both observations were kept.
func (s *Store) Observations(id Identity, name string) int {
	count := 0
	for _, e := range s.file.Entries {
		if !e.Identity.Equal(id) {
			continue
		}
		for _, r := range e.Checks {
			if r.Name == name {
				count++
				break
			}
		}
	}
	return count
}

// Covers reports whether the entry measured every check the manifest declares
// now. A partial record — one written by a `--only` run — does not cover the
// declared set, and S25.5 makes it ineligible: it is never replayed, and it is
// never the base of another check, because the checks it never measured would
// silently stay unknown.
func (e Entry) Covers(checks []Check) bool {
	recorded := make(map[string]struct{}, len(e.Checks))
	for _, r := range e.Checks {
		recorded[r.Name] = struct{}{}
	}
	for _, c := range checks {
		if _, ok := recorded[c.Name]; !ok {
			return false
		}
	}
	return true
}

// ResolveBase picks the entry a delta compares against, or nil when nothing
// comparable is recorded:
//
//  1. the clean measurement of the same base commit — the state of the commit
//     itself, which is what an edit must be attributed against;
//  2. otherwise the most recent measurement of the same base commit that is
//     not the current identity — the "the first invocation happened on an
//     already dirty tree" case of S17, where no clean measurement exists.
//
// Only an entry that covers every check declared now is eligible (S25.5): a
// `--only` record is partial, and comparing against it would report the checks
// it never measured as if their state were known. It never crosses commits:
// attributing an edit against another commit's tree would report failures
// nobody in this session introduced.
//
// For an identity measured more than once (S28.2) the first observation is the
// base, so re-measuring a tree compares it against itself and a disagreement
// is reported `unstable` instead of blaming an edit that never happened
// (S28.3).
//
// A content identity (faust-content-identity S6) has no base commit: its base
// is the first observation of the same content identity, and failing that the
// most recent recorded content identity that covers the declared set and is
// not the current one. The two kinds never compare — a git-mode entry is never
// the base of a content identity, and the reverse — because the four-tuple of
// one kind says nothing about the content of the other.
func (s *Store) ResolveBase(current Identity, declared []Check) *Entry {
	if current.Kind == ContentKind {
		if entry := s.Find(current); entry != nil && entry.Covers(declared) {
			return entry
		}
		for i := len(s.file.Entries) - 1; i >= 0; i-- {
			e := s.file.Entries[i]
			if e.Identity.Kind != ContentKind || e.Identity.Equal(current) || !e.Covers(declared) {
				continue
			}
			entry := e
			return &entry
		}
		return nil
	}
	if entry := s.Find(current.Clean()); entry != nil && entry.Covers(declared) {
		return entry
	}
	for i := len(s.file.Entries) - 1; i >= 0; i-- {
		e := s.file.Entries[i]
		if e.Identity.Equal(current) {
			continue
		}
		if e.Identity.Sha == current.Sha && e.Identity.TreeHash == current.TreeHash && e.Covers(declared) {
			entry := e
			return &entry
		}
	}
	return nil
}

// Put records one measurement. An existing entry with the same identity is
// replaced only when it was never eligible as a base — a partial `--only`
// record does not cover the declared set, so keeping it would leave an identity
// that can never reproduce (S25.5) — and is kept untouched when it does cover
// it, with the new observation appended beside it (S28.2). The newest entry
// stays last and retention keeps at most MaxEntries entries. It reports whether
// the file content changed.
func (s *Store) Put(entry Entry, declared []Check) (bool, error) {
	if entry.Checks == nil {
		entry.Checks = []CheckRecord{}
	}
	kept := make([]Entry, 0, len(s.file.Entries)+1)
	for _, e := range s.file.Entries {
		if !e.Identity.Equal(entry.Identity) || e.Covers(declared) {
			kept = append(kept, e)
		}
	}
	kept = append(kept, entry)
	if len(kept) > MaxEntries {
		kept = kept[len(kept)-MaxEntries:]
	}
	s.file.Entries = kept
	s.file.Version = Version
	return true, s.save()
}

// save writes the record atomically (invariant 3): the staged temp file is
// re-read and validated before the rename, so a failed write leaves the
// previous record byte-identical.
func (s *Store) save() error {
	data, err := json.MarshalIndent(&s.file, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create %s: %w", dir, err)
	}
	return atomicfs.Write(s.path, data, 0o644, func(staged string) error {
		raw, rerr := os.ReadFile(staged)
		if rerr != nil {
			return rerr
		}
		var check File
		if uerr := json.Unmarshal(raw, &check); uerr != nil {
			return uerr
		}
		if check.Version != Version {
			return fmt.Errorf("staged record has version %d, want %d", check.Version, Version)
		}
		if len(check.Entries) != len(s.file.Entries) {
			return fmt.Errorf("staged record has %d entries, want %d", len(check.Entries), len(s.file.Entries))
		}
		return nil
	})
}

// canonicalRoot normalises the repository root so the record key is stable
// across symlinked paths (macOS /var -> /private/var): the same repository
// resolves to the same record from every invocation.
func canonicalRoot(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
		return resolved
	}
	return abs
}

// sanitize keeps the record name filesystem-safe while staying readable.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
