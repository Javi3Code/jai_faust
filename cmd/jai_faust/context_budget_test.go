package main

// Tests for the deterministic cost of the always-loaded AGENTS.md block
// (odd/tasks/faust-context-budget.md, S1-S3): `show --agents-md --cost`
// reports the estimateTokens value of the rendered block as exactly one
// factual stderr line while stdout stays byte-identical, and
// `init --agents-md --json` (including --dry-run) carries the additive
// data.agents_md_tokens_estimate. No LLM judgement, no tokenizer: the only
// source of the number is the documented estimateTokens approximation.

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// estimateTokens mirrors the documented approximation (internal/cli/show.go):
// one token per four characters (runes), deterministic and dependency-free.
func estimateTokens(s string) int { return (utf8.RuneCountInString(s) + 3) / 4 }

// ---- S1: show --agents-md --cost ------------------------------------------

// TestShowAgentsMDCostCompiled: stdout stays byte-identical to
// `show --agents-md`, and exactly one factual line goes to stderr,
// `tokens_estimate: N (mode: compiled)`, N the estimateTokens value of the
// rendered block (the note tail excluded). Pure read: nothing written,
// nothing spawned (invariant 9).
func TestShowAgentsMDCostCompiled(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)

	base := runFaust(t, bin, repo, "show", "--agents-md")
	if base.exit != 0 {
		t.Fatalf("show --agents-md exit = %d, want 0 (stderr: %q)", base.exit, base.stderr)
	}
	cost := runFaust(t, bin, repo, "show", "--agents-md", "--cost")
	if cost.exit != 0 {
		t.Fatalf("show --agents-md --cost exit = %d, want 0 (stdout: %q stderr: %q)", cost.exit, cost.stdout, cost.stderr)
	}
	if cost.stdout != base.stdout {
		t.Fatalf("--cost changed stdout:\nbase: %q\ncost: %q", base.stdout, cost.stdout)
	}
	// The rendered block ends with the end marker plus its newline; the
	// machine-state note that may follow it is printed after the block and is
	// never part of the block's cost.
	want := fmt.Sprintf("tokens_estimate: %d (mode: compiled)\n", estimateTokens(agentsBlockOf(t, base.stdout)+"\n"))
	if cost.stderr != want {
		t.Fatalf("stderr = %q, want exactly one line %q", cost.stderr, want)
	}
	// Pure read: the tree is untouched — no file written, no process spawned
	// (invariant 9: reads execute nothing and write nothing).
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowAgentsMDCostPointer: the same contract in pointer mode — the mode
// named on the line is the effective agentsMDBlockMode, and N is the
// estimate of the pointer block.
func TestShowAgentsMDCostPointer(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)

	base := runFaust(t, bin, repo, "show", "--agents-md", "--mode", "pointer")
	if base.exit != 0 {
		t.Fatalf("show --agents-md --mode pointer exit = %d, want 0 (stderr: %q)", base.exit, base.stderr)
	}
	cost := runFaust(t, bin, repo, "show", "--agents-md", "--mode", "pointer", "--cost")
	if cost.exit != 0 {
		t.Fatalf("show --agents-md --mode pointer --cost exit = %d, want 0 (stdout: %q stderr: %q)", cost.exit, cost.stdout, cost.stderr)
	}
	if cost.stdout != base.stdout {
		t.Fatalf("--cost changed stdout:\nbase: %q\ncost: %q", base.stdout, cost.stdout)
	}
	want := fmt.Sprintf("tokens_estimate: %d (mode: pointer)\n", estimateTokens(agentsBlockOf(t, base.stdout)+"\n"))
	if cost.stderr != want {
		t.Fatalf("stderr = %q, want exactly one line %q", cost.stderr, want)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowAgentsMDCostWithJSONIsUsageError: --cost is text-only. With --json
// it is a usage error (exit 1) that emits no JSON document; without
// --agents-md it is a usage error too (the flag governs the block alone, as
// --mode does). No new exit code, no new error code.
func TestShowAgentsMDCostWithJSONIsUsageError(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--agents-md", "--cost", "--json")
	if r.exit != 1 {
		t.Fatalf("show --agents-md --cost --json exit = %d, want 1 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("--cost --json must emit no JSON document, got: %q", r.stdout)
	}
	if r.stderr == "" {
		t.Fatal("--cost --json must report the usage error on stderr")
	}

	r2 := runFaust(t, bin, repo, "show", "--cost")
	if r2.exit != 1 {
		t.Fatalf("show --cost (without --agents-md) exit = %d, want 1 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	if r2.stdout != "" {
		t.Fatalf("show --cost without --agents-md must emit nothing on stdout, got: %q", r2.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowCostFlagRejectedOutsideShow pins the parse scope: --cost belongs to
// show alone; every other command keeps the plain unknown-flag refusal.
func TestShowCostFlagRejectedOutsideShow(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "validate", "--cost")
	if r.exit != 1 || !strings.Contains(r.stderr, "unknown flag: --cost") {
		t.Fatalf("validate --cost = %+v, want exit 1 with 'unknown flag: --cost'", r)
	}
}

// ---- S2: init --agents-md --json -------------------------------------------

// TestInitAgentsMDJSONTokensEstimate: the additive
// data.agents_md_tokens_estimate is present and > 0 with --agents-md, equals
// the estimateTokens value of the block init installed, rides after every
// pre-existing key, and survives the idempotent second run unchanged.
func TestInitAgentsMDJSONTokensEstimate(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)

	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--agents-md", "--json")
	if r.exit != 0 {
		t.Fatalf("init --agents-md --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	est, ok := data["agents_md_tokens_estimate"].(float64)
	if !ok || est <= 0 {
		t.Fatalf("data.agents_md_tokens_estimate = %v, want present and > 0", data["agents_md_tokens_estimate"])
	}
	block := readFileExact(t, filepath.Join(repo, "AGENTS.md"))
	if want := float64(estimateTokens(block)); est != want {
		t.Fatalf("agents_md_tokens_estimate = %v, want the estimate of the installed block (%v)", est, want)
	}
	// The new key rides after every pre-existing key: in the raw document it
	// appears after agents_md_changed, so no key changes name, type, meaning
	// or position. (The real-run envelope carries no agents_md_block — that
	// key is dry-run only — so agents_md_changed is the last pre-existing key
	// here; the dry-run test pins the position after agents_md_block.)
	ci := strings.Index(r.stdout, `"agents_md_changed":`)
	ti := strings.Index(r.stdout, `"agents_md_tokens_estimate":`)
	if ci < 0 || ti < ci {
		t.Fatalf("agents_md_tokens_estimate must ride after the pre-existing keys: %q", r.stdout)
	}

	// Idempotency: the second run is changed:false and carries the same
	// estimate; the installed block bytes are untouched.
	r2 := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--agents-md", "--json")
	if r2.exit != 0 {
		t.Fatalf("second init --agents-md --json exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	data2, _ := oneEnvelope(t, r2)["data"].(map[string]any)
	if data2["changed"] != false {
		t.Fatalf("second run changed = %v, want false", data2["changed"])
	}
	if data2["agents_md_tokens_estimate"] != est {
		t.Fatalf("second run agents_md_tokens_estimate = %v, want %v", data2["agents_md_tokens_estimate"], est)
	}
	if got := readFileExact(t, filepath.Join(repo, "AGENTS.md")); got != block {
		t.Fatalf("second run changed the installed block")
	}
	assertNoLitter(t, repo)
}

// TestInitAgentsMDDryRunJSONTokensEstimate: --dry-run carries the same key,
// equal to the estimate of the block it would install (data.agents_md_block),
// and writes nothing.
func TestInitAgentsMDDryRunJSONTokensEstimate(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--agents-md", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("init --agents-md --dry-run --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	est, ok := data["agents_md_tokens_estimate"].(float64)
	if !ok || est <= 0 {
		t.Fatalf("dry-run data.agents_md_tokens_estimate = %v, want present and > 0", data["agents_md_tokens_estimate"])
	}
	block, _ := data["agents_md_block"].(string)
	if want := float64(estimateTokens(block)); est != want {
		t.Fatalf("dry-run agents_md_tokens_estimate = %v, want the estimate of the block it would install (%v)", est, want)
	}
	// The new key rides after every pre-existing key: in the dry-run envelope
	// it appears after agents_md_block, the last pre-existing key.
	bi := strings.Index(r.stdout, `"agents_md_block":`)
	ti := strings.Index(r.stdout, `"agents_md_tokens_estimate":`)
	if bi < 0 || ti < bi {
		t.Fatalf("agents_md_tokens_estimate must ride after agents_md_block: %q", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestInitJSONWithoutAgentsMDHasNoTokensEstimate: the key is absent without
// --agents-md — the plain init envelope is byte-identical to what it was.
func TestInitJSONWithoutAgentsMDHasNoTokensEstimate(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)

	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose, "--json")
	if r.exit != 0 {
		t.Fatalf("init --json exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, _ := oneEnvelope(t, r)["data"].(map[string]any)
	if _, present := data["agents_md_tokens_estimate"]; present {
		t.Fatalf("agents_md_tokens_estimate must be absent without --agents-md: %v", data)
	}
	if strings.Contains(r.stdout, "agents_md_tokens_estimate") {
		t.Fatalf("plain init --json must not carry the key: %q", r.stdout)
	}
}

// ---- S2/S3 (agent contract ergonomics): route hints and rule composition --
//
// context.tasks routes gain two additive optional fields: hints ([]string,
// text for the harness to read — never an injected prompt, never executed,
// never interactive) and rules ([]string of existing deny_classes ids whose
// declared why text composes into the rendered slice). Both are read-only:
// guard verdicts and the always-blocked tier are unchanged.

// taskRouteManifest declares a route with hints and a rule composing the
// declared why of a boundary entry that matches the agent_config class.
const taskRouteManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

boundaries:
  deny_classes:
    - agent_config
  deny_paths:
    - pattern: "AGENTS.md"
      why: agent instructions are owned by the platform team

context:
  tasks:
    - id: edit-agent
      triggers:
        - agent
      sections:
        - boundaries
      hints:
        - read AGENTS.md before editing
        - do not touch .claude without review
      rules:
        - agent_config
`

// TestShowTaskHintsAndRulesRender: a matched route renders its hints as text
// (one `hint: <text>` line each, after the composed rules) and composes the
// matching declared why text of its rules; --json carries the hints
// additively (data.hints) and the composed text inside content. Pure read.
func TestShowTaskHintsAndRulesRender(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, taskRouteManifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "show", "--task", "edit the agent config")
	if r.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{
		"route: edit-agent",
		"rules.agent_config AGENTS.md: agent instructions are owned by the platform team",
		"hint: read AGENTS.md before editing",
		"hint: do not touch .claude without review",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("show --task text = %q, want it to contain %q", r.stdout, want)
		}
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	rj := runFaust(t, bin, repo, "show", "--task", "edit the agent config", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data["route"] != "edit-agent" {
		t.Fatalf("data.route = %v, want edit-agent", data["route"])
	}
	hints, ok := data["hints"].([]any)
	if !ok || len(hints) != 2 {
		t.Fatalf("data.hints = %v, want the two declared hints", data["hints"])
	}
	if hints[0] != "read AGENTS.md before editing" || hints[1] != "do not touch .claude without review" {
		t.Fatalf("data.hints = %v, want the declared hints in declaration order", hints)
	}
	content, _ := data["content"].(string)
	if !strings.Contains(content, "rules.agent_config AGENTS.md: agent instructions are owned by the platform team") {
		t.Fatalf("data.content = %q, want it to carry the composed rule why", content)
	}
	if !strings.Contains(content, "hint: read AGENTS.md before editing") {
		t.Fatalf("data.content = %q, want it to carry the hints", content)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowTaskHintsOverBudgetTruncated: hints participate in the route's
// budget and truncation: an over-budget slice truncates at the budget and
// reports it, exactly as the existing route rendering does — never silently.
func TestShowTaskHintsOverBudgetTruncated(t *testing.T) {
	bin := faustBin(t)
	long := strings.Repeat("x", 200)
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
        - "` + long + `"
        - "` + long + `"
`
	repo := fixtureRepo(t, manifest)

	rj := runFaust(t, bin, repo, "show", "--task", "fat task", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data["over_budget"] != true || data["truncated"] != true {
		t.Fatalf("over_budget/truncated = %v/%v, want both true", data["over_budget"], data["truncated"])
	}
	if data["budget_tokens"] != float64(100) {
		t.Fatalf("budget_tokens = %v, want 100", data["budget_tokens"])
	}
	est, _ := data["tokens_estimate"].(float64)
	if est <= 100 {
		t.Fatalf("tokens_estimate = %v, want > 100 (the pre-truncation cost)", est)
	}
	content, _ := data["content"].(string)
	if got := estimateTokens(content); got > 100 {
		t.Fatalf("truncated content costs %d tokens, want <= 100", got)
	}

	rt := runFaust(t, bin, repo, "show", "--task", "fat task")
	if rt.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stderr: %q)", rt.exit, rt.stderr)
	}
	if !strings.Contains(rt.stdout, "[truncated: slice exceeded the 100-token budget]") {
		t.Fatalf("text mode = %q, want the truncation report", rt.stdout)
	}
}

// TestShowTaskNoRouteMatchHasNoHints: a task matching no route falls back to
// the documented default (the full render marked route: none); the additive
// hints key is absent — no route answered, so no route's hints ride.
func TestShowTaskNoRouteMatchHasNoHints(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, taskRouteManifest)

	rj := runFaust(t, bin, repo, "show", "--task", "zzz-no-match", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data["route"] != "none" {
		t.Fatalf("data.route = %v, want none", data["route"])
	}
	if _, present := data["hints"]; present {
		t.Fatalf("data.hints present on route: none: %v", data["hints"])
	}
	if data["truncated"] != false {
		t.Fatalf("truncated = %v, want false", data["truncated"])
	}
	content, _ := data["content"].(string)
	if content == "" {
		t.Fatalf("route: none fallback content is empty")
	}
}

// TestShowTaskRulesUnknownClassExit2: a rules entry outside the documented
// deny_classes set reuses the existing unknown_class validation error:
// exit 2 at decode, fail-closed — and the rejected manifest stays
// byte-identical. No new exit code, no new error-code name.
func TestShowTaskRulesUnknownClassExit2(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: bad-rule
      triggers:
        - bad
      sections:
        - boundaries
      rules:
        - not_a_class
`
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("validate exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "unknown_class") {
		t.Fatalf("stdout = %q, want it to name unknown_class", r.stdout)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 {
		t.Fatalf("validate --json exit = %d, want 2 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	if env["data"] != nil {
		t.Fatalf("data must be null on failure: %v", env["data"])
	}
	errObj, _ := env["error"].(map[string]any)
	violations, _ := errObj["violations"].([]any)
	if len(violations) == 0 {
		t.Fatalf("failure carries no violations: %v", env["error"])
	}
	first, _ := violations[0].(map[string]any)
	if first["code"] != "unknown_class" {
		t.Fatalf("violations[0].code = %v, want unknown_class", first["code"])
	}
	assertSnapshotUnchanged(t, repo, before)
}

// TestShowTaskRouteWithoutHintsOrRulesOmitsKeys: a route that declares
// neither hints nor rules keeps both additive keys out of --json and both
// renderings out of the slice — an undeclared route's bytes do not move.
func TestShowTaskRouteWithoutHintsOrRulesOmitsKeys(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

context:
  tasks:
    - id: plain
      triggers:
        - plain
      sections:
        - boundaries
`
	repo := fixtureRepo(t, manifest)

	rj := runFaust(t, bin, repo, "show", "--task", "plain task", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task --json exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	env := oneEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if _, present := data["hints"]; present {
		t.Fatalf("data.hints present for a route that declares none: %v", data["hints"])
	}
	content, _ := data["content"].(string)
	if strings.Contains(content, "hint:") || strings.Contains(content, "rules.") {
		t.Fatalf("slice content = %q, want no hint or rule lines", content)
	}
}

// TestShowTaskRulesComposeSpecificEntry (T5, S3): a specific declared
// boundary entry composes its rule line. The class glob (.git/hooks/**) is
// the pattern and the declared entry the path being matched — the
// codebase's class-matching convention (internal/cli/diff.go, detect.go) —
// and the declared entry is also tried as the pattern, so a `**` entry does
// not regress. Declaration order, why-only rendering and exit codes hold.
func TestShowTaskRulesComposeSpecificEntry(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."

boundaries:
  deny_classes:
    - git_hooks
  deny_paths:
    - pattern: ".git/hooks/pre-commit"
      why: the pre-commit hook is owned by CI

context:
  tasks:
    - id: hooks
      triggers: [hook]
      sections: [boundaries]
      rules:
        - git_hooks
`
	repo := fixtureRepo(t, manifest)
	rj := runFaust(t, bin, repo, "show", "--task", "hook task", "--json")
	if rj.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stdout: %q)", rj.exit, rj.stdout)
	}
	content, _ := oneEnvelope(t, rj)["data"].(map[string]any)["content"].(string)
	if !strings.Contains(content, "rules.git_hooks .git/hooks/pre-commit: the pre-commit hook is owned by CI") {
		t.Fatalf("slice content = %q, want the specific entry's why composed", content)
	}
}
