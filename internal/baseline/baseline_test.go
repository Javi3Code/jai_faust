package baseline

// Unit tests for the attribution core (T62/S14-S22): identity of a
// measurement, enumeration of the checks jai_faust.yml already declares,
// execution with timeout and captured output, the output digest, the
// classification vocabulary and the atomic per-repo store with replay and
// retention. Every test uses temporary directories; nothing here reads or
// writes the machine state dir.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// ── helpers ───────────────────────────────────────────────────────────────

func gitAvailable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func gitCommit(t *testing.T, dir, msg string) {
	t.Helper()
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "-c", "user.name=jai_faust", "-c", "user.email=jai_faust@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", msg)
}

// gitRepo builds a committed git repository with one tracked file.
func gitRepo(t *testing.T) string {
	t.Helper()
	gitAvailable(t)
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	gitRun(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "src.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCommit(t, dir, "init")
	return dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func parseManifest(t *testing.T, body string) *manifest.Manifest {
	t.Helper()
	m, issues := manifest.Parse([]byte(body))
	if len(issues) > 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	if m == nil {
		t.Fatal("manifest did not decode")
	}
	return m
}

func rec(name, cmd, status, digest string, exit int) CheckRecord {
	return CheckRecord{Name: name, Cmd: cmd, Status: status, OutputDigest: digest, ExitCode: exit}
}

// ── identity (S17) ────────────────────────────────────────────────────────

func TestIdentityCleanTree(t *testing.T) {
	repo := gitRepo(t)
	id, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatalf("ComputeIdentity: %v", err)
	}
	if id.Dirty {
		t.Fatalf("clean tree reported dirty: %+v", id)
	}
	if id.DiffHash != "" {
		t.Fatalf("clean tree diff_hash = %q, want empty", id.DiffHash)
	}
	if len(id.Sha) != 40 || len(id.TreeHash) != 40 {
		t.Fatalf("sha/tree_hash are not 40-hex: %+v", id)
	}
	if strings.Contains(id.String(), repo) {
		t.Fatalf("identity must not carry the repo path: %q", id.String())
	}
	again, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatalf("ComputeIdentity (repeat): %v", err)
	}
	if !id.Equal(again) {
		t.Fatalf("identity is not deterministic: %+v vs %+v", id, again)
	}
}

func TestIdentityDirtyIsPartOfIdentity(t *testing.T) {
	repo := gitRepo(t)
	clean, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}

	src := filepath.Join(repo, "src.txt")
	writeFile(t, src, "bad\n")
	dirty1, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !dirty1.Dirty || dirty1.DiffHash == "" {
		t.Fatalf("edited tree not reported dirty: %+v", dirty1)
	}
	if dirty1.Equal(clean) {
		t.Fatal("dirty identity equals the clean identity: dirty must be part of the identity (S17)")
	}
	if dirty1.Sha != clean.Sha || dirty1.TreeHash != clean.TreeHash {
		t.Fatalf("the base commit changed: %+v vs %+v", dirty1, clean)
	}
	if got := dirty1.Clean(); !got.Equal(clean) {
		t.Fatalf("Clean() = %+v, want the clean identity %+v", got, clean)
	}

	again, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !dirty1.Equal(again) {
		t.Fatalf("dirty identity is not deterministic: %+v vs %+v", dirty1, again)
	}

	writeFile(t, src, "worse\n")
	dirty2, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if dirty2.DiffHash == dirty1.DiffHash {
		t.Fatal("different edited content produced the same diff_hash")
	}

	// Untracked content is part of the identity too: a new file the checks
	// read must move the identity.
	writeFile(t, filepath.Join(repo, "extra.txt"), "x\n")
	dirty3, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !dirty3.Dirty || dirty3.DiffHash == dirty2.DiffHash {
		t.Fatalf("untracked content did not move the identity: %+v vs %+v", dirty3, dirty2)
	}
}

func TestIdentityRefIsTheBaseCommit(t *testing.T) {
	repo := gitRepo(t)
	first := gitRun(t, repo, "rev-parse", "HEAD")
	writeFile(t, filepath.Join(repo, "second.txt"), "two\n")
	gitCommit(t, repo, "second")

	id, err := ComputeIdentity(repo, first, "")
	if err != nil {
		t.Fatalf("ComputeIdentity --ref: %v", err)
	}
	if id.Sha != first {
		t.Fatalf("sha = %q, want the --ref commit %q", id.Sha, first)
	}
	if !id.Dirty {
		t.Fatalf("worktree differs from --ref but the identity says clean: %+v", id)
	}
}

// ── content identity (faust-content-identity S3-S6) ──────────────────────

// contentRepo builds a plain directory holding a manifest and an ignore file,
// with no git anywhere: the place the daily verb used to refuse.
func contentRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "jai_faust.yml"), "version: 1\nname: demo\nshort: demo\npurpose: Content identity repository.\npath: \".\"\n")
	writeFile(t, filepath.Join(dir, "src.txt"), "ok\n")
	writeFile(t, filepath.Join(dir, ".gitignore"), "counter.txt\n*.log\nlogs/\n/root-only.txt\n")
	return dir
}

