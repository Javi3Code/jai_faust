package manifest

// Faust Agent Spec tests (S1 of odd/tasks/faust-external-review-consolidation.md,
// task T1): the additive agent-definition surface of tooling.agents —
// identity (id, version, description), capabilities, references, constraints
// (the agent_profile deny model reused) and inheritance (inherits +
// deterministic resolution with cycle detection and a depth limit consistent
// with composition.go).
//
// The tests pin the contract through the public surface only — Parse, Encode
// and the resolver results and errors:
//   - a declaration carrying the full surface decodes clean;
//   - an unknown member under an agent entry or under constraints is
//     unknown_field naming the member (the strict-decode convention the rest
//     of the document follows);
//   - a non-string identity/capability/reference/inherits member, a
//     non-list capabilities/references, a non-mapping constraints and a
//     non-string list entry are decode_error; an unknown constraints
//     deny_classes id is unknown_class — the existing class validation is
//     reused, exactly like agent_profile;
//   - an inherits cycle is agent_inherit_cycle, a chain beyond the depth
//     limit is agent_inherit_depth and an unknown parent is
//     agent_inherit_unknown — all fail closed at decode (exit 2), reusing
//     the composition cycle conventions;
//   - the additive floor: a manifest without the new fields parses and
//     encodes byte-identically to what it encoded before.

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// agentSpecFullManifest declares two agents: a base carrying the full
// additive surface and a child that inherits from it.
const agentSpecFullManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: base
      why: the base agent
      id: agent-base
      version: "1.0.0"
      description: A base agent with shared capabilities.
      capabilities:
        - tools/go
        - agents/reviewer
      references:
        - ../shared/jai_faust.yml
        - contracts/reviewer.yml
      constraints:
        deny_paths:
          - "ops/prod/**"
        deny_classes:
          - git_hooks
        why: base restrictions
      cmd: make build
      cwd: backend
      env:
        MODE: release
    - name: child
      inherits: base
      id: agent-child
      description: The child overrides the base.
      capabilities:
        - tools/node
      constraints:
        deny_commands:
          - "kubectl apply"
`

// ---- the full surface decodes clean ------------------------------------------

func TestAgentSpecFullSurfaceDecodesClean(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	_, issues := Parse([]byte(agentSpecFullManifest))
	if len(issues) != 0 {
		t.Fatalf("a declaration carrying the full agent spec surface must decode clean: %v", issues)
	}
}

// ---- strict decode: unknown members and types --------------------------------

// agentSpecStrictBase is the corruption base: a parent agent carrying every
// new member and a child that inherits from it.
const agentSpecStrictBase = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: parent
      id: agent-parent
      version: "1.0.0"
      description: The parent agent.
      capabilities:
        - tools/go
      references:
        - ../shared/jai_faust.yml
      constraints:
        deny_paths:
          - "ops/prod/**"
        deny_classes:
          - git_hooks
        why: parent restrictions
    - name: child
      inherits: parent
`

