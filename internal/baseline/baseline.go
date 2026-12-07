// Package baseline owns failure attribution (SPEC §4.3 baseline/delta rows,
// T62/S14-S22): the identity of a measurement, the enumeration of the checks
// faust.yml already declares, execution with a timeout and captured output,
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
// clean commit produces false attributions. When git is unavailable or the
// identity cannot be computed the verdict is `incomparable`, and no caller
// may exit 0 on it.
//
// Nothing in this package prints: execution captures stdout and stderr into
// bounded buffers and reports only a digest and an exit code (requirement 6:
// text output is one short line per check, never the command's output).
package baseline

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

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
}

// Equal reports identity equality across all four members (S17: dirty is
// part of the identity).
func (i Identity) Equal(o Identity) bool {
	return i.Sha == o.Sha && i.TreeHash == o.TreeHash &&
		i.DiffHash == o.DiffHash && i.Dirty == o.Dirty
}

// Clean returns the identity of the base commit measured with a matching
// worktree: the natural baseline of a commit, and the delta lookup key.
func (i Identity) Clean() Identity {
	return Identity{Sha: i.Sha, TreeHash: i.TreeHash}
}

// Short is the human-facing form: the abbreviated commit plus a dirty marker.
func (i Identity) Short() string {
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
// on two clones prints the same line.
func (i Identity) String() string {
	diff := i.DiffHash
	if diff == "" {
		diff = "(clean)"
	}
	return fmt.Sprintf("sha=%s tree=%s diff=%s dirty=%v", i.Short(), shortHash(i.TreeHash), diff, i.Dirty)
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
// HEAD. Nothing is checked out and nothing is executed here.
func ComputeIdentity(repoRoot, rev string) (Identity, error) {
	if rev == "" {
		rev = "HEAD"
	}
	sha, err := gitOutput(repoRoot, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil || sha == "" {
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
