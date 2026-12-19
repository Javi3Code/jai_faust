package manifest

// v5 provisioning unit tests (W1 of odd/tasks/faust-v5-provisioning.md):
// the stable validation codes and their exact field paths, the ${VAR}
// whitelist on the new string fields, and the canonical encoding order —
// reordering the YAML keys or sections produces the same canonical bytes
// (W2 fingerprints the canonical JSON, so the order is part of the contract).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const v5PromptsDoc = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
prompts:
  - id: deploy-help
    triggers:
      - deploy
    when: task_match
    text: Check the deploy runbook.
`

const v5JobsDoc = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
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

// v5FindIssue returns the first Issue with the given code.
func v5FindIssue(issues []Issue, code string) *Issue {
	for i := range issues {
		if issues[i].Code == code {
			return &issues[i]
		}
	}
	return nil
}

func TestParsePromptsValidNoIssues(t *testing.T) {
	m, issues := Parse([]byte(v5PromptsDoc))
	if len(issues) != 0 {
		t.Fatalf("valid prompts manifest must parse clean: %v", issues)
	}
	if len(m.Prompts) != 1 || m.Prompts[0].ID != "deploy-help" || m.Prompts[0].When != "task_match" {
		t.Fatalf("prompts not decoded: %+v", m.Prompts)
	}
}

func TestParsePromptsDuplicateID(t *testing.T) {
	doc := v5PromptsDoc + "  - id: deploy-help\n    triggers:\n      - ship\n    when: always\n    text: Second.\n"
	_, issues := Parse([]byte(doc))
	iss := v5FindIssue(issues, "prompt_id_dup")
	if iss == nil {
		t.Fatalf("duplicate prompt id must report prompt_id_dup: %v", issues)
	}
	if iss.Field != "prompts[1].id" {
		t.Fatalf("field = %q, want prompts[1].id", iss.Field)
	}
}

func TestParsePromptsMissingRequired(t *testing.T) {
	cases := []struct {
		name  string
		entry string
		field string
	}{
		{"missing id", "  - triggers:\n      - deploy\n    when: task_match\n    text: T.\n", "prompts[0].id"},
		{"missing triggers", "  - id: p\n    when: task_match\n    text: T.\n", "prompts[0].triggers"},
		{"empty trigger", "  - id: p\n    triggers:\n      - \"\"\n    when: task_match\n    text: T.\n", "prompts[0].triggers[0]"},
		{"missing when", "  - id: p\n    triggers:\n      - deploy\n    text: T.\n", "prompts[0].when"},
		{"missing text", "  - id: p\n    triggers:\n      - deploy\n    when: task_match\n", "prompts[0].text"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\nprompts:\n" + tc.entry
			_, issues := Parse([]byte(doc))
			iss := v5FindIssue(issues, "missing_field")
			if iss == nil {
				t.Fatalf("must report missing_field: %v", issues)
			}
			if iss.Field != tc.field {
				t.Fatalf("field = %q, want %q", iss.Field, tc.field)
			}
		})
	}
}

func TestParsePromptsWhenEnum(t *testing.T) {
	doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\nprompts:\n  - id: p\n    triggers:\n      - deploy\n    when: sometimes\n    text: T.\n"
	_, issues := Parse([]byte(doc))
	iss := v5FindIssue(issues, "invalid_prompt_when")
	if iss == nil {
		t.Fatalf("out-of-enum when must report invalid_prompt_when: %v", issues)
	}
	if iss.Field != "prompts[0].when" {
		t.Fatalf("field = %q, want prompts[0].when", iss.Field)
	}
	for _, when := range PromptWhenOrder {
		good := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\nprompts:\n  - id: p\n    triggers:\n      - deploy\n    when: " + when + "\n    text: T.\n"
		if _, iss := Parse([]byte(good)); len(iss) != 0 {
			t.Fatalf("when=%s must parse clean: %v", when, iss)
		}
	}
}

func TestParseJobsDuplicateID(t *testing.T) {
	doc := v5JobsDoc + "  - id: lint\n    cmd: other\n"
	_, issues := Parse([]byte(doc))
	iss := v5FindIssue(issues, "job_id_dup")
	if iss == nil {
		t.Fatalf("duplicate job id must report job_id_dup: %v", issues)
	}
	if iss.Field != "jobs[2].id" {
		t.Fatalf("field = %q, want jobs[2].id", iss.Field)
	}
}

func TestParseJobsMissingRequired(t *testing.T) {
	cases := []struct {
		name  string
		entry string
		field string
	}{
		{"missing id", "  - cmd: go test ./...\n", "jobs[0].id"},
		{"missing cmd", "  - id: j\n", "jobs[0].cmd"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n" + tc.entry
			_, issues := Parse([]byte(doc))
			iss := v5FindIssue(issues, "missing_field")
			if iss == nil {
				t.Fatalf("must report missing_field: %v", issues)
			}
			if iss.Field != tc.field {
				t.Fatalf("field = %q, want %q", iss.Field, tc.field)
			}
		})
	}
}

func TestParseJobsDependsUnknown(t *testing.T) {
	doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: a\n    cmd: a\n    depends_on:\n      - ghost\n"
	_, issues := Parse([]byte(doc))
	iss := v5FindIssue(issues, "job_depends_unknown")
	if iss == nil {
		t.Fatalf("unknown dependency must report job_depends_unknown: %v", issues)
	}
	if iss.Field != "jobs[0].depends_on[0]" {
		t.Fatalf("field = %q, want jobs[0].depends_on[0]", iss.Field)
	}
}

func TestParseJobsDepCycles(t *testing.T) {
	twoCycle := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: a\n    cmd: a\n    depends_on:\n      - b\n  - id: b\n    cmd: b\n    depends_on:\n      - a\n"
	selfCycle := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: a\n    cmd: a\n    depends_on:\n      - a\n"
	diamond := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: a\n    cmd: a\n    depends_on:\n      - b\n      - c\n  - id: b\n    cmd: b\n    depends_on:\n      - d\n  - id: c\n    cmd: c\n    depends_on:\n      - d\n  - id: d\n    cmd: d\n"
	for _, tc := range []struct {
		name string
		doc  string
		want bool
	}{
		{"two-job cycle", twoCycle, true},
		{"self cycle", selfCycle, true},
		{"diamond acyclic", diamond, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.doc))
			iss := v5FindIssue(issues, "job_dep_cycle")
			if tc.want && iss == nil {
				t.Fatalf("cycle must report job_dep_cycle: %v", issues)
			}
			if !tc.want && iss != nil {
				t.Fatalf("acyclic graph must not report job_dep_cycle: %+v", iss)
			}
		})
	}
	// The cycle message names the cycle path deterministically.
	_, issues := Parse([]byte(twoCycle))
	iss := v5FindIssue(issues, "job_dep_cycle")
	if iss != nil && !strings.Contains(iss.Message, "a -> b -> a") {
		t.Fatalf("cycle message = %q, want it to name a -> b -> a", iss.Message)
	}
}

func TestParseJobsCwdContainment(t *testing.T) {
	for _, tc := range []struct {
		cwd   string
		bad   bool
		field string
	}{
		{"/etc", true, "jobs[0].cwd"},
		{"../outside", true, "jobs[0].cwd"},
		{"a/../b", true, "jobs[0].cwd"},
		{"backend", false, ""},
		{".", false, ""},
	} {
		doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: j\n    cmd: go test ./...\n    cwd: " + tc.cwd + "\n"
		_, issues := Parse([]byte(doc))
		iss := v5FindIssue(issues, "containment_violation")
		if tc.bad && iss == nil {
			t.Fatalf("cwd %q must report containment_violation: %v", tc.cwd, issues)
		}
		if tc.bad && iss != nil && iss.Field != tc.field {
			t.Fatalf("cwd %q: field = %q, want %q", tc.cwd, iss.Field, tc.field)
		}
		if !tc.bad && iss != nil {
			t.Fatalf("cwd %q must not report containment_violation: %+v", tc.cwd, iss)
		}
	}
}

func TestParseJobsWhenEnum(t *testing.T) {
	doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: j\n    cmd: go test ./...\n    when: sometimes\n"
	_, issues := Parse([]byte(doc))
	iss := v5FindIssue(issues, "invalid_job_when")
	if iss == nil {
		t.Fatalf("out-of-enum when must report invalid_job_when: %v", issues)
	}
	if iss.Field != "jobs[0].when" {
		t.Fatalf("field = %q, want jobs[0].when", iss.Field)
	}
	// Absent when is valid; every documented value is valid.
	absent := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: j\n    cmd: go test ./...\n"
	if _, iss := Parse([]byte(absent)); len(iss) != 0 {
		t.Fatalf("absent when must parse clean: %v", iss)
	}
	for _, when := range PromptWhenOrder {
		good := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: j\n    cmd: go test ./...\n    when: " + when + "\n"
		if _, iss := Parse([]byte(good)); len(iss) != 0 {
			t.Fatalf("when=%s must parse clean: %v", when, iss)
		}
	}
}

func TestParseProvisioningVarWhitelist(t *testing.T) {
	// Hermetic machine config: an empty FAUST_CONFIG_DIR yields the SPEC
	// defaults (HOME, USER, REPO_ROOT, FAUST_STATE).
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	badText := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\nprompts:\n  - id: p\n    triggers:\n      - deploy\n    when: task_match\n    text: Use ${AWS_SECRET_ACCESS_KEY}.\n"
	_, issues := Parse([]byte(badText))
	iss := v5FindIssue(issues, "env_var_invalid")
	if iss == nil {
		t.Fatalf("non-whitelisted ${VAR} in prompt text must report env_var_invalid: %v", issues)
	}
	if iss.Field != "prompts[0].text" {
		t.Fatalf("field = %q, want prompts[0].text", iss.Field)
	}

	goodText := strings.Replace(badText, "${AWS_SECRET_ACCESS_KEY}", "${REPO_ROOT}", 1)
	if _, iss := Parse([]byte(goodText)); len(iss) != 0 {
		t.Fatalf("${REPO_ROOT} is always allowed: %v", iss)
	}

	badEnv := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: j\n    cmd: go test ./...\n    env:\n      TOKEN: ${AWS_SECRET_ACCESS_KEY}\n"
	_, issues = Parse([]byte(badEnv))
	iss = v5FindIssue(issues, "env_var_invalid")
	if iss == nil || iss.Field != "jobs[0].env.TOKEN" {
		t.Fatalf("non-whitelisted ${VAR} in job env must report env_var_invalid at jobs[0].env.TOKEN: %v", issues)
	}

	badCmd := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\njobs:\n  - id: j\n    cmd: echo ${AWS_SECRET_ACCESS_KEY}\n"
	_, issues = Parse([]byte(badCmd))
	iss = v5FindIssue(issues, "env_var_invalid")
	if iss == nil || iss.Field != "jobs[0].cmd" {
		t.Fatalf("non-whitelisted ${VAR} in job cmd must report env_var_invalid at jobs[0].cmd: %v", issues)
	}

	// A machine-extended whitelist admits its names.
	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yml"), []byte("env_allowed:\n  - FOO\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_CONFIG_DIR", cfgDir)
	extended := strings.Replace(badText, "${AWS_SECRET_ACCESS_KEY}", "${FOO}", 1)
	if _, iss := Parse([]byte(extended)); len(iss) != 0 {
		t.Fatalf("machine-whitelisted ${FOO} must parse clean: %v", iss)
	}
}

// TestProvisioningAbsentNoConfigRead: a manifest without prompts or jobs
// never reads the machine config — an unreadable config directory cannot
// change its decode (the sections are additive within version 1).
func TestProvisioningAbsentNoConfigRead(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", filepath.Join(t.TempDir(), "does", "not", "exist"))
	m, issues := Parse([]byte(v5BaseDoc))
	if len(issues) != 0 {
		t.Fatalf("absent sections must parse clean: %v", issues)
	}
	if m.Prompts != nil || m.Jobs != nil {
		t.Fatalf("absent sections must decode nil: %+v", m)
	}
}

const v5BaseDoc = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
`

