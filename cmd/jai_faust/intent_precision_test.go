package main

// intent_precision_test.go — faust-intent-precision (T1, S1-S4): the
// task/intent routing read surface becomes inspectable through three additive
// JSON keys. Every test goes through the public CLI (the built binary, a
// fixture repository, an isolated grants file and state dir): `show --task
// --json` gains data.routes_declared and data.matched_triggers, `plan --json`
// gains data.context_route_triggers. The tests pin, through the public
// interface: the new keys' shape and values (declaration order, literal
// trigger strings, [] on route: none and on a manifest with no routes), the
// byte-identity of every pre-existing key and of the flagless/plain output,
// the exit codes, and that the reads spawn nothing and write nothing
// (invariants 1, 2, 9): the repository snapshot, the grants bytes and the
// state dir stay untouched across every invocation.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// intentFixtureManifest declares two routes: build (3 triggers, explicit
// budget) and release (3 triggers, default budget) — enough to observe
// routes_declared, matched_triggers and context_route_triggers.
const intentFixtureManifest = `version: 1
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
      triggers: [build, compile, make]
      sections: [commands.build]
      budget_tokens: 600
    - id: release
      triggers: [release, publish, ship]
      sections: [commands.test]
`

// intentNoRoutesManifest declares no context.tasks at all.
const intentNoRoutesManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// runIntentCLI runs the built binary with the hermetic env plus an isolated
// grants file and state dir, so nothing touches the real home. The --state
// flag pins the state dir even though these reads never write one: the tests
// assert the dir stays untouched.
func runIntentCLI(t *testing.T, bin, repo, grants, state string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, append([]string{"--state", state}, args...)...)
	cmd.Dir = repo
	cmd.Env = append(hermeticEnv(t), "FAUST_GRANTS="+grants)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// intentData indexes the envelope's data object.
func intentData(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	return data
}

// ---- S1/S2: show --task --json gains routes_declared and matched_triggers --

func TestIntentPrecisionShowTaskRoutesDeclaredAndMatchedTriggers(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentFixtureManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state") // must stay untouched

	r := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "please build and compile", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	env := oneEnvelope(t, r)
	data := intentData(t, env)

	// S1: routes_declared counts the declared context.tasks routes.
	if data["routes_declared"] != float64(2) {
		t.Fatalf("routes_declared = %v, want 2", data["routes_declared"])
	}
	// S2: matched_triggers holds exactly the winning route's literal triggers
	// that matched, in declaration order ("make" did not hit).
	triggers, ok := data["matched_triggers"].([]any)
	if !ok {
		t.Fatalf("matched_triggers is not an array: %v", data["matched_triggers"])
	}
	if len(triggers) != 2 || triggers[0] != "build" || triggers[1] != "compile" {
		t.Fatalf("matched_triggers = %v, want [build compile] in declaration order", data["matched_triggers"])
	}

	// S1.2/S2.2: every pre-existing key keeps its name, type and meaning.
	if data["task"] != "please build and compile" || data["route"] != "build" {
		t.Fatalf("data.task/route wrong: %v", data)
	}
	if data["budget_tokens"] != float64(600) || data["over_budget"] != false || data["truncated"] != false {
		t.Fatalf("budget/over_budget/truncated wrong: %v", data)
	}
	if est, ok := data["tokens_estimate"].(float64); !ok || est <= 0 {
		t.Fatalf("tokens_estimate wrong: %v", data)
	}
	if content, ok := data["content"].(string); !ok || !strings.Contains(content, "commands.build: go build ./...") {
		t.Fatalf("content wrong: %v", data["content"])
	}
	if data["digest"] == nil || data["contract_generation"] == nil {
		t.Fatalf("digest/contract_generation missing: %v", data)
	}
	secs, _ := data["sections"].([]any)
	if len(secs) != 1 || secs[0] != "commands.build" {
		t.Fatalf("sections wrong: %v", data["sections"])
	}

	// Determinism: the same invocation is byte-identical.
	r2 := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "please build and compile", "--json")
	if r2.exit != r.exit || r2.stdout != r.stdout {
		t.Fatalf("show --task --json is not deterministic:\n%q\n%q", r.stdout, r2.stdout)
	}
}

