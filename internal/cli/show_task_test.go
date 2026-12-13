package cli

// Task-routed context tests (T6 of the agent-toolbox batch, S4): the agent's
// window is its scarcest resource, so `show --task <s>` must return a small,
// task-relevant slice instead of the whole contract. These tests pin, through
// the public interface (Main): route selection (most trigger hits, ties by
// declaration order, documented no-match fallback), section filtering (only
// the declared sections render), the measured token budget (estimate in data,
// truncation never silent), the fail-closed unknown_section validation at
// exit 2, the --json faust/v1 envelope shape, and the preservation gate: a
// manifest that declares no context.tasks — or declares tasks that plain show
// never renders — keeps `show` output byte-identical.

import (
	"encoding/json"
	"strings"
	"testing"
)

// taskTestManifest declares two routes: build (3 triggers, 2 sections, an
// explicit budget) and release (3 triggers, 3 sections, default budget).
const taskTestManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
  test: go test ./...
  lint: go vet ./...
services:
  - name: api
    cmd: go run ./cmd/api
    readiness:
      port: 8080
boundaries:
  deny_paths:
    - "secret/**"
context:
  tasks:
    - id: build
      triggers: [build, compile, make]
      sections: [commands.build, commands.test]
      budget_tokens: 600
    - id: release
      triggers: [release, publish, ship]
      sections: [commands.build, boundaries, services]
`

// --- route selection -------------------------------------------------------

// A task string hits the route whose triggers it contains; the route's id is
// marked in the output and only its declared sections render.
func TestShowTaskRouteSelection(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, taskTestManifest)

	code, stdout := runCLI(t, "show", "--task", "please build the project", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.HasPrefix(stdout, "route: build\n") {
		t.Fatalf("output must open with the selected route:\n%s", stdout)
	}
	if !strings.Contains(stdout, "commands.build: go build ./...") ||
		!strings.Contains(stdout, "commands.test: go test ./...") {
		t.Fatalf("declared sections missing from the slice:\n%s", stdout)
	}
	// Triggers are lowercase substrings matched against the task string:
	// "compile" is case-insensitive.
	code, stdout = runCLI(t, "show", "--task", "COMPILE it", repo)
	if code != 0 || !strings.HasPrefix(stdout, "route: build\n") {
		t.Fatalf("case-insensitive trigger miss: exit = %d\n%s", code, stdout)
	}
}

// Most trigger hits wins; a tie is broken by declaration order (first wins).
func TestShowTaskRouteHitsAndTieBreak(t *testing.T) {
	hermeticCLI(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
  test: go test ./...
context:
  tasks:
    - id: wide
      triggers: [build, compile]
      sections: [commands.test]
    - id: narrow
      triggers: [build]
      sections: [commands.build]
`
	repo := envelopeFixtureRepo(t, manifest)
	// Two hits (build + compile) beat one hit: wide wins.
	code, stdout := runCLI(t, "show", "--task", "build and compile", repo)
	if code != 0 || !strings.HasPrefix(stdout, "route: wide\n") {
		t.Fatalf("most-hits selection failed: exit = %d\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "commands.test:") || strings.Contains(stdout, "commands.build:") {
		t.Fatalf("wide route rendered the wrong sections:\n%s", stdout)
	}

	// One hit each: declaration order decides, wide is declared first.
	code, stdout = runCLI(t, "show", "--task", "compile only", repo)
	if code != 0 || !strings.HasPrefix(stdout, "route: wide\n") {
		t.Fatalf("tie-break by declaration order failed: exit = %d\n%s", code, stdout)
	}
}

// A task matching no route falls back to the documented default: the same
// content as plain show, clearly marked route: none, under the default budget.
func TestShowTaskNoMatchFallsBackToFullRender(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, taskTestManifest)

	code, stdout := runCLI(t, "show", "--task", "something unrelated zzz", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.HasPrefix(stdout, "route: none\n") {
		t.Fatalf("no-match must be marked route: none:\n%s", stdout)
	}
	// The fallback is the plain show content: header plus every section.
	for _, want := range []string{"purpose: A demo repository.", "commands:", "services:", "boundaries:"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("route none must render the full contract, missing %q:\n%s", want, stdout)
		}
	}

	// A manifest with no context section at all behaves the same way.
	plainRepo := envelopeFixtureRepo(t, envelopeTestManifest)
	code, stdout = runCLI(t, "show", "--task", "build", plainRepo)
	if code != 0 || !strings.HasPrefix(stdout, "route: none\n") {
		t.Fatalf("manifest without context must fall back too: exit = %d\n%s", code, stdout)
	}
}

