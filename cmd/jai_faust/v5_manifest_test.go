package main

// v5 provisioning manifest tests (W1 of odd/tasks/faust-v5-provisioning.md,
// S1-S5): the prompts[] and jobs[] declarations — strict decode, the stable
// validation codes (prompt_id_dup, invalid_prompt_when, job_id_dup,
// invalid_job_when, job_depends_unknown, job_dep_cycle), the ${VAR}
// whitelist on the new string fields, the canonical encoding order (W2
// fingerprints the canonical JSON, so the order is part of the contract),
// and the registry_signature invalidation rule (D5: any edit to prompts or
// jobs invalidates a signed manifest, fail-closed exit 2).
//
// A manifest without prompts or jobs must stay byte-identical on every read:
// the sections are additive within version 1.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const v5BaseManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
`

const v5PromptsManifest = v5BaseManifest + `prompts:
  - id: deploy-help
    triggers:
      - deploy
    when: task_match
    text: Check the deploy runbook before touching production.
  - id: always-rules
    triggers:
      - anything
    when: always
    text: Follow the repo contract.
`

const v5JobsManifest = v5BaseManifest + `jobs:
  - id: lint
    cmd: golangci-lint run
  - id: test
    cmd: go test ./...
    cwd: backend
    env:
      MODE: test
    depends_on:
      - lint
    when: check_failed
