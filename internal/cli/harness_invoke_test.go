package cli

// The harness-side invocation contract (faust-open-loops T6/S6, E3): the
// probabilistic (llm) stage may carry the deterministic invocation plan the
// harness executes — endpoint, prompt and budget_tokens. The contract is
// data: the plan is emitted on the JSON faces of `show` and `session` ONLY
// (the data.harness stage face), deterministically — stable key order, same
// input → same bytes — and jai_faust never calls a model, never spawns and
// never opens a socket to serve it. These tests pin, through the public
// interface (Main):
//
//   (a) the invocation plan is emitted on the show face for a fixture
//       manifest whose llm stage carries endpoint/prompt/budget_tokens;
//   (b) absent plan members are omitted (omitempty, never empty strings);
//   (c) an unknown member under a stage fails closed exit 2 (unknown_field),
//       unchanged by the plan members;
//   (d) the emission path is pure data: the harness source files import no
//       network/process package (by construction) and a stage whose endpoint
//       points at a dead port still serves exit 0 with the plan present
//       (behavioral: no HTTP attempt is made);
//   (e) the session face carries the same stage face as the show face
//       (parity).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// harnessInvokeManifest declares one deterministic stage and one
// probabilistic stage carrying the full invocation plan.
const harnessInvokeManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
harness:
  - kind: deterministic
    gate: guard
  - kind: probabilistic
    stage: llm
    endpoint: http://127.0.0.1:8000
    prompt: summarize the diff
    budget_tokens: 2000
`

// harnessInvokeManifestNoPlan is the same surface without any plan member:
// the omitempty preservation floor.
const harnessInvokeManifestNoPlan = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
harness:
  - kind: probabilistic
    stage: llm
`