// TestProvisioningCanonicalOrder pins the canonical encoding contract (P3):
// reordering the YAML keys inside entries, the env map keys and the
// top-level sections produces the same canonical bytes; the field order is
// id, triggers, when, text for prompts and id, cmd, cwd, env, depends_on,
// when for jobs, with the sections between context and setup. W2
// fingerprints the canonical JSON, so this order is part of the contract.
func TestProvisioningCanonicalOrder(t *testing.T) {
	canonicalA := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: .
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
	// Same content, keys and sections reordered (entry order preserved: it
	// is declaration order and semantic).
	reordered := `version: 1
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
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	mA, issues := Parse([]byte(canonicalA))
	if len(issues) != 0 {
		t.Fatalf("fixture A parse: %v", issues)
	}
	mB, issues := Parse([]byte(reordered))
	if len(issues) != 0 {
		t.Fatalf("fixture B parse: %v", issues)
	}
	encA, err := Encode(mA)
	if err != nil {
		t.Fatalf("Encode A: %v", err)
	}
	encB, err := Encode(mB)
	if err != nil {
		t.Fatalf("Encode B: %v", err)
	}
	if string(encA) != canonicalA {
		t.Fatalf("canonical encode of A differs from the pinned canonical bytes:\n--- got ---\n%s\n--- want ---\n%s", encA, canonicalA)
	}
	if string(encB) != string(encA) {
		t.Fatalf("reordered YAML produced different canonical bytes:\n--- A ---\n%s\n--- B ---\n%s", encA, encB)
	}
	// Round trip: the canonical form re-parses clean and re-encodes
	// byte-identically (the form jai_faust writes survives tool rewrites).
	mA2, issues := Parse(encA)
	if len(issues) != 0 {
		t.Fatalf("canonical re-parse: %v", issues)
	}
	encA2, err := Encode(mA2)
	if err != nil {
		t.Fatalf("re-Encode: %v", err)
	}
	if string(encA2) != string(encA) {
		t.Fatalf("round trip not byte-stable:\n%s\n---\n%s", encA, encA2)
	}
}

// TestEncodeOmitsPromptsJobsWhenAbsent: a manifest without the sections
// encodes byte-identically to what it encoded before (additive within
// version 1).
func TestEncodeOmitsPromptsJobsWhenAbsent(t *testing.T) {
	m := &Manifest{Version: 1, Name: "demo", Short: "demo", Purpose: "p.", Path: "."}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: .\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want %q", got, want)
	}
	for _, absent := range []string{"prompts:", "jobs:"} {
		if strings.Contains(string(got), absent) {
			t.Fatalf("absent section %q must be omitted: %q", absent, got)
		}
	}
}

// ---- v5 W1b: the agent spawn declaration (tooling.agents[].cmd/cwd/env) ----
//
// The three optional fields declare how `jai_faust launch` (a later unit) spawns
// the agent: cmd is run via sh -c (invariant 11), cwd is repo-relative under
// the same lexical containment rule jobs use, and env is subject to the
// ${VAR} whitelist. cmd stays optional at decode so existing agent
// declarations remain valid; the launch runtime is what rejects an agent
// without cmd. A manifest whose agents declare none behaves byte-identically.

const v5AgentSpawnDoc = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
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
`

func TestParseAgentsSpawnDeclarationValid(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(v5AgentSpawnDoc))
	if len(issues) != 0 {
		t.Fatalf("valid agent spawn declaration must parse clean: %v", issues)
	}
	if len(m.Tooling.Agents) != 1 {
		t.Fatalf("agent not decoded: %+v", m.Tooling.Agents)
	}
	ag := m.Tooling.Agents[0]
	if ag.Cmd != "make build" || ag.Cwd != "backend" || ag.Env["MODE"] != "release" {
		t.Fatalf("agent spawn fields not decoded: %+v", ag)
	}
}

