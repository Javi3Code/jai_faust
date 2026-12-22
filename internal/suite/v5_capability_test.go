package suite

// v5 provisioning capability resolution (odd/tasks/faust-v5-provisioning.md
// W2, decision D4 / Option C): suite.Resolve emits two new capability types,
// agents/<name> (one per tooling.agents[] entry) and jobs/<id> (one per jobs[]
// entry), each fingerprinted by the existing suite.Fingerprint over its
// canonical document.
//
// The agent canonical document carries only declared forms — the agent's
// name/why/when, the sorted tools.allowed names, the context.docs repo-relative
// paths in declaration order, and every declared prompt's {id, text} in
// declaration order — so a provisioning-input edit stales the grant (fail-closed
// drift) and the fingerprint stays clone-invariant (${VAR} verbatim, no resolved
// paths, no file content). The job canonical document is the declared
// {id, cmd, cwd, env, depends_on, when}.
//
// C2 is the preservation gate: the input sets of every pre-v5 capability
// (services, mcp, skills, subagents, permissions, model, checks/declared,
// setup/validation) are unchanged, so their canonical bytes are byte-identical
// to c99930b for the same manifest and existing grants never go stale.

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/internal/manifest"
)

func parseV5Manifest(t *testing.T, body string) *manifest.Manifest {
	t.Helper()
	m, issues := manifest.Parse([]byte(body))
	if len(issues) > 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	if m == nil {
		t.Fatal("manifest did not decode")
	}
	return m
}

func v5FindCap(caps []Capability, id string) *Capability {
	for i := range caps {
		if caps[i].ID == id {
			return &caps[i]
		}
	}
	return nil
}

func v5HasCap(caps []Capability, prefix string) bool {
	for _, c := range caps {
		if strings.HasPrefix(c.ID, prefix) {
			return true
		}
	}
	return false
}

// ---- C1: agents/<name> ----------------------------------------------------

const v5AgentManifest = `version: 1
name: v5agent
short: v5agent
purpose: Agent capability resolution test manifest.
path: "."
tooling:
  agents:
    - name: reviewer
      why: reviews diffs before landing
      when: before commit
    - name: planner
tools:
  allowed:
    - name: git
    - name: go
context:
  docs:
    - docs/guide.md
    - README.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook before touching production.
  - id: always-rules
    triggers: [anything]
    when: always
    text: Follow the repo contract. Use ${REPO_ROOT}/AGENTS.md.
`

func TestV5AgentsResolveAsCapabilities(t *testing.T) {
	m := parseV5Manifest(t, v5AgentManifest)
	caps := Resolve(m, "/scratch/v5-repo")

	for _, name := range []string{"reviewer", "planner"} {
		cap := v5FindCap(caps, "agents/"+name)
		if cap == nil {
			t.Fatalf("agents/%s capability missing; resolved ids: %v", name, capIDs(caps))
		}
		if cap.Type != "agents" || cap.Name != name {
			t.Fatalf("agents/%s = %+v, want type agents name %s", name, cap, name)
		}
		if !strings.HasPrefix(cap.Fingerprint, "sha256:") || len(cap.Fingerprint) != len("sha256:")+64 {
			t.Fatalf("agents/%s fingerprint %q must be sha256:<64 hex>", name, cap.Fingerprint)
		}
	}
}

