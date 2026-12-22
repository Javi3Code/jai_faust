package cli

// Golden tests for honest schema skew (S1.2/S1.3/S1.4): when strict decode
// rejects manifest fields this binary does not know, the read/validate output
// names that cause distinctly from a wrong manifest — an additive hint (JSON
// `error.hint`, text `hint:` line) saying the manifest may declare fields this
// binary does not know and that this binary may be older than the manifest,
// pointing at `jai_faust schema --json`. The exit code stays 2, the violation
// codes stay as they are, genuine YAML syntax/type errors keep their current
// behaviour, and a valid manifest is untouched.

import (
	"encoding/json"
	"strings"
	"testing"
)

// skewManifest is a valid manifest carrying one field a newer contract
// declares and this binary does not know: the reproduced skew case.
const skewManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
future_field: hello
`

// TestValidateUnknownFieldNamesSchemaSkew: the golden case. Exit stays 2,
// error.code stays config_invalid, the violations keep the unknown_field
// code, and the additive hint names the skew cause and the check.
func TestValidateUnknownFieldNamesSchemaSkew(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, skewManifest)
	t.Chdir(repo)

	code, stdout := runCLI(t, "validate", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", code, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	errObj, ok := env["error"].(map[string]any)
	if !ok {
		t.Fatalf("envelope must carry an error object: %s", stdout)
	}
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code = %v, want config_invalid (exit 2 unchanged)", errObj["code"])
	}
	violations, ok := errObj["violations"].([]any)
	if !ok || len(violations) == 0 {
		t.Fatalf("violations missing: %s", stdout)
	}
	for _, v := range violations {
		vm, _ := v.(map[string]any)
		if vm["code"] != "unknown_field" {
			t.Fatalf("violation code = %v, want unknown_field kept: %v", vm["code"], v)
		}
	}
	hint, _ := errObj["hint"].(string)
	if !strings.Contains(hint, "jai_faust schema --json") {
		t.Fatalf("error.hint must name `jai_faust schema --json` as the check, got %q", hint)
	}
	if !strings.Contains(hint, "older than the manifest") {
		t.Fatalf("error.hint must name the skew cause (this binary may be older "+
			"than the manifest), got %q", hint)
	}

	// Text mode: the same hint, the violations unchanged, and the pinned
	// prefix of the invalid-manifest text (cmd/jai_faust/main_test.go) intact.
	code, text := runCLI(t, "validate")
	if code != 2 {
		t.Fatalf("text exit = %d, want 2 (stdout: %q)", code, text)
	}
	if !strings.HasPrefix(text, "jai_faust.yml: INVALID\nunknown_field: ") {
		t.Fatalf("text output lost its pinned prefix: %q", text)
	}
	if !strings.Contains(text, "hint:") || !strings.Contains(text, "jai_faust schema --json") {
		t.Fatalf("text output must carry the schema-skew hint, got %q", text)
	}
}

// TestValidateValidManifestUnchanged (S1.3): a valid manifest still exits 0
// with the same success envelope — the new surface changes no success path.
func TestValidateValidManifestUnchanged(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)
	t.Chdir(repo)

	code, stdout := runCLI(t, "validate", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", code, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if env["ok"] != true || env["error"] != nil {
		t.Fatalf("valid manifest success envelope changed: %s", stdout)
	}
}

// TestValidateSyntaxErrorKeepsDecodeErrorWithoutHint (S1.3): a genuine YAML
// syntax error keeps decode_error, exit 2, and does NOT get the skew hint —
// the hint names unknown-field rejections only, never a wrong manifest.
func TestValidateSyntaxErrorKeepsDecodeErrorWithoutHint(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, "version: 1\nname: [demo\n")
	t.Chdir(repo)

	code, stdout := runCLI(t, "validate", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", code, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	errObj, ok := env["error"].(map[string]any)
	if !ok {
		t.Fatalf("envelope must carry an error object: %s", stdout)
	}
	if hint, present := errObj["hint"]; present && hint != nil && hint != "" {
		t.Fatalf("a syntax error must not carry the skew hint, got %v", hint)
	}
	violations, ok := errObj["violations"].([]any)
	if !ok || len(violations) == 0 {
		t.Fatalf("violations missing: %s", stdout)
	}
	foundDecode := false
	for _, v := range violations {
		vm, _ := v.(map[string]any)
		if vm["code"] == "decode_error" {
			foundDecode = true
		}
	}
	if !foundDecode {
		t.Fatalf("a genuine syntax error must keep decode_error: %s", stdout)
	}
}