// The reported triggers are the declared literals, never the lowered form:
// matching lowercases both sides (the existing rule), the observation reports
// what the manifest declares.
func TestIntentPrecisionMatchedTriggersAreDeclaredLiterals(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(intentFixtureManifest,
		"triggers: [release, publish, ship]",
		"triggers: [Deploy, publish, ship]", 1)
	repo := fixtureRepo(t, manifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "please DEPLOY it", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data := intentData(t, env)
	if data["route"] != "release" {
		t.Fatalf("route = %v, want release", data["route"])
	}
	triggers, _ := data["matched_triggers"].([]any)
	if len(triggers) != 1 || triggers[0] != "Deploy" {
		t.Fatalf("matched_triggers = %v, want [Deploy] (the declared literal)", data["matched_triggers"])
	}
}

// route: none keeps its meaning and gains matched_triggers: [] — the empty
// array distinguishes "routes exist but none matched" from "no routes".
func TestIntentPrecisionShowTaskRouteNoneCarriesEmptyTriggers(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentFixtureManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "water the plants", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data := intentData(t, env)
	if data["route"] != "none" {
		t.Fatalf("route = %v, want none", data["route"])
	}
	if data["routes_declared"] != float64(2) {
		t.Fatalf("routes_declared = %v, want 2 (routes exist, none matched)", data["routes_declared"])
	}
	triggers, ok := data["matched_triggers"].([]any)
	if !ok || len(triggers) != 0 {
		t.Fatalf("matched_triggers = %v, want [] on route: none", data["matched_triggers"])
	}
}

// A manifest that declares no context.tasks: routes_declared 0 and
// matched_triggers [] — the no-routes case is distinguishable from no-match.
func TestIntentPrecisionShowTaskNoDeclaredRoutes(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentNoRoutesManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "build", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data := intentData(t, env)
	if data["route"] != "none" {
		t.Fatalf("route = %v, want none", data["route"])
	}
	if data["routes_declared"] != float64(0) {
		t.Fatalf("routes_declared = %v, want 0", data["routes_declared"])
	}
	triggers, ok := data["matched_triggers"].([]any)
	if !ok || len(triggers) != 0 {
		t.Fatalf("matched_triggers = %v, want [] with no declared routes", data["matched_triggers"])
	}
}

// ---- S3: plan --json gains context_route_triggers --------------------------

func TestIntentPrecisionPlanContextRouteTriggers(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentFixtureManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runIntentCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	env := oneEnvelope(t, r)
	data := intentData(t, env)

	rows, ok := data["context_route_triggers"].([]any)
	if !ok {
		t.Fatalf("context_route_triggers is not an array: %v", data["context_route_triggers"])
	}
	if len(rows) != 2 {
		t.Fatalf("context_route_triggers = %v, want 2 rows", data["context_route_triggers"])
	}
	want := []struct {
		id       string
		triggers []string
	}{
		{"build", []string{"build", "compile", "make"}},
		{"release", []string{"release", "publish", "ship"}},
	}
	for i, w := range want {
		row, _ := rows[i].(map[string]any)
		if row == nil {
			t.Fatalf("row %d is not an object: %v", i, rows[i])
		}
		if row["id"] != w.id {
			t.Fatalf("row %d id = %v, want %s (declaration order)", i, row["id"], w.id)
		}
		got, _ := row["triggers"].([]any)
		if len(got) != len(w.triggers) {
			t.Fatalf("row %d triggers = %v, want %v", i, row["triggers"], w.triggers)
		}
		for j, tr := range w.triggers {
			if got[j] != tr {
				t.Fatalf("row %d triggers[%d] = %v, want %s", i, j, got[j], tr)
			}
		}
	}

	// S3.1: context_routes and orientation stay untouched.
	routes, _ := data["context_routes"].([]any)
	if len(routes) != 2 || routes[0] != "build" || routes[1] != "release" {
		t.Fatalf("context_routes changed: %v", data["context_routes"])
	}
	if data["orientation"] == nil {
		t.Fatalf("orientation missing: %v", data)
	}

	// Determinism: the second run is byte-identical.
	r2 := runIntentCLI(t, bin, repo, grants, state, "plan", "--json")
	if r2.exit != r.exit || r2.stdout != r.stdout {
		t.Fatalf("plan --json is not deterministic:\n%q\n%q", r.stdout, r2.stdout)
	}
}

// A manifest with no context.tasks: context_route_triggers is the empty
// array, never null, and context_routes stays empty as before.
func TestIntentPrecisionPlanNoDeclaredRoutes(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentNoRoutesManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runIntentCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	env := oneEnvelope(t, r)
	data := intentData(t, env)
	rows, ok := data["context_route_triggers"].([]any)
	if !ok || len(rows) != 0 {
		t.Fatalf("context_route_triggers = %v, want [] with no declared routes", data["context_route_triggers"])
	}
	routes, _ := data["context_routes"].([]any)
	if len(routes) != 0 {
		t.Fatalf("context_routes changed: %v", data["context_routes"])
	}
}

// The embedded task_slice of `plan --task` is the same object `show --task
// --json` serves: it carries the same additive keys with the same values.
func TestIntentPrecisionPlanTaskSliceCarriesAdditiveKeys(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentFixtureManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	planR := runIntentCLI(t, bin, repo, grants, state, "plan", "--task", "please build and compile", "--json")
	if planR.exit != 0 {
		t.Fatalf("plan --task exit = %d (stdout: %q stderr: %q)", planR.exit, planR.stdout, planR.stderr)
	}
	planData := intentData(t, oneEnvelope(t, planR))
	slice, ok := planData["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("task_slice missing: %v", planData)
	}
	if slice["routes_declared"] != float64(2) {
		t.Fatalf("task_slice.routes_declared = %v, want 2", slice["routes_declared"])
	}
	triggers, _ := slice["matched_triggers"].([]any)
	if len(triggers) != 2 || triggers[0] != "build" || triggers[1] != "compile" {
		t.Fatalf("task_slice.matched_triggers = %v, want [build compile]", slice["matched_triggers"])
	}
	if slice["route"] != "build" || slice["task"] != "please build and compile" {
		t.Fatalf("task_slice pre-existing keys wrong: %v", slice)
	}

	// Without the flag the key stays absent: the flagless envelope is
	// byte-identical to before.
	flagless := runIntentCLI(t, bin, repo, grants, state, "plan", "--json")
	if flagless.exit != 0 {
		t.Fatalf("plan exit = %d", flagless.exit)
	}
	flaglessData := intentData(t, oneEnvelope(t, flagless))
	if _, present := flaglessData["task_slice"]; present {
		t.Fatalf("flagless plan --json grew a task_slice member: %v", flaglessData)
	}
}

// ---- preservation: plain output, flagless JSON, exit codes -----------------

// The flagless/plain output carries none of the new keys: plain `show` and
// `show --task` text mode, and flagless `show --json` / `plan --json` task
// slice, stay exactly as before (additive-only JSON, S1.2/S3.2).
func TestIntentPrecisionPlainAndFlaglessOutputUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentFixtureManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	// show --task text mode: the route line plus the slice, no JSON keys.
	r := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "please build and compile")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.HasPrefix(r.stdout, "route: build\n") {
		t.Fatalf("plain show --task must open with the route line:\n%s", r.stdout)
	}
	for _, leak := range []string{"routes_declared", "matched_triggers", "context_route_triggers"} {
		if strings.Contains(r.stdout, leak) {
			t.Fatalf("plain output leaked the JSON key %q:\n%s", leak, r.stdout)
		}
	}
	r2 := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "please build and compile")
	if r2.stdout != r.stdout {
		t.Fatalf("plain show --task is not deterministic:\n%q\n%q", r.stdout, r2.stdout)
	}

	// Flagless show --json: no new keys in data.
	r = runIntentCLI(t, bin, repo, grants, state, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("show --json exit = %d", r.exit)
	}
	data := intentData(t, oneEnvelope(t, r))
	for _, key := range []string{"routes_declared", "matched_triggers"} {
		if _, present := data[key]; present {
			t.Fatalf("flagless show --json grew the key %q: %v", key, data)
		}
	}

	// Plain plan: the context routes line stays as before, no new key text.
	r = runIntentCLI(t, bin, repo, grants, state, "plan")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "context routes: build, release") {
		t.Fatalf("plain plan lost the context routes line:\n%s", r.stdout)
	}
	for _, leak := range []string{"routes_declared", "matched_triggers", "context_route_triggers"} {
		if strings.Contains(r.stdout, leak) {
			t.Fatalf("plain plan output leaked the JSON key %q:\n%s", leak, r.stdout)
		}
	}
	r2 = runIntentCLI(t, bin, repo, grants, state, "plan")
	if r2.stdout != r.stdout {
		t.Fatalf("plain plan is not deterministic:\n%q\n%q", r.stdout, r2.stdout)
	}
}