func TestAgentSpecStrictDecode(t *testing.T) {
	cases := []struct {
		name      string
		yaml      string
		wantCode  string
		wantField string
	}{
		{
			"unknown member under an agent entry",
			strings.Replace(agentSpecStrictBase,
				"      id: agent-parent\n",
				"      id: agent-parent\n      bogus: x\n", 1),
			"unknown_field", "tooling.agents[0].bogus",
		},
		{
			"unknown member under constraints",
			strings.Replace(agentSpecStrictBase,
				"        why: parent restrictions\n",
				"        why: parent restrictions\n        bogus: x\n", 1),
			"unknown_field", "tooling.agents[0].constraints.bogus",
		},
		{
			"id is not a string",
			strings.Replace(agentSpecStrictBase, "id: agent-parent\n", "id: 42\n", 1),
			"decode_error", "tooling.agents[0].id",
		},
		{
			"version is not a string",
			strings.Replace(agentSpecStrictBase, `version: "1.0.0"`, "version: [1]", 1),
			"decode_error", "tooling.agents[0].version",
		},
		{
			"description is not a string",
			strings.Replace(agentSpecStrictBase, "description: The parent agent.\n", "description: 42\n", 1),
			"decode_error", "tooling.agents[0].description",
		},
		{
			"capabilities is not a list",
			strings.Replace(agentSpecStrictBase,
				"      capabilities:\n        - tools/go\n",
				"      capabilities: tools/go\n", 1),
			"decode_error", "tooling.agents[0].capabilities",
		},
		{
			"capabilities entry is not a string",
			strings.Replace(agentSpecStrictBase,
				"      capabilities:\n        - tools/go\n",
				"      capabilities:\n        - 42\n", 1),
			"decode_error", "tooling.agents[0].capabilities[0]",
		},
		{
			"empty capabilities entry is refused",
			strings.Replace(agentSpecStrictBase,
				"      capabilities:\n        - tools/go\n",
				"      capabilities:\n        - \"\"\n", 1),
			"decode_error", "tooling.agents[0].capabilities[0]",
		},
		{
			"references is not a list",
			strings.Replace(agentSpecStrictBase,
				"      references:\n        - ../shared/jai_faust.yml\n",
				"      references: 5\n", 1),
			"decode_error", "tooling.agents[0].references",
		},
		{
			"empty references entry is refused",
			strings.Replace(agentSpecStrictBase,
				"      references:\n        - ../shared/jai_faust.yml\n",
				"      references:\n        - \"\"\n", 1),
			"decode_error", "tooling.agents[0].references[0]",
		},
		{
			"constraints is not a mapping",
			strings.Replace(agentSpecStrictBase,
				"      constraints:\n        deny_paths:\n          - \"ops/prod/**\"\n        deny_classes:\n          - git_hooks\n        why: parent restrictions\n",
				"      constraints: 5\n", 1),
			"decode_error", "tooling.agents[0].constraints",
		},
		{
			"constraints.deny_paths is not a list",
			strings.Replace(agentSpecStrictBase,
				"        deny_paths:\n          - \"ops/prod/**\"\n",
				"        deny_paths: \"ops/prod/**\"\n", 1),
			"decode_error", "tooling.agents[0].constraints.deny_paths",
		},
		{
			"constraints.deny_classes entry is not a string",
			strings.Replace(agentSpecStrictBase,
				"        deny_classes:\n          - git_hooks\n",
				"        deny_classes:\n          - 42\n", 1),
			"decode_error", "tooling.agents[0].constraints.deny_classes[0]",
		},
		{
			"unknown constraints.deny_classes id reuses the existing class validation",
			strings.Replace(agentSpecStrictBase,
				"        deny_classes:\n          - git_hooks\n",
				"        deny_classes:\n          - not_a_class\n", 1),
			"unknown_class", "tooling.agents[0].constraints.deny_classes[0]",
		},
		{
			"constraints.why is not a string",
			strings.Replace(agentSpecStrictBase,
				"        why: parent restrictions\n",
				"        why: 42\n", 1),
			"decode_error", "tooling.agents[0].constraints.why",
		},
		{
			"inherits is not a string",
			strings.Replace(agentSpecStrictBase, "inherits: parent\n", "inherits: 42\n", 1),
			"decode_error", "tooling.agents[1].inherits",
		},
		{
			"empty inherits is refused",
			strings.Replace(agentSpecStrictBase, "inherits: parent\n", "inherits: \"\"\n", 1),
			"decode_error", "tooling.agents[1].inherits",
		},
		{
			"an agent entry that is not a mapping",
			strings.Replace(agentSpecStrictBase,
				"  agents:\n    - name: parent\n",
				"  agents:\n    - \"not-a-mapping\"\n    - name: parent\n", 1),
			"decode_error", "tooling.agents[0]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
			_, issues := Parse([]byte(tc.yaml))
			var found bool
			for _, iss := range issues {
				if iss.Code == tc.wantCode && iss.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Fatalf("want %s at %q, issues: %v", tc.wantCode, tc.wantField, issues)
			}
		})
	}
}

// ---- baseline lenient acceptance: the legacy six members ---------------------

