package main

// v5 provisioning capability CLI tests (odd/tasks/faust-v5-provisioning.md
// W2, C3/C4): the grant gate and the lockfile treat the new agents/<name> and
// jobs/<id> capabilities generically, exactly like the pre-v5 types.
//
// C3 — `grant --list --json` reports them with capability_type agents/jobs; a
// matching grant allows the capability, an absence or mismatch is a refusal
// with exit 5 and no side effect, and the refusal's `next` never carries a
// runnable grant (the S28.1 precedent). Expiry stays a static check at
// consumption with no daemon.
//
// C4 — `suite lock` and `suite apply` record the new capability identities
// deterministically and `suite check` detects their drift; a second `suite
// lock` on the same inputs is byte-identical. The lockfile shape and the
// pre-v5 entries are unchanged (the LockEntry/Lockfile/Marshal/ReadLock code
// is untouched and the pre-v5 documents are byte-identical — see the C2
// regression in internal/suite/v5_capability_test.go).
//
// Hermetic: every test gets its own HOME, config dir, state dir and repo temp
// dir. Nothing is spawned (invariant 9): launch is W4.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v5CapManifest declares one capability of the new types plus a service and an
// MCP server, so the lockfile and grant surfaces are exercised with the new
// capabilities alongside pre-v5 ones.
const v5CapManifest = `version: 1
name: v5cap
short: v5cap
purpose: v5 capability CLI test manifest.
path: "."
services:
  - name: api
    cmd: sleep 30
    readiness:
      port: 45873
tooling:
  agents:
    - name: reviewer
      why: reviews diffs
      when: before commit
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
tools:
  allowed:
    - name: git
context:
  docs:
    - README.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook.
jobs:
  - id: lint
    cmd: golangci-lint run
  - id: test
    cmd: go test ./...
    cwd: backend
    depends_on: [lint]
`

// v5CapRepo builds the fixture repo: the manifest plus the context.docs file
// the containment rule requires to exist.
func v5CapRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t, v5CapManifest)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# v5 cap\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// v5LockEntry is one faust.lock capability entry, for asserting the recorded
// identities.
type v5LockEntry struct {
	ID          string         `yaml:"id"`
	Type        string         `yaml:"type"`
	Name        string         `yaml:"name"`
	Fingerprint string         `yaml:"fingerprint"`
	Doc         map[string]any `yaml:"doc"`
}

type v5LockFile struct {
	Version      int           `yaml:"version"`
	Short        string        `yaml:"short"`
	Capabilities []v5LockEntry `yaml:"capabilities"`
}

func readV5Lock(t *testing.T, repo string) v5LockFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repo, "faust.lock"))
	if err != nil {
		t.Fatalf("cannot read faust.lock: %v", err)
	}
	var lf v5LockFile
	if err := yamlUnmarshal(b, &lf); err != nil {
		t.Fatalf("cannot parse faust.lock: %v", err)
	}
	return lf
}

func v5FindLockEntry(lf v5LockFile, id string) *v5LockEntry {
	for i := range lf.Capabilities {
		if lf.Capabilities[i].ID == id {
			return &lf.Capabilities[i]
		}
	}
	return nil
}

// ---- C3: the grant gate is generic over the new types ----------------------

func TestV5GrantListReportsAgentsAndJobsTypes(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "grant", "--list", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --list exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	grants, _ := data["grants"].([]any)
	byKey := map[string]map[string]any{}
	for _, g := range grants {
		gm := g.(map[string]any)
		byKey[gm["capability_type"].(string)+"/"+gm["capability_name"].(string)] = gm
	}
	for _, want := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		g, ok := byKey[want]
		if !ok {
			t.Fatalf("grant --list missing %s; got keys: %v", want, keysOf(byKey))
		}
		if g["status"] != "active" {
			t.Fatalf("%s status = %v, want active", want, g["status"])
		}
	}
	// The pre-v5 types are still reported alongside the new ones.
	if _, ok := byKey["services/api"]; !ok {
		t.Fatalf("grant --list lost the pre-v5 services/api entry: %v", keysOf(byKey))
	}
}