func TestV5AgentDocumentCarriesDeclaredForms(t *testing.T) {
	m := parseV5Manifest(t, v5AgentManifest)
	cap := v5FindCap(Resolve(m, "/scratch/v5-repo"), "agents/reviewer")
	if cap == nil {
		t.Fatal("agents/reviewer capability missing")
	}

	if cap.Doc["type"] != "agents" {
		t.Fatalf("doc.type = %v, want agents", cap.Doc["type"])
	}
	if cap.Doc["name"] != "reviewer" {
		t.Fatalf("doc.name = %v, want reviewer", cap.Doc["name"])
	}
	if cap.Doc["why"] != "reviews diffs before landing" {
		t.Fatalf("doc.why = %v, want the declared why", cap.Doc["why"])
	}
	if cap.Doc["when"] != "before commit" {
		t.Fatalf("doc.when = %v, want the declared when", cap.Doc["when"])
	}

	// tools: the sorted tools.allowed names (git < go), declaration order is
	// irrelevant — the list is sorted so the fingerprint is order-stable.
	tools, ok := cap.Doc["tools"].([]string)
	if !ok || len(tools) != 2 || tools[0] != "git" || tools[1] != "go" {
		t.Fatalf("doc.tools = %#v, want sorted [git go]", cap.Doc["tools"])
	}

	// paths: the context.docs repo-relative paths in declaration order.
	paths, ok := cap.Doc["paths"].([]string)
	if !ok || len(paths) != 2 || paths[0] != "docs/guide.md" || paths[1] != "README.md" {
		t.Fatalf("doc.paths = %#v, want [docs/guide.md README.md] in declaration order", cap.Doc["paths"])
	}

	// prompts: every declared prompt's {id, text} in declaration order; the
	// ${REPO_ROOT} string stays verbatim (never resolved).
	prompts, ok := cap.Doc["prompts"].([]map[string]any)
	if !ok || len(prompts) != 2 {
		t.Fatalf("doc.prompts = %#v, want two entries", cap.Doc["prompts"])
	}
	if prompts[0]["id"] != "deploy-help" || prompts[0]["text"] != "Check the deploy runbook before touching production." {
		t.Fatalf("prompts[0] = %v, want the first declared prompt", prompts[0])
	}
	if prompts[1]["id"] != "always-rules" || prompts[1]["text"] != "Follow the repo contract. Use ${REPO_ROOT}/AGENTS.md." {
		t.Fatalf("prompts[1] = %v, want the second declared prompt with ${REPO_ROOT} verbatim", prompts[1])
	}
	// The prompt entry carries only id and text — never triggers or when.
	if _, hasTriggers := prompts[0]["triggers"]; hasTriggers {
		t.Fatalf("prompt entry carries triggers, want only id/text: %v", prompts[0])
	}
	if _, hasWhen := prompts[0]["when"]; hasWhen {
		t.Fatalf("prompt entry carries when, want only id/text: %v", prompts[0])
	}
}

func TestV5AgentWithoutWhyWhenCarriesEmptyStrings(t *testing.T) {
	m := parseV5Manifest(t, v5AgentManifest)
	cap := v5FindCap(Resolve(m, "/scratch/v5-repo"), "agents/planner")
	if cap == nil {
		t.Fatal("agents/planner capability missing")
	}
	if cap.Doc["why"] != "" {
		t.Fatalf("doc.why = %v, want empty string when the agent declares none", cap.Doc["why"])
	}
	if cap.Doc["when"] != "" {
		t.Fatalf("doc.when = %v, want empty string when the agent declares none", cap.Doc["when"])
	}
}

func TestV5AgentDocumentNormalizesEmptySections(t *testing.T) {
	// An agent in a repo that sanctions no tool, declares no context.docs,
	// no prompts and no spawn declaration still gets a stable document shape:
	// empty lists / empty strings / an empty map, never absent keys (the MCP
	// tools precedent). The v5 W1b spawn fields (cmd/cwd/env) ride the same
	// normalization so the shape is stable and the fingerprint deterministic.
	m := parseV5Manifest(t, `version: 1
name: bare
short: bare
purpose: Agent with no provisioning inputs.
path: "."
tooling:
  agents:
    - name: solo
`)
	cap := v5FindCap(Resolve(m, "/scratch/v5-repo"), "agents/solo")
	if cap == nil {
		t.Fatal("agents/solo capability missing")
	}
	tools, ok := cap.Doc["tools"].([]string)
	if !ok || len(tools) != 0 {
		t.Fatalf("doc.tools = %#v, want an empty list", cap.Doc["tools"])
	}
	paths, ok := cap.Doc["paths"].([]string)
	if !ok || len(paths) != 0 {
		t.Fatalf("doc.paths = %#v, want an empty list", cap.Doc["paths"])
	}
	prompts, ok := cap.Doc["prompts"].([]map[string]any)
	if !ok || len(prompts) != 0 {
		t.Fatalf("doc.prompts = %#v, want an empty list", cap.Doc["prompts"])
	}
	if cap.Doc["cmd"] != "" {
		t.Fatalf("doc.cmd = %v, want an empty string when the agent declares none", cap.Doc["cmd"])
	}
	if cap.Doc["cwd"] != "" {
		t.Fatalf("doc.cwd = %v, want an empty string when the agent declares none", cap.Doc["cwd"])
	}
	env, ok := cap.Doc["env"].(map[string]string)
	if !ok || len(env) != 0 {
		t.Fatalf("doc.env = %#v, want an empty map when the agent declares none", cap.Doc["env"])
	}
}

