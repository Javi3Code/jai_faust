package main

// T78 (S39-S46): setup.validation_commands is a gated capability.
//
// The declared setup command set resolves as the capability `setup/validation`
// (fingerprint over the complete document, existing grant path). Without a
// matching grant `faust up` fails closed BEFORE any effect: exit 5, no service
// started, no pidfile, no command executed. With the grant the current
// behaviour is unchanged. `--dry-run` stays pure inspection: it prints the
// declared commands, executes nothing, starts nothing, exit 0. Changing any
// declared command changes the fingerprint and re-requires a grant without
// replacing the existing one.
//
// Hermetic like the rest of the runtime tests: own HOME/config/state dirs,
// disposable repo fixtures, side effects observed through files the test
// created outside the repo.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// grantAllRe matches the literal command `faust grant --all` followed by a
// word boundary, so it does not fire on `faust grant --allow <cap>`.
var grantAllRe = regexp.MustCompile(`grant --all(\s|$)`)

// setupNoSvcManifest builds a manifest that declares ONLY setup validation
// commands, so the setup gate is the only grant the run can be refused by.
func setupNoSvcManifest(marker string) string {
	return `version: 1
name: demo
short: demo
purpose: setup validation grant test (no services).
path: "."
setup:
  validation_commands:
    - "touch ` + marker + `"
`
}

// ---- S42/S40: without a grant, up exits 5 and nothing happens -------------

func TestUpSetupValidationWithoutGrantExit5NoEffect(t *testing.T) {
	bin := faustBin(t)
	side := t.TempDir()
	marker := filepath.Join(side, "ran.txt")
	repo := fixtureRepo(t, setupNoSvcManifest(marker))
	env := runtimeEnv(t) // no grants at all

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 5 {
		t.Fatalf("up exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not one JSON document: %q", r.stdout)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatal(err)
	}
	if envDoc["ok"] != false {
		t.Fatalf("ok must be false: %v", envDoc["ok"])
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error must be capability_not_granted: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "setup/validation") {
		t.Fatalf("message must name the capability setup/validation: %q", msg)
	}
	if !strings.Contains(msg, "faust grant --allow setup/validation") {
		t.Fatalf("message must name the narrow grant command: %q", msg)
	}
	// The refusal never names `faust grant --all` as the command to run. A
	// plain substring check cannot be used: "--all" is a prefix of "--allow",
	// so the check needs the command followed by a boundary.
	if grantAllRe.MatchString(msg) {
		t.Fatalf("message must never name faust grant --all: %q", msg)
	}
	details, _ := errObj["details"].(map[string]any)
	fp, _ := details["fingerprint"].(string)
	if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Fatalf("details.fingerprint must be sha256:<64 hex>, got %q", fp)
	}
	// S27.3: the full fingerprint lives only in details.fingerprint.
	if strings.Contains(msg, strings.TrimPrefix(fp, "sha256:")) {
		t.Fatalf("message must not carry the full fingerprint: %q", msg)
	}
	// No effect: no command executed, no pidfile.
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("denied up must not execute the declared command (marker exists)")
	}
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("denied up must write no pidfiles, got %v", got)
	}
}

// ---- S42: the gate fires before the FIRST service starts ------------------

