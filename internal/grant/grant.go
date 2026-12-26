// Package grant manages machine grants: ~/.config/jai_faust/grants.yml (or $FAUST_GRANTS).
// Keys are capability fingerprints (sha256:<hex>). The store is keyed by
// fingerprint; entries carry repo_root, capability info, and the canonical doc.
// Mode must be 0600 or load returns ErrGrantsMode (exit code 2).
// Writes via atomicfs; reads never spawn.
package grant

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// ErrGrantsMode is returned when the grants file has a mode other than 0600.
type ErrGrantsMode struct {
	path string
	mode os.FileMode
}

func (e *ErrGrantsMode) Error() string {
	return fmt.Sprintf("grants file %s has mode %04o, must be 0600", e.path, e.mode)
}

// ErrGrantsParse is returned when the grants file cannot be parsed.
type ErrGrantsParse struct {
	path string
	err  error
}

func (e *ErrGrantsParse) Error() string {
	return fmt.Sprintf("cannot parse grants file %s: %v", e.path, e.err)
}

// Entry is one grant stored in grants.yml.
// Keyed by fingerprint (map key); fields are the entry value.
// Status reflects state at write time ("active"); recomputed live on list.
// ExpiresAt and GrantedBy are additive T8/S7 fields: ExpiresAt is an RFC3339
// timestamp — an empty value means the grant stays valid indefinitely — and
// GrantedBy names the human/actor that granted. Omitted from the file when
// empty, so grant files without them behave byte-identically.
type Entry struct {
	GrantedAt      string         `yaml:"granted_at"`
	ExpiresAt      string         `yaml:"expires_at,omitempty"`
	GrantedBy      string         `yaml:"granted_by,omitempty"`
	Status         string         `yaml:"status"`
	Short          string         `yaml:"short"`
	RepoRoot       string         `yaml:"repo_root"`
	CapabilityType string         `yaml:"capability_type"`
	CapabilityName string         `yaml:"capability_name"`
	CapabilityDoc  map[string]any `yaml:"capability_doc"`
}

// fileSig is the cheap identity of grants.yml at the last load: whether it was
// observed, its modification time in nanoseconds and its size. Re-statting the
// file (no content read) lets a long-running consumer notice a rewrite made by
// another process at call time — no daemon, no watcher, no new process (S4.1,
// invariant 11).
type fileSig struct {
	observed bool
	exists   bool
	modTime  int64
	size     int64
}

// sigFromInfo builds the cheap file identity from a stat result.
func sigFromInfo(info os.FileInfo) fileSig {
	return fileSig{observed: true, exists: true, modTime: info.ModTime().UnixNano(), size: info.Size()}
}

// Store holds the grants map (fingerprint -> entry).
// mu guards the map against the call-time refresh path (Refresh) running
// concurrently with a consumption check on the same store.
type Store struct {
	path   string
	grants map[string]*Entry
	mu     sync.Mutex
	sig    fileSig // last observed grants.yml stat; zero = never observed
}

// NewStore creates a store pointing at the grants file path.
func NewStore(path string) *Store {
	return &Store{path: path, grants: make(map[string]*Entry)}
}

// GrantsPath resolves the grants file location: $FAUST_GRANTS override (SPEC 5.1),
// otherwise <ConfigDir()>/grants.yml.
func GrantsPath() string {
	if p := os.Getenv("FAUST_GRANTS"); p != "" {
		return p
	}
	return filepath.Join(manifest.ConfigDir(), "grants.yml")
}

// CapChecker resolves the manifest at repoRoot and returns the manifest short
// and declared capabilities by id. Used by the store to compute live status.
type CapChecker interface {
	Resolve(repoRoot string) (short string, caps map[string]suite.Capability, err error)
}

// resolveCapabilities resolves the manifest at repoRoot. Implements CapChecker.
func resolveCapabilities(repoRoot string) (string, map[string]suite.Capability, error) {
	mp := filepath.Join(repoRoot, "jai_faust.yml")
	res := validate.Run(validate.Options{ManifestPath: mp})
	if res.NotFound {
		return "", nil, fmt.Errorf("manifest not found at %s", mp)
	}
	if len(res.Violations) > 0 {
		var msgs []string
		for _, v := range res.Violations {
			msgs = append(msgs, v.Message)
		}
		return "", nil, fmt.Errorf("manifest invalid: %s", strings.Join(msgs, "; "))
	}
	caps := suite.Resolve(res.Manifest, repoRoot)
	m := make(map[string]suite.Capability, len(caps))
	for _, c := range caps {
		m[c.ID] = c
	}
	return res.Manifest.Short, m, nil
}

