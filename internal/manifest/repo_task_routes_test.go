package manifest

// Pins this repository's own context.tasks routes (faust-ontology-fixes T2,
// S2.1-S2.3): jai_faust.yml must declare 3-5 routes over the repo's real task
// vocabulary, each with an id, non-empty lowercase triggers, sections from the
// declared vocabulary and a budget at or above the floor, and each example
// task phrase must select its intended route. The existing context.docs entry
// stays declared. Manifest-only: this test reads the committed jai_faust.yml and
// the selector; it changes no code path.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadRepoManifest(t *testing.T) *Manifest {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "jai_faust.yml"))
	if err != nil {
		t.Fatalf("read the repository's own jai_faust.yml: %v", err)
	}
	m, issues := Parse(data)
	if len(issues) != 0 {
		t.Fatalf("the repository's jai_faust.yml must validate cleanly: %+v", issues)
	}
	return m
}

func TestRepoTaskRoutesShape(t *testing.T) {
	m := loadRepoManifest(t)
	if m.Context == nil {
		t.Fatal("context section absent")
	}
	// context.docs is pinned to the tracked paths only: docs/ and the root
	// AGENTS.md are local scaffolding, untracked by design.
	wantDocs := []string{"README.md"}
	if strings.Join(m.Context.Docs, ",") != strings.Join(wantDocs, ",") {
		t.Fatalf("context.docs changed: %v", m.Context.Docs)
	}
	tasks := m.Context.Tasks
	if len(tasks) < 3 || len(tasks) > 5 {
		t.Fatalf("expected 3-5 context.tasks routes, got %d", len(tasks))
	}
	seen := map[string]bool{}
	for i, task := range tasks {
		where := i
		if task.ID == "" {
			t.Fatalf("route %d: id is required", where)
		}
		if seen[task.ID] {
			t.Fatalf("route %d: duplicate id %q", where, task.ID)
		}
		seen[task.ID] = true
		if len(task.Triggers) == 0 {
			t.Fatalf("route %q: triggers are required", task.ID)
		}
		for _, tr := range task.Triggers {
			if tr == "" {
				t.Fatalf("route %q: empty trigger", task.ID)
			}
			if tr != strings.ToLower(tr) {
				t.Fatalf("route %q: trigger %q must be lowercase", task.ID, tr)
			}
		}
		if len(task.Sections) == 0 {
			t.Fatalf("route %q: sections are required", task.ID)
		}
		for _, s := range task.Sections {
			if !knownContextSection(m, s) {
				t.Fatalf("route %q: section %q is not a declared contract section", task.ID, s)
			}
		}
		if task.BudgetTokens == nil {
			t.Fatalf("route %q: budget_tokens is required by this repo's declaration", task.ID)
		}
		if *task.BudgetTokens < ContextTaskBudgetFloor {
			t.Fatalf("route %q: budget %d below the floor %d", task.ID, *task.BudgetTokens, ContextTaskBudgetFloor)
		}
	}
}

// TestRepoTaskRouteSelection pins one realistic example phrase per route: the
// selector must answer with that route's id (most trigger hits, ties by
// declaration order).
func TestRepoTaskRouteSelection(t *testing.T) {
	m := loadRepoManifest(t)
	cases := []struct {
		phrase string
		route  string
	}{
		{"change a guard rule for the deny class tier", "guard-rules"},
		{"add a new CLI subcommand for receipts", "cli-surface"},
		{"update the SPEC documentation for show --task", "docs-spec"},
		{"run a bench measurement flow for cold-build-test", "bench-measurement"},
	}
	for _, tc := range cases {
		r := SelectTaskRoute(m.Context.Tasks, tc.phrase)
		if r == nil {
			t.Fatalf("phrase %q matched no route", tc.phrase)
		}
		if r.ID != tc.route {
			t.Fatalf("phrase %q selected %q, want %q", tc.phrase, r.ID, tc.route)
		}
	}
}