// v5AgentSpawnManifest declares an agent carrying the v5 W1b spawn
// declaration (cmd/cwd/env) alongside the W2 provisioning inputs.
const v5AgentSpawnManifest = `version: 1
name: v5spawn
short: v5spawn
purpose: Agent spawn declaration test manifest.
path: "."
tooling:
  agents:
    - name: builder
      why: builds the repo
      when: on demand
      cmd: make build
      cwd: backend
      env:
        MODE: release
        LEVEL: "2"
`

func TestV5AgentDocumentCarriesSpawnDeclaration(t *testing.T) {
	m := parseV5Manifest(t, v5AgentSpawnManifest)
	cap := v5FindCap(Resolve(m, "/scratch/v5-repo"), "agents/builder")
	if cap == nil {
		t.Fatal("agents/builder capability missing")
	}
	if cap.Doc["cmd"] != "make build" {
		t.Fatalf("doc.cmd = %v, want 'make build'", cap.Doc["cmd"])
	}
	if cap.Doc["cwd"] != "backend" {
		t.Fatalf("doc.cwd = %v, want backend", cap.Doc["cwd"])
	}
	env, ok := cap.Doc["env"].(map[string]string)
	if !ok || len(env) != 2 || env["MODE"] != "release" || env["LEVEL"] != "2" {
		t.Fatalf("doc.env = %#v, want {MODE:release LEVEL:2}", cap.Doc["env"])
	}
}

func TestV5AgentSpawnDriftStalesFingerprint(t *testing.T) {
	// A command or working-directory edit is a provisioning-input change: it
	// changes the canonical document and therefore the fingerprint, staling
	// the grant under fail-closed drift (the parent's W1b decision).
	base := v5FindCap(Resolve(parseV5Manifest(t, v5AgentSpawnManifest), "/scratch/v5-repo"), "agents/builder")
	if base == nil {
		t.Fatal("agents/builder missing")
	}
	cases := []struct {
		name string
		edit func(string) string
	}{
		{"cmd", func(s string) string { return strings.Replace(s, "cmd: make build", "cmd: make build-all", 1) }},
		{"cwd", func(s string) string { return strings.Replace(s, "cwd: backend", "cwd: frontend", 1) }},
		{"env value", func(s string) string { return strings.Replace(s, "MODE: release", "MODE: debug", 1) }},
	}
	for _, tc := range cases {
		drifted := tc.edit(v5AgentSpawnManifest)
		if drifted == v5AgentSpawnManifest {
			t.Fatalf("%s: the fixture no longer contains the text this case edits", tc.name)
		}
		got := v5FindCap(Resolve(parseV5Manifest(t, drifted), "/scratch/v5-repo"), "agents/builder")
		if got == nil {
			t.Fatalf("%s: agents/builder missing after drift", tc.name)
		}
		if got.Fingerprint == base.Fingerprint {
			t.Fatalf("%s drift left the agent fingerprint unchanged: %s", tc.name, base.Fingerprint)
		}
	}
}

func TestV5AgentFingerprintIsCloneInvariant(t *testing.T) {
	m := parseV5Manifest(t, v5AgentManifest)
	one := v5FindCap(Resolve(m, "/scratch/machine-a/repo"), "agents/reviewer")
	two := v5FindCap(Resolve(m, "/scratch/machine-b/other-checkout"), "agents/reviewer")
	if one == nil || two == nil {
		t.Fatal("agents/reviewer missing from a resolution")
	}
	if one.Fingerprint != two.Fingerprint {
		t.Fatalf("the agent fingerprint depends on the repository path: %s != %s", one.Fingerprint, two.Fingerprint)
	}
}