// TestAgentSpecLegacyMembersKeepBaselineLenientAcceptance pins the R1
// correction (review finding R4-STRICT-LEGACY-AGENT-SCALARS): the
// PRE-EXISTING agent members (name, why, when, cmd, cwd, env) keep the
// baseline lenient acceptance (any scalar coerces, as yaml.v3's struct decode
// did), while the NEW members stay strict (TestAgentSpecStrictDecode). A
// manifest that parsed clean at baseline must not fail closed.
func TestAgentSpecLegacyMembersKeepBaselineLenientAcceptance(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	src := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: legacy
      why: 42
      when: true
      cmd: 7
      cwd: 42
      env:
        PORT: 8080
        DEBUG: true
`
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("baseline-valid legacy agent members must decode clean: %v", issues)
	}
	if len(m.Tooling.Agents) != 1 {
		t.Fatalf("want 1 agent, got %d", len(m.Tooling.Agents))
	}
	ag := m.Tooling.Agents[0]
	if ag.Cwd != "42" {
		t.Errorf("cwd: want the baseline coercion %q, got %q", "42", ag.Cwd)
	}
	if ag.Why != "42" || ag.When != "true" || ag.Cmd != "7" {
		t.Errorf("legacy string members: want baseline coercion, got why=%q when=%q cmd=%q", ag.Why, ag.When, ag.Cmd)
	}
	if ag.Env["PORT"] != "8080" || ag.Env["DEBUG"] != "true" {
		t.Errorf("env: want the baseline coercion, got %v", ag.Env)
	}
}

// ---- inheritance: cycle, depth and unknown parent -----------------------------

func TestAgentSpecInheritanceCycle(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	mutual := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: a
      inherits: b
    - name: b
      inherits: a
`
	_, issues := Parse([]byte(mutual))
	for _, want := range []string{"tooling.agents[0].inherits", "tooling.agents[1].inherits"} {
		var found bool
		for _, iss := range issues {
			if iss.Code == "agent_inherit_cycle" && iss.Field == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("want agent_inherit_cycle at %q, issues: %v", want, issues)
		}
	}

	self := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: a
      inherits: a
`
	_, issues = Parse([]byte(self))
	var found bool
	for _, iss := range issues {
		if iss.Code == "agent_inherit_cycle" && iss.Field == "tooling.agents[0].inherits" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want agent_inherit_cycle for a self-inheriting agent, issues: %v", issues)
	}
}

func TestAgentSpecInheritanceDepth(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	// A chain of exactly AgentInheritMaxDepth agents composes clean; the
	// next link fails with agent_inherit_depth (the composition convention:
	// the chain itself is depth 1, the limit counts the chain).
	var chain9 strings.Builder
	chain9.WriteString("version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: \".\"\ntooling:\n  agents:\n")
	for i := 0; i < 9; i++ {
		chain9.WriteString("    - name: a")
		chain9.WriteString(itoa(i))
		chain9.WriteString("\n")
		if i < 8 {
			chain9.WriteString("      inherits: a")
			chain9.WriteString(itoa(i + 1))
			chain9.WriteString("\n")
		}
	}
	_, issues := Parse([]byte(chain9.String()))
	var found bool
	for _, iss := range issues {
		if iss.Code == "agent_inherit_depth" && iss.Field == "tooling.agents[0].inherits" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want agent_inherit_depth for a chain beyond the limit, issues: %v", issues)
	}

	var chain8 strings.Builder
	chain8.WriteString("version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: \".\"\ntooling:\n  agents:\n")
	for i := 0; i < 8; i++ {
		chain8.WriteString("    - name: a")
		chain8.WriteString(itoa(i))
		chain8.WriteString("\n")
		if i < 7 {
			chain8.WriteString("      inherits: a")
			chain8.WriteString(itoa(i + 1))
			chain8.WriteString("\n")
		}
	}
	_, issues = Parse([]byte(chain8.String()))
	for _, iss := range issues {
		if iss.Code == "agent_inherit_depth" {
			t.Fatalf("a chain of exactly the depth limit must compose clean, got %v", issues)
		}
	}
}

func TestAgentSpecInheritsUnknownParent(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: a
      inherits: ghost
`
	_, issues := Parse([]byte(doc))
	var found bool
	for _, iss := range issues {
		if iss.Code == "agent_inherit_unknown" && iss.Field == "tooling.agents[0].inherits" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want agent_inherit_unknown for an undeclared parent, issues: %v", issues)
	}
}

// ---- §9 fail-closed codes: name is required and unique ----------------------

// TestAgentSpecNameRequired pins the §9 Fields contract: `name` is the one
// required member of an agent entry — an entry without one is missing_field
// (exit 2), while every other member stays optional (the additive floor of
// TestAgentSpecAbsentByteIdentical).
func TestAgentSpecNameRequired(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - why: an entry without a name
      cmd: make build
`
	_, issues := Parse([]byte(doc))
	var found bool
	for _, iss := range issues {
		if iss.Code == "missing_field" && iss.Field == "tooling.agents[0].name" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want missing_field at %q for a nameless agent entry, issues: %v", "tooling.agents[0].name", issues)
	}
}

// TestAgentSpecDuplicateNameFailsClosed pins the §9 Fields contract: two
// entries sharing a name fail closed with agent_name_dup at the duplicate's
// name member (exit 2).
func TestAgentSpecDuplicateNameFailsClosed(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: dup
      cmd: make build
    - name: dup
      cmd: make test
`
	_, issues := Parse([]byte(doc))
	var found bool
	for _, iss := range issues {
		if iss.Code == "agent_name_dup" && iss.Field == "tooling.agents[1].name" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want agent_name_dup at %q for a duplicate agent name, issues: %v", "tooling.agents[1].name", issues)
	}
}

// ---- the additive floor: byte-identical when the surface is absent ------------

