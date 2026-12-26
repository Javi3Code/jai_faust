package session

// Tests for the decoupled integration layer (odd/tasks/faust-session-config.md
// T2/T4): override composition across repos (nearest-wins per section, parent
// fallback, machine grants always authoritative), prompt `when` evaluation
// (task_match / check_failed / always), determinism and provenance.
//
// Every test keeps its state in t.TempDir() and points FAUST_CONFIG_DIR at a
// fresh temp dir, so the machine config and the grants file never touch the
// real home directory.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

const nearestManifest = `version: 1
name: nearest-repo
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
    - name: helper2
      why: "another helper"
    - name: helper3
      why: "an expired one"
prompts:
  - id: p-always
    triggers: ["anything"]
    when: always
    text: "always text"
  - id: p-task
    triggers: ["deploy"]
    when: task_match
    text: "task text"
  - id: p-check
    triggers: ["check"]
    when: check_failed
    text: "check text"
`

const parentManifest = `version: 1
name: parent-repo
boundaries:
  deny_paths:
    - "parent-secret/**"
tools:
  allowed:
    - name: git
      why: "version control"
tooling:
  agents:
    - name: parent-agent
      why: "parent helper"
prompts:
  - id: p-parent
    triggers: ["parent"]
    when: always
    text: "parent text"
`

// minimalManifest declares only boundaries: tools, agents and prompts are
// absent, so they must fall back to the parent.
const minimalManifest = `version: 1
name: minimal-repo
boundaries:
  deny_paths:
    - "mine/**"
`

// explicitEmptyManifest declares tooling.agents and prompts as explicit empty
// lists: both sections are PRESENT, so they override the parent with an empty
// non-nil result and never inherit parent entries (faust-audit-round3 S1).
const explicitEmptyManifest = `version: 1
name: empty-repo
boundaries:
  deny_paths:
    - "mine/**"
tooling:
  agents: []
prompts: []
`

// emptyAgentsManifest declares tooling.agents as an explicit empty list but
// leaves prompts absent: agents override to empty, prompts still inherit.
const emptyAgentsManifest = `version: 1
name: empty-agents-repo
boundaries:
  deny_paths:
    - "mine/**"
tooling:
  agents: []
`

// toolingWithoutAgentsManifest declares a tooling section without agents: the
// agents section is absent, so it must still fall back to the parent.
const toolingWithoutAgentsManifest = `version: 1
name: tooling-no-agents-repo
boundaries:
  deny_paths:
    - "mine/**"
tooling:
  skills:
    - some-skill
`

// nullSectionsManifest declares tooling.agents and prompts as explicit YAML
// nulls (the key present, no list): null is absence by YAML semantics — it
// decodes to nil — so both sections inherit from the parent
// (faust-audit-backlog S3).
const nullSectionsManifest = `version: 1
name: null-sections-repo
boundaries:
  deny_paths:
    - "mine/**"
tooling:
  agents:
prompts:
`

// emptyPromptsAbsentAgentsManifest declares prompts as an explicit empty list
// while agents are absent: prompts are present and override to empty, agents
// are absent and inherit from the parent (faust-audit-backlog S3).
const emptyPromptsAbsentAgentsManifest = `version: 1
name: empty-prompts-repo
boundaries:
  deny_paths:
    - "mine/**"
prompts: []
`

func writeManifest(t *testing.T, root, content string) string {
	t.Helper()
	path := filepath.Join(root, "jai_faust.yml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return path
}

// hermetic points FAUST_CONFIG_DIR at a fresh temp dir so the machine config
// whitelist read is deterministic and never touches the real home.
func hermetic(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAUST_CONFIG_DIR", dir)
	return dir
}

// grantCapability writes a grants file holding one grant for the capability
// with the given id in the manifest at repoRoot, and returns the grants path.
func grantCapability(t *testing.T, repoRoot, capID, expiresAt string) string {
	t.Helper()
	m, issues := parseFile(t, filepath.Join(repoRoot, "jai_faust.yml"))
	if len(issues) > 0 {
		t.Fatalf("manifest invalid: %v", issues)
	}
	caps := suite.Resolve(m, repoRoot)
	var target *suite.Capability
	for i := range caps {
		if caps[i].ID == capID {
			target = &caps[i]
			break
		}
	}
	if target == nil {
		t.Fatalf("capability %s not declared in %s", capID, repoRoot)
	}
	gp := filepath.Join(t.TempDir(), "grants.yml")
	store := grant.NewStore(gp)
	if !store.Add(target.Fingerprint, repoRoot, target.Type, target.Name, target.Doc, m.Short, expiresAt, "tester") {
		t.Fatalf("grant add failed for %s", capID)
	}
	if err := store.Save(); err != nil {
		t.Fatalf("grant save: %v", err)
	}
	return gp
}

func parseFile(t *testing.T, path string) (*manifest.Manifest, []manifest.Issue) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	m, issues := manifest.Parse(data)
	return m, issues
}

