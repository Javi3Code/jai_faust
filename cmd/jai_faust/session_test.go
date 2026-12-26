package main

// Behavior-level golden tests for `jai_faust session [path] [--parent <dir>]
// --json`: the thin read-only CLI surface over the session/ integration
// layer. The command resolves the session document (rules/tools/subagents/
// prompts with nearest-wins override and provenance, capabilities with the
// store-computed grant status, contract_generation) for the repo at [path]
// (default cwd) with an optional --parent manifest.
//
// Contract under test:
//   - --json: stdout is exactly one faust/v1 envelope whose data carries the
//     resolved Session document, serialized as the library returns it.
//   - exit codes from the existing six only: 0 ok, 1 usage, 2 invalid config
//     (bad/missing manifest), 3 not found.
//   - read-only: no writes, no spawns, no network; two runs byte-identical.
//   - text mode (no --json): a compact deterministic rendering.
//   - the command is registered in the served contract: `schema --json` lists
//     a session row.
//   - import boundary: only internal/cli imports the session package;
//     internal/ (except cli) and cmd/ never do.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sessionFixtureManifest declares every section the resolved document
// carries: boundaries (with why text), tools, one tooling agent and two
// prompts. It must pass the strict decoder — the session layer reads it
// through the same manifest parser every core reader uses.
const sessionFixtureManifest = `version: 1
name: session-demo
short: session-demo
purpose: A fixture repository for the jai_faust session read verb.
path: "."
stack:
  - go
boundaries:
  deny_paths:
    - pattern: "secrets/**"
      why: "secrets are owner-only"
  deny_commands:
    - "rm -rf /"
  deny_classes:
    - git_hooks
  protected_paths:
    - "generated/**"
tools:
  allowed:
    - name: rg
      why: "fast search"
      cost: cheap
      when: "always"
  denied:
    - curl
tooling:
  agents:
    - name: helper
      why: "helps with tasks"
      when: "on demand"
prompts:
  - id: p-always
    triggers: ["anything"]
    when: always
    text: "always text"
  - id: p-task
    triggers: ["deploy"]
    when: task_match
    text: "task text"
`

// sessionParentManifest declares the sections a minimal nearest repo lacks,
// so the fallback provenance is observable.
const sessionParentManifest = `version: 1
name: session-parent
short: session-parent
purpose: A parent fixture repository for the jai_faust session read verb.
path: "."
tools:
  allowed:
    - name: git
      why: "version control"
prompts:
  - id: p-parent
    triggers: ["parent"]
    when: always
    text: "parent text"
`

// sessionMinimalManifest declares only boundaries: tools and prompts are
// absent, so they must fall back to the parent.
const sessionMinimalManifest = `version: 1
name: session-minimal
short: session-minimal
purpose: A minimal fixture repository for the jai_faust session read verb.
path: "."
boundaries:
  deny_paths:
    - "mine/**"
`

