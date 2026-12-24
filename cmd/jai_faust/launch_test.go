package main

// launch command tests (v5 provisioning W4a of odd/tasks/faust-v5-provisioning.md,
// D1/D2, S1-S5): `jai_faust launch <name>` is the grant-gated spawn of one declared
// agent.
//
// The rules pinned here:
//   - L1: resolve tooling.agents[].name == <name>; an agent without cmd is exit 2;
//     an unknown agent name is exit 2; spawn via sh -c (invariant 11) in the
//     declared cwd with whitelisted env; --dry-run renders the provisioning
//     document with no spawn; --json is one document with meta.exit_code mirroring
//     the exit code.
//   - Grant gate BEFORE any side effect: absent / stale / expired agents/<name>
//     grant exits 5 with no spawn, no pidfile, no state-dir document and no
//     runnable grant text in next (S28.1).
//   - L2: the provisioning document is written into the machine state dir only and
//     its path is passed to the child via FAUST_PROVISIONING; no other harness's
//     configuration file is written.
//   - L3: pidfile + command fingerprint idempotency (the up precedent): a second
//     launch with a matching fingerprint is a no-op exit 0 that spawns nothing; a
//     changed declaration is refused (exit 5) until re-granted.
//   - Prompt selection at launch (parent decision D, W4a): include every prompt
//     with when==always; include when==task_match only when --task is supplied and
//     a lowercase-substring trigger matches the task; exclude when==check_failed;
//     triggers and when ride as declared metadata.
//
// Hermetic: every test gets its own HOME, config dir, state dir and repo temp dir.
// Real processes are spawned only through the manifest's own cmd strings (sh
// exists per invariant 11); pid liveness is verified with kill -0.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// launchManifest builds a manifest declaring one launchable agent (worker) with a
// cmd that drops a marker file, a tools allowlist, a context.docs path and three
// prompts covering the three when values. markerPath is where the agent's cmd
// writes its marker, so a test can prove whether the child actually ran.
func launchManifest(t *testing.T, markerPath string) string {
	t.Helper()
	return fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust launch tests.
path: "."
tooling:
  agents:
    - name: worker
      why: does the work
      when: on demand
      cmd: echo LAUNCHED-worker > %s; sleep 60
      cwd: "."
      env:
        MODE: test
tools:
  allowed:
    - name: go
    - name: git
context:
  docs:
    - README.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook before touching production.
  - id: always-rules
    triggers: [anything]
    when: always
    text: Follow the repo contract.
  - id: fail-help
    triggers: [fail]
    when: check_failed
    text: Remediate the failure.
`, markerPath)
}

// launchRepo builds the fixture repo: the manifest plus the context.docs file the
// containment rule requires to exist.
func launchRepo(t *testing.T, markerPath string) string {
	t.Helper()
	dir := fixtureRepo(t, launchManifest(t, markerPath))
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# demo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// agentStateDir lists the files under <state>/agents (the launch state dir).
func agentStateFiles(t *testing.T, env []string) []string {
	t.Helper()
	dir := filepath.Join(stateDirOf(env), "agents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func markerExists(markerPath string) bool {
	_, err := os.Stat(markerPath)
	return err == nil
}

// launchDocumentOf pulls data.document out of a launch envelope.
func launchDocumentOf(t *testing.T, r runResult) map[string]any {
	t.Helper()
	data := envelopeData(t, r)
	doc, _ := data["document"].(map[string]any)
	if doc == nil {
		t.Fatalf("data.document missing: %v", data)
	}
	return doc
}

func promptIDs(doc map[string]any) []string {
	rows, _ := doc["prompts"].([]any)
	var out []string
	for _, row := range rows {
		m, _ := row.(map[string]any)
		id, _ := m["id"].(string)
		out = append(out, id)
	}
	return out
}

// ---- L1: a granted launch spawns the agent, writes pidfile + provisioning doc ----

func TestLaunchStartsAgentWritesPidfileAndProvisioningDoc(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if r.exit != 0 {
		t.Fatalf("launch exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["agent"] != "worker" {
		t.Fatalf("data.agent = %v, want worker", data["agent"])
	}
	if data["action"] != "started" {
		t.Fatalf("data.action = %v, want started: %v", data["action"], data)
	}
	if data["changed"] != true {
		t.Fatalf("data.changed must be true on a fresh launch: %v", data)
	}
	pid := data["pid"].(float64)
	if pid <= 0 {
		t.Fatalf("pid must be > 0: %v", data)
	}
	if !pidAlive(int(pid)) {
		t.Fatalf("process %d not alive after launch", int(pid))
	}
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// The child actually ran: the marker file exists.
	waitFor(t, func() bool { return markerExists(marker) }, "agent cmd must run (marker file)")

	// pidfile + provisioning doc live under <state>/agents.
	files := agentStateFiles(t, env)
	var pidCount, docCount int
	for _, f := range files {
		if strings.HasSuffix(f, ".pid") {
			pidCount++
		}
		if strings.HasSuffix(f, ".provisioning.json") {
			docCount++
		}
	}
	if pidCount != 1 {
		t.Fatalf("expected exactly 1 pidfile, got %v", files)
	}
	if docCount != 1 {
		t.Fatalf("expected exactly 1 provisioning doc, got %v", files)
	}

	// data.provisioning_path points at the doc, and the doc carries the declared
	// provisioning content with the always prompt selected (no --task).
	provPath, _ := data["provisioning_path"].(string)
	if provPath == "" {
		t.Fatalf("data.provisioning_path missing: %v", data)
	}
	raw, err := os.ReadFile(provPath)
	if err != nil {
		t.Fatalf("cannot read provisioning doc at %s: %v", provPath, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("provisioning doc is not JSON: %v", err)
	}
	if doc["agent"] != "worker" {
		t.Fatalf("doc.agent = %v, want worker", doc["agent"])
	}
	tools, _ := doc["tools"].([]any)
	if len(tools) != 2 || tools[0] != "git" || tools[1] != "go" {
		t.Fatalf("doc.tools must be the sorted allowlist [git go], got %v", doc["tools"])
	}
	paths, _ := doc["paths"].([]any)
	if len(paths) != 1 || paths[0] != "README.md" {
		t.Fatalf("doc.paths must be [README.md], got %v", doc["paths"])
	}
	ids := promptIDs(doc)
	if len(ids) != 1 || ids[0] != "always-rules" {
		t.Fatalf("without --task only the always prompt is selected, got %v", ids)
	}
	// The data.document mirrors the written doc.
	if ids := promptIDs(launchDocumentOf(t, r)); len(ids) != 1 || ids[0] != "always-rules" {
		t.Fatalf("data.document prompts wrong: %v", ids)
	}
}

// ---- grant gate: absent grant exits 5 with no side effect ----

func TestLaunchAbsentGrantExit5NoSideEffects(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	// No grant: the agents/worker capability is not granted.

	r := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if r.exit != 5 {
		t.Fatalf("launch without grant exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v", err)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 5 {
		t.Fatalf("meta.exit_code must mirror 5: %v", envDoc["meta"])
	}
	// S28.1: next carries an ask-the-human entry with NO runnable command.
	next, _ := envDoc["next"].([]any)
	if len(next) == 0 {
		t.Fatalf("next must carry the ask-the-human entry: %v", envDoc["next"])
	}
	for _, n := range next {
		row, _ := n.(map[string]any)
		if row["command"] != nil {
			t.Fatalf("a refusal must not hand a runnable grant command in next: %v", row)
		}
		if row["by"] != "user" {
			t.Fatalf("next entry must be by user: %v", row)
		}
	}
	// No child process, no pidfile, no state-dir document.
	waitFor(t, func() bool { return !markerExists(marker) }, "marker must stay absent")
	if markerExists(marker) {
		t.Fatalf("agent must NOT run without a grant")
	}
	if files := agentStateFiles(t, env); len(files) != 0 {
		t.Fatalf("absent grant must write no pidfile and no provisioning doc, got %v", files)
	}
}

// ---- grant gate: an expired grant exits 5 grant_expired with no side effect ----

func TestLaunchExpiredGrantExit5(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)

	// Grant the agent with an expiry already in the past: at consumption the
	// grant is expired, not granted (the static check, no daemon).
	g := runIn(t, bin, repo, env, "grant", "--allow", "agents/worker", "--expires-in", "1ns", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow agents/worker exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	r := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if r.exit != 5 {
		t.Fatalf("launch with expired grant exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v", err)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "grant_expired" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "agents/worker") {
		t.Fatalf("grant_expired message %q does not name agents/worker", msg)
	}
	// No child process, no pidfile, no state-dir document.
	if markerExists(marker) {
		t.Fatalf("agent must NOT run with an expired grant")
	}
	if files := agentStateFiles(t, env); len(files) != 0 {
		t.Fatalf("expired grant must write no pidfile and no provisioning doc, got %v", files)
	}
}

// ---- L3/D1: --dry-run renders the document, spawns nothing, needs no grant ----

func TestLaunchDryRunSpawnsNothingAndWritesNothing(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "worker", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run launch exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["dry_run"] != true {
		t.Fatalf("data.dry_run must be true: %v", data)
	}
	if data["action"] != "would_start" {
		t.Fatalf("dry-run action = %v, want would_start: %v", data["action"], data)
	}
	if data["changed"] != false {
		t.Fatalf("dry-run changed must be false: %v", data)
	}
	// The document is rendered (always prompt only, no --task).
	ids := promptIDs(launchDocumentOf(t, r))
	if len(ids) != 1 || ids[0] != "always-rules" {
		t.Fatalf("dry-run document prompts wrong: %v", ids)
	}
	// No spawn, no pidfile, no state-dir document.
	if markerExists(marker) {
		t.Fatalf("dry-run must NOT spawn the agent")
	}
	if files := agentStateFiles(t, env); len(files) != 0 {
		t.Fatalf("dry-run must write no pidfile and no provisioning doc, got %v", files)
	}
}

func TestLaunchDryRunNeedsNoGrant(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	// No grant: --dry-run still renders (it needs no grant, the up precedent).

	r := runIn(t, bin, repo, env, "launch", "worker", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run without grant exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	if data["dry_run"] != true || data["action"] != "would_start" {
		t.Fatalf("dry-run data wrong: %v", data)
	}
	if markerExists(marker) {
		t.Fatalf("dry-run must NOT spawn the agent")
	}
	if files := agentStateFiles(t, env); len(files) != 0 {
		t.Fatalf("dry-run must write nothing, got %v", files)
	}
}

// ---- prompt selection: --task drives task_match prompts ----

func TestLaunchTaskMatchPromptSelection(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	// --task "deploy the api": the deploy-help trigger ("deploy") matches, so
	// deploy-help + always-rules are selected; fail-help (check_failed) is not.
	r := runIn(t, bin, repo, env, "launch", "worker", "--dry-run", "--task", "deploy the api", "--json")
	if r.exit != 0 {
		t.Fatalf("launch --task exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	ids := promptIDs(launchDocumentOf(t, r))
	if len(ids) != 2 || ids[0] != "deploy-help" || ids[1] != "always-rules" {
		t.Fatalf("--task deploy must select [deploy-help always-rules], got %v", ids)
	}
	// triggers and when ride as declared metadata.
	doc := launchDocumentOf(t, r)
	rows, _ := doc["prompts"].([]any)
	first, _ := rows[0].(map[string]any)
	if first["when"] != "task_match" {
		t.Fatalf("prompt when must ride as declared metadata: %v", first)
	}
	triggers, _ := first["triggers"].([]any)
	if len(triggers) != 1 || triggers[0] != "deploy" {
		t.Fatalf("prompt triggers must ride as declared metadata: %v", first)
	}

	// --task "lint the code": no trigger matches, so only always-rules.
	r2 := runIn(t, bin, repo, env, "launch", "worker", "--dry-run", "--task", "lint the code", "--json")
	if r2.exit != 0 {
		t.Fatalf("launch --task lint exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	if ids := promptIDs(launchDocumentOf(t, r2)); len(ids) != 1 || ids[0] != "always-rules" {
		t.Fatalf("--task lint must select only [always-rules], got %v", ids)
	}
}

// ---- L1: config refusals ----

func TestLaunchUnknownAgentExit2(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "nosuch", "--json")
	if r.exit != 2 {
		t.Fatalf("launch nosuch exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	if markerExists(marker) {
		t.Fatalf("unknown agent must not spawn anything")
	}
}

func TestLaunchAgentWithoutCmdExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: agent without a spawn command.
path: "."
tooling:
  agents:
    - name: ghost
      why: declares no cmd
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "ghost", "--json")
	if r.exit != 2 {
		t.Fatalf("launch ghost (no cmd) exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
}

// ---- L3: idempotency — a second launch with a matching fingerprint is a no-op ----

func TestLaunchTwiceStartsExactlyOneProcess(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	first := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if first.exit != 0 {
		t.Fatalf("first launch exit = %d (stdout: %q)", first.exit, first.stdout)
	}
	pid1 := envelopeData(t, first)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })

	second := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if second.exit != 0 {
		t.Fatalf("second launch exit = %d, want 0 (stdout: %q)", second.exit, second.stdout)
	}
	data := envelopeData(t, second)
	if data["action"] != "already_running" {
		t.Fatalf("second launch action = %v, want already_running: %v", data["action"], data)
	}
	if data["changed"] != false {
		t.Fatalf("second launch changed must be false: %v", data)
	}
	if data["pid"].(float64) != pid1 {
		t.Fatalf("second launch pid = %v, want the same pid %v", data["pid"], pid1)
	}
	// Still exactly one pidfile and one provisioning doc: nothing was spawned a
	// second time (the log streams are the single child's).
	var pidCount, docCount int
	for _, f := range agentStateFiles(t, env) {
		if strings.HasSuffix(f, ".pid") {
			pidCount++
		}
		if strings.HasSuffix(f, ".provisioning.json") {
			docCount++
		}
	}
	if pidCount != 1 || docCount != 1 {
		t.Fatalf("expected 1 pidfile + 1 doc after two launches, got pid=%d doc=%d: %v", pidCount, docCount, agentStateFiles(t, env))
	}
}

// ---- L3: a changed declaration is refused (exit 5) until re-granted ----

func TestLaunchChangedDeclarationRefusedUntilRegranted(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	first := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if first.exit != 0 {
		t.Fatalf("first launch exit = %d (stdout: %q)", first.exit, first.stdout)
	}
	pid1 := envelopeData(t, first)["pid"].(float64)
	t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })

	// Change the spawn command: the agents/worker fingerprint changes, so the
	// existing grant no longer matches and launch is refused (fail-closed drift).
	changed := strings.Replace(launchManifest(t, marker),
		"echo LAUNCHED-worker >", "echo CHANGED-worker >", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if r.exit != 5 {
		t.Fatalf("launch after cmd change exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	// The old child is untouched (not signalled): still alive.
	if !pidAlive(int(pid1)) {
		t.Fatalf("the running agent %d must NOT be signalled on a declaration change", int(pid1))
	}
}

// ---- OQ4: launch resolves inheritance — a child with `inherits` and no own
// cmd launches under the parent's cmd (previously exit 2 "declares no cmd").
// findAgent resolves the EFFECTIVE declaration via manifest.ResolveAgentSpecs
// before anything else; the missing-cmd exit 2 stays, but only after
// resolution.

func TestLaunchInheritsParentCmd(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	manifest := fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: inheritance launch test.
path: "."
tooling:
  agents:
    - name: parent
      why: the base declaration
      cmd: echo LAUNCHED-parent > %s; sleep 60
      cwd: "."
    - name: child
      inherits: parent
`, marker)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "child", "--json")
	if r.exit != 0 {
		t.Fatalf("launch child (inherits, no own cmd) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["agent"] != "child" {
		t.Fatalf("data.agent = %v, want child", data["agent"])
	}
	if data["action"] != "started" {
		t.Fatalf("data.action = %v, want started: %v", data["action"], data)
	}
	pid := data["pid"].(float64)
	if pid <= 0 {
		t.Fatalf("pid must be > 0: %v", data)
	}
	t.Cleanup(func() { syscall.Kill(int(pid), syscall.SIGKILL) })

	// The child actually ran under the PARENT's cmd: the marker file exists.
	waitFor(t, func() bool { return markerExists(marker) }, "inherited agent cmd must run (marker file)")

	// The provisioning document carries the EFFECTIVE declaration: the
	// parent's cmd verbatim and the parent's why (the child declares none).
	doc := launchDocumentOf(t, r)
	if doc["cmd"] != fmt.Sprintf("echo LAUNCHED-parent > %s; sleep 60", marker) {
		t.Fatalf("doc.cmd = %v, want the inherited parent cmd", doc["cmd"])
	}
	if doc["why"] != "the base declaration" {
		t.Fatalf("doc.why = %v, want the inherited parent why", doc["why"])
	}
	if doc["agent"] != "child" {
		t.Fatalf("doc.agent = %v, want child (identity is always the child's)", doc["agent"])
	}

	// The pidfile is keyed by the child, not the parent.
	files := agentStateFiles(t, env)
	var pidCount int
	for _, f := range files {
		if strings.HasSuffix(f, ".pid") {
			pidCount++
		}
	}
	if pidCount != 1 {
		t.Fatalf("expected exactly 1 pidfile, got %v", files)
	}
}