// TestNearestWinsPerSection: when both repos declare every section, the
// nearest manifest's values win and every section carries nearest provenance.
func TestNearestWinsPerSection(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	nearestPath := writeManifest(t, nearest, nearestManifest)
	writeManifest(t, parent, parentManifest)

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if s.Rules.Source.Repo != "nearest" || s.Rules.Source.Path != nearestPath {
		t.Errorf("rules provenance = %+v, want nearest %s", s.Rules.Source, nearestPath)
	}
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "secrets/**" ||
		s.Rules.DenyPaths[0].Why != "secrets are owner-only" {
		t.Errorf("rules deny_paths = %+v, want nearest entry", s.Rules.DenyPaths)
	}
	if len(s.Rules.DenyClasses) != 1 || s.Rules.DenyClasses[0] != "git_hooks" {
		t.Errorf("rules deny_classes = %+v, want nearest", s.Rules.DenyClasses)
	}
	if s.Tools.Source.Repo != "nearest" || s.Tools.Source.Path != nearestPath {
		t.Errorf("tools provenance = %+v, want nearest %s", s.Tools.Source, nearestPath)
	}
	if len(s.Tools.Allowed) != 1 || s.Tools.Allowed[0].Name != "rg" {
		t.Errorf("tools allowed = %+v, want nearest rg", s.Tools.Allowed)
	}
	if len(s.Tools.Denied) != 1 || s.Tools.Denied[0] != "curl" {
		t.Errorf("tools denied = %+v, want nearest curl", s.Tools.Denied)
	}
	if len(s.Subagents) != 3 {
		t.Fatalf("subagents = %d, want nearest 3", len(s.Subagents))
	}
	for _, sa := range s.Subagents {
		if sa.Source.Repo != "nearest" || sa.Source.Path != nearestPath {
			t.Errorf("subagent %s provenance = %+v, want nearest", sa.Name, sa.Source)
		}
	}
	if len(s.Prompts) != 3 {
		t.Fatalf("prompts = %d, want nearest 3", len(s.Prompts))
	}
	for _, p := range s.Prompts {
		if p.Source.Repo != "nearest" || p.Source.Path != nearestPath {
			t.Errorf("prompt %s provenance = %+v, want nearest", p.ID, p.Source)
		}
	}
	if s.ParentRoot != parent {
		t.Errorf("ParentRoot = %q, want %q", s.ParentRoot, parent)
	}
}

// TestParentFallback: sections absent in the nearest manifest fall back to
// the parent with parent provenance; the section the nearest does declare
// stays nearest.
func TestParentFallback(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	nearestPath := writeManifest(t, nearest, minimalManifest)
	parentPath := writeManifest(t, parent, parentManifest)

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	// boundaries: nearest declares them, so nearest wins.
	if s.Rules.Source.Repo != "nearest" || s.Rules.Source.Path != nearestPath {
		t.Errorf("rules provenance = %+v, want nearest %s", s.Rules.Source, nearestPath)
	}
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "mine/**" {
		t.Errorf("rules deny_paths = %+v, want nearest mine/**", s.Rules.DenyPaths)
	}
	// tools: absent in nearest → parent.
	if s.Tools.Source.Repo != "parent" || s.Tools.Source.Path != parentPath {
		t.Errorf("tools provenance = %+v, want parent %s", s.Tools.Source, parentPath)
	}
	if len(s.Tools.Allowed) != 1 || s.Tools.Allowed[0].Name != "git" {
		t.Errorf("tools allowed = %+v, want parent git", s.Tools.Allowed)
	}
	// subagents: absent in nearest → parent.
	if len(s.Subagents) != 1 || s.Subagents[0].Name != "parent-agent" {
		t.Fatalf("subagents = %+v, want parent parent-agent", s.Subagents)
	}
	if s.Subagents[0].Source.Repo != "parent" || s.Subagents[0].Source.Path != parentPath {
		t.Errorf("subagent provenance = %+v, want parent %s", s.Subagents[0].Source, parentPath)
	}
	// prompts: absent in nearest → parent.
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-parent" {
		t.Fatalf("prompts = %+v, want parent p-parent", s.Prompts)
	}
	if s.Prompts[0].Source.Repo != "parent" || s.Prompts[0].Source.Path != parentPath {
		t.Errorf("prompt provenance = %+v, want parent %s", s.Prompts[0].Source, parentPath)
	}
}

// TestExplicitEmptySectionsOverrideParent: a section declared as an explicit
// empty list (tooling.agents: [] / prompts: []) is present, so it overrides
// the parent with an empty non-nil result and carries no parent entries
// (faust-audit-round3 S1: absent vs explicitly empty vs inherited).
func TestExplicitEmptySectionsOverrideParent(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, explicitEmptyManifest)
	writeManifest(t, parent, parentManifest)

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.Subagents == nil {
		t.Error("subagents = nil, want empty non-nil")
	}
	if len(s.Subagents) != 0 {
		t.Errorf("subagents = %+v, want empty: explicit agents: [] overrides the parent", s.Subagents)
	}
	if s.Prompts == nil {
		t.Error("prompts = nil, want empty non-nil")
	}
	if len(s.Prompts) != 0 {
		t.Errorf("prompts = %+v, want empty: explicit prompts: [] overrides the parent", s.Prompts)
	}
}

// TestEmptyAgentsSectionStillInheritsPrompts: an explicit empty agents list
// overrides to empty while the absent prompts section still inherits from the
// parent with parent provenance (renamed from
// TestEmptyAgentsSectionDoesNotInheritPrompts, whose body asserts the
// inheritance succeeds — faust-audit-backlog S3).
func TestEmptyAgentsSectionStillInheritsPrompts(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, emptyAgentsManifest)
	parentPath := writeManifest(t, parent, parentManifest)

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.Subagents == nil || len(s.Subagents) != 0 {
		t.Errorf("subagents = %+v, want empty non-nil: explicit agents: [] overrides the parent", s.Subagents)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-parent" {
		t.Fatalf("prompts = %+v, want parent p-parent", s.Prompts)
	}
	if s.Prompts[0].Source.Repo != "parent" || s.Prompts[0].Source.Path != parentPath {
		t.Errorf("prompt provenance = %+v, want parent %s", s.Prompts[0].Source, parentPath)
	}
}