// TestSessionJSONEnvelopeAndPayload: `session --json <repo>` exits 0 with a
// faust/v1 envelope whose data carries the resolved Session document: the
// repo root, the rules/tools sections with their provenance and counts, the
// subagent with its store-computed grant status, the prompts, the resolved
// capabilities and the contract generation.
func TestSessionJSONEnvelopeAndPayload(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, sessionFixtureManifest)

	r := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr must be empty on success, got %q", r.stderr)
	}
	env := requireEnvelope(t, r)
	if env["schema"] != "faust/v1" || env["command"] != "session" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", r.stdout)
	}
	if data["repo_root"] != repo {
		t.Fatalf("data.repo_root = %v, want %v", data["repo_root"], repo)
	}
	if _, present := data["parent_root"]; present {
		t.Fatalf("data.parent_root must be absent without --parent: %v", data["parent_root"])
	}

	// rules: the boundaries section with provenance and the declared entries.
	rules, _ := data["rules"].(map[string]any)
	if rules == nil {
		t.Fatalf("data.rules missing: %s", r.stdout)
	}
	if src, _ := rules["source"].(map[string]any); src == nil || src["repo"] != "nearest" {
		t.Fatalf("rules.source = %v, want repo nearest", rules["source"])
	}
	denyPaths, _ := rules["deny_paths"].([]any)
	if len(denyPaths) != 1 {
		t.Fatalf("rules.deny_paths = %v, want the one declared entry", rules["deny_paths"])
	}
	dp, _ := denyPaths[0].(map[string]any)
	if dp == nil || dp["pattern"] != "secrets/**" || dp["why"] != "secrets are owner-only" {
		t.Fatalf("rules.deny_paths[0] = %v, want {pattern: secrets/**, why: secrets are owner-only}", denyPaths[0])
	}
	if n, _ := rules["deny_classes"].([]any); len(n) != 1 || n[0] != "git_hooks" {
		t.Fatalf("rules.deny_classes = %v, want [git_hooks]", rules["deny_classes"])
	}

	// tools: the allowlist entry and the denied name.
	tools, _ := data["tools"].(map[string]any)
	if tools == nil {
		t.Fatalf("data.tools missing: %s", r.stdout)
	}
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 1 {
		t.Fatalf("tools.allowed = %v, want the one declared entry", tools["allowed"])
	}
	te, _ := allowed[0].(map[string]any)
	if te == nil || te["name"] != "rg" || te["cost"] != "cheap" {
		t.Fatalf("tools.allowed[0] = %v, want the rg entry", allowed[0])
	}
	denied, _ := tools["denied"].([]any)
	if len(denied) != 1 || denied[0] != "curl" {
		t.Fatalf("tools.denied = %v, want [curl]", tools["denied"])
	}

	// subagents: the declared agent with its store-computed grant status.
	subs, _ := data["subagents"].([]any)
	if len(subs) != 1 {
		t.Fatalf("data.subagents = %v, want the one declared agent", data["subagents"])
	}
	sa, _ := subs[0].(map[string]any)
	if sa == nil || sa["name"] != "helper" || sa["grant_status"] != "not_granted" {
		t.Fatalf("subagents[0] = %v, want helper with grant_status not_granted (hermetic env: no grants file)", subs[0])
	}

	// prompts: both declared prompts, verbatim.
	prompts, _ := data["prompts"].([]any)
	if len(prompts) != 2 {
		t.Fatalf("data.prompts = %v, want the two declared prompts", data["prompts"])
	}
	p0, _ := prompts[0].(map[string]any)
	if p0 == nil || p0["id"] != "p-always" || p0["when"] != "always" {
		t.Fatalf("prompts[0] = %v, want p-always/always", prompts[0])
	}

	// capabilities: the agents/helper capability with its fingerprint and
	// status; every entry carries id/type/name/fingerprint/status/source.
	caps, _ := data["capabilities"].([]any)
	if len(caps) != 1 {
		t.Fatalf("data.capabilities = %v, want exactly agents/helper", data["capabilities"])
	}
	cap, _ := caps[0].(map[string]any)
	if cap == nil || cap["id"] != "agents/helper" || cap["type"] != "agents" || cap["status"] != "not_granted" {
		t.Fatalf("capabilities[0] = %v, want agents/helper not_granted", caps[0])
	}
	if fp, _ := cap["fingerprint"].(string); !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Fatalf("capabilities[0].fingerprint = %v, want sha256:<64 hex>", cap["fingerprint"])
	}
	if src, _ := cap["source"].(map[string]any); src == nil || src["repo"] != "nearest" {
		t.Fatalf("capabilities[0].source = %v, want repo nearest", cap["source"])
	}

	// contract_generation: the computed identifier, never empty.
	if cg, _ := data["contract_generation"].(string); !strings.HasPrefix(cg, "sha256:") {
		t.Fatalf("data.contract_generation = %v, want a sha256: identifier", data["contract_generation"])
	}
}

