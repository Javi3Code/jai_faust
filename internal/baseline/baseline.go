// Package baseline owns failure attribution (SPEC §4.3 baseline/delta rows,
// T62/S14-S22): the identity of a measurement, the enumeration of the checks
// jai_faust.yml already declares, execution with a timeout and captured output,
// the output digest, the classification vocabulary, and the atomic per-repo
// record with replay and retention.
//
// Friction law (S14): nothing here adds manifest surface. The check set is
// what the manifest already declares — verification.checks[] (plain command
// strings) in declaration order, then commands.*.cmd with its cwd, env,
// timeout_s and stdin_mode in sorted key order (commands are a map in the
// manifest model, so declaration order does not survive decoding; S25.8). No
// new field, no daemon, no prompt, no TTY, no environment expansion.
//
// Identity (S17) is the four-tuple (sha, tree_hash, diff_hash, dirty).
// `dirty` is part of the identity on purpose: the first invocation of a task
// usually happens on an already dirty tree, and comparing that against a
// clean commit produces false attributions. Where no git commit resolves — no
// git binary, no repository, or a repository with no commit — the identity is
// a content identity instead (faust-content-identity S3): `kind: "content"`,
// an empty `sha`, and a `sha256:` digest over the repository's files, with no
// diff and no dirty flag, because there is no base commit to compare against.
// When the identity cannot be computed at all — an explicit `--ref` that does
// not resolve, or a content walk that fails (unreadable file, walk error) —
// the verdict is `incomparable`, and no caller may exit 0 on it.
//
// Nothing in this package prints: execution captures stdout and stderr into
// bounded buffers and reports only a digest and an exit code (requirement 6:
// text output is one short line per check, never the command's output).
package baseline

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// ContentKind is the discriminator of a content identity (faust-content-
// identity S3): the identity computed over the repository content where no
// git commit resolves. A git identity carries the empty kind.
const ContentKind = "content"

// Identity is the identity of one measurement: the base commit, its tree, a
// digest of the uncommitted difference against that commit, and whether the
// worktree differs from it at all.
type Identity struct {
	// Sha is the full 40-hex commit hash of the base revision.
	Sha string `json:"sha"`
	// TreeHash is the tree object of that commit (40-hex).
	TreeHash string `json:"tree_hash"`
	// DiffHash is "sha256:<64 hex>" over the uncommitted difference against
	// the base commit (tracked diff plus untracked file content), or "" when
	// the worktree matches the base commit exactly.
	DiffHash string `json:"diff_hash"`
	// Dirty reports whether the worktree differs from the base commit. It is
	// part of the identity: a dirty measurement never equals a clean one.
	Dirty bool `json:"dirty"`
	// Kind discriminates the kind of identity: "" (absent from JSON) is the
	// git identity of the four-tuple above; ContentKind is the content
	// identity computed over the repository content where no commit resolves
	// (faust-content-identity S3). Additive: a git identity never carries it.
	Kind string `json:"kind,omitempty"`
}

// Equal reports identity equality across all members (S17: dirty is
// part of the identity).
func (i Identity) Equal(o Identity) bool {
	return i.Sha == o.Sha && i.TreeHash == o.TreeHash &&
		i.DiffHash == o.DiffHash && i.Dirty == o.Dirty && i.Kind == o.Kind
}

// Clean returns the identity of the base commit measured with a matching
// worktree: the natural baseline of a commit, and the delta lookup key.
func (i Identity) Clean() Identity {
	return Identity{Sha: i.Sha, TreeHash: i.TreeHash, Kind: i.Kind}
}

// Short is the human-facing form: the abbreviated commit plus a dirty marker.
// A content identity renders as `content-<12 hex>`: it names the digest and
// never a commit, and carries no dirty marker, because there is no base
// commit to be dirty against (faust-content-identity S3).
func (i Identity) Short() string {
	if i.Kind == ContentKind {
		return "content-" + contentDigestTail(i)
	}
	sha := i.Sha
	if len(sha) > 12 {
		sha = sha[:12]
	}
	if i.Dirty {
		return sha + "+dirty"
	}
	return sha
}

// String renders the identity without any repository path, so the same commit
// on two clones prints the same line. A content identity names its kind and
// its digest, and never claims a sha, a diff or a dirty flag against a base
// commit that does not exist (faust-content-identity S3).
func (i Identity) String() string {
	if i.Kind == ContentKind {
		return fmt.Sprintf("kind=content digest=%s", contentDigestTail(i))
	}
	diff := i.DiffHash
	if diff == "" {
		diff = "(clean)"
	}
	return fmt.Sprintf("sha=%s tree=%s diff=%s dirty=%v", i.Short(), shortHash(i.TreeHash), diff, i.Dirty)
}