// copyTree copies the files of src into dst (the fixtures carry no symlinks).
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestContentIdentityWhereNoCommitResolves(t *testing.T) {
	// S3: no git binary, no repository, or a repository with no commit — the
	// identity is a content identity, never a commit that does not exist.
	dir := contentRepo(t)
	id, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatalf("ComputeIdentity on a directory with no git: %v (want a content identity)", err)
	}
	if id.Kind != ContentKind {
		t.Fatalf("kind = %q, want %q", id.Kind, ContentKind)
	}
	if id.Sha != "" {
		t.Fatalf("sha = %q, want empty: no commit resolves", id.Sha)
	}
	if !strings.HasPrefix(id.TreeHash, "sha256:") || len(id.TreeHash) != len("sha256:")+64 {
		t.Fatalf("tree_hash = %q, want sha256:<64 hex>", id.TreeHash)
	}
	if id.DiffHash != "" || id.Dirty {
		t.Fatalf("content identity claims a diff/dirty against a base that does not exist: %+v", id)
	}
	again, err := ComputeIdentity(dir, "", "")
	if err != nil || !id.Equal(again) {
		t.Fatalf("content identity is not deterministic: %+v vs %+v (%v)", id, again, err)
	}
}

func TestContentIdentityIsCloneStable(t *testing.T) {
	// S3: deterministic across clones and machines, and an edit moves it.
	src := contentRepo(t)
	dst := filepath.Join(t.TempDir(), "clone")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	copyTree(t, src, dst)
	idA, errA := ComputeIdentity(src, "", "")
	idB, errB := ComputeIdentity(dst, "", "")
	if errA != nil || errB != nil {
		t.Fatalf("ComputeIdentity: %v / %v", errA, errB)
	}
	if !idA.Equal(idB) {
		t.Fatalf("clone identity differs: %+v vs %+v", idA, idB)
	}
	writeFile(t, filepath.Join(src, "src.txt"), "changed\n")
	idC, err := ComputeIdentity(src, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if idC.Equal(idA) || idC.TreeHash == idA.TreeHash {
		t.Fatal("an edit did not move the content identity")
	}
}

func TestContentIdentityHonestRendering(t *testing.T) {
	// S3: Short() and String() never claim a base commit that does not exist,
	// and never say clean or dirty.
	id := Identity{TreeHash: "sha256:" + strings.Repeat("ab", 32), Kind: ContentKind}
	short := id.Short()
	if !strings.HasPrefix(short, "content-") {
		t.Fatalf("Short() = %q, want the content- prefix", short)
	}
	if strings.Contains(short, "dirty") || strings.Contains(short, "+") {
		t.Fatalf("Short() = %q, must not claim a dirty marker", short)
	}
	s := id.String()
	if !strings.Contains(s, "kind=content") {
		t.Fatalf("String() = %q, want the kind named", s)
	}
	if strings.Contains(s, "dirty") || strings.Contains(s, "sha=") || strings.Contains(s, "(clean)") {
		t.Fatalf("String() = %q, must not claim sha/diff/dirty against a base that does not exist", s)
	}
}

func TestContentIdentityExplicitRefStaysIncomparable(t *testing.T) {
	// S2/S5: --ref naming a revision that does not resolve stays incomparable;
	// the content fallback belongs to the default HEAD only. And where a
	// commit does resolve, the git identity is unchanged (S2).
	repo := gitRepo(t)
	_, err := ComputeIdentity(repo, "nosuchref", "")
	if err == nil {
		t.Fatal("want an incomparable error for an explicit --ref that does not resolve")
	}
	var inc *IncomparableError
	if !errors.As(err, &inc) {
		t.Fatalf("error = %T %v, want *IncomparableError", err, err)
	}
	id, err := ComputeIdentity(repo, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if id.Kind != "" || len(id.Sha) != 40 || len(id.TreeHash) != 40 {
		t.Fatalf("the git identity changed: %+v", id)
	}
}

func TestContentIdentityNoCommitRepository(t *testing.T) {
	// S3: a repository with no commit is covered by the content identity.
	gitAvailable(t)
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	writeFile(t, filepath.Join(dir, "src.txt"), "ok\n")
	id, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatalf("a repository with no commit must still get an identity: %v", err)
	}
	if id.Kind != ContentKind || id.Sha != "" {
		t.Fatalf("identity = %+v, want the content identity", id)
	}
}

func TestContentIdentityGitignoreSubset(t *testing.T) {
	// S4: ignored paths must not destabilise the identity. The subset is the
	// one declared in SPEC and the served limits: unanchored basename match,
	// *.log-style globs, directory patterns, root-anchored patterns, negation
	// (last match wins) and nested .gitignore files.
	dir := contentRepo(t)
	base, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}

	// counter.txt (unanchored, at any depth), *.log (glob), logs/ (directory)
	// and /root-only.txt (root-anchored) are written: the identity does not
	// move.
	writeFile(t, filepath.Join(dir, "counter.txt"), "xxxx\n")
	writeFile(t, filepath.Join(dir, "any.log"), "noise\n")
	writeFile(t, filepath.Join(dir, "logs", "build.log"), "noise\n")
	writeFile(t, filepath.Join(dir, "root-only.txt"), "noise\n")
	writeFile(t, filepath.Join(dir, "sub", "counter.txt"), "xxxx\n")
	after, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !after.Equal(base) {
		t.Fatalf("ignored paths moved the identity: %s vs %s", base.TreeHash, after.TreeHash)
	}

	// A negation re-includes what an earlier pattern matched: !keep.log
	// against *.log, last match wins.
	writeFile(t, filepath.Join(dir, ".gitignore"), "*.log\n!keep.log\n")
	rebased, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "keep.log"), "kept\n")
	withKeep, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if withKeep.Equal(rebased) {
		t.Fatal("!keep.log did not re-include the file: negation broken")
	}
	writeFile(t, filepath.Join(dir, "drop.log"), "dropped\n")
	withDrop, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !withDrop.Equal(withKeep) {
		t.Fatal("*.log ignored drop.log despite the negation above it")
	}

	// A nested .gitignore applies to its own directory only.
	writeFile(t, filepath.Join(dir, "sub", ".gitignore"), "inner.txt\n")
	writeFile(t, filepath.Join(dir, "sub", "inner.txt"), "x\n")
	writeFile(t, filepath.Join(dir, "sub", "outer.txt"), "x\n")
	nested, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "sub", "inner.txt"), "y\n")
	afterNested, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !afterNested.Equal(nested) {
		t.Fatal("editing an ignored file moved the identity")
	}
	writeFile(t, filepath.Join(dir, "sub", "outer.txt"), "y\n")
	afterOuter, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if afterOuter.Equal(afterNested) {
		t.Fatal("editing a non-ignored file did not move the identity")
	}
}

