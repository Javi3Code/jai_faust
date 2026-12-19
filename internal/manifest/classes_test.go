package manifest

// Boundary class tests (T5 of the agent-toolbox batch, S1-S3): the
// declarative boundary classes expand to their documented path sets,
// deny_classes and protected_paths decode strictly (unknown class ids are
// named violations), and a manifest without the new fields encodes exactly
// as before (additive-only, S3).

import (
	"reflect"
	"strings"
	"testing"
)

// ---- the documented class set and its expansion -----------------------------

func TestBoundaryClassDocumentedSet(t *testing.T) {
	want := []string{"git_hooks", "ci_workflows", "lifecycle_scripts", "shell_startup", "agent_config"}
	if !reflect.DeepEqual(BoundaryClassOrder, want) {
		t.Fatalf("BoundaryClassOrder = %v, want %v", BoundaryClassOrder, want)
	}
	for _, id := range want {
		globs := BoundaryClassGlobs(id)
		if len(globs) == 0 {
			t.Errorf("class %q must expand to a non-empty glob set", id)
		}
		if !IsBoundaryClass(id) {
			t.Errorf("IsBoundaryClass(%q) = false, want true", id)
		}
	}
	if IsBoundaryClass("bogus_class") {
		t.Error("IsBoundaryClass(bogus_class) = true, want false")
	}
}

func TestBoundaryClassSamplePaths(t *testing.T) {
	cases := []struct {
		id    string
		path  string
		match bool
	}{
		// git_hooks: .git/hooks/**
		{"git_hooks", ".git/hooks/pre-commit", true},
		{"git_hooks", ".git/hooks/sub/hook", true},
		{"git_hooks", ".git/config", false},
		{"git_hooks", "hooks/pre-commit", false},
		// ci_workflows: .github/workflows/**, .gitlab-ci.yml, .circleci/**, azure-pipelines.yml
		{"ci_workflows", ".github/workflows/ci.yml", true},
		{"ci_workflows", ".github/workflows/deploy/prod.yml", true},
		{"ci_workflows", ".gitlab-ci.yml", true},
		{"ci_workflows", ".circleci/config.yml", true},
		{"ci_workflows", "azure-pipelines.yml", true},
		{"ci_workflows", ".github/CODEOWNERS", false},
		{"ci_workflows", "ci_workflows/x", false},
		// lifecycle_scripts: Makefile, Taskfile*, justfile, *.mk
		{"lifecycle_scripts", "Makefile", true},
		{"lifecycle_scripts", "Taskfile.yml", true},
		{"lifecycle_scripts", "Taskfile.yaml", true},
		{"lifecycle_scripts", "justfile", true},
		{"lifecycle_scripts", "build.mk", true},
		{"lifecycle_scripts", "src/main.go", false},
		{"lifecycle_scripts", "sub/Makefile", false},
		// shell_startup: .envrc, .bashrc, .zshrc, .profile, .config/fish/**
		{"shell_startup", ".envrc", true},
		{"shell_startup", ".bashrc", true},
		{"shell_startup", ".zshrc", true},
		{"shell_startup", ".profile", true},
		{"shell_startup", ".config/fish/config.fish", true},
		{"shell_startup", ".config/fish/functions/x.fish", true},
		{"shell_startup", "envrc", false},
		// agent_config: .claude/**, .cursor/**, .agents/**, AGENTS.md, CLAUDE.md, jai_faust.yml
		{"agent_config", ".claude/settings.json", true},
		{"agent_config", ".cursor/rules.md", true},
		{"agent_config", ".agents/skills/x/SKILL.md", true},
		{"agent_config", "AGENTS.md", true},
		{"agent_config", "CLAUDE.md", true},
		{"agent_config", "jai_faust.yml", true},
		{"agent_config", "agents.md", false},
	}
	for _, tc := range cases {
		globs := BoundaryClassGlobs(tc.id)
		matched := false
		for _, g := range globs {
			if MatchPathGlob(g, tc.path) {
				matched = true
				break
			}
		}
		if matched != tc.match {
			t.Errorf("class %q against %q: matched = %v, want %v (globs: %v)", tc.id, tc.path, matched, tc.match, globs)
		}
	}
}

