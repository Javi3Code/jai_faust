package main

// v5 provisioning read-surface tests (odd/tasks/faust-v5-provisioning.md
// W3, S1-S5): the grant, plan and show surfaces over the agents/<name> and
// jobs/<id> capabilities W2 (3d8f260) emits, plus the prompts[] composition
// of show --task.
//
//   R1 — grant --list/--pending (text and --json) report the new capability
//        types; --propose and the owner's --allow --from-proposal work
//        generically and proposals grant nothing; an absent or stale grant
//        yields exit 5 where activation is attempted and the refusal's next
//        never carries a runnable grant command (S28.1).
//   R2 — plan --json and suite plan render the provisioning capabilities
//        with their grant/diff status, without changing existing capability
//        rows or the envelope shape; no new exit code.
//   R3 — show (text and --json) and show --agents-md render prompts[] and
//        jobs[] declarations, plus the declared agents, as declarative
//        knowledge with their why documentation; one line per entry in text,
//        every declared free text flattened by agentsLineSafe; the --json
//        additions are omitempty and absent when the sections are.
//   R4 — show --task renders the new capability ids in its digest
//        capabilities line with line-safety flattening, so a newline inside
//        an agent name cannot forge additional contract lines; data.content
//        keeps the one-line-per-entry contract.
//   R5 — show --task composes the matching prompts[] text for a route that
//        matches its triggers, as text: no process spawn, no prompt to jai_faust
//        itself, no write into another harness's configuration.
//
// Hermetic: every test gets its own HOME, config dir, state dir and repo
// temp dir. Nothing is spawned (invariant 9): launch is W4.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// v5SurfacesManifest declares one agent, two jobs and two prompts alongside
// pre-v5 capabilities (a service, an MCP server, a tool, a context.docs path
// and a context.tasks route), so every W3 surface is exercised with the new
// declarations next to the pre-v5 ones.
const v5SurfacesManifest = `version: 1
name: v5surfaces
short: v5surfaces
purpose: v5 read-surface test manifest.
path: "."
commands:
  test: go test ./...
services:
  - name: api
    cmd: sleep 30
    readiness:
      port: 45879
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
  tasks:
    - id: deploy-route
      triggers:
        - deploy
      sections:
        - commands
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook.
  - id: lint-help
    triggers: [lint]
    when: always
    text: Run the linter first.
jobs:
  - id: lint
    cmd: golangci-lint run
  - id: test
    cmd: go test ./...
    cwd: backend
    env:
      CGO_ENABLED: "0"
    depends_on: [lint]
    when: task_match
`