func TestContentIdentityExcludesGitDirAndStateDir(t *testing.T) {
	// S4: the state directory and .git never enter the digest.
	dir := contentRepo(t)
	base, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}

	// A .git directory, however empty or invalid, never enters the digest.
	if err := os.MkdirAll(filepath.Join(dir, ".git", "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, ".git", "objects", "junk"), "noise\n")
	withGit, err := ComputeIdentity(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if !withGit.Equal(base) {
		t.Fatal(".git entered the content identity")
	}

	// The state directory never enters the digest, wherever it lives.
	state := filepath.Join(dir, "faust-state")
	writeFile(t, filepath.Join(state, "baseline", "demo-abc.json"), `{"version":1}`)
	withState, err := ComputeIdentity(dir, "", state)
	if err != nil {
		t.Fatal(err)
	}
	if !withState.Equal(base) {
		t.Fatalf("the state directory entered the content identity: %s vs %s", base.TreeHash, withState.TreeHash)
	}
	writeFile(t, filepath.Join(state, "baseline", "demo-abc.json"), `{"version":2}`)
	withState2, err := ComputeIdentity(dir, "", state)
	if err != nil {
		t.Fatal(err)
	}
	if !withState2.Equal(withState) {
		t.Fatal("state-dir writes moved the content identity")
	}
}

func TestContentIdentityUnreadableFileIsIncomparable(t *testing.T) {
	// S5: incomparable remains reachable when the content identity itself
	// cannot be computed (unreadable file, walk error).
	if os.Geteuid() == 0 {
		t.Skip("root can read mode-000 files")
	}
	dir := contentRepo(t)
	secret := filepath.Join(dir, "secret.txt")
	writeFile(t, secret, "classified\n")
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatal(err)
	}
	_, err := ComputeIdentity(dir, "", "")
	if err == nil {
		t.Fatal("want an incomparable error for an unreadable file")
	}
	var inc *IncomparableError
	if !errors.As(err, &inc) {
		t.Fatalf("error = %T %v, want *IncomparableError", err, err)
	}
	if !strings.Contains(err.Error(), "incomparable") {
		t.Fatalf("error must say incomparable: %q", err.Error())
	}
}

func TestResolveBaseContentMode(t *testing.T) {
	// S6: delta attributes against the recorded content identity for the same
	// repo key: the most recent recorded content entry that covers the declared
	// set and is not the current identity — never a git-mode entry, never a
	// partial record. The first observation of the same content identity is
	// the base (the unstable case, exactly as in git mode).
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	content := func(tag string) Identity {
		return Identity{TreeHash: "sha256:" + strings.Repeat(tag, 32), Kind: ContentKind}
	}
	c1, c2 := content("a"), content("b")
	gitID := Identity{Sha: strings.Repeat("a", 40), TreeHash: strings.Repeat("b", 40)}
	declared := []Check{{Name: "a"}, {Name: "b"}}
	both := []CheckRecord{rec("a", "c", StatusPassed, "sha256:1", 0), rec("b", "c", StatusPassed, "sha256:1", 0)}

	// A git-mode entry is never the base of a content identity, and a partial
	// record never is either.
	if _, err := st.Put(entryOf(gitID, both...), declared); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Put(entryOf(c1, both[:1]...), declared); err != nil {
		t.Fatal(err)
	}
	if base := st.ResolveBase(c2, declared); base != nil {
		t.Fatalf("a partial record became a base: %+v", base)
	}
	if _, err := st.Put(entryOf(c1, both...), declared); err != nil {
		t.Fatal(err)
	}
	base := st.ResolveBase(c2, declared)
	if base == nil || !base.Identity.Equal(c1) {
		t.Fatalf("ResolveBase = %+v, want the recorded content identity %s", base, c1.TreeHash)
	}
	// The first observation of the current identity is its own base (the
	// unstable case), and a different content identity is never crossed into
	// the git entry.
	self := st.ResolveBase(c1, declared)
	if self == nil || !self.Identity.Equal(c1) {
		t.Fatalf("ResolveBase(current) = %+v, want the first observation of the current identity", self)
	}
}

// ── declared checks (S16) ─────────────────────────────────────────────────

const enumerateManifest = `version: 1
name: demo
short: demo
purpose: Attribution demonstration repository.
path: "."
commands:
  test: go test ./...
  build:
    cmd: go build ./...
    cwd: sub
    timeout_s: 7
    env:
      B_VAR: b
      A_VAR: a
verification:
  checks:
    - test -f marker
`

func TestEnumerateDeclaredChecks(t *testing.T) {
	repo := t.TempDir()
	m := parseManifest(t, enumerateManifest)
	checks := Enumerate(m, repo, nil)
	if len(checks) != 3 {
		t.Fatalf("enumerated %d checks, want 3: %+v", len(checks), checks)
	}

	first := checks[0]
	if first.Name != "verification.checks[0]" || first.Kind != "verification" || first.Cmd != "test -f marker" {
		t.Fatalf("verification check wrong: %+v", first)
	}
	if first.Cwd != repo {
		t.Fatalf("verification cwd = %q, want the repo root %q", first.Cwd, repo)
	}
	if first.TimeoutS != DefaultTimeoutS {
		t.Fatalf("verification timeout = %d, want the default %d", first.TimeoutS, DefaultTimeoutS)
	}

	// commands.* follow in sorted key order (the manifest model is a map).
	build := checks[1]
	if build.Name != "commands.build" || build.Cmd != "go build ./..." {
		t.Fatalf("commands.build wrong: %+v", build)
	}
	if build.Cwd != filepath.Join(repo, "sub") {
		t.Fatalf("commands.build cwd = %q, want %q", build.Cwd, filepath.Join(repo, "sub"))
	}
	if build.TimeoutS != 7 {
		t.Fatalf("commands.build timeout = %d, want 7", build.TimeoutS)
	}
	if strings.Join(build.EnvKeys, ",") != "A_VAR,B_VAR" {
		t.Fatalf("commands.build env keys = %v, want sorted [A_VAR B_VAR]", build.EnvKeys)
	}
	if build.Env["A_VAR"] != "a" {
		t.Fatalf("commands.build env value wrong: %v", build.Env)
	}

	// A shorthand command carries its string form (manifest.Command.Cmd is
	// empty for the shorthand; Enumerate resolves it like validate does).
	test := checks[2]
	if test.Name != "commands.test" || test.Cmd != "go test ./..." {
		t.Fatalf("commands.test wrong: %+v", test)
	}
	if test.TimeoutS != DefaultTimeoutS {
		t.Fatalf("commands.test timeout = %d, want the default", test.TimeoutS)
	}
}

func TestEnumerateNoChecks(t *testing.T) {
	m := parseManifest(t, "version: 1\nname: demo\nshort: demo\npurpose: No checks here.\npath: \".\"\n")
	if checks := Enumerate(m, t.TempDir(), nil); len(checks) != 0 {
		t.Fatalf("want no checks, got %+v", checks)
	}
}

func TestEnumerateCwdEscapingTheRepo(t *testing.T) {
	m := parseManifest(t, `version: 1
name: demo
short: demo
purpose: Escaping cwd repository.
path: "."
commands:
  build:
    cmd: echo hi
    cwd: ../outside
`)
	checks := Enumerate(m, t.TempDir(), nil)
	if len(checks) != 1 {
		t.Fatalf("want 1 check, got %+v", checks)
	}
	if checks[0].CwdError == "" {
		t.Fatalf("cwd escaping the repo must be flagged, got %+v", checks[0])
	}
	res := Run(checks[0])
	if res.Status != StatusNotMeasured {
		t.Fatalf("escaping cwd status = %q, want not_measured", res.Status)
	}
	if !strings.Contains(res.Detail, "escapes the repository root") {
		t.Fatalf("detail must name the cause: %q", res.Detail)
	}
}

func TestFilterBySubstring(t *testing.T) {
	m := parseManifest(t, enumerateManifest)
	checks := Enumerate(m, t.TempDir(), nil)

	if got := Filter(checks, ""); len(got) != 3 {
		t.Fatalf("empty --only filtered to %d checks, want 3", len(got))
	}
	if got := Filter(checks, "build"); len(got) != 1 || got[0].Name != "commands.build" {
		t.Fatalf("--only build = %+v", got)
	}
	if got := Filter(checks, "test -f"); len(got) != 1 || got[0].Name != "verification.checks[0]" {
		t.Fatalf("--only 'test -f' = %+v", got)
	}
	if got := Filter(checks, "nothing-matches-this"); len(got) != 0 {
		t.Fatalf("--only with no match = %+v", got)
	}
}

// ── execution (S22, requirement 9) ────────────────────────────────────────

func TestRunPassFailAndDigests(t *testing.T) {
	dir := t.TempDir()

	pass := Run(Check{Name: "p", Cmd: "echo hello", Cwd: dir, TimeoutS: 10})
	if pass.Status != StatusPassed || pass.ExitCode != 0 {
		t.Fatalf("passing check = %+v", pass)
	}
	if !strings.HasPrefix(pass.OutputDigest, "sha256:") {
		t.Fatalf("output digest = %q, want sha256:<hex>", pass.OutputDigest)
	}

	again := Run(Check{Name: "p", Cmd: "echo hello", Cwd: dir, TimeoutS: 10})
	if again.OutputDigest != pass.OutputDigest {
		t.Fatalf("digest is not stable: %q vs %q", again.OutputDigest, pass.OutputDigest)
	}

	other := Run(Check{Name: "p", Cmd: "echo goodbye", Cwd: dir, TimeoutS: 10})
	if other.OutputDigest == pass.OutputDigest {
		t.Fatal("different output produced the same digest")
	}

	fail := Run(Check{Name: "f", Cmd: "echo boom; exit 3", Cwd: dir, TimeoutS: 10})
	if fail.Status != StatusFailed || fail.ExitCode != 3 {
		t.Fatalf("failing check = %+v", fail)
	}
	if fail.OutputDigest == "" {
		t.Fatalf("failing check must carry its output digest: %+v", fail)
	}

	// stdout and stderr are digested separately: same bytes on another
	// stream is a different measurement, and interleaving cannot make the
	// digest of the same run flap between runs.
	outRun := Run(Check{Name: "s", Cmd: "echo same", Cwd: dir, TimeoutS: 10})
	errRun := Run(Check{Name: "s", Cmd: "echo same 1>&2", Cwd: dir, TimeoutS: 10})
	if outRun.OutputDigest == errRun.OutputDigest {
		t.Fatal("stdout and stderr must not collide in the digest")
	}
}

func TestRunTimeoutIsNotMeasured(t *testing.T) {
	start := time.Now()
	res := Run(Check{Name: "slow", Cmd: "sleep 5", Cwd: t.TempDir(), TimeoutS: 1})
	if res.Status != StatusNotMeasured {
		t.Fatalf("timeout status = %q, want not_measured (never a pass)", res.Status)
	}
	if !strings.Contains(res.Detail, "timeout") {
		t.Fatalf("timeout detail = %q", res.Detail)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("timeout did not stop the check: %s", elapsed)
	}
}

func TestRunSpawnErrorIsNotMeasured(t *testing.T) {
	dir := t.TempDir()
	res := Run(Check{Name: "bad", Cmd: "echo hi", Cwd: filepath.Join(dir, "missing"), TimeoutS: 5})
	if res.Status != StatusNotMeasured {
		t.Fatalf("spawn error status = %q, want not_measured", res.Status)
	}
	if res.Detail == "" {
		t.Fatal("spawn error must carry a detail")
	}
	if res.OutputDigest != "" {
		t.Fatalf("unmeasured check must not carry a digest: %q", res.OutputDigest)
	}
}

func TestMeasureKeepsDeclarationOrder(t *testing.T) {
	dir := t.TempDir()
	checks := []Check{
		{Name: "one", Cmd: "true", Cwd: dir, TimeoutS: 10},
		{Name: "two", Cmd: "exit 1", Cwd: dir, TimeoutS: 10},
		{Name: "three", Cmd: "true", Cwd: dir, TimeoutS: 10},
	}
	recs := Measure(checks)
	if len(recs) != 3 {
		t.Fatalf("measured %d, want 3", len(recs))
	}
	for i, want := range []string{"one", "two", "three"} {
		if recs[i].Name != want {
			t.Fatalf("record %d = %q, want %q (declaration order)", i, recs[i].Name, want)
		}
	}
	if recs[1].Status != StatusFailed {
		t.Fatalf("second record = %+v", recs[1])
	}
}

// ── classification vocabulary (S18) ───────────────────────────────────────

func entryOf(id Identity, recs ...CheckRecord) Entry {
	return Entry{Identity: id, RecordedAt: "2026-01-01T00:00:00Z", Checks: recs}
}

func TestClassifyVocabulary(t *testing.T) {
	baseID := Identity{Sha: strings.Repeat("a", 40), TreeHash: strings.Repeat("b", 40)}
	headID := Identity{Sha: baseID.Sha, TreeHash: baseID.TreeHash, DiffHash: "sha256:beef", Dirty: true}
	checks := []Check{
		{Name: "both-pass", Cmd: "c"},
		{Name: "newly-failing", Cmd: "c"},
		{Name: "same-output", Cmd: "c"},
		{Name: "changed-output", Cmd: "c"},
		{Name: "fixed", Cmd: "c"},
		{Name: "head-unmeasured", Cmd: "c"},
		{Name: "base-unmeasured", Cmd: "c"},
		{Name: "base-missing", Cmd: "c"},
		{Name: "cmd-changed", Cmd: "c"},
	}
	base := entryOf(baseID,
		rec("both-pass", "c", StatusPassed, "sha256:1", 0),
		rec("newly-failing", "c", StatusPassed, "sha256:2", 0),
		rec("same-output", "c", StatusFailed, "sha256:3", 1),
		rec("changed-output", "c", StatusFailed, "sha256:4", 1),
		rec("fixed", "c", StatusFailed, "sha256:5", 1),
		rec("head-unmeasured", "c", StatusPassed, "sha256:6", 0),
		rec("base-unmeasured", "c", StatusNotMeasured, "", -1),
		rec("cmd-changed", "old-cmd", StatusPassed, "sha256:7", 0),
	)
	head := entryOf(headID,
		rec("both-pass", "c", StatusPassed, "sha256:1", 0),
		rec("newly-failing", "c", StatusFailed, "sha256:9", 1),
		rec("same-output", "c", StatusFailed, "sha256:3", 1),
		rec("changed-output", "c", StatusFailed, "sha256:99", 1),
		rec("fixed", "c", StatusPassed, "sha256:100", 0),
		rec("head-unmeasured", "c", StatusNotMeasured, "", -1),
		rec("base-unmeasured", "c", StatusFailed, "sha256:8", 1),
		rec("cmd-changed", "c", StatusPassed, "sha256:7", 0),
	)

	byName := map[string]Verdict{}
	for _, v := range Classify(checks, base, head) {
		byName[v.Name] = v
	}

	want := map[string]string{
		"both-pass":       Passed,
		"newly-failing":   NewlyFailing,
		"same-output":     StillFailingSameOutput,
		"changed-output":  StillFailingChangedOutput,
		"fixed":           Fixed,
		"head-unmeasured": NotMeasured,
		"base-unmeasured": NotMeasured,
		"base-missing":    NotMeasured,
		"cmd-changed":     Incomparable,
	}
	for name, wantAttr := range want {
		v, ok := byName[name]
		if !ok {
			t.Fatalf("no verdict for %q", name)
		}
		if v.Attribution != wantAttr {
			t.Fatalf("%s attribution = %q, want %q (detail %q)", name, v.Attribution, wantAttr, v.Detail)
		}
		wantMeasured := wantAttr != NotMeasured && wantAttr != Incomparable
		if v.Measured != wantMeasured {
			t.Fatalf("%s measured = %v, want %v", name, v.Measured, wantMeasured)
		}
	}

	// Requirement 4: a check not measured in head is never newly_failing and
	// never green.
	if v := byName["head-unmeasured"]; v.Attribution == NewlyFailing || v.Attribution == Passed {
		t.Fatalf("unmeasured head run classified as %q", v.Attribution)
	}
	// S18: newly_failing is only emitted when the base run passed.
	for name, v := range byName {
		if v.Attribution == NewlyFailing && v.Base != nil && v.Base.Status != StatusPassed {
			t.Fatalf("%s is newly_failing but its base run was %q", name, v.Base.Status)
		}
	}
}

// ── store (S20) ───────────────────────────────────────────────────────────

func ident(i int) Identity {
	return Identity{
		Sha:      strings.Repeat("a", 40),
		TreeHash: strings.Repeat("b", 40),
		DiffHash: fmt.Sprintf("sha256:%02d", i),
		Dirty:    true,
	}
}

func TestStorePathAndRepoKey(t *testing.T) {
	state := t.TempDir()
	st, warns, err := Open(state, "/repo/root", "demo")
	if err != nil || len(warns) != 0 {
		t.Fatalf("Open: err=%v warns=%v", err, warns)
	}
	wantKey := RepoKey("/repo/root", "demo")
	want := filepath.Join(state, DirName, wantKey+FileExt)
	if st.Path() != want {
		t.Fatalf("store path = %q, want %q", st.Path(), want)
	}
	if !strings.HasPrefix(wantKey, "demo-") {
		t.Fatalf("repo key = %q, want the demo- prefix for readability", wantKey)
	}
	// The same repository resolves to the same key; a different one does not.
	if RepoKey("/repo/root", "demo") != wantKey {
		t.Fatal("repo key is not deterministic")
	}
	if RepoKey("/repo/other", "demo") == wantKey {
		t.Fatal("different repositories share a repo key")
	}
	// Nothing was written by opening a store.
	if _, err := os.Stat(want); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Open wrote %s: %v", want, err)
	}
}