// TestSessionParentFallbackProvenance: with --parent, sections absent in the
// nearest manifest fall back to the parent and carry the parent provenance;
// sections the nearest declares stay nearest.
func TestSessionParentFallbackProvenance(t *testing.T) {
	bin := faustBin(t)
	nearest := fixtureRepo(t, sessionMinimalManifest)
	parent := fixtureRepo(t, sessionParentManifest)

	r := runFaust(t, bin, t.TempDir(), "session", "--json", "--parent", parent, nearest)
	if r.exit != 0 {
		t.Fatalf("session --parent exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := requireEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", r.stdout)
	}
	if data["parent_root"] != parent {
		t.Fatalf("data.parent_root = %v, want %v", data["parent_root"], parent)
	}
	// rules: the nearest declares boundaries, so nearest wins.
	rules, _ := data["rules"].(map[string]any)
	if src, _ := rules["source"].(map[string]any); src == nil || src["repo"] != "nearest" {
		t.Fatalf("rules.source = %v, want nearest (the nearest declares boundaries)", rules["source"])
	}
	// tools: absent in the nearest, so the parent wins.
	tools, _ := data["tools"].(map[string]any)
	if src, _ := tools["source"].(map[string]any); src == nil || src["repo"] != "parent" {
		t.Fatalf("tools.source = %v, want parent (the nearest declares no tools)", tools["source"])
	}
	if tsrc, _ := tools["source"].(map[string]any); tsrc == nil || tsrc["path"] != filepath.Join(parent, "jai_faust.yml") {
		t.Fatalf("tools.source.path = %v, want the parent manifest path", tools["source"])
	}
	// prompts: absent in the nearest, so the parent's prompt is served.
	prompts, _ := data["prompts"].([]any)
	if len(prompts) != 1 {
		t.Fatalf("data.prompts = %v, want the one parent prompt", data["prompts"])
	}
	p0, _ := prompts[0].(map[string]any)
	if p0 == nil || p0["id"] != "p-parent" {
		t.Fatalf("prompts[0] = %v, want p-parent", prompts[0])
	}
	if src, _ := p0["source"].(map[string]any); src == nil || src["repo"] != "parent" {
		t.Fatalf("prompts[0].source = %v, want parent", p0["source"])
	}
}

// TestSessionRepeatedRunIsByteIdentical: invariant 5 — two invocations against
// the same inputs produce the same bytes and the same exit code.
func TestSessionRepeatedRunIsByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, sessionFixtureManifest)
	work := t.TempDir()

	first := runFaust(t, bin, work, "session", "--json", repo)
	second := runFaust(t, bin, work, "session", "--json", repo)
	if first.exit != 0 || second.exit != 0 {
		t.Fatalf("exit codes = %d, %d, want 0, 0", first.exit, second.exit)
	}
	if first.stdout != second.stdout {
		t.Fatalf("repeated session is not byte-identical:\nfirst:  %s\nsecond: %s", first.stdout, second.stdout)
	}
}

