package manifest

// Task-routed context (T6, S4): the routing declarations of context.tasks and
// the deterministic route selector `jai_faust show --task` consumes. Read-only and
// execution-free like the rest of the package: a route selects text, it never
// runs anything.

import (
	"fmt"
	"strings"
)

const (
	// ContextTaskBudgetDefault is the documented default budget (tokens) a
	// route renders under when it declares none — including the no-match
	// fallback, which renders the full contract under the same default.
	ContextTaskBudgetDefault = 2000
	// ContextTaskBudgetFloor is the documented minimum a declared
	// budget_tokens may take; anything below it is invalid_budget_tokens.
	// The floor exists so a budget cannot be set so small that every slice
	// truncates to noise.
	ContextTaskBudgetFloor = 100
)

// contextSectionNames are the fixed contract sections a route may declare,
// beside the commands.<key> form. The set is the documented vocabulary
// (SPEC §3.3); anything else is unknown_section, reported at decode time.
var contextSectionNames = map[string]bool{
	"commands":    true,
	"services":    true,
	"boundaries":  true,
	"tooling":     true,
	"tools":       true,
	"context":     true,
	"environment": true,
}

// knownContextSection reports whether s is a declared contract section: one
// of the fixed names, or commands.<key> where key is a command the manifest
// actually declares.
func knownContextSection(m *Manifest, s string) bool {
	if contextSectionNames[s] {
		return true
	}
	if rest, ok := strings.CutPrefix(s, "commands."); ok && rest != "" {
		_, declared := m.Commands[rest]
		return declared
	}
	return false
}

// validateContextTasks reports every structural problem of context.tasks as
// an Issue, fail-closed at decode time:
//
//   - id: required, unique across the section (missing_field / task_id_dup)
//   - triggers: required, non-empty, every entry non-empty (missing_field)
//   - sections: required, every entry a declared contract section
//     (unknown_section)
//   - budget_tokens: when declared, at least ContextTaskBudgetFloor
//     (invalid_budget_tokens)
//   - rules: when declared, every entry an existing deny_classes id
//     (unknown_class — the existing validation error, S3)
func validateContextTasks(m *Manifest) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for i := range m.Context.Tasks {
		t := &m.Context.Tasks[i]
		idField := fmt.Sprintf("context.tasks.%d.id", i)
		switch {
		case t.ID == "":
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "context.tasks[].id is required",
				Field:   idField,
			})
		case seen[t.ID]:
			issues = append(issues, Issue{
				Code:    "task_id_dup",
				Message: fmt.Sprintf("context task id %q is declared more than once", t.ID),
				Field:   idField,
			})
		default:
			seen[t.ID] = true
		}
		if len(t.Triggers) == 0 {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "context.tasks[].triggers is required",
				Field:   fmt.Sprintf("context.tasks.%d.triggers", i),
			})
		}
		for j, tr := range t.Triggers {
			if tr == "" {
				issues = append(issues, Issue{
					Code:    "missing_field",
					Message: "a trigger must not be empty",
					Field:   fmt.Sprintf("context.tasks.%d.triggers.%d", i, j),
				})
			}
		}
		if len(t.Sections) == 0 {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "context.tasks[].sections is required",
				Field:   fmt.Sprintf("context.tasks.%d.sections", i),
			})
		}
		for j, s := range t.Sections {
			if !knownContextSection(m, s) {
				issues = append(issues, Issue{
					Code:    "unknown_section",
					Message: fmt.Sprintf("context section %q is not a declared contract section: known sections are commands, commands.<key>, services, boundaries, tooling, tools, context, environment", s),
					Field:   fmt.Sprintf("context.tasks.%d.sections.%d", i, j),
				})
			}
		}
		if t.BudgetTokens != nil && *t.BudgetTokens < ContextTaskBudgetFloor {
			issues = append(issues, Issue{
				Code:    "invalid_budget_tokens",
				Message: fmt.Sprintf("budget_tokens must be at least %d", ContextTaskBudgetFloor),
				Field:   fmt.Sprintf("context.tasks.%d.budget_tokens", i),
			})
		}
		// S3 (agent contract ergonomics): a rules entry must be an existing
		// deny_classes id — the same documented set and the same validation
		// error (unknown_class, exit 2) boundaries.deny_classes uses. No new
		// exit code, no new error-code name.
		for j, rule := range t.Rules {
			if !IsBoundaryClass(rule) {
				issues = append(issues, Issue{
					Code: "unknown_class",
					Message: fmt.Sprintf("boundary class %q is not a documented class (known classes: %s)",
						rule, strings.Join(BoundaryClassOrder, ", ")),
					Field: fmt.Sprintf("context.tasks.%d.rules.%d", i, j),
				})
			}
		}
	}
	return issues
}

// SelectTaskRoute returns the route the task string matches: the one with the
// most trigger hits, ties broken by declaration order (first declared wins).
// Triggers are lowercase substrings matched against the task string — both
// sides lowercased at match time. It returns nil when no trigger hits (or no
// route is declared): the caller then falls back to the documented default,
// deterministically and non-interactively.
func SelectTaskRoute(tasks []ContextTask, task string) *ContextTask {
	route, _ := SelectTaskRouteWithMatches(tasks, task)
	return route
}

// MatchTaskRoutes returns the ids of every declared route that matches the
// task string — at least one of its triggers is a lowercase substring of the
// task — in declaration order. It returns [] (never nil) when no route
// matches or no route is declared, so an empty task or an unknown one simply
// matches nothing. The matching rule is exactly the selector's rule (one
// lowercase-substring rule, never a second opinion): MatchTaskRoutes never
// picks a winner and never changes the routing outcome — it reports which
// routes the task touches, and SelectTaskRoute still decides which one wins
// (faust-audit-round2 S2).
func MatchTaskRoutes(tasks []ContextTask, task string) []string {
	lower := strings.ToLower(task)
	ids := []string{}
	for i := range tasks {
		for _, tr := range tasks[i].Triggers {
			if strings.Contains(lower, strings.ToLower(tr)) {
				ids = append(ids, tasks[i].ID)
				break
			}
		}
	}
	return ids
}

// SelectTaskRouteWithMatches is the observing form of SelectTaskRoute
// (faust-intent-precision S2): it returns the same winning route plus the
// literal trigger strings of that route which matched the task string, in
// declaration order. The matches are recorded inside the SAME selection pass
// that picks the winner — one matching rule, one hit count, one winner — so
// the observed triggers can never disagree with the route that won, and the
// routing outcome is byte-identical to SelectTaskRoute. Matching is exactly
// the existing rule (lowercase substring on both sides); the reported
// triggers are the declared literals, never the lowered form. It returns
// (nil, nil) when no trigger hits or no route is declared.
func SelectTaskRouteWithMatches(tasks []ContextTask, task string) (*ContextTask, []string) {
	lower := strings.ToLower(task)
	bestHits := 0
	bestIdx := -1
	var bestMatches []string
	for i := range tasks {
		hits := 0
		var matches []string
		for _, tr := range tasks[i].Triggers {
			if strings.Contains(lower, strings.ToLower(tr)) {
				hits++
				matches = append(matches, tr)
			}
		}
		if hits > bestHits {
			bestHits = hits
			bestIdx = i
			bestMatches = matches
		}
	}
	if bestIdx == -1 {
		return nil, nil
	}
	return &tasks[bestIdx], bestMatches
}
