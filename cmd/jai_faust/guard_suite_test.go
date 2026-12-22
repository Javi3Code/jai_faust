package main

// End-to-end goldens for `jai_faust guard --suite [path]` through the public CLI
// (invariant 2: one golden case per exit code per command family; the guard
// family's exit 4 — guard_suite_mismatch — had only unit-level coverage).
// Every test asserts the exact exit code, the exact stdout, the exact stderr,
// and that a suite judges its cases without executing any judged line or
// writing anything (invariant 9): the suite carries a case whose judged line
// would create a marker file if it were ever run.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const guardSuiteE2EManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by the guard --suite e2e goldens.
path: "."
boundaries:
  deny_paths:
    - vault/**
  deny_commands:
    - make deploy
`

const guardSuitePass = `{
  "schema": "faust/guard-suite/v1",
  "cases": [
    {"id": "allow-test", "line": "go test ./...", "stage": "pre-tool", "expect": "allow"},
    {"id": "no-exec", "line": "touch suite-marker", "stage": "pre-tool", "expect": "allow"}
  ]
}`

const guardSuiteMismatch = `{
  "schema": "faust/guard-suite/v1",
  "cases": [
    {"id": "allow-test", "line": "go test ./...", "stage": "pre-tool", "expect": "allow"},
    {"id": "miss", "line": "go test ./...", "stage": "pre-tool", "expect": "deny"}
  ]
}`

const guardSuiteMalformed = `{"schema":"faust/guard-suite/v1","cases":[{"id":"bad","line":"go test ./...","stage":"pre-tool","expect":"maybe"}]}`

const (
	wantSuitePassText = "guard suite: 2/2 cases pass\n"
	// The two data-bearing goldens carry one `%s`: the computed
	// data.contract_generation value `schema --json` serves for this binary
	// (S1.1), so the pin never hardcodes a hash that must be hand-maintained.
	wantSuitePassJSON = `{"schema":"faust/v1","command":"guard","ok":true,"data":{"suite":"suite.json","manifest":"jai_faust.yml","total":2,"passed":2,"failed":0,"cases":[{"id":"allow-test","stage":"pre-tool","expect":"allow","actual":"allow","rule":"","pass":true,"message":"","provenance":"declared"},{"id":"no-exec","stage":"pre-tool","expect":"allow","actual":"allow","rule":"","pass":true,"message":"","provenance":"declared"}],"contract_generation":"%s"},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[{"by":"user","command":null,"description":"run the committed suite in CI: exit 0 means every expected decision holds against the current manifest and the code tier"}]}` + "\n"

	wantSuiteMismatchText = "guard suite: FAIL miss (expect deny, actual allow): expected deny, actual allow\n" +
		"guard suite: 1/2 cases pass\n"
	wantSuiteMismatchJSON = `{"schema":"faust/v1","command":"guard","ok":false,"data":{"suite":"suite.json","manifest":"jai_faust.yml","total":2,"passed":1,"failed":1,"cases":[{"id":"allow-test","stage":"pre-tool","expect":"allow","actual":"allow","rule":"","pass":true,"message":"","provenance":"declared"},{"id":"miss","stage":"pre-tool","expect":"deny","actual":"allow","rule":"","pass":false,"message":"expected deny, actual allow","provenance":"declared"}],"contract_generation":"%s"},"warnings":[],"error":{"code":"guard_suite_mismatch","message":"guard suite suite.json: 1 of 2 case(s) disagree with their expectation","path":"suite.json","retryable":false},"meta":{"exit_code":4},"next":[{"by":"user","command":null,"description":"a disagreeing case is a failing check, not a config error: review the per-case rows (id, expect, actual, rule), then fix the rule that changed or the expectation the incident case documented"}]}` + "\n"

	wantSuiteNotFoundText = "guard suite not found at absent.json\n"
	wantSuiteNotFoundJSON = `{"schema":"faust/v1","command":"guard","ok":false,"data":null,"warnings":[],"error":{"code":"not_found","message":"guard suite not found at absent.json","path":"absent.json","retryable":false},"meta":{"exit_code":3},"next":[{"by":"user","command":null,"description":"commit a faust/guard-suite/v1 suite (default faust-guard-suite.json) or name one with --suite \u003cpath\u003e"}]}` + "\n"

	wantSuiteMalformedText = "suite: case \"bad\": unknown expect \"maybe\": must be allow or deny\n"
	wantSuiteMalformedJSON = `{"schema":"faust/v1","command":"guard","ok":false,"data":null,"warnings":[],"error":{"code":"config_invalid","message":"suite: case \"bad\": unknown expect \"maybe\": must be allow or deny","path":"bad.json","retryable":false},"meta":{"exit_code":2},"next":[{"by":"user","command":null,"description":"a malformed suite is exit 2, never a silent pass: fix the named case or field"}]}` + "\n"

	wantSuiteConflictStderr = "jai_faust: flags --suite and --stdin/--paths/--stage/--hook/--batch are mutually exclusive: " +
		"the suite judges its own cases\n"
	wantSuiteConflictJSON = `{"schema":"faust/v1","command":"guard","ok":false,"data":null,"warnings":[],"error":{"code":"usage","message":"flags --suite and --stdin/--paths/--stage/--hook/--batch are mutually exclusive: the suite judges its own cases","retryable":false},"meta":{"exit_code":1},"next":[]}` + "\n"
)

// suiteRepo builds a hermetic repository holding the manifest and one suite
// file, plus a runtime environment isolated from the real machine state.
func guardSuiteRepoE2E(t *testing.T, name, content string) (string, []string) {
	t.Helper()
	repo := fixtureRepo(t, guardSuiteE2EManifest)
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, runtimeEnv(t)
}

// assertSuiteUntouched proves a judge run executed no judged line (the
// `touch suite-marker` case would have created the file) and wrote nothing
// (the tree is byte-identical, invariant 9).
func assertSuiteUntouched(t *testing.T, repo string, before map[string]string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(repo, "suite-marker")); !os.IsNotExist(err) {
		t.Fatalf("a judged line was executed: suite-marker exists (stat err = %v)", err)
	}
	after := snapshot(t, repo)
	if len(after) != len(before) {
		t.Fatalf("the suite wrote into the repository: %d entries before, %d after", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			t.Fatalf("the suite modified %s", path)
		}
	}
}

// ---- exit 0: every case holds ----------------------------------------------

func TestGuardSuiteE2EPassExit0(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "suite.json", guardSuitePass)
	before := snapshot(t, repo)

	text := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json"}, "")
	if text.exit != 0 || text.stdout != wantSuitePassText || text.stderr != "" {
		t.Fatalf("text: exit=%d stdout=%q stderr=%q; want exit=0 stdout=%q stderr=\"\"",
			text.exit, text.stdout, text.stderr, wantSuitePassText)
	}

	wantPassJSON := fmt.Sprintf(wantSuitePassJSON, servedContractGeneration(t))
	js := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json", "--json"}, "")
	if js.exit != 0 || js.stdout != wantPassJSON || js.stderr != "" {
		t.Fatalf("json: exit=%d stdout=%q stderr=%q; want exit=0 stdout=%q stderr=\"\"",
			js.exit, js.stdout, js.stderr, wantPassJSON)
	}

	// Idempotent: a second run against the same inputs is byte-identical.
	again := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json"}, "")
	if again != text {
		t.Fatalf("second run differs:\nfirst:  %+v\nsecond: %+v", text, again)
	}
	assertSuiteUntouched(t, repo, before)
}

// ---- exit 4: a case disagrees with its expectation -------------------------

func TestGuardSuiteE2EMismatchExit4(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "suite.json", guardSuiteMismatch)
	before := snapshot(t, repo)

	text := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json"}, "")
	if text.exit != 4 || text.stdout != wantSuiteMismatchText || text.stderr != "" {
		t.Fatalf("text: exit=%d stdout=%q stderr=%q; want exit=4 stdout=%q stderr=\"\"",
			text.exit, text.stdout, text.stderr, wantSuiteMismatchText)
	}

	wantMismatchJSON := fmt.Sprintf(wantSuiteMismatchJSON, servedContractGeneration(t))
	js := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json", "--json"}, "")
	if js.exit != 4 || js.stdout != wantMismatchJSON || js.stderr != "" {
		t.Fatalf("json: exit=%d stdout=%q stderr=%q; want exit=4 stdout=%q stderr=\"\"",
			js.exit, js.stdout, js.stderr, wantMismatchJSON)
	}

	// The emitted error.code is guard_suite_mismatch, its message names the
	// count, and the served registry carries the code: a code the binary
	// emits but `jai_faust schema --json` omits is a lying contract.
	var doc map[string]any
	if err := json.Unmarshal([]byte(js.stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v", err)
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj["code"] != "guard_suite_mismatch" {
		t.Fatalf("error.code = %v, want guard_suite_mismatch", errObj["code"])
	}
	if msg, _ := errObj["message"].(string); !strings.Contains(msg, "1 of 2") {
		t.Fatalf("error.message must name the count: %q", msg)
	}
	_, schemaDoc := schemaEnvelope(t)
	data, _ := schemaDoc["data"].(map[string]any)
	errCodes, _ := data["error_codes"].(map[string]any)
	envelope, _ := errCodes["envelope"].(map[string]any)
	if registry, ok := envelope["guard_suite_mismatch"].(string); !ok || registry == "" {
		t.Fatalf("guard_suite_mismatch is emitted as error.code but the served envelope registry omits it")
	}

	// Idempotent and side-effect free even when a case fails.
	again := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json"}, "")
	if again != text {
		t.Fatalf("second run differs:\nfirst:  %+v\nsecond: %+v", text, again)
	}
	assertSuiteUntouched(t, repo, before)
}

// ---- exit 3: the suite is not found ----------------------------------------

func TestGuardSuiteE2ENotFoundExit3(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "suite.json", guardSuitePass)
	before := snapshot(t, repo)

	text := runGuard(t, bin, repo, env, []string{"guard", "--suite", "absent.json"}, "")
	if text.exit != 3 || text.stdout != wantSuiteNotFoundText || text.stderr != "" {
		t.Fatalf("text: exit=%d stdout=%q stderr=%q; want exit=3 stdout=%q stderr=\"\"",
			text.exit, text.stdout, text.stderr, wantSuiteNotFoundText)
	}

	js := runGuard(t, bin, repo, env, []string{"guard", "--suite", "absent.json", "--json"}, "")
	if js.exit != 3 || js.stdout != wantSuiteNotFoundJSON || js.stderr != "" {
		t.Fatalf("json: exit=%d stdout=%q stderr=%q; want exit=3 stdout=%q stderr=\"\"",
			js.exit, js.stdout, js.stderr, wantSuiteNotFoundJSON)
	}
	assertSuiteUntouched(t, repo, before)
}

// ---- exit 2: a malformed suite ---------------------------------------------

func TestGuardSuiteE2EMalformedExit2(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "bad.json", guardSuiteMalformed)
	before := snapshot(t, repo)

	text := runGuard(t, bin, repo, env, []string{"guard", "--suite", "bad.json"}, "")
	if text.exit != 2 || text.stdout != wantSuiteMalformedText || text.stderr != "" {
		t.Fatalf("text: exit=%d stdout=%q stderr=%q; want exit=2 stdout=%q stderr=\"\"",
			text.exit, text.stdout, text.stderr, wantSuiteMalformedText)
	}

	js := runGuard(t, bin, repo, env, []string{"guard", "--suite", "bad.json", "--json"}, "")
	if js.exit != 2 || js.stdout != wantSuiteMalformedJSON || js.stderr != "" {
		t.Fatalf("json: exit=%d stdout=%q stderr=%q; want exit=2 stdout=%q stderr=\"\"",
			js.exit, js.stdout, js.stderr, wantSuiteMalformedJSON)
	}
	assertSuiteUntouched(t, repo, before)
}

// ---- exit 1: the suite conflicts with another input mode -------------------

func TestGuardSuiteE2EConflictExit1(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "suite.json", guardSuitePass)

	text := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json", "--stdin"}, "")
	if text.exit != 1 || text.stdout != "" || text.stderr != wantSuiteConflictStderr {
		t.Fatalf("text: exit=%d stdout=%q stderr=%q; want exit=1 stdout=\"\" stderr=%q",
			text.exit, text.stdout, text.stderr, wantSuiteConflictStderr)
	}

	js := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json", "--stdin", "--json"}, "")
	if js.exit != 1 || js.stdout != wantSuiteConflictJSON || js.stderr != "" {
		t.Fatalf("json: exit=%d stdout=%q stderr=%q; want exit=1 stdout=%q stderr=\"\"",
			js.exit, js.stdout, js.stderr, wantSuiteConflictJSON)
	}
}

// ---- invariant 1: one faust/v1 document on stdout on failure paths too -----

// pipeJSON runs jai_faust and pipes its stdout through `python3 -m json.tool`,
// returning jai_faust's exit code: stdout must be exactly one JSON document even
// when the command fails.
func pipeJSON(t *testing.T, bin, repo string, env []string, args ...string) int {
	t.Helper()
	faustCmd := exec.Command(bin, args...)
	faustCmd.Dir = repo
	faustCmd.Env = env
	outPipe, err := faustCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := faustCmd.Start(); err != nil {
		t.Fatal(err)
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = outPipe
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	pyRunErr := py.Run()
	waitErr := faustCmd.Wait()
	if pyRunErr != nil {
		t.Fatalf("python3 -m json.tool rejected the document: %v\n%s", pyRunErr, pyErr.String())
	}
	if !strings.Contains(pyOut.String(), `"schema": "faust/v1"`) {
		t.Fatalf("json.tool output lacks the faust/v1 envelope: %q", pyOut.String())
	}
	exit := 0
	if waitErr != nil {
		ee, ok := waitErr.(*exec.ExitError)
		if !ok {
			t.Fatalf("run jai_faust: %v", waitErr)
		}
		exit = ee.ExitCode()
	}
	return exit
}

func TestGuardSuiteE2EJSONPipeableOnFailurePaths(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "suite.json", guardSuiteMismatch)
	if err := os.WriteFile(filepath.Join(repo, "bad.json"), []byte(guardSuiteMalformed), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		args     []string
		wantExit int
	}{
		{"mismatch exit 4", []string{"guard", "--suite", "suite.json", "--json"}, 4},
		{"not found exit 3", []string{"guard", "--suite", "absent.json", "--json"}, 3},
		{"malformed exit 2", []string{"guard", "--suite", "bad.json", "--json"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if exit := pipeJSON(t, bin, repo, env, tc.args...); exit != tc.wantExit {
				t.Fatalf("jai_faust exit = %d, want %d", exit, tc.wantExit)
			}
		})
	}
}

// TestGuardSuiteJSONCarriesContractGeneration (S1.1/S1.2/S1.3): `guard --suite
// --json` emits the additive data.contract_generation key — the value `schema
// --json` serves for the same binary — as the last key of data, a repeat
// invocation is byte-identical, and the data-null failure envelopes (not
// found, malformed, usage conflict) stay byte-identical without it.
func TestGuardSuiteJSONCarriesContractGeneration(t *testing.T) {
	bin := faustBin(t)
	repo, env := guardSuiteRepoE2E(t, "suite.json", guardSuitePass)
	before := snapshot(t, repo)
	want := servedContractGeneration(t)

	first := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json", "--json"}, "")
	if first.exit != 0 {
		t.Fatalf("guard --suite --json exit = %d (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	env1 := oneEnvelope(t, first)
	data, _ := env1["data"].(map[string]any)
	if got, _ := data["contract_generation"].(string); got != want {
		t.Fatalf("guard --suite data.contract_generation = %q, want schema --json's %q", got, want)
	}
	if !strings.Contains(first.stdout, `"contract_generation":"`+want+`"},"warnings":`) {
		t.Fatalf("data.contract_generation must ride as the last key of data: %q", first.stdout)
	}

	second := runGuard(t, bin, repo, env, []string{"guard", "--suite", "suite.json", "--json"}, "")
	if second != first {
		t.Fatalf("guard --suite --json is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", first, second)
	}
	assertSuiteUntouched(t, repo, before)
}
