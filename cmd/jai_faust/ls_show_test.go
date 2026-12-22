package main

// Golden tests for `jai_faust ls` and `jai_faust show` (SPEC §4.2/§4.3/§4.4, T27/S9):
// one golden case per exit code per command family, exact stdout/stderr/exit,
// --json valid on success AND failure paths, idempotency, and hermetic temp
// repos that never touch the real home dir.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// lsShowManifest exercises every contract surface ls must list: commands
// (shorthand + object form), services, boundaries and tooling (mcp + skills).
const lsShowManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
stack:
  - go
  - docker

commands:
  build: go build ./...
  test:
    cmd: go test ./... -race
    timeout_s: 900

services:
  - name: db
    cmd: docker compose up postgres
    readiness:
      port: 5432

boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "git push --force"

tooling:
  mcp:
    - name: pg
      transport: stdio
      command: npx
      args: ["-y", "pg-server"]
  skills:
    - skills/demo/SKILL.md
`

// lsShowRepo builds a valid fixture repo; tooling.skills containment needs
// the skill file to exist (SPEC §3.5 containment_violation).
func lsShowRepo(t *testing.T) string {
	t.Helper()
	repo := fixtureRepo(t, lsShowManifest)
	skillDir := filepath.Join(repo, "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("demo skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func lookupPython3() (string, error) { return exec.LookPath("python3") }

// runPipe prepares a jai_faust command in dir with args but does not start it.
// The caller must pipe through pipeThroughJSONTool.
func runPipe(t *testing.T, bin, dir string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = hermeticEnv(t)
	return cmd
}

func pipeThroughJSONTool(t *testing.T, faustCmd *exec.Cmd) (string, string) {
	t.Helper()
	stdoutPipe, err := faustCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := faustCmd.Start(); err != nil {
		t.Fatalf("start jai_faust %v: %v", faustCmd.Args, err)
	}
	py := exec.Command("python3", "-m", "json.tool")
	py.Stdin = stdoutPipe
	var pyOut, pyErr strings.Builder
	py.Stdout = &pyOut
	py.Stderr = &pyErr
	if runErr := py.Run(); runErr != nil {
		if len(pyOut.String()) == 0 {
			t.Fatalf("python3 -m json.tool failed: %v\n%s", runErr, pyErr.String())
		}
		// json.tool may fail with output (not perfect JSON); we tolerate it.
	}
	if err := faustCmd.Wait(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatalf("jai_faust failed to run: %v", err)
		}
	}
	return pyOut.String(), pyErr.String()
}

func assertSnapshotUnchanged(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	after := snapshot(t, dir)
	if len(before) != len(after) {
		t.Fatalf("command changed the repo tree: %d -> %d entries", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("command changed %q", k)
		}
	}
}

func requireEnvelope(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	return env
}

// ---- ls: golden exit 0 ----------------------------------------------------

const wantLsText = `demo (demo)

commands:
  build: go build ./...
  test: go test ./... -race

services:
  db (port 5432)

