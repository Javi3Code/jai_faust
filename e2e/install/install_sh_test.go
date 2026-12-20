package install

// Offline contract tests for the root install.sh (S7 + round-2 reviewer
// findings): they exercise the script through its public interface — run it
// with `sh`, observe exit code, stdout/stderr, and the files it leaves — and
// never touch the network. Every download goes through a PATH-stubbed curl
// (or wget) that serves fixture files from a temp dir, so a missing asset,
// a checksum mismatch or a missing SHA256SUMS entry is reproducible offline.
//
// Covered contract:
//   - detect_platform mapping (Darwin/Linux × amd64/arm64) and loud failure
//     on an unsupported OS/arch (via the JAI_FAUST_LIB_ONLY=1 source seam
//     and full runs);
//   - tag normalization ("1.2.3" and "v1.2.3" both resolve to v1.2.3) and
//     rejection of an invalid tag, installing nothing;
//   - checksum match / mismatch / missing entry: on any failure nothing is
//     installed and a pre-existing install is left intact;
//   - bounded retry with backoff on transient fetch failures (up to 3
//     attempts, stubbed sleep keeps it instant) and loud final failure;
//   - successful install writes exactly one 0755 file, prints its path, and
//     overwrites a previous install (intended upgrade path).

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ---- repo root and sandbox -------------------------------------------------

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "install.sh")); err != nil {
		t.Fatalf("install.sh not found at repo root: %v", err)
	}
	return root
}

const (
	curlStubScript = `#!/bin/sh
# Offline curl stub: serves fixture files from $STUB_FIXTURE_DIR by URL
# basename and logs every invocation to $STUB_CALLS. Modes via
# $STUB_CURL_MODE: serve (default), fail (every attempt fails),
# fail-once (only the first attempt fails).
printf '%s\n' "$*" >> "$STUB_CALLS"
dest=""
url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) dest="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
[ -n "$dest" ] && [ -n "$url" ] || exit 2
case "${STUB_CURL_MODE:-serve}" in
  fail) exit 22 ;;
  fail-once)
    cnt="${STUB_FIXTURE_DIR}/.curl-attempts"
    n=0
    [ -f "$cnt" ] && n=$(cat "$cnt")
    n=$((n + 1))
    printf '%s\n' "$n" > "$cnt"
    [ "$n" -le 1 ] && exit 22
    ;;
esac
src="${STUB_FIXTURE_DIR}/${url##*/}"
[ -f "$src" ] || exit 22
cat "$src" > "$dest"
`
	wgetStubScript = `#!/bin/sh
# Offline wget stub: same fixture/mode contract as the curl stub.
printf 'wget %s\n' "$*" >> "$STUB_CALLS"
dest=""
url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -O) dest="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
[ -n "$dest" ] && [ -n "$url" ] || exit 2
case "${STUB_CURL_MODE:-serve}" in
  fail) exit 1 ;;
  fail-once)
    cnt="${STUB_FIXTURE_DIR}/.curl-attempts"
    n=0
    [ -f "$cnt" ] && n=$(cat "$cnt")
    n=$((n + 1))
    printf '%s\n' "$n" > "$cnt"
    [ "$n" -le 1 ] && exit 1
    ;;
esac
src="${STUB_FIXTURE_DIR}/${url##*/}"
[ -f "$src" ] || exit 22
cat "$src" > "$dest"
`
	unameStubScript = `#!/bin/sh
# Stubbed uname: the platform under test comes from the environment.
case "$1" in
  -s) printf '%s\n' "${STUB_UNAME_S:-Darwin}" ;;
  -m) printf '%s\n' "${STUB_UNAME_M:-arm64}" ;;
  *) exit 1 ;;
esac
`
	sleepStubScript = `#!/bin/sh
# No-op sleep: the retry backoff stays instant in tests.
exit 0
`
)

type sandbox struct {
	dir       string // sandbox root (temp)
	stubs     string // PATH stub dir
	fixtures  string // files served by the curl/wget stubs
	calls     string // stub call log
	install   string // JAI_FAUST_INSTALL_DIR under test
	home      string // hermetic HOME
}