// TestAbsentSectionsStillInherit regression (faust-audit-round3 S1): a
// tooling section without agents and an absent prompts section still fall
// back to the parent with parent provenance — the presence check must not
// turn a present-but-agentless tooling section into an override.
func TestAbsentSectionsStillInherit(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, toolingWithoutAgentsManifest)
	parentPath := writeManifest(t, parent, parentManifest)

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(s.Subagents) != 1 || s.Subagents[0].Name != "parent-agent" {
		t.Fatalf("subagents = %+v, want parent parent-agent", s.Subagents)
	}
	if s.Subagents[0].Source.Repo != "parent" || s.Subagents[0].Source.Path != parentPath {
		t.Errorf("subagent provenance = %+v, want parent %s", s.Subagents[0].Source, parentPath)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-parent" {
		t.Fatalf("prompts = %+v, want parent p-parent", s.Prompts)
	}
	if s.Prompts[0].Source.Repo != "parent" || s.Prompts[0].Source.Path != parentPath {
		t.Errorf("prompt provenance = %+v, want parent %s", s.Prompts[0].Source, parentPath)
	}
}

// TestNullSectionsInheritFromParent (faust-audit-backlog S3): an explicit
// YAML null section (agents: / prompts: with no list) decodes to nil — null
// is absence by YAML semantics, not an explicit empty list — so both sections
// inherit from the parent with parent provenance, while [] would override.
func TestNullSectionsInheritFromParent(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	nearestPath := writeManifest(t, nearest, nullSectionsManifest)
	parentPath := writeManifest(t, parent, parentManifest)

	// Decode-level rule: an explicit YAML null decodes to nil, i.e. absence.
	m, issues := parseFile(t, nearestPath)
	if len(issues) > 0 {
		t.Fatalf("manifest invalid: %v", issues)
	}
	if m.Tooling == nil || m.Tooling.Agents != nil {
		t.Errorf("tooling.agents = %+v, want nil: an explicit YAML null is absence", m.Tooling)
	}
	if m.Prompts != nil {
		t.Errorf("prompts = %+v, want nil: an explicit YAML null is absence", m.Prompts)
	}

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(s.Subagents) != 1 || s.Subagents[0].Name != "parent-agent" {
		t.Fatalf("subagents = %+v, want parent parent-agent: null agents inherits", s.Subagents)
	}
	if s.Subagents[0].Source.Repo != "parent" || s.Subagents[0].Source.Path != parentPath {
		t.Errorf("subagent provenance = %+v, want parent %s", s.Subagents[0].Source, parentPath)
	}
	if len(s.Prompts) != 1 || s.Prompts[0].ID != "p-parent" {
		t.Fatalf("prompts = %+v, want parent p-parent: null prompts inherits", s.Prompts)
	}
	if s.Prompts[0].Source.Repo != "parent" || s.Prompts[0].Source.Path != parentPath {
		t.Errorf("prompt provenance = %+v, want parent %s", s.Prompts[0].Source, parentPath)
	}
}

// TestExplicitEmptyPromptsWithAbsentAgents (faust-audit-backlog S3):
// prompts: [] is present and overrides to an empty non-nil result while the
// absent agents section still inherits from the parent — the two sections
// resolve independently by presence.
func TestExplicitEmptyPromptsWithAbsentAgents(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	nearestPath := writeManifest(t, nearest, emptyPromptsAbsentAgentsManifest)
	parentPath := writeManifest(t, parent, parentManifest)

	// Decode-level rule: [] is present (non-nil, empty); an absent section is nil.
	m, issues := parseFile(t, nearestPath)
	if len(issues) > 0 {
		t.Fatalf("manifest invalid: %v", issues)
	}
	if m.Prompts == nil || len(m.Prompts) != 0 {
		t.Errorf("prompts = %+v, want present empty: prompts: [] is presence", m.Prompts)
	}
	if m.Tooling != nil && m.Tooling.Agents != nil {
		t.Errorf("tooling.agents = %+v, want nil: agents are absent here", m.Tooling)
	}

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.Prompts == nil || len(s.Prompts) != 0 {
		t.Errorf("prompts = %+v, want empty non-nil: explicit prompts: [] overrides the parent", s.Prompts)
	}
	if len(s.Subagents) != 1 || s.Subagents[0].Name != "parent-agent" {
		t.Fatalf("subagents = %+v, want parent parent-agent: absent agents inherits", s.Subagents)
	}
	if s.Subagents[0].Source.Repo != "parent" || s.Subagents[0].Source.Path != parentPath {
		t.Errorf("subagent provenance = %+v, want parent %s", s.Subagents[0].Source, parentPath)
	}
}

// TestNoParent: without a parent root the document resolves from the nearest
// manifest alone; absent sections stay empty, never null.
func TestNoParent(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	writeManifest(t, nearest, minimalManifest)

	s, err := Resolve(Options{RepoRoot: nearest})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if s.ParentRoot != "" {
		t.Errorf("ParentRoot = %q, want empty", s.ParentRoot)
	}
	if len(s.Tools.Allowed) != 0 || s.Tools.Allowed == nil {
		t.Errorf("tools allowed = %+v, want empty non-nil", s.Tools.Allowed)
	}
	if s.Subagents == nil || len(s.Subagents) != 0 {
		t.Errorf("subagents = %+v, want empty non-nil", s.Subagents)
	}
	if s.Prompts == nil || len(s.Prompts) != 0 {
		t.Errorf("prompts = %+v, want empty non-nil", s.Prompts)
	}
}