// ---- deny_classes decode ------------------------------------------------------

func TestParseBoundariesDenyClassesValid(t *testing.T) {
	data := boundariesBase + `boundaries:
  deny_classes:
    - git_hooks
    - ci_workflows
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v, want none", issues)
	}
	if m.Boundaries == nil || !reflect.DeepEqual(m.Boundaries.DenyClasses, []string{"git_hooks", "ci_workflows"}) {
		t.Fatalf("DenyClasses = %v, want [git_hooks ci_workflows]", m.Boundaries)
	}
}

func TestParseBoundariesDenyClassesUnknown(t *testing.T) {
	data := boundariesBase + "boundaries:\n  deny_classes:\n    - bogus_class\n"
	_, issues := Parse([]byte(data))
	found := false
	for _, iss := range issues {
		if iss.Code == "unknown_class" && iss.Field == "boundaries.deny_classes[0]" &&
			strings.Contains(iss.Message, "bogus_class") {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %+v, want an unknown_class issue naming the id", issues)
	}
}

func TestParseBoundariesDenyClassesNonString(t *testing.T) {
	data := boundariesBase + "boundaries:\n  deny_classes:\n    - 1\n"
	_, issues := Parse([]byte(data))
	found := false
	for _, iss := range issues {
		if iss.Code == "decode_error" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %+v, want a decode_error for a non-string class id", issues)
	}
}

// ---- protected_paths decode ---------------------------------------------------

func TestParseBoundariesProtectedPaths(t *testing.T) {
	data := boundariesBase + `boundaries:
  protected_paths:
    - "generated/**"
    - pattern: "vendored/**"
      why: "vendored code is refreshed by the vendor pipeline only"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v, want none", issues)
	}
	if !reflect.DeepEqual(m.Boundaries.ProtectedPaths, []string{"generated/**", "vendored/**"}) {
		t.Fatalf("ProtectedPaths = %v", m.Boundaries.ProtectedPaths)
	}
	if m.Boundaries.ProtectedPathWhys["vendored/**"] != "vendored code is refreshed by the vendor pipeline only" {
		t.Fatalf("ProtectedPathWhys = %v", m.Boundaries.ProtectedPathWhys)
	}
}

// ---- encoding: additive-only (S3) ----------------------------------------------

func TestEncodeBoundariesClassesRoundTrip(t *testing.T) {
	data := boundariesBase + `boundaries:
  deny_paths:
    - "secrets/**"
  deny_classes:
    - ci_workflows
  protected_paths:
    - pattern: "generated/**"
      why: "generated files are rewritten by the generator only"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v, want none", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "- ci_workflows") {
		t.Errorf("deny_classes must encode as bare strings, got:\n%s", s)
	}
	if !strings.Contains(s, "pattern: generated/**") || !strings.Contains(s, "why: generated files are rewritten by the generator only") {
		t.Errorf("protected_paths must encode in the object form when it carries a why, got:\n%s", s)
	}
	m2, issues2 := Parse(out)
	if len(issues2) != 0 {
		t.Fatalf("re-Parse issues = %+v", issues2)
	}
	if !reflect.DeepEqual(m2.Boundaries.DenyClasses, m.Boundaries.DenyClasses) ||
		!reflect.DeepEqual(m2.Boundaries.ProtectedPaths, m.Boundaries.ProtectedPaths) ||
		m2.Boundaries.ProtectedPathWhys["generated/**"] != "generated files are rewritten by the generator only" {
		t.Fatalf("round-trip lost the new boundary fields: %+v", m2.Boundaries)
	}
}

func TestEncodeBoundariesWithoutClassesUnchanged(t *testing.T) {
	// A manifest with no classes and no protected paths must encode exactly
	// as before the new fields existed: no deny_classes, no protected_paths.
	data := boundariesBase + `boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "git push --force"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v, want none", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s := string(out)
	if strings.Contains(s, "deny_classes") || strings.Contains(s, "protected_paths") {
		t.Errorf("a manifest without classes must not gain the new keys, got:\n%s", s)
	}
}