// ---- OQ4/S5: fail-closed staleness — editing the agent-spec members
// (constraints, capabilities, references, id) of a granted agent changes the
// agents/<name> fingerprint: the next launch exits 5 capability_not_granted
// with no spawn (the marker is not rewritten) and the old child untouched.

func TestLaunchAgentSpecEditStalesGrantExit5NoSpawn(t *testing.T) {
	cases := []struct {
		name string
		edit func(string) string
	}{
		{"constraints", func(s string) string {
			return strings.Replace(s, "      cwd: \".\"\n      env:",
				"      cwd: \".\"\n      constraints:\n        deny_paths:\n          - secrets/**\n      env:", 1)
		}},
		{"capabilities", func(s string) string {
			return strings.Replace(s, "      when: on demand\n",
				"      when: on demand\n      capabilities:\n        - git\n", 1)
		}},
		{"references", func(s string) string {
			return strings.Replace(s, "      when: on demand\n",
				"      when: on demand\n      references:\n        - README.md\n", 1)
		}},
		{"id", func(s string) string {
			return strings.Replace(s, "      when: on demand\n",
				"      when: on demand\n      id: worker-v1\n", 1)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := faustBin(t)
			marker := filepath.Join(t.TempDir(), "launched.txt")
			// Append-mode marker: a second spawn would add a line, so the
			// marker content proves whether the agent ran again.
			manifest := strings.Replace(launchManifest(t, marker), "echo LAUNCHED-worker >", "echo LAUNCHED-worker >>", 1)
			repo := fixtureRepo(t, manifest)
			if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# demo\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			env := runtimeEnv(t)
			grantAll(t, bin, repo, env)

			first := runIn(t, bin, repo, env, "launch", "worker", "--json")
			if first.exit != 0 {
				t.Fatalf("first launch exit = %d (stdout: %q)", first.exit, first.stdout)
			}
			pid1 := envelopeData(t, first)["pid"].(float64)
			t.Cleanup(func() { syscall.Kill(int(pid1), syscall.SIGKILL) })
			waitFor(t, func() bool { return markerExists(marker) }, "agent cmd must run (marker file)")
			before, err := os.ReadFile(marker)
			if err != nil {
				t.Fatal(err)
			}

			changed := tc.edit(manifest)
			if changed == manifest {
				t.Fatalf("%s: the fixture no longer contains the text this case edits", tc.name)
			}
			if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
				t.Fatal(err)
			}

			r := runIn(t, bin, repo, env, "launch", "worker", "--json")
			if r.exit != 5 {
				t.Fatalf("launch after %s edit exit = %d, want 5 (stdout: %q)", tc.name, r.exit, r.stdout)
			}
			var envDoc map[string]any
			json.Unmarshal([]byte(r.stdout), &envDoc)
			errObj, _ := envDoc["error"].(map[string]any)
			if errObj == nil || errObj["code"] != "capability_not_granted" {
				t.Fatalf("error.code wrong: %v", envDoc["error"])
			}
			// No spawn: the marker was not rewritten.
			after, err := os.ReadFile(marker)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(before) {
				t.Fatalf("%s edit: the agent must NOT spawn again (marker %q -> %q)", tc.name, before, after)
			}
			// The old child is untouched (not signalled): still alive.
			if !pidAlive(int(pid1)) {
				t.Fatalf("the running agent %d must NOT be signalled on a declaration change", int(pid1))
			}
		})
	}
}