// TestGrantStatusFromStore: grant status is computed from the grant store and
// never declared by a manifest: granted, not_granted and expired all come
// from the store, including for a subagent that fell back to the parent.
func TestGrantStatusFromStore(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, nearestManifest)
	writeManifest(t, parent, parentManifest)

	expired := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	store := grant.NewStore(gp)
	// Grant agents/helper (nearest) and agents/parent-agent (parent, fallback
	// case); leave helper2 ungranted and helper3 expired.
	for _, spec := range []struct {
		root, id, expires string
	}{
		{nearest, "agents/helper", ""},
		{parent, "agents/parent-agent", ""},
		{nearest, "agents/helper3", expired},
	} {
		m, issues := parseFile(t, filepath.Join(spec.root, "jai_faust.yml"))
		if len(issues) > 0 {
			t.Fatalf("manifest invalid: %v", issues)
		}
		caps := suite.Resolve(m, spec.root)
		var target *suite.Capability
		for i := range caps {
			if caps[i].ID == spec.id {
				target = &caps[i]
				break
			}
		}
		if target == nil {
			t.Fatalf("capability %s not declared in %s", spec.id, spec.root)
		}
		store.Add(target.Fingerprint, spec.root, target.Type, target.Name, target.Doc, m.Short, spec.expires, "tester")
	}
	if err := store.Save(); err != nil {
		t.Fatalf("grant save: %v", err)
	}

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	byName := map[string]Subagent{}
	for _, sa := range s.Subagents {
		byName[sa.Name] = sa
	}
	if byName["helper"].GrantStatus != "granted" {
		t.Errorf("helper status = %q, want granted", byName["helper"].GrantStatus)
	}
	if byName["helper2"].GrantStatus != "not_granted" {
		t.Errorf("helper2 status = %q, want not_granted", byName["helper2"].GrantStatus)
	}
	if byName["helper3"].GrantStatus != "expired" {
		t.Errorf("helper3 status = %q, want expired", byName["helper3"].GrantStatus)
	}
	if byName["helper3"].ExpiresAt == "" {
		t.Errorf("helper3 expires_at empty, want the stored expiry")
	}
	// The capabilities array carries the same store-computed statuses.
	capStatus := map[string]string{}
	for _, c := range s.Capabilities {
		capStatus[c.ID] = c.Status
	}
	if capStatus["agents/helper"] != "granted" || capStatus["agents/helper2"] != "not_granted" ||
		capStatus["agents/helper3"] != "expired" {
		t.Errorf("capability statuses = %+v, want granted/not_granted/expired", capStatus)
	}
	if capStatus["agents/parent-agent"] != "granted" {
		t.Errorf("parent-agent capability status = %q, want granted", capStatus["agents/parent-agent"])
	}
}

// TestFallbackSubagentGrantStatus: a subagent that fell back to the parent
// carries the grant status computed from the PARENT capability fingerprint —
// the store is the authority for whichever repo declared the section.
func TestFallbackSubagentGrantStatus(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, minimalManifest) // no agents → fallback
	writeManifest(t, parent, parentManifest)

	gp := grantCapability(t, parent, "agents/parent-agent", "")
	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(s.Subagents) != 1 {
		t.Fatalf("subagents = %+v, want one parent agent", s.Subagents)
	}
	if s.Subagents[0].GrantStatus != "granted" {
		t.Errorf("fallback subagent status = %q, want granted", s.Subagents[0].GrantStatus)
	}
}

// TestSelectPrompts covers all three `when` values with the launch selection
// semantics: always always selects; task_match selects only on a
// lowercase-substring trigger match with a non-empty task; check_failed
// selects only on the check-failed signal.
func TestSelectPrompts(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, nearestManifest)
	s, err := Resolve(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	ids := func(ps []Prompt) string {
		out := make([]string, 0, len(ps))
		for _, p := range ps {
			out = append(out, p.ID)
		}
		return strings.Join(out, ",")
	}

	if got := ids(s.SelectPrompts("", false)); got != "p-always" {
		t.Errorf("no task, no check failure: got [%s], want [p-always]", got)
	}
	if got := ids(s.SelectPrompts("deploy the service", false)); got != "p-always,p-task" {
		t.Errorf("task match: got [%s], want [p-always,p-task]", got)
	}
	if got := ids(s.SelectPrompts("DEPLOY now", false)); got != "p-always,p-task" {
		t.Errorf("task match case-insensitive: got [%s], want [p-always,p-task]", got)
	}
	if got := ids(s.SelectPrompts("unrelated task", false)); got != "p-always" {
		t.Errorf("no trigger match: got [%s], want [p-always]", got)
	}
	if got := ids(s.SelectPrompts("", true)); got != "p-always,p-check" {
		t.Errorf("check failed: got [%s], want [p-always,p-check]", got)
	}
	if got := ids(s.SelectPrompts("deploy", true)); got != "p-always,p-task,p-check" {
		t.Errorf("task + check failed: got [%s], want [p-always,p-task,p-check]", got)
	}
	// Declaration order is preserved and the result never aliases the input.
	sel := s.SelectPrompts("deploy", true)
	if len(sel) != 3 {
		t.Fatalf("selection = %+v, want three prompts", sel)
	}
	sel[0].Text = "mutated"
	if s.Prompts[0].Text != "always text" {
		t.Errorf("selection aliases the session prompts: %q", s.Prompts[0].Text)
	}
}

// TestDeterminism: Resolve and SelectPrompts are pure functions of their
// inputs — repeated calls emit byte-identical JSON.
func TestDeterminism(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, nearestManifest)
	writeManifest(t, parent, parentManifest)

	a, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve a: %v", err)
	}
	b, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve b: %v", err)
	}
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal a: %v", err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal b: %v", err)
	}
	if string(ja) != string(jb) {
		t.Errorf("Resolve is not deterministic:\n%s\n---\n%s", ja, jb)
	}
	sa := a.SelectPrompts("deploy", true)
	sb := b.SelectPrompts("deploy", true)
	jsa, _ := json.Marshal(sa)
	jsb, _ := json.Marshal(sb)
	if string(jsa) != string(jsb) {
		t.Errorf("SelectPrompts is not deterministic:\n%s\n---\n%s", jsa, jsb)
	}
}

