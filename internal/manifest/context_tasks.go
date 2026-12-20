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

// taskRouteMatch is the per-route outcome of the one route-matching rule:
// whether the task matches the route (at least one trigger hit) and which
// of its declared trigger literals hit, in declaration order.
type taskRouteMatch struct {
	matched  bool
	hits     int
	triggers []string
}

// matchTaskRoutes applies the single route-matching rule to every declared
// route, in declaration order: a route matches when at least one of its
// triggers is a lowercase substring of the task string — both sides
// lowercased at match time. This is the ONE matching implementation of the
// package (faust-audit-round2 S6, R2-001/R3-005): SelectTaskRouteWithMatches
// (winner + observed triggers), MatchTaskRoutes (matched ids) and
// SelectTaskRoutes (all three faces in one pass) consume its result, so the
// faces can never disagree about what matches.
func matchTaskRoutes(tasks []ContextTask, task string) []taskRouteMatch {
	lower := strings.ToLower(task)
	out := make([]taskRouteMatch, len(tasks))
	for i := range tasks {
		for _, tr := range tasks[i].Triggers {
			if strings.Contains(lower, strings.ToLower(tr)) {
				out[i].matched = true
				out[i].hits++
				out[i].triggers = append(out[i].triggers, tr)
			}
		}
	}
	return out
}

// MatchTaskRoutes returns the ids of every declared route that matches the
// task string — at least one of its triggers is a lowercase substring of the
// task — in declaration order. It returns [] (never nil) when no route
// matches or no route is declared, so an empty task or an unknown one simply
// matches nothing. The matching rule is exactly the selector's rule, the one
// matchTaskRoutes implementation (never a second opinion): MatchTaskRoutes
// never picks a winner and never changes the routing outcome — it reports
// which routes the task touches, and SelectTaskRoute still decides which one
// wins (faust-audit-round2 S2).
func MatchTaskRoutes(tasks []ContextTask, task string) []string {
	matches := matchTaskRoutes(tasks, task)
	ids := []string{}
	for i := range matches {
		if matches[i].matched {
			ids = append(ids, tasks[i].ID)
		}
	}
	return ids
}

// pickBestRoute is the ONE winner-selection implementation of the package
// (faust-audit-round2 S6, R2-duplicate-route-selection): the index of the
// route with the most trigger hits, ties broken by declaration order (first
// declared wins), or -1 when no route matched. bestHits starts at 0 and only
// matched routes carry hits > 0, so the strict > keeps the first declared
// route on ties. SelectTaskRouteWithMatches and SelectTaskRoutes both consume
// it — neither face restates the tie-breaking rule.
func pickBestRoute(matches []taskRouteMatch) int {
	bestHits := 0
	bestIdx := -1
	for i := range matches {
		if matches[i].hits > bestHits {
			bestHits = matches[i].hits
			bestIdx = i
		}
	}
	return bestIdx
}

// SelectTaskRouteWithMatches is the observing form of SelectTaskRoute
// (faust-intent-precision S2): it returns the same winning route plus the
// literal trigger strings of that route which matched the task string, in
// declaration order. The matches are recorded inside the SAME matchTaskRoutes
// pass the winner is picked from — one matching rule, one hit count, one
// winner (pickBestRoute) — so the observed triggers can never disagree with
// the route that won, and the routing outcome is byte-identical to
// SelectTaskRoute. The reported triggers are the declared literals, never the
// lowered form. It returns (nil, nil) when no trigger hits or no route is
// declared.
func SelectTaskRouteWithMatches(tasks []ContextTask, task string) (*ContextTask, []string) {
	matches := matchTaskRoutes(tasks, task)
	bestIdx := pickBestRoute(matches)
	if bestIdx == -1 {
		return nil, nil
	}
	return &tasks[bestIdx], matches[bestIdx].triggers
}

// TaskRouteSelection is the result of the single route-matching pass that
// faust-intent-precision S2.2 and faust-audit-round2 S2 share: the winning
// route, the literal trigger strings of that winner which matched the task
// (nil when no route matched), and the ids of every matching route in
// declaration order ([] never nil). One lowercase-substring rule, one pass:
// the three faces come from the same match data, so matched_route_ids can
// never disagree with the selector and never changes which route wins.
type TaskRouteSelection struct {
	Route           *ContextTask
	MatchedTriggers []string
	MatchedRouteIDs []string
}

// SelectTaskRoutes is the one-pass form of the selector for callers that
// need both faces at once (faust-audit-round2 S6, R2-002): the winner and
// its matched triggers of SelectTaskRouteWithMatches plus the matched route
// ids of MatchTaskRoutes, observed together from the same matchTaskRoutes
// result. It never restates the matching rule and never picks a second
// winner — winner selection is the shared pickBestRoute (faust-audit-round2
// S6, R2-duplicate-route-selection); the matched-id slice is still built in
// one pass over the same match data.
func SelectTaskRoutes(tasks []ContextTask, task string) TaskRouteSelection {
	matches := matchTaskRoutes(tasks, task)
	sel := TaskRouteSelection{MatchedRouteIDs: []string{}}
	for i := range matches {
		if matches[i].matched {
			sel.MatchedRouteIDs = append(sel.MatchedRouteIDs, tasks[i].ID)
		}
	}
	if bestIdx := pickBestRoute(matches); bestIdx != -1 {
		sel.Route = &tasks[bestIdx]
		sel.MatchedTriggers = matches[bestIdx].triggers
	}
	return sel
}
