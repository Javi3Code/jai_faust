package cli

// Envelope conformance tests (jai_faust master skill, invariant 1): with --json,
// stdout is exactly one faust/v1 JSON document and the envelope shape never
// varies — `warnings` is always a JSON array, never null and never absent, on
// every command family and on both success and failure paths. The guard
// command already pins this (guard.go); these tests pin it for the rest.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const envelopeTestManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// hermeticCLI isolates the test from the real machine: home, machine config
// dir and the grants file all live under the temp dir. It returns the grants
// path (the FAUST_GRANTS target) so each case can seed it.
func hermeticCLI(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_CONFIG_DIR", cfg)
	grantsPath := filepath.Join(home, "grants.yml")
	t.Setenv("FAUST_GRANTS", grantsPath)
	return grantsPath
}

// envelopeFixtureRepo writes a hermetic repo (with .git so path checks pass)
// carrying the given jai_faust.yml and returns the repo directory.
func envelopeFixtureRepo(t *testing.T, manifestYAML string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// runCLI runs Main and returns the exit code and stdout.
func runCLI(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr strings.Builder
	code := Main(args, "jai_faust", &stdout, &stderr, "test")
	return code, stdout.String()
}

// assertEnvelopeWarnings parses stdout as exactly one JSON document and
// asserts the faust/v1 envelope carries a non-null `warnings` array.
func assertEnvelopeWarnings(t *testing.T, label, stdout string) {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("%s: stdout is not exactly one JSON document: %v\n%s", label, err, stdout)
	}
	if doc["schema"] != "faust/v1" {
		t.Fatalf("%s: schema = %v, want faust/v1", label, doc["schema"])
	}
	w, ok := doc["warnings"]
	if !ok {
		t.Fatalf("%s: envelope has no \"warnings\" member; the envelope shape must never vary (invariant 1):\n%s", label, stdout)
	}
	if w == nil {
		t.Fatalf("%s: \"warnings\" is null; the envelope shape must never vary (invariant 1):\n%s", label, stdout)
	}
	if _, isArr := w.([]any); !isArr {
		t.Fatalf("%s: \"warnings\" is %T, want a JSON array:\n%s", label, w, stdout)
	}
}

// seedGrantsFile writes a grants file with the given content and mode and
// returns its path (already the FAUST_GRANTS target from hermeticCLI).
func seedGrantsFile(t *testing.T, grantsPath, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(grantsPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(grantsPath, mode); err != nil {
		t.Fatal(err)
	}
}

// TestEnvelopeWarningsReadCommands pins the invariant through the public
// interface for every read command family, success and cheap failure paths:
// the parsed JSON document always contains a non-null `warnings` array.
func TestEnvelopeWarningsReadCommands(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)
	invalidRepo := envelopeFixtureRepo(t, "version: 1\nname: demo\nshort: demo\npath: \".\"\n")
	indexPath := filepath.Join(t.TempDir(), "index.json")
	missingRoot := filepath.Join(t.TempDir(), "no-such-root")

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"validate ok", []string{"validate", "--json", repo}, 0},
		{"validate invalid config", []string{"validate", "--json", invalidRepo}, 2},
		{"ls ok", []string{"ls", "--json", "--manifest", filepath.Join(repo, "jai_faust.yml")}, 0},
		{"show ok", []string{"show", "--json", repo}, 0},
		{"schema", []string{"schema", "--json"}, 0},
		{"scan ok", []string{"scan", "--json", "--root", repo, "--index", indexPath}, 0},
		{"scan root not found", []string{"scan", "--json", "--root", missingRoot, "--index", indexPath}, 3},
		{"suite plan", []string{"suite", "plan", "--json", "--manifest", filepath.Join(repo, "jai_faust.yml")}, 0},
		{"mcp --list", []string{"mcp", "--list", "--json", repo}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout := runCLI(t, tc.args...)
			if code != tc.want {
				t.Fatalf("exit code = %d, want %d\nstdout:\n%s", code, tc.want, stdout)
			}
			assertEnvelopeWarnings(t, tc.name, stdout)
		})
	}
}

// TestEnvelopeWarningsFailurePaths pins the invariant on the failure paths
// that build an envelope outside the success renderers. The first three run
// through Main; the last three exercise helpers whose JSON branch the
// dispatcher cannot reach today (--serve and --json are mutually exclusive,
// and a grants write failure is not cheaply injectable), so they are called
// directly with the JSON flag set.

