package cli

// Negative-side pins for the schema-skew surface (T6, verifier advisory on
// T1/5551bdf): the two claims that rested on code comments only, now pinned
// as tests. Test-only work — no production code changes.
//
// Contract 1 (TestVocabularyViolationCarriesNoSkewHint): the skew hint is
// attached ONLY to `unknown_field` rejections — manifest fields this binary
// does not know. A documented-vocabulary violation (e.g. a `deny_classes` id
// outside the documented class set, reported as `unknown_class`) is a wrong
// manifest, not a binary-vs-manifest skew: validate --json still exits 2 with
// error.code config_invalid, but error.hint stays empty.
//
// Contract 2 (TestSkewHintGenerationMatchesServedSchema): end to end through
// the CLI, the hint on a skew fixture names the exact `contract_generation`
// value that the same binary serves via `jai_faust schema --json` — the two
// surfaces read the one computed identifier, so they can never disagree.

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestVocabularyViolationCarriesNoSkewHint(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_classes: [not_a_real_class]
`)
	t.Chdir(repo)
	code, stdout := runCLI(t, "validate", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2", code)
	}
	var env struct {
		Error struct {
			Code       string `json:"code"`
			Hint       string `json:"hint"`
			Violations []struct {
				Code string `json:"code"`
			} `json:"violations"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout not JSON: %v", err)
	}
	if env.Error.Code != "config_invalid" {
		t.Fatalf("error.code = %q, want config_invalid (exit 2 unchanged)", env.Error.Code)
	}
	foundUnknownClass := false
	for _, v := range env.Error.Violations {
		if v.Code == "unknown_class" {
			foundUnknownClass = true
		}
	}
	if !foundUnknownClass {
		t.Fatalf("fixture must report unknown_class, got %+v", env.Error.Violations)
	}
	if env.Error.Hint != "" {
		t.Fatalf("a vocabulary violation must not carry the skew hint, got %q", env.Error.Hint)
	}
}

func TestSkewHintGenerationMatchesServedSchema(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, skewManifest)
	t.Chdir(repo)
	_, skewOut := runCLI(t, "validate", "--json")
	_, schemaOut := runCLI(t, "schema", "--json")
	var skew struct {
		Error struct {
			Hint string `json:"hint"`
		} `json:"error"`
	}
	var schema struct {
		Data struct {
			ContractGeneration string `json:"contract_generation"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(skewOut), &skew); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(schemaOut), &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Data.ContractGeneration == "" {
		t.Fatal("served schema carries no contract_generation")
	}
	if !strings.Contains(skew.Error.Hint, schema.Data.ContractGeneration) {
		t.Fatalf("hint %q does not name the served contract_generation %q",
			skew.Error.Hint, schema.Data.ContractGeneration)
	}
}