// --- section filtering ------------------------------------------------------

// Only the declared sections appear: the slice carries neither the sibling
// commands, the services nor the boundaries content the route did not declare.
func TestShowTaskSectionFiltering(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, taskTestManifest)

	code, stdout := runCLI(t, "show", "--task", "build", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	for _, absent := range []string{"commands.lint:", "services.api", "boundaries.deny_paths", "purpose:"} {
		if strings.Contains(stdout, absent) {
			t.Fatalf("undeclared section leaked into the slice (%q):\n%s", absent, stdout)
		}
	}

	// The release route declares boundaries and services; they render, the
	// undeclared test command does not.
	code, stdout = runCLI(t, "show", "--task", "release the artifact", repo)
	if code != 0 || !strings.HasPrefix(stdout, "route: release\n") {
		t.Fatalf("exit = %d\n%s", code, stdout)
	}
	for _, want := range []string{"boundaries.deny_paths: secret/**", "services.api: go run ./cmd/api"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("release slice missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "commands.test:") {
		t.Fatalf("release route did not declare commands.test, yet it rendered:\n%s", stdout)
	}
}

// --- measured budget -------------------------------------------------------

// A small budget truncates the slice: --json reports over_budget and
// truncated:true and the rendered content stays within the estimate; the text
// mode says so, never silently.
func TestShowTaskBudgetTruncation(t *testing.T) {
	hermeticCLI(t)
	long := strings.Repeat("a", 1000)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: ` + long + `
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [commands.build]
      budget_tokens: 100
`
	repo := envelopeFixtureRepo(t, manifest)

	code, stdout := runCLI(t, "show", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "show --task (truncated)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	if data["budget_tokens"] != float64(100) {
		t.Fatalf("budget_tokens = %v, want 100", data["budget_tokens"])
	}
	if data["over_budget"] != true || data["truncated"] != true {
		t.Fatalf("over_budget/truncated must both be true: %v", data)
	}
	est, _ := data["tokens_estimate"].(float64)
	if est <= 100 {
		t.Fatalf("tokens_estimate = %v, want > 100 (the untruncated cost)", est)
	}
	content, _ := data["content"].(string)
	if got := (len([]rune(content)) + 3) / 4; got > 100 {
		t.Fatalf("rendered content estimate = %d, must stay within the budget", got)
	}

	// Text mode: the truncation is announced, never silent.
	code, stdout = runCLI(t, "show", "--task", "build", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "[truncated:") {
		t.Fatalf("text mode must announce the truncation:\n%s", stdout)
	}
}

// A route without budget_tokens renders under the documented default, and a
// slice within the budget is not truncated.
func TestShowTaskDefaultBudget(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, taskTestManifest)

	code, stdout := runCLI(t, "show", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	if data["budget_tokens"] != float64(600) {
		t.Fatalf("declared budget_tokens lost: %v", data)
	}
	if data["over_budget"] != false || data["truncated"] != false {
		t.Fatalf("a within-budget slice must not be truncated: %v", data)
	}

	// The release route declares no budget: the documented default applies.
	code, stdout = runCLI(t, "show", "--task", "release", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	json.Unmarshal([]byte(stdout), &doc)
	data, _ = doc["data"].(map[string]any)
	b, ok := data["budget_tokens"].(float64)
	if !ok || b <= 0 {
		t.Fatalf("missing budget: %v", data)
	}
}

// --- fail-closed section validation ----------------------------------------

// An unknown section id is a decode-time violation: exit 2, named
// unknown_section, on every manifest reader — never a silent skip.
func TestShowTaskUnknownSectionExit2(t *testing.T) {
	hermeticCLI(t)
	for _, bad := range []string{"bogus", "commands.nope", "commands.build.extra"} {
		manifest := strings.Replace(taskTestManifest,
			"sections: [commands.build, commands.test]",
			"sections: ["+bad+"]", 1)
		repo := envelopeFixtureRepo(t, manifest)

		code, stdout := runCLI(t, "show", "--task", "build", "--json", repo)
		if code != 2 {
			t.Fatalf("sections: [%s]: exit = %d, want 2\nstdout:\n%s", bad, code, stdout)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatal(err)
		}
		errObj, _ := doc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "config_invalid" {
			t.Fatalf("sections: [%s]: envelope error wrong: %s", bad, stdout)
		}
		violations, _ := errObj["violations"].([]any)
		found := false
		for _, v := range violations {
			row, _ := v.(map[string]any)
			if row["code"] == "unknown_section" {
				found = true
			}
		}
		if !found {
			t.Fatalf("sections: [%s]: no unknown_section violation: %s", bad, stdout)
		}

		// The same manifest fails every other reader, too (fail-closed).
		code, stdout = runCLI(t, "validate", "--json", repo)
		if code != 2 {
			t.Fatalf("sections: [%s]: validate exit = %d, want 2\n%s", bad, code, stdout)
		}
	}
}

// --- envelope shape and determinism -----------------------------------------

// --json is one faust/v1 envelope carrying the measurement: task, route,
// sections, tokens_estimate, budget_tokens, over_budget, truncated, content.
// Same manifest + same task → same bytes.
func TestShowTaskJSONEnvelope(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, taskTestManifest)

	code, stdout := runCLI(t, "show", "--task", "build the project", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "show --task (json)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["schema"] != "faust/v1" || doc["command"] != "show" || doc["ok"] != true {
		t.Fatalf("envelope header wrong: %s", stdout)
	}
	data, _ := doc["data"].(map[string]any)
	if data["task"] != "build the project" || data["route"] != "build" {
		t.Fatalf("data.task/route wrong: %v", data)
	}
	secs, _ := data["sections"].([]any)
	if len(secs) != 2 || secs[0] != "commands.build" || secs[1] != "commands.test" {
		t.Fatalf("data.sections wrong: %v", data["sections"])
	}
	if est, ok := data["tokens_estimate"].(float64); !ok || est <= 0 {
		t.Fatalf("data.tokens_estimate wrong: %v", data)
	}
	content, _ := data["content"].(string)
	if !strings.Contains(content, "commands.build: go build ./...") {
		t.Fatalf("data.content missing the slice:\n%s", content)
	}

	// Determinism: the same invocation is byte-identical.
	_, stdout2 := runCLI(t, "show", "--task", "build the project", "--json", repo)
	if stdout != stdout2 {
		t.Fatalf("show --task is not deterministic:\n%q\n%q", stdout, stdout2)
	}
}

// --- usage boundaries -------------------------------------------------------

// --task belongs to show alone; it conflicts with --agents-md; it needs a value.
func TestShowTaskFlagUsage(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)

	if code, _ := runCLI(t, "validate", "--task", "build", repo); code != 1 {
		t.Fatalf("validate --task: exit = %d, want 1 (unknown flag)", code)
	}
	if code, _ := runCLI(t, "show", "--task", "build", "--agents-md", repo); code != 1 {
		t.Fatalf("show --task --agents-md: exit = %d, want 1 (conflict)", code)
	}
	if code, _ := runCLI(t, "show", repo, "--task"); code != 1 {
		t.Fatalf("show with a valueless --task: exit = %d, want 1 (usage)", code)
	}
}

// --- preservation gate ------------------------------------------------------

// Declaring context.tasks never changes plain show: the output is byte-identical
// to the same manifest without the tasks section (text and --json alike).
func TestShowWithoutTaskUnchangedByContextTasks(t *testing.T) {
	hermeticCLI(t)
	base := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
context:
  links:
    - title: docs
      url: https://example.com/docs
`
	withTasks := base + `  tasks:
    - id: build
      triggers: [build]
      sections: [commands.build]
      budget_tokens: 600
`
	plainRepo := envelopeFixtureRepo(t, base)
	routedRepo := envelopeFixtureRepo(t, withTasks)

	code, want := runCLI(t, "show", plainRepo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, want)
	}
	code, got := runCLI(t, "show", routedRepo)
	if code != 0 || got != want {
		t.Fatalf("plain show changed by context.tasks: exit = %d\ngot:\n%s\nwant:\n%s", code, got, want)
	}
	_, wantJSON := runCLI(t, "show", "--json", plainRepo)
	_, gotJSON := runCLI(t, "show", "--json", routedRepo)
	// The envelope carries manifest_path, which is the temp-repo path: a test
	// environment artifact, not behaviour. Normalize it and compare the rest.
	norm := func(s string) string {
		var doc map[string]any
		if err := json.Unmarshal([]byte(s), &doc); err != nil {
			t.Fatal(err)
		}
		if data, ok := doc["data"].(map[string]any); ok {
			data["manifest_path"] = "<repo>/faust.yml"
		}
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if norm(wantJSON) != norm(gotJSON) {
		t.Fatalf("plain show --json changed by context.tasks:\n%s\n%s", wantJSON, gotJSON)
	}
}