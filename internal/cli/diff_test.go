package cli

// Behavior-level tests of `jai_faust diff check` (T5 of the agent-toolbox
// batch, S1-S3): the read-only judgment of the working-tree diff against
// the contract — deny_paths, boundaries.deny_classes (expanded to their
// documented globs, plus any configured core.hooksPath),
// boundaries.protected_paths, and lifecycle script keys in changed
// package.json/deno.json files read statically. Pinned here through the
// public interface (Main): exit codes from the existing six (0 clean,
// 1 usage, 2 invalid manifest, 3 not a git repository, 5 violations),
// the faust/v1 envelope shape on every path, determinism, and the
// invariant that nothing in the repository is ever executed.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const diffTestManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - secrets/**
`

const diffTestClassManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_classes:
    - ci_workflows
    - git_hooks
`

const diffTestProtectedManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  protected_paths:
    - generated/**
`

// ---- git helpers (same shape as the attribution tests use) ----------------

func diffGitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func diffGitCommit(t *testing.T, dir, msg string) {
	t.Helper()
	diffGitRun(t, dir, "add", "-A")
	diffGitRun(t, dir, "-c", "user.name=jai_faust", "-c", "user.email=jai_faust@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", msg)
}

// diffRepo builds a committed git repository carrying the given jai_faust.yml
// (hermetic: HOME and the config dir are already isolated by hermeticCLI).
func diffRepo(t *testing.T, manifestYAML string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	diffGitRun(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	diffGitCommit(t, dir, "initial")
	return dir
}

func diffWrite(t *testing.T, dir, rel, content string) {
	t.Helper()
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---- clean tree -----------------------------------------------------------

func TestDiffCheckCleanTree(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	diffWrite(t, repo, "src.txt", "ok\n")
	diffGitCommit(t, repo, "add src")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (clean)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["command"] != "diff check" || doc["ok"] != true {
		t.Fatalf("envelope wrong: %v", doc)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	changed, _ := data["changed"].([]any)
	if len(changed) != 0 {
		t.Fatalf("clean tree must report no changed paths: %v", data["changed"])
	}
}

// ---- denied paths in the real diff ----------------------------------------

func TestDiffCheckDeniedTrackedModification(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	diffWrite(t, repo, "secrets/key.pem", "old\n")
	diffGitCommit(t, repo, "add secret")
	diffWrite(t, repo, "secrets/key.pem", "new\n") // tracked modification

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (denied modification)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "diff_violations" {
		t.Fatalf("error wrong: %v", doc["error"])
	}
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "deny_path" && vm["rule"] == "deny_paths[0]" &&
			vm["boundary"] == "boundaries.deny_paths[0]" && vm["input"] == "secrets/key.pem" {
			found = true
			if reason, _ := vm["reason"].(string); !strings.Contains(reason, "denied") {
				t.Fatalf("violation must carry the failure-as-instruction reason: %v", vm)
			}
		}
	}
	if !found {
		t.Fatalf("no deny_paths violation for the changed path: %v", vs)
	}
}

func TestDiffCheckUntrackedDeniedPath(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	diffWrite(t, repo, "secrets/new.txt", "untracked\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (untracked denied)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	data, _ := doc["data"].(map[string]any)
	changed, _ := data["changed"].([]any)
	if len(changed) != 1 || changed[0] != "secrets/new.txt" {
		t.Fatalf("changed paths wrong: %v", data["changed"])
	}
}

func TestDiffCheckUntrackedBenignPath(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	diffWrite(t, repo, "notes.txt", "hello\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (benign untracked)", stdout)
}

// ---- empty/nil deny_paths parity (R3-diff-empty-deny-paths-parity) --------
//
// runDiffCheck calls guard.CheckPaths unconditionally after
// guard.RulesFromBoundaries: the nil-safety assumption is that a manifest
// with nil boundaries and one with an empty deny_paths list both yield zero
// deny rules and therefore zero diff violations. Pinned here through the
// public interface, with a matching deny_path case proving the check is not
// vacuous.

const diffTestNoBoundariesManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

const diffTestEmptyDenyPathsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths: []
`

func TestDiffCheckNilBoundariesZeroViolations(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestNoBoundariesManifest)
	// A path that would violate secrets/** if the pattern were declared:
	// with nil boundaries the unconditional CheckPaths must report nothing.
	diffWrite(t, repo, "secrets/key.pem", "untracked\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (nil boundaries yield zero deny rules)\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (nil boundaries)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	changed, _ := data["changed"].([]any)
	if len(changed) != 1 || changed[0] != "secrets/key.pem" {
		t.Fatalf("changed paths wrong: %v", data["changed"])
	}
	if vs := data["violations"]; vs != nil {
		t.Fatalf("nil boundaries must produce zero violations: %v", vs)
	}
}

func TestDiffCheckEmptyDenyPathsZeroViolations(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestEmptyDenyPathsManifest)
	diffWrite(t, repo, "secrets/key.pem", "untracked\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (an empty deny_paths list yields zero deny rules)\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (empty deny_paths)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	changed, _ := data["changed"].([]any)
	if len(changed) != 1 || changed[0] != "secrets/key.pem" {
		t.Fatalf("changed paths wrong: %v", data["changed"])
	}
	if vs := data["violations"]; vs != nil {
		t.Fatalf("empty deny_paths must produce zero violations: %v", vs)
	}
}

func TestDiffCheckMatchingDenyPathStillViolates(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest) // deny_paths: secrets/**
	diffWrite(t, repo, "secrets/key.pem", "untracked\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (a matching deny_path must still be judged)\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (matching deny_path)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "deny_path" && vm["rule"] == "deny_paths[0]" &&
			vm["boundary"] == "boundaries.deny_paths[0]" && vm["input"] == "secrets/key.pem" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no deny_paths violation for the changed path: %v", vs)
	}
}

// ---- boundary classes ------------------------------------------------------

func TestDiffCheckClassDenial(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestClassManifest)
	diffWrite(t, repo, ".github/workflows/ci.yml", "jobs: {}\n") // untracked, in ci_workflows

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (class denial)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "deny_class" && vm["rule"] == "deny_classes[0]" &&
			vm["boundary"] == "boundaries.deny_classes[0]" &&
			vm["pattern"] == ".github/workflows/**" && vm["input"] == ".github/workflows/ci.yml" {
			found = true
			if reason, _ := vm["reason"].(string); !strings.Contains(reason, "ci_workflows") {
				t.Fatalf("class violation reason must name the class: %v", vm)
			}
		}
	}
	if !found {
		t.Fatalf("no deny_classes violation for the CI workflow path: %v", vs)
	}
}

func TestDiffCheckClassDenialConfiguredHooksPath(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestClassManifest)
	diffGitRun(t, repo, "config", "core.hooksPath", "scripts/hooks")
	diffWrite(t, repo, "scripts/hooks/pre-commit", "#!/bin/sh\nexit 0\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the configured hooksPath is git_hooks)\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (hooksPath class)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	data, _ := doc["data"].(map[string]any)
	if hp, _ := data["hooks_path"].(string); hp != "scripts/hooks" {
		t.Fatalf("data.hooks_path = %v, want scripts/hooks", data["hooks_path"])
	}
	errObj, _ := doc["error"].(map[string]any)
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "deny_class" && vm["rule"] == "deny_classes[1]" &&
			vm["pattern"] == "scripts/hooks/**" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no git_hooks violation under the configured hooksPath: %v", vs)
	}
}

// ---- protected/generated paths ---------------------------------------------

func TestDiffCheckProtectedPath(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestProtectedManifest)
	diffWrite(t, repo, "generated/api.go", "package generated\n")
	diffGitCommit(t, repo, "add generated")
	diffWrite(t, repo, "generated/api.go", "package generated // edited\n")

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (protected path)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "protected_path" && vm["rule"] == "protected_paths[0]" &&
			vm["boundary"] == "boundaries.protected_paths[0]" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no protected_paths violation: %v", vs)
	}
}

// ---- lifecycle script keys --------------------------------------------------

const lifecycleBasePackageJSON = `{
  "name": "demo",
  "version": "1.0.0",
  "scripts": {
    "build": "go build ./..."
  }
}`

func TestDiffCheckLifecycleKeyIntroduced(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	diffWrite(t, repo, "package.json", lifecycleBasePackageJSON)
	diffGitCommit(t, repo, "add package.json")

	sentinel := filepath.Join(repo, "sentinel-lifecycle")
	modified := strings.Replace(lifecycleBasePackageJSON,
		`"build": "go build ./..."`,
		`"build": "go build ./...",
    "postinstall": "touch `+sentinel+`"`, 1)
	diffWrite(t, repo, "package.json", modified)

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (lifecycle key)", stdout)
	var doc map[string]any
	json.Unmarshal([]byte(stdout), &doc)
	errObj, _ := doc["error"].(map[string]any)
	vs, _ := errObj["violations"].([]any)
	found := false
	for _, v := range vs {
		vm, _ := v.(map[string]any)
		if vm["code"] == "lifecycle_script" && vm["pattern"] == "postinstall" &&
			vm["input"] == "package.json" &&
			vm["boundary"] == "package.json#scripts.postinstall" {
			found = true
			if reason, _ := vm["reason"].(string); !strings.Contains(reason, "postinstall") {
				t.Fatalf("lifecycle violation reason must name the key: %v", vm)
			}
		}
	}
	if !found {
		t.Fatalf("no lifecycle_script violation naming postinstall: %v", vs)
	}
	// The lifecycle command must NEVER have run: the sentinel is absent.
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("diff check executed a lifecycle script: the sentinel exists")
	}
}

func TestDiffCheckLifecycleKeyPreservedNotAFlag(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	withKey := strings.Replace(lifecycleBasePackageJSON,
		`"build": "go build ./..."`,
		`"build": "go build ./...",
    "postinstall": "echo hi"`, 1)
	diffWrite(t, repo, "package.json", withKey)
	diffGitCommit(t, repo, "add package.json with lifecycle key")

	// Only the version changes: the lifecycle key is present in base and
	// unchanged, so it is not introduced or modified.
	modified := strings.Replace(withKey, `"1.0.0"`, `"1.0.1"`, 1)
	diffWrite(t, repo, "package.json", modified)

	code, stdout := runCLI(t, "diff", "check", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (an unchanged lifecycle key is not a change to it)\nstdout:\n%s", code, stdout)
	}
}

// ---- execution-free ---------------------------------------------------------

func TestDiffCheckExecutesNothing(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	sentinel := filepath.Join(repo, "sentinel-make")
	// A committed Makefile whose recipe would touch a sentinel; the change
	// makes jai_faust judge it (lifecycle_scripts is not declared here, but the
	// path is still judged) and nothing may run.
	diffWrite(t, repo, "Makefile", "all:\n\techo base\n")
	diffGitCommit(t, repo, "add Makefile")
	diffWrite(t, repo, "Makefile", "all:\n\ttouch "+sentinel+"\n")

	code, _ := runCLI(t, "diff", "check", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (no boundaries declared over Makefile)", code)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("diff check executed repository code: the sentinel exists")
	}
}

// ---- exit codes and shapes --------------------------------------------------

func TestDiffCheckNotAGitRepo(t *testing.T) {
	hermeticCLI(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(diffTestManifest), 0o644); err != nil {
		t.Fatal(err)
	}

	code, stdout := runCLI(t, "diff", "check", "--json", dir)
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (not a git repository)\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "diff check (not a repo)", stdout)
}

func TestDiffCheckInvalidManifest(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, "version: 1\nname: demo\nshort: demo\npath: \".\"\n")

	code, _ := runCLI(t, "diff", "check", "--json", repo)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (invalid manifest)", code)
	}
}

func TestDiffCheckUsage(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	for _, args := range [][]string{
		{"diff"},
		{"diff", "bogus"},
		{"diff", "check", repo, "extra"},
	} {
		code, _ := runCLI(t, args...)
		if code != 1 {
			t.Fatalf("%v: exit = %d, want 1 (usage)", args, code)
		}
	}
}

func TestDiffCheckTextMode(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)

	code, stdout := runCLI(t, "diff", "check", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if strings.Contains(stdout, `"schema"`) {
		t.Fatalf("text mode must not emit JSON: %s", stdout)
	}
	if !strings.Contains(stdout, "OK") {
		t.Fatalf("text output must say OK: %s", stdout)
	}

	diffWrite(t, repo, "secrets/x.txt", "x\n")
	code, stdout = runCLI(t, "diff", "check", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "deny_paths[0]") {
		t.Fatalf("text mode must carry the rule id: %s", stdout)
	}
}

// TestDiffCheckDeterministic pins: two invocations against the same tree are
// byte-identical (exit, stdout, stderr) and write nothing.
func TestDiffCheckDeterministic(t *testing.T) {
	hermeticCLI(t)
	repo := diffRepo(t, diffTestManifest)
	diffWrite(t, repo, "secrets/a.txt", "a\n")
	diffWrite(t, repo, "secrets/b.txt", "b\n")
	diffWrite(t, repo, "notes.txt", "n\n")

	c1, o1, e1 := runCLIFull(t, "diff", "check", "--json", repo)
	c2, o2, e2 := runCLIFull(t, "diff", "check", "--json", repo)
	if c1 != c2 || o1 != o2 || e1 != e2 {
		t.Fatalf("diff check not identical on repeat:\n%+v\n%+v",
			runResult3{c1, o1, e1}, runResult3{c2, o2, e2})
	}
	if c1 != 5 {
		t.Fatalf("exit = %d, want 5", c1)
	}
}
