package cli

// detect implements `jai_faust detect [path]` (S7.1-S7.3, SPEC §4.3/§4.6/§11):
// a READ verb that prints an inferred `boundaries` candidate list for a human
// to review. Every emitted row carries `provenance: "inferred"` — the S2
// vocabulary class that until now stayed reserved (SPEC §4.6) — and the
// evidence that produced it.
//
// It is a draft, never authority: no code path from detect reaches manifest
// edit/save, the lockfile, grants or any write. The package imports only the
// read-side parser (internal/validate, internal/manifest) and pure stdlib
// packages, and every call in this file either reads or computes: the
// manifest, the repository tree and `.git/hooks` names are read; nothing is
// written, spawned or fetched (invariant 9). A test pins that source surface
// (internal/cli/detect_test.go) and the CLI tests pin byte-identical
// manifest, grants and state after a run (cmd/jai_faust/detect_test.go).
//
// `--json` is mandatory as on `schema`: the candidate list is one faust/v1
// document, byte-identical across repeated invocations (invariant 5).
// Exit codes are the existing six: 0 ok, 1 usage (no --json, too many
// arguments), 2 invalid config (invalid manifest, unusable tree root),
// 3 not found (no manifest at the addressed path).

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// provenanceInferred is the S2 vocabulary class (SPEC §4.6) detect is the
// only emitter of: a draft candidate derived deterministically from evidence
// found in the tree — never from a model, never a measurement, never a
// declared policy. The other three classes live in check.go.
const provenanceInferred = "inferred"

const (
	// detectMaxDepth bounds the walk (path components below the repository
	// root); detectMaxEntries bounds the entries visited. A bound that trips
	// adds a warning saying the candidate list is partial — never silently.
	detectMaxDepth   = 6
	detectMaxEntries = 20000
	// detectMaxEvidence caps the evidence rows a candidate carries; the total
	// count travels in evidence_count.
	detectMaxEvidence = 5
)

// The three manifest boundary fields detect may propose candidates for. The
// value is the exact manifest path a human would declare.
const (
	detectFieldDenyPaths      = "boundaries.deny_paths"
	detectFieldDenyClasses    = "boundaries.deny_classes"
	detectFieldProtectedPaths = "boundaries.protected_paths"
)

// The evidence kinds a candidate row can carry.
const (
	detectEvidenceDirectory = "directory"
	detectEvidenceFile      = "file"
	detectEvidenceClassGlob = "class_glob"
	detectEvidenceGitHook   = "git_hook"
)

// detectSecretDirs are the repository-root directories whose name is evidence
// of a secret store; the walk records the directory and does not descend
// (the directory itself is the evidence the candidate names).
var detectSecretDirs = map[string]bool{
	"secrets":  true,
	".secrets": true,
}

// detectGeneratedDirs are the repository-root directories whose name is
// evidence of generated or vendored output.
var detectGeneratedDirs = map[string]bool{
	"dist": true, "build": true, "out": true, "target": true,
	"vendor": true, "node_modules": true, "generated": true, "gen": true,
	"coverage": true, "__pycache__": true, ".venv": true,
}

// detectKeyExtensions are the file extensions that hold key material.
var detectKeyExtensions = map[string]bool{
	".pem": true, ".key": true, ".p12": true, ".pfx": true,
}

// detectSSHKeyNames are the usual ssh private key file names.
var detectSSHKeyNames = map[string]bool{
	"id_rsa": true, "id_dsa": true, "id_ecdsa": true, "id_ed25519": true,
}

// detectData is the data payload of the detect envelope: the manifest it read,
// the repository root it scanned and the inferred candidate list, sorted by
// field then value.
type detectData struct {
	ManifestPath string            `json:"manifest_path"`
	Root         string            `json:"root"`
	Boundaries   []detectCandidate `json:"boundaries"`
}

// detectCandidate is one inferred boundaries candidate. Provenance is the
// last key (additive-only JSON, SPEC §4.6) and is always `inferred`.
type detectCandidate struct {
	Field string `json:"field"`
	Value string `json:"value"`
	// Evidence holds at most detectMaxEvidence rows, sorted by kind then
	// path; EvidenceCount is the total number of distinct evidence entries
	// that produced the candidate.
	Evidence      []detectEvidence `json:"evidence"`
	EvidenceCount int              `json:"evidence_count"`
	Provenance    string           `json:"provenance"`
}

// detectEvidence is one factual piece of evidence behind a candidate: what
// kind of thing was found, where (repo-relative), and a deterministic
// sentence. Never file contents.
type detectEvidence struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Detail string `json:"detail"`
}

