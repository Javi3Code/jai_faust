package main

// plan_test.go — goldens for `jai_faust plan` (S3-S6 of the faust-agent-baseline
// batch). Every test goes through the public CLI: the built binary, a fixture
// repository, and an isolated grants file (FAUST_GRANTS) and state dir
// (--state), so the real home dir is never read or written. `plan` is a pure
// read (invariant 9): it loads nothing, executes nothing, writes nothing and
// makes no network call — the tests pin that with byte-identical reruns,
// unchanged grants bytes, an unchanged repository snapshot and an untouched
// state dir.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/schema"
)

// planFixtureManifest declares one service, two MCP servers, a skill, a
// model hint, permissions, the declarative tools section, a context route,
// boundaries on all four sides and two declared checks — enough for every
// field of the resolved plan to be observed.
const planFixtureManifest = `version: 1
name: demo
short: demo
purpose: Fixture repository for the jai_faust plan command.
path: "."
stack:
  - go
commands:
  build: go build ./...
  test: go test ./...
services:
  - name: api
    cmd: "sleep 30"
    readiness:
      port: 45873
boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "git push --force"
  deny_classes:
    - git_hooks
  protected_paths:
    - "go.sum"
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
    - name: other
      transport: http
      url: "http://127.0.0.1:9/"
  skills:
    - skills/demo.md
  model:
    hint: "local"
    reason: "cheapest path"
  permissions:
    allow:
      - go
    deny:
      - docker
tools:
  allowed:
    - name: rg
      cost: cheap
  denied:
    - rm
context:
  tasks:
    - id: build-task
      triggers: ["build"]
      sections: ["commands"]
verification:
  checks:
    - echo one
    - echo two
`

// planFixtureRepo builds the fixture repository: the manifest plus the skill
// file the tooling section declares (containment requires it to exist).
func planFixtureRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t, planFixtureManifest)
	if err := os.MkdirAll(filepath.Join(dir, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills", "demo.md"), []byte("# demo skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// runPlanCLI runs the built binary with the hermetic env plus an isolated
// grants file and state dir, so nothing touches the real home. The --state
// flag pins the state dir even though `plan` never writes one: the tests
// assert the dir stays untouched.
func runPlanCLI(t *testing.T, bin, repo, grants, state string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, append([]string{"--state", state}, args...)...)
	cmd.Dir = repo
	cmd.Env = append(hermeticEnv(t), "FAUST_GRANTS="+grants)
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

// seedPlanGrants grants one MCP capability actively and one with an expiry of
// one nanosecond: RFC3339 truncates it to the current second, which is never
// after the clock at read time, so the entry is deterministically expired by
// the time `plan` classifies it. Both go through the public grant command, so
// the file is written 0600 with the real fingerprints.
func seedPlanGrants(t *testing.T, bin, repo, grants, state string) {
	t.Helper()
	for _, args := range [][]string{
		{"grant", "--allow", "mcp/demo"},
		{"grant", "--allow", "mcp/other", "--expires-in", "1ns"},
	} {
		r := runPlanCLI(t, bin, repo, grants, state, args...)
		if r.exit != 0 {
			t.Fatalf("%v exit = %d, want 0 (stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
	}
	info, err := os.Stat(grants)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("seeded grants file mode = %04o, want 0600", info.Mode().Perm())
	}
}

// planCapabilityByID indexes data.capabilities by id.
func planCapabilityByID(t *testing.T, env map[string]any) map[string]map[string]any {
	t.Helper()
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	caps, ok := data["capabilities"].([]any)
	if !ok || len(caps) == 0 {
		t.Fatalf("data.capabilities wrong: %v", data["capabilities"])
	}
	byID := map[string]map[string]any{}
	order := []string{}
	for _, raw := range caps {
		cm, _ := raw.(map[string]any)
		if cm == nil {
			t.Fatalf("capability entry not an object: %v", raw)
		}
		id, _ := cm["id"].(string)
		if _, dup := byID[id]; dup {
			t.Fatalf("duplicate capability id %q: %v", id, caps)
		}
		byID[id] = cm
		order = append(order, id)
	}
	// suite.Resolve sorts by id; the plan must carry that order.
	for i := 1; i < len(order); i++ {
		if order[i-1] >= order[i] {
			t.Fatalf("capabilities not sorted by id: %v", order)
		}
	}
	return byID
}

// ---- S3/S4 golden: valid manifest, one active and one expired grant -------

func TestPlanJSONGoldenEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state") // must stay untouched
	seedPlanGrants(t, bin, repo, grants, state)

	grantsBefore, err := os.ReadFile(grants)
	if err != nil {
		t.Fatal(err)
	}
	repoBefore := snapshot(t, repo)

	first := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if first.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	if first.stderr != "" {
		t.Fatalf("stderr = %q, want empty", first.stderr)
	}
	env := oneEnvelope(t, first)
	if env["command"] != "plan" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	if env["error"] != nil {
		t.Fatalf("error must be null: %v", env["error"])
	}
	warnings, okW := env["warnings"].([]any)
	next, okN := env["next"].([]any)
	if !okW || !okN || len(warnings) != 0 {
		t.Fatalf("warnings must be an empty array: %v", env["warnings"])
	}
	// S2: one ask-the-human next entry per ungranted or expired capability —
	// seven of the eight seeded capabilities are ungranted or expired; the
	// granted one (mcp/demo) contributes nothing.
	if len(next) != 7 {
		t.Fatalf("next = %v, want 7 entries (one per ungranted/expired capability)", next)
	}
	for _, raw := range next {
		entry, _ := raw.(map[string]any)
		if entry["by"] != "user" || entry["command"] != nil {
			t.Fatalf("next entry must be an ask-the-human entry (by user, command null): %v", raw)
		}
	}

	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	if want := realPath(t, filepath.Join(repo, "jai_faust.yml")); data["manifest_path"] != want {
		t.Fatalf("manifest_path = %v, want %v", data["manifest_path"], want)
	}
	if data["grants_path"] != grants {
		t.Fatalf("grants_path = %v, want %v", data["grants_path"], grants)
	}

	// Eight declared capabilities, in id order, with the exact grant
	// statuses the seeded file produces.
	wantStatus := map[string]string{
		"checks/declared":       "not_granted",
		"mcp/demo":              "granted",
		"mcp/other":             "expired",
		"model":                 "not_granted",
		"permissions/allow":     "not_granted",
		"permissions/deny":      "not_granted",
		"services/api":          "not_granted",
		"skills/skills/demo.md": "not_granted",
	}
	byID := planCapabilityByID(t, env)
	if len(byID) != len(wantStatus) {
		t.Fatalf("capabilities = %d, want %d: %v", len(byID), len(wantStatus), byID)
	}
	for id, want := range wantStatus {
		cap, present := byID[id]
		if !present {
			t.Fatalf("capability %q missing: %v", id, byID)
		}
		if cap["status"] != want {
			t.Fatalf("capability %q status = %v, want %s", id, cap["status"], want)
		}
		if cap["type"] == nil || cap["type"] == "" || cap["name"] == nil || cap["name"] == "" {
			t.Fatalf("capability %q must carry type and name: %v", id, cap)
		}
		fp, _ := cap["fingerprint"].(string)
		if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
			t.Fatalf("capability %q fingerprint = %q, want sha256:<64 hex>", id, fp)
		}
	}
	// expires_at travels exactly when the grant carries one.
	if _, present := byID["mcp/demo"]["expires_at"]; present {
		t.Fatalf("active grant without expiry must not carry expires_at: %v", byID["mcp/demo"])
	}
	if exp, _ := byID["mcp/other"]["expires_at"].(string); exp == "" {
		t.Fatalf("expired grant must carry expires_at: %v", byID["mcp/other"])
	}

	counts, _ := data["counts"].(map[string]any)
	if counts == nil {
		t.Fatalf("data.counts is null: %v", data)
	}
	for key, want := range map[string]float64{"total": 8, "granted": 1, "not_granted": 6, "expired": 1} {
		if counts[key] != want {
			t.Fatalf("counts.%s = %v, want %v: %v", key, counts[key], want, counts)
		}
	}

	commands, _ := data["commands"].(map[string]any)
	if commands == nil || commands["build"] != "go build ./..." || commands["test"] != "go test ./..." || len(commands) != 2 {
		t.Fatalf("data.commands wrong: %v", data["commands"])
	}

	checks, _ := data["verification_checks"].([]any)
	if len(checks) != 2 || checks[0] != "echo one" || checks[1] != "echo two" {
		t.Fatalf("data.verification_checks wrong (declaration order): %v", data["verification_checks"])
	}

	boundaries, _ := data["boundaries"].(map[string]any)
	if boundaries == nil {
		t.Fatalf("data.boundaries is null: %v", data)
	}
	for key, want := range map[string][]string{
		"deny_paths":      {"secrets/**"},
		"deny_commands":   {"git push --force"},
		"deny_classes":    {"git_hooks"},
		"protected_paths": {"go.sum"},
	} {
		got, _ := boundaries[key].([]any)
		if len(got) != len(want) {
			t.Fatalf("boundaries.%s = %v, want %v", key, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("boundaries.%s[%d] = %v, want %v", key, i, got[i], want[i])
			}
		}
	}

	routes, _ := data["context_routes"].([]any)
	if len(routes) != 1 || routes[0] != "build-task" {
		t.Fatalf("data.context_routes wrong: %v", data["context_routes"])
	}

	tooling, _ := data["tooling"].(map[string]any)
	if tooling == nil {
		t.Fatalf("data.tooling is null: %v", data)
	}
	model, _ := tooling["model"].(map[string]any)
	if model == nil || model["hint"] != "local" || model["reason"] != "cheapest path" {
		t.Fatalf("tooling.model wrong: %v", tooling["model"])
	}
	toolsAllowed, _ := tooling["tools_allowed"].([]any)
	toolsDenied, _ := tooling["tools_denied"].([]any)
	if len(toolsAllowed) != 1 || toolsAllowed[0] != "rg" || len(toolsDenied) != 1 || toolsDenied[0] != "rm" {
		t.Fatalf("tooling tools wrong: %v %v", tooling["tools_allowed"], tooling["tools_denied"])
	}
	for key, want := range map[string]float64{"mcp": 2, "skills": 1, "subagents": 0, "permissions_allow": 1, "permissions_deny": 1} {
		if tooling[key] != want {
			t.Fatalf("tooling.%s = %v, want %v: %v", key, tooling[key], want, tooling)
		}
	}

	// Idempotency: the second run is byte-identical.
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if second.exit != first.exit || second.stdout != first.stdout || second.stderr != first.stderr {
		t.Fatalf("second run diverges:\nfirst:  %q\nsecond: %q", first.stdout, second.stdout)
	}

	// Nothing executed, nothing written: grants bytes, repository snapshot
	// and state dir are all untouched.
	grantsAfter, err := os.ReadFile(grants)
	if err != nil {
		t.Fatal(err)
	}
	if string(grantsAfter) != string(grantsBefore) {
		t.Fatalf("plan changed the grants file")
	}
	repoAfter := snapshot(t, repo)
	if len(repoBefore) != len(repoAfter) {
		t.Fatalf("plan changed the repository: %v vs %v", repoBefore, repoAfter)
	}
	for rel, before := range repoBefore {
		if repoAfter[rel] != before {
			t.Fatalf("plan changed repository file %q", rel)
		}
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("plan created the state dir (%v)", err)
	}
	// The plan never hands an agent a runnable grant command.
	if strings.Contains(first.stdout, "grant --all") {
		t.Fatalf("plan output names `jai_faust grant --all`: %q", first.stdout)
	}
}

// ---- S4: grants file mode other than 0600 is a hard refusal ---------------

func TestPlanGrantsModeExit2WithChmodNext(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	seedPlanGrants(t, bin, repo, grants, state)
	if err := os.Chmod(grants, 0o644); err != nil {
		t.Fatal(err)
	}

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	env := oneEnvelope(t, r)
	if env["command"] != "plan" || env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", env["error"])
	}
	chmod := "chmod 0600 " + grants
	if errObj["hint"] != chmod {
		t.Fatalf("error.hint = %v, want %q", errObj["hint"], chmod)
	}
	next, _ := env["next"].([]any)
	if len(next) != 1 {
		t.Fatalf("next wrong: %v", env["next"])
	}
	entry, _ := next[0].(map[string]any)
	if entry["by"] != "user" || entry["command"] != chmod {
		t.Fatalf("next entry wrong: %v", entry)
	}
	if desc, _ := entry["description"].(string); !strings.Contains(desc, "grants") {
		t.Fatalf("next description must name the grants file: %v", entry)
	}

	// Text mode refuses the same way, on stdout, exit 2.
	rt := runPlanCLI(t, bin, repo, grants, state, "plan")
	if rt.exit != 2 || !strings.Contains(rt.stdout, "must be 0600") {
		t.Fatalf("text mode wrong: exit %d stdout %q", rt.exit, rt.stdout)
	}
}