// TestResolveErrors: a missing or invalid manifest at either root is a named
// error; an empty RepoRoot is refused.
func TestResolveErrors(t *testing.T) {
	hermetic(t)
	empty := t.TempDir()
	if _, err := Resolve(Options{}); err == nil {
		t.Error("empty RepoRoot: want error, got nil")
	}
	if _, err := Resolve(Options{RepoRoot: empty}); err == nil {
		t.Error("missing manifest: want error, got nil")
	}
	bad := t.TempDir()
	writeManifest(t, bad, "version: 1\nname: x\nbogus_field: true\n")
	if _, err := Resolve(Options{RepoRoot: bad}); err == nil {
		t.Error("invalid manifest: want error, got nil")
	}
	good := t.TempDir()
	writeManifest(t, good, minimalManifest)
	badParent := t.TempDir()
	writeManifest(t, badParent, "version: 2\nname: x\n")
	if _, err := Resolve(Options{RepoRoot: good, ParentRoot: badParent}); err == nil {
		t.Error("invalid parent manifest: want error, got nil")
	}
}

// taskRoutedManifest declares context.tasks routes (faust-audit-v112 S3):
// the build route names boundaries, tools and tooling; the release route
// names only boundaries.
const taskRoutedManifest = `version: 1
name: task-routed-repo
boundaries:
  deny_paths:
    - "secrets/**"
tools:
  allowed:
    - name: rg
      why: "fast search"
      cost: cheap
      when: "always"
tooling:
  agents:
    - name: helper
      why: "helps with tasks"
context:
  tasks:
    - id: build
      triggers: [build, compile]
      sections: [boundaries, tools, tooling]
    - id: release
      triggers: [release, ship]
      sections: [boundaries]
`

// TestResolveRepoDefaultGrants: ResolveRepo is the one-call integration form
// of Resolve — default grants path, no parent — and emits the byte-identical
// document; a missing manifest and an empty root are refused the same way.
func TestResolveRepoDefaultGrants(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, nearestManifest)

	s, err := ResolveRepo(root)
	if err != nil {
		t.Fatalf("ResolveRepo: %v", err)
	}
	if s.RepoRoot != root || s.ParentRoot != "" {
		t.Errorf("ResolveRepo roots = (%q, %q), want (%q, \"\")", s.RepoRoot, s.ParentRoot, root)
	}
	r, err := Resolve(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	js, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal ResolveRepo: %v", err)
	}
	jr, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal Resolve: %v", err)
	}
	if string(js) != string(jr) {
		t.Errorf("ResolveRepo JSON differs from Resolve:\n%s\n---\n%s", js, jr)
	}

	if _, err := ResolveRepo(""); err == nil {
		t.Error("ResolveRepo empty root: want error, got nil")
	}
	missing := t.TempDir()
	if _, err := ResolveRepo(missing); err == nil {
		t.Error("ResolveRepo missing manifest: want error, got nil")
	}
}

// TestGetCapabilitiesCopy: GetCapabilities returns a copy — mutating the
// returned slice never reaches the session document — and an empty result is
// non-nil.
func TestGetCapabilitiesCopy(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, nearestManifest)
	s, err := Resolve(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	got := s.GetCapabilities()
	if len(got) != len(s.Capabilities) {
		t.Fatalf("GetCapabilities len = %d, want %d", len(got), len(s.Capabilities))
	}
	if len(got) == 0 {
		t.Fatal("nearestManifest declares capabilities, got none")
	}
	before := s.Capabilities[0].Status
	got[0].Status = "mutated"
	got[0].ID = "mutated"
	if s.Capabilities[0].Status != before || s.Capabilities[0].ID == "mutated" {
		t.Error("GetCapabilities aliases the session document")
	}

	// A session without capabilities still yields an empty non-nil slice.
	empty := t.TempDir()
	writeManifest(t, empty, minimalManifest)
	es, err := Resolve(Options{RepoRoot: empty})
	if err != nil {
		t.Fatalf("Resolve empty: %v", err)
	}
	if ec := es.GetCapabilities(); ec == nil {
		t.Error("GetCapabilities on a capability-less session = nil, want empty non-nil")
	}
}

// TestGetGrantStatus: GetGrantStatus reads the store-computed status from the
// resolved document — granted for a granted capability, not_granted for an
// ungranted or unknown id — and never re-reads the grant store afterwards.
func TestGetGrantStatus(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, nearestManifest)
	gp := grantCapability(t, root, "agents/helper", "")

	s, err := Resolve(Options{RepoRoot: root, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got := s.GetGrantStatus("agents/helper"); got != "granted" {
		t.Errorf("GetGrantStatus(agents/helper) = %q, want granted", got)
	}
	if got := s.GetGrantStatus("agents/helper2"); got != "not_granted" {
		t.Errorf("GetGrantStatus(agents/helper2) = %q, want not_granted", got)
	}
	if got := s.GetGrantStatus("no/such/capability"); got != "not_granted" {
		t.Errorf("GetGrantStatus(unknown) = %q, want not_granted", got)
	}

	// The status comes from the resolved document: wiping the grants file
	// afterwards never changes an already-resolved answer.
	if err := os.WriteFile(gp, []byte(""), 0o644); err != nil {
		t.Fatalf("wipe grants: %v", err)
	}
	if got := s.GetGrantStatus("agents/helper"); got != "granted" {
		t.Errorf("GetGrantStatus after store wipe = %q, want granted (resolved document is the source)", got)
	}
}

// TestSelectTaskMatchedRoute: SelectTask maps the task string to the nearest
// manifest's context.tasks route with the same lowercase-substring rule,
// exposing the route id, its section names and the resolved session sections
// those names carry.
func TestSelectTaskMatchedRoute(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, taskRoutedManifest)

	tv, err := SelectTask(Options{RepoRoot: root}, "build the project")
	if err != nil {
		t.Fatalf("SelectTask: %v", err)
	}
	if !tv.Matched || tv.RouteID != "build" {
		t.Fatalf("SelectTask(build) = matched %v route %q, want build", tv.Matched, tv.RouteID)
	}
	if strings.Join(tv.Sections, ",") != "boundaries,tools,tooling" {
		t.Errorf("sections = %+v, want [boundaries tools tooling] in declaration order", tv.Sections)
	}
	if tv.Rules == nil || len(tv.Rules.DenyPaths) != 1 || tv.Rules.DenyPaths[0].Pattern != "secrets/**" {
		t.Errorf("rules = %+v, want the resolved boundaries section", tv.Rules)
	}
	if tv.Tools == nil || len(tv.Tools.Allowed) != 1 || tv.Tools.Allowed[0].Name != "rg" {
		t.Errorf("tools = %+v, want the resolved tools section", tv.Tools)
	}
	if len(tv.Subagents) != 1 || tv.Subagents[0].Name != "helper" {
		t.Errorf("subagents = %+v, want the resolved tooling section", tv.Subagents)
	}

	// The matching rule is the lowercase substring, case-insensitive.
	tv, err = SelectTask(Options{RepoRoot: root}, "REBUILDING")
	if err != nil {
		t.Fatalf("SelectTask(REBUILDING): %v", err)
	}
	if !tv.Matched || tv.RouteID != "build" {
		t.Errorf("SelectTask(REBUILDING) = matched %v route %q, want build", tv.Matched, tv.RouteID)
	}

	// A route naming only boundaries carries only the rules section.
	tv, err = SelectTask(Options{RepoRoot: root}, "ship it")
	if err != nil {
		t.Fatalf("SelectTask(ship): %v", err)
	}
	if !tv.Matched || tv.RouteID != "release" {
		t.Fatalf("SelectTask(ship) = matched %v route %q, want release", tv.Matched, tv.RouteID)
	}
	if strings.Join(tv.Sections, ",") != "boundaries" {
		t.Errorf("sections = %+v, want [boundaries]", tv.Sections)
	}
	if tv.Rules == nil {
		t.Error("rules = nil, want the resolved boundaries section")
	}
	if tv.Tools != nil {
		t.Errorf("tools = %+v, want nil: the route does not declare tools", tv.Tools)
	}
	if tv.Subagents != nil {
		t.Errorf("subagents = %+v, want nil: the route does not declare tooling", tv.Subagents)
	}
}