boundaries:
  deny_paths: secrets/**
  deny_commands: git push --force

tooling:
  mcp: pg (stdio)
  skills: skills/demo/SKILL.md
`

func TestLsOKText(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "ls")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantLsText {
		t.Fatalf("stdout = %q, want %q", r.stdout, wantLsText)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestLsOKJSON(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	r := runFaust(t, bin, repo, "ls", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	env := requireEnvelope(t, r)
	if env["schema"] != "faust/v1" || env["command"] != "ls" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	meta, _ := env["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", env["meta"])
	}
	warnings, okW := env["warnings"].([]any)
	next, okN := env["next"].([]any)
	if !okW || !okN || len(warnings) != 0 || len(next) != 0 {
		t.Fatalf("warnings/next must be empty arrays: %v %v", env["warnings"], env["next"])
	}
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("data wrong: %v", env["data"])
	}
	if data["manifest_path"] != filepath.Join(realPath(t, repo), "jai_faust.yml") {
		t.Fatalf("data.manifest_path = %v", data["manifest_path"])
	}
	if data["short"] != "demo" || data["name"] != "demo" {
		t.Fatalf("data identity wrong: %v", data)
	}
	commands, _ := data["commands"].(map[string]any)
	if commands["build"] != "go build ./..." || commands["test"] != "go test ./... -race" {
		t.Fatalf("data.commands wrong: %v", data["commands"])
	}
	services, _ := data["services"].([]any)
	if len(services) != 1 || services[0] != "db" {
		t.Fatalf("data.services wrong: %v", data["services"])
	}
	boundaries, _ := data["boundaries"].(map[string]any)
	dp, _ := boundaries["deny_paths"].([]any)
	dc, _ := boundaries["deny_commands"].([]any)
	if len(dp) != 1 || dp[0] != "secrets/**" || len(dc) != 1 || dc[0] != "git push --force" {
		t.Fatalf("data.boundaries wrong: %v", boundaries)
	}
	tooling, _ := data["tooling"].(map[string]any)
	mcp, _ := tooling["mcp"].([]any)
	skills, _ := tooling["skills"].([]any)
	subagents, okSub := tooling["subagents"].([]any)
	perms, okPerms := tooling["permissions"].(map[string]any)
	if len(mcp) != 1 || mcp[0] != "pg" || len(skills) != 1 || skills[0] != "skills/demo/SKILL.md" {
		t.Fatalf("data.tooling wrong: %v", tooling)
	}
	if !okSub || len(subagents) != 0 {
		t.Fatalf("data.tooling.subagents must be an empty array: %v", tooling["subagents"])
	}
	if !okPerms {
		t.Fatalf("data.tooling.permissions must always be present: %v", tooling)
	}
	if allow, okA := perms["allow"].([]any); !okA || len(allow) != 0 {
		t.Fatalf("data.tooling.permissions.allow wrong: %v", perms["allow"])
	}
	if deny, okD := perms["deny"].([]any); !okD || len(deny) != 0 {
		t.Fatalf("data.tooling.permissions.deny wrong: %v", perms["deny"])
	}
}

func TestLsJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	repo := lsShowRepo(t)
	faustCmd := runPipe(t, bin, repo, "ls", "--json")
	pyOut, pyErr := pipeThroughJSONTool(t, faustCmd)
	if !strings.Contains(pyOut, `"schema": "faust/v1"`) || !strings.Contains(pyOut, `"ok": true`) || !strings.Contains(pyOut, `"short": "demo"`) {
		t.Fatalf("ls --json success envelope did not survive json.tool: %q (stderr: %q)", pyOut, pyErr)
	}
}

func TestLsIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)
	for _, args := range [][]string{{"ls"}, {"ls", "--json"}} {
		first := runFaust(t, bin, repo, args...)
		second := runFaust(t, bin, repo, args...)
		if first.exit != second.exit || first.stdout != second.stdout || first.stderr != second.stderr {
			t.Fatalf("%v not idempotent:\n%+v\n%+v", args, first, second)
		}
		if first.exit != 0 {
			t.Fatalf("%v exit = %d, want 0 on both runs", args, first.exit)
		}
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- ls: golden exit 2 ----------------------------------------------------

func TestLsInvalidExit2(t *testing.T) {
	bin := faustBin(t)
	// Strip tooling so only the path_missing violation appears.
	invalid := strings.Replace(lsShowManifest, `tooling:
  mcp:
    - name: pg
      transport: stdio
      command: npx
      args: ["-y", "pg-server"]
  skills:
    - skills/demo/SKILL.md
`, "", 1)
	repo := fixtureRepo(t, strings.Replace(invalid, `path: "."`, `path: "nope"`, 1))
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "ls")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "jai_faust.yml: INVALID\npath_missing: path does not exist: " + filepath.Join(realPath(t, repo), "nope") + " (field: path)\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)

	rj := runFaust(t, bin, repo, "ls", "--json")
	if rj.exit != 2 {
		t.Fatalf("--json exit = %d, want 2", rj.exit)
	}
	env := requireEnvelope(t, rj)
	if env["command"] != "ls" || env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", errObj)
	}
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("violations wrong: %v", errObj["violations"])
	}
	v0, _ := violations[0].(map[string]any)
	if v0["code"] != "path_missing" || v0["field"] != "path" {
		t.Fatalf("violation wrong: %v", v0)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(2) {
		t.Fatalf("meta wrong: %v", meta)
	}
	next, _ := env["next"].([]any)
	if len(next) == 0 {
		t.Fatal("next must carry remediation hints")
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- ls: golden exit 3 ----------------------------------------------------

func TestLsNotFoundExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "ls")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "jai_faust.yml not found at " + filepath.Join(realPath(t, repo), "jai_faust.yml") + "\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)

	rj := runFaust(t, bin, repo, "ls", "--json")
	if rj.exit != 3 {
		t.Fatalf("--json exit = %d, want 3", rj.exit)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(3) {
		t.Fatalf("meta wrong: %v", meta)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- ls: golden exit 1 (usage) --------------------------------------------

func TestLsUsageExit1(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	r := runFaust(t, bin, repo, "ls", "--nope")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1", r.exit)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", r.stdout)
	}
	if r.stderr != "jai_faust: unknown flag: --nope\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	rj := runFaust(t, bin, repo, "ls", "--json", "--nope")
	if rj.exit != 1 {
		t.Fatalf("--json exit = %d, want 1", rj.exit)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage envelope error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(1) {
		t.Fatalf("meta wrong: %v", meta)
	}
	// ls takes no positional argument.
	rx := runFaust(t, bin, repo, "ls", "extra")
	if rx.exit != 1 || !strings.Contains(rx.stderr, "too many arguments") {
		t.Fatalf("ls with positional should be usage: %+v", rx)
	}
}

// ---- show: golden exit 0 --------------------------------------------------

const wantShowText = `demo (demo)
purpose: A demo repository used by jai_faust tests.
path: .
stack: go, docker

commands:
  build: go build ./...
  test: go test ./... -race
    timeout_s: 900

services:
  db
    cmd: docker compose up postgres
    readiness: port 5432

boundaries:
  deny_paths:
    - secrets/**
  deny_commands:
    - git push --force

tooling:
  mcp:
    - name: pg
      transport: stdio
      command: npx
      args: -y pg-server
  skills:
    - skills/demo/SKILL.md
` + "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"

func TestShowOKText(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "show")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantShowText {
		t.Fatalf("stdout = %q, want %q", r.stdout, wantShowText)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestShowOKJSON(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	env := requireEnvelope(t, r)
	if env["schema"] != "faust/v1" || env["command"] != "show" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("data wrong: %v", env["data"])
	}
	if data["manifest_path"] != filepath.Join(realPath(t, repo), "jai_faust.yml") {
		t.Fatalf("data.manifest_path = %v", data["manifest_path"])
	}
	if data["version"] != float64(1) || data["short"] != "demo" || data["name"] != "demo" ||
		data["purpose"] != "A demo repository used by jai_faust tests." || data["path"] != "." {
		t.Fatalf("data identity wrong: %v", data)
	}
	stack, _ := data["stack"].([]any)
	if len(stack) != 2 || stack[0] != "go" || stack[1] != "docker" {
		t.Fatalf("data.stack wrong: %v", data["stack"])
	}
	commands, _ := data["commands"].(map[string]any)
	build, _ := commands["build"].(map[string]any)
	if build == nil || build["cmd"] != "go build ./..." {
		t.Fatalf("data.commands.build wrong: %v", commands["build"])
	}
	// Effective values with SPEC §3.3 defaults, stable shape per command.
	if build["cwd"] != "." || build["timeout_s"] != float64(600) || build["stdin_mode"] != "close" ||
		build["max_output_bytes"] != float64(65536) {
		t.Fatalf("data.commands.build defaults wrong: %v", build)
	}
	if envMap, okMap := build["env"].(map[string]any); !okMap || len(envMap) != 0 {
		t.Fatalf("data.commands.build.env must be an empty object: %v", build["env"])
	}
	if tools, okT := build["require_tools"].([]any); !okT || len(tools) != 0 {
		t.Fatalf("data.commands.build.require_tools must be an empty array: %v", build["require_tools"])
	}
	test, _ := commands["test"].(map[string]any)
	if test == nil || test["cmd"] != "go test ./... -race" || test["timeout_s"] != float64(900) {
		t.Fatalf("data.commands.test wrong: %v", commands["test"])
	}
	services, _ := data["services"].([]any)
	if len(services) != 1 {
		t.Fatalf("data.services wrong: %v", data["services"])
	}
	svc, _ := services[0].(map[string]any)
	if svc["name"] != "db" || svc["cmd"] != "docker compose up postgres" || svc["cwd"] != "." {
		t.Fatalf("data.services[0] wrong: %v", svc)
	}
	readiness, _ := svc["readiness"].(map[string]any)
	if readiness["port"] != float64(5432) || readiness["http"] != nil || readiness["log"] != nil {
		t.Fatalf("data.services[0].readiness wrong: %v", readiness)
	}
	stop, _ := svc["stop"].(map[string]any)
	if stop == nil || stop["signal"] != "SIGTERM" || stop["timeout_s"] != float64(10) {
		t.Fatalf("data.services[0].stop defaults wrong: %v", svc["stop"])
	}
	boundaries, _ := data["boundaries"].(map[string]any)
	dp, _ := boundaries["deny_paths"].([]any)
	if len(dp) != 1 || dp[0] != "secrets/**" {
		t.Fatalf("data.boundaries wrong: %v", boundaries)
	}
	tooling, _ := data["tooling"].(map[string]any)
	mcp, _ := tooling["mcp"].([]any)
	if len(mcp) != 1 {
		t.Fatalf("data.tooling.mcp wrong: %v", tooling["mcp"])
	}
	mcp0, _ := mcp[0].(map[string]any)
	if mcp0["name"] != "pg" || mcp0["transport"] != "stdio" || mcp0["command"] != "npx" {
		t.Fatalf("data.tooling.mcp[0] wrong: %v", mcp0)
	}
	args, _ := mcp0["args"].([]any)
	if len(args) != 2 || args[0] != "-y" || args[1] != "pg-server" {
		t.Fatalf("data.tooling.mcp[0].args wrong: %v", mcp0["args"])
	}
	skills, _ := tooling["skills"].([]any)
	if len(skills) != 1 || skills[0] != "skills/demo/SKILL.md" {
		t.Fatalf("data.tooling.skills wrong: %v", tooling["skills"])
	}
	if tooling["model"] != nil {
		t.Fatalf("data.tooling.model must be null when absent: %v", tooling["model"])
	}
	context, _ := data["context"].(map[string]any)
	if context == nil {
		t.Fatalf("data.context must always be present: %v", data["context"])
	}
	if links, okL := context["links"].([]any); !okL || len(links) != 0 {
		t.Fatalf("data.context.links wrong: %v", context["links"])
	}
}

func TestShowJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	repo := lsShowRepo(t)
	faustCmd := runPipe(t, bin, repo, "show", "--json")
	pyOut, pyErr := pipeThroughJSONTool(t, faustCmd)
	if !strings.Contains(pyOut, `"schema": "faust/v1"`) || !strings.Contains(pyOut, `"ok": true`) || !strings.Contains(pyOut, `"timeout_s": 900`) {
		t.Fatalf("show --json success envelope did not survive json.tool: %q (stderr: %q)", pyOut, pyErr)
	}
}

func TestShowIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)
	for _, args := range [][]string{{"show"}, {"show", "--json"}} {
		first := runFaust(t, bin, repo, args...)
		second := runFaust(t, bin, repo, args...)
		if first.exit != second.exit || first.stdout != second.stdout || first.stderr != second.stderr {
			t.Fatalf("%v not idempotent:\n%+v\n%+v", args, first, second)
		}
		if first.exit != 0 {
			t.Fatalf("%v exit = %d, want 0 on both runs", args, first.exit)
		}
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- show --agents-md: the AGENTS.md delivery block (SPEC §4.3.1) ---------

// wantAgentsMD is the delivery block for a manifest WITHOUT services: the
// same structure as every block, pinned byte-for-byte so a service-less
// contract never grows service content.
const wantAgentsMD = `<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./... -race`" + `

Attribution:
- baseline: ` + "`jai_faust baseline`" + ` records what each declared check returned at this tree.
- delta: ` + "`jai_faust delta`" + ` names the declared checks that newly fail against that record.
- check: ` + "`jai_faust check`" + ` measures the declared checks and attributes them against that record in one invocation.

Denied paths:
- ` + "`secrets/**`" + `

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
` + "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"

// wantAgentsMDWithServices is the block for lsShowManifest, which declares
// the db service (port readiness): the services section plus the jai_faust
// up/down semantics and grant lines (T58/T59, S9).
const wantAgentsMDWithServices = `<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./... -race`" + `

Attribution:
- baseline: ` + "`jai_faust baseline`" + ` records what each declared check returned at this tree.
- delta: ` + "`jai_faust delta`" + ` names the declared checks that newly fail against that record.
- check: ` + "`jai_faust check`" + ` measures the declared checks and attributes them against that record in one invocation.

Services:
- db: port 5432

` + "`jai_faust up [service...]` starts the named services (all when none are named) and returns only once the declared readiness passes; a service that fails readiness is killed and `jai_faust up` exits 4. `jai_faust down [service...]` stops them together with the processes they started. Starting them requires a grant; without one `jai_faust up` exits 5 (`capability_not_granted`)." + `

Denied paths:
- ` + "`secrets/**`" + `

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
` + "declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"

func TestShowAgentsMD(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "show", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantAgentsMDWithServices {
		t.Fatalf("stdout = %q, want %q", r.stdout, wantAgentsMDWithServices)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	// Idempotent: second run byte-identical, nothing written.
	r2 := runFaust(t, bin, repo, "show", "--agents-md")
	if r2.exit != r.exit || r2.stdout != r.stdout || r2.stderr != r.stderr {
		t.Fatalf("--agents-md not idempotent:\n%+v\n%+v", r, r2)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// A manifest with no services renders the previous block byte-for-byte.
func TestShowAgentsMDNoServicesPinned(t *testing.T) {
	bin := faustBin(t)
	manifestNoSvc := strings.Replace(lsShowManifest, `services:
  - name: db
    cmd: docker compose up postgres
    readiness:
      port: 5432

`, "", 1)
	if manifestNoSvc == lsShowManifest {
		t.Fatal("fixture edit failed: services block not found in lsShowManifest")
	}
	repo := lsShowRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(manifestNoSvc), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "show", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantAgentsMD {
		t.Fatalf("no-services block changed:\ngot:\n%s\nwant:\n%s", r.stdout, wantAgentsMD)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestShowAgentsMDAndJSONConflictExit1(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	r := runFaust(t, bin, repo, "show", "--agents-md", "--json")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (SPEC §4.3: mutually exclusive)", r.exit)
	}
	env := requireEnvelope(t, r)
	if env["command"] != "show" || env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(1) {
		t.Fatalf("meta wrong: %v", meta)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty when the envelope is on stdout, got %q", r.stderr)
	}
}

// ---- show: golden exit 2 ---------------------------------------------------

func TestShowInvalidExit2(t *testing.T) {
	bin := faustBin(t)
	invalid := strings.Replace(lsShowManifest, `tooling:
  mcp:
    - name: pg
      transport: stdio
      command: npx
      args: ["-y", "pg-server"]
  skills:
    - skills/demo/SKILL.md
`, "", 1)
	repo := fixtureRepo(t, strings.Replace(invalid, `path: "."`, `path: "nope"`, 1))
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "show")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "jai_faust.yml: INVALID\npath_missing: path does not exist: " + filepath.Join(realPath(t, repo), "nope") + " (field: path)\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	rj := runFaust(t, bin, repo, "show", "--json")
	if rj.exit != 2 {
		t.Fatalf("--json exit = %d, want 2", rj.exit)
	}
	env := requireEnvelope(t, rj)
	if env["command"] != "show" || env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(2) {
		t.Fatalf("meta wrong: %v", meta)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- show: golden exit 3 ---------------------------------------------------

func TestShowNotFoundExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	// No argument: default ./jai_faust.yml missing.
	r := runFaust(t, bin, repo, "show")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "jai_faust.yml not found at " + filepath.Join(realPath(t, repo), "jai_faust.yml") + "\n"
	if r.stdout != want {
		t.Fatalf("stdout = %q, want %q", r.stdout, want)
	}
	// SPEC §4.4 example trigger: `jai_faust show nope` -> not_found.
	rn := runFaust(t, bin, repo, "show", "nope")
	if rn.exit != 3 {
		t.Fatalf("show nope exit = %d, want 3", rn.exit)
	}
	rnj := runFaust(t, bin, repo, "show", "--json", "nope")
	if rnj.exit != 3 {
		t.Fatalf("show nope --json exit = %d, want 3", rnj.exit)
	}
	env := requireEnvelope(t, rnj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(3) {
		t.Fatalf("meta wrong: %v", meta)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- show: golden exit 1 (usage) -------------------------------------------

func TestShowUsageExit1(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	r := runFaust(t, bin, repo, "show", "--nope")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1", r.exit)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must be empty on usage error, got %q", r.stdout)
	}
	if r.stderr != "jai_faust: unknown flag: --nope\n" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	rx := runFaust(t, bin, repo, "show", "a", "b")
	if rx.exit != 1 || !strings.Contains(rx.stderr, "too many arguments") {
		t.Fatalf("show with two positionals should be usage: %+v", rx)
	}
}

// ---- failure-path JSON still pipes to json.tool ------------------------------

func TestShowNotFoundJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	repo := fixtureRepo(t, "")
	faustCmd := runPipe(t, bin, repo, "show", "--json")
	pyOut, pyErr := pipeThroughJSONTool(t, faustCmd)
	if !strings.Contains(pyOut, `"code": "not_found"`) {
		t.Fatalf("failure envelope did not survive json.tool: %q (stderr: %q)", pyOut, pyErr)
	}
}

// ---- S1 (agent contract ergonomics): declarative tooling.agents ----------
//
// tooling.agents is declarative knowledge like tools.allowed: optional
// []object {name, why?, when?}, names unique within the section, strict-
// decoded and read-only. It never creates a grant, never activates an agent,
// never spawns a process and never writes another harness's configuration.

// agentsManifest declares the optional tooling.agents section.
const agentsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

tooling:
  agents:
    - name: reviewer
      why: reviews diffs before landing
      when: before commit
    - name: planner
`

// TestShowAgentsRendersTextAndJSON: `jai_faust show` renders the declared agents
// in the tooling section (text) and carries them additively in --json
// (data.tooling.agents); why/when ride only when declared. Pure read: the
// tree is untouched (invariant 9).
func TestShowAgentsRendersTextAndJSON(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, agentsManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show")
	if r.exit != 0 {
		t.Fatalf("show exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"tooling:",
		"  agents:",
		"    - name: reviewer",
		"      why: reviews diffs before landing",
		"      when: before commit",
		"    - name: planner",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("show text = %q, want it to contain %q", r.stdout, want)
		}
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	rj := runFaust(t, bin, repo, "show", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	tooling, _ := data["tooling"].(map[string]any)
	agents, ok := tooling["agents"].([]any)
	if !ok || len(agents) != 2 {
		t.Fatalf("data.tooling.agents = %v, want two entries", tooling["agents"])
	}
	first, _ := agents[0].(map[string]any)
	if first["name"] != "reviewer" || first["why"] != "reviews diffs before landing" || first["when"] != "before commit" {
		t.Fatalf("agents[0] = %v, want name/why/when as declared", first)
	}
	second, _ := agents[1].(map[string]any)
	if second["name"] != "planner" {
		t.Fatalf("agents[1] = %v, want name planner", second)
	}
	if _, hasWhy := second["why"]; hasWhy {
		t.Fatalf("agents[1] carries why, want it omitted when undeclared: %v", second)
	}
	if _, hasWhen := second["when"]; hasWhen {
		t.Fatalf("agents[1] carries when, want it omitted when undeclared: %v", second)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowAgentsUndeclaredOmitsKey: a manifest without tooling.agents keeps
// the additive key out of --json and out of the text — an undeclared
// manifest's bytes do not move (the preservation gate every additive surface
// in this repository carries).
func TestShowAgentsUndeclaredOmitsKey(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)

	rj := runFaust(t, bin, repo, "show", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	tooling, _ := data["tooling"].(map[string]any)
	if _, present := tooling["agents"]; present {
		t.Fatalf("data.tooling carries agents for a manifest that declares none: %v", tooling)
	}

	rt := runFaust(t, bin, repo, "show")
	if rt.exit != 0 {
		t.Fatalf("show exit = %d, want 0 (stderr: %q)", rt.exit, rt.stderr)
	}
	if strings.Contains(rt.stdout, "\n  agents:") {
		t.Fatalf("show text renders agents for a manifest that declares none: %q", rt.stdout)
	}
}

// TestShowAgentsDuplicateNameExit2: names are unique within tooling.agents
// (the existing duplicate-name validation pattern): a duplicate is
// agent_name_dup, exit 2, fail-closed at decode — and the rejected manifest
// stays byte-identical.
func TestShowAgentsDuplicateNameExit2(t *testing.T) {
	bin := faustBin(t)
	dupManifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

tooling:
  agents:
    - name: reviewer
    - name: reviewer
`
	repo := fixtureRepo(t, dupManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "agent_name_dup") {
		t.Fatalf("stdout = %q, want it to name agent_name_dup", r.stdout)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 {
		t.Fatalf("validate --json exit = %d, want 2 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	if env["data"] != nil {
		t.Fatalf("data must be null on failure: %v", env["data"])
	}
	errObj, _ := env["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	if len(violations) == 0 {
		t.Fatalf("failure carries no violations: %v", env["error"])
	}
	first, _ := violations[0].(map[string]any)
	if first["code"] != "agent_name_dup" {
		t.Fatalf("violations[0].code = %v, want agent_name_dup", first["code"])
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowAgentsStrictDecode: the section is strict-decoded like the rest of
// the document — an unknown key inside an agents entry is unknown_field,
// exit 2, and the rejected manifest stays byte-identical.
func TestShowAgentsStrictDecode(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

tooling:
  agents:
    - name: reviewer
      cost: cheap
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "unknown_field") {
		t.Fatalf("stdout = %q, want unknown_field", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}