func TestStoreRetentionKeepsEightMostRecent(t *testing.T) {
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		changed, perr := st.Put(entryOf(ident(i), rec("c", "cmd", StatusPassed, "sha256:1", 0)), nil)
		if perr != nil {
			t.Fatalf("Put %d: %v", i, perr)
		}
		if !changed {
			t.Fatalf("Put %d reported no change", i)
		}
	}

	reopened, warns, err := Open(state, "/repo/root", "demo")
	if err != nil || len(warns) != 0 {
		t.Fatalf("Open: err=%v warns=%v", err, warns)
	}
	entries := reopened.Entries()
	if len(entries) != MaxEntries {
		t.Fatalf("retained %d identities, want %d", len(entries), MaxEntries)
	}
	if !entries[len(entries)-1].Identity.Equal(ident(9)) {
		t.Fatalf("newest entry is not identity 9: %+v", entries[len(entries)-1].Identity)
	}
	if !entries[0].Identity.Equal(ident(2)) {
		t.Fatalf("oldest retained entry is not identity 2: %+v", entries[0].Identity)
	}
	for _, e := range entries {
		if e.Identity.Equal(ident(0)) || e.Identity.Equal(ident(1)) {
			t.Fatalf("evicted identity survived retention: %+v", e.Identity)
		}
	}

	// Atomic write leaves exactly one file: no temp or lock litter.
	names, derr := os.ReadDir(filepath.Join(state, DirName))
	if derr != nil {
		t.Fatal(derr)
	}
	if len(names) != 1 {
		var got []string
		for _, n := range names {
			got = append(got, n.Name())
		}
		t.Fatalf("baseline dir holds %v, want exactly the record file", got)
	}
}