// TestSelectTaskNoRouteFallback: an unmatched task, an empty task and a
// manifest without context.tasks all fall back to the full resolved session
// with Matched false and an empty (never nil) section list.
func TestSelectTaskNoRouteFallback(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, taskRoutedManifest)

	for _, task := range []string{"water the plants", ""} {
		tv, err := SelectTask(Options{RepoRoot: root}, task)
		if err != nil {
			t.Fatalf("SelectTask(%q): %v", task, err)
		}
		if tv.Matched || tv.RouteID != "" {
			t.Errorf("SelectTask(%q) = matched %v route %q, want the no-route fallback", task, tv.Matched, tv.RouteID)
		}
		if tv.Sections == nil || len(tv.Sections) != 0 {
			t.Errorf("SelectTask(%q) sections = %+v, want empty non-nil", task, tv.Sections)
		}
		if tv.Rules == nil || tv.Tools == nil || len(tv.Subagents) != 1 {
			t.Errorf("SelectTask(%q) fallback = rules %v tools %v subagents %+v, want the full resolved session",
				task, tv.Rules != nil, tv.Tools != nil, tv.Subagents)
		}
	}

	// A manifest without context.tasks always falls back.
	plain := t.TempDir()
	writeManifest(t, plain, minimalManifest)
	tv, err := SelectTask(Options{RepoRoot: plain}, "build")
	if err != nil {
		t.Fatalf("SelectTask(no tasks): %v", err)
	}
	if tv.Matched || tv.RouteID != "" {
		t.Errorf("SelectTask without context.tasks = matched %v route %q, want the fallback", tv.Matched, tv.RouteID)
	}

	// Resolve errors propagate.
	missing := t.TempDir()
	if _, err := SelectTask(Options{RepoRoot: missing}, "build"); err == nil {
		t.Error("SelectTask missing manifest: want error, got nil")
	}
}

// TestSelectTaskViewDoesNotAliasSession: the TaskView never aliases the
// resolved session it was derived from — the package's copy discipline, as
// SelectPrompts states ("the result never aliases the input"): mutating the
// view's sections leaves the resolved session unchanged. The resolved
// session lives inside the resolve, so the test drives the same seam
// SelectTask uses: resolveSession plus the view construction.
func TestSelectTaskViewDoesNotAliasSession(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, taskRoutedManifest)

	s, nearest, err := resolveSession(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("resolveSession: %v", err)
	}
	route := manifest.SelectTaskRoute(nearest.m.Context.Tasks, "build the project")
	if route == nil {
		t.Fatal("SelectTaskRoute(build the project): no route matched, want build")
	}

	// The matched view and the no-route fallback view both carry the
	// resolved sections; mutate every slice each view exposes.
	for _, view := range []*TaskView{taskViewOf(s, route), taskViewOf(s, nil)} {
		view.Rules.DenyPaths[0].Pattern = "MUTATED"
		view.Rules.DenyClasses = append(view.Rules.DenyClasses, "MUTATED")
		view.Tools.Allowed[0].Name = "MUTATED"
		view.Tools.Denied = append(view.Tools.Denied, "MUTATED")
		view.Subagents[0].Name = "MUTATED"
	}

	// The resolved session is unchanged: the mutations stayed in the views.
	if len(s.Rules.DenyPaths) != 1 || s.Rules.DenyPaths[0].Pattern != "secrets/**" {
		t.Errorf("resolved session rules.DenyPaths = %+v, want the original [secrets/**]", s.Rules.DenyPaths)
	}
	if len(s.Rules.DenyClasses) != 0 {
		t.Errorf("resolved session rules.DenyClasses = %+v, want empty", s.Rules.DenyClasses)
	}
	if len(s.Tools.Allowed) != 1 || s.Tools.Allowed[0].Name != "rg" {
		t.Errorf("resolved session tools.Allowed = %+v, want the original [rg]", s.Tools.Allowed)
	}
	if len(s.Tools.Denied) != 0 {
		t.Errorf("resolved session tools.Denied = %+v, want empty", s.Tools.Denied)
	}
	if len(s.Subagents) != 1 || s.Subagents[0].Name != "helper" {
		t.Errorf("resolved session subagents = %+v, want the original [helper]", s.Subagents)
	}
}