func TestEnvelopeWarningsSuiteCheckGrantsModeFailure(t *testing.T) {
	grantsPath := hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)
	seedGrantsFile(t, grantsPath, "version: 1\ngrants: {}\n", 0o644) // wrong mode

	code, stdout := runCLI(t, "suite", "check", "--json", "--require-grants",
		"--manifest", filepath.Join(repo, "jai_faust.yml"))
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (SPEC §5.1: wrong mode is config_invalid)\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "suite check --require-grants (grants mode)", stdout)
	var doc struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
			Hint string `json:"hint"`
		} `json:"error"`
		Meta struct {
			ExitCode int `json:"exit_code"`
		} `json:"meta"`
		Next []struct {
			By      string  `json:"by"`
			Command *string `json:"command"`
		} `json:"next"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK || doc.Error.Code != "config_invalid" || doc.Meta.ExitCode != 2 {
		t.Fatalf("envelope wrong: %s", stdout)
	}
	chmod := "chmod 0600 " + grantsPath
	if doc.Error.Hint != chmod || len(doc.Next) != 1 || doc.Next[0].By != "user" ||
		doc.Next[0].Command == nil || *doc.Next[0].Command != chmod {
		t.Fatalf("next must carry the by:user chmod entry (SPEC §5.1): %s", stdout)
	}
}

func TestEnvelopeWarningsGrantLoadFailure(t *testing.T) {
	grantsPath := hermeticCLI(t)
	seedGrantsFile(t, grantsPath, "version: 2\ngrants: {}\n", 0o600) // unparseable

	code, stdout := runCLI(t, "grant", "--list", "--json")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "grant --list (unparseable grants)", stdout)
}

func TestEnvelopeWarningsGrantRevokeNotFound(t *testing.T) {
	grantsPath := hermeticCLI(t)
	seedGrantsFile(t, grantsPath, "version: 1\ngrants: {}\n", 0o600)

	code, stdout := runCLI(t, "grant", "--revoke",
		"sha256:0000000000000000000000000000000000000000000000000000000000000000", "--json")
	if code != 3 {
		t.Fatalf("exit code = %d, want 3\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "grant --revoke (unknown fingerprint)", stdout)
}

func TestEnvelopeWarningsGrantWriteFailure(t *testing.T) {
	hermeticCLI(t)
	var stdout strings.Builder
	code := grantWriteError(flags{JSON: true}, "grant --list", errors.New("injected write failure"), &stdout)
	if code != 4 {
		t.Fatalf("exit code = %d, want 4\nstdout:\n%s", code, stdout.String())
	}
	assertEnvelopeWarnings(t, "grant write failure", stdout.String())
}

func TestEnvelopeWarningsMcpNotGranted(t *testing.T) {
	hermeticCLI(t)
	var stdout strings.Builder
	code := grantNotGrantedError(flags{JSON: true}, "mcp --serve", "mcp/demo", &stdout)
	if code != 5 {
		t.Fatalf("exit code = %d, want 5\nstdout:\n%s", code, stdout.String())
	}
	assertEnvelopeWarnings(t, "mcp capability not granted", stdout.String())
}

// TestMcpNotGrantedRefusalNextCarriesNoCommand pins S28.1 for the JSON branch
// of grantNotGrantedError (reachable by direct call; dead through the CLI):
// next[] asks the human with by:"user", command:null and the capability named
// in description — never a runnable grant command, never `jai_faust grant --all`.
func TestMcpNotGrantedRefusalNextCarriesNoCommand(t *testing.T) {
	hermeticCLI(t)
	var stdout strings.Builder
	code := grantNotGrantedError(flags{JSON: true}, "mcp --serve", "mcp/demo", &stdout)
	if code != 5 {
		t.Fatalf("exit code = %d, want 5\nstdout:\n%s", code, stdout.String())
	}
	out := stdout.String()
	if grantAllRe.MatchString(out) {
		t.Fatalf("refusal names `jai_faust grant --all`: %s", out)
	}
	if strings.Contains(out, "jai_faust grant --allow") {
		t.Fatalf("refusal JSON carries a runnable grant command: %s", out)
	}
	var doc struct {
		Next []struct {
			By          string  `json:"by"`
			Command     *string `json:"command"`
			Description string  `json:"description"`
		} `json:"next"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	if len(doc.Next) != 1 {
		t.Fatalf("want exactly one next[] entry, got %d: %s", len(doc.Next), out)
	}
	e := doc.Next[0]
	if e.By != "user" {
		t.Fatalf("next entry by = %q, want user (a grant is a human decision)", e.By)
	}
	if e.Command != nil {
		t.Fatalf("next entry carries runnable command %q; S28.1 forbids a refusal handing the agent a grant", *e.Command)
	}
	if !strings.Contains(e.Description, "mcp/demo") {
		t.Fatalf("next[] does not name the ungranted capability in description: %q", e.Description)
	}
}

func TestEnvelopeWarningsMcpServeGrantsModeFailure(t *testing.T) {
	grantsPath := hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)
	seedGrantsFile(t, grantsPath, "version: 1\ngrants: {}\n", 0o644) // wrong mode

	var stdout strings.Builder
	f := flags{JSON: true, McpServe: true, Manifest: filepath.Join(repo, "jai_faust.yml")}
	code := runMcpServe(f, "jai_faust", &stdout, &strings.Builder{}, []string{"mcp", repo})
	if code != 2 {
		t.Fatalf("exit code = %d, want 2\nstdout:\n%s", code, stdout.String())
	}
	assertEnvelopeWarnings(t, "mcp --serve (grants mode)", stdout.String())
}
