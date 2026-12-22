package manifest

// Task-routed context tests (T6 of the agent-toolbox batch, S4): the additive
// context.tasks section decodes strictly, validates fail-closed at decode time
// (unknown_section and friends, so every manifest reader exits 2), and the
// route selector is deterministic: most trigger hits, ties by declaration
// order, nil on no match. A manifest without context.tasks is untouched.

import (
	"strings"
	"testing"
)

const contextTasksManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
  test: go test ./...
context:
  tasks:
    - id: build
      triggers: [build, compile]
      sections: [commands.build, commands.test, services, boundaries, tooling, context, environment]
      budget_tokens: 600
`

func TestParseContextTasksDecodes(t *testing.T) {
	m, issues := Parse([]byte(contextTasksManifest))
	if len(issues) != 0 {
		t.Fatalf("valid context.tasks produced issues: %+v", issues)
	}
	if m.Context == nil || len(m.Context.Tasks) != 1 {
		t.Fatalf("context.tasks not decoded: %+v", m.Context)
	}
	task := m.Context.Tasks[0]
	if task.ID != "build" || len(task.Triggers) != 2 || len(task.Sections) != 7 {
		t.Fatalf("task fields wrong: %+v", task)
	}
	if task.BudgetTokens == nil || *task.BudgetTokens != 600 {
		t.Fatalf("budget_tokens wrong: %+v", task.BudgetTokens)
	}
}

func TestParseContextTasksUnknownSection(t *testing.T) {
	cases := []string{"bogus", "commands.nope", "commands.build.extra", "commands.", `""`}
	for _, bad := range cases {
		yaml := strings.Replace(contextTasksManifest,
			"sections: [commands.build, commands.test, services, boundaries, tooling, context, environment]",
			"sections: ["+bad+"]", 1)
		_, issues := Parse([]byte(yaml))
		found := false
		for _, iss := range issues {
			if iss.Code == "unknown_section" {
				found = true
			}
		}
		if !found {
			t.Fatalf("sections: [%s]: no unknown_section issue among %+v", bad, issues)
		}
	}
}

func TestParseContextTasksStructuralRules(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		code string
	}{
		{"empty id", `version: 1
name: demo
short: demo
purpose: p
path: "."
context:
  tasks:
    - id: ""
      triggers: [x]
      sections: [commands]
`, "missing_field"},
		{"empty triggers", `version: 1
name: demo
short: demo
purpose: p
path: "."
context:
  tasks:
    - id: a
      triggers: []
      sections: [commands]
`, "missing_field"},
		{"empty trigger entry", `version: 1
name: demo
short: demo
purpose: p
path: "."
context:
  tasks:
    - id: a
      triggers: [""]
      sections: [commands]
`, "missing_field"},
		{"empty sections", `version: 1
name: demo
short: demo
purpose: p
path: "."
context:
  tasks:
    - id: a
      triggers: [x]
      sections: []
`, "missing_field"},
		{"duplicate id", `version: 1
name: demo
short: demo
purpose: p
path: "."
context:
  tasks:
    - id: a
      triggers: [x]
      sections: [commands]
    - id: a
      triggers: [y]
      sections: [commands]
`, "task_id_dup"},
		{"budget below floor", `version: 1
name: demo
short: demo
purpose: p
path: "."
context:
  tasks:
    - id: a
      triggers: [x]
      sections: [commands]
      budget_tokens: 99