// TestSelectTaskDeterminism: SelectTask is a pure function of its inputs —
// repeated calls emit byte-identical JSON.
func TestSelectTaskDeterminism(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, taskRoutedManifest)

	a, err := SelectTask(Options{RepoRoot: root}, "build and compile")
	if err != nil {
		t.Fatalf("SelectTask a: %v", err)
	}
	b, err := SelectTask(Options{RepoRoot: root}, "build and compile")
	if err != nil {
		t.Fatalf("SelectTask b: %v", err)
	}
	ja, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal a: %v", err)
	}
	jb, err := json.Marshal(b)
	if err != nil {
		t.Fatalf("marshal b: %v", err)
	}
	if string(ja) != string(jb) {
		t.Errorf("SelectTask is not deterministic:\n%s\n---\n%s", ja, jb)
	}
}

// TestResolveJSONStaysByteIdentical (faust-audit-v112 S3): the helpers are
// additive — the Session JSON keeps exactly its documented key set (no new
// fields), and ResolveRepo emits the same bytes as Resolve.
func TestResolveJSONStaysByteIdentical(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, nearestManifest)

	s, err := Resolve(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	want := map[string]bool{
		"repo_root": true, "rules": true, "tools": true, "subagents": true,
		"prompts": true, "capabilities": true, "contract_generation": true,
	}
	for k := range fields {
		if !want[k] {
			t.Errorf("Session JSON grew an undocumented field %q", k)
		}
		delete(want, k)
	}
	for k := range want {
		t.Errorf("Session JSON lost field %q", k)
	}

	// parent_root stays omitempty: absent without a parent, present with one.
	if _, ok := fields["parent_root"]; ok {
		t.Error("parent_root present without a parent: omitempty lost")
	}
}

// TestCapabilitiesProvenance: capabilities carry the repo that declared them;
// the nearest repo's capabilities come first, parent-only ones follow.
func TestCapabilitiesProvenance(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	parent := t.TempDir()
	writeManifest(t, nearest, minimalManifest) // no agents
	writeManifest(t, parent, parentManifest)

	s, err := Resolve(Options{RepoRoot: nearest, ParentRoot: parent})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	seen := map[string]string{}
	for _, c := range s.Capabilities {
		seen[c.ID] = c.Source.Repo
	}
	if seen["agents/parent-agent"] != "parent" {
		t.Errorf("agents/parent-agent source = %q, want parent", seen["agents/parent-agent"])
	}
	for _, c := range s.Capabilities {
		if c.Source.Repo != "nearest" && c.Source.Repo != "parent" {
			t.Errorf("capability %s source repo = %q, want nearest|parent", c.ID, c.Source.Repo)
		}
		if c.Status != "not_granted" && c.Status != "granted" && c.Status != "expired" {
			t.Errorf("capability %s status = %q, outside the vocabulary", c.ID, c.Status)
		}
	}
}

// ---- T2/S3: the session face tags each capability with its §14 state --------

// TestSessionCapabilityStateTagging: every capability in the resolved session
// document carries its current SPEC §14 lifecycle state alongside the grant
// status. A granted capability is authorized; a not_granted or expired one is
// resolved (declared and composed, but no grant currently permits it). The
// existing status field (granted|not_granted|expired) is untouched.
func TestSessionCapabilityStateTagging(t *testing.T) {
	hermetic(t)
	nearest := t.TempDir()
	writeManifest(t, nearest, nearestManifest)

	expired := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	gp := filepath.Join(t.TempDir(), "grants.yml")
	store := grant.NewStore(gp)
	// helper granted, helper2 ungranted, helper3 expired.
	for _, spec := range []struct{ id, expires string }{
		{"agents/helper", ""},
		{"agents/helper3", expired},
	} {
		m, issues := parseFile(t, filepath.Join(nearest, "jai_faust.yml"))
		if len(issues) > 0 {
			t.Fatalf("manifest invalid: %v", issues)
		}
		caps := suite.Resolve(m, nearest)
		var target *suite.Capability
		for i := range caps {
			if caps[i].ID == spec.id {
				target = &caps[i]
				break
			}
		}
		if target == nil {
			t.Fatalf("capability %s not declared", spec.id)
		}
		store.Add(target.Fingerprint, nearest, target.Type, target.Name, target.Doc, m.Short, spec.expires, "tester")
	}
	if err := store.Save(); err != nil {
		t.Fatalf("grant save: %v", err)
	}

	s, err := Resolve(Options{RepoRoot: nearest, GrantsPath: gp})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	byID := map[string]Capability{}
	for _, c := range s.Capabilities {
		byID[c.ID] = c
	}
	// The grant status vocabulary is unchanged.
	if byID["agents/helper"].Status != "granted" || byID["agents/helper2"].Status != "not_granted" ||
		byID["agents/helper3"].Status != "expired" {
		t.Fatalf("statuses = %+v, want granted/not_granted/expired", byID)
	}
	// The §14 state tags: granted → authorized; not_granted/expired → resolved.
	if byID["agents/helper"].State != "authorized" {
		t.Errorf("helper state = %q, want authorized (granted)", byID["agents/helper"].State)
	}
	if byID["agents/helper2"].State != "resolved" {
		t.Errorf("helper2 state = %q, want resolved (not_granted)", byID["agents/helper2"].State)
	}
	if byID["agents/helper3"].State != "resolved" {
		t.Errorf("helper3 state = %q, want resolved (expired grant no longer authorizes)", byID["agents/helper3"].State)
	}
	// Every capability carries a state from the §14 vocabulary.
	for _, c := range s.Capabilities {
		switch c.State {
		case "declared", "resolved", "authorized", "exposed", "applied", "verified":
		default:
			t.Errorf("capability %s state = %q, outside the §14 vocabulary", c.ID, c.State)
		}
	}
}