func newSandbox(t *testing.T) *sandbox {
	t.Helper()
	dir := t.TempDir()
	s := &sandbox{
		dir:      dir,
		stubs:    filepath.Join(dir, "stub-bin"),
		fixtures: filepath.Join(dir, "fixtures"),
		calls:    filepath.Join(dir, "stub-calls.log"),
		install:  filepath.Join(dir, "install-dir"),
		home:     filepath.Join(dir, "home"),
	}
	for _, d := range []string{s.stubs, s.fixtures, s.install, s.home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeStub(t, filepath.Join(s.stubs, "curl"), curlStubScript)
	writeStub(t, filepath.Join(s.stubs, "wget"), wgetStubScript)
	writeStub(t, filepath.Join(s.stubs, "uname"), unameStubScript)
	writeStub(t, filepath.Join(s.stubs, "sleep"), sleepStubScript)
	return s
}

func writeStub(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

// removeStub deletes one stub from the sandbox PATH dir.
func (s *sandbox) removeStub(t *testing.T, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(s.stubs, name)); err != nil {
		t.Fatal(err)
	}
}

// serve places a fixture file the stubbed fetchers can serve by URL basename.
func (s *sandbox) serve(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.fixtures, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// serveAsset places a release asset fixture and returns its sha256 hex.
func (s *sandbox) serveAsset(t *testing.T, name, content string) string {
	t.Helper()
	s.serve(t, name, content)
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("%x", sum)
}

// serveSums writes a SHA256SUMS fixture from "sha  name" lines.
func (s *sandbox) serveSums(t *testing.T, lines ...string) {
	t.Helper()
	s.serve(t, "SHA256SUMS", strings.Join(lines, "\n")+"\n")
}

type runResult struct {
	exit   int
	stdout string
	stderr string
}

// run invokes install.sh through `sh` with the hermetic env: stubbed PATH
// first, stub fixtures, deterministic uname (Darwin/x86_64 → darwin/amd64),
// and a temp HOME. JAI_FAUST_* and STUB_* from the real environment are
// stripped so callers opt back in explicitly. path, when non-empty, replaces
// the stub-dir+system PATH (see restrictedPath).
func (s *sandbox) run(t *testing.T, path string, extraEnv map[string]string) runResult {
	t.Helper()
	cmd := exec.Command("sh", filepath.Join(repoRoot(t), "install.sh"))
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "JAI_FAUST_") || strings.HasPrefix(e, "STUB_") {
			continue
		}
		env = append(env, e)
	}
	if path == "" {
		path = s.stubs + string(os.PathListSeparator) + os.Getenv("PATH")
	}
	env = append(env,
		"PATH="+path,
		"HOME="+s.home,
		"STUB_FIXTURE_DIR="+s.fixtures,
		"STUB_CALLS="+s.calls,
		"STUB_UNAME_S=Darwin",
		"STUB_UNAME_M=x86_64",
		"JAI_FAUST_INSTALL_DIR="+s.install,
	)
	for k, v := range extraEnv {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run install.sh: %v", err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// sourceRun runs a POSIX-sh snippet that sources install.sh with
// JAI_FAUST_LIB_ONLY=1 and executes the given function body, so the test
// exercises the script's functions through the documented source seam.
func (s *sandbox) sourceRun(t *testing.T, body string) runResult {
	t.Helper()
	script := `. "$1"
` + body
	cmd := exec.Command("sh", "-c", script, "install-sh", filepath.Join(repoRoot(t), "install.sh"))
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "JAI_FAUST_") || strings.HasPrefix(e, "STUB_") {
			continue
		}
		env = append(env, e)
	}
	env = append(env,
		"PATH="+s.stubs+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HOME="+s.home,
		"STUB_FIXTURE_DIR="+s.fixtures,
		"STUB_CALLS="+s.calls,
		"STUB_UNAME_S=Darwin",
		"STUB_UNAME_M=x86_64",
		"JAI_FAUST_LIB_ONLY=1",
	)
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("source install.sh: %v", err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// restrictedPath builds a PATH of only the sandbox stubs plus symlinks to the
// core utilities install.sh and its stubs need, so tools like curl that the
// test deliberately hides are unreachable.
func (s *sandbox) restrictedPath(t *testing.T) string {
	t.Helper()
	core := filepath.Join(s.dir, "core-bin")
	if err := os.MkdirAll(core, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"mktemp", "awk", "sed", "head", "cp", "chmod", "mv", "mkdir", "rm", "cat", "shasum"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s not available on host", name)
		}
		if err := os.Symlink(p, filepath.Join(core, name)); err != nil {
			t.Fatal(err)
		}
	}
	return s.stubs + string(os.PathListSeparator) + core
}

// attempts counts stub fetcher calls whose logged line mentions substr.
func (s *sandbox) attempts(t *testing.T, substr string) int {
	t.Helper()
	data, err := os.ReadFile(s.calls)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, substr) {
			n++
		}
	}
	return n
}