// ---- spawn failure exits 4 (a cwd that cannot be entered) ----

func TestLaunchSpawnFailureExit4(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	manifest := fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: agent whose cwd cannot be entered.
path: "."
tooling:
  agents:
    - name: lost
      cmd: echo %s
      cwd: no-such-dir
`, marker)
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "launch", "lost", "--json")
	if r.exit != 4 {
		t.Fatalf("launch with bad cwd exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error.code wrong: %v", envDoc["error"])
	}
	// No pidfile and no provisioning doc left behind.
	if files := agentStateFiles(t, env); len(files) != 0 {
		t.Fatalf("failed launch must leave no pidfile and no provisioning doc, got %v", files)
	}
}

// ---- L1: --json meta.exit_code mirrors the exit code on every outcome ----

func TestLaunchJSONMetaExitCodeMirrors(t *testing.T) {
	bin := faustBin(t)
	marker := filepath.Join(t.TempDir(), "launched.txt")
	repo := launchRepo(t, marker)
	env := runtimeEnv(t)

	// Absent grant: exit 5, meta.exit_code 5.
	r := runIn(t, bin, repo, env, "launch", "worker", "--json")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5", r.exit)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != float64(r.exit) {
		t.Fatalf("meta.exit_code %v must mirror exit %d", meta["exit_code"], r.exit)
	}
}

// ---- PRESERVE: the shared --task flag still works for show and plan ----

func TestLaunchTaskFlagPreservesShowTask(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: show --task preserve test.
path: "."
context:
  tasks:
    - id: deploy-route
      triggers: [deploy]
      sections: [commands]
commands:
  test: go test ./...
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "show", "--task", "deploy the api", "--json")
	if r.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	if data["route"] != "deploy-route" {
		t.Fatalf("show --task route = %v, want deploy-route: %v", data["route"], data)
	}
}

func TestLaunchTaskFlagPreservesPlanTask(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: plan --task preserve test.
path: "."
context:
  tasks:
    - id: deploy-route
      triggers: [deploy]
      sections: [commands]
commands:
  test: go test ./...
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "plan", "--task", "deploy the api", "--json")
	if r.exit != 0 {
		t.Fatalf("plan --task exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	if data["task_slice"] == nil {
		t.Fatalf("plan --task must embed data.task_slice: %v", data)
	}
}

// ---- PRESERVE: plan capability rows for non-provisioning types are unchanged ----

func TestPlanCapabilitySummaryNonAgentsUnchanged(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: plan summary preserve test.
path: "."
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	var mcpRow map[string]any
	for _, c := range caps {
		row, _ := c.(map[string]any)
		if row["id"] == "mcp/demo" {
			mcpRow = row
		}
	}
	if mcpRow == nil {
		t.Fatalf("mcp/demo capability missing: %v", caps)
	}
	summary, _ := mcpRow["summary"].(string)
	if !strings.Contains(summary, "never loads") {
		t.Fatalf("mcp summary must still say 'never loads': %q", summary)
	}
}