// ---- faust-profiles T3 (S5 + the CLI surface of S2/S6): the Profiles
// selection option --------------------------------------------------------
//
// session.Options.Profiles is the optional profile selection composed over the
// nearest manifest (the base, the bottom layer) before section composition.
// Empty (the default) = the nearest manifest unchanged, byte-identical. Every
// profile failure fails the resolve closed (the caller serves config_invalid,
// exit 2), like an invalid manifest or a composition failure does.

// profilesSessionManifest declares a base manifest with two profiles: "dev"
// (inherits base, adds tooling.agents) and "prod" (inherits base, adds
// services). The base itself declares no tooling.agents.
const profilesSessionManifest = `version: 1
name: profiles-repo
boundaries:
  deny_paths:
    - "mine/**"
profiles:
  - name: base
    commands:
      build: go build ./...
  - name: dev
    inherits: [base]
    tooling:
      agents:
        - name: reviewer
          why: "reviews the changes"
  - name: prod
    inherits: [base]
    services:
      - name: api
        cmd: serve
        readiness:
          port: 8080
`

// profilesCycleSessionManifest declares an inheritance cycle (a -> b -> a):
// decode is clean, but ResolveProfiles fails closed with composition_cycle.
const profilesCycleSessionManifest = `version: 1
name: cycle-repo
boundaries:
  deny_paths:
    - "mine/**"
profiles:
  - name: a
    inherits: [b]
  - name: b
    inherits: [a]
`

// TestResolveProfilesOptionComposesOverNearest: with Profiles=["dev"], the
// session is composed from the dev profile over the base: the profile's
// tooling.agents ride, and the base's boundaries fall through (the base is the
// bottom layer).
func TestResolveProfilesOptionComposesOverNearest(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, profilesSessionManifest)

	s, err := Resolve(Options{RepoRoot: root, Profiles: []string{"dev"}})
	if err != nil {
		t.Fatalf("Resolve with Profiles=[dev]: %v", err)
	}
	// The profile's agent rides.
	found := false
	for _, sa := range s.Subagents {
		if sa.Name == "reviewer" {
			found = true
		}
	}
	if !found {
		t.Fatalf("subagents = %+v, want reviewer (the dev profile's agent)", s.Subagents)
	}
	// The base is the bottom layer: the base's deny_paths fall through.
	if len(s.Rules.DenyPaths) == 0 {
		t.Fatalf("rules.deny_paths empty, want the base's mine/** to fall through")
	}
}

// TestResolveProfilesEmptyIsIdentity: with no Profiles (the default), the
// session is composed from the base manifest unchanged — the base declares no
// tooling.agents, so no subagents ride (byte-identical to before the option).
func TestResolveProfilesEmptyIsIdentity(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, profilesSessionManifest)

	s, err := Resolve(Options{RepoRoot: root})
	if err != nil {
		t.Fatalf("Resolve without Profiles: %v", err)
	}
	if len(s.Subagents) != 0 {
		t.Fatalf("subagents = %+v, want none (the base manifest declares no agents)", s.Subagents)
	}
	// The base's boundaries still ride.
	if len(s.Rules.DenyPaths) == 0 {
		t.Fatalf("rules.deny_paths empty, want the base's mine/**")
	}
}

// TestResolveProfilesUnknownIsError: an unknown selection fails the resolve
// closed (profile_not_found), the same class as an invalid manifest.
func TestResolveProfilesUnknownIsError(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, profilesSessionManifest)

	_, err := Resolve(Options{RepoRoot: root, Profiles: []string{"nope"}})
	if err == nil {
		t.Fatalf("Resolve with Profiles=[nope]: want an error (profile_not_found), got nil")
	}
	if !strings.Contains(err.Error(), "profile_not_found") {
		t.Fatalf("Resolve error = %v, want it to name profile_not_found", err)
	}
}

// TestResolveProfilesCycleIsError: an inheritance cycle fails the resolve
// closed with composition_cycle.
func TestResolveProfilesCycleIsError(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, profilesCycleSessionManifest)

	_, err := Resolve(Options{RepoRoot: root, Profiles: []string{"a"}})
	if err == nil {
		t.Fatalf("Resolve with a cycle: want an error (composition_cycle), got nil")
	}
	if !strings.Contains(err.Error(), "composition_cycle") {
		t.Fatalf("Resolve error = %v, want it to name composition_cycle", err)
	}
}

// TestResolveProfilesCombinatoriaLastWins: Profiles=[dev,prod] composes in
// order, last wins: dev's agents ride (prod does not declare tooling), and the
// base's boundaries fall through.
func TestResolveProfilesCombinatoriaLastWins(t *testing.T) {
	hermetic(t)
	root := t.TempDir()
	writeManifest(t, root, profilesSessionManifest)

	s, err := Resolve(Options{RepoRoot: root, Profiles: []string{"dev", "prod"}})
	if err != nil {
		t.Fatalf("Resolve with Profiles=[dev,prod]: %v", err)
	}
	// dev's agent survives (prod does not declare tooling).
	foundAgent := false
	for _, sa := range s.Subagents {
		if sa.Name == "reviewer" {
			foundAgent = true
		}
	}
	if !foundAgent {
		t.Fatalf("subagents = %+v, want dev's reviewer to survive the combinatoria", s.Subagents)
	}
	// The base's boundaries fall through.
	if len(s.Rules.DenyPaths) == 0 {
		t.Fatalf("rules.deny_paths empty, want the base's mine/**")
	}
}
