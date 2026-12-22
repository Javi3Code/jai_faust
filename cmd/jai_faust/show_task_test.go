package main

// T6 hardening tests (odd/tasks/faust-agent-contract-ergonomics, T6, S1-S3):
//
//   H1 — line safety: declared free text interpolated into the line-oriented
//        task-slice text (tooling.agents name/why/when, route hints, composed
//        rule why) is flattened with the existing agentsLineSafe helper, so one
//        declaration stays one line and an embedded newline can never forge
//        extra contract lines. The JSON faces keep the verbatim values.
//   H2 — bounded hints: data.hints carries only the hints actually emitted in
//        the budgeted content; hints cut by truncation do not ride, so the
//        JSON face gets the same budget protection as the text.
//   H3 — lossy tooling face: the task-slice tooling line renders a declared
//        `when` on the same line (`tooling.agents: <name> (<why>) when: <when>`);
//        an agent without `when` keeps the previous format.
//
// All three are read-only renderings: no guard or envelope logic, no new exit
// code, no JSON field rename or type change.

import (
	"strings"
	"testing"
)

// countLinesWithPrefix counts the output lines that start with prefix.
func countLinesWithPrefix(out, prefix string) int {
	n := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, prefix) {
			n++
		}
	}
	return n
}

// hardeningManifest declares every value H1 touches with an embedded newline
// (YAML double-quoted \n): an agent name/why/when, a route hint and a rule
// why. The route renders the tooling and boundaries sections, composes the
// agent_config rule and carries the hint.
const hardeningManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

boundaries:
  deny_classes:
    - agent_config
  deny_paths:
    - pattern: "AGENTS.md"
      why: "owned by platform\nforged: injected line"

tooling:
  agents:
    - name: "agent\nforged: injected line"
      why: "why one\nforged: injected line"
      when: "when one\nforged: injected line"

context:
  tasks:
    - id: edit-agent
      triggers:
        - agent
      sections:
        - tooling
        - boundaries
      hints:
        - "hint one\nforged: injected line"
      rules:
        - agent_config