// ---- detect_platform mapping (source seam) ---------------------------------

func TestDetectPlatformMapping(t *testing.T) {
	cases := []struct{ os, arch, wantOS, wantArch string }{
		{"Darwin", "x86_64", "darwin", "amd64"},
		{"Darwin", "amd64", "darwin", "amd64"},
		{"Darwin", "arm64", "darwin", "arm64"},
		{"Darwin", "aarch64", "darwin", "arm64"},
		{"Linux", "x86_64", "linux", "amd64"},
		{"Linux", "amd64", "linux", "amd64"},
		{"Linux", "arm64", "linux", "arm64"},
		{"Linux", "aarch64", "linux", "arm64"},
	}
	for _, c := range cases {
		s := newSandbox(t)
		// The uname stub reads STUB_UNAME_S/M from its environment; the
		// prefix assignment feeds them to detect_platform's uname calls.
		r := s.sourceRun(t, fmt.Sprintf(
			"STUB_UNAME_S=%s STUB_UNAME_M=%s detect_platform && printf '%%s/%%s' \"$OS\" \"$ARCH\"",
			c.os, c.arch))
		if r.exit != 0 || r.stdout != c.wantOS+"/"+c.wantArch {
			t.Fatalf("uname %s/%s: exit=%d stdout=%q stderr=%q, want %s/%s",
				c.os, c.arch, r.exit, r.stdout, r.stderr, c.wantOS, c.wantArch)
		}
	}
}

func TestUnsupportedPlatformFailsLoudly(t *testing.T) {
	// Unsupported OS.
	s := newSandbox(t)
	r := s.run(t, "", map[string]string{"STUB_UNAME_S": "Plan9", "JAI_FAUST_VERSION": "v1.0.0"})
	if r.exit == 0 {
		t.Fatalf("unsupported OS must fail loudly, got exit 0 (stdout: %q)", r.stdout)
	}
	if !strings.Contains(r.stderr, "unsupported OS") {
		t.Fatalf("unsupported OS failure must say so, got stderr %q", r.stderr)
	}
	assertNothingInstalled(t, s.install)

	// Unsupported architecture.
	s2 := newSandbox(t)
	r2 := s2.run(t, "", map[string]string{"STUB_UNAME_M": "riscv64", "JAI_FAUST_VERSION": "v1.0.0"})
	if r2.exit == 0 || !strings.Contains(r2.stderr, "unsupported architecture") {
		t.Fatalf("unsupported arch must fail loudly, got exit=%d stderr=%q", r2.exit, r2.stderr)
	}
	assertNothingInstalled(t, s2.install)
}

// ---- tag normalization and rejection ---------------------------------------

func TestTagNormalization(t *testing.T) {
	for _, version := range []string{"v1.0.0", "1.0.0"} {
		s := newSandbox(t)
		sha := s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes-"+version)
		s.serveSums(t, sha+"  jai_faust_v1.0.0_darwin_amd64")
		r := s.run(t, "", map[string]string{"JAI_FAUST_VERSION": version})
		if r.exit != 0 {
			t.Fatalf("JAI_FAUST_VERSION=%s: exit=%d stderr=%q", version, r.exit, r.stderr)
		}
		// Both forms resolve to the same v-prefixed tag in the asset name.
		if n := s.attempts(t, "jai_faust_v1.0.0_darwin_amd64"); n != 1 {
			t.Fatalf("JAI_FAUST_VERSION=%s: asset fetches = %d, want 1", version, n)
		}
	}
}