func TestV5AgentDriftStalesTheFingerprint(t *testing.T) {
	base := v5FindCap(Resolve(parseV5Manifest(t, v5AgentManifest), "/scratch/v5-repo"), "agents/reviewer")
	if base == nil {
		t.Fatal("agents/reviewer missing")
	}

	cases := []struct {
		name string
		edit func(string) string
	}{
		{"agent why", func(s string) string {
			return strings.Replace(s, "reviews diffs before landing", "reviews diffs after landing", 1)
		}},
		{"agent when", func(s string) string { return strings.Replace(s, "when: before commit", "when: after commit", 1) }},
		{"tools.allowed name", func(s string) string { return strings.Replace(s, "- name: git", "- name: gitx", 1) }},
		{"context.docs path", func(s string) string { return strings.Replace(s, "- docs/guide.md", "- docs/guide2.md", 1) }},
		{"prompt text", func(s string) string {
			return strings.Replace(s, "Check the deploy runbook", "Check the deploy runbook!", 1)
		}},
	}
	for _, tc := range cases {
		drifted := tc.edit(v5AgentManifest)
		if drifted == v5AgentManifest {
			t.Fatalf("%s: the fixture no longer contains the text this case edits", tc.name)
		}
		got := v5FindCap(Resolve(parseV5Manifest(t, drifted), "/scratch/v5-repo"), "agents/reviewer")
		if got == nil {
			t.Fatalf("%s: agents/reviewer missing after drift", tc.name)
		}
		if got.Fingerprint == base.Fingerprint {
			t.Fatalf("%s drift left the agent fingerprint unchanged: %s", tc.name, base.Fingerprint)
		}
	}
}

// ---- C1: jobs/<id> ---------------------------------------------------------

const v5JobManifest = `version: 1
name: v5job
short: v5job
purpose: Job capability resolution test manifest.
path: "."
jobs:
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

func TestV5JobsResolveAsCapabilities(t *testing.T) {
	m := parseV5Manifest(t, v5JobManifest)
	caps := Resolve(m, "/scratch/v5-repo")

	for _, id := range []string{"lint", "test"} {
		cap := v5FindCap(caps, "jobs/"+id)
		if cap == nil {
			t.Fatalf("jobs/%s capability missing; resolved ids: %v", id, capIDs(caps))
		}
		if cap.Type != "jobs" || cap.Name != id {
			t.Fatalf("jobs/%s = %+v, want type jobs name %s", id, cap, id)
		}
		if !strings.HasPrefix(cap.Fingerprint, "sha256:") || len(cap.Fingerprint) != len("sha256:")+64 {
			t.Fatalf("jobs/%s fingerprint %q must be sha256:<64 hex>", id, cap.Fingerprint)
		}
	}
}

func TestV5JobDocumentCarriesDeclaredFields(t *testing.T) {
	m := parseV5Manifest(t, v5JobManifest)
	cap := v5FindCap(Resolve(m, "/scratch/v5-repo"), "jobs/test")
	if cap == nil {
		t.Fatal("jobs/test capability missing")
	}
	if cap.Doc["id"] != "test" || cap.Doc["cmd"] != "go test ./..." {
		t.Fatalf("doc = %v, want id test cmd 'go test ./...'", cap.Doc)
	}
	if cap.Doc["cwd"] != "backend" {
		t.Fatalf("doc.cwd = %v, want backend", cap.Doc["cwd"])
	}
	if cap.Doc["when"] != "check_failed" {
		t.Fatalf("doc.when = %v, want check_failed", cap.Doc["when"])
	}
	env, ok := cap.Doc["env"].(map[string]string)
	if !ok || env["MODE"] != "test" {
		t.Fatalf("doc.env = %#v, want {MODE: test}", cap.Doc["env"])
	}
	depends, ok := cap.Doc["depends_on"].([]string)
	if !ok || len(depends) != 1 || depends[0] != "lint" {
		t.Fatalf("doc.depends_on = %#v, want [lint]", cap.Doc["depends_on"])
	}
}

func TestV5JobDocumentNormalizesOptionalFields(t *testing.T) {
	m := parseV5Manifest(t, v5JobManifest)
	cap := v5FindCap(Resolve(m, "/scratch/v5-repo"), "jobs/lint")
	if cap == nil {
		t.Fatal("jobs/lint capability missing")
	}
	if cap.Doc["cwd"] != "" {
		t.Fatalf("doc.cwd = %v, want empty string when undeclared", cap.Doc["cwd"])
	}
	if cap.Doc["when"] != "" {
		t.Fatalf("doc.when = %v, want empty string when undeclared", cap.Doc["when"])
	}
	env, ok := cap.Doc["env"].(map[string]string)
	if !ok || len(env) != 0 {
		t.Fatalf("doc.env = %#v, want an empty map when undeclared", cap.Doc["env"])
	}
	depends, ok := cap.Doc["depends_on"].([]string)
	if !ok || len(depends) != 0 {
		t.Fatalf("doc.depends_on = %#v, want an empty list when undeclared", cap.Doc["depends_on"])
	}
}

func TestV5JobFingerprintIsCloneInvariantAndDrifts(t *testing.T) {
	m := parseV5Manifest(t, v5JobManifest)
	one := v5FindCap(Resolve(m, "/scratch/machine-a/repo"), "jobs/test")
	two := v5FindCap(Resolve(m, "/scratch/machine-b/other-checkout"), "jobs/test")
	if one == nil || two == nil {
		t.Fatal("jobs/test missing from a resolution")
	}
	if one.Fingerprint != two.Fingerprint {
		t.Fatalf("the job fingerprint depends on the repository path: %s != %s", one.Fingerprint, two.Fingerprint)
	}

	drifted := strings.Replace(v5JobManifest, "cmd: go test ./...", "cmd: go test ./... -race", 1)
	got := v5FindCap(Resolve(parseV5Manifest(t, drifted), "/scratch/v5-repo"), "jobs/test")
	if got == nil {
		t.Fatal("jobs/test missing after drift")
	}
	if got.Fingerprint == one.Fingerprint {
		t.Fatalf("a job cmd edit left the fingerprint unchanged: %s", one.Fingerprint)
	}
}

// ---- C1: additive guarantee ------------------------------------------------

func TestV5NoAgentsNoJobsMeansNoNewCapabilities(t *testing.T) {
	// A manifest without tooling.agents, jobs or prompts resolves exactly the
	// pre-v5 capabilities: the new types are additive and never appear for a
	// manifest that declares none.
	m := parseV5Manifest(t, `version: 1
