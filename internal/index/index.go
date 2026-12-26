// Package index owns the machine-wide index: the scan that rebuilds it and
// the cache read/write around it (SPEC §6.4, invariant 10). The index lives
// at <state dir>/index.json (default ~/.local/state/jai_faust, overridable via
// FAUST_STATE_DIR), is sorted by short, carries no timestamps, and is a pure
// function of the discovered manifests: scan twice produces byte-identical
// bytes (invariant 5). It is a cache: it may be deleted at any time and is
// never the source of truth — the committed jai_faust.yml in each repo is.
//
// scan walks the filesystem only: it decodes and validates every discovered
// jai_faust.yml with internal/validate and spawns nothing, makes no network call
// (invariant 9), and never enables or grants anything (invariant 7).
package index

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// FileName is the index file name inside the state dir (SPEC §1.3).
const FileName = "index.json"

// DefaultDepth is the default --depth: directory levels below each root in
// which a jai_faust.yml may be discovered.
const DefaultDepth = 3

// pruneDirs are directories scan never descends into (vendor/junk trees).
// Pruning is unconditional; the --prune flag exists for uniform invocation.
var pruneDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".venv": true,
	"dist": true, "build": true, "__pycache__": true, ".cache": true,
}

// StateDir returns the machine state directory: $FAUST_STATE_DIR when set,
// else $HOME/.local/state/jai_faust (invariant 10). Tests always override it so
// they never touch the real home dir, consistent with the FAUST_CONFIG_DIR
// pattern in internal/manifest.
func StateDir() string {
	if d := os.Getenv("FAUST_STATE_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "jai_faust")
}

// DefaultIndexPath is the canonical index location.
func DefaultIndexPath() string {
	return filepath.Join(StateDir(), FileName)
}

// Entry is one indexed manifest. Every slice is always present (empty, never
// null) so marshaling is deterministic; there are no timestamps.
type Entry struct {
	Short     string   `json:"short"`
	Name      string   `json:"name"`
	Purpose   string   `json:"purpose"`
	Path      string   `json:"path"` // resolved repo root (absolute)
	Stack     []string `json:"stack"`
	Commands  []string `json:"commands"` // sorted command keys
	Services  []string `json:"services"`
	MCP       []string `json:"mcp"`
	Skills    []string `json:"skills"`
	Subagents []string `json:"subagents"`
	Hash      string   `json:"hash"` // sha256 hex of the manifest bytes
}

// Index is the whole cache document.
type Index struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
}

// Marshal renders the index deterministically: 2-space indent, trailing
// newline, stable struct key order, entries already sorted.
func (idx *Index) Marshal() ([]byte, error) {
	if idx.Entries == nil {
		idx.Entries = []Entry{}
	}
	b, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// Load reads the index at path. A missing file is not an error: the index is
// a cache (invariant 10) and Load returns (nil, nil). A corrupt or version-
// mismatched file is an error; callers decide whether to fail closed or skip.
func Load(path string) (*Index, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var idx Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", path, err)
	}
	if idx.Version != 1 {
		return nil, fmt.Errorf("%s: unsupported index version %d", path, idx.Version)
	}
	if idx.Entries == nil {
		idx.Entries = []Entry{}
	}
	return &idx, nil
}

// Save writes the index atomically (invariant 3: temp + fsync + re-read +
// validate + rename, serialized by an advisory lock) via internal/atomicfs.
func Save(path string, idx *Index) error {
	data, err := idx.Marshal()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicfs.Write(path, data, 0o644, func(staged string) error {
		stagedIdx, err := Load(staged)
		if err != nil {
			return err
		}
		if len(stagedIdx.Entries) != len(idx.Entries) {
			return fmt.Errorf("staged index has %d entries, want %d", len(stagedIdx.Entries), len(idx.Entries))
		}
		return nil
	})
}

// ScanError classifies a scan failure into a stable envelope code.
type ScanError struct {
	Code string // "not_found" (exit 3) or "config_invalid" (exit 2)
	Path string
	Msg  string
}

func (e *ScanError) Error() string { return e.Msg }

// ScanOptions configures one scan run.
type ScanOptions struct {
	Roots      []string // empty: configured roots, then $HOME (SPEC §6.4)
	Depth      int      // 0: DefaultDepth
	ConfigPath string   // machine config (whitelist + optional roots)
	IndexPath  string   // empty: DefaultIndexPath()
	DryRun     bool
}

// ScanResult reports what a scan discovered and (unless DryRun) wrote.
type ScanResult struct {
	Roots     []string
	Entries   []Entry
	IndexPath string
	Changed   bool             // index bytes differ from what was on disk before
	Wrote     bool             // false under --dry-run
	Invalid   []manifest.Issue // violations of invalid manifests, path-prefixed
}

