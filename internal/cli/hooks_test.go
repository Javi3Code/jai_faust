package cli

// Hooks CLI hardening tests (T2 native review, R1-003/R1-004): the
// nearest-manifest hooks re-read of `session` is fail-closed — an unreadable
// or invalid manifest on the re-read is config_invalid (2), never a silent
// nil that omits the additive hooks key with no warning — while the additive
// absence floor is kept for a genuinely hook-free manifest. And a
// hook.GenerateDeclared fault is classified config_invalid (2), never usage
// (1): the CLI only feeds the generator entries decoded from a validated
// manifest, so an unknown hook name/form is a fail-closed internal condition.
//
// Every test keeps its state in t.TempDir() through hermeticCLI, so the
// machine config and the grants file never touch the real home directory.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---- R1-003: the nearest-manifest hooks re-read is fail-closed ---------------

func TestNearestManifestHooksFailsClosed(t *testing.T) {
	hermeticCLI(t)
	f := flags{JSON: true}

	// (a) I/O failure: the manifest cannot be read. config_invalid (2), and
	// the failure must not claim a manifest violation — never a silent nil.
	var stdout strings.Builder
	missing := filepath.Join(t.TempDir(), "no-such-dir", "jai_faust.yml")
	hooks, code := nearestManifestHooks(f, missing, &stdout)
	if code != 2 {
		t.Fatalf("unreadable manifest: code = %d, want 2 (config_invalid)", code)
	}
	if hooks != nil {
		t.Fatalf("unreadable manifest must not yield a hooks face: %v", hooks)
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

	// (b) A manifest that decodes with issues: config_invalid (2) carrying
	// the violation text — never a silent omission of the additive key.
	badPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	bad := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
hooks:
  bogus: x
`
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	hooks, code = nearestManifestHooks(f, badPath, &stdout)
	if code != 2 {
		t.Fatalf("invalid manifest: code = %d, want 2 (config_invalid)", code)
	}
	if hooks != nil {
		t.Fatalf("invalid manifest must not yield a hooks face: %v", hooks)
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

	// (c) The absence floor: a valid manifest with no hooks yields nil (the
	// additive key is omitted), exit 0 — byte-identical to before the
	// surface existed.
	noHooksPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	noHooks := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`
	if err := os.WriteFile(noHooksPath, []byte(noHooks), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	hooks, code = nearestManifestHooks(f, noHooksPath, &stdout)
	if code != 0 {
		t.Fatalf("hook-free manifest: code = %d, want 0 (stdout: %s)", code, stdout.String())
	}
	if hooks != nil {
		t.Fatalf("hook-free manifest must yield nil (the key is absent, not empty): %v", hooks)
	}

	// (d) A valid manifest with hooks yields the declared face, exit 0.
	withHooksPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	withHooks := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
hooks:
  pre_commit: scripts/hooks/pre-commit.sh
`
	if err := os.WriteFile(withHooksPath, []byte(withHooks), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	hooks, code = nearestManifestHooks(f, withHooksPath, &stdout)
	if code != 0 {
		t.Fatalf("declared manifest: code = %d, want 0 (stdout: %s)", code, stdout.String())
	}
	if hooks == nil || hooks.PreCommit == nil ||
		hooks.PreCommit.Form != "path" || hooks.PreCommit.Value != "scripts/hooks/pre-commit.sh" {
		t.Fatalf("declared manifest must yield the hooks face: %+v", hooks)
	}
}

// ---- R1-004: a generator fault is config_invalid (2), never usage (1) ---------

func TestHooksGeneratorFailureIsConfigInvalid(t *testing.T) {
	hermeticCLI(t)
	fault := errors.New(`unknown declared hook "bogus": must be pre_commit, pre_push, ci`)

	// JSON: the fault is a config_invalid envelope carrying the generator's
	// error text — never a usage error.
	var stdout strings.Builder
	code := hooksGeneratorFailure(flags{JSON: true}, fault, &stdout)
	if code != 2 {
		t.Fatalf("generator fault: code = %d, want 2 (config_invalid)", code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout.String()), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code = %v, want config_invalid (not usage): %s", errObj, stdout.String())
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, fault.Error()) {
		t.Fatalf("error message must carry the generator fault: %q", msg)
	}

	// Text mode: the fault line, exit 2.
	stdout.Reset()
	code = hooksGeneratorFailure(flags{}, fault, &stdout)
	if code != 2 {
		t.Fatalf("generator fault (text): code = %d, want 2 (config_invalid)", code)
	}
	if !strings.Contains(stdout.String(), fault.Error()) {
		t.Fatalf("text mode must carry the generator fault: %q", stdout.String())
	}
}