func TestUpSetupValidationCheckedBeforeFirstServiceStarts(t *testing.T) {
	bin := faustBin(t)
	side := t.TempDir()
	marker := filepath.Join(side, "ran.txt")
	manifest := runtimeManifest + `setup:
  validation_commands:
    - "touch ` + marker + `"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	// Grant the service only; the setup set stays ungranted.
	g := runIn(t, bin, repo, env, "grant", "--allow", "services/greeter", "--json")
	if g.exit != 0 {
		t.Fatalf("grant services/greeter exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 5 {
		t.Fatalf("up exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error must be capability_not_granted: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "setup/validation") {
		t.Fatalf("message must name setup/validation: %q", msg)
	}
	// Fail-closed before any effect: the granted service did NOT start.
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("a denied up must start no service and write no pidfile, got %v", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("denied up must not execute the declared command (marker exists)")
	}
}

// ---- S44: with the narrow grant, the commands run and up succeeds ---------

func TestUpSetupValidationWithNarrowGrantRunsCommands(t *testing.T) {
	bin := faustBin(t)
	side := t.TempDir()
	marker := filepath.Join(side, "ran.txt")
	repo := fixtureRepo(t, setupNoSvcManifest(marker))
	env := runtimeEnv(t)

	g := runIn(t, bin, repo, env, "grant", "--allow", "setup/validation", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow setup/validation exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 0 {
		t.Fatalf("up exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	cmds, _ := data["setup_commands"].([]any)
	if len(cmds) != 1 || cmds[0] != "touch "+marker {
		t.Fatalf("setup_commands = %v, want the declared command", data["setup_commands"])
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("granted up must execute the declared command: %v", err)
	}
}

// ---- S44: drift — one byte of a declared command re-requires a grant ------

func TestUpSetupValidationDriftRequiresNewGrant(t *testing.T) {
	bin := faustBin(t)
	side := t.TempDir()
	markerA := filepath.Join(side, "a.txt")
	markerB := filepath.Join(side, "b.txt")
	repo := fixtureRepo(t, setupNoSvcManifest(markerA))
	env := runtimeEnv(t)

	g := runIn(t, bin, repo, env, "grant", "--allow", "setup/validation", "--json")
	if g.exit != 0 {
		t.Fatalf("grant exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	// Capture the granted fingerprint from the refusal-free path: ask suite
	// plan for it (additive row) instead of recomputing it.
	plan := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if plan.exit != 0 {
		t.Fatalf("suite plan exit = %d (stdout: %q)", plan.exit, plan.stdout)
	}
	fpA := capabilityFingerprint(t, plan.stdout, "setup/validation")
	if fpA == "" {
		t.Fatalf("suite plan must carry a setup/validation fingerprint")
	}

	// One byte of the declared set changes: the grant no longer matches.
	drifted := strings.Replace(setupNoSvcManifest(markerA), "touch "+markerA, "touch "+markerB, 1)
	if err := os.WriteFile(filepath.Join(repo, "faust.yml"), []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "up", "--all", "--json")
	if r.exit != 5 {
		t.Fatalf("up after drift exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error must be capability_not_granted: %v", envDoc["error"])
	}
	details, _ := errObj["details"].(map[string]any)
	fpB, _ := details["fingerprint"].(string)
	if fpB == fpA || fpB == "" {
		t.Fatalf("drift must produce a new fingerprint (old %q, new %q)", fpA, fpB)
	}
	if _, err := os.Stat(markerB); err == nil {
		t.Fatalf("drifted up must not execute the new command (marker b exists)")
	}
	// The existing grant is not replaced: it is still listed.
	l := runIn(t, bin, repo, env, "grant", "--list", "--json")
	if l.exit != 0 {
		t.Fatalf("grant --list exit = %d (stdout: %q)", l.exit, l.stdout)
	}
	var listDoc map[string]any
	json.Unmarshal([]byte(l.stdout), &listDoc)
	data, _ := listDoc["data"].(map[string]any)
	grants, _ := data["grants"].([]any)
	found := false
	for _, gr := range grants {
		gm, _ := gr.(map[string]any)
		if gm["fingerprint"] == fpA {
			found = true
		}
	}
	if !found {
		t.Fatalf("drift must not replace the existing grant: %v", data["grants"])
	}
}

// ---- S43: dry-run without a grant is pure inspection ----------------------

func TestUpDryRunSetupValidationWithoutGrantExit0(t *testing.T) {
	bin := faustBin(t)
	side := t.TempDir()
	marker := filepath.Join(side, "ran.txt")
	repo := fixtureRepo(t, setupNoSvcManifest(marker))
	env := runtimeEnv(t) // no grants at all

	r := runIn(t, bin, repo, env, "up", "--all", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run up exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["dry_run"] != true {
		t.Fatalf("data.dry_run must be true: %v", data)
	}
	cmds, _ := data["setup_commands"].([]any)
	if len(cmds) != 1 || cmds[0] != "touch "+marker {
		t.Fatalf("dry-run must print the declared commands, got %v", data["setup_commands"])
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatalf("dry-run must execute nothing (marker exists)")
	}
	if got := pidFiles(t, env); len(got) != 0 {
		t.Fatalf("dry-run must start nothing and write no pidfiles, got %v", got)
	}
}

// ---- S45: additive suite plan row -----------------------------------------

func TestSuitePlanAdditiveSetupValidationRow(t *testing.T) {
	bin := faustBin(t)
	side := t.TempDir()
	marker := filepath.Join(side, "ran.txt")
	repo := fixtureRepo(t, runtimeManifest+`setup:
  validation_commands:
    - "touch ` + marker + `"
`)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("suite plan exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	found := false
	for _, c := range caps {
		cm, _ := c.(map[string]any)
		if cm["id"] == "setup/validation" {
			found = true
			if cm["state"] != "added" {
				t.Fatalf("setup/validation row state = %v, want added on an untouched repo", cm["state"])
			}
		}
	}
	if !found {
		t.Fatalf("suite plan must carry a setup/validation row when the manifest declares them: %v", data["capabilities"])
	}

	// Text mode: the additive line.
	rt := runIn(t, bin, repo, env, "suite", "plan")
	if rt.exit != 0 {
		t.Fatalf("suite plan text exit = %d", rt.exit)
	}
	if !strings.Contains(rt.stdout, "+ setup/validation") {
		t.Fatalf("suite plan text must print the setup/validation row: %q", rt.stdout)
	}
}

func TestSuitePlanNoSetupRowWhenAbsent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, runtimeManifest) // no setup section
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("suite plan exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	if strings.Contains(r.stdout, "setup/validation") {
		t.Fatalf("the row is additive: a manifest without setup must not gain one: %q", r.stdout)
	}
}

// capabilityFingerprint extracts a capability fingerprint from a suite plan
// JSON document.
func capabilityFingerprint(t *testing.T, stdout, id string) string {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	caps, _ := data["capabilities"].([]any)
	for _, c := range caps {
		cm, _ := c.(map[string]any)
		if cm["id"] == id {
			fp, _ := cm["fingerprint"].(string)
			return fp
		}
	}
	return ""
}