// contentDigestTail is the readable part of a content identity's tree digest.
func contentDigestTail(i Identity) string {
	return shortHash(strings.TrimPrefix(i.TreeHash, "sha256:"))
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

// IncomparableError is the S17 failure: git is unavailable, the directory is
// not a repository, or the identity cannot be computed. The verdict is
// incomparable and the exit code is never 0.
type IncomparableError struct {
	Msg string
}

func (e *IncomparableError) Error() string { return e.Msg }

// ComputeIdentity computes the identity of repoRoot relative to the base
// revision rev ("" means HEAD). --ref names a concrete commit: its sha and
// tree become the identity's base, and the difference is measured against it,
// so a worktree that differs from that commit is dirty even when it matches
// HEAD. Nothing is checked out and nothing is executed here. stateDir is the
// machine state directory the caller records into; it never enters a content
// identity (faust-content-identity S4).
func ComputeIdentity(repoRoot, rev, stateDir string) (Identity, error) {
	if rev == "" {
		rev = "HEAD"
	}
	sha, err := gitOutput(repoRoot, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil || sha == "" {
		if rev == "HEAD" {
			// No commit resolves and none was named (no git binary, no
			// repository, or a repository with no commit): the content
			// identity stands in (faust-content-identity S3). An explicit
			// --ref that does not resolve stays incomparable — the caller
			// named a revision, and the tool must not silently measure
			// something else.
			return computeContentIdentity(repoRoot, stateDir)
		}
		return Identity{}, &IncomparableError{Msg: fmt.Sprintf(
			"identity is incomparable: cannot resolve git revision %q in %s (git is unavailable or this directory is not a git repository)",
			rev, repoRoot)}
	}
	tree, err := gitOutput(repoRoot, "rev-parse", "--verify", "--quiet", sha+"^{tree}")
	if err != nil || tree == "" {
		return Identity{}, &IncomparableError{Msg: fmt.Sprintf(
			"identity is incomparable: cannot resolve the tree of commit %s", sha)}
	}

	// Tracked difference against the base commit (staged and unstaged alike).
	diff, err := gitBytes(repoRoot, "diff", "--binary", sha)
	if err != nil {
		return Identity{}, &IncomparableError{Msg: fmt.Sprintf(
			"identity is incomparable: cannot read the working tree difference of %s: %v", repoRoot, err)}
	}

	// Untracked content, one entry per file (-uall), so a new file the checks
	// read moves the identity. Ignored files never enter the identity: a
	// report that writes a gitignored log must not invalidate its own record.
	status, err := gitBytes(repoRoot, "status", "--porcelain", "-uall", "-z")
	if err != nil {
		return Identity{}, &IncomparableError{Msg: fmt.Sprintf(
			"identity is incomparable: cannot read the working tree status of %s: %v", repoRoot, err)}
	}
	untracked := map[string]string{}
	for _, record := range strings.Split(string(status), "\x00") {
		if len(record) < 4 || !strings.HasPrefix(record, "?? ") {
			continue
		}
		rel := record[3:]
		untracked[rel] = fileDigest(repoRoot, rel)
	}

	id := Identity{Sha: sha, TreeHash: tree}
	if len(diff) == 0 && len(untracked) == 0 {
		return id, nil
	}
	id.Dirty = true
	id.DiffHash = diffIdentity(tree, diff, untracked)
	return id, nil
}

// diffIdentity digests the uncommitted difference deterministically: the base
// tree, the tracked diff bytes, and every untracked path with its content
// digest, sorted by path. The base commit's path never enters the digest.
func diffIdentity(tree string, diff []byte, untracked map[string]string) string {
	paths := make([]string, 0, len(untracked))
	for p := range untracked {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	diffSum := sha256.Sum256(diff)
	var b strings.Builder
	b.WriteString("tree " + tree + "\n")
	b.WriteString("diff " + hex.EncodeToString(diffSum[:]) + "\n")
	for _, p := range paths {
		b.WriteString("untracked " + p + " " + untracked[p] + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// fileDigest hashes one untracked path. A directory or unreadable entry keeps
// a stable marker instead of failing the identity.
func fileDigest(repoRoot, rel string) string {
	path := rel
	if !strings.HasPrefix(path, string(os.PathSeparator)) {
		path = repoRoot + string(os.PathSeparator) + rel
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "unreadable"
	}
	if info.IsDir() {
		return "dir"
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, terr := os.Readlink(path)
		if terr != nil {
			return "unreadable"
		}
		sum := sha256.Sum256([]byte("symlink:" + target))
		return hex.EncodeToString(sum[:])
	}
	data, rerr := os.ReadFile(path)
	if rerr != nil {
		return "unreadable"
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// contentEntry is one file that enters the content identity.
type contentEntry struct {
	// rel is the slash-separated path relative to the repository root.
	rel string
	// digest is the file's content digest, or a stable marker.
	digest string
}

// computeContentIdentity computes the identity of repoRoot over its content
// (faust-content-identity S3): deterministic across clones and machines,
// independent of VCS internals and of the state directory. `.git` at any depth
// and the state directory never enter the digest; ignored paths follow the
// documented .gitignore subset (ignore.go). An unreadable file or a walk error
// makes the identity incomparable (S5): nothing unmeasured is ever green.
func computeContentIdentity(repoRoot, stateDir string) (Identity, error) {
	entries, err := walkContent(repoRoot, stateDir)
	if err != nil {
		return Identity{}, &IncomparableError{Msg: fmt.Sprintf(
			"identity is incomparable: cannot compute the content identity of %s: %v", repoRoot, err)}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	var b strings.Builder
	b.WriteString("faust-content-identity/v1\n")
	for _, e := range entries {
		b.WriteString("file " + e.rel + " " + e.digest + "\n")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return Identity{TreeHash: "sha256:" + hex.EncodeToString(sum[:]), Kind: ContentKind}, nil
}

// walkContent lists every file of repoRoot that enters the content identity:
// the repository's files minus `.git`, minus the state directory, minus the
// paths the documented .gitignore subset ignores. Directories themselves never
// enter the digest (a clone does not reproduce empty directories), so the
// identity is stable across clones.
func walkContent(repoRoot, stateDir string) ([]contentEntry, error) {
	stateRoot := ""
	if stateDir != "" {
		if abs, err := filepath.Abs(stateDir); err == nil {
			if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
				abs = resolved
			}
			stateRoot = abs
		}
	}
	ignores := &ignoreSet{byDir: map[string][]ignoreRule{}}
	var entries []contentEntry
	err := filepath.WalkDir(repoRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == repoRoot {
			// The repository root's own .gitignore rules apply to everything.
			return ignores.loadDir("", p)
		}
		rel, rerr := filepath.Rel(repoRoot, p)
		if rerr != nil {
			return rerr
		}
		relSlash := filepath.ToSlash(rel)

		// .git never enters the digest, at any depth.
		for _, seg := range strings.Split(relSlash, "/") {
			if seg == ".git" {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
		}

		// The state directory never enters the digest, wherever it lives.
		if stateRoot != "" {
			if abs, aerr := filepath.Abs(p); aerr == nil {
				if resolved, rerr := filepath.EvalSymlinks(abs); rerr == nil {
					abs = resolved
				}
				if abs == stateRoot || strings.HasPrefix(abs, stateRoot+string(os.PathSeparator)) {
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
			}
		}

		// The documented ignore subset (S4): a directory match skips its
		// subtree, so a negation cannot re-include a path under an excluded
		// directory — exactly the limit git's own documentation states.
		rules := ignores.active(path.Dir(relSlash))
		if ignores.ignored(relSlash, d.IsDir(), rules) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return ignores.loadDir(relSlash, p)
		}

		digest, derr := contentFileDigest(p)
		if derr != nil {
			return derr
		}
		entries = append(entries, contentEntry{rel: relSlash, digest: digest})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

// contentFileDigest digests one file of the content identity: the content for
// a regular file, the link target for a symlink, and a stable marker for a
// non-regular file. An unreadable file is an error — the identity fails closed
// (S5) rather than recording a marker for bytes it could not read.
func contentFileDigest(p string) (string, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, terr := os.Readlink(p)
		if terr != nil {
			return "", terr
		}
		sum := sha256.Sum256([]byte("symlink:" + target))
		return hex.EncodeToString(sum[:]), nil
	}
	if !info.Mode().IsRegular() {
		return "special", nil
	}
	data, rerr := os.ReadFile(p)
	if rerr != nil {
		return "", rerr
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// gitOutput runs git in repoRoot and returns its trimmed stdout.
func gitOutput(repoRoot string, args ...string) (string, error) {
	out, err := gitBytes(repoRoot, args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// gitBytes runs git in repoRoot, never through a shell, and returns stdout.
// stderr is captured for the error message only, never reported as output.
func gitBytes(repoRoot string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repoRoot}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out, errBuf strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return []byte(out.String()), nil
}
