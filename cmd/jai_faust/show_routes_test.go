package main

// faust-audit-round2 S2 tests: the compact, incremental contract query.
//
//   S2.1 — `jai_faust show --routes` lists the manifest's declared
//          context.tasks routes deterministically (route id, sections,
//          budget, trigger count, hint count) in text and --json (faust/v1
//          envelope, additive data.routes and data.routes_declared), exits 0
//          even when no routes are declared, and two runs are byte-identical.
//          Pure read: no spawn, no network, no write.
//   S2.2 — `jai_faust show --task "<task>" --json` gains the additive field
//          data.matched_route_ids: every matching route id in declaration
//          order. Existing slice fields and the route: none fallback keep
//          their current meaning and bytes (pinned here as the PRESERVE leg).
//   S2.4 — `jai_faust schema --json` describes the new flag: the command tree
//          carries --routes on show and the description names it and
//          data.matched_route_ids.

import (
	"strings"
	"testing"
)

// routesManifest declares two context.tasks routes with distinct shapes:
// guard-rules with a declared budget, three triggers and one hint; build with
// the default budget, one trigger and no hints. Declaration order is the
// listing order.
const routesManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: guard-rules
      triggers:
        - guard
        - rule
        - boundary
      sections:
        - boundaries
        - commands
      budget_tokens: 1500
      hints:
        - read the rules first
    - id: build
      triggers:
        - build
      sections:
        - commands
