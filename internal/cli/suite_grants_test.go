package cli

// Behavior-level tests of `suite check --require-grants` grants-load
// classification (SPEC §5.1/§5.4, v4 criterion 4). Pinned through Main: an
// unusable grants file (wrong mode, unparseable content or expires_at) is a
// named config_invalid at load (exit 2), never collapsed into "no grants
// found" (exit 5), and the refusal writes or spawns nothing. A missing grants
// file stays exit 5 capability_not_granted (SPEC §5.4).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// grantAllRe matches the literal `jai_faust grant --all` at a word boundary, so
// it does not fire on `jai_faust grant --allow <cap>` (S28.1: a refusal never
// names --all).
var grantAllRe = regexp.MustCompile(`grant --all(\s|"|$)`)

const suiteGrantsManifest = `version: 1
name: gated
short: gated
purpose: A demo repository for suite check grant errors.
path: "."
services:
  - name: api
    cmd: echo READY
    readiness:
      log:
        pattern: READY
`

// suiteGrantsEnv builds a locked fixture repo plus hermetic grants/state dirs.
func suiteGrantsEnv(t *testing.T) (repo, grantsPath, stateDir string) {
	t.Helper()
	grantsPath = hermeticCLI(t)
	stateDir = filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	repo = envelopeFixtureRepo(t, suiteGrantsManifest)
	if code, out := runCLI(t, "suite", "lock", "--manifest", filepath.Join(repo, "jai_faust.yml")); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	return repo, grantsPath, stateDir
}

// TestSuiteCheckUnparseableExpiresAtGolden pins the golden envelope for an
// unparseable expires_at under `suite check --require-grants --json`: exit 2,
// exact stdout and empty stderr, and the refusal leaves the grants file
// byte-identical and writes no state.
func TestSuiteCheckUnparseableExpiresAtGolden(t *testing.T) {
	repo, grantsPath, stateDir := suiteGrantsEnv(t)
	content := "version: 1\ngrants:\n  sha256:deadbeef:\n    granted_at: \"2026-01-01T00:00:00Z\"\n" +
		"    expires_at: \"not-a-time\"\n"
	seedGrantsFile(t, grantsPath, content, 0o600)
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := runCLIWithStderr(t, "suite", "check", "--require-grants", "--json",
		"--manifest", filepath.Join(repo, "jai_faust.yml"))
	want := `{"schema":"faust/v1","command":"suite check","ok":false,"data":null,"warnings":[],` +
		`"error":{"code":"config_invalid","message":"cannot load grants: cannot parse grants file ` + grantsPath +
		`: grant sha256:deadbeef has invalid expires_at \"not-a-time\" (want RFC3339)","retryable":false},` +
		`"meta":{"exit_code":2},"next":[]}` + "\n"
	if code != 2 || stdout != want || stderr != "" {
		t.Fatalf("exit=%d stderr=%q\nstdout=%s\nwant=%s", code, stderr, stdout, want)
	}

	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("the refusal rewrote the grants file")
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("the refusal wrote state under %s (err=%v)", stateDir, err)
	}
}

// TestSuiteCheckMissingGrantsFileExit5 preserves the pinned behavior for a
// missing grants file (SPEC §5.4: --require-grants flips it to exit 5).
func TestSuiteCheckMissingGrantsFileExit5(t *testing.T) {
	repo, _, _ := suiteGrantsEnv(t)

	code, stdout := runCLI(t, "suite", "check", "--require-grants", "--json",
		"--manifest", filepath.Join(repo, "jai_faust.yml"))
	if code != 5 {
		t.Fatalf("exit=%d want 5 (SPEC §5.4)\n%s", code, stdout)
	}
	var doc struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Error.Code != "capability_not_granted" || !strings.Contains(doc.Error.Message, "services/api") {
		t.Fatalf("want capability_not_granted naming services/api: %s", stdout)
	}
}

// TestSuiteCheckRequireGrantsRefusalNextCarriesNoCommand pins S28.1 for the
// `suite check --require-grants` refusal: the JSON next[] asks the human with
// by:"user", command:null and the capability named in description — never a
// runnable grant command, never `jai_faust grant --all`.
func TestSuiteCheckRequireGrantsRefusalNextCarriesNoCommand(t *testing.T) {
	repo, _, _ := suiteGrantsEnv(t)

	code, stdout := runCLI(t, "suite", "check", "--require-grants", "--json",
		"--manifest", filepath.Join(repo, "jai_faust.yml"))
	if code != 5 {
		t.Fatalf("exit=%d want 5 (SPEC §5.4)\n%s", code, stdout)
	}
	if grantAllRe.MatchString(stdout) {
		t.Fatalf("refusal names `jai_faust grant --all`: %s", stdout)
	}
	if strings.Contains(stdout, "jai_faust grant --allow") {
		t.Fatalf("refusal JSON carries a runnable grant command: %s", stdout)
	}
	var doc struct {
		Next []struct {
			By          string  `json:"by"`
			Command     *string `json:"command"`
			Description string  `json:"description"`
		} `json:"next"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if len(doc.Next) == 0 {
		t.Fatalf("refusal carries no next[] entry asking the human: %s", stdout)
	}
	named := false
	for _, e := range doc.Next {
		if e.By != "user" {
			t.Fatalf("next entry by = %q, want user (a grant is a human decision)", e.By)
		}
		if e.Command != nil {
			t.Fatalf("next entry carries runnable command %q; S28.1 forbids a refusal handing the agent a grant", *e.Command)
		}
		if strings.Contains(e.Description, "services/api") {
			named = true
		}
	}
	if !named {
		t.Fatalf("next[] does not name the ungranted capability in description: %v", doc.Next)
	}
}