func TestInvalidTagRejected(t *testing.T) {
	for _, bad := range []string{"v1.0.0/../etc/passwd", "v1.0.0;rm -rf /", "v 1.0.0"} {
		s := newSandbox(t)
		sha := s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes")
		s.serveSums(t, sha+"  jai_faust_v1.0.0_darwin_amd64")
		r := s.run(t, "", map[string]string{"JAI_FAUST_VERSION": bad})
		if r.exit == 0 {
			t.Fatalf("invalid version %q must be rejected, got exit 0", bad)
		}
		if !strings.Contains(r.stderr, "invalid version") {
			t.Fatalf("invalid version %q must say so, got stderr %q", bad, r.stderr)
		}
		assertNothingInstalled(t, s.install)
	}
}

// ---- checksum contract ------------------------------------------------------

func TestInstallSuccessWritesOneExecutable(t *testing.T) {
	s := newSandbox(t)
	sha := s.serveAsset(t, "jai_faust_v1.2.3_darwin_amd64", "the-real-binary")
	s.serveSums(t, sha+"  jai_faust_v1.2.3_darwin_amd64")
	r := s.run(t, "", map[string]string{"JAI_FAUST_VERSION": "v1.2.3"})
	if r.exit != 0 {
		t.Fatalf("exit=%d stderr=%q", r.exit, r.stderr)
	}
	dest := filepath.Join(s.install, "jai_faust")
	wantLine := fmt.Sprintf("installed %s (v1.2.3)", dest)
	if !strings.Contains(r.stdout, wantLine) {
		t.Fatalf("stdout must print the installed path, want %q in %q", wantLine, r.stdout)
	}
	entries, err := os.ReadDir(s.install)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "jai_faust" {
		t.Fatalf("install dir must hold exactly one file jai_faust, got %v", entries)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("installed file mode = %v, want 0755", info.Mode().Perm())
	}
	content, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "the-real-binary" {
		t.Fatalf("installed content = %q, want %q", content, "the-real-binary")
	}
}

func TestChecksumMismatchInstallsNothing(t *testing.T) {
	s := newSandbox(t)
	s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes")
	s.serveSums(t, strings.Repeat("0", 64)+"  jai_faust_v1.0.0_darwin_amd64")
	r := s.run(t, "", map[string]string{"JAI_FAUST_VERSION": "v1.0.0"})
	if r.exit == 0 {
		t.Fatal("checksum mismatch must fail, got exit 0")
	}
	if !strings.Contains(r.stderr, "checksum mismatch") {
		t.Fatalf("stderr must name the mismatch, got %q", r.stderr)
	}
	assertNothingInstalled(t, s.install)
}

func TestMissingChecksumEntryInstallsNothing(t *testing.T) {
	s := newSandbox(t)
	s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes")
	// SHA256SUMS lists a different asset only.
	s.serveSums(t, strings.Repeat("a", 64)+"  jai_faust_v1.0.0_linux_amd64")
	r := s.run(t, "", map[string]string{"JAI_FAUST_VERSION": "v1.0.0"})
	if r.exit == 0 {
		t.Fatal("missing checksum entry must fail, got exit 0")
	}
	if !strings.Contains(r.stderr, "no checksum entry") {
		t.Fatalf("stderr must name the missing entry, got %q", r.stderr)
	}
	assertNothingInstalled(t, s.install)
}

// ---- bounded retry on transient fetch failures ------------------------------

func TestFetchRetriesBoundedThenFailsLoudly(t *testing.T) {
	s := newSandbox(t)
	s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes")
	s.serveSums(t, strings.Repeat("0", 64)+"  jai_faust_v1.0.0_darwin_amd64")
	r := s.run(t, "", map[string]string{
		"JAI_FAUST_VERSION": "v1.0.0",
		"STUB_CURL_MODE":    "fail",
	})
	if r.exit == 0 {
		t.Fatal("permanent fetch failure must fail, got exit 0")
	}
	if !strings.Contains(r.stderr, "download failed after 3 attempts") {
		t.Fatalf("final failure must be loud and name the bound, got stderr %q", r.stderr)
	}
	if n := s.attempts(t, "jai_faust_v1.0.0_darwin_amd64"); n != 3 {
		t.Fatalf("asset fetch attempts = %d, want exactly 3 (bounded retry)", n)
	}
	assertNothingInstalled(t, s.install)
}