// TestAgentSpecAbsentByteIdentical pins the preservation floor: a manifest
// whose agents declare none of the new fields parses clean and encodes
// byte-identically to what it encoded before the surface existed — the new
// keys are absent, not empty.
func TestAgentSpecAbsentByteIdentical(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: reviewer
      why: reviews diffs
      when: on demand
      cmd: make review
      cwd: "."
      env:
        MODE: release
`
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\n" +
		"name: demo\n" +
		"short: demo\n" +
		"purpose: A demo repository.\n" +
		"path: .\n" +
		"tooling:\n" +
		"  agents:\n" +
		"    - name: reviewer\n" +
		"      why: reviews diffs\n" +
		"      when: on demand\n" +
		"      cmd: make review\n" +
		"      cwd: .\n" +
		"      env:\n" +
		"        MODE: release\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want %q (byte-identical to the pre-surface encoding)", got, want)
	}
	for _, key := range []string{"id:", "version:", "description:", "capabilities:", "references:", "constraints:", "inherits:"} {
		// The new keys live under tooling.agents entries (6-space indent);
		// the top-level version: key at column 0 is the manifest's own and is
		// not part of this check.
		if strings.Contains(string(got), "\n      "+key) {
			t.Fatalf("the new agent spec keys must be absent when undeclared: %q", got)
		}
	}
}

// ---- round trip with the full surface ------------------------------------------

func TestAgentSpecRoundTrip(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(agentSpecFullManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	first, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s := string(first)
	for _, key := range []string{"id:", "version:", "description:", "capabilities:", "references:", "constraints:", "inherits:"} {
		if !strings.Contains(s, key) {
			t.Fatalf("encoded manifest must carry %q:\n%s", key, s)
		}
	}
	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("round-trip Parse issues: %v\nencoded:\n%s", issues, first)
	}
	second, err := Encode(m2)
	if err != nil {
		t.Fatalf("re-Encode: %v", err)
	}
	if string(second) != s {
		t.Fatalf("round-trip not byte-stable:\n%s\n---\n%s", s, second)
	}
}

// ---- GREEN batch: the decoded surface and the resolver ------------------------
//
// These tests reference the implemented surface (the new AgentDecl fields and
// ResolveAgentSpecs); they pin the decode values and the deterministic
// resolution contract through the public surface only.

func TestAgentSpecFullSurfaceDecodesFields(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(agentSpecFullManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	if m.Tooling == nil || len(m.Tooling.Agents) != 2 {
		t.Fatalf("agents not decoded: %+v", m.Tooling)
	}
	base := m.Tooling.Agents[0]
	if base.Name != "base" || base.Why != "the base agent" {
		t.Fatalf("base identity wrong: %+v", base)
	}
	if base.ID != "agent-base" || base.Version != "1.0.0" ||
		base.Description != "A base agent with shared capabilities." {
		t.Fatalf("base spec identity wrong: %+v", base)
	}
	if len(base.Capabilities) != 2 || base.Capabilities[0] != "tools/go" || base.Capabilities[1] != "agents/reviewer" {
		t.Fatalf("base capabilities wrong: %v", base.Capabilities)
	}
	if len(base.References) != 2 || base.References[0] != "../shared/jai_faust.yml" || base.References[1] != "contracts/reviewer.yml" {
		t.Fatalf("base references wrong: %v", base.References)
	}
	if base.Constraints == nil || len(base.Constraints.DenyPaths) != 1 ||
		base.Constraints.DenyPaths[0] != "ops/prod/**" ||
		len(base.Constraints.DenyClasses) != 1 || base.Constraints.DenyClasses[0] != "git_hooks" ||
		base.Constraints.Why != "base restrictions" {
		t.Fatalf("base constraints wrong: %+v", base.Constraints)
	}
	if base.Cmd != "make build" || base.Cwd != "backend" || base.Env["MODE"] != "release" {
		t.Fatalf("base spawn fields wrong: %+v", base)
	}
	child := m.Tooling.Agents[1]
	if child.Name != "child" || child.Inherits != "base" || child.ID != "agent-child" ||
		child.Description != "The child overrides the base." {
		t.Fatalf("child declaration wrong: %+v", child)
	}
	if len(child.Capabilities) != 1 || child.Capabilities[0] != "tools/node" {
		t.Fatalf("child capabilities wrong: %v", child.Capabilities)
	}
	if child.Constraints == nil || len(child.Constraints.DenyCommands) != 1 ||
		child.Constraints.DenyCommands[0] != "kubectl apply" {
		t.Fatalf("child constraints wrong: %+v", child.Constraints)
	}
}

// TestResolveAgentSpecsChildOverridesParent pins the resolution contract: the
// child's declared fields win, undeclared fields ride from the parent, LIST
// members are replaced (never concatenated), constraints compose
// monotonically (the parent's restrictions are never lifted), the child's
// name is always its own and the inherits link is consumed.
func TestResolveAgentSpecsChildOverridesParent(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(agentSpecFullManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	resolved, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	if len(resolved) != 2 {
		t.Fatalf("resolved length = %d, want 2", len(resolved))
	}
	child := resolved[1]
	if child.Name != "child" {
		t.Fatalf("the child's name is always its own: %+v", child)
	}
	if child.Inherits != "" {
		t.Fatalf("the inherits link must be consumed by the resolution: %+v", child)
	}
	// The child's declared fields win.
	if child.ID != "agent-child" || child.Description != "The child overrides the base." {
		t.Fatalf("child-declared identity must win: %+v", child)
	}
	// LIST members are replaced by the nearest layer that declares them.
	if len(child.Capabilities) != 1 || child.Capabilities[0] != "tools/node" {
		t.Fatalf("capabilities must be replaced, not concatenated: %v", child.Capabilities)
	}
	// Undeclared fields ride from the parent.
	if child.Why != "the base agent" || child.Cmd != "make build" || child.Cwd != "backend" ||
		child.Env["MODE"] != "release" {
		t.Fatalf("undeclared fields must ride from the parent: %+v", child)
	}
	// Constraints compose monotonically: the parent's restrictions survive
	// and the child's are added; why is the parent's (the child declares none).
	c := child.Constraints
	if c == nil {
		t.Fatal("resolved constraints must not be nil")
	}
	if len(c.DenyPaths) != 1 || c.DenyPaths[0] != "ops/prod/**" {
		t.Fatalf("the parent's deny_paths must survive: %v", c.DenyPaths)
	}
	if len(c.DenyClasses) != 1 || c.DenyClasses[0] != "git_hooks" {
		t.Fatalf("the parent's deny_classes must survive: %v", c.DenyClasses)
	}
	if len(c.DenyCommands) != 1 || c.DenyCommands[0] != "kubectl apply" {
		t.Fatalf("the child's deny_commands must be added: %v", c.DenyCommands)
	}
	if c.Why != "base restrictions" {
		t.Fatalf("why must be the parent's when the child declares none: %q", c.Why)
	}
	// The base itself resolves to its own declaration (no parent).
	if resolved[0].Name != "base" || resolved[0].ID != "agent-base" ||
		resolved[0].Constraints == nil || resolved[0].Constraints.Why != "base restrictions" {
		t.Fatalf("a parentless agent must resolve to its own declaration: %+v", resolved[0])
	}
}

// TestResolveAgentSpecsNoInheritanceIsIdentity: agents without inherits
// resolve to their own declarations, with no issues — the additive floor of
// the resolver.
func TestResolveAgentSpecsNoInheritanceIsIdentity(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(agentSpecFullManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	// Drop the child's inherits: both agents resolve to themselves.
	agents := make([]AgentDecl, len(m.Tooling.Agents))
	copy(agents, m.Tooling.Agents)
	agents[1].Inherits = ""
	resolved, issues := ResolveAgentSpecs(agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	for i := range agents {
		if !reflect.DeepEqual(resolved[i], agents[i]) {
			t.Fatalf("resolved[%d] = %+v, want the declaration itself %+v", i, resolved[i], agents[i])
		}
	}
}

// TestResolveAgentSpecsConstraintsMonotonic: a child can add restrictions but
// never lift one its parent declared, and its own why overrides the parent's.
func TestResolveAgentSpecsConstraintsMonotonic(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: parent
      constraints:
        deny_paths:
          - "ops/prod/**"
        why: parent restrictions
    - name: child
      inherits: parent
      constraints:
        deny_commands:
          - "kubectl apply"
        why: child restrictions
`
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	resolved, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	c := resolved[1].Constraints
	if c == nil {
		t.Fatal("resolved constraints must not be nil")
	}
	if len(c.DenyPaths) != 1 || c.DenyPaths[0] != "ops/prod/**" {
		t.Fatalf("the child must never lift the parent's deny_paths: %v", c.DenyPaths)
	}
	if len(c.DenyCommands) != 1 || c.DenyCommands[0] != "kubectl apply" {
		t.Fatalf("the child's deny_commands must be added: %v", c.DenyCommands)
	}
	if c.Why != "child restrictions" {
		t.Fatalf("the child's why must override the parent's: %q", c.Why)
	}
}