// load reads the grants file. Returns nil if missing (grants not yet written).
// The stat is taken before the read: if another writer replaces the file in
// between, the recorded signature is the older one, so the next refresh sees a
// mismatch and reloads again — the safe direction.
func (s *Store) load() error {
	// Mode check (SPEC:541-545): 0600 hard error.
	info, err := os.Stat(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.sig = fileSig{}
			return nil
		}
		return err
	}
	mode := info.Mode().Perm()
	if mode != 0o600 {
		return &ErrGrantsMode{s.path, mode}
	}
	sig := sigFromInfo(info)
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			s.sig = fileSig{}
			return nil
		}
		return err
	}
	var raw struct {
		Version int               `yaml:"version"`
		Grants  map[string]*Entry `yaml:"grants"`
	}
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return &ErrGrantsParse{s.path, err}
	}
	if raw.Version != 1 {
		return &ErrGrantsParse{s.path, fmt.Errorf("unsupported grants version %d (want 1)", raw.Version)}
	}
	// Expiry provenance is validated fail-closed at load (S5): an entry whose
	// expires_at cannot be parsed is a named config error, never a grant that
	// silently works or silently fails closed at consumption.
	for fp, e := range raw.Grants {
		if e.ExpiresAt != "" {
			if _, err := time.Parse(time.RFC3339, e.ExpiresAt); err != nil {
				return &ErrGrantsParse{s.path, fmt.Errorf("grant %s has invalid expires_at %q (want RFC3339)", fp, e.ExpiresAt)}
			}
		}
	}
	s.grants = raw.Grants
	s.sig = sig
	return nil
}

// Load reads the grants file into the store. Call before Add/Revoke/List.
func (s *Store) Load() error {
	return s.load()
}

// Refresh re-stats grants.yml and reloads it through the existing fail-closed
// load path when its mtime or size changed since the last observation (S4.1).
// It is the call-time live-revocation check for `jai_faust mcp --serve`: a grant
// revoked or expired by another process is seen on the next call, with no
// restart, no daemon, no watcher and no new process (invariant 11). An
// unchanged file costs one stat and nothing else. An unusable file (wrong
// mode, unparseable, bad version or bad expires_at) and a file that
// disappeared after being observed both clear the loaded grants so every
// consumption point fails closed; a missing file that was never observed
// leaves an in-memory store untouched.
func (s *Store) Refresh() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	info, err := os.Stat(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.grants = make(map[string]*Entry)
			s.sig = fileSig{}
			return err
		}
		if s.sig.observed {
			// The file disappeared after being observed: every grant in it is
			// revoked.
			s.grants = make(map[string]*Entry)
			s.sig = fileSig{}
		}
		return nil
	}
	sig := sigFromInfo(info)
	if s.sig == sig {
		return nil
	}
	if err := s.load(); err != nil {
		// Fail closed: an unusable grants file grants nothing. The signature
		// stays unobserved so the next call re-checks the file.
		s.grants = make(map[string]*Entry)
		s.sig = fileSig{}
		return err
	}
	return nil
}

// Save writes the grants file atomically (invariant 3, 0600).
// If no grants remain, removes the file.
func (s *Store) Save() error {
	if len(s.grants) == 0 {
		os.Remove(s.path)
		return nil
	}
	data, err := yaml.Marshal(map[string]any{
		"version": 1,
		"grants":  s.grants,
	})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("cannot create grants directory: %w", err)
	}
	return atomicfs.Write(s.path, data, 0o600, func(staged string) error {
		raw := struct {
			Version int               `yaml:"version"`
			Grants  map[string]*Entry `yaml:"grants"`
		}{}
		b, err := os.ReadFile(staged)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(b, &raw); err != nil {
			return err
		}
		if raw.Version != 1 {
			return fmt.Errorf("bad version")
		}
		for fp, e := range raw.Grants {
			if e.ExpiresAt != "" {
				if _, err := time.Parse(time.RFC3339, e.ExpiresAt); err != nil {
					return fmt.Errorf("grant %s has invalid expires_at %q (want RFC3339)", fp, e.ExpiresAt)
				}
			}
		}
		return nil
	})
}

