package cli

// Corrective unknown-command message (SPEC §4.4, faust-agent-accessibility
// S3): when an unknown command name is a key the reachable manifest declares
// under `commands`, the usage error names the real surface — the declared key
// and the contract-expanding commands — instead of the bare unknown-command
// message. Every other case keeps the plain message byte-identical: an
// unrelated name, a missing manifest, an invalid manifest. The lookup is
// read-only (invariant 9: reads never execute); exit 1 and error.code
// `usage` are unchanged in every case, and in JSON mode the correction is
// additive text inside `error.message`.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const correctiveManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
stack:
  - go
commands:
  test: go test ./...
  build: go build ./...
`

// correctiveSuffix is the message body after the `unknown command "test": `
// prefix; text mode prepends `jai_faust: `, JSON mode carries it bare.
const correctiveSuffix = `jai_faust.yml declares commands.test; jai_faust expands contracts ` +
	`(jai_faust show, jai_faust plan, jai_faust check) rather than exposing manifest commands as subcommands`

// correctiveRepo chdirs into a temp dir holding the given manifest and
// restores the previous cwd on cleanup.
func correctiveRepo(t *testing.T, manifestYaml string) string {
	t.Helper()
	dir := t.TempDir()
	if manifestYaml != "" {
		if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return dir
}

// S3.1: the declared-key case carries the corrective message (text mode).
func TestUnknownCommandDeclaredKeyCorrective(t *testing.T) {
	correctiveRepo(t, correctiveManifest)
	var stdout, stderr strings.Builder
	code := Main([]string{"test"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", stdout.String())
	}
	want := "jai_faust: unknown command \"test\": " + correctiveSuffix + "\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

// S3.3: JSON mode keeps error.code `usage` and exit 1; the correction is
// additive text inside error.message.
func TestUnknownCommandDeclaredKeyCorrectiveJSON(t *testing.T) {
	correctiveRepo(t, correctiveManifest)
	var stdout, stderr strings.Builder
	code := Main([]string{"--json", "test"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if !json.Valid([]byte(stdout.String())) {
		t.Fatalf("stdout is not one JSON document: %q", stdout.String())
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout.String()), &env); err != nil {
		t.Fatal(err)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage envelope error wrong: %v", env["error"])
	}
	if errObj["message"] != "unknown command \"test\": "+correctiveSuffix {
		t.Fatalf("error.message = %v", errObj["message"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(1) {
		t.Fatalf("meta wrong: %v", meta)
	}
}

// S3.1 via --manifest: a manifest named with the flag is reachable too, and
// the message names that manifest path. The go.mod marker keeps the fixture
// a repo-root-like directory: the correction now requires the manifest to
// pass the full validation phase with zero violations (R3-003), and the
// manifest's path "." must resolve to a repository root.
func TestUnknownCommandDeclaredKeyViaManifestFlag(t *testing.T) {
	dir := correctiveRepo(t, "")
	if err := os.WriteFile(filepath.Join(dir, "other.yml"), []byte(correctiveManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr strings.Builder
	code := Main([]string{"--manifest", "other.yml", "test"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	want := "jai_faust: unknown command \"test\": other.yml declares commands.test; jai_faust expands " +
		"contracts (jai_faust show, jai_faust plan, jai_faust check) rather than exposing manifest commands as subcommands\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

// S3.2: an unrelated name keeps the plain message, even in a repo whose
// manifest declares commands.
func TestUnknownCommandUnrelatedNameUnchanged(t *testing.T) {
	correctiveRepo(t, correctiveManifest)
	var stdout, stderr strings.Builder
	code := Main([]string{"bogus-command"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", stdout.String())
	}
	want := "jai_faust: unknown command \"bogus-command\"\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

// S3.2: no manifest reachable (missing) — the declared-looking name keeps the
// plain message; no new failure mode, no new exit code.
func TestUnknownCommandMissingManifestUnchanged(t *testing.T) {
	correctiveRepo(t, "")
	var stdout, stderr strings.Builder
	code := Main([]string{"test"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", stdout.String())
	}
	want := "jai_faust: unknown command \"test\"\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

// S3.2: invalid manifest (strict decode rejects an unknown field) — the
// message stays the plain one even though the name would otherwise match.
func TestUnknownCommandInvalidManifestUnchanged(t *testing.T) {
	correctiveRepo(t, correctiveManifest+"\nbogus_section:\n  key: value\n")
	var stdout, stderr strings.Builder
	code := Main([]string{"test"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", stdout.String())
	}
	want := "jai_faust: unknown command \"test\"\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

// R3-003: a manifest that DECODES but fails the separate validation phase
// (here: an uppercase name violates invalid_name, which manifest.Parse never
// reports) keeps the plain unknown-command message: the correction requires
// the manifest to pass the full validation path, not only decode.
func TestUnknownCommandManifestFailsValidationUnchanged(t *testing.T) {
	manifest := `version: 1
name: Demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
stack:
  - go
commands:
  test: go test ./...
`
	correctiveRepo(t, manifest)
	var stdout, stderr strings.Builder
	code := Main([]string{"test"}, "jai_faust", &stdout, &stderr, "test")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	if stdout.String() != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", stdout.String())
	}
	want := "jai_faust: unknown command \"test\"\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want the plain message, got %q (the corrective branch must not fire for a manifest that fails validation)", stderr.String(), want)
	}
}