`, "invalid_budget_tokens"},
	}
	for _, tc := range cases {
		_, issues := Parse([]byte(tc.yaml))
		found := false
		for _, iss := range issues {
			if iss.Code == tc.code {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: no %s issue among %+v", tc.name, tc.code, issues)
		}
	}
}

func TestParseContextTasksBudgetBoundaries(t *testing.T) {
	// The floor value is accepted; the default constant is positive and above
	// the floor.
	yaml := strings.Replace(contextTasksManifest, "budget_tokens: 600", "budget_tokens: 100", 1)
	m, issues := Parse([]byte(yaml))
	if len(issues) != 0 {
		t.Fatalf("budget at the floor produced issues: %+v", issues)
	}
	if *m.Context.Tasks[0].BudgetTokens != 100 {
		t.Fatal("floor budget not decoded")
	}
	if ContextTaskBudgetDefault <= ContextTaskBudgetFloor || ContextTaskBudgetFloor < 1 {
		t.Fatalf("budget constants wrong: default %d floor %d", ContextTaskBudgetDefault, ContextTaskBudgetFloor)
	}
	// An absent budget decodes as nil (the default applies at use).
	yaml = strings.Replace(contextTasksManifest, "\n      budget_tokens: 600", "", 1)
	m, issues = Parse([]byte(yaml))
	if len(issues) != 0 || m.Context.Tasks[0].BudgetTokens != nil {
		t.Fatalf("absent budget: issues %+v task %+v", issues, m.Context.Tasks[0])
	}
}

func TestParseNoContextTasksUnchanged(t *testing.T) {
	// No context at all, and a context without tasks: no issues, nil Tasks.
	m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p\npath: \".\"\n"))
	if len(issues) != 0 || m.Context != nil {
		t.Fatalf("no-context manifest: issues %+v ctx %+v", issues, m.Context)
	}
	m, issues = Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p\npath: \".\"\ncontext:\n  docs:\n    - README.md\n"))
	if len(issues) != 0 || m.Context == nil || m.Context.Tasks != nil {
		t.Fatalf("context without tasks: issues %+v ctx %+v", issues, m.Context)
	}
}

func TestSelectTaskRoute(t *testing.T) {
	budget := 600
	tasks := []ContextTask{
		{ID: "first", Triggers: []string{"build", "compile"}, Sections: []string{"commands"}, BudgetTokens: &budget},
		{ID: "second", Triggers: []string{"release"}, Sections: []string{"services"}},
		{ID: "third", Triggers: []string{"build"}, Sections: []string{"boundaries"}},
	}

	// Most hits wins: build+compile hits "first" twice, "third" once.
	if r := SelectTaskRoute(tasks, "build and compile"); r == nil || r.ID != "first" {
		t.Fatalf("most-hits selection: %+v", r)
	}
	// One hit each: declaration order breaks the tie (first).
	if r := SelectTaskRoute(tasks, "build it"); r == nil || r.ID != "first" {
		t.Fatalf("tie-break by declaration order: %+v", r)
	}
	// Substring matching, case-insensitive on both sides.
	if r := SelectTaskRoute(tasks, "REBUILDING"); r == nil || r.ID != "first" {
		t.Fatalf("case-insensitive substring: %+v", r)
	}
	if r := SelectTaskRoute(tasks, "ship the release"); r == nil || r.ID != "second" {
		t.Fatalf("single-route hit: %+v", r)
	}
	// No match: nil (the caller falls back to the documented default).
	if r := SelectTaskRoute(tasks, "water the plants"); r != nil {
		t.Fatalf("no match must be nil, got %+v", r)
	}
	if r := SelectTaskRoute(nil, "build"); r != nil {
		t.Fatalf("nil tasks must be nil, got %+v", r)
	}
}

func TestEncodeContextTasksRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(contextTasksManifest))
	if len(issues) != 0 {
		t.Fatalf("parse: %+v", issues)
	}
	data, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tasks:") {
		t.Fatalf("encode dropped context.tasks:\n%s", data)
	}
	m2, issues := Parse(data)
	if len(issues) != 0 {
		t.Fatalf("round-trip issues: %+v", issues)
	}
	if len(m2.Context.Tasks) != 1 || m2.Context.Tasks[0].ID != "build" {
		t.Fatalf("round-trip lost tasks: %+v", m2.Context)
	}
	// A manifest without tasks never grows the field (omitempty).
	plain, err := Encode(&Manifest{Version: 1, Name: "demo", Short: "demo", Purpose: "p", Path: ".", Context: &Context{Docs: []string{"README.md"}}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(plain), "tasks") {
		t.Fatalf("omitempty lost:\n%s", plain)
	}
}