// Add adds or updates a grant entry for the given fingerprint.
// Returns true if a write is needed (entry added or updated).
// The fingerprint must be the sha256:<hex> of the capability doc.
// expiresAt and grantedBy are additive T8/S7 fields: an empty expiresAt
// keeps an existing expiry untouched (re-granting never auto-renews; only an
// explicit --expires-in stamps a new one), an empty grantedBy keeps an
// existing provenance record. A grant without expires_at stays valid
// indefinitely, so existing grant files keep working byte-identically.
func (s *Store) Add(fp, repoRoot, capType, capName string, capDoc map[string]any, mShort, expiresAt, grantedBy string) bool {
	now := time.Now().UTC().Format(time.RFC3339)
	if existing, ok := s.grants[fp]; ok {
		// Fingerprint already exists: no write needed (fingerprint IS the identity).
		// Update metadata if changed, keep granted_at and any existing expiry.
		if expiresAt == "" {
			expiresAt = existing.ExpiresAt
		}
		if grantedBy == "" {
			grantedBy = existing.GrantedBy
		}
		if existing.RepoRoot == repoRoot && existing.CapabilityType == capType &&
			existing.CapabilityName == capName && existing.Short == mShort &&
			existing.ExpiresAt == expiresAt && existing.GrantedBy == grantedBy {
			// Identical: no write needed.
			return false
		}
		existing.RepoRoot = repoRoot
		existing.CapabilityType = capType
		existing.CapabilityName = capName
		existing.CapabilityDoc = capDoc
		existing.Short = mShort
		existing.ExpiresAt = expiresAt
		existing.GrantedBy = grantedBy
		existing.Status = "active"
		return true
	}
	s.grants[fp] = &Entry{
		GrantedAt: now, ExpiresAt: expiresAt, GrantedBy: grantedBy,
		Status: "active", Short: mShort,
		RepoRoot: repoRoot, CapabilityType: capType, CapabilityName: capName,
		CapabilityDoc: capDoc,
	}
	return true
}

// Revoke removes the grant for the given fingerprint.
// Returns false if the fingerprint was not present.
func (s *Store) Revoke(fp string) bool {
	_, ok := s.grants[fp]
	if ok {
		delete(s.grants, fp)
		return true
	}
	return false
}

// GrantState is the validity state of a stored grant at consumption time.
// Expiry is a static check here — never a daemon or a background reaper
// (invariant: no daemon): the comparison happens when a command consumes the
// grant, against the clock at that moment.
type GrantState int

const (
	// GrantMissing: no entry for the fingerprint.
	GrantMissing GrantState = iota
	// GrantActive: the entry exists and has not expired.
	GrantActive
	// GrantExpired: the entry exists but its expires_at is in the past
	// (or unparseable: fail-closed, S5). An expired grant is never valid.
	GrantExpired
)

// State reports the validity state of the entry for the fingerprint.
func (s *Store) State(fp string) GrantState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked(fp)
}

// stateLocked is State with the store lock already held.
func (s *Store) stateLocked(fp string) GrantState {
	e, ok := s.grants[fp]
	if !ok {
		return GrantMissing
	}
	if e.ExpiresAt == "" {
		return GrantActive
	}
	t, err := time.Parse(time.RFC3339, e.ExpiresAt)
	if err != nil {
		// Fail-closed: an unparseable expiry is treated as expired, never as
		// granted. (File loads reject unparseable values earlier, exit 2.)
		return GrantExpired
	}
	if !t.After(time.Now()) {
		return GrantExpired
	}
	return GrantActive
}

// Expiry returns the raw expires_at of the entry, or "" when absent.
func (s *Store) Expiry(fp string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.grants[fp]; ok {
		return e.ExpiresAt
	}
	return ""
}

// IsGranted reports whether a fingerprint exists in the store AND is valid:
// an expired grant is not granted (T8/S7), so every consumption point fails
// closed on expiry even where it only asks IsGranted.
func (s *Store) IsGranted(fp string) bool {
	return s.State(fp) == GrantActive
}

// SetGrants replaces the entire grants map (used when loading from piped YAML).
func (s *Store) SetGrants(grants map[string]*Entry) {
	s.grants = grants
}