// TestSessionReadOnlyLeavesTreeByteIdentical: the command is a pure read —
// the scanned repo, the grants file and the state dir are byte-identical
// after two runs, and the state dir gains nothing.
func TestSessionReadOnlyLeavesTreeByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, sessionFixtureManifest)
	work := t.TempDir()

	state := filepath.Join(work, "state")
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "sentinel.json"), []byte(`{"kept":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	grants := filepath.Join(work, "grants.yml")
	const grantsContent = "version: 1\ngrants: {}\n"
	if err := os.WriteFile(grants, []byte(grantsContent), 0o600); err != nil {
		t.Fatal(err)
	}

	beforeRepo := snapshot(t, repo)
	beforeWork := snapshot(t, work)

	r := runFaustExtra(t, bin, work,
		[]string{"FAUST_GRANTS=" + grants},
		"session", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	r2 := runFaustExtra(t, bin, work,
		[]string{"FAUST_GRANTS=" + grants},
		"session", "--json", repo)
	if r2.exit != 0 || r2.stdout != r.stdout {
		t.Fatalf("second session run exit = %d, stdout identical = %v", r2.exit, r2.stdout == r.stdout)
	}

	afterRepo := snapshot(t, repo)
	afterWork := snapshot(t, work)
	if len(beforeRepo) != len(afterRepo) {
		t.Fatalf("scanned repo changed: before %d entries, after %d", len(beforeRepo), len(afterRepo))
	}
	for k, v := range beforeRepo {
		if afterRepo[k] != v {
			t.Errorf("scanned repo changed at %q", k)
		}
	}
	if len(beforeWork) != len(afterWork) {
		t.Fatalf("work tree changed: before %d entries, after %d", len(beforeWork), len(afterWork))
	}
	for k, v := range beforeWork {
		if afterWork[k] != v {
			t.Errorf("work tree changed at %q", k)
		}
	}
	grantsBytes, err := os.ReadFile(grants)
	if err != nil {
		t.Fatal(err)
	}
	if string(grantsBytes) != grantsContent {
		t.Fatalf("grants.yml is not byte-identical after session:\n%s", grantsBytes)
	}
}

// TestSessionExitCodes: 0 ok, 1 usage, 2 invalid config, 3 not found — the
// existing six, no new code.
func TestSessionExitCodes(t *testing.T) {
	bin := faustBin(t)

	// 3 not_found: no manifest at the addressed directory.
	empty := t.TempDir()
	r := runFaust(t, bin, t.TempDir(), "session", "--json", empty)
	if r.exit != 3 {
		t.Fatalf("session on a dir without jai_faust.yml exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	env := requireEnvelope(t, r)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error = %v, want code not_found", env["error"])
	}
	if env["data"] != nil {
		t.Fatalf("data must be null on the failure envelope: %v", env["data"])
	}

	// 2 config_invalid: a manifest this binary rejects (unknown field).
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, "jai_faust.yml"),
		[]byte(sessionFixtureManifest+"bogus_field: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = runFaust(t, bin, t.TempDir(), "session", "--json", bad)
	if r.exit != 2 {
		t.Fatalf("session on an invalid manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	env = requireEnvelope(t, r)
	errObj, _ = env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error = %v, want code config_invalid", env["error"])
	}

	// 2 config_invalid: --parent names a directory without a manifest.
	repo := fixtureRepo(t, sessionMinimalManifest)
	noParent := t.TempDir()
	r = runFaust(t, bin, t.TempDir(), "session", "--json", "--parent", noParent, repo)
	if r.exit != 2 {
		t.Fatalf("session with a parent without a manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	env = requireEnvelope(t, r)
	errObj, _ = env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error = %v, want code config_invalid", env["error"])
	}

	// 1 usage: too many positional arguments.
	r = runFaust(t, bin, t.TempDir(), "session", "--json", repo, "extra")
	if r.exit != 1 {
		t.Fatalf("session with two paths exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
	}

	// 1 usage: an unknown flag.
	r = runFaust(t, bin, t.TempDir(), "session", "--json", "--bogus", repo)
	if r.exit != 1 {
		t.Fatalf("session with an unknown flag exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
	}

	// 1 usage: --parent belongs to session alone — validate refuses it.
	r = runFaust(t, bin, t.TempDir(), "validate", "--parent", repo)
	if r.exit != 1 {
		t.Fatalf("validate --parent exit = %d, want 1 (the flag is session-only)", r.exit)
	}
}

// TestSessionTextRenderingDeterministic: without --json the command prints a
// compact deterministic text rendering — the session/parent/rules/tools/
// subagents/prompts/capabilities/contract_generation lines — and two runs are
// byte-identical. The exact rendering is part of the contract.
func TestSessionTextRenderingDeterministic(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, sessionFixtureManifest)
	work := t.TempDir()

	r := runFaust(t, bin, work, "session", repo)
	if r.exit != 0 {
		t.Fatalf("session text exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	if len(lines) != 8 {
		t.Fatalf("text rendering has %d lines, want 8:\n%s", len(lines), r.stdout)
	}
	if lines[0] != "session: "+repo {
		t.Fatalf("first line = %q, want %q", lines[0], "session: "+repo)
	}
	if lines[1] != "parent: -" {
		t.Fatalf("second line = %q, want %q", lines[1], "parent: -")
	}
	if lines[2] != "rules: source=nearest deny_paths=1 deny_commands=1 deny_classes=1 protected_paths=1" {
		t.Fatalf("rules line = %q", lines[2])
	}
	if lines[3] != "tools: source=nearest allowed=1 denied=1" {
		t.Fatalf("tools line = %q", lines[3])
	}
	if lines[4] != "subagents: helper=not_granted" {
		t.Fatalf("subagents line = %q", lines[4])
	}
	if lines[5] != "prompts: p-always:always, p-task:task_match" {
		t.Fatalf("prompts line = %q", lines[5])
	}
	if !strings.HasPrefix(lines[6], "capabilities: agents/helper=not_granted") {
		t.Fatalf("capabilities line = %q, want it to start with %q", lines[6], "capabilities: agents/helper=not_granted")
	}
	if !strings.HasPrefix(lines[7], "contract_generation: sha256:") {
		t.Fatalf("contract_generation line = %q", lines[7])
	}

	second := runFaust(t, bin, work, "session", repo)
	if second.exit != 0 || second.stdout != r.stdout {
		t.Fatalf("text session is not byte-identical:\nfirst:  %s\nsecond: %s", r.stdout, second.stdout)
	}
}

// TestSessionSchemaServesSessionRow: the served contract lists every command —
// `schema --json` carries a session row with its flags and read class.
func TestSessionSchemaServesSessionRow(t *testing.T) {
	bin := faustBin(t)

	r := runFaust(t, bin, t.TempDir(), "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema --json exit = %d, want 0", r.exit)
	}
	env := requireEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	found := false
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if cm == nil || cm["name"] != "session" {
			continue
		}
		found = true
		if cm["class"] != "read" {
			t.Fatalf("session class = %v, want read", cm["class"])
		}
		flags, _ := cm["flags"].([]any)
		joined := strings.Join(func() []string {
			out := make([]string, 0, len(flags))
			for _, f := range flags {
				s, _ := f.(string)
				out = append(out, s)
			}
			return out
		}(), " ")
		if !strings.Contains(joined, "--json") || !strings.Contains(joined, "--parent") {
			t.Fatalf("session flags = %q, want --json and --parent", joined)
		}
		if desc, _ := cm["description"].(string); desc == "" {
			t.Fatal("session description is empty")
		}
	}
	if !found {
		t.Fatalf("the served command tree has no session row: %v", data["commands"])
	}
}

// TestSessionImportBoundary: the CLI is the wiring surface — internal/cli may
// import the session package; internal/ (except cli) and cmd/ must not.
func TestSessionImportBoundary(t *testing.T) {
	repoRoot := faustRepoRoot(t)
	// Built from parts so this test file itself does not carry the literal
	// import path (the boundary scan below would flag it).
	const importPath = "\"github.com/Javi3Code/jai_faust/v2/" + "session\""

	// internal/cli owns the one import.
	cliFile := filepath.Join(repoRoot, "internal", "cli", "session.go")
	src, err := os.ReadFile(cliFile)
	if err != nil {
		t.Fatalf("internal/cli/session.go must exist: %v", err)
	}
	if !strings.Contains(string(src), importPath) {
		t.Fatalf("internal/cli/session.go must import the session package: %s", cliFile)
	}

	// Nothing else under internal/ (except cli) and nothing under cmd/ imports it.
	for _, root := range []string{
		filepath.Join(repoRoot, "internal"),
		filepath.Join(repoRoot, "cmd"),
	} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p == filepath.Join(repoRoot, "internal", "cli") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(string(b), importPath) {
				t.Errorf("%s imports the session package; only internal/cli may", p)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestSessionEnvelopeIsOneJSONDocument: the --json surface is exactly one
// faust/v1 document on stdout, with the always-present envelope members.
func TestSessionEnvelopeIsOneJSONDocument(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, sessionFixtureManifest)

	r := runFaust(t, bin, t.TempDir(), "session", "--json", repo)
	if r.exit != 0 {
		t.Fatalf("session --json exit = %d, want 0", r.exit)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema", "command", "ok", "data", "warnings", "error", "meta", "next"} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("envelope member %q missing: %s", key, r.stdout)
		}
	}
	if _, ok := doc["warnings"].([]any); !ok {
		t.Fatalf("warnings must be a JSON array: %s", r.stdout)
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta == nil || meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", doc["meta"])
	}
}
