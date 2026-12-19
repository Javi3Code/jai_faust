package cli

// Behavior-level tests of `jai_faust receipt verify` (T2): the read-only
// validation of a committed work-unit receipt. Pinned here through the
// public interface (Main): exit codes from the existing six, the faust/v1
// envelope shape on every path, the proof cross-check against jai_faust.yml,
// strictness (unknown fields are errors), idempotency, and the invariant
// that verify executes nothing recorded in the receipt.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const receiptTestManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  test: go test ./...
  build: go build ./...
`

const validReceiptJSON = `{
  "schema": "faust/receipt/v1",
  "task": "implement the thing",
  "changed": ["internal/x.go"],
  "proof": [{"command": "test", "status": "passed"}],
  "assumptions": ["none"],
  "open_loops": [],
  "handoff": ["next: review"]
}`

// receiptRepo writes a hermetic repo with the receipt-carrying manifest and
// returns the repo directory.
func receiptRepo(t *testing.T) string {
	t.Helper()
	return envelopeFixtureRepo(t, receiptTestManifest)
}

// writeReceiptFile writes content at faust-receipt.json inside dir.
func writeReceiptFile(t *testing.T, dir, content string) string {
	t.Helper()
	p := filepath.Join(dir, "faust-receipt.json")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReceiptVerifyValid(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, validReceiptJSON)

	code, stdout := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "receipt verify (valid)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["command"] != "receipt verify" || doc["ok"] != true {
		t.Fatalf("envelope wrong: %v", doc)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	if data["schema"] != "faust/receipt/v1" || data["task"] != "implement the thing" {
		t.Fatalf("data wrong: %v", data)
	}
	cc, _ := data["cross_checked"].([]any)
	if len(cc) != 1 || cc[0] != "test" {
		t.Fatalf("cross_checked wrong: %v", data["cross_checked"])
	}
}

func TestReceiptVerifyUnknownFieldRejected(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, `{"schema":"faust/receipt/v1","task":"x","taks":"typo","proof":[{"command":"test","status":"passed"}]}`)

	code, stdout := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "receipt verify (unknown field)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", doc["error"])
	}
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		msg, _ := vm["message"].(string)
		if vm["code"] == "receipt_invalid" && strings.Contains(msg, "taks") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no receipt_invalid violation naming the unknown field: %v", vs)
	}
}

func TestReceiptVerifyMissingRequiredRejected(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, `{"schema":"faust/receipt/v1","proof":[{"command":"test","status":"passed"}]}`)

	code, stdout := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "receipt verify (missing task)", stdout)
}

func TestReceiptVerifyBadStatusRejected(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, `{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"test","status":"ok"}]}`)

	code, _ := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
}

func TestReceiptVerifyProofFailedDeclared(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, `{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"test","status":"failed","note":"flaky"}]}`)

	code, stdout := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "receipt verify (failed proof)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "proof_not_passed" && vm["field"] == "test" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no proof_not_passed violation naming the command: %v", vs)
	}
}

func TestReceiptVerifyProofSkippedDeclared(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, `{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"build","status":"skipped"}]}`)

	code, _ := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
}

func TestReceiptVerifyUndeclaredProofNotCrossChecked(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, `{"schema":"faust/receipt/v1","task":"x","proof":[{"command":"go vet ./...","status":"failed"}]}`)

	code, stdout := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (undeclared commands are recorded facts)\nstdout:\n%s", code, stdout)
	}
}

func TestReceiptVerifyReceiptNotFound(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)

	code, stdout := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 3 {
		t.Fatalf("exit = %d, want 3\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "receipt verify (receipt missing)", stdout)
}

func TestReceiptVerifyManifestNotFound(t *testing.T) {
	hermeticCLI(t)
	dir := t.TempDir()
	writeReceiptFile(t, dir, validReceiptJSON)

	code, _ := runCLI(t, "receipt", "verify", "--json", dir)
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (jai_faust.yml missing)", code)
	}
}

func TestReceiptVerifyInvalidManifest(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, "version: 1\nname: demo\nshort: demo\npath: \".\"\n")
	writeReceiptFile(t, repo, validReceiptJSON)

	code, _ := runCLI(t, "receipt", "verify", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (invalid manifest)", code)
	}
}

// TestReceiptVerifyExecutesNothing pins invariant 9 through the public
// interface: a receipt whose proof commands are `touch <sentinel>` — both a
// declared one and an undeclared one — must never create the sentinels.
func TestReceiptVerifyExecutesNothing(t *testing.T) {
	hermeticCLI(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel1 := filepath.Join(dir, "sentinel1")
	sentinel2 := filepath.Join(dir, "sentinel2")
	manifestYAML := "version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: \".\"\ncommands:\n  test: touch " + sentinel1 + "\n"
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	receiptJSON := `{"schema":"faust/receipt/v1","task":"x","proof":[
		{"command":"test","status":"passed"},
		{"command":"touch ` + sentinel2 + `","status":"passed"}]}`
	writeReceiptFile(t, dir, receiptJSON)

	code, stdout := runCLI(t, "receipt", "verify", "--json", dir)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	for _, s := range []string{sentinel1, sentinel2} {
		if _, err := os.Stat(s); err == nil {
			t.Fatalf("verify executed a recorded command: %s exists", s)
		}
	}
}

// TestReceiptVerifyIdempotent pins: verify twice = same result, no writes.
func TestReceiptVerifyIdempotent(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	receiptPath := writeReceiptFile(t, repo, validReceiptJSON)
	before, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}

	code1, out1, errOut1 := runCLIFull(t, "receipt", "verify", "--json", repo)
	code2, out2, errOut2 := runCLIFull(t, "receipt", "verify", "--json", repo)
	if code1 != code2 || out1 != out2 || errOut1 != errOut2 {
		t.Fatalf("verify not identical on repeat:\n%+v\n%+v", runResult3{code1, out1, errOut1}, runResult3{code2, out2, errOut2})
	}
	after, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("verify rewrote the receipt")
	}
}

type runResult3 struct {
	code   int
	stdout string
	stderr string
}

func runCLIFull(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr strings.Builder
	code := Main(args, "jai_faust", &stdout, &stderr, "test")
	return code, stdout.String(), stderr.String()
}

func TestReceiptVerifyTextMode(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, validReceiptJSON)

	code, stdout := runCLI(t, "receipt", "verify", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if strings.Contains(stdout, `"schema"`) {
		t.Fatalf("text mode must not emit JSON: %s", stdout)
	}
	if !strings.Contains(stdout, "OK") {
		t.Fatalf("text output must say OK: %s", stdout)
	}
}

func TestReceiptSubcommandRequired(t *testing.T) {
	hermeticCLI(t)
	repo := receiptRepo(t)
	writeReceiptFile(t, repo, validReceiptJSON)

	for _, args := range [][]string{
		{"receipt"},
		{"receipt", "bogus"},
		{"receipt", "verify", repo, "extra"},
	} {
		code, _ := runCLI(t, args...)
		if code != 1 {
			t.Fatalf("%v: exit = %d, want 1 (usage)", args, code)
		}
	}
}

// TestSchemaServesReceiptSection pins the additive schema surface: the
// schema document gains a receipt_schema section (strict, draft 2020-12)
// and the command tree gains `receipt verify` as a read command.
func TestSchemaServesReceiptSection(t *testing.T) {
	hermeticCLI(t)
	code, stdout := runCLI(t, "schema", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	rs, ok := data["receipt_schema"].(map[string]any)
	if !ok {
		t.Fatalf("data.receipt_schema missing: %s", stdout)
	}
	if rs["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Fatalf("receipt_schema.$schema = %v", rs["$schema"])
	}
	if rs["additionalProperties"] != false {
		t.Fatalf("receipt_schema must be strict: %v", rs)
	}
	req, _ := rs["required"].([]any)
	reqSet := map[string]bool{}
	for _, r := range req {
		s, _ := r.(string)
		reqSet[s] = true
	}
	for _, field := range []string{"schema", "task", "proof"} {
		if !reqSet[field] {
			t.Fatalf("receipt_schema.required must include %q: %v", field, req)
		}
	}
	props, _ := rs["properties"].(map[string]any)
	proof, _ := props["proof"].(map[string]any)
	items, _ := proof["items"].(map[string]any)
	status, _ := items["properties"].(map[string]any)["status"].(map[string]any)
	enum, _ := status["enum"].([]any)
	if len(enum) != 3 || enum[0] != "passed" || enum[1] != "failed" || enum[2] != "skipped" {
		t.Fatalf("proof status enum wrong: %v", enum)
	}
	// Command tree carries receipt verify as read.
	commands, _ := data["commands"].([]any)
	found := false
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if cm["name"] == "receipt verify" && cm["class"] == "read" {
			found = true
		}
	}
	if !found {
		t.Fatal("command tree missing `receipt verify` (read)")
	}
	// Violation registry carries the two new codes.
	violations, _ := data["error_codes"].(map[string]any)["violations"].(map[string]any)
	for _, code := range []string{"receipt_invalid", "proof_not_passed"} {
		if msg, ok := violations[code].(string); !ok || msg == "" {
			t.Fatalf("violation code %q missing from registry", code)
		}
	}
}