func TestFetchRecoversAfterTransientFailure(t *testing.T) {
	s := newSandbox(t)
	sha := s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes")
	s.serveSums(t, sha+"  jai_faust_v1.0.0_darwin_amd64")
	r := s.run(t, "", map[string]string{
		"JAI_FAUST_VERSION": "v1.0.0",
		"STUB_CURL_MODE":    "fail-once",
	})
	if r.exit != 0 {
		t.Fatalf("a transient failure must be retried and recovered, exit=%d stderr=%q", r.exit, r.stderr)
	}
	if n := s.attempts(t, "jai_faust_v1.0.0_darwin_amd64"); n != 2 {
		t.Fatalf("asset fetch attempts = %d, want 2 (one failure + one success)", n)
	}
	if _, err := os.Stat(filepath.Join(s.install, "jai_faust")); err != nil {
		t.Fatalf("recovered install must be present: %v", err)
	}
}

func TestWgetFallbackWorks(t *testing.T) {
	s := newSandbox(t)
	s.removeStub(t, "curl") // force the wget branch
	sha := s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "binary-bytes")
	s.serveSums(t, sha+"  jai_faust_v1.0.0_darwin_amd64")
	// Restricted PATH: stubs + a fixed set of real core utilities, with NO
	// curl reachable, so `command -v curl` fails and the wget branch is the
	// one exercised — the real curl can never be hit (and no network).
	r := s.run(t, s.restrictedPath(t), map[string]string{"JAI_FAUST_VERSION": "v1.0.0"})
	if r.exit != 0 {
		t.Fatalf("wget fallback exit=%d stderr=%q", r.exit, r.stderr)
	}
	if n := s.attempts(t, "wget"); n != 2 {
		t.Fatalf("wget attempts = %d, want 2 (asset + SHA256SUMS)", n)
	}
}

// ---- overwrite is intended; a failed install leaves a working one ----------

func TestOverwriteIntendedAndFailureKeepsOldInstall(t *testing.T) {
	dest := func(s *sandbox) string { return filepath.Join(s.install, "jai_faust") }

	// A failed install (checksum mismatch) leaves the pre-existing binary
	// untouched: no truncated or destroyed install.
	s := newSandbox(t)
	if err := os.WriteFile(dest(s), []byte("working-old-install"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "new-binary")
	s.serveSums(t, strings.Repeat("0", 64)+"  jai_faust_v1.0.0_darwin_amd64")
	r := s.run(t, "", map[string]string{"JAI_FAUST_VERSION": "v1.0.0"})
	if r.exit == 0 {
		t.Fatal("checksum mismatch must fail, got exit 0")
	}
	content, err := os.ReadFile(dest(s))
	if err != nil {
		t.Fatalf("pre-existing install must survive a failed install: %v", err)
	}
	if string(content) != "working-old-install" {
		t.Fatalf("pre-existing install was altered: %q", content)
	}

	// A successful install overwrites it (the intended upgrade path).
	s2 := newSandbox(t)
	if err := os.WriteFile(dest(s2), []byte("working-old-install"), 0o755); err != nil {
		t.Fatal(err)
	}
	sha := s2.serveAsset(t, "jai_faust_v1.0.0_darwin_amd64", "new-binary")
	s2.serveSums(t, sha+"  jai_faust_v1.0.0_darwin_amd64")
	r2 := s2.run(t, "", map[string]string{"JAI_FAUST_VERSION": "v1.0.0"})
	if r2.exit != 0 {
		t.Fatalf("upgrade exit=%d stderr=%q", r2.exit, r2.stderr)
	}
	content2, err := os.ReadFile(dest(s2))
	if err != nil {
		t.Fatal(err)
	}
	if string(content2) != "new-binary" {
		t.Fatalf("successful install must overwrite (intended), got %q", content2)
	}
	info, err := os.Stat(dest(s2))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("overwritten file mode = %v, want 0755", info.Mode().Perm())
	}
}

// ---- helpers ----------------------------------------------------------------

// assertNothingInstalled: the install dir holds no file at all (install.sh
// creates it only after the checksum gate passes).
func assertNothingInstalled(t *testing.T, installDir string) {
	t.Helper()
	entries, err := os.ReadDir(installDir)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a failed install must leave nothing behind, got %v", entries)
	}
}