`

// v5SignDoc is the independent contract implementation used only to build
// fixtures: strip top-level registry_signature lines, sha256, lowercase hex
// (the documented canonicalization, SPEC §3.3 registry_signature).
func v5SignDoc(t *testing.T, doc string) string {
	t.Helper()
	var kept []string
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "registry_signature:") {
			continue
		}
		kept = append(kept, line)
	}
	sum := sha256.Sum256([]byte(strings.Join(kept, "\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// v5ViolationCodes extracts the violation codes of a failing --json envelope.
func v5ViolationCodes(t *testing.T, r runResult) []string {
	t.Helper()
	env := oneEnvelope(t, r)
	if env["data"] != nil {
		t.Fatalf("data must be null on failure: %v", env["data"])
	}
	errObj, _ := env["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	var codes []string
	for _, v := range violations {
		vm, _ := v.(map[string]any)
		code, _ := vm["code"].(string)
		codes = append(codes, code)
	}
	return codes
}

func v5HasCode(codes []string, want string) bool {
	for _, c := range codes {
		if c == want {
			return true
		}
	}
	return false
}

// ---- P1: prompts[] ---------------------------------------------------------

// TestV5PromptsValidExit0: a manifest declaring valid prompts decodes and
// validates clean, and the read surfaces accept it (show renders what it
// knows; prompts rendering is W3).
func TestV5PromptsValidExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, v5PromptsManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: OK\n")
	}
	rs := runFaust(t, bin, repo, "show", "--json")
	if rs.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", rs.exit, rs.stdout, rs.stderr)
	}
	if !strings.Contains(rs.stdout, `"schema":"faust/v1"`) && !strings.Contains(rs.stdout, `"schema": "faust/v1"`) {
		t.Fatalf("show --json is not one faust/v1 envelope: %q", rs.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestV5PromptsDuplicateIDExit2: prompt ids are unique within the section
// (the existing duplicate-name validation pattern): a duplicate is
// prompt_id_dup, exit 2, fail-closed at decode — and the rejected manifest
// stays byte-identical.
func TestV5PromptsDuplicateIDExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := v5BaseManifest + `prompts:
  - id: same
    triggers:
      - deploy
    when: task_match
    text: First.
  - id: same
    triggers:
      - ship
    when: always
    text: Second.
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "prompt_id_dup") {
		t.Fatalf("stdout = %q, want it to name prompt_id_dup", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 {
		t.Fatalf("validate --json exit = %d, want 2", rj.exit)
	}
	if !v5HasCode(v5ViolationCodes(t, rj), "prompt_id_dup") {
		t.Fatalf("violations = %v, want prompt_id_dup", v5ViolationCodes(t, rj))
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestV5PromptsMissingRequiredExit2: id, triggers, when and text are all
// required; a missing one is missing_field, exit 2, naming the exact field.
func TestV5PromptsMissingRequiredExit2(t *testing.T) {
	cases := []struct {
		name   string
		entry  string
		wantIn string
	}{
		{"missing id", "  - triggers:\n      - deploy\n    when: task_match\n    text: T.\n", "prompts[0].id"},
		{"missing triggers", "  - id: p\n    when: task_match\n    text: T.\n", "prompts[0].triggers"},
		{"empty trigger", "  - id: p\n    triggers:\n      - \"\"\n    when: task_match\n    text: T.\n", "triggers"},
		{"missing when", "  - id: p\n    triggers:\n      - deploy\n    text: T.\n", "prompts[0].when"},
		{"missing text", "  - id: p\n    triggers:\n      - deploy\n    when: task_match\n", "prompts[0].text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := faustBin(t)
			manifest := v5BaseManifest + "prompts:\n" + tc.entry
			repo := fixtureRepo(t, manifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, "validate")
			if r.exit != 2 {
				t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			if !strings.Contains(r.stdout, "missing_field") {
				t.Fatalf("stdout = %q, want missing_field", r.stdout)
			}
			if !strings.Contains(r.stdout, tc.wantIn) {
				t.Fatalf("stdout = %q, want it to name %q", r.stdout, tc.wantIn)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

// TestV5PromptsWhenEnumExit2: when is required and one of
// task_match|check_failed|always; an outside value is invalid_prompt_when,
// exit 2, fail-closed at decode. Every documented value validates.
func TestV5PromptsWhenEnumExit2(t *testing.T) {
	bin := faustBin(t)
	bad := v5BaseManifest + `prompts:
  - id: p
    triggers:
      - deploy
    when: sometimes
    text: T.
`
	repo := fixtureRepo(t, bad)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "invalid_prompt_when") {
		t.Fatalf("stdout = %q, want invalid_prompt_when", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !v5HasCode(v5ViolationCodes(t, rj), "invalid_prompt_when") {
		t.Fatalf("violations = %v, want invalid_prompt_when", v5ViolationCodes(t, rj))
	}
	assertSnapshotUnchanged(t, repo, before)

	for _, when := range []string{"task_match", "check_failed", "always"} {
		good := v5BaseManifest + "prompts:\n  - id: p\n    triggers:\n      - deploy\n    when: " + when + "\n    text: T.\n"
		repo := fixtureRepo(t, good)
		r := runFaust(t, bin, repo, "validate")
		if r.exit != 0 {
			t.Fatalf("when=%s: validate exit = %d, want 0 (stdout: %q stderr: %q)", when, r.exit, r.stdout, r.stderr)
		}
	}
}

// TestV5PromptsStrictDecodeExit2: the section is strict-decoded like the rest
// of the document — an unknown key inside a prompts entry is unknown_field,
// exit 2, and the rejected manifest stays byte-identical.
func TestV5PromptsStrictDecodeExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := v5BaseManifest + `prompts:
  - id: p
    triggers:
      - deploy
    when: task_match
    text: T.
    note: not a contract field
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout = %q, want unknown_field", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// runFaustWithConfig runs the binary with a machine config.yml written into
// the hermetic FAUST_CONFIG_DIR (hermeticEnv's own config directory), so the
// ${VAR} whitelist is the one under test.
func runFaustWithConfig(t *testing.T, bin, dir, configYaml string, args ...string) runResult {
	t.Helper()
	env := hermeticEnv(t)
	var cfgDir string
	for _, e := range env {
		if strings.HasPrefix(e, "FAUST_CONFIG_DIR=") {
			cfgDir = strings.TrimPrefix(e, "FAUST_CONFIG_DIR=")
		}
	}
	if cfgDir == "" {
		t.Fatal("hermeticEnv did not set FAUST_CONFIG_DIR")
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yml"), []byte(configYaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// TestV5PromptsVarWhitelistExit2: prompt text is subject to the ${VAR}
// whitelist (SPEC §3.4) like every other manifest string: a name outside the
// machine whitelist is env_var_invalid, exit 2; ${REPO_ROOT} is always
// allowed; a machine-extended whitelist admits its names.
func TestV5PromptsVarWhitelistExit2(t *testing.T) {
	bin := faustBin(t)

	bad := v5BaseManifest + "prompts:\n  - id: p\n    triggers:\n      - deploy\n    when: task_match\n    text: Use ${AWS_SECRET_ACCESS_KEY} to sign.\n"
	repo := fixtureRepo(t, bad)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("stdout = %q, want env_var_invalid", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)

	good := v5BaseManifest + "prompts:\n  - id: p\n    triggers:\n      - deploy\n    when: task_match\n    text: Read ${REPO_ROOT}/README.md first.\n"
	repo = fixtureRepo(t, good)
	r = runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("whitelisted ${REPO_ROOT}: validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}

	extended := v5BaseManifest + "prompts:\n  - id: p\n    triggers:\n      - deploy\n    when: task_match\n    text: Use ${FOO} here.\n"
	repo = fixtureRepo(t, extended)
	r = runFaustWithConfig(t, bin, repo, "env_allowed:\n  - FOO\n", "validate")
	if r.exit != 0 {
		t.Fatalf("machine-whitelisted ${FOO}: validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

// ---- P2: jobs[] --------------------------------------------------------------

// TestV5JobsValidExit0: a manifest declaring valid jobs decodes and validates
// clean.
func TestV5JobsValidExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, v5JobsManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: OK\n")
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestV5JobsDuplicateIDExit2: job ids are unique within the section: a
// duplicate is job_id_dup, exit 2, fail-closed at decode.
func TestV5JobsDuplicateIDExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := v5BaseManifest + `jobs:
  - id: same
    cmd: a
  - id: same
    cmd: b
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "job_id_dup") {
		t.Fatalf("stdout = %q, want job_id_dup", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !v5HasCode(v5ViolationCodes(t, rj), "job_id_dup") {
		t.Fatalf("violations = %v, want job_id_dup", v5ViolationCodes(t, rj))
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestV5JobsMissingRequiredExit2: id and cmd are required; a missing one is
// missing_field, exit 2.
func TestV5JobsMissingRequiredExit2(t *testing.T) {
	cases := []struct {
		name     string
		manifest string
		wantIn   string
	}{
		{"missing id", v5BaseManifest + "jobs:\n  - cmd: go test ./...\n", "jobs[0].id"},
		{"missing cmd", v5BaseManifest + "jobs:\n  - id: j\n", "jobs[0].cmd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := faustBin(t)
			repo := fixtureRepo(t, tc.manifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, "validate")
			if r.exit != 2 {
				t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			if !strings.Contains(r.stdout, "missing_field") || !strings.Contains(r.stdout, tc.wantIn) {
				t.Fatalf("stdout = %q, want missing_field naming %q", r.stdout, tc.wantIn)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

// TestV5JobsDependsUnknownExit2: depends_on names declared job ids only; an
// entry naming no declared job is job_depends_unknown, exit 2.
func TestV5JobsDependsUnknownExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := v5BaseManifest + `jobs:
  - id: lint
    cmd: golangci-lint run
  - id: test
    cmd: go test ./...
    depends_on:
      - nope
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "job_depends_unknown") {
		t.Fatalf("stdout = %q, want job_depends_unknown", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !v5HasCode(v5ViolationCodes(t, rj), "job_depends_unknown") {
		t.Fatalf("violations = %v, want job_depends_unknown", v5ViolationCodes(t, rj))
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestV5JobsDepCycleExit2: the dependency graph must be acyclic: a two-job
// cycle and a self-dependency are job_dep_cycle, exit 2; a diamond (acyclic)
// validates.
func TestV5JobsDepCycleExit2(t *testing.T) {
	bin := faustBin(t)
	twoCycle := v5BaseManifest + `jobs:
  - id: a
    cmd: a
    depends_on:
      - b
  - id: b
    cmd: b
    depends_on:
      - a
`
	selfCycle := v5BaseManifest + `jobs:
  - id: a
    cmd: a
    depends_on:
      - a
`
	diamond := v5BaseManifest + `jobs:
  - id: a
    cmd: a
    depends_on:
      - b
      - c
  - id: b
    cmd: b
    depends_on:
      - d
  - id: c
    cmd: c
    depends_on:
      - d
  - id: d
    cmd: d
`
	for _, tc := range []struct {
		name     string
		manifest string
		wantExit int
		wantCode string
	}{
		{"two-job cycle", twoCycle, 2, "job_dep_cycle"},
		{"self cycle", selfCycle, 2, "job_dep_cycle"},
		{"diamond acyclic", diamond, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := fixtureRepo(t, tc.manifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, "validate")
			if r.exit != tc.wantExit {
				t.Fatalf("validate exit = %d, want %d (stdout: %q stderr: %q)", r.exit, tc.wantExit, r.stdout, r.stderr)
			}
			if tc.wantCode != "" && !strings.Contains(r.stdout, tc.wantCode) {
				t.Fatalf("stdout = %q, want %q", r.stdout, tc.wantCode)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

// TestV5JobsCwdContainmentExit2: cwd is repo-relative under the existing
// containment rule: an absolute path or a .. escape is containment_violation,
// exit 2; a plain repo-relative directory validates.
func TestV5JobsCwdContainmentExit2(t *testing.T) {
	bin := faustBin(t)
	for _, tc := range []struct {
		name     string
		cwd      string
		wantExit int
		wantCode string
	}{
		{"absolute", "/etc", 2, "containment_violation"},
		{"escape", "../outside", 2, "containment_violation"},
		{"repo-relative", "backend", 0, ""},
		{"root", ".", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := v5BaseManifest + "jobs:\n  - id: j\n    cmd: go test ./...\n    cwd: " + tc.cwd + "\n"
			repo := fixtureRepo(t, manifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, "validate")
			if r.exit != tc.wantExit {
				t.Fatalf("validate exit = %d, want %d (stdout: %q stderr: %q)", r.exit, tc.wantExit, r.stdout, r.stderr)
			}
			if tc.wantCode != "" && !strings.Contains(r.stdout, tc.wantCode) {
				t.Fatalf("stdout = %q, want %q", r.stdout, tc.wantCode)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

// TestV5JobsWhenEnumExit2: jobs[].when uses the same enum as prompts when
// present (task_match|check_failed|always): an outside value is
// invalid_job_when, exit 2; absent validates; every documented value does.
func TestV5JobsWhenEnumExit2(t *testing.T) {
	bin := faustBin(t)
	bad := v5BaseManifest + `jobs:
  - id: j
    cmd: go test ./...
    when: sometimes
`
	repo := fixtureRepo(t, bad)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "invalid_job_when") {
		t.Fatalf("stdout = %q, want invalid_job_when", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)

	for _, when := range []string{"task_match", "check_failed", "always"} {
		good := v5BaseManifest + "jobs:\n  - id: j\n    cmd: go test ./...\n    when: " + when + "\n"
		repo := fixtureRepo(t, good)
		r := runFaust(t, bin, repo, "validate")
		if r.exit != 0 {
			t.Fatalf("when=%s: validate exit = %d, want 0 (stdout: %q stderr: %q)", when, r.exit, r.stdout, r.stderr)
		}
	}
	absent := v5BaseManifest + "jobs:\n  - id: j\n    cmd: go test ./...\n"
	repo = fixtureRepo(t, absent)
	if r := runFaust(t, bin, repo, "validate"); r.exit != 0 {
		t.Fatalf("absent when: validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

// TestV5JobsStrictDecodeExit2: an unknown key inside a jobs entry is
// unknown_field, exit 2, and the rejected manifest stays byte-identical.
func TestV5JobsStrictDecodeExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := v5BaseManifest + `jobs:
  - id: j
    cmd: go test ./...
    shell: bash
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout = %q, want unknown_field", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestV5JobsEnvVarWhitelistExit2: job env values (and the job cmd) are
// subject to the ${VAR} whitelist like every other manifest string: a name
// outside the machine whitelist is env_var_invalid, exit 2; a
// machine-extended whitelist admits its names.
func TestV5JobsEnvVarWhitelistExit2(t *testing.T) {
	bin := faustBin(t)

	badEnv := v5BaseManifest + "jobs:\n  - id: j\n    cmd: go test ./...\n    env:\n      TOKEN: ${AWS_SECRET_ACCESS_KEY}\n"
	repo := fixtureRepo(t, badEnv)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("stdout = %q, want env_var_invalid", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)

	badCmd := v5BaseManifest + "jobs:\n  - id: j\n    cmd: echo ${AWS_SECRET_ACCESS_KEY}\n"
	repo = fixtureRepo(t, badCmd)
	r = runFaust(t, bin, repo, "validate")
	if r.exit != 2 || !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("job cmd whitelist: exit = %d stdout = %q, want env_var_invalid", r.exit, r.stdout)
	}

	extended := v5BaseManifest + "jobs:\n  - id: j\n    cmd: echo ${FOO}\n"
	repo = fixtureRepo(t, extended)
	r = runFaustWithConfig(t, bin, repo, "env_allowed:\n  - FOO\n", "validate")
	if r.exit != 0 {
		t.Fatalf("machine-whitelisted ${FOO}: validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

// ---- P3: canonical encoding order -------------------------------------------

// v5CanonicalFixtureA declares both sections with keys and sections in
// canonical order; v5CanonicalFixtureB carries the SAME content with entry
// keys, env keys and top-level sections reordered. After a jai_faust rewrite
// (jai_faust edit re-encodes the whole document), both files must be
// byte-identical: the canonical field order is part of the contract because
// W2 fingerprints the canonical JSON.
const v5CanonicalFixtureA = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
context:
  links:
    - title: Runbook
      url: https://example.com/runbook
prompts:
  - id: deploy-help
    triggers:
      - deploy
    when: task_match
    text: Check the deploy runbook before touching production.
  - id: always-rules
    triggers:
      - anything
    when: always
    text: Follow the repo contract.
jobs:
  - id: lint
    cmd: golangci-lint run
  - id: test
    cmd: go test ./...
    cwd: backend
    env:
      LEVEL: "2"
      MODE: test
    depends_on:
      - lint
    when: check_failed
setup:
  dependencies:
    language: go
`

// v5CanonicalFixtureB carries the SAME content as A with the keys inside
// each entry, the env map keys and the top-level section order reordered.
// List ENTRY order is declaration order and is preserved by the canonical
// encoder (it is semantic, like context.tasks routes), so B keeps A's entry
// order: lint before test, deploy-help before always-rules.
const v5CanonicalFixtureB = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
setup:
  dependencies:
    language: go
jobs:
  - cmd: golangci-lint run
    id: lint
  - when: check_failed
    depends_on:
      - lint
    env:
      MODE: test
      LEVEL: "2"
    cwd: backend
    cmd: go test ./...
    id: test
prompts:
  - text: Check the deploy runbook before touching production.
    when: task_match
    triggers:
      - deploy
    id: deploy-help
  - text: Follow the repo contract.
    when: always
    triggers:
      - anything
    id: always-rules
context:
  links:
    - title: Runbook
      url: https://example.com/runbook
`

func TestV5CanonicalOrderStableAcrossYamlOrder(t *testing.T) {
	bin := faustBin(t)
	repoA := fixtureRepo(t, v5CanonicalFixtureA)
	repoB := fixtureRepo(t, v5CanonicalFixtureB)

	const newPurpose = "Rewritten by the canonical-order test."
	for _, repo := range []string{repoA, repoB} {
		r := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose="+newPurpose)
		if r.exit != 0 {
			t.Fatalf("edit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
		}
	}
	dataA, err := os.ReadFile(filepath.Join(repoA, "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	dataB, err := os.ReadFile(filepath.Join(repoB, "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(dataA) != string(dataB) {
		t.Fatalf("reordered YAML produced different canonical bytes:\n--- A ---\n%s\n--- B ---\n%s", dataA, dataB)
	}
	canonical := string(dataA)

	// Pin the canonical field order itself with the exact canonical blocks:
	// prompts entries carry id, triggers, when, text; jobs entries carry
	// id, cmd, cwd, env, depends_on, when; env map keys are sorted.
	for _, want := range []string{
		"prompts:\n" +
			"  - id: deploy-help\n" +
			"    triggers:\n" +
			"      - deploy\n" +
			"    when: task_match\n" +
			"    text: Check the deploy runbook before touching production.\n" +
			"  - id: always-rules\n" +
			"    triggers:\n" +
			"      - anything\n" +
			"    when: always\n" +
			"    text: Follow the repo contract.\n",
		"jobs:\n" +
			"  - id: lint\n" +
			"    cmd: golangci-lint run\n" +
			"  - id: test\n" +
			"    cmd: go test ./...\n" +
			"    cwd: backend\n" +
			"    env:\n" +
			"      LEVEL: \"2\"\n" +
			"      MODE: test\n" +
			"    depends_on:\n" +
			"      - lint\n" +
			"    when: check_failed\n",
	} {
		if !strings.Contains(canonical, want) {
			t.Fatalf("canonical document lacks the pinned block %q:\n%s", want, canonical)
		}
	}

	sectionOrder := []string{"context:", "prompts:", "jobs:", "setup:"}
	prev := -1
	for _, sec := range sectionOrder {
		idx := strings.Index(canonical, "\n"+sec)
		if idx < 0 {
			t.Fatalf("canonical document lacks section %q:\n%s", sec, canonical)
		}
		if idx < prev {
			t.Fatalf("canonical section %q out of order (want context, prompts, jobs, setup):\n%s", sec, canonical)
		}
		prev = idx
	}
	// env map keys are sorted in the canonical form (LEVEL before MODE).
	if strings.Index(canonical, "LEVEL:") > strings.Index(canonical, "MODE:") {
		t.Fatalf("canonical env keys must be sorted:\n%s", canonical)
	}
}

// ---- P4: registry_signature invalidation (D5) --------------------------------

// TestV5SignatureInvalidatedByPromptEdit: any edit to prompts invalidates a
// registry_signature manifest — fail-closed with the existing exit 2
// behavior — and re-signing after the edit verifies clean.
func TestV5SignatureInvalidatedByPromptEdit(t *testing.T) {
	bin := faustBin(t)
	body := v5PromptsManifest
	signed := body + "registry_signature: " + v5SignDoc(t, body) + "\n"
	repo := fixtureRepo(t, signed)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("signed manifest validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}

	edited := strings.Replace(signed,
		"text: Check the deploy runbook before touching production.",
		"text: Check the EDITED runbook before touching production.", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	r = runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("edited signed manifest validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "registry_signature_mismatch") {
		t.Fatalf("stdout = %q, want registry_signature_mismatch", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !v5HasCode(v5ViolationCodes(t, rj), "registry_signature_mismatch") {
		t.Fatalf("violations = %v, want registry_signature_mismatch", v5ViolationCodes(t, rj))
	}

	// Re-sign after the edit: verifies clean (D5 — re-sign, don't bypass).
	editedBody := strings.Replace(body,
		"text: Check the deploy runbook before touching production.",
		"text: Check the EDITED runbook before touching production.", 1)
	resigned := editedBody + "registry_signature: " + v5SignDoc(t, editedBody) + "\n"
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(resigned), 0o644); err != nil {
		t.Fatal(err)
	}
	r = runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("re-signed manifest validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

// TestV5SignatureInvalidatedByJobEdit: the same rule for jobs — any edit to
// a job declaration invalidates the signature, fail-closed exit 2.
func TestV5SignatureInvalidatedByJobEdit(t *testing.T) {
	bin := faustBin(t)
	body := v5JobsManifest
	signed := body + "registry_signature: " + v5SignDoc(t, body) + "\n"
	repo := fixtureRepo(t, signed)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("signed manifest validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}

	edited := strings.Replace(signed, "cmd: go test ./...", "cmd: go test ./... -race", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	r = runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("edited signed manifest validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "registry_signature_mismatch") {
		t.Fatalf("stdout = %q, want registry_signature_mismatch", r.stdout)
	}
}

// ---- additive-only guarantee --------------------------------------------------

// TestV5AbsentSectionsByteIdentical: a manifest without prompts or jobs
// behaves exactly as before — every read validates and renders clean and
// writes nothing (the sections are additive within version 1).
func TestV5AbsentSectionsByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, v5BaseManifest)
	before := snapshot(t, repo)

	for _, args := range [][]string{
		{"validate"}, {"validate", "--json"}, {"show"}, {"show", "--json"},
		{"ls"}, {"plan", "--json"},
	} {
		r := runFaust(t, bin, repo, args...)
		if r.exit != 0 {
			t.Fatalf("%v exit = %d, want 0 (stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- P4: the agent spawn declaration (v5 W1b) -------------------------------
//
// tooling.agents[] gains three optional fields — cmd (run via sh -c when the
// agent is launched, invariant 11), cwd (repo-relative, the jobs containment
// rule) and env (${VAR} whitelist). cmd stays optional at decode so existing
// agent declarations remain valid; the launch runtime (a later unit) is what
// rejects an agent without cmd with exit 2.

const v5AgentSpawnManifest = v5BaseManifest + `tooling:
  agents:
    - name: builder
      why: builds the repo
      when: on demand
      cmd: make build
      cwd: backend
      env:
        MODE: release
`

func TestV5AgentsSpawnDeclarationValidExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, v5AgentSpawnManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestV5AgentsAbsentCmdValidExit0(t *testing.T) {
	// cmd stays optional at decode: an existing agent declaration (name/why
	// only) remains valid. The launch runtime is what rejects an agent without
	// cmd, not the decoder.
	bin := faustBin(t)
	manifest := v5BaseManifest + `tooling:
  agents:
    - name: reviewer
      why: reviews diffs
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestV5AgentsCwdContainmentExit2(t *testing.T) {
	bin := faustBin(t)
	for _, tc := range []struct {
		name     string
		cwd      string
		wantExit int
		wantCode string
	}{
		{"absolute", "/etc", 2, "containment_violation"},
		{"escape", "../outside", 2, "containment_violation"},
		{"repo-relative", "backend", 0, ""},
		{"root", ".", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := v5BaseManifest + "tooling:\n  agents:\n    - name: a\n      cmd: make build\n      cwd: " + tc.cwd + "\n"
			repo := fixtureRepo(t, manifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, "validate")
			if r.exit != tc.wantExit {
				t.Fatalf("validate exit = %d, want %d (stdout: %q stderr: %q)", r.exit, tc.wantExit, r.stdout, r.stderr)
			}
			if tc.wantCode != "" && !strings.Contains(r.stdout, tc.wantCode) {
				t.Fatalf("stdout = %q, want %q", r.stdout, tc.wantCode)
			}
			assertSnapshotUnchanged(t, repo, before)
		})
	}
}

func TestV5AgentsEnvVarWhitelistExit2(t *testing.T) {
	bin := faustBin(t)

	badCmd := v5BaseManifest + "tooling:\n  agents:\n    - name: a\n      cmd: echo ${AWS_SECRET_ACCESS_KEY}\n"
	repo := fixtureRepo(t, badCmd)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 || !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("agent cmd whitelist: exit = %d stdout = %q, want env_var_invalid", r.exit, r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)

	badEnv := v5BaseManifest + "tooling:\n  agents:\n    - name: a\n      cmd: make build\n      env:\n        TOKEN: ${AWS_SECRET_ACCESS_KEY}\n"
	repo = fixtureRepo(t, badEnv)
	r = runFaust(t, bin, repo, "validate")
	if r.exit != 2 || !strings.Contains(r.stdout, "env_var_invalid") {
		t.Fatalf("agent env whitelist: exit = %d stdout = %q, want env_var_invalid", r.exit, r.stdout)
	}

	extended := v5BaseManifest + "tooling:\n  agents:\n    - name: a\n      cmd: echo ${FOO}\n"
	repo = fixtureRepo(t, extended)
	r = runFaustWithConfig(t, bin, repo, "env_allowed:\n  - FOO\n", "validate")
	if r.exit != 0 {
		t.Fatalf("machine-whitelisted ${FOO}: validate exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

func TestV5AgentsStrictDecodeExit2(t *testing.T) {
	// cmd/cwd/env are now known keys inside an agent entry; an unknown key is
	// still unknown_field, exit 2, and the rejected manifest stays
	// byte-identical.
	bin := faustBin(t)
	manifest := v5BaseManifest + `tooling:
  agents:
    - name: a
      cmd: make build
      shell: bash
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout = %q, want unknown_field", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}