// ---- finding 2.2: an explicitly empty list overrides an inherited list ----
//
// The composition section-presence rule: an explicitly empty list (`key: []`)
// is DECLARED and wins with an empty result; an absent key inherits from the
// parent. A declared empty sequence must therefore decode to a non-nil (empty)
// slice, distinguishable from an absent key (nil).
func TestResolveAgentSpecsEmptyListOverridesParent(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	doc := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: parent
      capabilities:
        - tools/go
      references:
        - contracts/reviewer.yml
    - name: child-empty
      inherits: parent
      capabilities: []
      references: []
    - name: child-absent
      inherits: parent
`
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	resolved, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	// A declared empty list wins with an empty result: it must NOT silently
	// inherit the parent's list.
	if got := resolved[1].Capabilities; len(got) != 0 {
		t.Fatalf("capabilities: [] must override the parent's list with an empty result, got %v", got)
	}
	if got := resolved[1].References; len(got) != 0 {
		t.Fatalf("references: [] must override the parent's list with an empty result, got %v", got)
	}
	// An absent key inherits the parent's list.
	if got := resolved[2].Capabilities; len(got) != 1 || got[0] != "tools/go" {
		t.Fatalf("an absent capabilities key must inherit the parent's list, got %v", got)
	}
	if got := resolved[2].References; len(got) != 1 || got[0] != "contracts/reviewer.yml" {
		t.Fatalf("an absent references key must inherit the parent's list, got %v", got)
	}
}

// ---- finding 2.3: null/empty list entries fail closed in both deny-model decoders ----
//
// The deny model is REUSED, never duplicated: the agent_spec list decoder and
// the agent_profile list decoder must agree on null/empty entries. Both reject
// them (fail closed), matching the hooks R1-002 convention (a null entry is
// never a declared entry — yaml.v3 keeps the raw scalar text, so `~`/`null`
// would otherwise become a literal value) and the decodeClassList behavior.
func TestAgentSpecNullAndEmptyListEntriesRejected(t *testing.T) {
	cases := []struct {
		name      string
		yaml      string
		wantField string
	}{
		{
			"tilde null capabilities entry",
			strings.Replace(agentSpecStrictBase,
				"      capabilities:\n        - tools/go\n",
				"      capabilities:\n        - ~\n", 1),
			"tooling.agents[0].capabilities[0]",
		},
		{
			"explicit null capabilities entry",
			strings.Replace(agentSpecStrictBase,
				"      capabilities:\n        - tools/go\n",
				"      capabilities:\n        - null\n", 1),
			"tooling.agents[0].capabilities[0]",
		},
		{
			"empty capabilities entry",
			strings.Replace(agentSpecStrictBase,
				"      capabilities:\n        - tools/go\n",
				"      capabilities:\n        -\n", 1),
			"tooling.agents[0].capabilities[0]",
		},
		{
			"tilde null constraints.deny_paths entry",
			strings.Replace(agentSpecStrictBase,
				"        deny_paths:\n          - \"ops/prod/**\"\n",
				"        deny_paths:\n          - ~\n", 1),
			"tooling.agents[0].constraints.deny_paths[0]",
		},
		{
			"empty constraints.deny_paths entry",
			strings.Replace(agentSpecStrictBase,
				"        deny_paths:\n          - \"ops/prod/**\"\n",
				"        deny_paths:\n          -\n", 1),
			"tooling.agents[0].constraints.deny_paths[0]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
			_, issues := Parse([]byte(tc.yaml))
			var found bool
			for _, iss := range issues {
				if iss.Code == "decode_error" && iss.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Fatalf("want decode_error at %q, issues: %v", tc.wantField, issues)
			}
		})
	}
}

// TestAgentProfileNullAndEmptyListEntriesRejected pins the same fail-closed
// behavior for the top-level agent_profile surface: it shares the deny-model
// list decoder with the constraints member, so a null/empty entry is a
// decode_error there too — the two "reused verbatim" decoders never disagree.
func TestAgentProfileNullAndEmptyListEntriesRejected(t *testing.T) {
	cases := []struct {
		name      string
		yaml      string
		wantField string
	}{
		{
			"tilde null deny_paths entry",
			strings.Replace(agentProfileTestManifest,
				"  deny_paths:\n    - \"ops/prod/**\"\n",
				"  deny_paths:\n    - ~\n", 1),
			"agent_profile.deny_paths[0]",
		},
		{
			"empty deny_commands entry",
			strings.Replace(agentProfileTestManifest,
				"  deny_commands:\n    - \"kubectl apply\"\n",
				"  deny_commands:\n    -\n", 1),
			"agent_profile.deny_commands[0]",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
			_, issues := Parse([]byte(tc.yaml))
			var found bool
			for _, iss := range issues {
				if iss.Code == "decode_error" && iss.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Fatalf("want decode_error at %q, issues: %v", tc.wantField, issues)
			}
		})
	}
}

// ---- finding 4.2: the shared decoder honours its absent-node contract ----
//
// decodeRestrictProfile's contract is "null or absent yields nil"; callers
// guard absent nodes today, but the decoder itself must deliver both halves.
func TestDecodeRestrictProfileAbsentNodeYieldsNil(t *testing.T) {
	ap, issues := decodeRestrictProfile(&yaml.Node{}, "agent_profile")
	if ap != nil {
		t.Fatalf("an absent node must yield a nil profile, got %+v", ap)
	}
	if len(issues) != 0 {
		t.Fatalf("an absent node must yield no issues, got %v", issues)
	}
}

// TestResolveAgentSpecsDefensiveErrors: the resolver is defensive — a cyclic,
// over-deep or unknown-parent input is reported with the same codes the
// decode-time validation uses, duplicate names are agent_name_dup, and the
// input slice is never mutated.
func TestResolveAgentSpecsDefensiveErrors(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	findCode := func(issues []Issue, code string) bool {
		for _, iss := range issues {
			if iss.Code == code {
				return true
			}
		}
		return false
	}

	cyclic := []AgentDecl{
		{Name: "a", Inherits: "b"},
		{Name: "b", Inherits: "a"},
	}
	_, issues := ResolveAgentSpecs(cyclic)
	if !findCode(issues, "agent_inherit_cycle") {
		t.Fatalf("want agent_inherit_cycle, got %v", issues)
	}

	unknown := []AgentDecl{{Name: "a", Inherits: "ghost"}}
	_, issues = ResolveAgentSpecs(unknown)
	if !findCode(issues, "agent_inherit_unknown") {
		t.Fatalf("want agent_inherit_unknown, got %v", issues)
	}

	var deep []AgentDecl
	for i := 0; i < AgentInheritMaxDepth+1; i++ {
		ag := AgentDecl{Name: itoa(i)}
		if i < AgentInheritMaxDepth {
			ag.Inherits = itoa(i + 1)
		}
		deep = append(deep, ag)
	}
	_, issues = ResolveAgentSpecs(deep)
	if !findCode(issues, "agent_inherit_depth") {
		t.Fatalf("want agent_inherit_depth for a chain beyond the limit, got %v", issues)
	}

	dup := []AgentDecl{{Name: "a"}, {Name: "a"}}
	_, issues = ResolveAgentSpecs(dup)
	if !findCode(issues, "agent_name_dup") {
		t.Fatalf("want agent_name_dup, got %v", issues)
	}

	// The input slice is never mutated.
	input := []AgentDecl{
		{Name: "parent", ID: "p", Capabilities: []string{"tools/go"}},
		{Name: "child", Inherits: "parent"},
	}
	before := input[1]
	if _, issues := ResolveAgentSpecs(input); len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	if !reflect.DeepEqual(input[1], before) {
		t.Fatalf("the resolver must not mutate its input: %+v vs %+v", input[1], before)
	}
}

// ---- L4 of odd/tasks/faust-lts-consolidation.md: the resolution boundary
// never aliases (the S4 class on the agent-resolution axis) ----
//
// ResolveAgentSpecs must guarantee exactly what the composition boundary
// guarantees: the effective declarations it returns never alias the input
// declarations or each other. Mutating a resolved declaration's Env,
// Capabilities, References or Constraints must never change the input
// declarations, the parent's resolved declaration or the child's resolved
// declaration — in either direction.

const agentSpecAliasingManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  agents:
    - name: parent
      env:
        MODE: release
      capabilities:
        - tools/go
      references:
        - contracts/reviewer.yml
      constraints:
        deny_paths:
          - "ops/prod/**"
        why: parent restrictions
    - name: child
      inherits: parent
      capabilities:
        - tools/node
`

func TestResolveAgentSpecsEffectiveDeclarationsDoNotAlias(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(agentSpecAliasingManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	resolved, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	if len(resolved) != 2 {
		t.Fatalf("resolved length = %d, want 2", len(resolved))
	}

	// Mutate every reference member of the CHILD's effective declaration.
	resolved[1].Env["INJECTED"] = "x"
	resolved[1].Capabilities[0] = "MUTATED-CHILD-CAP"
	resolved[1].References[0] = "MUTATED-CHILD-REF"
	resolved[1].Constraints.DenyPaths[0] = "MUTATED-CHILD-PATH"
	resolved[1].Constraints.Why = "MUTATED-CHILD-WHY"

	// The parent's resolved declaration must be untouched.
	p := resolved[0]
	if _, ok := p.Env["INJECTED"]; ok {
		t.Fatalf("mutating the child's Env changed the parent's resolved Env: %v", p.Env)
	}
	if p.Env["MODE"] != "release" {
		t.Fatalf("the parent's resolved Env lost its own value: %v", p.Env)
	}
	if p.Capabilities[0] != "tools/go" {
		t.Fatalf("mutating the child's Capabilities changed the parent's resolved Capabilities: %v", p.Capabilities)
	}
	if p.References[0] != "contracts/reviewer.yml" {
		t.Fatalf("mutating the child's References changed the parent's resolved References: %v", p.References)
	}
	if p.Constraints.DenyPaths[0] != "ops/prod/**" || p.Constraints.Why != "parent restrictions" {
		t.Fatalf("mutating the child's Constraints changed the parent's resolved Constraints: %+v", p.Constraints)
	}

	// The INPUT declarations must be untouched too (the resolution boundary
	// deep-copies: a resolved declaration never aliases its input).
	inParent := m.Tooling.Agents[0]
	if _, ok := inParent.Env["INJECTED"]; ok {
		t.Fatalf("mutating the child's Env changed the input parent declaration's Env: %v", inParent.Env)
	}
	if inParent.Capabilities[0] != "tools/go" || inParent.References[0] != "contracts/reviewer.yml" {
		t.Fatalf("mutating the child's lists changed the input parent declaration's lists: %v %v",
			inParent.Capabilities, inParent.References)
	}
	if inParent.Constraints == nil || inParent.Constraints.DenyPaths[0] != "ops/prod/**" ||
		inParent.Constraints.Why != "parent restrictions" {
		t.Fatalf("mutating the child's Constraints changed the input parent declaration's Constraints: %+v", inParent.Constraints)
	}
	inChild := m.Tooling.Agents[1]
	if inChild.Capabilities[0] != "tools/node" {
		t.Fatalf("mutating the child's resolved Capabilities changed the input child declaration's Capabilities: %v", inChild.Capabilities)
	}

	// Vice versa: mutating the PARENT's resolved declaration must not change
	// the child's resolved declaration.
	resolved[0].Env["INJECTED2"] = "y"
	resolved[0].Capabilities[0] = "MUTATED-PARENT-CAP"
	resolved[0].References[0] = "MUTATED-PARENT-REF"
	resolved[0].Constraints.DenyPaths[0] = "MUTATED-PARENT-PATH"
	resolved[0].Constraints.Why = "MUTATED-PARENT-WHY"

	c := resolved[1]
	if _, ok := c.Env["INJECTED2"]; ok {
		t.Fatalf("mutating the parent's Env changed the child's resolved Env: %v", c.Env)
	}
	if c.Capabilities[0] != "MUTATED-CHILD-CAP" {
		t.Fatalf("mutating the parent's Capabilities changed the child's resolved Capabilities: %v", c.Capabilities)
	}
	if c.References[0] != "MUTATED-CHILD-REF" {
		t.Fatalf("mutating the parent's References changed the child's resolved References: %v", c.References)
	}
	if c.Constraints.DenyPaths[0] != "MUTATED-CHILD-PATH" || c.Constraints.Why != "MUTATED-CHILD-WHY" {
		t.Fatalf("mutating the parent's Constraints changed the child's resolved Constraints: %+v", c.Constraints)
	}
}

// TestResolveAgentSpecsDeterministic: resolving the same input twice yields
// identical results, and mutating a resolved declaration never leaks into a
// later resolution of the same input.
func TestResolveAgentSpecsDeterministic(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
	m, issues := Parse([]byte(agentSpecAliasingManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	first, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	second, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("resolving twice must yield identical results:\nfirst:  %+v\nsecond: %+v", first, second)
	}

	// Mutate every reference member of the first result, then resolve again:
	// the new result must equal the pristine second resolution.
	first[0].Env["INJECTED"] = "x"
	first[0].Capabilities[0] = "MUTATED"
	first[0].References[0] = "MUTATED"
	first[0].Constraints.DenyPaths[0] = "MUTATED"
	first[0].Constraints.Why = "MUTATED"
	first[1].Env["INJECTED"] = "x"
	first[1].Capabilities[0] = "MUTATED"
	first[1].References[0] = "MUTATED"
	first[1].Constraints.DenyPaths[0] = "MUTATED"
	first[1].Constraints.Why = "MUTATED"

	third, issues := ResolveAgentSpecs(m.Tooling.Agents)
	if len(issues) != 0 {
		t.Fatalf("ResolveAgentSpecs issues: %v", issues)
	}
	if !reflect.DeepEqual(second, third) {
		t.Fatalf("mutating a resolved declaration leaked into a later resolution:\nsecond: %+v\nthird:  %+v", second, third)
	}
}