name: plain
short: plain
purpose: No v5 sections declared.
path: "."
services:
  - name: api
    cmd: sleep 30
    readiness:
      port: 45873
`)
	caps := Resolve(m, "/scratch/v5-repo")
	if v5HasCap(caps, "agents/") {
		t.Fatalf("a manifest with no tooling.agents resolved an agents/ capability: %v", capIDs(caps))
	}
	if v5HasCap(caps, "jobs/") {
		t.Fatalf("a manifest with no jobs resolved a jobs/ capability: %v", capIDs(caps))
	}
}

func capIDs(caps []Capability) []string {
	ids := make([]string, 0, len(caps))
	for _, c := range caps {
		ids = append(ids, c.ID)
	}
	return ids
}

// ---- C2: pre-v5 canonical bytes are byte-identical to c99930b --------------

// c2Manifest declares every pre-v5 capability type plus the v5 sections, so
// the regression proves the new sections never leak into a pre-v5 document.
const c2Manifest = `version: 1
name: c2reg
short: c2reg
purpose: Fixed manifest for the pre-v5 capability regression goldens.
path: "."
services:
  - name: api
    cmd: sleep 30
    readiness:
      port: 45873
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
      env_allow: [FOO]
  skills:
    - skills/demo.md
  subagents:
    - name: demo
      path: agents/demo.md
      description: "A demo subagent."
  agents:
    - name: reviewer
      why: reviews diffs
      when: before commit
  permissions:
    allow: [go]
    deny: [rm]
  model:
    hint: local
    reason: cheapest
tools:
  allowed:
    - name: go
    - name: git
verification:
  checks:
    - echo one
setup:
  validation_commands:
    - echo setup-ok
context:
  docs:
    - docs/guide.md
prompts:
  - id: deploy-help
    triggers: [deploy]
    when: task_match
    text: Check the deploy runbook.
jobs:
  - id: lint
    cmd: golangci-lint run