`

// TestShowTaskFlattensDeclaredFreeText (H1): a declared value carrying an
// embedded newline never forges an extra contract line — the agent line, the
// hint line and the composed rule line each stay exactly one line — while the
// JSON faces keep the verbatim values (data.hints carries the declared hint
// with its newline; plain show --json keeps the agent name verbatim).
func TestShowTaskFlattensDeclaredFreeText(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, hardeningManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--task", "edit the agent config")
	if r.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	// One declaration, one line: the forged text rides inside its own line,
	// flattened, never as a line of its own.
	if got := countLinesWithPrefix(r.stdout, "tooling.agents: "); got != 1 {
		t.Fatalf("tooling.agents lines = %d, want 1 (stdout: %q)", got, r.stdout)
	}
	if got := countLinesWithPrefix(r.stdout, "hint: "); got != 1 {
		t.Fatalf("hint lines = %d, want 1 (stdout: %q)", got, r.stdout)
	}
	if got := countLinesWithPrefix(r.stdout, "rules."); got != 1 {
		t.Fatalf("rules lines = %d, want 1 (stdout: %q)", got, r.stdout)
	}
	for _, line := range strings.Split(r.stdout, "\n") {
		if line == "forged: injected line" {
			t.Fatalf("an embedded newline forged a contract line: %q", r.stdout)
		}
	}
	// The flattened values are present, on their own lines.
	for _, want := range []string{
		"tooling.agents: agent forged: injected line (why one forged: injected line) when: when one forged: injected line",
		"hint: hint one forged: injected line",
		"rules.agent_config AGENTS.md: owned by platform forged: injected line",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("show --task text = %q, want it to contain %q", r.stdout, want)
		}
	}

	// The JSON face keeps the verbatim values: data.hints carries the declared
	// hint with its newline, and the slice content carries the flattened line.
	rj := runFaust(t, bin, repo, "show", "--task", "edit the agent config", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	data, _ := oneEnvelope(t, rj)["data"].(map[string]any)
	hints, ok := data["hints"].([]any)
	if !ok || len(hints) != 1 {
		t.Fatalf("data.hints = %v, want the one declared hint", data["hints"])
	}
	if hints[0] != "hint one\nforged: injected line" {
		t.Fatalf("data.hints[0] = %q, want the verbatim declared hint with its newline", hints[0])
	}
	content, _ := data["content"].(string)
	if !strings.Contains(content, "hint: hint one forged: injected line\n") {
		t.Fatalf("data.content = %q, want the flattened hint line", content)
	}
	if strings.Contains(content, "platform\nforged") {
		t.Fatalf("data.content = %q, want the rule why flattened, not verbatim", content)
	}

	// Plain show --json keeps the agent declarations verbatim (the JSON face
	// is never flattened).
	rpj := runFaust(t, bin, repo, "show", "--json")
	if rpj.exit != 0 {
		t.Fatalf("show --json exit = %d, want 0 (stdout: %q)", rpj.exit, rpj.stdout)
	}
	pdata, _ := oneEnvelope(t, rpj)["data"].(map[string]any)
	tooling, _ := pdata["tooling"].(map[string]any)
	agents, ok := tooling["agents"].([]any)
	if !ok || len(agents) != 1 {
		t.Fatalf("data.tooling.agents = %v, want one entry", tooling["agents"])
	}
	first, _ := agents[0].(map[string]any)
	if first["name"] != "agent\nforged: injected line" {
		t.Fatalf("agents[0].name = %q, want the verbatim declared name", first["name"])
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowTaskDataHintsEmittedOnly (H2): data.hints carries only the hints
// actually emitted in the budgeted content. An over-budget route whose first
// hint fits and whose second is cut by truncation carries only the first; a
// route whose only hint is cut carries no hints key at all (the additive
// omitempty shape holds). over_budget/truncated and declaration order are
// unchanged.
func TestShowTaskDataHintsEmittedOnly(t *testing.T) {
	bin := faustBin(t)
	long := strings.Repeat("x", 500)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: fat
      triggers:
        - fat
      sections:
        - boundaries
      budget_tokens: 100
      hints:
        - short hint
        - "` + long + `"
`
	repo := fixtureRepo(t, manifest)

	rj := runFaust(t, bin, repo, "show", "--task", "fat task", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	data, _ := oneEnvelope(t, rj)["data"].(map[string]any)
	if data["over_budget"] != true || data["truncated"] != true {
		t.Fatalf("over_budget/truncated = %v/%v, want both true", data["over_budget"], data["truncated"])
	}
	hints, ok := data["hints"].([]any)
	if !ok || len(hints) != 1 || hints[0] != "short hint" {
		t.Fatalf("data.hints = %v, want only the emitted hint [short hint]", data["hints"])
	}
	content, _ := data["content"].(string)
	if !strings.Contains(content, "hint: short hint\n") {
		t.Fatalf("data.content = %q, want the emitted hint line", content)
	}
	if strings.Contains(content, "hint: "+long) {
		t.Fatalf("data.content = %q, want the truncated hint absent", content)
	}

	// A route whose only hint is cut by truncation carries no hints key: the
	// key stays omitted exactly as for a route that declares none.
	allCut := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: fat
      triggers:
        - fat
      sections:
        - boundaries
      budget_tokens: 100
      hints:
        - "` + long + `"
`
	repo2 := fixtureRepo(t, allCut)
	rj2 := runFaust(t, bin, repo2, "show", "--task", "fat task", "--json")
	if rj2.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj2.exit, rj2.stdout)
	}
	data2, _ := oneEnvelope(t, rj2)["data"].(map[string]any)
	if data2["truncated"] != true {
		t.Fatalf("truncated = %v, want true", data2["truncated"])
	}
	if _, present := data2["hints"]; present {
		t.Fatalf("data.hints present when truncation emitted no hint: %v", data2["hints"])
	}
}

// TestShowTaskToolingAgentsWhenRendered (H3): the task-slice tooling line
// renders a declared `when` on the same line — `tooling.agents: <name>
// (<why>) when: <when>` — and an agent without `when` keeps the previous
// format. Declaration order and budget behaviour are unchanged.
func TestShowTaskToolingAgentsWhenRendered(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

tooling:
  agents:
    - name: alpha
      why: first
      when: during builds
    - name: beta
      why: second

context:
  tasks:
    - id: build
      triggers:
        - build
      sections:
        - tooling
`
	repo := fixtureRepo(t, manifest)

	r := runFaust(t, bin, repo, "show", "--task", "build task")
	if r.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "tooling.agents: alpha (first) when: during builds\n") {
		t.Fatalf("show --task text = %q, want the when rendered on the agent line", r.stdout)
	}
	if !strings.Contains(r.stdout, "tooling.agents: beta (second)\n") {
		t.Fatalf("show --task text = %q, want the when-less agent to keep the previous format", r.stdout)
	}
	if strings.Contains(r.stdout, "beta (second) when") {
		t.Fatalf("show --task text = %q, want no when suffix for an agent that declares none", r.stdout)
	}

	rj := runFaust(t, bin, repo, "show", "--task", "build task", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	content, _ := oneEnvelope(t, rj)["data"].(map[string]any)["content"].(string)
	if !strings.Contains(content, "tooling.agents: alpha (first) when: during builds\n") ||
		!strings.Contains(content, "tooling.agents: beta (second)\n") {
		t.Fatalf("data.content = %q, want both agent lines with the when on the first", content)
	}
}