// StaleToolChanges returns the sorted ids of declared MCP tools whose digest
// differs between currentDoc and any stored grant entry for the same
// capability type/name AND repository root carrying a different fingerprint.
// The grants file is machine-wide, so matching by repoRoot is load-bearing:
// it keeps a refusal from naming wrong tool ids or leaking tool names across
// repositories. It is how a refusal names a changed tool by id without
// contacting the server (S3, invariant 9).
func (s *Store) StaleToolChanges(repoRoot, capType, capName, currentFP string, currentDoc map[string]any) []string {
	seen := map[string]bool{}
	var out []string
	for fp, e := range s.grants {
		if fp == currentFP || e.RepoRoot != repoRoot || e.CapabilityType != capType || e.CapabilityName != capName {
			continue
		}
		if e.CapabilityDoc == nil {
			continue
		}
		for _, id := range manifest.ChangedTools(e.CapabilityDoc, currentDoc) {
			if !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	sort.Strings(out)
	return out
}

// ResolveCapabilities resolves the manifest at repoRoot and returns a map of
// capability id to capability. Exported for use by CLI grant checker.
func ResolveCapabilities(repoRoot string) (string, map[string]suite.Capability, error) {
	return resolveCapabilities(repoRoot)
}

// computeStatus returns the live status for a stored entry.
// Finds the capability by type+name (not fingerprint) to distinguish
// stale (capability exists but fingerprint changed) from orphaned (removed).
func (s *Store) computeStatus(fp string, e *Entry, capChecker CapChecker) string {
	short, caps, err := capChecker.Resolve(e.RepoRoot)
	if err != nil {
		// Manifest missing/unreadable -> orphaned.
		return "orphaned"
	}
	// Find capability by type+name.
	var found *suite.Capability
	for _, c := range caps {
		if c.Type == e.CapabilityType && c.Name == e.CapabilityName {
			cc := c
			found = &cc
			break
		}
	}
	if found == nil {
		// Capability no longer declared -> orphaned.
		return "orphaned"
	}
	// Capability exists. Check fingerprint.
	if found.Fingerprint != fp {
		// Fingerprint changed -> stale.
		return "stale"
	}
	// Expiry is checked before the short match: an expired grant is expired
	// regardless of renames (static check at read time, no daemon).
	if e.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, e.ExpiresAt); err == nil && !t.After(time.Now()) {
			return "expired"
		}
	}
	// Fingerprint matches. Check short (invariant 12).
	if e.Short != "" && e.Short != short {
		return "stale"
	}
	return "active"
}

// ListResult contains the data for --list output.
type ListResult struct {
	GrantsPath    string      `json:"grants_path"`
	Grants        []ListEntry `json:"grants"`
	ActiveCount   int         `json:"active"`
	ExpiredCount  int         `json:"expired"`
	StaleCount    int         `json:"stale"`
	OrphanedCount int         `json:"orphaned"`
}

// ListEntry is one grant entry in --list output.
type ListEntry struct {
	Fingerprint    string         `json:"fingerprint"`
	GrantedAt      string         `json:"granted_at"`
	ExpiresAt      string         `json:"expires_at,omitempty"`
	GrantedBy      string         `json:"granted_by,omitempty"`
	Status         string         `json:"status"`
	Short          string         `json:"short"`
	RepoRoot       string         `json:"repo_root"`
	CapabilityType string         `json:"capability_type"`
	CapabilityName string         `json:"capability_name"`
	CapabilityDoc  map[string]any `json:"capability_doc"`
}

// List returns all grants with live-computed status.
func (s *Store) List(capChecker CapChecker) (*ListResult, error) {
	result := &ListResult{
		GrantsPath: s.path,
		Grants:     []ListEntry{},
	}
	for fp, e := range s.grants {
		status := s.computeStatus(fp, e, capChecker)
		result.Grants = append(result.Grants, ListEntry{
			Fingerprint:    fp,
			GrantedAt:      e.GrantedAt,
			ExpiresAt:      e.ExpiresAt,
			GrantedBy:      e.GrantedBy,
			Status:         status,
			Short:          e.Short,
			RepoRoot:       e.RepoRoot,
			CapabilityType: e.CapabilityType,
			CapabilityName: e.CapabilityName,
			CapabilityDoc:  e.CapabilityDoc,
		})
		switch status {
		case "active":
			result.ActiveCount++
		case "expired":
			result.ExpiredCount++
		case "stale":
			result.StaleCount++
		case "orphaned":
			result.OrphanedCount++
		}
	}
	sort.Slice(result.Grants, func(i, j int) bool {
		return result.Grants[i].Fingerprint < result.Grants[j].Fingerprint
	})
	return result, nil
}

// GrantError is a non-fatal refusal.
type GrantError struct {
	Exit int
	Code string
	Msg  string
}

func (e *GrantError) Error() string { return e.Msg }

func capDocJSON(d map[string]any) []byte {
	if d == nil {
		return nil
	}
	b, _ := json.Marshal(d)
	return b
}
