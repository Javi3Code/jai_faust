package manifest

// Intent-precision tests (faust-intent-precision S2): the route selector's
// observing form. SelectTaskRouteWithMatches records, inside the SAME
// selection pass that picks the winning route, which literal trigger strings
// of that route matched the task string — in declaration order, as declared
// (never the lowered form). The routing outcome must stay byte-identical to
// SelectTaskRoute: one matching rule, one hit count, one winner.

import (
	"reflect"
	"testing"
)

func matchedRoutes() []ContextTask {
	return []ContextTask{
		{ID: "first", Triggers: []string{"build", "compile", "make"}},
		{ID: "second", Triggers: []string{"release", "publish", "ship"}},
	}
}

// The winning route's matched triggers come back as the declared literals,
// in declaration order, and only the ones that actually hit.
func TestSelectTaskRouteWithMatchesReportsWinningRouteTriggers(t *testing.T) {
	route, matched := SelectTaskRouteWithMatches(matchedRoutes(), "please build and compile")
	if route == nil || route.ID != "first" {
		t.Fatalf("route = %v, want first", route)
	}
	if want := []string{"build", "compile"}; !reflect.DeepEqual(matched, want) {
		t.Fatalf("matched = %v, want %v (declaration order, only the hits)", matched, want)
	}
}

// Matching stays the existing rule: lowercase substring on both sides. The
// reported trigger is the declared literal, never the lowered form.
func TestSelectTaskRouteWithMatchesKeepsTheExistingMatchingRule(t *testing.T) {
	tasks := []ContextTask{{ID: "case", Triggers: []string{"Build", "REBUILD"}}}
	route, matched := SelectTaskRouteWithMatches(tasks, "build the project")
	if route == nil || route.ID != "case" {
		t.Fatalf("route = %v, want case", route)
	}
	// The existing rule is a lowercase substring match on both sides: "Build"
	// hits (case-insensitive), "REBUILD" does not ("build the project" does
	// not contain "rebuild"). The reported trigger is the declared literal,
	// never the lowered form.
	if want := []string{"Build"}; !reflect.DeepEqual(matched, want) {
		t.Fatalf("matched = %v, want %v", matched, want)
	}
}

// Most hits wins and ties break by declaration order — the observed triggers
// are always the winner's, never a sibling's.
func TestSelectTaskRouteWithMatchesFollowsTheSameWinner(t *testing.T) {
	tasks := []ContextTask{
		{ID: "wide", Triggers: []string{"build", "compile"}},
		{ID: "narrow", Triggers: []string{"build"}},
	}
	route, matched := SelectTaskRouteWithMatches(tasks, "build and compile")
	if route == nil || route.ID != "wide" {
		t.Fatalf("route = %v, want wide (most hits)", route)
	}
	if want := []string{"build", "compile"}; !reflect.DeepEqual(matched, want) {
		t.Fatalf("matched = %v, want %v", matched, want)
	}

	// One hit each: declaration order decides; the first declared route's
	// triggers are the observed ones.
	route, matched = SelectTaskRouteWithMatches(tasks, "compile only")
	if route == nil || route.ID != "wide" {
		t.Fatalf("route = %v, want wide (tie by declaration order)", route)
	}
	if want := []string{"compile"}; !reflect.DeepEqual(matched, want) {
		t.Fatalf("matched = %v, want %v", matched, want)
	}
}

// No match and no routes both report no route and no triggers.
func TestSelectTaskRouteWithMatchesNoMatchAndNoRoutes(t *testing.T) {
	route, matched := SelectTaskRouteWithMatches(matchedRoutes(), "water the plants")
	if route != nil {
		t.Fatalf("route = %v, want nil on no match", route)
	}
	if len(matched) != 0 {
		t.Fatalf("matched = %v, want empty on no match", matched)
	}

	route, matched = SelectTaskRouteWithMatches(nil, "build")
	if route != nil || len(matched) != 0 {
		t.Fatalf("route = %v, matched = %v, want nil/empty with no routes", route, matched)
	}
}

// PRESERVE (faust-audit-round2 S6, R2-duplicate-route-selection): the
// one-pass face SelectTaskRoutes keeps its previous behavior when the
// winner-selection loop is unified behind one shared implementation — the
// same winner and matched triggers as SelectTaskRoute/SelectTaskRouteWithMatches,
// the same matched ids as MatchTaskRoutes, ties broken by declaration order,
// and MatchedRouteIDs [] (never nil) when nothing matches.
func TestSelectTaskRoutesKeepsTheSameWinnerAndIds(t *testing.T) {
	tasks := []ContextTask{
		{ID: "wide", Triggers: []string{"build", "compile"}},
		{ID: "narrow", Triggers: []string{"build"}},
		{ID: "ship", Triggers: []string{"release"}},
	}
	sel := SelectTaskRoutes(tasks, "build and compile")
	if sel.Route == nil || sel.Route.ID != "wide" {
		t.Fatalf("route = %v, want wide (most hits)", sel.Route)
	}
	if want := []string{"build", "compile"}; !reflect.DeepEqual(sel.MatchedTriggers, want) {
		t.Fatalf("matched triggers = %v, want %v", sel.MatchedTriggers, want)
	}
	if want := []string{"wide", "narrow"}; !reflect.DeepEqual(sel.MatchedRouteIDs, want) {
		t.Fatalf("matched ids = %v, want %v", sel.MatchedRouteIDs, want)
	}

	// Tie (one hit each for wide and narrow): declaration order decides the
	// winner; ids stay in declaration order.
	sel = SelectTaskRoutes(tasks, "build")
	if sel.Route == nil || sel.Route.ID != "wide" {
		t.Fatalf("route = %v, want wide (tie by declaration order)", sel.Route)
	}
	if want := []string{"wide", "narrow"}; !reflect.DeepEqual(sel.MatchedRouteIDs, want) {
		t.Fatalf("matched ids = %v, want %v", sel.MatchedRouteIDs, want)
	}

	// No match: no route, no triggers, and ids [] — never nil.
	sel = SelectTaskRoutes(tasks, "water the plants")
	if sel.Route != nil {
		t.Fatalf("route = %v, want nil on no match", sel.Route)
	}
	if sel.MatchedTriggers != nil {
		t.Fatalf("matched triggers = %v, want nil on no match", sel.MatchedTriggers)
	}
	if sel.MatchedRouteIDs == nil || len(sel.MatchedRouteIDs) != 0 {
		t.Fatalf("matched ids = %v, want empty non-nil on no match", sel.MatchedRouteIDs)
	}
}

// PRESERVE: the observing form never changes the routing outcome — for the
// same inputs SelectTaskRoute and SelectTaskRouteWithMatches pick the same
// route (the existing selector tests pin the outcome itself).
func TestSelectTaskRouteUnchangedByObservingForm(t *testing.T) {
	for _, task := range []string{"build", "compile it", "ship the release", "water the plants", ""} {
		tasks := matchedRoutes()
		want := SelectTaskRoute(tasks, task)
		got, _ := SelectTaskRouteWithMatches(tasks, task)
		if (want == nil) != (got == nil) || (want != nil && want.ID != got.ID) {
			t.Fatalf("task %q: SelectTaskRoute = %v, observing form = %v", task, want, got)
		}
	}
}