func TestV5GrantAllowsAgentJobCapabilities(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	grantAll(t, bin, repo, env)

	// With every capability granted — including agents/reviewer and the jobs —
	// the require-grants gate passes.
	r := runIn(t, bin, repo, env, "suite", "check", "--require-grants", "--json")
	if r.exit != 0 {
		t.Fatalf("suite check --require-grants exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}

	// The new capabilities are genuinely granted (active), not merely absent
	// from the refusal: a matching grant allows them.
	l := runIn(t, bin, repo, env, "grant", "--list", "--json")
	if l.exit != 0 {
		t.Fatalf("grant --list exit = %d (stdout: %q)", l.exit, l.stdout)
	}
	lgrants, _ := envelopeData(t, l)["grants"].([]any)
	active := map[string]bool{}
	for _, gr := range lgrants {
		gm := gr.(map[string]any)
		if gm["status"] == "active" {
			active[gm["capability_type"].(string)+"/"+gm["capability_name"].(string)] = true
		}
	}
	for _, want := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		if !active[want] {
			t.Fatalf("%s is not active after grant --all; the matching grant did not allow it: %v", want, active)
		}
	}
}

func TestV5GrantAbsenceRefusesExit5Narrow(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}

	// No grants at all: the gate refuses with exit 5.
	r := runIn(t, bin, repo, env, "suite", "check", "--require-grants", "--json")
	if r.exit != 5 {
		t.Fatalf("suite check --require-grants exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	env1 := oneEnvelope(t, r)
	errObj, _ := env1["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error = %v, want code capability_not_granted", env1["error"])
	}
	// The refusal names the new capabilities.
	msg, _ := errObj["message"].(string)
	for _, want := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("refusal message %q does not name %s", msg, want)
		}
	}
	// S28.1: the narrow refusal shape — every next entry asks a human and
	// carries no runnable grant command.
	next, _ := env1["next"].([]any)
	if len(next) == 0 {
		t.Fatalf("refusal carries no next entries: %v", env1)
	}
	for i, n := range next {
		nm := n.(map[string]any)
		if cmd, present := nm["command"]; present && cmd != nil {
			t.Fatalf("next[%d] carries a runnable grant command %v; the refusal must be narrow (S28.1)", i, cmd)
		}
	}
	// No side effect: the refusal wrote no grants file.
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err == nil {
		t.Fatalf("refusal created a grants file at %s; it must have no side effect", grantsPath)
	}
}