func TestParseAgentsCwdContainment(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	for _, tc := range []struct {
		cwd   string
		bad   bool
		field string
	}{
		{"/etc", true, "tooling.agents[0].cwd"},
		{"../outside", true, "tooling.agents[0].cwd"},
		{"a/../b", true, "tooling.agents[0].cwd"},
		{"backend", false, ""},
		{".", false, ""},
	} {
		doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\ntooling:\n  agents:\n    - name: a\n      cmd: make build\n      cwd: " + tc.cwd + "\n"
		_, issues := Parse([]byte(doc))
		iss := v5FindIssue(issues, "containment_violation")
		if tc.bad && iss == nil {
			t.Fatalf("cwd %q must report containment_violation: %v", tc.cwd, issues)
		}
		if tc.bad && iss != nil && iss.Field != tc.field {
			t.Fatalf("cwd %q: field = %q, want %q", tc.cwd, iss.Field, tc.field)
		}
		if !tc.bad && iss != nil {
			t.Fatalf("cwd %q must not report containment_violation: %+v", tc.cwd, iss)
		}
	}
}

func TestParseAgentsVarWhitelist(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	badCmd := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\ntooling:\n  agents:\n    - name: a\n      cmd: echo ${AWS_SECRET_ACCESS_KEY}\n"
	_, issues := Parse([]byte(badCmd))
	iss := v5FindIssue(issues, "env_var_invalid")
	if iss == nil || iss.Field != "tooling.agents[0].cmd" {
		t.Fatalf("non-whitelisted ${VAR} in agent cmd must report env_var_invalid at tooling.agents[0].cmd: %v", issues)
	}

	badEnv := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\ntooling:\n  agents:\n    - name: a\n      cmd: make build\n      env:\n        TOKEN: ${AWS_SECRET_ACCESS_KEY}\n"
	_, issues = Parse([]byte(badEnv))
	iss = v5FindIssue(issues, "env_var_invalid")
	if iss == nil || iss.Field != "tooling.agents[0].env.TOKEN" {
		t.Fatalf("non-whitelisted ${VAR} in agent env must report env_var_invalid at tooling.agents[0].env.TOKEN: %v", issues)
	}

	good := strings.Replace(badCmd, "${AWS_SECRET_ACCESS_KEY}", "${REPO_ROOT}", 1)
	if _, iss := Parse([]byte(good)); len(iss) != 0 {
		t.Fatalf("${REPO_ROOT} is always allowed: %v", iss)
	}
}

// TestProvisioningAgentsAbsentNoConfigRead: a manifest whose agents declare
// no cmd/cwd/env never reads the machine config for the provisioning
// whitelist — the spawn fields are additive within version 1, exactly like
// the absent prompts/jobs sections.
func TestProvisioningAgentsAbsentNoConfigRead(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", filepath.Join(t.TempDir(), "does", "not", "exist"))
	doc := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\ntooling:\n  agents:\n    - name: reviewer\n      why: reviews diffs\n"
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("agent without spawn fields must parse clean: %v", issues)
	}
	if len(m.Tooling.Agents) != 1 || m.Tooling.Agents[0].Cmd != "" {
		t.Fatalf("agent not decoded as expected: %+v", m.Tooling.Agents)
	}
}