func TestStoreSecondObservationKeptBesideTheFirst(t *testing.T) {
	// S28.2: an entry that can serve as a base is immutable. Observing the same
	// identity twice keeps both observations, because the first one is what a
	// comparison resolves to and a flake must not be able to delete it.
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	id := ident(1)
	if _, err := st.Put(entryOf(id, rec("c", "cmd", StatusPassed, "sha256:1", 0)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Put(entryOf(id, rec("c", "cmd", StatusFailed, "sha256:2", 1)), nil); err != nil {
		t.Fatal(err)
	}
	reopened, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	entries := reopened.Entries()
	if len(entries) != 2 {
		t.Fatalf("same identity recorded %d times, want 2 (kept beside each other)", len(entries))
	}
	if entries[0].Checks[0].Status != StatusPassed || entries[1].Checks[0].Status != StatusFailed {
		t.Fatalf("observations stored as %q then %q, want the pass first",
			entries[0].Checks[0].Status, entries[1].Checks[0].Status)
	}
	if found := reopened.Find(id); found == nil || found.Checks[0].Status != StatusPassed {
		t.Fatalf("Find returned %+v, want the first observation (the one a comparison resolves to)", found)
	}

	// Reading never writes: replay must not touch the file (S20).
	before, err := os.Stat(st.Path())
	if err != nil {
		t.Fatal(err)
	}
	if found := reopened.Find(id); found == nil {
		t.Fatal("Find did not return the recorded identity")
	}
	after, err := os.Stat(st.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatal("a replay read rewrote the state file")
	}
}

func TestStoreCorruptFileStartsFresh(t *testing.T) {
	state := t.TempDir()
	path := filepath.Join(state, DirName, RepoKey("/repo/root", "demo")+FileExt)
	writeFile(t, path, "{not json")

	st, warns, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatalf("a corrupt record must not be fatal (it is deletable state): %v", err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "starting a new record") {
		t.Fatalf("warnings = %v, want one warning naming the fresh start", warns)
	}
	if len(st.Entries()) != 0 {
		t.Fatalf("corrupt record yielded %d entries", len(st.Entries()))
	}
}

func TestStoreResolveBasePrefersTheCleanMeasurement(t *testing.T) {
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	clean := ident(0)
	clean.DiffHash = ""
	clean.Dirty = false
	dirtyA := ident(1)
	dirtyB := ident(2)
	for _, id := range []Identity{clean, dirtyA, dirtyB} {
		if _, err := st.Put(entryOf(id), nil); err != nil {
			t.Fatal(err)
		}
	}
	base := st.ResolveBase(dirtyB, nil)
	if base == nil || !base.Identity.Equal(clean) {
		t.Fatalf("ResolveBase = %+v, want the clean measurement of the same commit", base)
	}

	// Without a clean measurement, the most recent different measurement of
	// the same commit is the baseline: the first run often happens on an
	// already dirty tree (S17).
	onlyDirty, _, err := Open(t.TempDir(), "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := onlyDirty.Put(entryOf(dirtyA), nil); err != nil {
		t.Fatal(err)
	}
	base = onlyDirty.ResolveBase(dirtyB, nil)
	if base == nil || !base.Identity.Equal(dirtyA) {
		t.Fatalf("ResolveBase fallback = %+v, want the dirty measurement %+v", base, dirtyA)
	}
	// The current identity is never its own base through the fallback.
	if base := onlyDirty.ResolveBase(dirtyA, nil); base != nil && base.Identity.Equal(dirtyA) {
		t.Fatalf("ResolveBase returned the current identity as its own base: %+v", base)
	}
	// A different commit is never a base for attribution.
	other := Identity{Sha: strings.Repeat("c", 40), TreeHash: strings.Repeat("d", 40), DiffHash: "sha256:ff", Dirty: true}
	if base := onlyDirty.ResolveBase(other, nil); base != nil && !base.Identity.Equal(dirtyA) {
		t.Fatalf("ResolveBase crossed commits: %+v", base)
	}
}

// ── S25.5: only a record covering the declared set reproduces ────────────

func TestEntryCoversTheDeclaredSet(t *testing.T) {
	declared := []Check{{Name: "a"}, {Name: "b"}}
	partial := entryOf(ident(1), rec("a", "c", StatusPassed, "sha256:1", 0))
	if partial.Covers(declared) {
		t.Fatal("a record measuring 1 of 2 declared checks reported full coverage")
	}
	full := entryOf(ident(2),
		rec("a", "c", StatusPassed, "sha256:1", 0),
		rec("b", "c", StatusPassed, "sha256:1", 0))
	if !full.Covers(declared) {
		t.Fatal("a record measuring every declared check reported partial coverage")
	}
	if !entryOf(ident(3)).Covers(nil) {
		t.Fatal("a declared set of no checks must be covered vacuously")
	}
}

func TestResolveBaseNeverUsesAPartialEntry(t *testing.T) {
	state := t.TempDir()
	st, _, err := Open(state, "/repo/root", "demo")
	if err != nil {
		t.Fatal(err)
	}
	clean := ident(0)
	clean.DiffHash = ""
	clean.Dirty = false
	if _, err := st.Put(entryOf(clean, rec("a", "c", StatusPassed, "sha256:1", 0)), nil); err != nil {
		t.Fatal(err)
	}
	declared := []Check{{Name: "a"}, {Name: "b"}}
	if base := st.ResolveBase(ident(1), declared); base != nil {
		t.Fatalf("ResolveBase returned a partial record as a base: %+v", base)
	}
	full := entryOf(clean,
		rec("a", "c", StatusPassed, "sha256:1", 0),
		rec("b", "c", StatusPassed, "sha256:1", 0))
	if _, err := st.Put(full, nil); err != nil {
		t.Fatal(err)
	}
	base := st.ResolveBase(ident(1), declared)
	if base == nil || !base.Identity.Equal(clean) {
		t.Fatalf("ResolveBase = %+v, want the complete clean measurement", base)
	}
}

// ── S25.6: truncation is measured, reported and never "same output" ──────

func TestRunReportsTruncation(t *testing.T) {
	dir := t.TempDir()
	capped := Run(Check{Name: "chatty", Cmd: "printf 'xb%.0s' $(seq 1 2000)", Cwd: dir,
		TimeoutS: 10, MaxOutputBytes: 1024})
	if !capped.Truncated {
		t.Fatalf("a run over the cap did not report truncation: %+v", capped)
	}
	if capped.OutputDigest == "" {
		t.Fatal("a truncated run must keep the digest of what it captured")
	}
	small := Run(Check{Name: "quiet", Cmd: "echo hi", Cwd: dir, TimeoutS: 10, MaxOutputBytes: 1024})
	if small.Truncated {
		t.Fatalf("a run inside the cap reported truncation: %+v", small)
	}
}

func TestClassifyTruncatedOutputIsNeverSameOutput(t *testing.T) {
	id := Identity{Sha: strings.Repeat("a", 40), TreeHash: strings.Repeat("b", 40)}
	truncatedBase := rec("c", "cmd", StatusFailed, "sha256:same", 1)
	truncatedBase.Truncated = true
	truncatedHead := rec("c", "cmd", StatusFailed, "sha256:same", 1)
	truncatedHead.Truncated = true

	verdicts := Classify([]Check{{Name: "c", Cmd: "cmd"}},
		entryOf(id, truncatedBase), entryOf(id, truncatedHead))
	if len(verdicts) != 1 {
		t.Fatalf("verdicts = %+v", verdicts)
	}
	v := verdicts[0]
	if v.Attribution != StillFailingOutputTruncated {
		t.Fatalf("attribution = %q, want %q: equal digests over cut output prove nothing", v.Attribution, StillFailingOutputTruncated)
	}
	if v.Attribution == Passed || v.Attribution == StillFailingSameOutput {
		t.Fatalf("truncated output classified as %q", v.Attribution)
	}

	// Truncation on either side is enough.
	verdicts = Classify([]Check{{Name: "c", Cmd: "cmd"}},
		entryOf(id, rec("c", "cmd", StatusFailed, "sha256:same", 1)), entryOf(id, truncatedHead))
	if verdicts[0].Attribution != StillFailingOutputTruncated {
		t.Fatalf("head-only truncation = %q, want %q", verdicts[0].Attribution, StillFailingOutputTruncated)
	}

	// Without truncation the digest comparison keeps working.
	verdicts = Classify([]Check{{Name: "c", Cmd: "cmd"}},
		entryOf(id, rec("c", "cmd", StatusFailed, "sha256:same", 1)),
		entryOf(id, rec("c", "cmd", StatusFailed, "sha256:same", 1)))
	if verdicts[0].Attribution != StillFailingSameOutput {
		t.Fatalf("untruncated equal digests = %q, want %q", verdicts[0].Attribution, StillFailingSameOutput)
	}
}

// ── S25.1: only a head pass is clean enough for exit 0 ────────────────────

func TestCleanIsOnlyAHeadPass(t *testing.T) {
	for _, a := range []string{Passed, Fixed} {
		if !Clean(a) {
			t.Fatalf("%q must be clean: the head run passed", a)
		}
	}
	for _, a := range []string{NewlyFailing, StillFailingSameOutput, StillFailingChangedOutput,
		StillFailingOutputTruncated, NotMeasured, Incomparable} {
		if Clean(a) {
			t.Fatalf("%q must never be clean: delta may not exit 0 on it", a)
		}
	}
}