func TestV5GrantExpiryIsAStaticConsumptionCheck(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	// Grant only the agent, with an expiry already in the past.
	g := runIn(t, bin, repo, env, "grant", "--allow", "agents/reviewer", "--expires-in", "1ns", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --allow agents/reviewer exit = %d (stdout: %q)", g.exit, g.stdout)
	}

	// At consumption the expired grant is not granted: exit 5, grant_expired,
	// naming the capability. No daemon — the check is the clock at consumption.
	r := runIn(t, bin, repo, env, "suite", "check", "--require-grants", "--json")
	if r.exit != 5 {
		t.Fatalf("suite check --require-grants exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	env1 := oneEnvelope(t, r)
	errObj, _ := env1["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "grant_expired" {
		t.Fatalf("error = %v, want code grant_expired", env1["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "agents/reviewer") {
		t.Fatalf("grant_expired message %q does not name agents/reviewer", msg)
	}
	// And the list reports the expiry statically.
	l := runIn(t, bin, repo, env, "grant", "--list", "--json")
	data := envelopeData(t, l)
	grants, _ := data["grants"].([]any)
	foundExpired := false
	for _, gr := range grants {
		gm := gr.(map[string]any)
		if gm["capability_type"] == "agents" && gm["capability_name"] == "reviewer" && gm["status"] == "expired" {
			foundExpired = true
		}
	}
	if !foundExpired {
		t.Fatalf("grant --list does not report agents/reviewer as expired: %v", grants)
	}
}

// ---- C4: the lockfile records the new identities deterministically ---------

func TestV5SuiteLockRecordsAgentsAndJobs(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if r.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	lf := readV5Lock(t, repo)

	agent := v5FindLockEntry(lf, "agents/reviewer")
	if agent == nil {
		t.Fatalf("faust.lock has no agents/reviewer entry: %v", lockIDs(lf))
	}
	if agent.Type != "agents" || agent.Name != "reviewer" || agent.Fingerprint == "" {
		t.Fatalf("agents/reviewer entry = %+v, want type agents name reviewer with a fingerprint", agent)
	}
	if agent.Doc["type"] != "agents" || agent.Doc["name"] != "reviewer" {
		t.Fatalf("agents/reviewer doc = %v, want type/name as declared", agent.Doc)
	}
	for _, id := range []string{"jobs/lint", "jobs/test"} {
		j := v5FindLockEntry(lf, id)
		if j == nil {
			t.Fatalf("faust.lock has no %s entry: %v", id, lockIDs(lf))
		}
		if j.Type != "jobs" || j.Fingerprint == "" {
			t.Fatalf("%s entry = %+v, want type jobs with a fingerprint", id, j)
		}
	}
	// The pre-v5 entries are recorded alongside, unchanged in shape.
	if v5FindLockEntry(lf, "services/api") == nil {
		t.Fatalf("faust.lock lost the pre-v5 services/api entry: %v", lockIDs(lf))
	}
}

func TestV5SuiteLockIsIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("first suite lock exit = %d", r.exit)
	}
	// The lockfile records the new capabilities, so the idempotency below is
	// about the new identities, not only the pre-v5 ones.
	if v5FindLockEntry(readV5Lock(t, repo), "agents/reviewer") == nil {
		t.Fatalf("faust.lock has no agents/reviewer entry: %v", lockIDs(readV5Lock(t, repo)))
	}
	first, err := os.ReadFile(filepath.Join(repo, "faust.lock"))
	if err != nil {
		t.Fatal(err)
	}
	r2 := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if r2.exit != 0 {
		t.Fatalf("second suite lock exit = %d", r2.exit)
	}
	second, err := os.ReadFile(filepath.Join(repo, "faust.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("second suite lock is not byte-identical:\nfirst:  %s\nsecond: %s", first, second)
	}
	data := envelopeData(t, r2)
	if data["changed"] != false {
		t.Fatalf("second suite lock changed = %v, want false", data["changed"])
	}
}

func TestV5SuiteCheckDetectsAgentDrift(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d", r.exit)
	}
	// One byte of the agent declaration: the fingerprint changes and the lock
	// is stale (fail-closed drift, exit 2).
	edited := strings.Replace(v5CapManifest, "why: reviews diffs", "why: reviews diffs harder", 1)
	if edited == v5CapManifest {
		t.Fatal("the fixture no longer contains the agent why this test edits")
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "suite", "check", "--json")
	if r.exit != 2 {
		t.Fatalf("suite check exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	env1 := oneEnvelope(t, r)
	drift, _ := env1["error"].(map[string]any)["violations"].([]any)
	named := false
	for _, d := range drift {
		dm := d.(map[string]any)
		if strings.Contains(dm["message"].(string), "agents/reviewer") {
			named = true
		}
	}
	if !named {
		t.Fatalf("lock drift does not name agents/reviewer: %v", drift)
	}
}

func TestV5SuiteCheckDetectsJobDrift(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d", r.exit)
	}
	edited := strings.Replace(v5CapManifest, "cmd: golangci-lint run", "cmd: golangci-lint run --fix", 1)
	if edited == v5CapManifest {
		t.Fatal("the fixture no longer contains the job cmd this test edits")
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "suite", "check", "--json")
	if r.exit != 2 {
		t.Fatalf("suite check exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	env1 := oneEnvelope(t, r)
	drift, _ := env1["error"].(map[string]any)["violations"].([]any)
	named := false
	for _, d := range drift {
		dm := d.(map[string]any)
		if strings.Contains(dm["message"].(string), "jobs/lint") {
			named = true
		}
	}
	if !named {
		t.Fatalf("lock drift does not name jobs/lint: %v", drift)
	}
}

func TestV5SuiteApplyRecordsAgentsAndJobs(t *testing.T) {
	bin := faustBin(t)
	repo := v5CapRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d", r.exit)
	}
	r := runIn(t, bin, repo, env, "suite", "apply", "--yes", "--json")
	if r.exit != 0 {
		t.Fatalf("suite apply exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	resPath, _ := data["resolution_path"].(string)
	if resPath == "" {
		t.Fatalf("suite apply data carries no resolution_path: %v", data)
	}
	raw, err := os.ReadFile(resPath)
	if err != nil {
		t.Fatalf("cannot read resolution %s: %v", resPath, err)
	}
	var res struct {
		Capabilities []struct {
			ID          string `json:"id"`
			Type        string `json:"type"`
			Fingerprint string `json:"fingerprint"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("cannot parse resolution: %v", err)
	}
	seen := map[string]bool{}
	for _, c := range res.Capabilities {
		seen[c.ID] = true
		if c.Fingerprint == "" {
			t.Fatalf("resolution capability %s carries no fingerprint", c.ID)
		}
	}
	for _, want := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		if !seen[want] {
			t.Fatalf("resolution does not record %s: %v", want, res.Capabilities)
		}
	}
}

// ---- helpers ----------------------------------------------------------------

func lockIDs(lf v5LockFile) []string {
	ids := make([]string, 0, len(lf.Capabilities))
	for _, c := range lf.Capabilities {
		ids = append(ids, c.ID)
	}
	return ids
}

func keysOf(m map[string]map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