// Scan walks the roots, decodes and validates every jai_faust.yml it finds, and
// rebuilds the index. The index is written only when every discovered
// manifest is valid (validate-before-write); otherwise ScanResult.Invalid
// carries the violations and nothing is written. Roots default to the
// configured roots (roots: in the machine config) and then $HOME.
func Scan(opts ScanOptions) (*ScanResult, error) {
	roots := opts.Roots
	if len(roots) == 0 {
		configured, err := manifest.LoadRoots(opts.ConfigPath)
		if err != nil {
			return nil, &ScanError{Code: "config_invalid", Msg: "machine config: " + err.Error()}
		}
		roots = configured
	}
	if len(roots) == 0 {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil, &ScanError{Code: "config_invalid", Msg: "no scan roots: set roots in the machine config or pass --root"}
		}
		roots = []string{home}
	}
	for _, r := range roots {
		if _, err := os.Lstat(r); err != nil {
			return nil, &ScanError{Code: "not_found", Path: r, Msg: "scan root not found: " + r}
		}
	}
	depth := opts.Depth
	if depth <= 0 {
		depth = DefaultDepth
	}
	indexPath := opts.IndexPath
	if indexPath == "" {
		indexPath = DefaultIndexPath()
	}

	var entries []Entry
	var invalid []manifest.Issue
	for _, root := range roots {
		rootEntries, rootInvalid, err := walk(root, depth, opts.ConfigPath)
		if err != nil {
			return nil, &ScanError{Code: "config_invalid", Path: root, Msg: err.Error()}
		}
		entries = append(entries, rootEntries...)
		invalid = append(invalid, rootInvalid...)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Short != entries[j].Short {
			return entries[i].Short < entries[j].Short
		}
		return entries[i].Path < entries[j].Path
	})
	sort.Slice(invalid, func(i, j int) bool {
		if invalid[i].Message != invalid[j].Message {
			return invalid[i].Message < invalid[j].Message
		}
		return invalid[i].Code < invalid[j].Code
	})

	idx := &Index{Version: 1, Entries: entries}
	res := &ScanResult{Roots: roots, Entries: entries, IndexPath: indexPath, Invalid: invalid}
	if len(invalid) > 0 {
		// Validate-before-write: an invalid discovered manifest blocks the
		// write; the existing index stays byte-identical.
		return res, nil
	}

	// changed: the new bytes differ from what is on disk (a missing index
	// counts as changed).
	before, _ := os.ReadFile(indexPath)
	after, err := idx.Marshal()
	if err != nil {
		return nil, &ScanError{Code: "config_invalid", Msg: err.Error()}
	}
	res.Changed = !bytes.Equal(before, after)
	if opts.DryRun {
		return res, nil
	}
	if err := Save(indexPath, idx); err != nil {
		return nil, &ScanError{Code: "config_invalid", Path: indexPath, Msg: "cannot write index: " + err.Error()}
	}
	res.Wrote = true
	return res, nil
}

// walk descends one root and collects indexed entries plus path-prefixed
// violations for invalid manifests. Symlinked jai_faust.yml files are skipped:
// the manifest must be a regular file inside the repository.
func walk(root string, depth int, configPath string) ([]Entry, []manifest.Issue, error) {
	var entries []Entry
	var invalid []manifest.Issue
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && pruneDirs[d.Name()] {
				return filepath.SkipDir
			}
			rel, relErr := filepath.Rel(root, p)
			if relErr != nil {
				return relErr
			}
			if rel != "." && strings.Count(rel, string(filepath.Separator))+1 > depth {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() != "jai_faust.yml" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			invalid = append(invalid, manifest.Issue{
				Code:    "decode_error",
				Message: p + ": cannot read manifest: " + rerr.Error(),
			})
			return nil
		}
		res := validate.Run(validate.Options{ManifestPath: p, ConfigPath: configPath})
		if res.NotFound || len(res.Violations) > 0 {
			for _, v := range res.Violations {
				invalid = append(invalid, manifest.Issue{
					Code:    v.Code,
					Message: p + ": " + v.Message,
					Field:   v.Field,
				})
			}
			if res.NotFound {
				invalid = append(invalid, manifest.Issue{
					Code:    "not_found",
					Message: p + ": jai_faust.yml not found",
				})
			}
			return nil
		}
		m := res.Manifest
		// Canonicalize the repo root so uniqueness comparisons against
		// validate/ls (which resolve through the process cwd) agree even on
		// symlinked temp dirs (macOS /var -> /private/var).
		entryPath := filepath.Dir(res.ManifestPath)
		if resolved, rerr := filepath.EvalSymlinks(entryPath); rerr == nil {
			entryPath = resolved
		}
		sum := sha256.Sum256(data)
		entry := Entry{
			Short:     m.Short,
			Name:      m.Name,
			Purpose:   m.Purpose,
			Path:      entryPath,
			Stack:     nonNil(m.Stack),
			Commands:  sortedKeys(m.Commands),
			Services:  []string{},
			MCP:       []string{},
			Skills:    []string{},
			Subagents: []string{},
			Hash:      hex.EncodeToString(sum[:]),
		}
		for _, s := range m.Services {
			entry.Services = append(entry.Services, s.Name)
		}
		if t := m.Tooling; t != nil {
			for _, s := range t.MCP {
				entry.MCP = append(entry.MCP, s.Name)
			}
			entry.Skills = nonNil(t.Skills)
			for _, sa := range t.Subagents {
				entry.Subagents = append(entry.Subagents, sa.Name)
			}
		}
		entries = append(entries, entry)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return entries, invalid, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func sortedKeys[K ~string, V any](m map[K]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	return keys
}
