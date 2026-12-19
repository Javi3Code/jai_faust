package cli

// Tools and handoff CLI tests (T7 of the agent-toolbox batch, S1-S4): the
// tools allowlist and the handoff obligations render in `show` text,
// `--json` and `--agents-md`, travel inside a `--task` slice's budget via
// the `tools` section vocabulary, fail closed at exit 2 when the manifest
// violates them, and — the preservation gate — a manifest that declares
// neither section keeps every `show` output byte-identical. The AGENTS.md
// delivery modes (`--mode pointer|compiled`) are pinned here for their
// usage boundaries; the block bytes live in show_agents_md_test.go.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// toolsCLIMifest declares tools and handoff plus a route that carries the
// tools section inside its budget.
const toolsCLIMifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
  test: go test ./...
tools:
  allowed:
    - name: go
      why: builds and tests the tree
      cost: cheap
    - name: docker
      why: only when the service matrix is exercised
      cost: expensive
      when: services
  denied:
    - terraform
handoff:
  must_report:
    - changed_files
    - proof
    - assumptions
    - open_loops
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [tools]
      budget_tokens: 600
`

// --- show text ---------------------------------------------------------------

// The text render names every allowed tool with its cost (and when), the
// why documentation, and the denied list; the handoff obligations render as
// a checklist.
func TestShowTextRendersToolsAndHandoff(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, toolsCLIMifest)

	code, stdout := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	for _, want := range []string{
		"tools:",
		"- go (cheap): builds and tests the tree",
		"- docker (expensive, when services): only when the service matrix is exercised",
		"denied:",
		"- terraform",
		"handoff:",
		"must_report:",
		"- changed_files",
		"- proof",
		"- assumptions",
		"- open_loops",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("show text missing %q:\n%s", want, stdout)
		}
	}
}

// --- show --json ---------------------------------------------------------------

// The envelope carries the sections in data: tools.allowed with every
// optional field, tools.denied, handoff.must_report — one faust/v1
// document, deterministic.
func TestShowJSONCarriesToolsAndHandoff(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, toolsCLIMifest)

	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "show --json (tools)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	tools, _ := data["tools"].(map[string]any)
	if tools == nil {
		t.Fatalf("data.tools missing: %s", stdout)
	}
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 2 {
		t.Fatalf("data.tools.allowed = %v, want 2 entries", tools["allowed"])
	}
	go0, _ := allowed[0].(map[string]any)
	if go0["name"] != "go" || go0["why"] != "builds and tests the tree" || go0["cost"] != "cheap" {
		t.Fatalf("allowed[0] wrong: %v", go0)
	}
	if _, hasWhen := go0["when"]; hasWhen {
		t.Fatalf("allowed[0] must not carry an empty when: %v", go0)
	}
	dk, _ := allowed[1].(map[string]any)
	if dk["name"] != "docker" || dk["cost"] != "expensive" || dk["when"] != "services" {
		t.Fatalf("allowed[1] wrong: %v", dk)
	}
	denied, _ := tools["denied"].([]any)
	if len(denied) != 1 || denied[0] != "terraform" {
		t.Fatalf("tools.denied wrong: %v", tools["denied"])
	}
	handoff, _ := data["handoff"].(map[string]any)
	if handoff == nil {
		t.Fatalf("data.handoff missing: %s", stdout)
	}
	mustReport, _ := handoff["must_report"].([]any)
	if len(mustReport) != 4 || mustReport[0] != "changed_files" || mustReport[3] != "open_loops" {
		t.Fatalf("handoff.must_report wrong: %v", handoff["must_report"])
	}

	// Determinism: same invocation, same bytes.
	_, stdout2 := runCLI(t, "show", "--json", repo)
	if stdout != stdout2 {
		t.Fatalf("show --json not deterministic:\n%q\n%q", stdout, stdout2)
	}
}

// --- preservation gate ---------------------------------------------------------

// A manifest that declares neither tools nor handoff renders exactly what
// it rendered before the sections existed: byte-identical text and
// agents-md goldens pinned from HEAD behaviour, and a --json envelope
// whose data carries no tools/handoff keys at all.
func TestShowUndeclaredToolsPreserved(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, envelopeTestManifest)

	wantText := "demo (demo)\npurpose: A demo repository.\npath: .\n"
	code, got := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, got)
	}
	if got != wantText {
		t.Fatalf("undeclared-manifest text changed:\ngot:\n%s\nwant:\n%s", got, wantText)
	}

	wantAgents := "<!-- jai_faust:begin -->\n## jai_faust\n\nDegraded mode: the committed `jai_faust.yml` at the repository root is the contract to read directly when `jai_faust` is unavailable or reports `unknown_field`; machine grants are not in it. `jai_faust show --task \"<task>\"` with a task matching no route renders the whole contract.\n<!-- jai_faust:end -->\n"
	code, gotAgents := runCLI(t, "show", "--agents-md", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, gotAgents)
	}
	if gotAgents != wantAgents {
		t.Fatalf("undeclared-manifest agents-md changed:\ngot:\n%s\nwant:\n%s", gotAgents, wantAgents)
	}

	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "show --json (undeclared)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	if _, has := data["tools"]; has {
		t.Fatalf("undeclared manifest must not carry data.tools: %s", stdout)
	}
	if _, has := data["handoff"]; has {
		t.Fatalf("undeclared manifest must not carry data.handoff: %s", stdout)
	}
}