// v5SurfacesRepo builds the fixture repo: the manifest plus the context.docs
// file the containment rule requires to exist.
func v5SurfacesRepo(t *testing.T) string {
	t.Helper()
	dir := fixtureRepo(t, v5SurfacesManifest)
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# v5 surfaces\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// v5FindCap returns the plan capability row with the given id.
func v5FindCap(t *testing.T, data map[string]any, id string) map[string]any {
	t.Helper()
	caps, _ := data["capabilities"].([]any)
	for _, c := range caps {
		cm := c.(map[string]any)
		if cm["id"] == id {
			return cm
		}
	}
	t.Fatalf("plan data has no capability %s: %v", id, data["capabilities"])
	return nil
}

// ---- R1: the grant surfaces are generic over the new types -----------------

// R1: the text form of grant --list reports the new capability types with
// their ids, alongside the pre-v5 ones.
func TestV5SurfacesGrantListTextReportsAgentsAndJobs(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	env := runtimeEnv(t)

	grantAll(t, bin, repo, env)

	r := runIn(t, bin, repo, env, "grant", "--list")
	if r.exit != 0 {
		t.Fatalf("grant --list exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	for _, want := range []string{"agents/reviewer", "jobs/lint", "jobs/test", "services/api"} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("grant --list text = %q, want it to name %s", r.stdout, want)
		}
	}
}

// R1: --propose works for the new types, grants nothing, --pending reports
// the proposals (text and --json) and the owner's --allow --from-proposal
// consumes the proposal into grants.yml.
func TestV5SurfacesGrantProposePendingAndFromProposal(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	env := runtimeEnv(t)

	// The agent asks: a proposal is written, and it grants nothing — no
	// grants file exists after a proposal.
	r := runIn(t, bin, repo, env, "grant", "--propose", "agents/reviewer", "--requested-by", "agent1", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --propose agents/reviewer exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	rj := runIn(t, bin, repo, env, "grant", "--propose", "jobs/lint", "--json")
	if rj.exit != 0 {
		t.Fatalf("grant --propose jobs/lint exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err == nil {
		t.Fatalf("a proposal created a grants file at %s; proposals grant nothing", grantsPath)
	}

	// --pending --json reports both proposals with their capability types.
	p := runIn(t, bin, repo, env, "grant", "--pending", "--json")
	if p.exit != 0 {
		t.Fatalf("grant --pending --json exit = %d (stdout: %q)", p.exit, p.stdout)
	}
	pdata := envelopeData(t, p)
	proposals, _ := pdata["proposals"].([]any)
	if len(proposals) != 2 {
		t.Fatalf("grant --pending carries %d proposals, want 2: %v", len(proposals), pdata["proposals"])
	}
	byCap := map[string]map[string]any{}
	for _, pr := range proposals {
		pm := pr.(map[string]any)
		byCap[pm["capability"].(string)] = pm
	}
	for _, want := range []string{"agents/reviewer", "jobs/lint"} {
		if _, ok := byCap[want]; !ok {
			t.Fatalf("grant --pending missing %s: %v", want, byCap)
		}
	}
	if byCap["agents/reviewer"]["capability_type"] != "agents" {
		t.Fatalf("proposal capability_type = %v, want agents", byCap["agents/reviewer"]["capability_type"])
	}
	if byCap["jobs/lint"]["capability_type"] != "jobs" {
		t.Fatalf("proposal capability_type = %v, want jobs", byCap["jobs/lint"]["capability_type"])
	}
	if byCap["agents/reviewer"]["requested_by"] != "agent1" {
		t.Fatalf("proposal requested_by = %v, want agent1", byCap["agents/reviewer"]["requested_by"])
	}

	// The text form names the proposals too.
	pt := runIn(t, bin, repo, env, "grant", "--pending")
	if pt.exit != 0 {
		t.Fatalf("grant --pending exit = %d (stdout: %q)", pt.exit, pt.stdout)
	}
	for _, want := range []string{"agents/reviewer", "jobs/lint"} {
		if !strings.Contains(pt.stdout, want) {
			t.Fatalf("grant --pending text = %q, want it to name %s", pt.stdout, want)
		}
	}

	// The owner's disposition: --allow --from-proposal consumes the proposal
	// into grants.yml.
	a := runIn(t, bin, repo, env, "grant", "--allow", "agents/reviewer", "--from-proposal", "--json")
	if a.exit != 0 {
		t.Fatalf("grant --allow --from-proposal agents/reviewer exit = %d (stdout: %q)", a.exit, a.stdout)
	}
	l := runIn(t, bin, repo, env, "grant", "--list", "--json")
	if l.exit != 0 {
		t.Fatalf("grant --list exit = %d (stdout: %q)", l.exit, l.stdout)
	}
	grants, _ := envelopeData(t, l)["grants"].([]any)
	found := false
	for _, g := range grants {
		gm := g.(map[string]any)
		if gm["capability_type"] == "agents" && gm["capability_name"] == "reviewer" && gm["status"] == "active" {
			found = true
		}
	}
	if !found {
		t.Fatalf("agents/reviewer is not an active grant after --allow --from-proposal: %v", grants)
	}
	// The consumed proposal is gone; the other one stays pending.
	p2 := runIn(t, bin, repo, env, "grant", "--pending", "--json")
	pdata2 := envelopeData(t, p2)
	if pdata2["count"] != float64(1) {
		t.Fatalf("grant --pending after consumption count = %v, want 1: %v", pdata2["count"], pdata2["proposals"])
	}
}

// R1: a stale grant (the declaration changed, the fingerprint moved) yields
// exit 5 where activation is attempted, the refusal names the capability and
// its next never carries a runnable grant command (S28.1).
func TestV5SurfacesStaleAgentGrantRefusesExit5Narrow(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	if g := runIn(t, bin, repo, env, "grant", "--allow", "agents/reviewer", "--json"); g.exit != 0 {
		t.Fatalf("grant --allow agents/reviewer exit = %d (stdout: %q)", g.exit, g.stdout)
	}
	// One byte of the agent declaration: the fingerprint moves and the grant
	// goes stale (fail-closed drift).
	edited := strings.Replace(v5SurfacesManifest, "why: reviews diffs", "why: reviews diffs harder", 1)
	if edited == v5SurfacesManifest {
		t.Fatal("the fixture no longer contains the agent why this test edits")
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("re-lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}

	r := runIn(t, bin, repo, env, "suite", "check", "--require-grants", "--json")
	if r.exit != 5 {
		t.Fatalf("suite check --require-grants exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	env1 := oneEnvelope(t, r)
	errObj, _ := env1["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "capability_not_granted" {
		t.Fatalf("error = %v, want code capability_not_granted", env1["error"])
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "agents/reviewer") {
		t.Fatalf("refusal message %q does not name agents/reviewer", msg)
	}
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
}

// ---- R2: plan and suite plan render the provisioning capabilities ----------

// R2: plan --json renders the new capabilities with their grant status and
// the existing rows keep their shape; the text form names them; after
// grant --all they are granted. No envelope change, no new exit code.
func TestV5SurfacesPlanRendersProvisioningCapabilities(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan --json exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	for _, id := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		c := v5FindCap(t, data, id)
		if c["status"] != "not_granted" {
			t.Fatalf("%s status = %v, want not_granted with no grants", id, c["status"])
		}
		if c["fingerprint"] == "" || c["fingerprint"] == nil {
			t.Fatalf("%s carries no fingerprint: %v", id, c)
		}
		if c["summary"] == "" || c["summary"] == nil {
			t.Fatalf("%s carries no summary: %v", id, c)
		}
	}
	// The pre-v5 rows are still there with their own shape.
	svc := v5FindCap(t, data, "services/api")
	if svc["type"] != "services" || svc["status"] != "not_granted" {
		t.Fatalf("services/api row changed: %v", svc)
	}
	// The ungranted new capabilities yield ask-the-human next entries with no
	// runnable grant command (S28.1).
	env1 := oneEnvelope(t, r)
	next, _ := env1["next"].([]any)
	named := map[string]bool{}
	for i, n := range next {
		nm := n.(map[string]any)
		if cmd, present := nm["command"]; present && cmd != nil {
			t.Fatalf("next[%d] carries a runnable grant command %v (S28.1)", i, cmd)
		}
		desc, _ := nm["description"].(string)
		for _, id := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
			if strings.Contains(desc, id) {
				named[id] = true
			}
		}
	}
	for _, id := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		if !named[id] {
			t.Fatalf("next does not name %s: %v", id, next)
		}
	}

	// The text form names them with their status.
	rt := runIn(t, bin, repo, env, "plan")
	if rt.exit != 0 {
		t.Fatalf("plan exit = %d (stdout: %q)", rt.exit, rt.stdout)
	}
	for _, want := range []string{"agents/reviewer: not_granted", "jobs/lint: not_granted", "jobs/test: not_granted"} {
		if !strings.Contains(rt.stdout, want) {
			t.Fatalf("plan text = %q, want it to contain %q", rt.stdout, want)
		}
	}

	// After grant --all the new capabilities are granted.
	grantAll(t, bin, repo, env)
	r2 := runIn(t, bin, repo, env, "plan", "--json")
	if r2.exit != 0 {
		t.Fatalf("plan --json (granted) exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	data2 := envelopeData(t, r2)
	for _, id := range []string{"agents/reviewer", "jobs/lint", "jobs/test"} {
		if c := v5FindCap(t, data2, id); c["status"] != "granted" {
			t.Fatalf("%s status = %v after grant --all, want granted", id, c["status"])
		}
	}
}

// R2: suite plan renders the new capabilities in its diff (added without a
// lock, unchanged after it), in text and --json, without changing the
// envelope shape or the pre-v5 rows.
func TestV5SurfacesSuitePlanRendersProvisioningCapabilities(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	env := runtimeEnv(t)

	// No lock: every declared capability is an add, the new ones included.
	r := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("suite plan --json exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	states := map[string]string{}
	for _, c := range caps {
		cm := c.(map[string]any)
		states[cm["id"].(string)] = cm["state"].(string)
	}
	for _, id := range []string{"agents/reviewer", "jobs/lint", "jobs/test", "services/api"} {
		if states[id] != "added" {
			t.Fatalf("%s state = %q, want added without a lock", id, states[id])
		}
	}

	rt := runIn(t, bin, repo, env, "suite", "plan")
	if rt.exit != 0 {
		t.Fatalf("suite plan exit = %d (stdout: %q)", rt.exit, rt.stdout)
	}
	for _, want := range []string{"+ agents/reviewer", "+ jobs/lint", "+ jobs/test"} {
		if !strings.Contains(rt.stdout, want) {
			t.Fatalf("suite plan text = %q, want it to contain %q", rt.stdout, want)
		}
	}

	// After the lock: unchanged, and the text form prints nothing actionable.
	if l := runIn(t, bin, repo, env, "suite", "lock", "--json"); l.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q)", l.exit, l.stdout)
	}
	r2 := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if r2.exit != 0 {
		t.Fatalf("suite plan --json (locked) exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	data2 := envelopeData(t, r2)
	caps2, _ := data2["capabilities"].([]any)
	for _, c := range caps2 {
		cm := c.(map[string]any)
		if cm["id"] == "agents/reviewer" && cm["state"] != "unchanged" {
			t.Fatalf("agents/reviewer state = %v after lock, want unchanged", cm["state"])
		}
	}
	rt2 := runIn(t, bin, repo, env, "suite", "plan")
	if rt2.exit != 0 {
		t.Fatalf("suite plan (locked) exit = %d (stdout: %q)", rt2.exit, rt2.stdout)
	}
	if strings.Contains(rt2.stdout, "agents/reviewer") {
		t.Fatalf("suite plan text after lock still names agents/reviewer: %q", rt2.stdout)
	}
}

// ---- R3: show renders prompts[], jobs[] and the declared agents ------------

// R3: the text form renders the prompts and jobs sections — one line per
// entry, with the declared values — next to the pre-v5 sections and the
// declared agents.
func TestV5SurfacesShowTextRendersPromptsAndJobs(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show")
	if r.exit != 0 {
		t.Fatalf("show exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"prompts:\n  - deploy-help (when: task_match) triggers: deploy: Check the deploy runbook.\n",
		"  - lint-help (when: always) triggers: lint: Run the linter first.\n",
		"jobs:\n  - lint: golangci-lint run\n",
		"jobs:\n  - lint: golangci-lint run\n  - test: go test ./... (cwd: backend, env: CGO_ENABLED=0, depends_on: lint, when: task_match)\n",
		// The declared agents keep rendering as declarative knowledge.
		"    - name: reviewer\n      why: reviews diffs\n      when: before commit\n",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("show text = %q, want it to contain %q", r.stdout, want)
		}
	}
	assertSnapshotUnchanged(t, repo, before)
}

// R3: show --json carries the prompts[] and jobs[] declarations; the keys
// are absent when the manifest declares neither section.
func TestV5SurfacesShowJSONRendersPromptsAndJobs(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)

	r := runFaust(t, bin, repo, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := oneEnvelope(t, r)["data"].(map[string]any)

	prompts, ok := data["prompts"].([]any)
	if !ok || len(prompts) != 2 {
		t.Fatalf("data.prompts = %v, want the two declared prompts", data["prompts"])
	}
	first, _ := prompts[0].(map[string]any)
	if first["id"] != "deploy-help" || first["when"] != "task_match" || first["text"] != "Check the deploy runbook." {
		t.Fatalf("prompts[0] = %v, want the declared deploy-help", first)
	}
	if tr, _ := first["triggers"].([]any); len(tr) != 1 || tr[0] != "deploy" {
		t.Fatalf("prompts[0].triggers = %v, want [deploy]", first["triggers"])
	}
	second, _ := prompts[1].(map[string]any)
	if second["id"] != "lint-help" || second["when"] != "always" {
		t.Fatalf("prompts[1] = %v, want the declared lint-help", second)
	}

	jobs, ok := data["jobs"].([]any)
	if !ok || len(jobs) != 2 {
		t.Fatalf("data.jobs = %v, want the two declared jobs", data["jobs"])
	}
	lint, _ := jobs[0].(map[string]any)
	if lint["id"] != "lint" || lint["cmd"] != "golangci-lint run" {
		t.Fatalf("jobs[0] = %v, want the declared lint job", lint)
	}
	if _, present := lint["cwd"]; present {
		t.Fatalf("jobs[0] carries a cwd it does not declare: %v", lint)
	}
	test, _ := jobs[1].(map[string]any)
	if test["cwd"] != "backend" || test["when"] != "task_match" {
		t.Fatalf("jobs[1] = %v, want the declared test job", test)
	}
	if env, _ := test["env"].(map[string]any); env["CGO_ENABLED"] != "0" {
		t.Fatalf("jobs[1].env = %v, want CGO_ENABLED=0", test["env"])
	}
	if deps, _ := test["depends_on"].([]any); len(deps) != 1 || deps[0] != "lint" {
		t.Fatalf("jobs[1].depends_on = %v, want [lint]", test["depends_on"])
	}

	// A manifest without the sections: the keys stay absent (omitempty).
	bare := strings.NewReplacer(
		"prompts:\n  - id: deploy-help\n    triggers: [deploy]\n    when: task_match\n    text: Check the deploy runbook.\n  - id: lint-help\n    triggers: [lint]\n    when: always\n    text: Run the linter first.\n", "",
		"jobs:\n  - id: lint\n    cmd: golangci-lint run\n  - id: test\n    cmd: go test ./...\n    cwd: backend\n    env:\n      CGO_ENABLED: \"0\"\n    depends_on: [lint]\n    when: task_match\n", "",
	).Replace(v5SurfacesManifest)
	if bare == v5SurfacesManifest {
		t.Fatal("the fixture no longer contains the prompts/jobs sections this test strips")
	}
	repo2 := fixtureRepo(t, bare)
	if err := os.WriteFile(filepath.Join(repo2, "README.md"), []byte("# v5 surfaces\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r2 := runFaust(t, bin, repo2, "show", "--json")
	if r2.exit != 0 {
		t.Fatalf("show --json (bare) exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	data2 := oneEnvelope(t, r2)["data"].(map[string]any)
	if _, present := data2["prompts"]; present {
		t.Fatalf("data.prompts present when the manifest declares none: %v", data2["prompts"])
	}
	if _, present := data2["jobs"]; present {
		t.Fatalf("data.jobs present when the manifest declares none: %v", data2["jobs"])
	}
}

// R3: show --agents-md renders the declared agents, prompts and jobs as
// declarative knowledge with their why documentation; a manifest without the
// sections keeps the block it had before (no new headers).
func TestV5SurfacesAgentsMDRendersProvisioning(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)

	r := runFaust(t, bin, repo, "show", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"Agents:\n- reviewer: reviews diffs when: before commit\n",
		"Prompts:\n- deploy-help (when: task_match) triggers: deploy: Check the deploy runbook.\n",
		"Prompts:\n- deploy-help (when: task_match) triggers: deploy: Check the deploy runbook.\n- lint-help (when: always) triggers: lint: Run the linter first.\n",
		"Jobs:\n- lint: golangci-lint run\n- test: go test ./... (cwd: backend, env: CGO_ENABLED=0, depends_on: lint, when: task_match)\n",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("show --agents-md = %q, want it to contain %q", r.stdout, want)
		}
	}

	// A manifest without the declarations: no Agents:/Prompts:/Jobs: headers.
	bare := strings.NewReplacer(
		"tooling:\n  agents:\n    - name: reviewer\n      why: reviews diffs\n      when: before commit\n  mcp:\n", "tooling:\n  mcp:\n",
		"prompts:\n  - id: deploy-help\n    triggers: [deploy]\n    when: task_match\n    text: Check the deploy runbook.\n  - id: lint-help\n    triggers: [lint]\n    when: always\n    text: Run the linter first.\n", "",
		"jobs:\n  - id: lint\n    cmd: golangci-lint run\n  - id: test\n    cmd: go test ./...\n    cwd: backend\n    env:\n      CGO_ENABLED: \"0\"\n    depends_on: [lint]\n    when: task_match\n", "",
	).Replace(v5SurfacesManifest)
	repo2 := fixtureRepo(t, bare)
	if err := os.WriteFile(filepath.Join(repo2, "README.md"), []byte("# v5 surfaces\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r2 := runFaust(t, bin, repo2, "show", "--agents-md")
	if r2.exit != 0 {
		t.Fatalf("show --agents-md (bare) exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	for _, header := range []string{"Agents:", "Prompts:", "Jobs:"} {
		if strings.Contains(r2.stdout, header) {
			t.Fatalf("show --agents-md (bare) carries the %s header with nothing declared: %q", header, r2.stdout)
		}
	}
}

// R3: declared free text interpolated into the text renderings — prompt
// text, job cmd/cwd/env values and agent why/when — is flattened by
// agentsLineSafe: one entry stays one line and an embedded newline can never
// forge a contract line. The JSON faces keep the verbatim values.
func TestV5SurfacesShowFlattensProvisioningText(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

tooling:
  agents:
    - name: "agent\nforged: injected line"
      why: "why one\nforged: injected line"
      when: "when one\nforged: injected line"

prompts:
  - id: "prompt\nforged: injected line"
    triggers: [deploy]
    when: task_match
    text: "text one\nforged: injected line"

jobs:
  - id: "job\nforged: injected line"
    cmd: "cmd one\nforged: injected line"
    cwd: "dir\nforged: injected line"
    env:
      K: "v\nforged: injected line"
`
	repo := fixtureRepo(t, manifest)

	r := runFaust(t, bin, repo, "show")
	if r.exit != 0 {
		t.Fatalf("show exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, line := range strings.Split(r.stdout, "\n") {
		if line == "forged: injected line" {
			t.Fatalf("an embedded newline forged a contract line: %q", r.stdout)
		}
	}
	// One entry, one line: the flattened values ride inside their own lines.
	if got := countLinesWithPrefix(r.stdout, "  - prompt "); got != 1 {
		t.Fatalf("prompt lines = %d, want 1 (stdout: %q)", got, r.stdout)
	}
	if got := countLinesWithPrefix(r.stdout, "  - job "); got != 1 {
		t.Fatalf("job lines = %d, want 1 (stdout: %q)", got, r.stdout)
	}
	for _, want := range []string{
		"prompt forged: injected line",
		"text one forged: injected line",
		"cmd one forged: injected line",
		"dir forged: injected line",
		"K=v forged: injected line",
		"why one forged: injected line",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("show text = %q, want it to contain the flattened %q", r.stdout, want)
		}
	}

	// The agents-md block flattens the same values.
	ra := runFaust(t, bin, repo, "show", "--agents-md")
	if ra.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stdout: %q)", ra.exit, ra.stdout)
	}
	for _, line := range strings.Split(ra.stdout, "\n") {
		if line == "forged: injected line" {
			t.Fatalf("the agents-md block forged a line: %q", ra.stdout)
		}
	}

	// The JSON face keeps the verbatim values.
	rj := runFaust(t, bin, repo, "show", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --json exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	data := oneEnvelope(t, rj)["data"].(map[string]any)
	prompts, _ := data["prompts"].([]any)
	if len(prompts) != 1 {
		t.Fatalf("data.prompts = %v, want one entry", data["prompts"])
	}
	pm := prompts[0].(map[string]any)
	if pm["text"] != "text one\nforged: injected line" {
		t.Fatalf("prompts[0].text = %q, want the verbatim declared text", pm["text"])
	}
	jobs, _ := data["jobs"].([]any)
	if len(jobs) != 1 {
		t.Fatalf("data.jobs = %v, want one entry", data["jobs"])
	}
	jm := jobs[0].(map[string]any)
	if jm["cmd"] != "cmd one\nforged: injected line" {
		t.Fatalf("jobs[0].cmd = %q, want the verbatim declared cmd", jm["cmd"])
	}
}

// ---- R4: the task-slice digest capabilities line is line-safe --------------

// R4: show --task renders the new capability ids in its digest capabilities
// line with line-safety flattening: a newline inside an agent name cannot
// forge additional contract lines, and data.content keeps the one-line-per-
// entry contract. The JSON face of the digest capabilities keeps the
// verbatim ids (H1: the JSON faces are never flattened).
func TestV5SurfacesShowTaskDigestFlattensCapabilityIDs(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

tooling:
  agents:
    - name: "agent\nforged: injected line"
      why: reviews diffs

jobs:
  - id: lint
    cmd: golangci-lint run

context:
  tasks:
    - id: edit-agent
      triggers:
        - agent
      sections:
        - tooling
`
	repo := fixtureRepo(t, manifest)

	rj := runFaust(t, bin, repo, "show", "--task", "edit the agent config", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	data := oneEnvelope(t, rj)["data"].(map[string]any)
	digest, _ := data["digest"].(map[string]any)
	if digest == nil {
		t.Fatalf("data carries no digest: %v", data)
	}
	caps, _ := digest["capabilities"].([]any)
	verbatim := false
	for _, c := range caps {
		cs, _ := c.(string)
		if strings.Contains(cs, "agents/agent\nforged: injected line") {
			verbatim = true
		}
	}
	// The JSON face keeps the verbatim id (H1: the JSON faces are never
	// flattened); the flattening rides in the digest content below.
	if !verbatim {
		t.Fatalf("digest capabilities lost the verbatim agent id (the JSON face must stay verbatim): %v", caps)
	}
	// The new capability types are in the digest capabilities line.
	joined := ""
	for _, c := range caps {
		joined += c.(string) + " "
	}
	for _, want := range []string{"agents/", "jobs/lint"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("digest capabilities do not name %s: %v", want, caps)
		}
	}
	// data.content keeps one line per entry: the flattened id rides inside
	// the capabilities line, never as a line of its own.
	content, _ := digest["content"].(string)
	for _, line := range strings.Split(content, "\n") {
		if line == "forged: injected line" {
			t.Fatalf("the digest content forged a line: %q", content)
		}
	}
	if !strings.Contains(content, "capabilities: ") || !strings.Contains(content, "agents/agent forged: injected line") {
		t.Fatalf("digest content = %q, want the flattened capabilities line", content)
	}

	// The text form carries the same flattened rendering.
	rt := runFaust(t, bin, repo, "show", "--task", "edit the agent config")
	if rt.exit != 0 {
		t.Fatalf("show --task exit = %d (stdout: %q)", rt.exit, rt.stdout)
	}
	for _, line := range strings.Split(rt.stdout, "\n") {
		if line == "forged: injected line" {
			t.Fatalf("show --task forged a line: %q", rt.stdout)
		}
	}
}

// ---- R5: show --task composes the matching prompts[] text ------------------

// R5: for a route that matches its triggers, show --task composes the
// matching prompts[] text as one flattened line per prompt — the prompts
// whose triggers match the task string, in declaration order. A task that
// matches no route falls back to the full render with no composed prompt
// lines. No new JSON key: the composition rides in the text content only.
func TestV5SurfacesShowTaskComposesMatchingPrompts(t *testing.T) {
	bin := faustBin(t)
	repo := v5SurfacesRepo(t)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--task", "please deploy the app")
	if r.exit != 0 {
		t.Fatalf("show --task exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "route: deploy-route\n") {
		t.Fatalf("show --task = %q, want the deploy route", r.stdout)
	}
	if !strings.Contains(r.stdout, "prompt: deploy-help (when: task_match): Check the deploy runbook.\n") {
		t.Fatalf("show --task = %q, want the composed deploy-help prompt line", r.stdout)
	}
	if strings.Contains(r.stdout, "lint-help") || strings.Contains(r.stdout, "Run the linter first") {
		t.Fatalf("show --task = %q, want the non-matching lint-help prompt absent", r.stdout)
	}

	// The JSON face carries the same content and no new key.
	rj := runFaust(t, bin, repo, "show", "--task", "please deploy the app", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	data := oneEnvelope(t, rj)["data"].(map[string]any)
	content, _ := data["content"].(string)
	if !strings.Contains(content, "prompt: deploy-help (when: task_match): Check the deploy runbook.\n") {
		t.Fatalf("data.content = %q, want the composed prompt line", content)
	}
	if _, present := data["prompts"]; present {
		t.Fatalf("data carries a prompts key; the composition rides in the text content only: %v", data["prompts"])
	}

	// A task matching no route: the documented fallback, no composed prompt
	// lines (the full render still declares the section, as plain show does).
	rn := runFaust(t, bin, repo, "show", "--task", "nothing matches here")
	if rn.exit != 0 {
		t.Fatalf("show --task (no match) exit = %d (stdout: %q)", rn.exit, rn.stdout)
	}
	if !strings.Contains(rn.stdout, "route: none\n") {
		t.Fatalf("show --task (no match) = %q, want route: none", rn.stdout)
	}
	if strings.Contains(rn.stdout, "prompt: deploy-help") {
		t.Fatalf("show --task (no match) = %q, want no composed prompt line on the fallback", rn.stdout)
	}

	// The composition is read-only: nothing in the repo changed.
	assertSnapshotUnchanged(t, repo, before)
}

// R5: the composed prompt text is flattened — a newline inside a prompt text
// cannot forge an additional contract line — and the composition participates
// in the route budget like any other rendered text.
func TestV5SurfacesShowTaskComposedPromptsAreFlattened(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: deploy-route
      triggers:
        - deploy
      sections:
        - commands

prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: "line one\nforged: injected line"
`
	repo := fixtureRepo(t, manifest)

	r := runFaust(t, bin, repo, "show", "--task", "deploy it")
	if r.exit != 0 {
		t.Fatalf("show --task exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if got := countLinesWithPrefix(r.stdout, "prompt: "); got != 1 {
		t.Fatalf("prompt lines = %d, want 1 (stdout: %q)", got, r.stdout)
	}
	for _, line := range strings.Split(r.stdout, "\n") {
		if line == "forged: injected line" {
			t.Fatalf("the composed prompt forged a line: %q", r.stdout)
		}
	}
	if !strings.Contains(r.stdout, "prompt: deploy-help (when: task_match): line one forged: injected line\n") {
		t.Fatalf("show --task = %q, want the flattened prompt line", r.stdout)
	}
}