// An invalid manifest keeps its exit code and error code: the new keys never
// appear on the failure path (no new exit code, no new error code, S4.3).
func TestIntentPrecisionInvalidManifestKeepsExitAndErrorCode(t *testing.T) {
	bin := faustBin(t)
	manifest := strings.Replace(intentFixtureManifest,
		"sections: [commands.build]",
		"sections: [bogus]", 1)
	repo := fixtureRepo(t, manifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runIntentCLI(t, bin, repo, grants, state, "show", "--task", "build", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error envelope wrong: %s", r.stdout)
	}
	if env["data"] != nil {
		t.Fatalf("failure envelope must carry no data: %s", r.stdout)
	}
}

// ---- invariants 1, 2, 9: reads spawn nothing and write nothing --------------

// Across every new read surface the repository snapshot, the grants bytes and
// the state dir stay untouched: the inspectable routing surface executes
// nothing and writes nothing.
func TestIntentPrecisionReadsSpawnNothingAndWriteNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, intentFixtureManifest)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state") // must stay untouched

	repoBefore := snapshot(t, repo)
	for _, args := range [][]string{
		{"show", "--task", "please build and compile", "--json"},
		{"show", "--task", "water the plants"},
		{"plan", "--json"},
		{"plan", "--task", "please build and compile", "--json"},
		{"plan"},
	} {
		r := runIntentCLI(t, bin, repo, grants, state, args...)
		if r.exit != 0 {
			t.Fatalf("%v exit = %d (stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
		if r.stderr != "" {
			t.Fatalf("%v stderr = %q, want empty", args, r.stderr)
		}
	}

	repoAfter := snapshot(t, repo)
	if len(repoBefore) != len(repoAfter) {
		t.Fatalf("the reads changed the repository: %v vs %v", repoBefore, repoAfter)
	}
	for rel, before := range repoBefore {
		if repoAfter[rel] != before {
			t.Fatalf("the reads changed repository file %q", rel)
		}
	}
	if _, err := os.Stat(grants); !os.IsNotExist(err) {
		t.Fatalf("the reads created the grants file (%v)", err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("the reads created the state dir (%v)", err)
	}
}