`

// preV5Goldens pins, for every pre-v5 capability of c2Manifest, the canonical
// document bytes and fingerprint that c99930b (the commit before this work)
// produced. These were captured from the c99930b tree, not recomputed here, so
// the test is a true regression gate: any byte change in a pre-v5 document —
// from this work or any future one — fails it, and existing grants never go
// stale (decision D4).
var preV5Goldens = map[string]struct {
	fingerprint string
	doc         string
}{
	"checks/declared": {
		fingerprint: "sha256:67bc3536b6b3034191709515fff9869e7d62ff433d3099cb77cf3f4e7a138311",
		doc:         `{"checks":[{"cmd":"echo one","cwd":"","env":{},"kind":"verification","max_output_bytes":4194304,"name":"verification.checks[0]","stdin_mode":"","timeout_s":300}],"name":"declared","type":"checks"}`,
	},
	"mcp/demo": {
		fingerprint: "sha256:9deb6148d9fb46160137c8f7524a0200c06eb39a6b14e30ff3b265c5b11adcff",
		doc:         `{"args":["hello"],"command":"echo","env_allow":["FOO"],"name":"demo","tools":[],"transport":"stdio","type":"mcp"}`,
	},
	"model": {
		fingerprint: "sha256:80fe1200640948fb49d1f10ac15cf28969dc535b76b84ac5b4fb6c0e3af2c254",
		doc:         `{"hint":"local","reason":"cheapest","type":"model"}`,
	},
	"permissions/allow": {
		fingerprint: "sha256:d73547e3f7c005746541907c684fd2a8a0163e42a8fc020370209f37c45d8671",
		doc:         `{"tokens":["go"],"type":"permissions"}`,
	},
	"permissions/deny": {
		fingerprint: "sha256:b5018d8a49364125b430579d9865812f70c350a7078d2030dc0b97c296e3c7fb",
		doc:         `{"tokens":["rm"],"type":"permissions"}`,
	},
	"services/api": {
		fingerprint: "sha256:c67b6ac242b9bbe52db69bc03ad024a3404edfacc8b09909991812c36a978ebd",
		doc:         `{"cmd":"sleep 30","cwd":"","env":null,"name":"api","readiness":{"port":45873},"stop":{},"type":"services"}`,
	},
	"setup/validation": {
		fingerprint: "sha256:e27a5a359883514465ad62d5a5322a0813d833e7b7b9a6d7e8e0ffcbb2f5f2b8",
		doc:         `{"commands":[{"cmd":"echo setup-ok","cwd":"${REPO_ROOT}","name":"setup.validation_commands[0]"}],"name":"validation","type":"setup"}`,
	},
	"skills/skills/demo.md": {
		fingerprint: "sha256:f2233ce4fe781e99eeb9950bdb7af3568c91c36ae6fe2b3c2df5b158c049f01e",
		doc:         `{"content_hash":"","path":"skills/demo.md","type":"skills"}`,
	},
	"subagents/demo": {
		fingerprint: "sha256:4b1a6faa58b1be39cf5d4052fe598a58f9c4ab372cc90bd127c1639e18565887",
		doc:         `{"content_hash":"","description":"A demo subagent.","name":"demo","path":"agents/demo.md","type":"subagents"}`,
	},
}

func TestV5PreV5DocumentsByteIdenticalToC99930b(t *testing.T) {
	caps := Resolve(parseV5Manifest(t, c2Manifest), "/scratch/c2-repo")
	for id, want := range preV5Goldens {
		cap := v5FindCap(caps, id)
		if cap == nil {
			t.Fatalf("pre-v5 capability %s disappeared; resolved ids: %v", id, capIDs(caps))
		}
		got, err := json.Marshal(cap.Doc)
		if err != nil {
			t.Fatalf("%s: cannot encode doc: %v", id, err)
		}
		if string(got) != want.doc {
			t.Fatalf("%s canonical document drifted from c99930b:\n got: %s\nwant: %s", id, got, want.doc)
		}
		if cap.Fingerprint != want.fingerprint {
			t.Fatalf("%s fingerprint drifted from c99930b: got %s want %s", id, cap.Fingerprint, want.fingerprint)
		}
	}
}
