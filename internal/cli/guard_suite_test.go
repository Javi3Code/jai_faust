package cli

// Behavior-level tests of `jai_faust guard --suite [path]` (T9, S3-S5): the
// committed guard policy suite a repo owns and runs in CI. Pinned through the
// public interface (Main): exit codes from the existing six (0 every case
// holds, 1 usage/conflicts, 2 malformed suite or invalid manifest, 3 suite or
// manifest not found, 4 a case that ran and disagreed), one faust/v1 envelope
// with --json carrying a per-case row (id, expect, actual, rule, pass),
// read-only execution (a case line is judged, never run), determinism, and
// the flag gating (guard-only; conflicts with --stdin/--paths/--stage/--hook).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const guardSuiteTestManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - secrets/**
    - .env*
  deny_commands:
    - make deploy
`

const allHoldSuite = `{
  "schema": "faust/guard-suite/v1",
  "cases": [
    {"id": "deny-secret", "line": "cat secrets/key.pem", "stage": "pre-tool", "expect": "deny", "rule": "deny_path"},
    {"id": "allow-test", "line": "go test ./...", "stage": "pre-tool", "expect": "allow"},
    {"id": "tier-force", "line": "git push -f", "stage": "pre-tool", "expect": "deny", "rule": "git-push-force"},
    {"id": "deny-env", "paths": [".env.local"], "stage": "paths", "expect": "deny"}
  ]
}`

// guardSuiteRepo returns a hermetic repo (manifest + boundaries) chdir'd into,
// so the manifest and the default suite path are discovered from the cwd like
// a real CI checkout.
func guardSuiteRepo(t *testing.T, manifest string) string {
	t.Helper()
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, manifest)
	t.Chdir(repo)
	return repo
}

// runCLIWithStderr runs Main and returns the exit code and both streams.
func runCLIWithStderr(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr strings.Builder
	code := Main(args, "jai_faust", &stdout, &stderr, "test")
	return code, stdout.String(), stderr.String()
}

func writeSuiteFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// ---- exit 0: every case holds ----------------------------------------------

func TestGuardSuiteAllHoldExit0(t *testing.T) {
	repo := guardSuiteRepo(t, guardSuiteTestManifest)
	writeSuiteFile(t, repo, "suite.json", allHoldSuite)

	code, stdout := runCLI(t, "guard", "--suite", "suite.json", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "guard --suite (all hold)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["command"] != "guard" || doc["ok"] != true {
		t.Fatalf("envelope wrong: %v", doc)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	if data["total"] != float64(4) || data["passed"] != float64(4) || data["failed"] != float64(0) {
		t.Fatalf("data counts wrong: %v", data)
	}
	cases, _ := data["cases"].([]any)
	if len(cases) != 4 {
		t.Fatalf("cases = %d, want 4", len(cases))
	}
	row, _ := cases[0].(map[string]any)
	for _, key := range []string{"id", "expect", "actual", "rule", "pass"} {
		if _, ok := row[key]; !ok {
			t.Fatalf("per-case row missing %q: %v", key, row)
		}
	}
	if row["id"] != "deny-secret" || row["expect"] != "deny" || row["actual"] != "deny" || row["pass"] != true {
		t.Fatalf("row wrong: %v", row)
	}
	if row["rule"] != "deny_path" {
		t.Fatalf("pinned rule must be carried on the row: %v", row)
	}
}

func TestGuardSuiteDefaultPathExit0(t *testing.T) {
	repo := guardSuiteRepo(t, guardSuiteTestManifest)
	writeSuiteFile(t, repo, "faust-guard-suite.json", allHoldSuite)

	// No path given: the default faust-guard-suite.json at the repo root.
	code, stdout := runCLI(t, "guard", "--suite", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	// `--suite` with no value must not swallow a following flag: --json was
	// honored (stdout is exactly one JSON document).
	assertEnvelopeWarnings(t, "guard --suite default", stdout)

	// Text mode: one tight summary, no prose dump.
	codeT, stdoutT := runCLI(t, "guard", "--suite")
	if codeT != 0 {
		t.Fatalf("text exit = %d, want 0\nstdout:\n%s", codeT, stdoutT)
	}
	if !strings.Contains(stdoutT, "4/4") {
		t.Fatalf("text summary must count cases: %q", stdoutT)
	}
}

// ---- exit 4: a case ran and disagreed ---------------------------------------

func TestGuardSuiteViolatedCaseExit4(t *testing.T) {
	repo := guardSuiteRepo(t, guardSuiteTestManifest)
	writeSuiteFile(t, repo, "suite.json", `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "ok", "line": "go test ./...", "stage": "pre-tool", "expect": "allow"},
	    {"id": "wrong", "line": "git push -f", "stage": "pre-tool", "expect": "allow"}
	  ]
	}`)

	code, stdout := runCLI(t, "guard", "--suite", "suite.json", "--json")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (a disagreeing case is a failing check, "+
			"not a config error)\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["ok"] != false {
		t.Fatalf("envelope must not be ok: %v", doc)
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(4) {
		t.Fatalf("meta.exit_code = %v, want 4", meta)
	}
	data, _ := doc["data"].(map[string]any)
	if data["failed"] != float64(1) || data["passed"] != float64(1) {
		t.Fatalf("counts wrong: %v", data)
	}
	cases, _ := data["cases"].([]any)
	row, _ := cases[1].(map[string]any)
	if row["pass"] != false || row["actual"] != "deny" {
		t.Fatalf("failing row wrong: %v", row)
	}
	msg, _ := row["message"].(string)
	if !strings.Contains(msg, "always_blocked") {
		t.Fatalf("failing row must name the fired rule, got: %q", msg)
	}
}

func TestGuardSuiteRulePinMismatchExit4(t *testing.T) {
	repo := guardSuiteRepo(t, guardSuiteTestManifest)
	writeSuiteFile(t, repo, "suite.json", `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "pin-wrong", "line": "cat secrets/key.pem", "stage": "pre-tool", "expect": "deny", "rule": "deny_command"}
	  ]
	}`)

	code, stdout := runCLI(t, "guard", "--suite", "suite.json")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (deny by the wrong rule is a failing case)\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "deny_command") || !strings.Contains(stdout, "deny_paths") {
		t.Fatalf("text output must name the pin and the fired rules: %q", stdout)
	}
}

// ---- exit 2: malformed suite or invalid manifest ----------------------------

func TestGuardSuiteMalformedExit2(t *testing.T) {
	malformed := []struct {
		name     string
		doc      string
		contains string
	}{
		{"case_id_dup", `{"schema": "faust/guard-suite/v1", "cases": [
			{"id": "dup", "line": "ls", "stage": "pre-tool", "expect": "allow"},
			{"id": "dup", "line": "pwd", "stage": "pre-tool", "expect": "allow"}]}`, "case_id_dup"},
		{"no line no paths", `{"schema": "faust/guard-suite/v1", "cases": [
			{"id": "ghost", "stage": "pre-tool", "expect": "allow"}]}`, "ghost"},
		{"unknown expect", `{"schema": "faust/guard-suite/v1", "cases": [
			{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "maybe"}]}`, "expect"},
		{"unknown field", `{"schema": "faust/guard-suite/v1", "cases": [
			{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow", "extra": 1}]}`, "unknown field"},
		{"wrong schema", `{"schema": "faust/guard-suite/v2", "cases": [
			{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow"}]}`, "faust/guard-suite/v1"},
		{"not json", `{not json`, ""},
	}
	for _, tc := range malformed {
		t.Run(tc.name, func(t *testing.T) {
			repo := guardSuiteRepo(t, guardSuiteTestManifest)
			writeSuiteFile(t, repo, "suite.json", tc.doc)
			code, stdout := runCLI(t, "guard", "--suite", "suite.json", "--json")
			if code != 2 {
				t.Fatalf("exit = %d, want 2\nstdout:\n%s", code, stdout)
			}
			var doc map[string]any
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
				t.Fatal(err)
			}
			errObj, _ := doc["error"].(map[string]any)
			if errObj == nil || errObj["code"] != "config_invalid" {
				t.Fatalf("error envelope wrong: %v", doc["error"])
			}
			if tc.contains != "" {
				msg, _ := errObj["message"].(string)
				if !strings.Contains(strings.ToLower(msg), strings.ToLower(tc.contains)) {
					t.Fatalf("error message %q must contain %q", msg, tc.contains)
				}
			}
		})
	}
}