// detectCandidateBuf accumulates the distinct evidence of one (field, value)
// candidate keyed by kind+path so a repeated observation never double counts.
type detectCandidateBuf struct {
	field    string
	value    string
	evidence map[string]detectEvidence
}

// detectCollector owns one walk of the repository tree. It only reads.
type detectCollector struct {
	root     string
	files    []string
	buf      map[string]*detectCandidateBuf
	warnings []string
	seen     int
}

func newDetectCollector(root string) *detectCollector {
	return &detectCollector{root: root, buf: map[string]*detectCandidateBuf{}}
}

func (c *detectCollector) add(field, value string, ev detectEvidence) {
	if value == "" {
		return
	}
	key := field + "\x00" + value
	b := c.buf[key]
	if b == nil {
		b = &detectCandidateBuf{field: field, value: value, evidence: map[string]detectEvidence{}}
		c.buf[key] = b
	}
	evKey := ev.Kind + "\x00" + ev.Path
	if _, dup := b.evidence[evKey]; dup {
		return
	}
	b.evidence[evKey] = ev
}

// walk scans the repository root. The root itself must be readable (an error
// there is returned and becomes exit 2); an unreadable entry below the root
// is skipped and named in warnings rather than hidden.
func (c *detectCollector) walk() error {
	return filepath.WalkDir(c.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			rel, rerr := filepath.Rel(c.root, p)
			if rerr != nil || rel == "." {
				return err
			}
			c.warnings = append(c.warnings, fmt.Sprintf("detect: skipped %s: %v", filepath.ToSlash(rel), err))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == c.root {
			return nil
		}
		rel, rerr := filepath.Rel(c.root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		// .git is judged separately (only non-sample hooks under .git/hooks
		// count as evidence); never descend into it.
		if rel == ".git" && d.IsDir() {
			return fs.SkipDir
		}
		depth := strings.Count(rel, "/")
		if depth >= detectMaxDepth {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		c.seen++
		if c.seen > detectMaxEntries {
			c.warnings = append(c.warnings,
				fmt.Sprintf("detect: stopped at the walk bound of %d entries; the candidate list is partial", detectMaxEntries))
			return fs.SkipAll
		}
		if d.IsDir() {
			if depth == 0 {
				if detectSecretDirs[rel] {
					c.add(detectFieldDenyPaths, rel+"/**", detectEvidence{
						Kind:   detectEvidenceDirectory,
						Path:   rel,
						Detail: "directory named like a secret store at the repository root",
					})
					return fs.SkipDir
				}
				if detectGeneratedDirs[rel] {
					c.add(detectFieldProtectedPaths, rel+"/**", detectEvidence{
						Kind:   detectEvidenceDirectory,
						Path:   rel,
						Detail: "generated or vendored directory at the repository root",
					})
					return fs.SkipDir
				}
			}
			return nil
		}
		c.files = append(c.files, rel)
		c.classifyFile(rel)
		return nil
	})
}

// detectPathCandidate names the glob a single file argues for: the exact
// repo-relative path when the file sits at the repository root, and the
// `<top-level component>/**` glob when it sits under a directory — both are
// valid deny_paths globs under manifest.MatchPathGlob.
func detectPathCandidate(rel string) string {
	if i := strings.Index(rel, "/"); i > 0 {
		return rel[:i] + "/**"
	}
	return rel
}

// classifyFile applies the secret-path rules to one walked file.
func (c *detectCollector) classifyFile(rel string) {
	base := path.Base(rel)
	atRoot := !strings.Contains(rel, "/")
	if base == ".env" || strings.HasPrefix(base, ".env.") {
		value := rel
		if atRoot {
			// A root dotenv file argues for the whole family.
			value = ".env*"
		}
		c.add(detectFieldDenyPaths, value, detectEvidence{
			Kind:   detectEvidenceFile,
			Path:   rel,
			Detail: "dotenv file: environment secrets are commonly left here",
		})
	}
	if ext := strings.ToLower(path.Ext(base)); detectKeyExtensions[ext] {
		c.add(detectFieldDenyPaths, detectPathCandidate(rel), detectEvidence{
			Kind:   detectEvidenceFile,
			Path:   rel,
			Detail: "key material file extension " + ext,
		})
	}
	if detectSSHKeyNames[base] {
		c.add(detectFieldDenyPaths, detectPathCandidate(rel), detectEvidence{
			Kind:   detectEvidenceFile,
			Path:   rel,
			Detail: "ssh private key file name",
		})
	}
}

// classifyGitHooks proposes the git_hooks class when a real hook exists under
// .git/hooks. The `.sample` files every clone ships are not evidence of a
// hook and never count.
func (c *detectCollector) classifyGitHooks() {
	entries, err := os.ReadDir(filepath.Join(c.root, ".git", "hooks"))
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".sample") {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		c.add(detectFieldDenyClasses, "git_hooks", detectEvidence{
			Kind:   detectEvidenceGitHook,
			Path:   ".git/hooks/" + name,
			Detail: "git hook present under .git/hooks: a hook runs automatically on git operations (samples excluded)",
		})
	}
}