// invokeHarnessFace extracts data.harness from a faust/v1 envelope as raw
// JSON values (map-based: the test compiles and fails behaviorally before
// the face carries the plan members).
func invokeHarnessFace(t *testing.T, stdout string) []map[string]any {
	t.Helper()
	var env struct {
		Data struct {
			Harness []map[string]any `json:"harness"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	return env.Data.Harness
}

// --- (a) the plan is emitted on the show face --------------------------------

func TestHarnessInvocationPlanShowJSON(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessInvokeManifest)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	stages := invokeHarnessFace(t, out)
	if len(stages) != 2 {
		t.Fatalf("data.harness = %s, want 2 stages:\n%s", out, out)
	}
	// The deterministic stage carries no plan member.
	for _, key := range []string{"endpoint", "prompt", "budget_tokens"} {
		if _, present := stages[0][key]; present {
			t.Fatalf("deterministic stage carries %q: %v", key, stages[0])
		}
	}
	// The llm stage carries the plan, verbatim.
	plan := stages[1]
	if plan["kind"] != "probabilistic" || plan["stage"] != "llm" {
		t.Fatalf("harness[1] = %v, want probabilistic/llm", plan)
	}
	if plan["endpoint"] != "http://127.0.0.1:8000" {
		t.Fatalf("endpoint = %v, want the declared endpoint", plan["endpoint"])
	}
	if plan["prompt"] != "summarize the diff" {
		t.Fatalf("prompt = %v, want the declared prompt", plan["prompt"])
	}
	if plan["budget_tokens"] != float64(2000) {
		t.Fatalf("budget_tokens = %v, want 2000", plan["budget_tokens"])
	}
	// Determinism: same input → same bytes.
	code, out2 := runCLI(t, "show", "--json", repo)
	if code != 0 || out2 != out {
		t.Fatalf("show --json is not deterministic (exit %d):\nA: %s\nB: %s", code, out, out2)
	}
}

// --- (b) absent plan members are omitted -------------------------------------

func TestHarnessInvocationPlanAbsentMembersOmitted(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessInvokeManifestNoPlan)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	stages := invokeHarnessFace(t, out)
	if len(stages) != 1 {
		t.Fatalf("data.harness = %s, want 1 stage:\n%s", out, out)
	}
	for _, key := range []string{"endpoint", "prompt", "budget_tokens"} {
		if _, present := stages[0][key]; present {
			t.Fatalf("an undeclared plan member must be omitted, not empty: %q present in %v", key, stages[0])
		}
	}
	// No empty-string rendering of the plan members either.
	for _, bad := range []string{`"endpoint":""`, `"prompt":""`, `"budget_tokens":""`} {
		if strings.Contains(out, bad) {
			t.Fatalf("show --json must not render %s:\n%s", bad, out)
		}
	}
}

// --- (c) unknown member under a stage: exit 2, unchanged ---------------------

func TestHarnessInvocationPlanUnknownMemberExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(harnessInvokeManifest,
		"    budget_tokens: 2000\n", "    budget_tokens: 2000\n    bogus: yes\n", 1))

	for _, args := range [][]string{
		{"validate", "--json", repo},
		{"show", "--json", repo},
		{"session", "--json", repo},
	} {
		code, out := runCLI(t, args...)
		if code != 2 {
			t.Fatalf("%v: exit = %d, want 2\n%s", args, code, out)
		}
		if !strings.Contains(out, "unknown_field") {
			t.Fatalf("%v: the failure must name unknown_field:\n%s", args, out)
		}
	}
}

// --- (d) the emission path is pure data ---------------------------------------

// TestHarnessInvocationPlanIsPureData pins the DECLARED-ONLY contract by
// construction and by behavior:
//
//   - the two harness source files (the manifest member and the face
//     emission) import no network or process package and contain no HTTP,
//     dial, listen or spawn token — the emission function takes no client
//     and cannot make a request even in principle;
//   - behaviorally, a stage whose endpoint points at the dead port 9 still
//     serves show --json exit 0 with the plan present: no connection is
//     attempted (a real attempt would fail or hang, never exit 0 with the
//     plan rendered).
func TestHarnessInvocationPlanIsPureData(t *testing.T) {
	// By construction: scan the emission path's own sources.
	for _, src := range []string{"harness.go", filepath.Join("..", "manifest", "harness.go")} {
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatalf("read %s: %v", src, err)
		}
		text := string(data)
		for _, forbidden := range []string{
			"net/http", "os/exec", "exec.Command", "http.Get", "http.Post",
			"http.Client", "Dial(", "Listen(", "grpc",
		} {
			if strings.Contains(text, forbidden) {
				t.Errorf("%s contains %q: the invocation plan is pure data — the emission path may not import or call a network or process surface", src, forbidden)
			}
		}
	}

	// By behavior: the dead-port endpoint changes nothing.
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(harnessInvokeManifest,
		"endpoint: http://127.0.0.1:8000", "endpoint: http://127.0.0.1:9", 1))
	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (the plan is data: no connection is attempted):\n%s", code, out)
	}
	stages := invokeHarnessFace(t, out)
	if len(stages) != 2 || stages[1]["endpoint"] != "http://127.0.0.1:9" {
		t.Fatalf("the plan must render verbatim, untouched:\n%s", out)
	}
}

// --- (e) session face parity with the show face --------------------------------

func TestHarnessInvocationPlanSessionParity(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessInvokeManifest)

	codeShow, outShow := runCLI(t, "show", "--json", repo)
	if codeShow != 0 {
		t.Fatalf("show --json exit = %d, want 0\n%s", codeShow, outShow)
	}
	codeSession, outSession := runCLI(t, "session", "--json", repo)
	if codeSession != 0 {
		t.Fatalf("session --json exit = %d, want 0\n%s", codeSession, outSession)
	}
	showStages := invokeHarnessFace(t, outShow)
	sessionStages := invokeHarnessFace(t, outSession)
	if !reflect.DeepEqual(showStages, sessionStages) {
		t.Fatalf("session face must carry the same stage face as the show face:\nshow:    %v\nsession: %v", showStages, sessionStages)
	}
	// The plan is present on both faces.
	if len(sessionStages) != 2 || sessionStages[1]["endpoint"] != "http://127.0.0.1:8000" ||
		sessionStages[1]["prompt"] != "summarize the diff" ||
		sessionStages[1]["budget_tokens"] != float64(2000) {
		t.Fatalf("session face must carry the invocation plan: %v", sessionStages)
	}
}