func TestGuardSuiteInvalidManifestExit2(t *testing.T) {
	repo := guardSuiteRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - /absolute/escape
`)
	writeSuiteFile(t, repo, "suite.json", allHoldSuite)
	code, _ := runCLI(t, "guard", "--suite", "suite.json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (invalid manifest)", code)
	}
}

// ---- exit 3: suite or manifest not found ------------------------------------

func TestGuardSuiteNotFoundExit3(t *testing.T) {
	guardSuiteRepo(t, guardSuiteTestManifest)
	// Suite missing.
	code, stdout := runCLI(t, "guard", "--suite", "nope.json", "--json")
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (suite not found)\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error envelope wrong: %v", doc["error"])
	}
	// Default suite path missing.
	code, _ = runCLI(t, "guard", "--suite")
	if code != 3 {
		t.Fatalf("default suite missing: exit = %d, want 3", code)
	}
}

func TestGuardSuiteManifestMissingExit3(t *testing.T) {
	repo := guardSuiteRepo(t, guardSuiteTestManifest)
	writeSuiteFile(t, repo, "suite.json", allHoldSuite)
	if err := os.Remove(filepath.Join(repo, "jai_faust.yml")); err != nil {
		t.Fatal(err)
	}
	code, _ := runCLI(t, "guard", "--suite", "suite.json")
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (manifest not found)", code)
	}
}

// ---- exit 1: usage and conflicts ---------------------------------------------

func TestGuardSuiteConflictsExit1(t *testing.T) {
	conflicts := [][]string{
		{"guard", "--suite", "--stdin"},
		{"guard", "--suite", "--paths"},
		{"guard", "--suite", "--stage", "pre-tool"},
		{"guard", "--suite", "--hook", "git"},
	}
	for _, args := range conflicts {
		repo := guardSuiteRepo(t, guardSuiteTestManifest)
		writeSuiteFile(t, repo, "suite.json", allHoldSuite)
		code, _, stderr := runCLIWithStderr(t, args...)
		if code != 1 {
			t.Fatalf("%v: exit = %d, want 1 (conflict)\nstderr:\n%s", args, code, stderr)
		}
	}
}

func TestSuiteFlagRejectedOutsideGuard(t *testing.T) {
	guardSuiteRepo(t, guardSuiteTestManifest)
	code, _, stderr := runCLIWithStderr(t, "validate", "--suite")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (--suite is guard-only)\nstderr:\n%s", code, stderr)
	}
	if !strings.Contains(stderr, "unknown flag: --suite") {
		t.Fatalf("stderr wrong: %q", stderr)
	}
}

// ---- read-only and determinism ------------------------------------------------

func TestGuardSuiteNeverExecutesAndIsDeterministic(t *testing.T) {
	repo := guardSuiteRepo(t, guardSuiteTestManifest)
	writeSuiteFile(t, repo, "suite.json", `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "touch", "line": "touch pwned-by-suite", "stage": "pre-tool", "expect": "allow"},
	    {"id": "rm", "line": "rm -rf build", "stage": "pre-tool", "expect": "allow"}
	  ]
	}`)

	code1, out1 := runCLI(t, "guard", "--suite", "suite.json")
	code2, out2 := runCLI(t, "guard", "--suite", "suite.json")
	if code1 != 0 || code2 != 0 {
		t.Fatalf("exit = %d/%d, want 0/0", code1, code2)
	}
	if out1 != out2 {
		t.Fatalf("not deterministic:\n%q\n%q", out1, out2)
	}
	if _, err := os.Stat(filepath.Join(repo, "pwned-by-suite")); err == nil {
		t.Fatal("the suite executed a judged line: pwned-by-suite exists")
	}
}
