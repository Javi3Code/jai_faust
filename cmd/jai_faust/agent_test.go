package main

// Companion agent surface tests (harness-major T4 of
// odd/tasks/faust-harness-major.md, Spec S4): the read-only, NON-RESIDENT
// `jai_faust agent` command. It prints install/config guidance derived from
// the current manifest and exits: it never starts a daemon, never spawns a
// long-lived process, never writes into .git/ (invariant 11), never touches
// grants, capabilities or fingerprints, and uses only the existing six exit
// codes: 0 ok, 1 usage, 2 config_invalid, 3 not_found.
//
// The surface is additive: a manifest without any companion config still
// works (minimal guidance, exit 0), no existing output changes (the absence
// floor below pins existing commands byte-identical), and two runs are
// byte-identical.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ---- fixtures ---------------------------------------------------------------

const agentRichManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
services:
  - name: postgres
    cmd: docker run postgres
    readiness:
      port: 5432
hooks:
  pre_commit: scripts/hooks/pre-commit.sh
  ci:
    cmd: make lint
procedures:
  - id: release
    triggers:
      - deploy
    when: always
    path: docs/procedures/release.md
budgets:
  max_tokens: 100000
  max_wall_seconds: 3600
`

const agentBareManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
`

// agentRepo builds a fixture repo with the manifest and every declared file
// the manifest's containment rules require (hook scripts, procedure docs).
func agentRepo(t *testing.T, manifestYaml string) string {
	t.Helper()
	dir := fixtureRepo(t, manifestYaml)
	if strings.Contains(manifestYaml, "scripts/hooks/") {
		if err := os.MkdirAll(filepath.Join(dir, "scripts", "hooks"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", "hooks", "pre-commit.sh"),
			[]byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(manifestYaml, "docs/procedures/") {
		if err := os.MkdirAll(filepath.Join(dir, "docs", "procedures"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "docs", "procedures", "release.md"),
			[]byte("# Release procedure\n\nShip it.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// ---- golden text (exact bytes) -----------------------------------------------

const goldenAgentRichText = `     .-"""-.
    /  o o  \
   |    -    |
    \  \__/  /
     '-...-'
   gadgets: [hook] [procedure] [budget] [service:postgres]

jai_faust agent — companion guidance (read-only, non-resident)

manifest: demo (demo) — A demo repository used by jai_faust tests.
services:
  postgres: port 5432 — docker run postgres
hooks:
  pre_commit: path scripts/hooks/pre-commit.sh
  ci: cmd make lint
procedures:
  release: when=always match=substring triggers=deploy path=docs/procedures/release.md
budgets: max_tokens=100000 max_wall_seconds=3600
steps:
  1. jai_faust validate
  2. jai_faust plan
  3. jai_faust hooks emit
  4. jai_faust up postgres
companion config:
  # faust companion config — read-only guidance; jai_faust agent never writes it
  companion:
    manifest: jai_faust.yml
    services: [postgres]
    hooks: [pre_commit, ci]
    procedures: [release]
suggested config:
  # faust suggested config — read-only; jai_faust agent never writes it
  # paste into your harness/agent config to point it at this repo's contract
  companion:
    manifest: jai_faust.yml
    services: [postgres]
    hooks: [pre_commit, ci]
    procedures: [release]
    budgets:
      max_tokens: 100000
      max_wall_seconds: 3600
`

const goldenAgentBareText = `     .-"""-.
    /  o o  \
   |    -    |
    \  \__/  /
     '-...-'
   gadgets: none declared

jai_faust agent — companion guidance (read-only, non-resident)

manifest: demo (demo) — A demo repository used by jai_faust tests.
services: none declared
hooks: none declared
procedures: none declared
budgets: none declared
steps:
  1. jai_faust validate
  2. jai_faust plan
companion config:
  # faust companion config — read-only guidance; jai_faust agent never writes it
  companion:
    manifest: jai_faust.yml
suggested config:
  # faust suggested config — read-only; jai_faust agent never writes it
  # paste into your harness/agent config to point it at this repo's contract
  companion:
    manifest: jai_faust.yml
`

// ---- (a) rich manifest: guidance lists the declared surfaces ------------------

func TestAgentRichManifestTextGuidance(t *testing.T) {
	bin := faustBin(t)
	repo := agentRepo(t, agentRichManifest)
	r := runFaust(t, bin, repo, "agent")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != goldenAgentRichText {
		t.Fatalf("stdout mismatch:\n--- got ---\n%s\n--- want ---\n%s", r.stdout, goldenAgentRichText)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
}

// ---- (b) bare manifest: minimal guidance, exit 0 ------------------------------

func TestAgentBareManifestMinimalGuidance(t *testing.T) {
	bin := faustBin(t)
	repo := agentRepo(t, agentBareManifest)
	r := runFaust(t, bin, repo, "agent")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != goldenAgentBareText {
		t.Fatalf("stdout mismatch:\n--- got ---\n%s\n--- want ---\n%s", r.stdout, goldenAgentBareText)
	}
}

// ---- (c) --json carries the companion config ----------------------------------

func TestAgentJSONCarriesCompanionConfig(t *testing.T) {
	bin := faustBin(t)
	repo := agentRepo(t, agentRichManifest)
	r := runFaust(t, bin, repo, "agent", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, r.stdout)
	}
	if env["schema"] != "faust/v1" || env["command"] != "agent" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
	data, ok := env["data"].(map[string]any)
	if !ok || data == nil {
		t.Fatalf("data wrong: %v", env["data"])
	}
	// The companion config the surface would use.
	companion, ok := data["companion"].(map[string]any)
	if !ok || companion == nil {
		t.Fatalf("data.companion missing: %v", data)
	}
	if companion["manifest"] != "jai_faust.yml" {
		t.Fatalf("companion.manifest = %v, want jai_faust.yml", companion["manifest"])
	}
	cfg, _ := companion["config"].(string)
	if !strings.Contains(cfg, "companion:") || !strings.Contains(cfg, "manifest: jai_faust.yml") {
		t.Fatalf("companion.config does not carry the companion manifest: %q", cfg)
	}
	if !strings.Contains(cfg, "services: [postgres]") || !strings.Contains(cfg, "hooks: [pre_commit, ci]") ||
		!strings.Contains(cfg, "procedures: [release]") {
		t.Fatalf("companion.config does not list the declared surfaces: %q", cfg)
	}
	// The declared surfaces ride as lists.
	services, _ := data["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("data.services = %v, want one entry", data["services"])
	}
	svc, _ := services[0].(map[string]any)
	if svc["name"] != "postgres" || svc["readiness"] != "port 5432" {
		t.Fatalf("service row wrong: %v", svc)
	}
	hooks, _ := data["hooks"].([]any)
	if len(hooks) != 2 {
		t.Fatalf("data.hooks = %v, want two entries", data["hooks"])
	}
	procedures, _ := data["procedures"].([]any)
	if len(procedures) != 1 {
		t.Fatalf("data.procedures = %v, want one entry", data["procedures"])
	}
	proc, _ := procedures[0].(map[string]any)
	if proc["id"] != "release" || proc["when"] != "always" || proc["match"] != "substring" {
		t.Fatalf("procedure row wrong: %v", proc)
	}
	budgets, ok := data["budgets"].(map[string]any)
	if !ok || budgets["max_tokens"] != float64(100000) || budgets["max_wall_seconds"] != float64(3600) {
		t.Fatalf("data.budgets wrong: %v", data["budgets"])
	}
	steps, _ := data["steps"].([]any)
	wantSteps := []string{"jai_faust validate", "jai_faust plan", "jai_faust hooks emit", "jai_faust up postgres"}
	if len(steps) != len(wantSteps) {
		t.Fatalf("data.steps = %v, want %v", steps, wantSteps)
	}
	for i, want := range wantSteps {
		if steps[i] != want {
			t.Fatalf("data.steps[%d] = %v, want %q", i, steps[i], want)
		}
	}
}

// TestAgentBareJSONOmitsUndeclaredSurfaces pins the additive floor on the JSON
// face: a bare manifest carries empty lists (never null), the budgets key is
// omitted, and the companion config carries only the manifest line.
func TestAgentBareJSONOmitsUndeclaredSurfaces(t *testing.T) {
	bin := faustBin(t)
	repo := agentRepo(t, agentBareManifest)
	r := runFaust(t, bin, repo, "agent", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, r.stdout)
	}
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %v", env)
	}
	for _, key := range []string{"services", "hooks", "procedures"} {
		v, present := data[key]
		list, ok := v.([]any)
		if !present || !ok || list == nil || len(list) != 0 {
			t.Fatalf("data.%s = %v (present=%v), want an empty array", key, v, present)
		}
	}
	if _, present := data["budgets"]; present {
		t.Fatalf("data.budgets must be omitted when the manifest declares none: %v", data["budgets"])
	}
	companion, _ := data["companion"].(map[string]any)
	if companion == nil {
		t.Fatalf("data.companion missing: %v", data)
	}
	cfg, _ := companion["config"].(string)
	if strings.Contains(cfg, "services:") || strings.Contains(cfg, "hooks:") || strings.Contains(cfg, "procedures:") {
		t.Fatalf("companion.config must carry only the manifest line for a bare manifest: %q", cfg)
	}
	steps, _ := data["steps"].([]any)
	if len(steps) != 2 || steps[0] != "jai_faust validate" || steps[1] != "jai_faust plan" {
		t.Fatalf("data.steps = %v, want the two base steps", steps)
	}
}

// ---- (d) non-resident: nothing written, nothing spawned, deterministic --------

func TestAgentNonResidentAndDeterministic(t *testing.T) {
	bin := faustBin(t)
	repo := agentRepo(t, agentRichManifest)

	before := snapshot(t, repo)
	first := runFaust(t, bin, repo, "agent")
	second := runFaust(t, bin, repo, "agent")
	after := snapshot(t, repo)

	if first.exit != 0 || second.exit != 0 {
		t.Fatalf("exit = %d/%d, want 0/0", first.exit, second.exit)
	}
	if first.stdout != second.stdout || first.stderr != second.stderr {
		t.Fatalf("two runs are not byte-identical:\nfirst: %q\nsecond: %q", first.stdout, second.stdout)
	}
	if len(after) != len(before) {
		t.Fatalf("the repository tree changed: %d -> %d entries", len(before), len(after))
	}
	for rel, content := range before {
		if after[rel] != content {
			t.Fatalf("tree entry %q changed", rel)
		}
	}
	// No pidfile, no state-dir document: run once more with a known hermetic
	// home and assert the state dir was never created (or stayed empty).
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "FAUST_") {
			continue
		}
		env = append(env, e)
	}
	env = append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"FAUST_CONFIG_DIR="+cfg,
		"FAUST_STATE_DIR="+filepath.Join(home, ".local", "state", "jai_faust"),
	)
	cmd := exec.Command(bin, "agent")
	cmd.Dir = repo
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("hermetic agent run failed: %v (%s)", err, out)
	}
	stateDir := filepath.Join(home, ".local", "state", "jai_faust")
	if entries, err := os.ReadDir(stateDir); err == nil && len(entries) != 0 {
		t.Fatalf("state dir %s must stay untouched by a non-resident read, found %d entries", stateDir, len(entries))
	}
	// No daemon: the process exited; nothing is left listening or running.
	// The binary printed and exited — asserted by the completed run itself.
}

// ---- (e) absence floor: existing commands byte-identical ----------------------
//
// Goldens captured from the build BEFORE the agent command existed (base
// 2d5b923): adding `agent` changes no existing command's output.

func TestAgentAbsenceFloorExistingCommandsUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := agentRepo(t, agentBareManifest)
	repoReal := realPath(t, repo)
	manifestPath := filepath.Join(repoReal, "jai_faust.yml")

	cases := []struct {
		args []string
		want string
	}{
		{[]string{"validate"}, "jai_faust.yml: OK\n"},
		{[]string{"validate", "--json"}, `{"schema":"faust/v1","command":"validate","ok":true,"data":{"path":"` + manifestPath + `","short":"demo","name":"demo"},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}` + "\n"},
		{[]string{"ls"}, "demo (demo)\n"},
		{[]string{"ls", "--json"}, `{"schema":"faust/v1","command":"ls","ok":true,"data":{"manifest_path":"` + manifestPath + `","short":"demo","name":"demo","commands":{},"services":[],"boundaries":{"deny_paths":[],"deny_commands":[]},"tooling":{"mcp":[],"skills":[],"subagents":[],"permissions":{"allow":[],"deny":[]}}},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}` + "\n"},
		{[]string{"show"}, "demo (demo)\npurpose: A demo repository used by jai_faust tests.\npath: .\n"},
		{[]string{"hooks", "emit"}, "hooks: none declared\n"},
		{[]string{"hooks", "emit", "--json"}, `{"schema":"faust/v1","command":"hooks","ok":true,"data":{"hooks":[]},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[{"by":"user","command":null,"description":"install the emitted hooks: wire each script into git (.git/hooks/pre-commit, .git/hooks/pre-push) or your CI workflow; jai_faust never installs or executes them (invariant 9)"}]}` + "\n"},
		{[]string{"status"}, "no services declared\n"},
		{[]string{"status", "--json"}, `{"schema":"faust/v1","command":"status","ok":true,"data":{"path":"` + manifestPath + `","services":[]},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}` + "\n"},
	}
	for _, c := range cases {
		r := runFaust(t, bin, repo, c.args...)
		if r.exit != 0 {
			t.Fatalf("%v exit = %d, want 0 (stderr: %q)", c.args, r.exit, r.stderr)
		}
		if r.stdout != c.want {
			t.Fatalf("%v stdout changed:\n--- got ---\n%s\n--- want ---\n%s", c.args, r.stdout, c.want)
		}
	}
}

// ---- exit codes from the existing six -----------------------------------------

func TestAgentExitCodes(t *testing.T) {
	bin := faustBin(t)

	// 3 not_found: no manifest.
	empty := fixtureRepo(t, "")
	r := runFaust(t, bin, empty, "agent")
	if r.exit != 3 {
		t.Fatalf("missing manifest exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}

	// 2 config_invalid: invalid manifest.
	bad := agentRepo(t, "version: 1\nname: demo\n")
	r = runFaust(t, bin, bad, "agent")
	if r.exit != 2 {
		t.Fatalf("invalid manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}

	// 1 usage: too many arguments.
	repo := agentRepo(t, agentBareManifest)
	r = runFaust(t, bin, repo, "agent", "extra", "args")
	if r.exit != 1 {
		t.Fatalf("extra args exit = %d, want 1 (stderr: %q)", r.exit, r.stderr)
	}
}