// ---- S4: a missing grants file is every capability not_granted ------------

func TestPlanMissingGrantsAllNotGranted(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	byID := planCapabilityByID(t, env)
	for id, cap := range byID {
		if cap["status"] != "not_granted" {
			t.Fatalf("capability %q status = %v, want not_granted with no grants file", id, cap["status"])
		}
	}
	counts, _ := env["data"].(map[string]any)["counts"].(map[string]any)
	if counts == nil || counts["total"] != float64(8) || counts["granted"] != float64(0) ||
		counts["not_granted"] != float64(8) || counts["expired"] != float64(0) {
		t.Fatalf("counts wrong: %v", counts)
	}
	if data, _ := env["data"].(map[string]any); data["grants_path"] != grants {
		t.Fatalf("grants_path must still be reported: %v", data["grants_path"])
	}
	if _, err := os.Stat(grants); !os.IsNotExist(err) {
		t.Fatalf("plan must not create the grants file (%v)", err)
	}
}

// ---- the acp display equals the gate's resolvability (b064543 advisory) -----

// TestPlanAcpDisplayMatchesGateResolvability pins the display half of the
// advisory from the independent verification of b064543, extended for the
// stdio transport: `acp connect` refuses an endpoint that is neither a valid
// http(s) URL nor a stdio endpoint with a runnable command (exit 2), so the
// plan must show NO acp capability for such a surface, while the http and
// the stdio happy paths still show it. Both faces read their identities from
// suite.Resolve, so this is the end-to-end pin of the rule the suite-level
// tests pin directly.
func TestPlanAcpDisplayMatchesGateResolvability(t *testing.T) {
	bin := faustBin(t)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	refused := func(t *testing.T, endpoint string) {
		t.Helper()
		repo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: Fixture for the acp display pin.
path: "."
tooling:
  model:
    hint: "local"
    reason: "cheapest path"
acp:
  enabled: true
  endpoint: "`+endpoint+`"
`)
		r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
		if r.exit != 0 {
			t.Fatalf("plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
		}
		for id := range planCapabilityByID(t, oneEnvelope(t, r)) {
			if strings.HasPrefix(id, "acp/") {
				t.Fatalf("acp endpoint %q is refused by the gate, so the plan must show no acp capability, got %q", endpoint, id)
			}
		}
	}
	// Refused endpoints: an unknown scheme, a stdio endpoint without a
	// runnable command, and a stdio endpoint with a bare-name (relative)
	// command — the 2026-12-22 identity decision refuses the authority form
	// fail-closed — all exit 2 on connect, so the plan shows no acp
	// capability at all.
	refused(t, "ws://x")
	refused(t, "stdio://")
	refused(t, "stdio://sh?arg=-c")

	// http happy path: the acp/<endpoint-hash> capability is displayed, with
	// the same id rule the gate uses.
	httpRepo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: Fixture for the acp display pin.
path: "."
tooling:
  model:
    hint: "local"
    reason: "cheapest path"
acp:
  enabled: true
  endpoint: "http://127.0.0.1:9000/acp"
`)
	r := runPlanCLI(t, bin, httpRepo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	byID := planCapabilityByID(t, oneEnvelope(t, r))
	acpID := "acp/" + acpEndpointHash("http://127.0.0.1:9000/acp")
	if byID[acpID] == nil {
		t.Fatalf("the http acp surface must show its capability in the plan: %v", byID)
	}

	// stdio happy path: a stdio endpoint that declares a runnable command —
	// an ABSOLUTE command path, the only accepted form since the 2026-12-22
	// identity decision — is resolvable, so the plan displays its
	// acp/<endpoint-hash> capability with the same id rule the gate uses.
	stdioEndpoint := "stdio:///usr/bin/connector?arg=--stdio"
	stdioRepo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: Fixture for the acp display pin.
path: "."
tooling:
  model:
    hint: "local"
    reason: "cheapest path"
acp:
  enabled: true
  endpoint: "`+stdioEndpoint+`"
`)
	r = runPlanCLI(t, bin, stdioRepo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	byID = planCapabilityByID(t, oneEnvelope(t, r))
	stdioID := "acp/" + acpEndpointHash(stdioEndpoint)
	if byID[stdioID] == nil {
		t.Fatalf("the stdio acp surface must show its capability in the plan: %v", byID)
	}
}

// ---- S4: invalid manifest keeps the existing exit-2 envelope --------------

func TestPlanInvalidManifestExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "version: 1\nname: demo\nshort: demo\npurpose: Broken.\nbogus: 1\n")
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	if env["command"] != "plan" || env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", env["error"])
	}
}

func TestPlanMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "") // no jai_faust.yml
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("error wrong: %v", env["error"])
	}
}

// ---- S4: text mode is a short human summary, no machine-only facts --------

func TestPlanTextSummary(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	seedPlanGrants(t, bin, repo, grants, state)

	r := runPlanCLI(t, bin, repo, grants, state, "plan")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"resolved environment plan:",
		"mcp/demo: granted",
		"mcp/other: expired",
		"services/api: not_granted",
		"counts: 8 (1 granted, 6 not granted, 1 expired)",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("text output missing %q:\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "sha256:") {
		t.Fatalf("text output carries machine-only facts (fingerprints):\n%s", r.stdout)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
}

// ---- usage: plan owns no command-specific flags ----------------------------

func TestPlanUsage(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	bad := runPlanCLI(t, bin, repo, grants, state, "plan", "--nope")
	if bad.exit != 1 || !strings.Contains(bad.stderr, "unknown flag: --nope") {
		t.Fatalf("unknown flag wrong: %+v", bad)
	}
	tooMany := runPlanCLI(t, bin, repo, grants, state, "plan", "a", "b")
	if tooMany.exit != 1 || !strings.Contains(tooMany.stderr, "too many arguments") {
		t.Fatalf("too many arguments wrong: %+v", tooMany)
	}
}

// ---- S5/S6: schema --json serves the plan row, everything else byte-identical

func TestSchemaServesPlanRowAndPreservesTheRest(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	env := oneEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	if len(commands) == 0 {
		t.Fatalf("data.commands wrong: %v", data["commands"])
	}

	// The tree is exactly the SPEC §4.3 set plus `plan`, `session`,
	// `hooks emit`, `agent` and `audit show`, in contract order.
	wantOrder := []string{
		"validate", "schema", "detect", "ls", "show", "init", "add", "edit", "rm",
		"scan", "up", "down", "status", "plan", "session", "hooks emit", "agent", "baseline", "delta", "check",
		"guard", "diff check", "receipt verify",
		"suite plan", "suite apply", "suite check", "suite lock",
		"migrate check", "migrate plan", "migrate apply",
		"grant", "launch", "job", "memory put", "memory get", "memory list", "acp connect", "mcp",
		"audit show",
	}
	gotOrder := []string{}
	byName := map[string]map[string]any{}
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		name, _ := cm["name"].(string)
		gotOrder = append(gotOrder, name)
		byName[name] = cm
	}
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("command tree wrong:\n got: %v\nwant: %v", gotOrder, wantOrder)
	}

	plan := byName["plan"]
	if plan["class"] != "read" {
		t.Fatalf("plan class = %v, want read", plan["class"])
	}
	flags, _ := plan["flags"].([]any)
	if len(flags) != 2 || flags[0] != "--json" || flags[1] != "--task <s>" {
		t.Fatalf("plan flags = %v, want [--json --task <s>]", plan["flags"])
	}
	if plan["description"] != schema.PlanCommandDescription {
		t.Fatalf("plan description drift:\n got: %v\nwant: %v", plan["description"], schema.PlanCommandDescription)
	}

	// PRESERVE: the descriptions of the commands plan touches nothing of stay
	// byte-identical.
	pinned := map[string]string{
		"validate":   "check jai_faust.yml against the contract; exit 0 ok, 2 config_invalid, 3 not_found; read-only, repeat is identical; --profile <name> resolves the named inline profile(s) composed over the base manifest (§3.7): comma-separated or repeated combines in order, last wins, the base is the bottom overlay layer; resolution failures (profile_not_found, composition_cycle, composition_depth) exit 2 (fail-closed)",
		"ls":         "list the contract surfaces of jai_faust.yml",
		"suite plan": "deterministic diff of declared vs locked capabilities: every declared capability gets an id (<type>/<name>) and a fingerprint (sha256 of its canonical document); a missing lockfile makes every capability an add; read-only, no spawn, no network (invariant 9); text output prints only actionable entries (+/!/-), JSON carries the full diff sorted by id",
		"grant":      "manage machine grants in ~/.config/jai_faust/grants.yml (0600, never committed); the repo requests, the machine grants; --propose records a request (--requested-by, --context) and grants nothing; --pending lists requests; the owner uses --allow <cap> --from-proposal to consume a proposal, with optional --expires-in and --granted-by; granting an already-granted capability is a no-op; drift fail-closed; exit 0 success, 1 usage, 2 invalid configuration or wrong mode, 3 not found (including a missing proposal), 5 not granted",
		"mcp":        "list or serve capabilities over MCP (stdio transport); --list is read-only; --serve is a long-lived resident process bounded by invocation; exposes exactly the granted MCP capabilities as tools; when at least one skills capability is granted, --serve also declares the MCP Skills extension io.modelcontextprotocol/skills, serves skills/list (granted only: uri skill://<repo-relative path>, name from the document's YAML frontmatter with the path-derived name as fallback, additive description when the frontmatter carries one, malformed frontmatter an MCP error naming the skill, size, sha256 = the capability's content digest) and skills/get (granted only; the content is read at get and verified against the granted digest — drift, revocation, expiry or an unknown uri is an MCP error naming the skill, withholding the content and reading nothing), and registers one MCP resource per granted skill (skill://<repo-relative path>, name, size, text/markdown; registration stats only, never reads) whose resources/read applies the same digest verification; with no granted skill no extension is declared, no skills method registered and no resource registered; mcp tool behaviour and every exit code unchanged; ungranted → exit 5 (fail-closed)",
	}
	for name, want := range pinned {
		cm, present := byName[name]
		if !present {
			t.Fatalf("command %q missing from the served tree", name)
		}
		if cm["description"] != want {
			t.Fatalf("description of %q drifted:\n got: %v\nwant: %v", name, cm["description"], want)
		}
	}
}

// The envelope stays pipe-safe: one JSON document, parseable unconditionally.
func TestPlanJSONPipesToJSONParser(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 || !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: exit %d %q", r.exit, r.stdout)
	}
}

// ---- S2/S3 golden: the plan is actionable for a landing agent ------------

// planLandingManifest declares exactly the capability types jai_faust can resolve
// an invocation for, plus one tooling type without one: services/api,
// checks/declared, setup/validation and mcp/demo.
const planLandingManifest = `version: 1
name: landing
short: landing
purpose: Fixture for the plan grant-path and how behavior.
path: "."
stack:
  - go
commands:
  build: go build ./...
services:
  - name: api
    cmd: "sleep 30"
    readiness:
      port: 45873
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
verification:
  checks:
    - echo one
setup:
  validation_commands:
    - echo setup-ok
`

// TestPlanUngrantedCapabilitiesCarryOwnerGrantNext: S2 — with no grants file,
// every capability is not_granted and each one yields exactly one next entry
// shaped by SPEC 4.2 (by user, command null, the capability named as type/name,
// the owner-only statement). No capability carries a how, the output never
// contains a runnable grant command and never names jai_faust grant --all, counts
// and exit codes are unchanged, and a rerun is byte-identical.
func TestPlanUngrantedCapabilitiesCarryOwnerGrantNext(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, planLandingManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	byID := planCapabilityByID(t, env)
	wantIDs := []string{"checks/declared", "mcp/demo", "services/api", "setup/validation"}
	if len(byID) != len(wantIDs) {
		t.Fatalf("capabilities = %d, want %d: %v", len(byID), len(wantIDs), byID)
	}
	for _, id := range wantIDs {
		cap, present := byID[id]
		if !present {
			t.Fatalf("capability %q missing: %v", id, byID)
		}
		if cap["status"] != "not_granted" {
			t.Fatalf("capability %q status = %v, want not_granted", id, cap["status"])
		}
		if _, hasHow := cap["how"]; hasHow {
			t.Fatalf("not_granted capability %q must carry no how: %v", id, cap)
		}
	}

	next, okN := env["next"].([]any)
	if !okN || len(next) != len(wantIDs) {
		t.Fatalf("next = %v, want one entry per ungranted capability (%d)", env["next"], len(wantIDs))
	}
	for _, raw := range next {
		entry, _ := raw.(map[string]any)
		if entry == nil {
			t.Fatalf("next entry not an object: %v", raw)
		}
		if entry["by"] != "user" || entry["command"] != nil {
			t.Fatalf("next entry must be {by: user, command: null}: %v", raw)
		}
		desc, _ := entry["description"].(string)
		named := false
		for _, id := range wantIDs {
			if strings.Contains(desc, id) {
				named = true
				break
			}
		}
		if !named {
			t.Fatalf("next description must name a capability as type/name: %q", desc)
		}
		if !strings.Contains(desc, "owner") {
			t.Fatalf("next description must state that only the machine's owner grants: %q", desc)
		}
	}

	// S2: never a runnable grant command, never jai_faust grant --all.
	if strings.Contains(r.stdout, "grant --allow") || strings.Contains(r.stdout, "grant --all") {
		t.Fatalf("plan output carries a runnable grant: %q", r.stdout)
	}

	// Counts and the grants path stay; the grants file is never created.
	counts, _ := env["data"].(map[string]any)["counts"].(map[string]any)
	if counts == nil || counts["total"] != float64(4) || counts["granted"] != float64(0) ||
		counts["not_granted"] != float64(4) || counts["expired"] != float64(0) {
		t.Fatalf("counts wrong: %v", counts)
	}
	if _, err := os.Stat(grants); !os.IsNotExist(err) {
		t.Fatalf("plan must not create the grants file (%v)", err)
	}

	// S5: same inputs, byte-identical output.
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if second.exit != r.exit || second.stdout != r.stdout {
		t.Fatalf("rerun diverges: %q vs %q", r.stdout, second.stdout)
	}

	// Text mode states the same owner-only path, still without a runnable grant.
	rt := runPlanCLI(t, bin, repo, grants, state, "plan")
	if rt.exit != 0 {
		t.Fatalf("text mode exit = %d (stdout: %q)", rt.exit, rt.stdout)
	}
	if !strings.Contains(rt.stdout, "owner") {
		t.Fatalf("text output must state the owner-only grant path:\n%s", rt.stdout)
	}
	if strings.Contains(rt.stdout, "grant --allow") || strings.Contains(rt.stdout, "grant --all") {
		t.Fatalf("text output carries a runnable grant: %q", rt.stdout)
	}
}

// TestPlanGrantedCapabilitiesCarryHow: S3 — every granted capability whose
// type jai_faust can exercise carries the one-line how (checks -> jai_faust check,
// services -> jai_faust up <name>, setup -> jai_faust up); a tooling type with no
// jai_faust invocation (mcp) carries no how key at all; with everything granted,
// next is empty.
func TestPlanGrantedCapabilitiesCarryHow(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, planLandingManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	for _, cap := range []string{"checks/declared", "mcp/demo", "services/api", "setup/validation"} {
		g := runPlanCLI(t, bin, repo, grants, state, "grant", "--allow", cap)
		if g.exit != 0 {
			t.Fatalf("grant --allow %s exit = %d (stdout: %q stderr: %q)", cap, g.exit, g.stdout, g.stderr)
		}
	}

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	byID := planCapabilityByID(t, env)
	if next, _ := env["next"].([]any); len(next) != 0 {
		t.Fatalf("next must be empty when everything is granted: %v", next)
	}
	for id, want := range map[string]string{
		"checks/declared":  "jai_faust check",
		"services/api":     "jai_faust up api",
		"setup/validation": "jai_faust up",
	} {
		got, _ := byID[id]["how"].(string)
		if got != want {
			t.Fatalf("capability %q how = %q, want %q", id, got, want)
		}
	}
	if _, present := byID["mcp/demo"]["how"]; present {
		t.Fatalf("mcp has no jai_faust invocation: the how key must be absent, not null or empty: %v", byID["mcp/demo"])
	}

	// Text mode carries the invocation for the granted capabilities.
	rt := runPlanCLI(t, bin, repo, grants, state, "plan")
	if rt.exit != 0 {
		t.Fatalf("text mode exit = %d (stdout: %q)", rt.exit, rt.stdout)
	}
	for _, want := range []string{
		"checks/declared: granted (jai_faust check)",
		"services/api: granted (jai_faust up api)",
		"setup/validation: granted (jai_faust up)",
		"mcp/demo: granted\n",
	} {
		if !strings.Contains(rt.stdout, want) {
			t.Fatalf("text output missing %q:\n%s", want, rt.stdout)
		}
	}
}

// ---- faust-completion-pass T1 (S1/S2): context handover and summaries ----

// planSummaryManifest declares one capability of every type suite.Resolve
// emits (checks, services, setup, mcp, skills, subagents, permissions, model)
// plus a context section with docs, links and a task route — enough for every
// additive plan member to be observed at once.
const planSummaryManifest = `version: 1
name: summary
short: summary
purpose: Fixture for the plan context handover and capability summaries.
path: "."
stack:
  - go
commands:
  build: go build ./...
services:
  - name: api
    cmd: "sleep 30"
    readiness:
      port: 45873
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
  skills:
    - skills/demo.md
  subagents:
    - name: demo
      path: agents/demo.md
      description: "A demo subagent."
  permissions:
    allow:
      - go
  model:
    hint: "local"
    reason: "cheapest path"
verification:
  checks:
    - echo one
setup:
  validation_commands:
    - echo setup-ok
context:
  docs:
    - docs/guide.md
    - README.md
  links:
    - title: contract
      url: "https://example.invalid/contract"
  tasks:
    - id: build-task
      triggers: ["build"]
      sections: ["commands"]
`

// planSummaryRepo builds the fixture repository: the manifest plus every file
// the tooling and context sections declare (containment requires them to exist).
func planSummaryRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t, planSummaryManifest)
	for rel, body := range map[string]string{
		"skills/demo.md": "# demo skill\n",
		"agents/demo.md": "# demo subagent\n",
		"docs/guide.md":  "# guide\n",
		"README.md":      "# demo\n",
	} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// planSummaryWant pins the one-line summary per capability type: what the
// capability IS in jai_faust's vocabulary (declaration vs invocation; tooling
// types are declared and never loaded by jai_faust), gated on grant state, never
// a runnable grant command.
var planSummaryWant = map[string]string{
	"checks":      "the declared check set: jai_faust measures these commands (jai_faust check, baseline, delta) only when this capability is granted",
	"services":    "a declared service: jai_faust starts it and probes its readiness (jai_faust up) only when this capability is granted",
	"setup":       "the declared setup validation commands: jai_faust runs them with jai_faust up after services are ready, only when this capability is granted",
	"mcp":         "a declared MCP server: jai_faust never loads it; the harness loads it when this capability is granted",
	"skills":      "a declared skill file: jai_faust never loads skills; the harness loads it when this capability is granted",
	"subagents":   "a declared subagent definition: jai_faust never loads subagents; the harness loads it when this capability is granted",
	"permissions": "a declared permission token set: jai_faust states the declaration and never applies it; any consumer sees the tokens only once this capability is granted",
	"model":       "a declared model hint: jai_faust never loads models; the harness selects one only when this capability is granted",
}

// TestPlanJSONHandsOverDeclaredContextAndVersion (S1): data gains the additive
// context_docs, context_links and manifest_version members, carrying exactly
// what the manifest declares — the same values show --json serves under
// data.context — with context_routes untouched and a byte-identical rerun.
func TestPlanJSONHandsOverDeclaredContextAndVersion(t *testing.T) {
	bin := faustBin(t)
	repo := planSummaryRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}

	docs, okD := data["context_docs"].([]any)
	if !okD || len(docs) != 2 || docs[0] != "docs/guide.md" || docs[1] != "README.md" {
		t.Fatalf("data.context_docs wrong (declaration order): %v", data["context_docs"])
	}
	links, okL := data["context_links"].([]any)
	if !okL || len(links) != 1 {
		t.Fatalf("data.context_links wrong: %v", data["context_links"])
	}
	link, _ := links[0].(map[string]any)
	if link == nil || link["title"] != "contract" || link["url"] != "https://example.invalid/contract" {
		t.Fatalf("data.context_links[0] wrong: %v", links[0])
	}
	if data["manifest_version"] != float64(1) {
		t.Fatalf("data.manifest_version = %v, want 1", data["manifest_version"])
	}
	// PRESERVE: context_routes stays exactly as it was.
	routes, _ := data["context_routes"].([]any)
	if len(routes) != 1 || routes[0] != "build-task" {
		t.Fatalf("data.context_routes wrong: %v", data["context_routes"])
	}

	// The declared paths and links are the repo's own pointers: plan serves
	// the same values show --json already serves under data.context.
	s := runPlanCLI(t, bin, repo, grants, state, "show", "--json")
	if s.exit != 0 {
		t.Fatalf("show exit = %d, want 0 (stdout: %q stderr: %q)", s.exit, s.stdout, s.stderr)
	}
	showData, _ := oneEnvelope(t, s)["data"].(map[string]any)
	showCtx, _ := showData["context"].(map[string]any)
	if showCtx == nil {
		t.Fatalf("show data.context missing: %v", showData)
	}
	showDocs, _ := showCtx["docs"].([]any)
	if len(showDocs) != len(docs) {
		t.Fatalf("context_docs divergence: plan %v vs show %v", docs, showDocs)
	}
	for i := range docs {
		if showDocs[i] != docs[i] {
			t.Fatalf("context_docs[%d] divergence: plan %v vs show %v", i, docs[i], showDocs[i])
		}
	}
	showLinks, _ := showCtx["links"].([]any)
	if len(showLinks) != len(links) {
		t.Fatalf("context_links divergence: plan %v vs show %v", links, showLinks)
	}
	for i := range links {
		sl, _ := showLinks[i].(map[string]any)
		pl, _ := links[i].(map[string]any)
		if sl == nil || sl["title"] != pl["title"] || sl["url"] != pl["url"] {
			t.Fatalf("context_links[%d] divergence: plan %v vs show %v", i, pl, sl)
		}
	}

	// S5: same inputs, byte-identical output.
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if second.exit != r.exit || second.stdout != r.stdout {
		t.Fatalf("rerun diverges: %q vs %q", r.stdout, second.stdout)
	}
}

// TestPlanJSONContextMembersEmptyWhenUndeclared (S1): a manifest that declares
// no context.docs/context.links (not even a context section) gets empty
// arrays, never null, and the declared manifest version.
func TestPlanJSONContextMembersEmptyWhenUndeclared(t *testing.T) {
	bin := faustBin(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	// No context section at all.
	repo := fixtureRepo(t, planLandingManifest)
	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null")
	}
	for key := range map[string]any{"context_docs": []any{}, "context_links": []any{}} {
		if _, present := data[key]; !present {
			t.Fatalf("data.%s must be present even when empty: %v", key, data)
		}
		if data[key] == nil {
			t.Fatalf("data.%s must never be null: %v", key, data)
		}
		arr, ok := data[key].([]any)
		if !ok || len(arr) != 0 {
			t.Fatalf("data.%s = %v, want an empty array", key, data[key])
		}
	}
	if data["manifest_version"] != float64(1) {
		t.Fatalf("data.manifest_version = %v, want 1", data["manifest_version"])
	}

	// A context section with tasks but no docs/links: same empty arrays.
	repo2 := planFixtureRepo(t)
	r2 := runPlanCLI(t, bin, repo2, grants, state, "plan", "--json")
	if r2.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	data2, _ := oneEnvelope(t, r2)["data"].(map[string]any)
	if docs2, ok := data2["context_docs"].([]any); !ok || len(docs2) != 0 {
		t.Fatalf("data.context_docs = %v, want an empty array", data2["context_docs"])
	}
	if links2, ok := data2["context_links"].([]any); !ok || len(links2) != 0 {
		t.Fatalf("data.context_links = %v, want an empty array", data2["context_links"])
	}
}

// TestPlanEveryCapabilityCarriesItsSummary (S2): every capability entry of
// data.capabilities[] carries the additive one-line summary for its type, on
// not_granted capabilities alike; the summary never presents an ungranted
// capability as usable and never names a runnable grant command; granting a
// capability moves nothing in its summary (how is separate).
func TestPlanEveryCapabilityCarriesItsSummary(t *testing.T) {
	bin := faustBin(t)
	repo := planSummaryRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	byID := planCapabilityByID(t, oneEnvelope(t, r))
	if len(byID) != 8 {
		t.Fatalf("capabilities = %d, want 8: %v", len(byID), byID)
	}
	seenTypes := map[string]bool{}
	for id, cap := range byID {
		typ, _ := cap["type"].(string)
		seenTypes[typ] = true
		summary, ok := cap["summary"].(string)
		if !ok || summary == "" {
			t.Fatalf("capability %q carries no summary: %v", id, cap)
		}
		want, pinned := planSummaryWant[typ]
		if !pinned {
			t.Fatalf("capability %q has type %q outside the pinned summary vocabulary", id, typ)
		}
		if summary != want {
			t.Fatalf("capability %q summary = %q, want %q", id, summary, want)
		}
		if cap["status"] != "granted" && !strings.Contains(summary, "granted") {
			t.Fatalf("ungranted capability %q summary must not present it as usable: %q", id, summary)
		}
		if _, hasHow := cap["how"]; hasHow {
			t.Fatalf("not_granted capability %q must carry no how: %v", id, cap)
		}
	}
	for _, typ := range []string{"checks", "services", "setup", "mcp", "skills", "subagents", "permissions", "model"} {
		if !seenTypes[typ] {
			t.Fatalf("no capability of type %q resolved: %v", typ, seenTypes)
		}
	}

	// S2: never a runnable grant command, never jai_faust grant --all.
	if strings.Contains(r.stdout, "grant --allow") || strings.Contains(r.stdout, "grant --all") {
		t.Fatalf("plan output carries a runnable grant: %q", r.stdout)
	}

	// Granting one capability moves nothing in its summary: how is separate,
	// summary is what the capability IS.
	g := runPlanCLI(t, bin, repo, grants, state, "grant", "--allow", "services/api")
	if g.exit != 0 {
		t.Fatalf("grant --allow services/api exit = %d (stdout: %q stderr: %q)", g.exit, g.stdout, g.stderr)
	}
	r2 := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r2.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	byID2 := planCapabilityByID(t, oneEnvelope(t, r2))
	if byID2["services/api"]["summary"] != byID["services/api"]["summary"] {
		t.Fatalf("summary moved with grant state: %v vs %v", byID2["services/api"]["summary"], byID["services/api"]["summary"])
	}
	if how, _ := byID2["services/api"]["how"].(string); how != "jai_faust up api" {
		t.Fatalf("granted services/api how = %q, want %q", how, "jai_faust up api")
	}
	if strings.Contains(r2.stdout, "grant --allow") || strings.Contains(r2.stdout, "grant --all") {
		t.Fatalf("plan output carries a runnable grant: %q", r2.stdout)
	}

	// S5: same inputs, byte-identical output.
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if second.exit != r2.exit || second.stdout != r2.stdout {
		t.Fatalf("rerun diverges: %q vs %q", r2.stdout, second.stdout)
	}
}

// ---- verifier probes (independent verifier, durable) ----------------------

// TestPlanStatusVocabularyMatchesMcpList: the plan's mcp capability statuses
// are the same granted|not_granted|expired vocabulary mcp --list already
// serves, and agree with it entry for entry on the same manifest and grants
// file. Two surfaces stating one fact must never diverge.
func TestPlanStatusVocabularyMatchesMcpList(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	seedPlanGrants(t, bin, repo, grants, state)

	p := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if p.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q)", p.exit, p.stdout)
	}
	planCaps := planCapabilityByID(t, oneEnvelope(t, p))

	m := runPlanCLI(t, bin, repo, grants, state, "mcp", "--list", "--json")
	if m.exit != 0 {
		t.Fatalf("mcp --list exit = %d, want 0 (stdout: %q)", m.exit, m.stdout)
	}
	mEnv := oneEnvelope(t, m)
	mData, _ := mEnv["data"].(map[string]any)
	mCaps, _ := mData["capabilities"].([]any)
	if len(mCaps) == 0 {
		t.Fatalf("mcp --list declared no capabilities: %v", mData)
	}
	for _, raw := range mCaps {
		cm, _ := raw.(map[string]any)
		id, _ := cm["id"].(string)
		planStatus, inPlan := planCaps[id]
		if !inPlan {
			t.Fatalf("mcp capability %q is missing from the plan: %v", id, planCaps)
		}
		mcpStatus, _ := cm["status"].(string)
		ps, _ := planStatus["status"].(string)
		if mcpStatus != ps {
			t.Fatalf("status divergence for %q: mcp --list says %q, plan says %q", id, mcpStatus, ps)
		}
		if ps != "granted" && ps != "not_granted" && ps != "expired" {
			t.Fatalf("plan status %q outside the granted|not_granted|expired vocabulary", ps)
		}
	}
}

// TestPlanManifestPathMatchesValidate: plan data.manifest_path is exactly the
// manifest path validate reports as data.path — the same resolution, stated
// by both read surfaces.
func TestPlanManifestPathMatchesValidate(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	p := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if p.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q)", p.exit, p.stdout)
	}
	v := runPlanCLI(t, bin, repo, grants, state, "validate", "--json")
	if v.exit != 0 {
		t.Fatalf("validate exit = %d, want 0 (stdout: %q)", v.exit, v.stdout)
	}
	pData, _ := oneEnvelope(t, p)["data"].(map[string]any)
	vData, _ := oneEnvelope(t, v)["data"].(map[string]any)
	if pData == nil || vData == nil {
		t.Fatalf("data missing: plan=%v validate=%v", pData, vData)
	}
	if pData["manifest_path"] != vData["path"] {
		t.Fatalf("manifest_path divergence: plan says %v, validate says %v",
			pData["manifest_path"], vData["path"])
	}
}

// ---- faust-orientation T1 (S1/S3/S6): the additive data.orientation object ----

// planOrientationPromptWant is the exact golden prompt text of S1/S3: the
// converged, product-agnostic self-orientation prompt, verbatim from
// odd/tasks/faust-orientation.md. Byte-exact: the served prompt must equal it.
const planOrientationPromptWant = `SELF-ORIENTATION — run this before acting on a new or resumed task.

1. Establish where the conversation is: arrival, mid-task, under pressure, or handoff/resumption, and the evidence for it.
2. Enumerate what you can do right now from the machine facts above (capabilities, grants, commands, boundaries); distinguish verified from assumed, and do not assume a tool because a previous turn used it.
3. State your freedom level for this turn: read-only, write-within-scope or stop-and-ask. If none was granted anywhere observable, say so and default to the lowest (read-only, no side effects).
4. State your limits, separating the ones you can verify from the ones you were told.
5. If scope or permission is ambiguous, ask the single most specific question that would unblock you and wait; never guess upward into more freedom.
6. On resumption, list what was decided, what is still open and what you will not redo; prefer recorded decisions over memory.
Output: a short block — stage, capabilities, freedom level, limits, next action or blocking question. Never fabricate a capability, permission or past decision you cannot point to evidence.`

// planOrientationExitWant pins the fixed 0-5 vocabulary the orientation
// envelope serves: each code with its meaning, exactly the SPEC §4.4 registry
// meanings schema --json serves (one vocabulary, two surfaces, no drift).
var planOrientationExitWant = []struct {
	Code    float64
	Meaning string
}{
	{0, "Success, including a converged no-op."},
	{1, "Bad invocation: unknown command or flag, missing required argument, conflicting flags."},
	{2, "Manifest, machine config, index or lockfile is invalid or drifted."},
	{3, "The addressed object does not exist."},
	{4, "A tool jai_faust invoked failed or timed out: sh, a child service, a probe target."},
	{5, "The operation requires a capability the machine has not granted."},
}

// orientationOf extracts data.orientation from a plan envelope and fails the
// test when the object or one of its keys is missing.
func orientationOf(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if r.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	ori, ok := data["orientation"].(map[string]any)
	if !ok || ori == nil {
		t.Fatalf("data.orientation missing or not an object: %v", data["orientation"])
	}
	return ori
}

// TestPlanJSONOrientationGoldenKeys (S1): data.orientation is the additive
// object with exactly the served keys: schema faust/orientation/v1, the
// verbatim prompt, the fixed 0-5 exit-code vocabulary (code + meaning), the
// limiting invariants, the envelope_fingerprint (sha256:<64 hex>) and source
// "plan". Nothing here executes and every existing key stays untouched.
func TestPlanJSONOrientationGoldenKeys(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	ori := orientationOf(t, r)

	if ori["schema"] != "faust/orientation/v1" {
		t.Fatalf("orientation.schema = %v, want faust/orientation/v1", ori["schema"])
	}
	if ori["source"] != "plan" {
		t.Fatalf("orientation.source = %v, want plan", ori["source"])
	}
	if ori["prompt"] != planOrientationPromptWant {
		t.Fatalf("orientation.prompt is not the verbatim golden text:\n got: %q\nwant: %q", ori["prompt"], planOrientationPromptWant)
	}

	codes, ok := ori["exit_codes"].([]any)
	if !ok || len(codes) != len(planOrientationExitWant) {
		t.Fatalf("orientation.exit_codes = %v, want %d entries", ori["exit_codes"], len(planOrientationExitWant))
	}
	for i, want := range planOrientationExitWant {
		entry, _ := codes[i].(map[string]any)
		if entry == nil {
			t.Fatalf("exit_codes[%d] not an object: %v", i, codes[i])
		}
		if entry["code"] != want.Code {
			t.Fatalf("exit_codes[%d].code = %v, want %v", i, entry["code"], want.Code)
		}
		if entry["meaning"] != want.Meaning {
			t.Fatalf("exit_codes[%d].meaning = %q, want %q", i, entry["meaning"], want.Meaning)
		}
	}

	limits, ok := ori["limits"].([]any)
	if !ok || len(limits) != 4 {
		t.Fatalf("orientation.limits = %v, want the four limiting invariants", ori["limits"])
	}
	joined := ""
	for _, raw := range limits {
		s, _ := raw.(string)
		if s == "" {
			t.Fatalf("a limit is empty: %v", limits)
		}
		joined += s + "\n"
	}
	for _, want := range []string{"daemon", "auto-grant", "fail-closed", "additive"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("limits must name the %q invariant:\n%s", want, joined)
		}
	}

	fp, _ := ori["envelope_fingerprint"].(string)
	if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Fatalf("envelope_fingerprint = %q, want sha256:<64 lowercase hex>", fp)
	}
	if strings.Contains(fp[7:], "-") || strings.Contains(fp[7:], "A") {
		t.Fatalf("envelope_fingerprint must be lowercase hex: %q", fp)
	}

	// PRESERVE (S2): the additive object changed no existing key — the plan
	// still serves the same data members around it.
	env := oneEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	for _, key := range []string{"manifest_path", "grants_path", "capabilities", "counts", "commands", "verification_checks", "boundaries", "context_routes", "context_docs", "context_links", "manifest_version", "tooling"} {
		if _, present := data[key]; !present {
			t.Fatalf("existing plan key %q missing from data: %v", key, data)
		}
	}
}

// TestPlanOrientationPromptShape (S3/S6): the prompt is the product-agnostic
// shape — a sanity ceiling of 185 words, the six numbered questions present,
// and no harness, model or product named anywhere in it.
func TestPlanOrientationPromptShape(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	ori := orientationOf(t, r)
	prompt, _ := ori["prompt"].(string)
	if prompt == "" {
		t.Fatal("prompt is empty")
	}

	// Sanity ceiling (S6 amended): 185 words, whitespace-separated.
	if n := len(strings.Fields(prompt)); n > 185 {
		t.Fatalf("prompt is %d words, want <= 185 (sanity ceiling)", n)
	}

	// The six numbered questions are present, in order, each with its content.
	for _, want := range []string{
		"1. Establish where the conversation is",
		"2. Enumerate what you can do",
		"3. State your freedom level",
		"4. State your limits",
		"5. If scope or permission is ambiguous",
		"6. On resumption, list what was decided",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing the numbered question %q", want)
		}
	}
	for i := 1; i <= 6; i++ {
		if n := strings.Count(prompt, fmt.Sprintf("%d. ", i)); n != 1 {
			t.Fatalf("question marker %d. appears %d times, want exactly 1", i, n)
		}
	}

	// S3: no harness, model or product is named — none of these appears as a
	// word anywhere in the prompt (word-boundary, case-insensitive).
	words := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	}) {
		words[w] = true
	}
	for _, forbidden := range []string{
		"jai_faust", "pi", "claude", "chatgpt", "gpt", "qwen", "openai", "anthropic",
		"gemini", "llama", "ollama", "copilot", "codex", "cursor",
	} {
		if words[forbidden] {
			t.Fatalf("prompt names %q — it must stay product-agnostic", forbidden)
		}
	}
}

// TestPlanOrientationFingerprintStable (S1/S6): two runs over the same
// manifest and grants state produce the same envelope_fingerprint (and a
// byte-identical document), with an active and an expired grant in the state.
func TestPlanOrientationFingerprintStable(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	seedPlanGrants(t, bin, repo, grants, state)

	first := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	fp1 := orientationOf(t, first)["envelope_fingerprint"]
	fp2 := orientationOf(t, second)["envelope_fingerprint"]
	if fp1 != fp2 {
		t.Fatalf("fingerprint not stable across runs: %v vs %v", fp1, fp2)
	}
	if first.stdout != second.stdout {
		t.Fatalf("documents diverge across runs over the same state")
	}
}

// TestPlanOrientationFingerprintChangesWithManifestAndGrants (S1/S6): the
// fingerprint binds the machine facts to the state they were computed from —
// a manifest edit changes it (with the capability set untouched), a
// grants-state change changes it, and reverting the grants change restores
// the original digest (it is a function of state, never of history).
func TestPlanOrientationFingerprintChangesWithManifestAndGrants(t *testing.T) {
	bin := faustBin(t)

	// A manifest edit: one extra command (no new capability — the resolved
	// capability count stays put), and the fingerprint must still change.
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")
	base := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	fpBase := orientationOf(t, base)["envelope_fingerprint"].(string)
	edited := strings.Replace(planFixtureManifest,
		"commands:\n  build: go build ./...\n",
		"commands:\n  build: go build ./...\n  lint: echo lint\n", 1)
	if edited == planFixtureManifest {
		t.Fatal("fixture edit did not apply")
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	after := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	fpAfter := orientationOf(t, after)["envelope_fingerprint"].(string)
	if fpBase == fpAfter {
		t.Fatalf("fingerprint did not change with a manifest edit: %q", fpBase)
	}
	// The edit added no capability: counts are identical, so the change came
	// from the manifest facts the fingerprint binds, not from a new capability.
	envB, envA := oneEnvelope(t, base), oneEnvelope(t, after)
	cntB, _ := envB["data"].(map[string]any)["counts"].(map[string]any)
	cntA, _ := envA["data"].(map[string]any)["counts"].(map[string]any)
	if cntB["total"] != cntA["total"] || cntB["total"] != float64(8) {
		t.Fatalf("capability count moved with a command-only edit: %v vs %v", cntB, cntA)
	}

	// A grants-state change on its own: grant one capability, revoke it again.
	repo2 := fixtureRepo(t, planLandingManifest)
	grants2 := filepath.Join(t.TempDir(), "grants.yml")
	state2 := filepath.Join(t.TempDir(), "state")
	g0 := runPlanCLI(t, bin, repo2, grants2, state2, "plan", "--json")
	fp0 := orientationOf(t, g0)["envelope_fingerprint"].(string)
	if g := runPlanCLI(t, bin, repo2, grants2, state2, "grant", "--allow", "services/api"); g.exit != 0 {
		t.Fatalf("grant exit = %d (stdout: %q stderr: %q)", g.exit, g.stdout, g.stderr)
	}
	g1 := runPlanCLI(t, bin, repo2, grants2, state2, "plan", "--json")
	fp1 := orientationOf(t, g1)["envelope_fingerprint"].(string)
	if fp0 == fp1 {
		t.Fatalf("fingerprint did not change with a grants-state change: %q", fp0)
	}
	// --revoke addresses the grant by its capability fingerprint (the store is
	// keyed by fingerprint); the plan carries it.
	capFP, _ := planCapabilityByID(t, oneEnvelope(t, g1))["services/api"]["fingerprint"].(string)
	if capFP == "" {
		t.Fatal("services/api carries no fingerprint")
	}
	if rv := runPlanCLI(t, bin, repo2, grants2, state2, "grant", "--revoke", capFP); rv.exit != 0 {
		t.Fatalf("revoke exit = %d (stdout: %q stderr: %q)", rv.exit, rv.stdout, rv.stderr)
	}
	g2 := runPlanCLI(t, bin, repo2, grants2, state2, "plan", "--json")
	fp2 := orientationOf(t, g2)["envelope_fingerprint"].(string)
	if fp0 != fp2 {
		t.Fatalf("fingerprint is not a function of state: %q (no grants) vs %q (revoked back)", fp0, fp2)
	}
}

// TestPlanTextOutputHasNoOrientationLines (S2/S6, PRESERVE): the text output
// of plan gains no lines — no orientation content leaks into it, and the line
// structure of the resolved plan (header, paths, counts, one line per
// capability, one next per ungranted/expired, commands, checks, boundaries,
// routes, tooling) is exactly the pre-orientation one: 24 lines for the
// seeded fixture (9 fixed + 8 capabilities + 7 next).
func TestPlanTextOutputHasNoOrientationLines(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	seedPlanGrants(t, bin, repo, grants, state)

	r := runPlanCLI(t, bin, repo, grants, state, "plan")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, forbidden := range []string{"orientation", "SELF-ORIENTATION", "faust/orientation/v1", "envelope_fingerprint", "sha256:"} {
		if strings.Contains(r.stdout, forbidden) {
			t.Fatalf("text output carries orientation content (%q):\n%s", forbidden, r.stdout)
		}
	}
	lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	if len(lines) != 24 {
		t.Fatalf("text output has %d lines, want 24 (no new lines):\n%s", len(lines), r.stdout)
	}
	for _, line := range lines {
		ok := strings.HasPrefix(line, "resolved environment plan:") ||
			strings.HasPrefix(line, "  manifest:") ||
			strings.HasPrefix(line, "  grants:") ||
			strings.HasPrefix(line, "  counts:") ||
			strings.HasPrefix(line, "    ") ||
			strings.HasPrefix(line, "  next:") ||
			strings.HasPrefix(line, "  commands:") ||
			strings.HasPrefix(line, "  declared checks:") ||
			strings.HasPrefix(line, "  boundaries:") ||
			strings.HasPrefix(line, "  context routes:") ||
			strings.HasPrefix(line, "  tooling:")
		if !ok {
			t.Fatalf("unexpected text line (a new line the plan never had): %q", line)
		}
	}
}

// ---- S2 of faust-agent-accessibility: plan --task (one-call landing) ------

// plan --task --json embeds the routed slice under the additive data.task_slice
// key: the same object show --task --json serves, with exactly its twelve keys
// (task, route, sections, tokens_estimate, budget_tokens, over_budget,
// truncated, digest, routes_declared, matched_triggers, contract_generation —
// faust-intent-precision S1/S2 made routes_declared and matched_triggers
// additive on the shared showTaskData object, riding before contract_generation),
// byte for byte — one route-selection behaviour, never restated (S2.1/S2.2).
func TestPlanTaskSliceMatchesShowTaskSlice(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	planR := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "please build it", "--json")
	if planR.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", planR.exit, planR.stdout, planR.stderr)
	}
	showR := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "please build it", "--json")
	if showR.exit != 0 {
		t.Fatalf("show exit = %d, want 0 (stdout: %q stderr: %q)", showR.exit, showR.stdout, showR.stderr)
	}

	planEnv := oneEnvelope(t, planR)
	showEnv := oneEnvelope(t, showR)
	planData, _ := planEnv["data"].(map[string]any)
	slice, present := planData["task_slice"]
	if !present {
		t.Fatalf("data.task_slice absent with --task: %v", planData)
	}
	sl, _ := slice.(map[string]any)
	wantKeys := []string{"task", "route", "sections", "tokens_estimate", "budget_tokens", "over_budget", "truncated", "content", "digest", "routes_declared", "matched_triggers", "matched_route_ids", "contract_generation"}
	if len(sl) != len(wantKeys) {
		t.Fatalf("task_slice carries %d keys (%v), want exactly %d", len(sl), sl, len(wantKeys))
	}
	for _, k := range wantKeys {
		if _, ok := sl[k]; !ok {
			t.Fatalf("task_slice missing key %q: %v", k, sl)
		}
	}
	if sl["task"] != "please build it" || sl["route"] != "build-task" {
		t.Fatalf("task_slice task/route wrong: %v", sl)
	}
	content, _ := sl["content"].(string)
	if !strings.Contains(content, "commands.build: go build ./...") {
		t.Fatalf("task_slice content missing the routed section:\n%s", content)
	}
	// The compact digest rides inside the slice object, identically for both
	// commands; its measured cost stays strictly below the slice's own.
	digest, ok := sl["digest"].(map[string]any)
	if !ok {
		t.Fatalf("task_slice.digest missing: %v", sl)
	}
	dest, _ := digest["tokens_estimate"].(float64)
	sliceEst, _ := sl["tokens_estimate"].(float64)
	if dest <= 0 {
		t.Fatalf("task_slice.digest.tokens_estimate = %v, want > 0", digest["tokens_estimate"])
	}
	fullR := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "nothing matches this task", "--json")
	if fullR.exit != 0 {
		t.Fatalf("plan fallback exit = %d, want 0", fullR.exit)
	}
	fullSlice, _ := oneEnvelope(t, fullR)["data"].(map[string]any)["task_slice"].(map[string]any)
	fullEst, _ := fullSlice["tokens_estimate"].(float64)
	fullDigest, _ := fullSlice["digest"].(map[string]any)
	fullDigestEst, _ := fullDigest["tokens_estimate"].(float64)
	if fullDigestEst <= 0 || fullDigestEst >= fullEst {
		t.Fatalf("digest tokens_estimate = %v must be > 0 and strictly lower than the full slice render %v (routed slice %v)", fullDigestEst, fullEst, sliceEst)
	}
	// The slice is the same object show --task --json serves: the two data
	// payloads marshal byte-identically (maps sort keys, so this is exact).
	showData, _ := showEnv["data"].(map[string]any)
	pb, err := json.Marshal(sl)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := json.Marshal(showData)
	if err != nil {
		t.Fatal(err)
	}
	if string(pb) != string(sb) {
		t.Fatalf("plan task_slice diverges from show --task data:\nplan: %s\nshow: %s", pb, sb)
	}
}

// A task matching no route reports route: none with the full render — the
// same documented fallback show --task uses, under the default budget (S2.1).
func TestPlanTaskNoMatchRouteNone(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	planR := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "nothing matches this task", "--json")
	if planR.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", planR.exit, planR.stdout, planR.stderr)
	}
	showR := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "nothing matches this task", "--json")
	if showR.exit != 0 {
		t.Fatalf("show exit = %d, want 0 (stdout: %q stderr: %q)", showR.exit, showR.stdout, showR.stderr)
	}

	planData, _ := oneEnvelope(t, planR)["data"].(map[string]any)
	slice, present := planData["task_slice"]
	if !present {
		t.Fatalf("data.task_slice absent with --task: %v", planData)
	}
	sl, _ := slice.(map[string]any)
	if sl["route"] != "none" {
		t.Fatalf("task_slice.route = %v, want none", sl["route"])
	}
	if secs, _ := sl["sections"].([]any); len(secs) != 0 {
		t.Fatalf("task_slice.sections = %v, want an empty array", sl["sections"])
	}
	if sl["budget_tokens"] != float64(2000) {
		t.Fatalf("task_slice.budget_tokens = %v, want the documented default 2000", sl["budget_tokens"])
	}
	if sl["over_budget"] != false || sl["truncated"] != false {
		t.Fatalf("task_slice over_budget/truncated wrong: %v", sl)
	}
	content, _ := sl["content"].(string)
	// The full render: the same body plain show renders, not a section slice.
	if !strings.Contains(content, "commands:") || !strings.Contains(content, "services:") {
		t.Fatalf("task_slice content is not the full render:\n%s", content)
	}
	showData, _ := oneEnvelope(t, showR)["data"].(map[string]any)
	if showData["content"] != content {
		t.Fatalf("plan fallback content diverges from show --task:\nplan: %s\nshow: %s", content, showData["content"])
	}
}

// Determinism and the preservation gate: plan --task is a pure function of
// the manifest and the task string (same bytes on rerun, S2.3), and without
// the flag the key is absent and the flagless document never grows one —
// the same data keys for a manifest that declares context.tasks and one that
// declares none (S2.1).
func TestPlanTaskDeterminismAndFlaglessPreservation(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	first := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "build it", "--json")
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "build it", "--json")
	if first.exit != 0 || first.stdout != second.stdout || first.stderr != second.stderr {
		t.Fatalf("plan --task is not deterministic:\nfirst:  %q\nsecond: %q", first.stdout, second.stdout)
	}

	flagless := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if flagless.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", flagless.exit, flagless.stdout, flagless.stderr)
	}
	data, _ := oneEnvelope(t, flagless)["data"].(map[string]any)
	if _, present := data["task_slice"]; present {
		t.Fatalf("data.task_slice present without --task: %v", data)
	}

	// The same fixture without the context.tasks section: the flagless data
	// key set is identical — declaring routes never changes flagless plan.
	noTasks := strings.Replace(planFixtureManifest, `context:
  tasks:
    - id: build-task
      triggers: ["build"]
      sections: ["commands"]
`, "", 1)
	if noTasks == planFixtureManifest {
		t.Fatal("fixture surgery failed: the context block was not found")
	}
	plainRepo := fixtureRepo(t, noTasks)
	if err := os.MkdirAll(filepath.Join(plainRepo, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plainRepo, "skills", "demo.md"), []byte("# demo skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := runPlanCLI(t, bin, plainRepo, grants, state, "plan", "--json")
	if plain.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", plain.exit, plain.stdout, plain.stderr)
	}
	plainData, _ := oneEnvelope(t, plain)["data"].(map[string]any)
	if _, present := plainData["task_slice"]; present {
		t.Fatalf("data.task_slice present without --task on a tasks-free manifest: %v", plainData)
	}
	withKeys := sortedMapKeys(data)
	withoutKeys := sortedMapKeys(plainData)
	if strings.Join(withKeys, ",") != strings.Join(withoutKeys, ",") {
		t.Fatalf("flagless data keys diverge between a tasks-bearing and a tasks-free manifest:\nwith:    %v\nwithout: %v", withKeys, withoutKeys)
	}
}

// sortedMapKeys returns the sorted keys of a decoded JSON object.
func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Text mode with --task is additive: every existing line stays, the task
// slice block rides on top, and the output is reproducible (S2.3).
func TestPlanTextWithTaskAdditive(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	first := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "build it")
	if first.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	if !strings.HasPrefix(first.stdout, "resolved environment plan:\n") {
		t.Fatalf("text output no longer opens with the plan summary:\n%s", first.stdout)
	}
	for _, want := range []string{
		"counts: 8 (0 granted, 8 not granted, 0 expired)",
		"task slice: route build-task",
		"commands.build: go build ./...",
		"commands.test: go test ./...",
	} {
		if !strings.Contains(first.stdout, want) {
			t.Fatalf("text output missing %q:\n%s", want, first.stdout)
		}
	}
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "build it")
	if second.exit != first.exit || second.stdout != first.stdout || second.stderr != first.stderr {
		t.Fatalf("plan --task text is not reproducible:\nfirst:  %q\nsecond: %q", first.stdout, second.stdout)
	}
	// Without the flag the text carries no task-slice block at all.
	flagless := runPlanCLI(t, bin, repo, grants, state, "plan")
	if flagless.exit != 0 || strings.Contains(flagless.stdout, "task slice:") {
		t.Fatalf("flagless plan text changed or carries a task-slice block:\n%s", flagless.stdout)
	}
}

// Exit codes are unchanged with the new flag (S2.4): an invalid manifest is
// still exit 2, a valueless --task is still exit 1 usage.
func TestPlanTaskExitCodesUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	badRepo := fixtureRepo(t, "version: 1\nname: demo\nshort: demo\npurpose: Broken.\nbogus: 1\n")
	bad := runPlanCLI(t, bin, badRepo, grants, state, "plan", "--task", "build", "--json")
	if bad.exit != 2 {
		t.Fatalf("invalid manifest with --task: exit = %d, want 2 (stdout: %q stderr: %q)", bad.exit, bad.stdout, bad.stderr)
	}
	env := oneEnvelope(t, bad)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", env["error"])
	}

	valueless := runPlanCLI(t, bin, repo, grants, state, "plan", "--task")
	if valueless.exit != 1 || !strings.Contains(valueless.stderr, "flag needs an argument: --task") {
		t.Fatalf("valueless --task: exit = %d, stderr = %q (want 1, flag needs an argument)", valueless.exit, valueless.stderr)
	}
}

// ---- S1: data.contract_generation on the four read surfaces ---------------

// servedContractGeneration reads the one computed contract_generation value
// `schema --json` serves for this binary: every read surface of S1.1 must
// carry exactly this value (computed, never hand-maintained).
func servedContractGeneration(t *testing.T) string {
	t.Helper()
	_, doc := schemaEnvelope(t)
	data, _ := doc["data"].(map[string]any)
	gen, _ := data["contract_generation"].(string)
	if gen == "" {
		t.Fatalf("schema --json data.contract_generation is empty: %v", data)
	}
	return gen
}

// TestPlanJSONCarriesContractGeneration (S1.1/S1.2/S1.3): `plan --json` emits
// the additive data.contract_generation key — the value `schema --json` serves
// for the same binary — as the last key of data; a repeat invocation is
// byte-identical, no existing field moves, the text output stays byte-
// identical and carries no hash, and the read writes nothing. The embedded
// task_slice of `plan --task --json` is the same showTaskData object
// `show --task --json` serves, so it carries the same key.
func TestPlanJSONCarriesContractGeneration(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	want := servedContractGeneration(t)

	before := snapshot(t, repo)
	first := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if first.exit != 0 {
		t.Fatalf("plan --json exit = %d (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	data, _ := oneEnvelope(t, first)["data"].(map[string]any)
	if got, _ := data["contract_generation"].(string); got != want {
		t.Fatalf("plan data.contract_generation = %q, want schema --json's %q", got, want)
	}
	if !strings.Contains(first.stdout, `"contract_generation":"`+want+`"},"warnings":`) {
		t.Fatalf("data.contract_generation must ride as the last key of data: %q", first.stdout)
	}

	// Deterministic: the second run is byte-identical (invariant 5).
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if second != first {
		t.Fatalf("plan --json is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", first, second)
	}

	// plan --task --json embeds the very showTaskData object show --task --json
	// serves, so both carry the key.
	task := runPlanCLI(t, bin, repo, grants, state, "plan", "--task", "build", "--json")
	if task.exit != 0 {
		t.Fatalf("plan --task --json exit = %d (stdout: %q stderr: %q)", task.exit, task.stdout, task.stderr)
	}
	tdata, _ := oneEnvelope(t, task)["data"].(map[string]any)
	if got, _ := tdata["contract_generation"].(string); got != want {
		t.Fatalf("plan --task data.contract_generation = %q, want %q", got, want)
	}
	slice, _ := tdata["task_slice"].(map[string]any)
	if got, _ := slice["contract_generation"].(string); got != want {
		t.Fatalf("plan --task data.task_slice.contract_generation = %q, want %q", got, want)
	}

	// Text: previous behavior unchanged — byte-identical on repeat, no hash.
	textFirst := runPlanCLI(t, bin, repo, grants, state, "plan")
	textSecond := runPlanCLI(t, bin, repo, grants, state, "plan")
	if textFirst.exit != 0 || textFirst != textSecond {
		t.Fatalf("plan text not byte-identical on repeat: %+v vs %+v", textFirst, textSecond)
	}
	if strings.Contains(textFirst.stdout, "contract_generation") || strings.Contains(textFirst.stdout, want) {
		t.Fatalf("plan text must stay byte-identical (no contract_generation): %q", textFirst.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
	assertStateUntouched(t, state)
}

// ---- faust-session-config: the additive data.session object ----------------

// planSessionManifest declares the full session surface at once: boundaries
// with why text on two of the four sides, a tools allowlist entry carrying
// why/cost/when plus a denied list, one tooling.agents declaration
// (name/why/when) and one prompts[] entry — enough for every member of the
// session object to be observed with declared values.
const planSessionManifest = `version: 1
name: session
short: session
purpose: Fixture for the plan session object.
path: "."
stack:
  - go
commands:
  build: go build ./...
boundaries:
  deny_paths:
    - pattern: "secrets/**"
      why: "key material never leaves the repo"
    - "ops/prod/**"
  deny_commands:
    - "git push --force"
  deny_classes:
    - git_hooks
  protected_paths:
    - pattern: "go.sum"
      why: "generated by the toolchain"
tooling:
  agents:
    - name: reviewer
      why: "reviews every change"
      when: "before merge"
tools:
  allowed:
    - name: rg
      why: "fast search"
      cost: cheap
      when: "code search"
  denied:
    - rm
prompts:
  - id: style
    triggers: ["review"]
    when: task_match
    text: "Follow the repo style guide."
verification:
  checks:
    - echo one
`

// sessionOf extracts data.session from a plan envelope and fails the test
// when the object is missing or not an object.
func sessionOf(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if r.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	sess, ok := data["session"].(map[string]any)
	if !ok || sess == nil {
		t.Fatalf("data.session missing or not an object: %v", data["session"])
	}
	return sess
}

// TestPlanJSONSessionGolden: data.session is the additive object with exactly
// the served keys — rules, tools, subagents, prompts, capabilities,
// contract_generation — carrying the declared values verbatim: the boundaries
// with their why text (the same entries the guard verdicts and diff check
// judge), the tools allowlist entries {name, why, cost, when} and the denied
// list, the tooling.agents declarations {name, why, when} with grant_status
// per agents/<name> capability (the same store.State mapping as
// data.capabilities), the declared prompts[] verbatim, the same resolved
// capabilities array data.capabilities serves and the same computed
// contract_generation. Every list is an empty array when the manifest
// declares none, never omitted; two runs are byte-identical; every
// pre-existing data key keeps its position, name, type and meaning, and
// contract_generation stays the last key of data.
func TestPlanJSONSessionGolden(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, planSessionManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml") // never written
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	sess := sessionOf(t, r)

	// Exact key set of the session object.
	wantKeys := []string{"capabilities", "contract_generation", "prompts", "rules", "subagents", "tools"}
	if got := sortedMapKeys(sess); strings.Join(got, ",") != strings.Join(wantKeys, ",") {
		t.Fatalf("session keys = %v, want %v", got, wantKeys)
	}

	// rules: the boundaries as the guard verdicts and diff check judge them,
	// with the declared why text; entries without why carry an empty why.
	rules, _ := sess["rules"].(map[string]any)
	if rules == nil {
		t.Fatalf("session.rules is null: %v", sess["rules"])
	}
	if got := sortedMapKeys(rules); strings.Join(got, ",") != "deny_classes,deny_commands,deny_paths,protected_paths" {
		t.Fatalf("session.rules keys = %v", got)
	}
	wantRules := map[string][]map[string]string{
		"deny_paths": {
			{"pattern": "secrets/**", "why": "key material never leaves the repo"},
			{"pattern": "ops/prod/**", "why": ""},
		},
		"deny_commands": {
			{"pattern": "git push --force", "why": ""},
		},
		"protected_paths": {
			{"pattern": "go.sum", "why": "generated by the toolchain"},
		},
	}
	for key, want := range wantRules {
		got, _ := rules[key].([]any)
		if len(got) != len(want) {
			t.Fatalf("session.rules.%s = %v, want %v", key, got, want)
		}
		for i, w := range want {
			entry, _ := got[i].(map[string]any)
			if entry == nil {
				t.Fatalf("session.rules.%s[%d] not an object: %v", key, i, got[i])
			}
			if got := sortedMapKeys(entry); strings.Join(got, ",") != "pattern,why" {
				t.Fatalf("session.rules.%s[%d] keys = %v, want pattern,why", key, i, got)
			}
			if entry["pattern"] != w["pattern"] || entry["why"] != w["why"] {
				t.Fatalf("session.rules.%s[%d] = %v, want %v", key, i, entry, w)
			}
		}
	}
	classes, _ := rules["deny_classes"].([]any)
	if len(classes) != 1 || classes[0] != "git_hooks" {
		t.Fatalf("session.rules.deny_classes = %v, want [git_hooks]", classes)
	}

	// tools: the manifest tools allowlist (allowed entries with why/cost/when)
	// and the denied list.
	tools, _ := sess["tools"].(map[string]any)
	if tools == nil {
		t.Fatalf("session.tools is null: %v", sess["tools"])
	}
	if got := sortedMapKeys(tools); strings.Join(got, ",") != "allowed,denied" {
		t.Fatalf("session.tools keys = %v", got)
	}
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 1 {
		t.Fatalf("session.tools.allowed = %v, want one entry", allowed)
	}
	toolEntry, _ := allowed[0].(map[string]any)
	if toolEntry == nil {
		t.Fatalf("session.tools.allowed[0] not an object: %v", allowed[0])
	}
	if got := sortedMapKeys(toolEntry); strings.Join(got, ",") != "cost,name,when,why" {
		t.Fatalf("session.tools.allowed[0] keys = %v, want cost,name,when,why", got)
	}
	for key, want := range map[string]string{"name": "rg", "why": "fast search", "cost": "cheap", "when": "code search"} {
		if toolEntry[key] != want {
			t.Fatalf("session.tools.allowed[0].%s = %v, want %q", key, toolEntry[key], want)
		}
	}
	denied, _ := tools["denied"].([]any)
	if len(denied) != 1 || denied[0] != "rm" {
		t.Fatalf("session.tools.denied = %v, want [rm]", denied)
	}

	// subagents: the tooling.agents declarations with grant_status per
	// agents/<name> capability — not_granted with no grants file.
	subs, _ := sess["subagents"].([]any)
	if len(subs) != 1 {
		t.Fatalf("session.subagents = %v, want one entry", subs)
	}
	sub, _ := subs[0].(map[string]any)
	if sub == nil {
		t.Fatalf("session.subagents[0] not an object: %v", subs[0])
	}
	if got := sortedMapKeys(sub); strings.Join(got, ",") != "grant_status,name,when,why" {
		t.Fatalf("session.subagents[0] keys = %v, want grant_status,name,when,why", got)
	}
	if sub["name"] != "reviewer" || sub["why"] != "reviews every change" || sub["when"] != "before merge" {
		t.Fatalf("session.subagents[0] declaration wrong: %v", sub)
	}
	if sub["grant_status"] != "not_granted" {
		t.Fatalf("session.subagents[0].grant_status = %v, want not_granted with no grants file", sub["grant_status"])
	}

	// prompts: the declared prompts[] verbatim.
	prompts, _ := sess["prompts"].([]any)
	if len(prompts) != 1 {
		t.Fatalf("session.prompts = %v, want one entry", prompts)
	}
	prompt, _ := prompts[0].(map[string]any)
	if prompt == nil {
		t.Fatalf("session.prompts[0] not an object: %v", prompts[0])
	}
	if got := sortedMapKeys(prompt); strings.Join(got, ",") != "id,text,triggers,when" {
		t.Fatalf("session.prompts[0] keys = %v, want id,text,triggers,when", got)
	}
	if prompt["id"] != "style" || prompt["when"] != "task_match" || prompt["text"] != "Follow the repo style guide." {
		t.Fatalf("session.prompts[0] wrong: %v", prompt)
	}
	triggers, _ := prompt["triggers"].([]any)
	if len(triggers) != 1 || triggers[0] != "review" {
		t.Fatalf("session.prompts[0].triggers = %v, want [review]", prompt["triggers"])
	}

	// capabilities: the same resolved capabilities array data.capabilities
	// serves (fingerprint + status included), byte for byte.
	sessCaps, err := json.Marshal(sess["capabilities"])
	if err != nil {
		t.Fatal(err)
	}
	env := oneEnvelope(t, r)
	data, _ := env["data"].(map[string]any)
	dataCaps, err := json.Marshal(data["capabilities"])
	if err != nil {
		t.Fatal(err)
	}
	if string(sessCaps) != string(dataCaps) {
		t.Fatalf("session.capabilities diverges from data.capabilities:\nsession: %s\ndata:    %s", sessCaps, dataCaps)
	}
	byID := planCapabilityByID(t, env)
	agentCap, present := byID["agents/reviewer"]
	if !present {
		t.Fatalf("agents/reviewer capability missing: %v", byID)
	}
	if fp, _ := agentCap["fingerprint"].(string); !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
		t.Fatalf("agents/reviewer fingerprint = %q, want sha256:<64 hex>", fp)
	}

	// contract_generation: the same computed identifier data carries.
	if sess["contract_generation"] != data["contract_generation"] {
		t.Fatalf("session.contract_generation = %v, want data's %v", sess["contract_generation"], data["contract_generation"])
	}
	if got, _ := sess["contract_generation"].(string); got != servedContractGeneration(t) {
		t.Fatalf("session.contract_generation = %q, want schema --json's %q", got, servedContractGeneration(t))
	}

	// PRESERVE: every pre-existing data key is still there, and
	// contract_generation still rides as the last key of data.
	for _, key := range []string{"manifest_path", "grants_path", "capabilities", "counts", "commands",
		"verification_checks", "boundaries", "context_routes", "context_docs", "context_links",
		"manifest_version", "tooling", "orientation", "context_route_triggers", "contract_generation"} {
		if _, present := data[key]; !present {
			t.Fatalf("existing plan key %q missing from data: %v", key, data)
		}
	}
	wantGen, _ := data["contract_generation"].(string)
	if !strings.Contains(r.stdout, `"contract_generation":"`+wantGen+`"},"warnings":`) {
		t.Fatalf("contract_generation must still ride as the last key of data: %q", r.stdout)
	}

	// Determinism: the second run is byte-identical, and the read wrote
	// nothing (the grants file was never created, the state dir untouched).
	second := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if second.exit != r.exit || second.stdout != r.stdout || second.stderr != r.stderr {
		t.Fatalf("second run diverges:\nfirst:  %q\nsecond: %q", r.stdout, second.stdout)
	}
	if _, err := os.Stat(grants); !os.IsNotExist(err) {
		t.Fatalf("plan must not create the grants file (%v)", err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("plan created the state dir (%v)", err)
	}

	// The grant_status follows the same store.State mapping as the
	// capabilities: granting agents/reviewer moves it to granted.
	g := runPlanCLI(t, bin, repo, grants, state, "grant", "--allow", "agents/reviewer")
	if g.exit != 0 {
		t.Fatalf("grant --allow agents/reviewer exit = %d (stdout: %q stderr: %q)", g.exit, g.stdout, g.stderr)
	}
	r2 := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	sess2 := sessionOf(t, r2)
	subs2, _ := sess2["subagents"].([]any)
	if len(subs2) != 1 {
		t.Fatalf("session.subagents after grant = %v, want one entry", subs2)
	}
	sub2, _ := subs2[0].(map[string]any)
	if sub2["grant_status"] != "granted" {
		t.Fatalf("session.subagents[0].grant_status after grant = %v, want granted", sub2["grant_status"])
	}
}

// TestPlanJSONSessionEmptyListsNeverOmitted: a manifest that declares no
// agents, no prompts, no tools and no boundaries still gets the session
// object with every list present as an empty array — never null, never
// omitted — and the same capabilities/contract_generation members.
func TestPlanJSONSessionEmptyListsNeverOmitted(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, planLandingManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	sess := sessionOf(t, r)

	for key := range map[string]bool{"subagents": true, "prompts": true} {
		arr, present := sess[key].([]any)
		if !present {
			t.Fatalf("session.%s must be present even when empty: %v", key, sess)
		}
		if sess[key] == nil {
			t.Fatalf("session.%s must never be null: %v", key, sess)
		}
		if len(arr) != 0 {
			t.Fatalf("session.%s = %v, want an empty array", key, sess[key])
		}
	}
	tools, _ := sess["tools"].(map[string]any)
	if tools == nil {
		t.Fatalf("session.tools is null: %v", sess["tools"])
	}
	for key := range map[string]bool{"allowed": true, "denied": true} {
		if tools[key] == nil {
			t.Fatalf("session.tools.%s must never be null: %v", key, tools)
		}
		if arr, _ := tools[key].([]any); len(arr) != 0 {
			t.Fatalf("session.tools.%s = %v, want an empty array", key, tools[key])
		}
	}
	rules, _ := sess["rules"].(map[string]any)
	if rules == nil {
		t.Fatalf("session.rules is null: %v", sess["rules"])
	}
	for key := range map[string]bool{"deny_paths": true, "deny_commands": true, "deny_classes": true, "protected_paths": true} {
		if rules[key] == nil {
			t.Fatalf("session.rules.%s must never be null: %v", key, rules)
		}
		if arr, _ := rules[key].([]any); len(arr) != 0 {
			t.Fatalf("session.rules.%s = %v, want an empty array", key, rules[key])
		}
	}
	if caps, _ := sess["capabilities"].([]any); len(caps) == 0 {
		t.Fatalf("session.capabilities must carry the resolved capabilities: %v", sess["capabilities"])
	}
	if gen, _ := sess["contract_generation"].(string); gen == "" {
		t.Fatalf("session.contract_generation must be present: %v", sess)
	}
}

// TestPlanJSONSessionToolsEmptyStringsWhenUndeclared: a tools.allowed entry
// that declares only name and cost carries empty why/when strings — the keys
// are always present, never omitted.
func TestPlanJSONSessionToolsEmptyStringsWhenUndeclared(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t) // tools.allowed: rg with cost only
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	sess := sessionOf(t, r)
	tools, _ := sess["tools"].(map[string]any)
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 1 {
		t.Fatalf("session.tools.allowed = %v, want one entry", allowed)
	}
	entry, _ := allowed[0].(map[string]any)
	if got := sortedMapKeys(entry); strings.Join(got, ",") != "cost,name,when,why" {
		t.Fatalf("session.tools.allowed[0] keys = %v, want cost,name,when,why", got)
	}
	if entry["name"] != "rg" || entry["cost"] != "cheap" {
		t.Fatalf("session.tools.allowed[0] = %v, want name rg cost cheap", entry)
	}
	if entry["why"] != "" || entry["when"] != "" {
		t.Fatalf("undeclared why/when must be empty strings, not omitted: %v", entry)
	}
}
