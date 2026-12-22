package cli

// Budgets re-read hardening tests (mirrors the R1-003 hooks fix applied to
// nearestManifestHooks): the nearest-manifest budgets re-read of `session`
// is fail-closed — an unreadable or invalid manifest on the re-read is
// config_invalid (2), never a silent nil that omits the additive budgets key
// with no warning — while the additive absence floor is kept for a genuinely
// budget-free manifest.
//
// Every test keeps its state in t.TempDir() through hermeticCLI, so the
// machine config and the grants file never touch the real home directory.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNearestManifestBudgetsFailsClosed(t *testing.T) {
	hermeticCLI(t)
	f := flags{JSON: true}

	// (a) I/O failure: the manifest cannot be read. config_invalid (2), and
	// the failure must not claim a manifest violation — never a silent nil.
	var stdout strings.Builder
	missing := filepath.Join(t.TempDir(), "no-such-dir", "jai_faust.yml")
	budgets, code := nearestManifestBudgets(f, missing, &stdout)
	if code != 2 {
		t.Fatalf("unreadable manifest: code = %d, want 2 (config_invalid)", code)
	}
	if budgets != nil {
		t.Fatalf("unreadable manifest must not yield a budgets face: %v", budgets)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout.String()), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code = %v, want config_invalid: %s", errObj, stdout.String())
	}
	next, _ := doc["next"].([]any)
	if len(next) != 1 {
		t.Fatalf("next = %v, want one entry", doc["next"])
	}
	entry, _ := next[0].(map[string]any)
	desc, _ := entry["description"].(string)
	if strings.Contains(desc, "violation") {
		t.Fatalf("an I/O failure must not be reported as a manifest violation: %q", desc)
	}

	// (b) A manifest that decodes with issues (an unknown budgets member):
	// config_invalid (2) carrying the violation text — never a silent
	// omission of the additive key.
	badPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	bad := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
budgets:
  max_tokenss: 200
`
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	budgets, code = nearestManifestBudgets(f, badPath, &stdout)
	if code != 2 {
		t.Fatalf("invalid budgets manifest: code = %d, want 2 (config_invalid)", code)
	}
	if budgets != nil {
		t.Fatalf("invalid budgets manifest must not yield a budgets face: %v", budgets)
	}
	if err := json.Unmarshal([]byte(stdout.String()), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
	next, _ = doc["next"].([]any)
	if len(next) != 1 {
		t.Fatalf("next = %v, want one entry", doc["next"])
	}
	entry, _ = next[0].(map[string]any)
	desc, _ = entry["description"].(string)
	if !strings.Contains(desc, "violation") {
		t.Fatalf("a manifest violation must carry the violation text: %q", desc)
	}

	// (c) The absence floor: a valid manifest with no budgets group yields
	// nil (the additive key is omitted), exit 0 — byte-identical to before
	// the group existed.
	noBudgetsPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	noBudgets := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`
	if err := os.WriteFile(noBudgetsPath, []byte(noBudgets), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	budgets, code = nearestManifestBudgets(f, noBudgetsPath, &stdout)
	if code != 0 {
		t.Fatalf("budget-free manifest: code = %d, want 0 (stdout: %s)", code, stdout.String())
	}
	if budgets != nil {
		t.Fatalf("budget-free manifest must yield nil (the key is absent, not empty): %v", budgets)
	}

	// (d) A valid manifest with declared budgets yields the declared face,
	// exit 0 — only the declared members ride.
	withBudgetsPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	withBudgets := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
budgets:
  max_tokens: 100000
  max_commands: 50
`
	if err := os.WriteFile(withBudgetsPath, []byte(withBudgets), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	budgets, code = nearestManifestBudgets(f, withBudgetsPath, &stdout)
	if code != 0 {
		t.Fatalf("declared budgets manifest: code = %d, want 0 (stdout: %s)", code, stdout.String())
	}
	if budgets == nil || budgets.MaxTokens == nil || *budgets.MaxTokens != 100000 ||
		budgets.MaxCommands == nil || *budgets.MaxCommands != 50 {
		t.Fatalf("declared budgets manifest must yield the declared members: %+v", budgets)
	}
	if budgets.MaxWallSeconds != nil || budgets.MaxWritesBytes != nil {
		t.Fatalf("absent members must stay nil (omitted, unlimited): %+v", budgets)
	}
}