// --- --task slice carries tools inside the budget ---------------------------------

// A route declaring the tools section renders it inside its budget: the
// compact one-line form, no truncation when within budget.
func TestShowTaskToolsSection(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, toolsCLIMifest)

	code, stdout := runCLI(t, "show", "--task", "build it", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.HasPrefix(stdout, "route: build\n") {
		t.Fatalf("output must open with the selected route:\n%s", stdout)
	}
	for _, want := range []string{
		"tools.allowed: go (cheap), docker (expensive, when services)",
		"tools.denied: terraform",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("task slice missing %q:\n%s", want, stdout)
		}
	}
	// The slice stays within its declared budget.
	code, stdout = runCLI(t, "show", "--task", "build it", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	if data["over_budget"] != false || data["truncated"] != false {
		t.Fatalf("within-budget slice must not truncate: %v", data)
	}
	secs, _ := data["sections"].([]any)
	if len(secs) != 1 || secs[0] != "tools" {
		t.Fatalf("data.sections wrong: %v", data["sections"])
	}
}

// A tools slice over a small budget truncates and says so, never silently.
func TestShowTaskToolsBudgetTruncation(t *testing.T) {
	hermeticCLI(t)
	var b strings.Builder
	b.WriteString("version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: \".\"\n")
	b.WriteString("tools:\n  allowed:\n")
	for i := 0; i < 40; i++ {
		b.WriteString("    - name: tool" + fmt.Sprintf("%02d", i) + strings.Repeat("x", 30) + "\n      cost: cheap\n")
	}
	b.WriteString("context:\n  tasks:\n    - id: build\n      triggers: [build]\n      sections: [tools]\n      budget_tokens: 100\n")
	repo := envelopeFixtureRepo(t, b.String())

	code, stdout := runCLI(t, "show", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	if data["over_budget"] != true || data["truncated"] != true {
		t.Fatalf("over-budget tools slice must truncate: %v", data)
	}
	content, _ := data["content"].(string)
	if got := (len([]rune(content)) + 3) / 4; got > 100 {
		t.Fatalf("rendered content estimate = %d, must stay within the budget", got)
	}
}

// The tools section is a declared contract section: a route naming it
// validates (exit 0), and the unknown-section vocabulary message lists it.
func TestShowTaskToolsSectionVocabulary(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, toolsCLIMifest)
	code, _ := runCLI(t, "show", "--task", "build", repo)
	if code != 0 {
		t.Fatalf("sections: [tools] must validate, exit = %d", code)
	}

	// An unknown section still fails closed, and the message names tools.
	bad := strings.Replace(toolsCLIMifest, "sections: [tools]", "sections: [toolsx]", 1)
	badRepo := envelopeFixtureRepo(t, bad)
	code, stdout := runCLI(t, "show", "--task", "build", "--json", badRepo)
	if code != 2 {
		t.Fatalf("sections: [toolsx]: exit = %d, want 2\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	errObj, _ := doc["error"].(map[string]any)
	_ = errObj
	violations, _ := errObj["violations"].([]any)
	found := false
	for _, v := range violations {
		row, _ := v.(map[string]any)
		if row["code"] == "unknown_section" {
			msg, _ := row["message"].(string)
			if strings.Contains(msg, "tools") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("unknown_section message must name the tools section: %s", stdout)
	}
}

// --- fail-closed validation ------------------------------------------------------

// Every tools/handoff violation exits 2 with the named code on show and
// validate alike — the fail-closed decode path, never a silent skip.
func TestToolsHandoffValidationExit2(t *testing.T) {
	hermeticCLI(t)
	cases := []struct{ label, manifest, code string }{
		{"dup name", strings.Replace(toolsCLIMifest,
			"    - name: docker\n      why: only when the service matrix is exercised\n      cost: expensive\n      when: services\n",
			"    - name: go\n      cost: expensive\n", 1), "tool_name_dup"},
		{"missing name", strings.Replace(toolsCLIMifest,
			"    - name: go\n      why: builds and tests the tree\n      cost: cheap\n",
			"    - why: builds and tests the tree\n      cost: cheap\n", 1), "missing_field"},
		{"unknown cost", strings.Replace(toolsCLIMifest, "cost: cheap", "cost: verycheap", 1), "unknown_tool_cost"},
		{"unknown handoff item", strings.Replace(toolsCLIMifest, "- assumptions", "- vibes", 1), "unknown_handoff_item"},
	}
	for _, c := range cases {
		repo := envelopeFixtureRepo(t, c.manifest)
		code, stdout := runCLI(t, "show", "--json", repo)
		if code != 2 {
			t.Fatalf("%s: show exit = %d, want 2\nstdout:\n%s", c.label, code, stdout)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatal(err)
		}
		errObj, _ := doc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "config_invalid" {
			t.Fatalf("%s: envelope error wrong: %s", c.label, stdout)
		}
		violations, _ := errObj["violations"].([]any)
		found := false
		for _, v := range violations {
			row, _ := v.(map[string]any)
			if row["code"] == c.code {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: no %s violation: %s", c.label, c.code, stdout)
		}
		// The same manifest fails every other reader, too (fail-closed).
		if vcode, _ := runCLI(t, "validate", "--json", repo); vcode != 2 {
			t.Fatalf("%s: validate exit = %d, want 2", c.label, vcode)
		}
	}
}

// --- AGENTS.md delivery modes: usage boundaries -----------------------------------

// --mode belongs to show --agents-md alone: without --agents-md it is exit
// 1 usage; an invalid mode value is exit 1; --mode needs a value; and
// other commands reject the flag entirely.
func TestShowModeUsage(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, toolsCLIMifest)

	if code, _ := runCLI(t, "show", "--mode", "pointer", repo); code != 1 {
		t.Fatalf("show --mode pointer without --agents-md: exit = %d, want 1", code)
	}
	if code, _ := runCLI(t, "show", "--agents-md", "--mode", "bogus", repo); code != 1 {
		t.Fatalf("invalid mode value: exit = %d, want 1", code)
	}
	if code, _ := runCLI(t, "show", "--agents-md", "--mode", repo); code != 1 {
		t.Fatalf("valueless --mode: exit = %d, want 1", code)
	}
	if code, _ := runCLI(t, "validate", "--mode", "pointer", repo); code != 1 {
		t.Fatalf("validate --mode: exit = %d, want 1 (unknown flag)", code)
	}
	if code, _ := runCLI(t, "show", "--agents-md", "--mode", "pointer", "--json", repo); code != 1 {
		t.Fatalf("--agents-md --mode pointer --json: exit = %d, want 1 (agents-md/json conflict)", code)
	}
}

// The default mode is compiled: `show --agents-md` and
// `show --agents-md --mode compiled` are byte-identical, and pointer mode
// is a different block.
func TestShowModeCompiledIsDefault(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, toolsCLIMifest)

	code, def := runCLI(t, "show", "--agents-md", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, def)
	}
	code, compiled := runCLI(t, "show", "--agents-md", "--mode", "compiled", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, compiled)
	}
	if def != compiled {
		t.Fatalf("default must be compiled:\ndef:\n%s\ncompiled:\n%s", def, compiled)
	}
	code, pointer := runCLI(t, "show", "--agents-md", "--mode", "pointer", repo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, pointer)
	}
	if pointer == def {
		t.Fatalf("pointer mode must differ from compiled")
	}
	// Pointer mode is deterministic.
	_, pointer2 := runCLI(t, "show", "--agents-md", "--mode", "pointer", repo)
	if pointer != pointer2 {
		t.Fatalf("pointer mode not deterministic:\n%q\n%q", pointer, pointer2)
	}
}