`

// S2.1: text mode lists the routes deterministically — declaration order,
// one line per route with id, sections, budget, trigger count and hint count
// — exits 0, is byte-identical on rerun, and writes nothing.
func TestShowRoutesTextDeterministicAndReadOnly(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, routesManifest)
	before := snapshot(t, repo)

	r1 := runFaust(t, bin, repo, "show", "--routes")
	if r1.exit != 0 {
		t.Fatalf("show --routes exit = %d, want 0 (stdout: %q stderr: %q)", r1.exit, r1.stdout, r1.stderr)
	}
	if r1.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r1.stderr)
	}
	want := "routes: 2\n" +
		"- guard-rules: sections=boundaries,commands budget_tokens=1500 triggers=3 hints=1\n" +
		"- build: sections=commands budget_tokens=2000 triggers=1 hints=0\n"
	if r1.stdout != want {
		t.Fatalf("show --routes text =\n%q\nwant =\n%q", r1.stdout, want)
	}

	r2 := runFaust(t, bin, repo, "show", "--routes")
	if r2.exit != r1.exit || r2.stdout != r1.stdout || r2.stderr != r1.stderr {
		t.Fatalf("show --routes not byte-identical on rerun:\n%+v\n%+v", r1, r2)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// S2.1: --json serves the faust/v1 envelope with the additive data.routes
// array (id, sections, budget_tokens, trigger_count, hint_count per route,
// declaration order) and data.routes_declared; exit 0 and byte-identical on
// rerun; the read writes nothing.
func TestShowRoutesJSONEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, routesManifest)
	before := snapshot(t, repo)

	r1 := runFaust(t, bin, repo, "show", "--routes", "--json")
	if r1.exit != 0 {
		t.Fatalf("show --routes --json exit = %d, want 0 (stdout: %q stderr: %q)", r1.exit, r1.stdout, r1.stderr)
	}
	env := oneEnvelope(t, r1)
	if env["schema"] != "faust/v1" || env["command"] != "show" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("data missing: %v", env)
	}
	if data["routes_declared"] != float64(2) {
		t.Fatalf("data.routes_declared = %v, want 2", data["routes_declared"])
	}
	routes, ok := data["routes"].([]any)
	if !ok || len(routes) != 2 {
		t.Fatalf("data.routes = %v, want two entries", data["routes"])
	}
	first, _ := routes[0].(map[string]any)
	if first["id"] != "guard-rules" {
		t.Fatalf("routes[0].id = %v, want guard-rules (declaration order)", first["id"])
	}
	sections, _ := first["sections"].([]any)
	if len(sections) != 2 || sections[0] != "boundaries" || sections[1] != "commands" {
		t.Fatalf("routes[0].sections = %v, want [boundaries commands]", first["sections"])
	}
	if first["budget_tokens"] != float64(1500) {
		t.Fatalf("routes[0].budget_tokens = %v, want 1500", first["budget_tokens"])
	}
	if first["trigger_count"] != float64(3) || first["hint_count"] != float64(1) {
		t.Fatalf("routes[0] counts = %v/%v, want 3/1", first["trigger_count"], first["hint_count"])
	}
	second, _ := routes[1].(map[string]any)
	if second["id"] != "build" || second["budget_tokens"] != float64(2000) ||
		second["trigger_count"] != float64(1) || second["hint_count"] != float64(0) {
		t.Fatalf("routes[1] = %v, want build with the default budget, 1 trigger, 0 hints", second)
	}

	r2 := runFaust(t, bin, repo, "show", "--routes", "--json")
	if r2.exit != r1.exit || r2.stdout != r1.stdout || r2.stderr != r1.stderr {
		t.Fatalf("show --routes --json not byte-identical on rerun:\n%+v\n%+v", r1, r2)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// S2.1: a manifest that declares no context.tasks exits 0 in both faces —
// text says routes: 0, JSON carries routes: [] and routes_declared: 0 — and
// the two runs are byte-identical.
func TestShowRoutesNoRoutesExit0(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--routes")
	if r.exit != 0 {
		t.Fatalf("show --routes (no routes) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "routes: 0\n" {
		t.Fatalf("show --routes (no routes) stdout = %q, want %q", r.stdout, "routes: 0\n")
	}
	rj := runFaust(t, bin, repo, "show", "--routes", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --routes --json (no routes) exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	data, _ := oneEnvelope(t, rj)["data"].(map[string]any)
	if data["routes_declared"] != float64(0) {
		t.Fatalf("data.routes_declared = %v, want 0", data["routes_declared"])
	}
	routes, ok := data["routes"].([]any)
	if !ok || len(routes) != 0 {
		t.Fatalf("data.routes = %v, want [] (never null, never omitted)", data["routes"])
	}
	r2 := runFaust(t, bin, repo, "show", "--routes")
	rj2 := runFaust(t, bin, repo, "show", "--routes", "--json")
	if r2.stdout != r.stdout || rj2.stdout != rj.stdout {
		t.Fatalf("no-routes listing not byte-identical on rerun")
	}
	assertSnapshotUnchanged(t, repo, before)
}

// S2.1: --routes belongs to show alone and is mutually exclusive with the
// other show renderers: every combination is exit 1 (usage), and the flag on
// another command is the plain unknown-flag refusal.
func TestShowRoutesMutualExclusions(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, routesManifest)
	cases := [][]string{
		{"show", "--routes", "--task", "build"},
		{"show", "--routes", "--agents-md"},
		{"show", "--routes", "--toolkit"},
	}
	for _, args := range cases {
		r := runFaust(t, bin, repo, args...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (usage; stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
	}
	r := runFaust(t, bin, repo, "plan", "--routes")
	if r.exit != 1 || !strings.Contains(r.stderr, "unknown flag: --routes") {
		t.Fatalf("plan --routes = %+v, want exit 1 unknown flag", r)
	}
}

// S2.2: show --task --json carries the additive data.matched_route_ids —
// every route id whose triggers match the task, in declaration order — while
// the winning route, matched_triggers and routes_declared keep their meaning.
func TestShowTaskMatchedRouteIDs(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: alpha
      triggers:
        - build
        - compile
      sections:
        - commands
    - id: beta
      triggers:
        - build
        - deploy
      sections:
        - commands
    - id: gamma
      triggers:
        - release
      sections:
        - commands
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	// "build" hits alpha and beta (declaration order); gamma does not match.
	r := runFaust(t, bin, repo, "show", "--task", "build the project", "--json")
	if r.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	ids, ok := data["matched_route_ids"].([]any)
	if !ok || len(ids) != 2 || ids[0] != "alpha" || ids[1] != "beta" {
		t.Fatalf("data.matched_route_ids = %v, want [alpha beta] in declaration order", data["matched_route_ids"])
	}
	// The winner stays the existing rule: most trigger hits, ties by
	// declaration order — alpha wins with the same hit count as beta, and it
	// was declared first.
	if data["route"] != "alpha" {
		t.Fatalf("data.route = %v, want alpha (existing winner rule)", data["route"])
	}
	if data["routes_declared"] != float64(3) {
		t.Fatalf("data.routes_declared = %v, want 3", data["routes_declared"])
	}

	// A single-route match: only beta.
	r2 := runFaust(t, bin, repo, "show", "--task", "deploy now", "--json")
	data2, _ := oneEnvelope(t, r2)["data"].(map[string]any)
	ids2, _ := data2["matched_route_ids"].([]any)
	if len(ids2) != 1 || ids2[0] != "beta" {
		t.Fatalf("data.matched_route_ids = %v, want [beta]", data2["matched_route_ids"])
	}

	// No match: [] — the key is always present, never null, never omitted.
	r3 := runFaust(t, bin, repo, "show", "--task", "water the plants", "--json")
	data3, _ := oneEnvelope(t, r3)["data"].(map[string]any)
	ids3, ok := data3["matched_route_ids"].([]any)
	if !ok || len(ids3) != 0 {
		t.Fatalf("data.matched_route_ids = %v, want [] on no match", data3["matched_route_ids"])
	}

	// No routes declared: [] as well.
	repo2 := fixtureRepo(t, e2eManifest)
	before2 := snapshot(t, repo2)
	r4 := runFaust(t, bin, repo2, "show", "--task", "build", "--json")
	data4, _ := oneEnvelope(t, r4)["data"].(map[string]any)
	ids4, ok := data4["matched_route_ids"].([]any)
	if !ok || len(ids4) != 0 {
		t.Fatalf("data.matched_route_ids = %v, want [] with no routes", data4["matched_route_ids"])
	}
	assertSnapshotUnchanged(t, repo, before)
	assertSnapshotUnchanged(t, repo2, before2)
}

// PRESERVE: the existing show --task --json slice fields keep their meaning
// and bytes around the additive matched_route_ids: the winning route, the
// measured fields, the digest and the route: none full-render fallback all
// behave exactly as pinned before the flag existed.
func TestShowTaskExistingSliceFieldsUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, routesManifest)

	// Matched route: every pre-existing key present with its existing meaning.
	r := runFaust(t, bin, repo, "show", "--task", "guard rule", "--json")
	if r.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0", r.exit)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	for _, key := range []string{
		"task", "route", "sections", "tokens_estimate", "budget_tokens",
		"over_budget", "truncated", "content", "digest",
		"routes_declared", "matched_triggers", "contract_generation",
	} {
		if _, present := data[key]; !present {
			t.Fatalf("data.%s missing from show --task --json: %v", key, data)
		}
	}
	if data["route"] != "guard-rules" || data["budget_tokens"] != float64(1500) {
		t.Fatalf("route/budget = %v/%v, want guard-rules/1500", data["route"], data["budget_tokens"])
	}
	triggers, _ := data["matched_triggers"].([]any)
	if len(triggers) != 2 || triggers[0] != "guard" || triggers[1] != "rule" {
		t.Fatalf("data.matched_triggers = %v, want [guard rule]", data["matched_triggers"])
	}

	// No match: the documented route: none fallback under the default budget.
	rn := runFaust(t, bin, repo, "show", "--task", "water the plants", "--json")
	dataN, _ := oneEnvelope(t, rn)["data"].(map[string]any)
	if dataN["route"] != "none" || dataN["budget_tokens"] != float64(2000) {
		t.Fatalf("route: none fallback = %v/%v, want none/2000", dataN["route"], dataN["budget_tokens"])
	}
	content, _ := dataN["content"].(string)
	if !strings.Contains(content, "demo (demo)") {
		t.Fatalf("route: none content = %q, want the full show body", content)
	}
}

// S2.4: schema --json describes the new flag — the show entry of the command
// tree carries --routes, and its description names --routes and the additive
// data.matched_route_ids, and the --routes entry names all of its current
// exclusions (faust-audit-round2 S6).
func TestSchemaShowDescribesRoutes(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema --json exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	commands, _ := data["commands"].([]any)
	var showDesc string
	var showFlags []string
	for _, c := range commands {
		cm, _ := c.(map[string]any)
		if cm["name"] != "show" {
			continue
		}
		showDesc, _ = cm["description"].(string)
		fl, _ := cm["flags"].([]any)
		for _, f := range fl {
			s, _ := f.(string)
			showFlags = append(showFlags, s)
		}
	}
	if showDesc == "" {
		t.Fatal("show command missing from the schema command tree")
	}
	found := false
	for _, f := range showFlags {
		if f == "--routes" {
			found = true
		}
	}
	if !found {
		t.Fatalf("show flags = %v, want --routes", showFlags)
	}
	for _, want := range []string{"--routes", "matched_route_ids",
		"mutually exclusive with --task, --agents-md, --toolkit, --field and --section"} {
		if !strings.Contains(showDesc, want) {
			t.Fatalf("show description does not name %q", want)
		}
	}
}

// S6 (R3-001): --routes lists the declared routes instead of rendering a
// field or a section, so combining it with --field or --section is an
// explicit mutual exclusion — exit 1 (usage) naming both flags, in the
// established show-flag mutual-exclusion style — rather than the options
// being silently dropped. Both flag orders are rejected, and the refusal
// writes nothing and emits no document.
func TestShowRoutesRejectsFieldAndSection(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, routesManifest)
	before := snapshot(t, repo)
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"show", "--routes", "--field", "purpose"}, "flags --routes and --field are mutually exclusive"},
		{[]string{"show", "--field", "purpose", "--routes"}, "flags --routes and --field are mutually exclusive"},
		{[]string{"show", "--routes", "--section", "commands"}, "flags --routes and --section are mutually exclusive"},
		{[]string{"show", "--section", "commands", "--routes"}, "flags --routes and --section are mutually exclusive"},
	}
	for _, c := range cases {
		r := runFaust(t, bin, repo, c.args...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (usage; stdout: %q stderr: %q)", c.args, r.exit, r.stdout, r.stderr)
		}
		if r.stdout != "" {
			t.Fatalf("%v stdout = %q, want empty: a usage error emits no document", c.args, r.stdout)
		}
		if !strings.Contains(r.stderr, c.want) {
			t.Fatalf("%v stderr = %q, want it to name %q", c.args, r.stderr, c.want)
		}
	}
	// The value is required, like every other value flag: exit 1 usage.
	r := runFaust(t, bin, repo, "show", "--routes", "--field")
	if r.exit != 1 {
		t.Fatalf("show --routes --field (no value) exit = %d, want 1 (stderr: %q)", r.exit, r.stderr)
	}
	if !strings.Contains(r.stderr, "flag needs an argument: --field") {
		t.Fatalf("show --routes --field (no value) stderr = %q, want it to name the missing argument", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// PRESERVE: --field/--section were never accepted by show — the plain
// unknown-flag refusal stays exactly as it was for every argv shape that
// does not pair them with --routes (the parser acceptance is scoped to
// those shapes only), on show and on every other command alike.
func TestShowFieldSectionUnknownFlagPreserved(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, routesManifest)
	cases := [][]string{
		{"show", "--field", "purpose"},
		{"show", "--section", "commands"},
		{"plan", "--field", "purpose"},
	}
	for _, args := range cases {
		r := runFaust(t, bin, repo, args...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
		if r.stdout != "" {
			t.Fatalf("%v stdout = %q, want empty", args, r.stdout)
		}
		want := "unknown flag: --field"
		if args[1] == "--section" {
			want = "unknown flag: --section"
		}
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("%v stderr = %q, want it to name %q", args, r.stderr, want)
		}
	}
}
