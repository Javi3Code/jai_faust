package cli

// Golden tests for SPEC §5.1's grants-file mode rule: a grants file whose
// mode is not 0600 is a hard error at load on every reader — exit 2,
// error.code config_invalid, error.hint naming the exact `chmod 0600 <path>`,
// and exactly one `next` entry with by: "user", that same command, and a
// description naming the path. The same refusal is byte-identical on rerun,
// reads nothing before refusing, executes or spawns nothing, and leaves the
// grants file byte-identical. A parse error keeps its previous envelope.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// grantsModeManifest exercises both gated execution paths: a service `up`
// would spawn and a declared command `check` would run. Neither may happen
// when the grants file mode refuses the read.
func grantsModeManifest(sentinel string) string {
	return `version: 1
name: gated
short: gated
purpose: A demo repository for grants mode refusals.
path: "."
services:
  - name: api
    cmd: "touch ` + sentinel + `"
    readiness:
      log:
        pattern: READY
commands:
  test: "touch ` + sentinel + `"
`
}

// gitCommitFixture initializes a git repository in dir and commits its
// contents so baseline.ComputeIdentity can resolve HEAD.
func gitCommitFixture(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("add", "jai_faust.yml")
	run("-c", "user.name=faust-test", "-c", "user.email=faust-test@example.com", "commit", "-q", "-m", "fixture")
}

// grantsModeWant is the exact compliant JSON envelope of a mode refusal.
func grantsModeWant(cmd, grantsPath string) string {
	chmod := "chmod 0600 " + grantsPath
	return fmt.Sprintf(`{"schema":"faust/v1","command":%q,"ok":false,"data":null,"warnings":[],`+
		`"error":{"code":"config_invalid","message":"grants file %s has mode 0644, must be 0600; grants file mode must be 0600","hint":%q,"retryable":false},`+
		`"meta":{"exit_code":2},"next":[{"by":"user","command":%q,"description":"fix grants file permissions: %s"}]}`+"\n",
		cmd, grantsPath, chmod, chmod, chmod)
}

// TestGrantsModeRefusalGolden pins the exact envelope, exit code, empty
// stderr, idempotent rerun, byte-identical grants file and no execution for
// every reader that gates on grants: grant --list, up and check.
func TestGrantsModeRefusalGolden(t *testing.T) {
	cases := []struct {
		name     string
		cmd      string
		args     func(repo string) []string
		needsGit bool
	}{
		{"grant --list", "grant --list", func(string) []string {
			return []string{"grant", "--list", "--json"}
		}, false},
		{"up", "up", func(repo string) []string {
			return []string{"up", "--json", "--manifest", filepath.Join(repo, "jai_faust.yml")}
		}, false},
		{"check", "check", func(repo string) []string {
			return []string{"check", "--json", "--manifest", filepath.Join(repo, "jai_faust.yml")}
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			grantsPath := hermeticCLI(t)
			stateDir := filepath.Join(t.TempDir(), "state")
			t.Setenv("FAUST_STATE_DIR", stateDir)
			sentinel := filepath.Join(t.TempDir(), "sentinel")
			repo := envelopeFixtureRepo(t, grantsModeManifest(sentinel))
			if tc.needsGit {
				gitCommitFixture(t, repo)
			}
			seedGrantsFile(t, grantsPath, "version: 1\ngrants: {}\n", 0o644)
			before, err := os.ReadFile(grantsPath)
			if err != nil {
				t.Fatal(err)
			}

			want := grantsModeWant(tc.cmd, grantsPath)
			for run := 1; run <= 2; run++ {
				code, stdout, stderr := runCLIWithStderr(t, tc.args(repo)...)
				if code != 2 {
					t.Fatalf("run %d: exit code = %d, want 2\nstdout:\n%s", run, code, stdout)
				}
				if stdout != want {
					t.Fatalf("run %d: stdout:\n%s\nwant:\n%s", run, stdout, want)
				}
				if stderr != "" {
					t.Fatalf("run %d: stderr = %q, want empty", run, stderr)
				}
			}

			after, err := os.ReadFile(grantsPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatalf("the refusal rewrote the grants file:\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
				t.Fatalf("the refusal executed a command: sentinel %s exists (err=%v)", sentinel, err)
			}
			if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
				t.Fatalf("the refusal wrote state under %s (err=%v)", stateDir, err)
			}
		})
	}
}

// TestGrantsModeParseErrorShapePreserved pins that a parse-error refusal
// keeps its previous shape: generic message, no hint and an empty next array.
func TestGrantsModeParseErrorShapePreserved(t *testing.T) {
	grantsPath := hermeticCLI(t)
	seedGrantsFile(t, grantsPath, "version: 2\ngrants: {}\n", 0o600)
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLIWithStderr(t, "grant", "--list", "--json")
	if code != 2 || stderr != "" {
		t.Fatalf("exit=%d stderr=%q\nstdout:\n%s", code, stderr, stdout)
	}
	want := `{"schema":"faust/v1","command":"grant --list","ok":false,"data":null,"warnings":[],` +
		`"error":{"code":"config_invalid","message":"cannot load grants: cannot parse grants file ` + grantsPath +
		`: unsupported grants version 2 (want 1)","retryable":false},` +
		`"meta":{"exit_code":2},"next":[]}` + "\n"
	if stdout != want {
		t.Fatalf("stdout:\n%s\nwant:\n%s", stdout, want)
	}
	if strings.Contains(stdout, `"hint"`) {
		t.Fatalf("parse error must not carry a hint: %s", stdout)
	}
	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("the refusal rewrote the grants file")
	}
}