// classifyClasses proposes a documented boundary class when at least one
// walked file matches one of its globs. It reuses the code-owned class table
// (manifest.BoundaryClassOrder / BoundaryClassGlobs / MatchPathGlob) instead
// of restating any glob here: a manifest can use a class, never define one.
func (c *detectCollector) classifyClasses() {
	for _, id := range manifest.BoundaryClassOrder {
		if id == "git_hooks" {
			continue // judged by classifyGitHooks, not by the walk
		}
		globs := manifest.BoundaryClassGlobs(id)
		for _, rel := range c.files {
			for _, g := range globs {
				if manifest.MatchPathGlob(g, rel) {
					c.add(detectFieldDenyClasses, id, detectEvidence{
						Kind:   detectEvidenceClassGlob,
						Path:   rel,
						Detail: "matches the " + id + " class glob " + g,
					})
					break
				}
			}
		}
	}
}

// candidates renders the accumulated evidence as the sorted candidate list:
// sorted by field then value, each candidate's evidence sorted by kind then
// path and capped at detectMaxEvidence rows.
func (c *detectCollector) candidates() []detectCandidate {
	out := make([]detectCandidate, 0, len(c.buf))
	for _, b := range c.buf {
		keys := make([]string, 0, len(b.evidence))
		for k := range b.evidence {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		rows := make([]detectEvidence, 0, len(keys))
		for i, k := range keys {
			if i == detectMaxEvidence {
				break
			}
			rows = append(rows, b.evidence[k])
		}
		out = append(out, detectCandidate{
			Field:         b.field,
			Value:         b.value,
			Evidence:      rows,
			EvidenceCount: len(keys),
			Provenance:    provenanceInferred,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Field != out[j].Field {
			return out[i].Field < out[j].Field
		}
		return out[i].Value < out[j].Value
	})
	return out
}

// runDetect implements `jai_faust detect [path]`. The dispatcher has already
// enforced --json, so the candidate list is served as one faust/v1 document.
func runDetect(f flags, positional []string, stdout io.Writer) int {
	const cmdName = "detect"
	// Reuse the existing manifest parsing/validation path: it gives the
	// addressable root, the 3 not_found / 2 config_invalid contract every
	// other read verb has, and the manifest warnings.
	mp := resolveManifestPath(f, positional)
	res := validate.Run(validate.Options{ManifestPath: mp, Strict: f.Strict, ConfigPath: f.Config})
	if code := manifestFailure(cmdName, f, res, stdout); code != 0 {
		return code
	}
	root := filepath.Dir(res.ManifestPath)

	c := newDetectCollector(root)
	if err := c.walk(); err != nil {
		return detectFailure(f, fmt.Sprintf("detect: cannot walk %s: %v", root, err), root, stdout)
	}
	c.classifyGitHooks()
	c.classifyClasses()

	warnings := append(nonNil(res.Warnings), c.warnings...)
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(stdout, Envelope{
		Schema:  "faust/v1",
		Command: cmdName,
		OK:      true,
		Data: detectData{
			ManifestPath: res.ManifestPath,
			Root:         root,
			Boundaries:   c.candidates(),
		},
		Warnings: warnings,
		Error:    nil,
		Meta:     Meta{ExitCode: 0},
		Next: []NextEntry{{
			By:          "user",
			Command:     nil,
			Description: "review the inferred candidates (provenance: inferred — a draft, never policy) and declare only the ones you accept in jai_faust.yml; detect writes nothing, grants nothing and locks nothing",
		}},
	})
	return 0
}

// detectFailure is exit 2 config_invalid: the addressed root exists but its
// tree could not be read, so no candidate list is served (a read error never
// looks like an empty, clean repository).
func detectFailure(f flags, msg, root string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "detect",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      "config_invalid",
				Message:   msg,
				Path:      root,
				Retryable: false,
			},
			Meta: Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "make the repository tree readable, then re-run jai_faust detect",
			}},
		})
		return 2
	}
	fmt.Fprintf(stdout, "%s\n", msg)
	return 2
}
