package cli

// Session task-slice tests (faust-audit-backlog T2, S2): the additive
// `--task "<task>"` flag of `jai_faust session [path]`. With the flag, the
// --json data carries an extra `task_slice` object selected through the SAME
// route selection rule and budget/truncation `show --task` uses
// (manifest.SelectTaskRoute*), mapping the declared section names
// (boundaries→rules, tools→tools, tooling→subagents, context→prompts) onto
// the resolved Session; capabilities and contract_generation are always
// retained because they are authorization facts; unmatched sections are empty
// arrays. Without the flag the output is byte-identical to today. Exit codes
// stay 0/1/2/3; read-only, no spawn/network/write.
//
// Every test keeps its state in t.TempDir() through hermeticCLI /
// envelopeFixtureRepo, so the machine config and the grants file never touch
// the real home directory.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/session"
)

// sessionTaskManifest declares the four mappable sections plus a route that
// declares all of them under an explicit budget.
const sessionTaskManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - "secret/**"
  deny_commands:
    - "rm -rf /"
tools:
  allowed:
    - name: rg
      why: fast search
      cost: cheap
      when: always
  denied:
    - curl
tooling:
  agents:
    - name: helper
      why: helps with tasks
prompts:
  - id: p-always
    triggers: ["anything"]
    when: always
    text: "always text"
context:
  tasks:
    - id: build
      triggers: [build, compile]
      sections: [boundaries, tools, tooling, context]
      budget_tokens: 1000
`

// sessionTaskManifestPlain is the same manifest without the context block:
// the preservation comparison for the flagless output.
const sessionTaskManifestPlain = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - "secret/**"
  deny_commands:
    - "rm -rf /"
tools:
  allowed:
    - name: rg
      why: fast search
      cost: cheap
      when: always
  denied:
    - curl
tooling:
  agents:
    - name: helper
      why: helps with tasks
prompts:
  - id: p-always
    triggers: ["anything"]
    when: always
    text: "always text"
`

// --- runtime-derived truncation budgets (S1, faust-ci-env-tests) -----------

// sessionTaskProbeBudget is the budget the probe fixture is served under:
// far above any plausible measurement, so the slice is always served
// untruncated and its measurement is the fixture's natural size.
const sessionTaskProbeBudget = 1000000

// sessionTaskBudgetMarginTokens is the slack every anchored derived budget
// keeps from the window edge it is anchored to. The probe measures the slice
// as served under the probe budget (different budget digits, zeroed estimate
// and flags), while the assertion run serves the derived budget with the
// real estimate and flags: the two serializations differ by a few tokens.
// The margin absorbs that drift so a derived budget never lands on a window
// edge.
const sessionTaskBudgetMarginTokens = 8

// sessionTaskSliceProbe holds the measurements of the untruncated serialized
// task slice of one fixture, all of the FINAL serialized form (the exact
// bytes the JSON face serves), so a test can derive its truncation budget at
// runtime instead of hardcoding one. Every field comes from the one
// measurement function measureSessionTaskSlice: content is the marginal
// serialized cost of the content member — the difference of the whole and
// the content-emptied measurements — never a mixed estimateTokens reading.
type sessionTaskSliceProbe struct {
	full     int // the whole untruncated slice, content included
	retained int // the slice with the content emptied (authorization facts + mapped sections)
	content  int // the marginal serialized cost of the content member (full - retained)
}

// probeSessionTaskSlice measures the fixture repo AS SERVED under its probe
// budget — the same repo the assertion run reuses, so the provenance paths
// (and every other byte the slice carries) are identical between measurement
// and assertion. The serialized slice carries the provenance paths of
// t.TempDir(), whose length varies between hosts (a long local temp path and
// a short CI runner path measure differently), so a hardcoded budget paired
// with a truncation assertion is environment-dependent: the same fixture can
// truncate on one host and fit under the budget on another. Tests derive
// their budget from these measurements instead.
func probeSessionTaskSlice(t *testing.T, repo, task string) sessionTaskSliceProbe {
	t.Helper()
	code, stdout := runCLI(t, "session", "--task", task, "--json", repo)
	if code != 0 {
		t.Fatalf("probe: exit = %d, want 0\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			TaskSlice *sessionTaskSlice `json:"task_slice"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	ts := doc.Data.TaskSlice
	if ts == nil {
		t.Fatalf("probe: data.task_slice missing: %s", stdout)
	}
	if ts.Truncated {
		t.Fatalf("probe: the slice must be served untruncated under the probe budget %d: %v", sessionTaskProbeBudget, ts)
	}
	// The untruncated slice must ALSO be under budget (R3-probe-budget-not-asserted-underbudget):
	// an anomalous serving result (over budget yet untruncated) must never
	// silently feed the derived budgets.
	if ts.OverBudget {
		t.Fatalf("probe: the slice must be served under budget (over_budget = false) under the probe budget %d: %v", sessionTaskProbeBudget, ts)
	}
	// Mirror the production first measurement: the estimate and the flags
	// ride the slice only after it is measured.
	full := *ts
	full.TokensEstimate = 0
	full.OverBudget = false
	full.Truncated = false
	retained := full
	retained.Content = ""
	fullMeasure := measureSessionTaskSlice(full)
	retainedMeasure := measureSessionTaskSlice(retained)
	return sessionTaskSliceProbe{
		full:     fullMeasure,
		retained: retainedMeasure,
		content:  fullMeasure - retainedMeasure,
	}
}

// replaceManifestBudget rewrites the declared route budget of a manifest
// fixture, anchored on the full line: the digits must be followed by the
// line end, so a value can never match as a numeric prefix of another
// (rewriting 100 must not touch budget_tokens: 1000).
func replaceManifestBudget(t *testing.T, manifestYAML string, oldBudget, newBudget int) string {
	t.Helper()
	out := strings.Replace(manifestYAML,
		fmt.Sprintf("budget_tokens: %d\n", oldBudget),
		fmt.Sprintf("budget_tokens: %d\n", newBudget), 1)
	if out == manifestYAML {
		t.Fatalf("fixture does not declare budget_tokens: %d", oldBudget)
	}
	return out
}

// rewriteFixtureManifest replaces the manifest of an existing fixture repo in
// place: the repo path — and every provenance path the slice carries — stays
// identical between the probe measurement and the assertion run.
func rewriteFixtureManifest(t *testing.T, repo, manifestYAML string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, session.ManifestFileName), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
}

// derivedTightBudget returns a budget anchored at the retained-members
// measurement plus the margin, inside the window [retained, full): below the
// whole slice the route truncates, at or above the retained members the
// served slice converges within the budget (over_budget false). The second
// return value reports whether the window is wide enough for the anchored
// margin (R3-tight-budget-degenerate-window): when it is not — a degenerate
// window, full - retained <= margin — no budget inside the window separates
// the windows robustly against the probe/assertion serialization drift, and
// a budget equal to retained is forbidden. The helper then returns a budget
// a margin above the whole slice with ok false, and the caller skips the
// truncation assertion instead.
func derivedTightBudget(t *testing.T, probe sessionTaskSliceProbe) (int, bool) {
	t.Helper()
	if probe.full <= probe.retained {
		t.Fatalf("probe: the fixture content must contribute to the measurement: full = %d, retained = %d", probe.full, probe.retained)
	}
	if probe.full-probe.retained <= sessionTaskBudgetMarginTokens {
		// Degenerate window: too narrow for the anchored margin. Serve a
		// budget a margin above the whole slice — robustly untruncated and
		// under budget under any drift — and report ok false so the caller
		// skips the truncation assertion. Never a budget equal to retained.
		budget := probe.full + sessionTaskBudgetMarginTokens
		if budget < manifest.ContextTaskBudgetFloor {
			t.Fatalf("derived budget %d below the manifest floor %d", budget, manifest.ContextTaskBudgetFloor)
		}
		return budget, false
	}
	// Wide enough: the margin-anchored budget sits strictly inside the
	// window (window > margin implies retained + margin < full), with the
	// margin's slack on both edges.
	budget := probe.retained + sessionTaskBudgetMarginTokens
	if budget < manifest.ContextTaskBudgetFloor {
		t.Fatalf("derived budget %d below the manifest floor %d", budget, manifest.ContextTaskBudgetFloor)
	}
	return budget, true
}

// TestDerivedTightBudgetWindows pins the contract of derivedTightBudget
// (R3-tight-budget-degenerate-window): a window wide enough for the margin
// yields the margin-anchored budget strictly inside [retained, full) with ok
// true; a degenerate window never yields a budget equal to retained — it
// yields a budget a margin above the whole slice with ok false, so the
// caller skips the truncation assertion instead of asserting on a window
// edge the probe/assertion drift can flip.
func TestDerivedTightBudgetWindows(t *testing.T) {
	// Wide window: derived from the margin constant itself (retained +
	// 2*margin + slack), so raising sessionTaskBudgetMarginTokens cannot
	// invalidate the fixture's own wide-window precondition
	// (R3-wide-window-fixture-not-margin-parameterized). The anchored budget
	// sits strictly inside the window with the margin's slack on both edges.
	retained := 100
	full := retained + 2*sessionTaskBudgetMarginTokens + 16
	budget, ok := derivedTightBudget(t, sessionTaskSliceProbe{full: full, retained: retained, content: full - retained})
	if !ok {
		t.Fatalf("wide window: ok = false, want true")
	}
	if budget != retained+sessionTaskBudgetMarginTokens {
		t.Fatalf("wide window: budget = %d, want the margin-anchored %d", budget, retained+sessionTaskBudgetMarginTokens)
	}
	if budget <= retained || budget >= full {
		t.Fatalf("wide window: budget = %d, want strictly inside [%d, %d)", budget, retained, full)
	}
	// Every degenerate window (1..margin tokens wide): never a budget equal
	// to retained, never inside the window — a margin above the whole slice,
	// reported so the caller skips the truncation assertion.
	for window := 1; window <= sessionTaskBudgetMarginTokens; window++ {
		probe := sessionTaskSliceProbe{full: 100 + window, retained: 100, content: window}
		budget, ok := derivedTightBudget(t, probe)
		if ok {
			t.Fatalf("window %d: ok = true, want false (degenerate)", window)
		}
		if budget == probe.retained {
			t.Fatalf("window %d: budget = %d equals retained: forbidden", window, budget)
		}
		if budget <= probe.full {
			t.Fatalf("window %d: budget = %d, want above the whole slice %d", window, budget, probe.full)
		}
	}
}

// derivedContentFittingBudget returns a budget anchored at the
// retained-members measurement minus the margin, inside the window
// [content, retained): the content alone fits the budget (a content-only
// measurement would not truncate), but the whole serialized slice does not,
// so the route truncates. When the window is too narrow for the anchored
// margin, the midpoint is the practical fallback.
func derivedContentFittingBudget(t *testing.T, probe sessionTaskSliceProbe) int {
	t.Helper()
	if probe.retained <= probe.content {
		t.Fatalf("probe: the retained members must exceed the content: retained = %d, content = %d", probe.retained, probe.content)
	}
	budget := probe.retained - sessionTaskBudgetMarginTokens
	if budget <= probe.content {
		budget = probe.content + (probe.retained-probe.content)/2
	}
	if budget < manifest.ContextTaskBudgetFloor {
		t.Fatalf("derived budget %d below the manifest floor %d", budget, manifest.ContextTaskBudgetFloor)
	}
	return budget
}

// derivedOverRetainedBudget returns a budget below the retained-members
// measurement of the probe (and above the manifest floor): the retained
// members alone exceed it, so the slice is served over budget with the
// content emptied. Half the measurement keeps the widest practical slack
// below the binding edge.
func derivedOverRetainedBudget(t *testing.T, probe sessionTaskSliceProbe) int {
	t.Helper()
	budget := probe.retained / 2
	if budget < manifest.ContextTaskBudgetFloor {
		t.Fatalf("derived budget %d below the manifest floor %d (retained = %d)", budget, manifest.ContextTaskBudgetFloor, probe.retained)
	}
	return budget
}

// sessionTaskOverBudgetManifest builds the over-budget truncation fixture:
// 60 long deny paths whose retained members alone exceed any plausible
// budget, under the given route budget.
func sessionTaskOverBudgetManifest(budget int) string {
	var b strings.Builder
	b.WriteString(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
`)
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "    - \"verylongdeniedpathsegment%02d/**\"\n", i)
	}
	fmt.Fprintf(&b, `context:
  tasks:
    - id: build
      triggers: [build]
      sections: [boundaries]
      budget_tokens: %d
`, budget)
	return b.String()
}

// --- matched route slice ----------------------------------------------------

// A task matching a route: data carries the session document AND the extra
// task_slice object; the route's declared sections map onto the resolved
// Session (boundaries→rules, tools→tools, tooling→subagents,
// context→prompts), capabilities and contract_generation are retained, and
// the measurement rides the same budget the route declares.
func TestSessionTaskSliceMatchedRoute(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, sessionTaskManifest)

	code, stdout := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "session --task (json)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["schema"] != "faust/v1" || doc["command"] != "session" || doc["ok"] != true {
		t.Fatalf("envelope header wrong: %s", stdout)
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %s", stdout)
	}
	// The session document itself is still carried (additive, not replaced).
	if _, ok := data["repo_root"]; !ok {
		t.Fatalf("flagless session keys must survive next to task_slice: %v", data)
	}
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["task"] != "please build the project" || ts["route"] != "build" {
		t.Fatalf("task_slice.task/route wrong: %v", ts)
	}
	secs, _ := ts["sections"].([]any)
	if len(secs) != 4 || secs[0] != "boundaries" || secs[1] != "tools" ||
		secs[2] != "tooling" || secs[3] != "context" {
		t.Fatalf("task_slice.sections wrong: %v", ts["sections"])
	}

	// boundaries→rules
	rules, _ := ts["rules"].(map[string]any)
	if rules == nil {
		t.Fatalf("task_slice.rules missing: %v", ts)
	}
	denyPaths, _ := rules["deny_paths"].([]any)
	if len(denyPaths) != 1 {
		t.Fatalf("rules.deny_paths = %v, want the resolved boundaries", rules["deny_paths"])
	}
	if row, _ := denyPaths[0].(map[string]any); row["pattern"] != "secret/**" {
		t.Fatalf("rules.deny_paths[0] = %v, want pattern secret/**", denyPaths[0])
	}
	denyCommands, _ := rules["deny_commands"].([]any)
	if len(denyCommands) != 1 {
		t.Fatalf("rules.deny_commands = %v, want the resolved boundaries", rules["deny_commands"])
	}

	// tools→tools
	tools, _ := ts["tools"].(map[string]any)
	if tools == nil {
		t.Fatalf("task_slice.tools missing: %v", ts)
	}
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 1 {
		t.Fatalf("tools.allowed = %v, want the resolved tools", tools["allowed"])
	}
	if row, _ := allowed[0].(map[string]any); row["name"] != "rg" {
		t.Fatalf("tools.allowed[0] = %v, want name rg", allowed[0])
	}
	denied, _ := tools["denied"].([]any)
	if len(denied) != 1 || denied[0] != "curl" {
		t.Fatalf("tools.denied = %v, want [curl]", tools["denied"])
	}

	// tooling→subagents
	subs, _ := ts["subagents"].([]any)
	if len(subs) != 1 {
		t.Fatalf("task_slice.subagents = %v, want the resolved subagents", ts["subagents"])
	}
	if row, _ := subs[0].(map[string]any); row["name"] != "helper" || row["grant_status"] != "not_granted" {
		t.Fatalf("task_slice.subagents[0] = %v, want helper/not_granted", subs[0])
	}

	// context→prompts
	prompts, _ := ts["prompts"].([]any)
	if len(prompts) != 1 {
		t.Fatalf("task_slice.prompts = %v, want the resolved prompts", ts["prompts"])
	}
	if row, _ := prompts[0].(map[string]any); row["id"] != "p-always" {
		t.Fatalf("task_slice.prompts[0] = %v, want id p-always", prompts[0])
	}

	// capabilities and contract_generation are always retained (authorization
	// facts): the slice carries the very same resolved values as the document.
	capsSlice, _ := json.Marshal(ts["capabilities"])
	capsDoc, _ := json.Marshal(data["capabilities"])
	if len(capsSlice) == 0 || string(capsSlice) == "null" || string(capsSlice) != string(capsDoc) {
		t.Fatalf("task_slice.capabilities = %s, want the document capabilities %s", capsSlice, capsDoc)
	}
	if ts["contract_generation"] != data["contract_generation"] {
		t.Fatalf("task_slice.contract_generation = %v, want %v", ts["contract_generation"], data["contract_generation"])
	}

	// The route's declared budget rides the slice; a within-budget slice is
	// not truncated. The budget bounds the whole serialized task slice, so the
	// fixture declares enough headroom for the structured members on top of
	// the rendered content.
	if ts["budget_tokens"] != float64(1000) {
		t.Fatalf("budget_tokens = %v, want the declared 1000", ts["budget_tokens"])
	}
	if ts["over_budget"] != false || ts["truncated"] != false {
		t.Fatalf("over_budget/truncated must both be false: %v", ts)
	}
	content, _ := ts["content"].(string)
	for _, want := range []string{"route: build", "rules.deny_paths: secret/**", "tools.allowed: rg", "subagents: helper=not_granted", "prompts: p-always:always"} {
		if !strings.Contains(content, want) {
			t.Fatalf("task_slice.content missing %q:\n%s", want, content)
		}
	}

	// Text mode prints the compact deterministic summary of the slice.
	code, text := runCLI(t, "session", "--task", "please build the project", repo)
	if code != 0 {
		t.Fatalf("text exit = %d, want 0\n%s", code, text)
	}
	for _, want := range []string{"task: please build the project", "route: build", "rules.deny_paths: secret/**", "tools.allowed: rg", "subagents: helper=not_granted", "prompts: p-always:always"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text summary missing %q:\n%s", want, text)
		}
	}

	// Determinism: the same invocation is byte-identical.
	_, stdout2 := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if stdout != stdout2 {
		t.Fatalf("session --task is not deterministic:\n%q\n%q", stdout, stdout2)
	}
}

// --- no-route fallback ------------------------------------------------------

// A task matching no route falls back deterministically: route: none under
// the documented default budget, every mapped section an empty array, and
// capabilities + contract_generation still retained (authorization facts).
func TestSessionTaskSliceNoRouteFallback(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, sessionTaskManifest)

	code, stdout := runCLI(t, "session", "--task", "something unrelated zzz", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["route"] != "none" {
		t.Fatalf("route = %v, want none", ts["route"])
	}
	if ts["budget_tokens"] != float64(2000) {
		t.Fatalf("budget_tokens = %v, want the documented default 2000", ts["budget_tokens"])
	}
	secs, _ := ts["sections"].([]any)
	if len(secs) != 0 {
		t.Fatalf("sections = %v, want [] on route: none", ts["sections"])
	}
	// Unmatched sections are empty arrays, never null and never the resolved
	// content.
	rules, _ := ts["rules"].(map[string]any)
	if rules == nil {
		t.Fatalf("task_slice.rules missing: %v", ts)
	}
	for _, key := range []string{"deny_paths", "deny_commands", "deny_classes", "protected_paths"} {
		v, present := rules[key]
		if !present {
			t.Fatalf("rules.%s missing: %v", key, rules)
		}
		arr, isArr := v.([]any)
		if !isArr || len(arr) != 0 {
			t.Fatalf("rules.%s = %v, want an empty array", key, v)
		}
	}
	tools, _ := ts["tools"].(map[string]any)
	if tools == nil {
		t.Fatalf("task_slice.tools missing: %v", ts)
	}
	for _, key := range []string{"allowed", "denied"} {
		v, present := tools[key]
		if !present {
			t.Fatalf("tools.%s missing: %v", key, tools)
		}
		arr, isArr := v.([]any)
		if !isArr || len(arr) != 0 {
			t.Fatalf("tools.%s = %v, want an empty array", key, v)
		}
	}
	for _, key := range []string{"subagents", "prompts"} {
		v, present := ts[key]
		if !present {
			t.Fatalf("task_slice.%s missing: %v", key, ts)
		}
		arr, isArr := v.([]any)
		if !isArr || len(arr) != 0 {
			t.Fatalf("task_slice.%s = %v, want an empty array", key, v)
		}
	}
	// Authorization facts survive the fallback.
	capsSlice, _ := json.Marshal(ts["capabilities"])
	capsDoc, _ := json.Marshal(data["capabilities"])
	if len(capsSlice) == 0 || string(capsSlice) == "null" || string(capsSlice) != string(capsDoc) {
		t.Fatalf("task_slice.capabilities = %s, want the document capabilities %s", capsSlice, capsDoc)
	}
	if ts["contract_generation"] != data["contract_generation"] || ts["contract_generation"] == "" {
		t.Fatalf("task_slice.contract_generation = %v, want the document value", ts["contract_generation"])
	}

	// Text mode marks the fallback the same way.
	code, text := runCLI(t, "session", "--task", "something unrelated zzz", repo)
	if code != 0 || !strings.Contains(text, "route: none") {
		t.Fatalf("text fallback must be marked route: none: exit = %d\n%s", code, text)
	}
}

// --- byte-identical no-flag output ------------------------------------------

// Without the flag the output is byte-identical to today: the flagless
// envelope carries no task_slice, is deterministic, and declaring
// context.tasks routes changes nothing about it (the session document never
// reads the routes).
func TestSessionWithoutFlagOutputUnchanged(t *testing.T) {
	hermeticCLI(t)
	routedRepo := envelopeFixtureRepo(t, sessionTaskManifest)
	plainRepo := envelopeFixtureRepo(t, sessionTaskManifestPlain)

	// JSON: flagless output on the routed repo carries no task_slice and is
	// byte-identical to the flagless output on the same manifest without
	// routes (modulo the temp repo path, a test-environment artifact).
	code, routedOut := runCLI(t, "session", "--json", routedRepo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, routedOut)
	}
	code, plainOut := runCLI(t, "session", "--json", plainRepo)
	if code != 0 {
		t.Fatalf("exit = %d\n%s", code, plainOut)
	}
	var routedDoc, plainDoc map[string]any
	if err := json.Unmarshal([]byte(routedOut), &routedDoc); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(plainOut), &plainDoc); err != nil {
		t.Fatal(err)
	}
	routedData, _ := routedDoc["data"].(map[string]any)
	if _, present := routedData["task_slice"]; present {
		t.Fatalf("flagless session --json grew a task_slice member: %v", routedData)
	}
	// The temp repo path is the only environment artifact: it rides repo_root
	// and every provenance source.path, so normalize it in the raw bytes.
	if strings.ReplaceAll(routedOut, routedRepo, "<repo>") != strings.ReplaceAll(plainOut, plainRepo, "<repo>") {
		t.Fatalf("declaring context.tasks changed the flagless session --json:\n%s\n%s", routedOut, plainOut)
	}

	// Determinism: two flagless runs are byte-identical.
	_, routedOut2 := runCLI(t, "session", "--json", routedRepo)
	if routedOut != routedOut2 {
		t.Fatalf("flagless session --json is not deterministic:\n%q\n%q", routedOut, routedOut2)
	}

	// Text mode: same preservation and determinism (the repo path is the only
	// environment artifact).
	_, routedText := runCLI(t, "session", routedRepo)
	_, plainText := runCLI(t, "session", plainRepo)
	if strings.ReplaceAll(routedText, routedRepo, "<repo>") != strings.ReplaceAll(plainText, plainRepo, "<repo>") {
		t.Fatalf("declaring context.tasks changed the flagless session text:\n%s\n%s", routedText, plainText)
	}
	if strings.Contains(routedText, "task_slice") || strings.Contains(routedText, "route:") {
		t.Fatalf("flagless session text grew slice output:\n%s", routedText)
	}
}

// --- truncation over budget --------------------------------------------------

// A route whose rendered slice exceeds its budget and whose retained members
// alone exceed it: over_budget and truncated are true, the estimate is the
// measurement of the FINAL serialized slice as served (still over budget —
// content was emptied, authorization facts retained), the rendered content
// stays within the budget, and the text mode announces the truncation.
func TestSessionTaskSliceTruncationOverBudget(t *testing.T) {
	hermeticCLI(t)
	// The budget is derived at runtime from the measured untruncated slice of
	// the SAME fixture repo the assertion run serves (S1, faust-ci-env-tests):
	// the derived budget sits below the retained-members measurement, so the
	// retained members alone exceed it on any host regardless of the temp
	// path length the provenance carries.
	repo := envelopeFixtureRepo(t, sessionTaskOverBudgetManifest(sessionTaskProbeBudget))
	probe := probeSessionTaskSlice(t, repo, "build")
	budget := derivedOverRetainedBudget(t, probe)
	rewriteFixtureManifest(t, repo, sessionTaskOverBudgetManifest(budget))

	code, stdout := runCLI(t, "session", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, _ := data["task_slice"].(map[string]any)
	if ts == nil {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["budget_tokens"] != float64(budget) {
		t.Fatalf("budget_tokens = %v, want the declared %d", ts["budget_tokens"], budget)
	}
	if ts["over_budget"] != true || ts["truncated"] != true {
		t.Fatalf("over_budget/truncated must both be true: %v", ts)
	}
	est, _ := ts["tokens_estimate"].(float64)
	if est <= float64(budget) {
		t.Fatalf("tokens_estimate = %v, want > %d (the final slice stays over budget: the retained members alone exceed it)", est, budget)
	}
	content, _ := ts["content"].(string)
	if got := (len([]rune(content)) + 3) / 4; got > budget {
		t.Fatalf("rendered content estimate = %d, must stay within the budget", got)
	}

	// Text mode: the truncation is announced, never silent.
	code, text := runCLI(t, "session", "--task", "build", repo)
	if code != 0 {
		t.Fatalf("text exit = %d, want 0\n%s", code, text)
	}
	if !strings.Contains(text, "[truncated:") {
		t.Fatalf("text mode must announce the truncation:\n%s", text)
	}
}

// --- usage boundaries (PRESERVE) ---------------------------------------------

// --task belongs to session alongside show/plan/launch: every other command
// still refuses it, the flag still needs a value, and the not_found path is
// unchanged with the flag.
func TestSessionTaskFlagUsage(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, sessionTaskManifest)

	if code, _ := runCLI(t, "validate", "--task", "build", repo); code != 1 {
		t.Fatalf("validate --task: exit = %d, want 1 (unknown flag)", code)
	}
	if code, _ := runCLI(t, "session", repo, "--task"); code != 1 {
		t.Fatalf("session with a valueless --task: exit = %d, want 1 (usage)", code)
	}
	// A repo without a manifest keeps the not_found verdict (3) with --task.
	code, _ := runCLI(t, "session", "--task", "build", t.TempDir())
	if code != 3 {
		t.Fatalf("session --task on a repo without jai_faust.yml: exit = %d, want 3", code)
	}
}

// --- --task + --parent (PRESERVE) --------------------------------------------

// --task and --parent combine: the route comes from the nearest manifest's
// context.tasks (the re-read source the slice is built from), while the mapped
// sections carry the resolved session document — a section the nearest does not
// declare falls back to the parent. The slice reflects the composed document,
// not the nearest manifest alone.
func TestSessionTaskSliceWithParent(t *testing.T) {
	hermeticCLI(t)
	parent := envelopeFixtureRepo(t, `version: 1
name: parent
short: parent
purpose: A parent repository.
path: "."
tools:
  allowed:
    - name: parent-tool
      why: from parent
      cost: cheap
      when: always
`)
	nearest := envelopeFixtureRepo(t, `version: 1
name: nearest
short: nearest
purpose: A nearest repository.
path: "."
boundaries:
  deny_paths:
    - "secret/**"
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [boundaries, tools]
      budget_tokens: 1000
`)

	code, stdout := runCLI(t, "session", "--task", "build", "--parent", parent, "--json", nearest)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["route"] != "build" {
		t.Fatalf("route = %v, want build (the route comes from the nearest manifest)", ts["route"])
	}
	secs, _ := ts["sections"].([]any)
	if len(secs) != 2 || secs[0] != "boundaries" || secs[1] != "tools" {
		t.Fatalf("sections = %v, want [boundaries tools]", ts["sections"])
	}
	// boundaries come from the nearest; tools fall back to the parent.
	rules, _ := ts["rules"].(map[string]any)
	denyPaths, _ := rules["deny_paths"].([]any)
	if len(denyPaths) != 1 {
		t.Fatalf("rules.deny_paths = %v, want the nearest boundaries", rules["deny_paths"])
	}
	tools, _ := ts["tools"].(map[string]any)
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 1 {
		t.Fatalf("tools.allowed = %v, want the parent fallback", tools["allowed"])
	}
	if row, _ := allowed[0].(map[string]any); row["name"] != "parent-tool" {
		t.Fatalf("tools.allowed[0] = %v, want parent-tool (the parent fallback)", allowed[0])
	}

	// Text mode carries the parent and the task.
	code, text := runCLI(t, "session", "--task", "build", "--parent", parent, nearest)
	if code != 0 {
		t.Fatalf("text exit = %d, want 0\n%s", code, text)
	}
	if !strings.Contains(text, "parent: "+parent) || !strings.Contains(text, "task: build") {
		t.Fatalf("text summary must carry the parent and the task:\n%s", text)
	}
}

// --- unknown section (RED) ----------------------------------------------------

// A route may declare a contract section the task-slice mapping does not know
// (commands, services and environment are valid contract sections but carry no
// session member). The single source of truth for the mapping skips them: an
// unknown section is never advertised in `sections` without data.
func TestSessionTaskSliceUnknownSectionNotAdvertised(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - "secret/**"
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [boundaries, commands]
      budget_tokens: 1000
`)

	code, stdout := runCLI(t, "session", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	secs, _ := ts["sections"].([]any)
	if len(secs) != 1 || secs[0] != "boundaries" {
		t.Fatalf("sections = %v, want [boundaries]: the unknown section %q must not be advertised without data", ts["sections"], "commands")
	}
	// The known section still maps.
	rules, _ := ts["rules"].(map[string]any)
	denyPaths, _ := rules["deny_paths"].([]any)
	if len(denyPaths) != 1 {
		t.Fatalf("rules.deny_paths = %v, want the mapped boundaries", rules["deny_paths"])
	}
	// The unmapped sections stay empty.
	tools, _ := ts["tools"].(map[string]any)
	allowed, _ := tools["allowed"].([]any)
	if len(allowed) != 0 {
		t.Fatalf("tools.allowed = %v, want empty (tools is not declared by the route)", tools["allowed"])
	}
}

// --- failure path (RED) -------------------------------------------------------

// The task-slice re-read is fail-closed config_invalid (2), but the two failure
// causes are classified apart: an I/O failure reading the manifest is an
// unreadable-manifest failure and never claims a manifest violation, while a
// re-read that decodes with issues is a manifest violation. The re-read is
// unreachable through the CLI once session.Resolve has decoded the file
// successfully, so the classification is pinned through the helper directly.
func TestSessionTaskSliceFailurePath(t *testing.T) {
	hermeticCLI(t)
	f := flags{JSON: true, HasTask: true, Task: "build"}

	// (a) I/O failure: the manifest cannot be read. config_invalid (2), and the
	// failure must not claim a manifest violation.
	var stdout strings.Builder
	missing := filepath.Join(t.TempDir(), "no-such-dir", "jai_faust.yml")
	_, code := sessionTaskSliceFor(f, &session.Session{}, missing, &stdout)
	if code != 2 {
		t.Fatalf("unreadable manifest: exit = %d, want 2 (config_invalid)", code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout.String()), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error.code = %v, want config_invalid: %s", errObj, stdout.String())
	}
	next, _ := doc["next"].([]any)
	if len(next) != 1 {
		t.Fatalf("next = %v, want one entry", doc["next"])
	}
	entry, _ := next[0].(map[string]any)
	desc, _ := entry["description"].(string)
	if strings.Contains(desc, "violation") {
		t.Fatalf("an I/O failure must not be reported as a manifest violation: %q", desc)
	}

	// (b) A manifest that decodes with issues: config_invalid (2) carrying the
	// violation text.
	badPath := filepath.Join(t.TempDir(), "jai_faust.yml")
	bad := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [not-a-section]
`
	if err := os.WriteFile(badPath, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	_, code = sessionTaskSliceFor(f, &session.Session{}, badPath, &stdout)
	if code != 2 {
		t.Fatalf("invalid manifest: exit = %d, want 2 (config_invalid)", code)
	}
	if err := json.Unmarshal([]byte(stdout.String()), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout.String())
	}
	next, _ = doc["next"].([]any)
	if len(next) != 1 {
		t.Fatalf("next = %v, want one entry", doc["next"])
	}
	entry, _ = next[0].(map[string]any)
	desc, _ = entry["description"].(string)
	if !strings.Contains(desc, "violation") {
		t.Fatalf("a manifest violation must carry the violation text: %q", desc)
	}
}

// --- payload bound (RED) ------------------------------------------------------

// The route budget bounds the whole serialized task slice, not only its content
// string: a slice whose rendered content fits the budget but whose whole
// serialized form does not is over budget and truncated, and the estimate
// reports the whole-slice cost. Capabilities and contract_generation stay
// retained (authorization facts).
func TestSessionTaskSliceBudgetBoundsSerializedPayload(t *testing.T) {
	hermeticCLI(t)
	// The budget is derived at runtime from the measured untruncated slice of
	// the SAME fixture repo the assertion run serves (S1, faust-ci-env-tests):
	// it sits between the content measurement and the retained-members
	// measurement, so the content alone fits the budget — the content-only
	// measurement would not truncate — but the whole serialized slice does
	// not, on any host regardless of the temp path length the provenance
	// carries.
	repo := envelopeFixtureRepo(t, replaceManifestBudget(t, sessionTaskManifest, 1000, sessionTaskProbeBudget))
	probe := probeSessionTaskSlice(t, repo, "please build the project")
	budget := derivedContentFittingBudget(t, probe)
	rewriteFixtureManifest(t, repo, replaceManifestBudget(t, sessionTaskManifest, 1000, budget))

	code, stdout := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["over_budget"] != true || ts["truncated"] != true {
		t.Fatalf("over_budget/truncated must be true when the whole serialized slice exceeds the budget even though the content fits: %v", ts)
	}
	content, _ := ts["content"].(string)
	contentEstimate := (len([]rune(content)) + 3) / 4
	est, _ := ts["tokens_estimate"].(float64)
	if est <= float64(contentEstimate) {
		t.Fatalf("tokens_estimate = %v, must exceed the content-only estimate %d: the budget bounds the whole serialized slice", est, contentEstimate)
	}
	// Authorization facts stay retained.
	capsSlice, _ := json.Marshal(ts["capabilities"])
	capsDoc, _ := json.Marshal(data["capabilities"])
	if len(capsSlice) == 0 || string(capsSlice) == "null" || string(capsSlice) != string(capsDoc) {
		t.Fatalf("task_slice.capabilities = %s, want the document capabilities %s", capsSlice, capsDoc)
	}
	if ts["contract_generation"] != data["contract_generation"] || ts["contract_generation"] == "" {
		t.Fatalf("task_slice.contract_generation = %v, want the document value", ts["contract_generation"])
	}
}

// --- old-budget migration boundary (RED, faust-advisory-final T8/S9) ---------

// A manifest declaring a tight budget below the fixture's measured slice
// size still converges: exit 0, the route still matches, the slice is
// truncated, and the served slice fits the budget instead of hanging or
// failing. The boundary is the whole-slice measurement: a tight-budget
// manifest is served truncated, never an error and never a spin.
//
// The budget is derived at runtime from the measured untruncated slice of
// the same fixture (S1, faust-ci-env-tests): the serialized slice carries
// the provenance paths of t.TempDir(), whose length varies between hosts, so
// a hardcoded budget paired with a truncation assertion flips between a long
// local path and a short CI runner path. The derived budget sits between the
// retained-members measurement and the whole-slice measurement: below the
// whole slice the route truncates, at or above the retained members the
// served slice converges within the budget. When the window is degenerate
// (too narrow for the margin), the derived budget sits a margin above the
// whole slice and the truncation assertion is skipped in favour of the
// untruncated state (R3-tight-budget-degenerate-window).
func TestSessionTaskSliceOldBudgetConverges(t *testing.T) {
	hermeticCLI(t)
	// Probe and assertion share ONE fixture repo: the derived budget is
	// measured on the exact bytes the assertion run serves, provenance paths
	// included (S1, faust-ci-env-tests).
	repo := envelopeFixtureRepo(t, replaceManifestBudget(t, sessionTaskManifest, 1000, sessionTaskProbeBudget))
	probe := probeSessionTaskSlice(t, repo, "please build the project")
	budget, tight := derivedTightBudget(t, probe)
	rewriteFixtureManifest(t, repo, replaceManifestBudget(t, sessionTaskManifest, 1000, budget))

	code, stdout := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (an old-budget manifest is served truncated, never an error):\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["route"] != "build" {
		t.Fatalf("route = %v, want build", ts["route"])
	}
	if tight {
		if ts["truncated"] != true {
			t.Fatalf("truncated = %v, want true: the whole slice exceeds the derived budget %d", ts["truncated"], budget)
		}
	} else {
		// Degenerate window: the budget sits a margin above the whole slice,
		// so the slice is served untruncated and within budget on any host.
		if ts["truncated"] != false {
			t.Fatalf("truncated = %v, want false: the degenerate window serves the slice untruncated under the derived budget %d", ts["truncated"], budget)
		}
	}
	est, _ := ts["tokens_estimate"].(float64)
	if est > float64(budget) {
		t.Fatalf("tokens_estimate = %v, want <= %d: the served slice converged within the budget", est, budget)
	}
	if ts["over_budget"] != false {
		t.Fatalf("over_budget = %v, want false: the FINAL slice as served fits the budget", ts["over_budget"])
	}
	// Authorization facts survive the truncation.
	capsSlice, _ := json.Marshal(ts["capabilities"])
	capsDoc, _ := json.Marshal(data["capabilities"])
	if len(capsSlice) == 0 || string(capsSlice) == "null" || string(capsSlice) != string(capsDoc) {
		t.Fatalf("task_slice.capabilities = %s, want the document capabilities %s", capsSlice, capsDoc)
	}
	if ts["contract_generation"] != data["contract_generation"] || ts["contract_generation"] == "" {
		t.Fatalf("task_slice.contract_generation = %v, want the document value", ts["contract_generation"])
	}

	// Determinism: the old-budget run is byte-identical on repeat.
	_, stdout2 := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if stdout != stdout2 {
		t.Fatalf("session --task on an old-budget manifest is not deterministic:\n%q\n%q", stdout, stdout2)
	}
}

// --- post-truncation estimate accuracy (RED, faust-advisory-final T8/S9) ----

// tokens_estimate is measured on the FINAL serialized slice as served: it
// equals the estimate of the exact bytes the JSON face carries (recomputed
// here from the served document), it matches the payload instead of
// understating it, and over_budget reflects the final measurement.
func TestSessionTaskSliceEstimateIsPostTruncation(t *testing.T) {
	hermeticCLI(t)
	// The budget is derived at runtime from the measured untruncated slice of
	// the SAME fixture repo the assertion run serves (S1, faust-ci-env-tests)
	// — see TestSessionTaskSliceOldBudgetConverges for the window rationale.
	repo := envelopeFixtureRepo(t, replaceManifestBudget(t, sessionTaskManifest, 1000, sessionTaskProbeBudget))
	probe := probeSessionTaskSlice(t, repo, "please build the project")
	budget, tight := derivedTightBudget(t, probe)
	rewriteFixtureManifest(t, repo, replaceManifestBudget(t, sessionTaskManifest, 1000, budget))

	code, stdout := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, stdout)
	}
	// Decode the served document into the typed slice and recompute the
	// measurement of the FINAL serialized form: the reported estimate must
	// be exactly that value, so it can never understate the payload.
	var doc struct {
		Data struct {
			TaskSlice *sessionTaskSlice `json:"task_slice"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	ts := doc.Data.TaskSlice
	if ts == nil {
		t.Fatalf("data.task_slice missing: %s", stdout)
	}
	if tight && !ts.Truncated {
		t.Fatalf("truncated = false, want true: the whole slice exceeds the derived budget %d", ts.BudgetTokens)
	}
	if !tight && ts.Truncated {
		t.Fatalf("truncated = true, want false: the degenerate window serves the slice untruncated under the derived budget %d", ts.BudgetTokens)
	}
	final := *ts
	final.TokensEstimate = 0
	final.OverBudget = false
	final.Truncated = false
	want := measureSessionTaskSlice(final)
	if ts.TokensEstimate != want {
		t.Fatalf("tokens_estimate = %d, want %d: the estimate must be the measurement of the FINAL serialized slice as served", ts.TokensEstimate, want)
	}
	if want > ts.BudgetTokens {
		t.Fatalf("tokens_estimate = %d, want <= %d: the served slice converged within the budget", want, ts.BudgetTokens)
	}
	if ts.OverBudget {
		t.Fatalf("over_budget = true, want false: the FINAL slice as served fits the budget")
	}
}

// --- legacy budget 500 graceful serving (R4-legacy-budget-coverage) ---------

// The literal historical budget value (500 — the fixture budget before the
// whole-slice measurement forced the bump to 1000) is served gracefully on
// ANY host: exit 0, deterministic bytes, no hang. Whether the slice
// truncates or fits depends on the host's provenance path length, so this
// case never requires truncation — it pins graceful degradation at the real
// legacy value, which is what short-path CI runners actually serve. The
// truncation CONVERGENCE at a tight budget is pinned by
// TestSessionTaskSliceOldBudgetConverges with its runtime-derived budget.
func TestSessionTaskSliceLegacyBudget500ServesGracefully(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(sessionTaskManifest, "budget_tokens: 1000", "budget_tokens: 500", 1))

	code, stdout := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (the legacy budget 500 is served gracefully, never an error):\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	if ts["route"] != "build" {
		t.Fatalf("route = %v, want build", ts["route"])
	}
	if ts["budget_tokens"] != float64(500) {
		t.Fatalf("budget_tokens = %v, want the declared legacy 500", ts["budget_tokens"])
	}
	// Graceful serving: the measurement is internally consistent — the
	// estimate rides the served slice and over_budget reflects it — whether
	// or not the host's path length pushed the slice over the budget.
	est, okEst := ts["tokens_estimate"].(float64)
	over, okOver := ts["over_budget"].(bool)
	trunc, okTrunc := ts["truncated"].(bool)
	if !okEst || !okOver || !okTrunc {
		t.Fatalf("tokens_estimate/over_budget/truncated missing: %v", ts)
	}
	if over != (est > 500) {
		t.Fatalf("over_budget = %v, want est > 500 (est = %v): the measurement must be consistent with the budget", over, est)
	}
	// The one implication the serving code guarantees for this pair
	// (R3-legacy500-truncation-invariant, verified against
	// buildSessionTaskSlice in session.go): Truncated is set whenever the
	// FIRST measurement exceeds the budget, OverBudget is the FINAL
	// measurement, and the truncation loop only shrinks content
	// (truncateToBudget returns the input or a strict prefix of it), so
	// final <= first and over_budget = true therefore implies
	// truncated = true. The reverse is NOT guaranteed — truncation can
	// converge within budget (TestSessionTaskSliceOldBudgetConverges pins
	// that state) — so this test asserts only the proven direction.
	if over && !trunc {
		t.Fatalf("over_budget = true but truncated = false: the serving code sets Truncated whenever the first measurement exceeds the budget, and the final measurement can only shrink")
	}
	// Authorization facts survive whatever the host's path length did.
	capsSlice, _ := json.Marshal(ts["capabilities"])
	capsDoc, _ := json.Marshal(data["capabilities"])
	if len(capsSlice) == 0 || string(capsSlice) == "null" || string(capsSlice) != string(capsDoc) {
		t.Fatalf("task_slice.capabilities = %s, want the document capabilities %s", capsSlice, capsDoc)
	}
	if ts["contract_generation"] != data["contract_generation"] || ts["contract_generation"] == "" {
		t.Fatalf("task_slice.contract_generation = %v, want the document value", ts["contract_generation"])
	}

	// Determinism: the legacy-budget run is byte-identical on repeat (no
	// hang, no drift). The re-run's exit code is captured and asserted
	// before the byte comparison (R4-001): a CLI failure must be reported
	// as a failure, never compared as empty stdout.
	code2, stdout2 := runCLI(t, "session", "--task", "please build the project", "--json", repo)
	if code2 != 0 {
		t.Fatalf("determinism re-run: exit = %d, want 0:\n%s", code2, stdout2)
	}
	if stdout != stdout2 {
		t.Fatalf("session --task on a legacy-budget manifest is not deterministic:\n%q\n%q", stdout, stdout2)
	}
}

// --- tiny/zero budget convergence (RED, faust-advisory-final T8/S9) ---------

// A tiny or zero route budget — unreachable through YAML validation (the
// floor is ContextTaskBudgetFloor) but reachable through the Go API — must
// terminate: the defensive iteration cap bounds the truncation loop, the
// slice is served over budget with an accurate final estimate, content is
// emptied, and the authorization facts stay retained.
func TestSessionTaskSliceTinyBudgetConverges(t *testing.T) {
	hermeticCLI(t)
	s := &session.Session{
		Rules: session.Rules{
			DenyPaths:      []session.RuleEntry{{Pattern: "secret/**", Why: "never read"}},
			DenyCommands:   []session.RuleEntry{},
			DenyClasses:    []string{},
			ProtectedPaths: []session.RuleEntry{},
		},
		Tools:              session.Tools{Allowed: []session.ToolEntry{}, Denied: []string{}},
		Subagents:          []session.Subagent{},
		Prompts:            []session.Prompt{},
		Capabilities:       []session.Capability{{ID: "cap-x", Status: "not_granted"}},
		ContractGeneration: "gen-tiny",
	}

	for _, budget := range []int{0, 1} {
		b := budget
		m := &manifest.Manifest{Context: &manifest.Context{Tasks: []manifest.ContextTask{{
			ID:           "tiny",
			Triggers:     []string{"build"},
			Sections:     []string{"boundaries", "tools"},
			BudgetTokens: &b,
		}}}}
		slice := buildSessionTaskSlice(m, s, "build")
		if slice.Route != "tiny" {
			t.Fatalf("budget %d: route = %q, want tiny", budget, slice.Route)
		}
		if !slice.Truncated || !slice.OverBudget {
			t.Fatalf("budget %d: truncated/over_budget = %t/%t, want true/true: the retained members alone exceed a %d-token budget",
				budget, slice.Truncated, slice.OverBudget, budget)
		}
		if slice.Content != "" {
			t.Fatalf("budget %d: content = %q, want empty: the slice converged to the retained members", budget, slice.Content)
		}
		// The estimate is the accurate measurement of the final slice.
		final := slice
		final.TokensEstimate = 0
		final.OverBudget = false
		final.Truncated = false
		if slice.TokensEstimate != measureSessionTaskSlice(final) {
			t.Fatalf("budget %d: tokens_estimate = %d, want %d (the final serialized measurement)",
				budget, slice.TokensEstimate, measureSessionTaskSlice(final))
		}
		// Authorization facts stay retained.
		if len(slice.Capabilities) != 1 || slice.Capabilities[0].ID != "cap-x" || slice.ContractGeneration != "gen-tiny" {
			t.Fatalf("budget %d: authorization facts dropped: caps=%v contract=%q", budget, slice.Capabilities, slice.ContractGeneration)
		}
	}
}

// --- degenerate-window coverage loss (R3-degenerate-window-coverage-loss) ---

// On a host where the CLI fixture's measurement window degenerates, both
// tight-budget CLI callers skip their truncation assertion (the degenerate
// branch of derivedTightBudget serves a budget above the whole slice), so a
// truncation regression could pass unnoticed there. This test pins the same
// convergence environment-independently — the Go API carries no temp path,
// so the measurements are identical on every host: a route budget inside
// the window still truncates and converges within budget. Truncation is
// thus asserted on every host, regardless of what the CLI fixture's window
// does.
func TestSessionTaskSliceTightBudgetConvergesAnyHost(t *testing.T) {
	hermeticCLI(t)
	// A wide window by construction: 20 long deny paths make the rendered
	// content contribute far more than the margin, so derivedTightBudget
	// takes its wide-window branch on every host.
	denyPaths := make([]session.RuleEntry, 0, 20)
	for i := 0; i < 20; i++ {
		denyPaths = append(denyPaths, session.RuleEntry{Pattern: fmt.Sprintf("verylongdeniedpathsegment%02d/**", i)})
	}
	s := &session.Session{
		Rules: session.Rules{
			DenyPaths:      denyPaths,
			DenyCommands:   []session.RuleEntry{},
			DenyClasses:    []string{},
			ProtectedPaths: []session.RuleEntry{},
		},
		Tools:              session.Tools{Allowed: []session.ToolEntry{}, Denied: []string{}},
		Subagents:          []session.Subagent{},
		Prompts:            []session.Prompt{},
		Capabilities:       []session.Capability{{ID: "cap-x", Status: "not_granted"}},
		ContractGeneration: "gen-tight",
	}
	// Probe: measure the untruncated slice under the probe budget, exactly
	// as the CLI probe does — the Go API carries no temp path, so these
	// measurements are host-independent.
	probeSlice := buildSessionTaskSlice(taskSliceManifestForBudget(sessionTaskProbeBudget), s, "build")
	if probeSlice.Truncated || probeSlice.OverBudget {
		t.Fatalf("probe: the slice must be served untruncated under the probe budget %d: %+v", sessionTaskProbeBudget, probeSlice)
	}
	retained := probeSlice
	retained.Content = ""
	retained.TokensEstimate = 0
	retained.OverBudget = false
	retained.Truncated = false
	probe := sessionTaskSliceProbe{
		full:     probeSlice.TokensEstimate,
		retained: measureSessionTaskSlice(retained),
	}
	probe.content = probe.full - probe.retained
	budget, tight := derivedTightBudget(t, probe)
	if !tight {
		t.Fatalf("the constructed window must be wide enough for the margin: full = %d, retained = %d", probe.full, probe.retained)
	}
	// Serve under the derived tight budget: the slice truncates and
	// converges within budget — the convergence the degenerate CLI hosts
	// skip, pinned here on every host.
	slice := buildSessionTaskSlice(taskSliceManifestForBudget(budget), s, "build")
	if !slice.Truncated {
		t.Fatalf("truncated = false, want true: the whole slice exceeds the derived budget %d", budget)
	}
	if slice.OverBudget {
		t.Fatalf("over_budget = true, want false: the served slice converged within the budget")
	}
	if slice.TokensEstimate > budget {
		t.Fatalf("tokens_estimate = %d, want <= %d: the served slice converged within the budget", slice.TokensEstimate, budget)
	}
}

// taskSliceManifestForBudget builds the minimal single-route manifest the
// environment-independent convergence tests serve under: route "tight",
// trigger "build", section boundaries, the given budget.
func taskSliceManifestForBudget(budget int) *manifest.Manifest {
	b := budget
	return &manifest.Manifest{Context: &manifest.Context{Tasks: []manifest.ContextTask{{
		ID:           "tight",
		Triggers:     []string{"build"},
		Sections:     []string{"boundaries"},
		BudgetTokens: &b,
	}}}}
}

// --- dropped-section observability (RED, faust-advisory-final T8/S9) --------

// A declared route section that maps to no session member is never a silent
// drop: the additive task_slice.dropped_sections array observes it (in
// declaration order), the text mode carries the marker, and a route with no
// dropped sections serves an empty array — the key is always present.
func TestSessionTaskSliceDroppedSectionsObservable(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
boundaries:
  deny_paths:
    - "secret/**"
context:
  tasks:
    - id: build
      triggers: [build]
      sections: [boundaries, commands, environment]
      budget_tokens: 1000
`)

	code, stdout := runCLI(t, "session", "--task", "build", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	ts, ok := data["task_slice"].(map[string]any)
	if !ok {
		t.Fatalf("data.task_slice missing: %v", data)
	}
	// The known section still maps; the unknown ones are observed, not dropped.
	secs, _ := ts["sections"].([]any)
	if len(secs) != 1 || secs[0] != "boundaries" {
		t.Fatalf("sections = %v, want [boundaries]", ts["sections"])
	}
	dropped, present := ts["dropped_sections"]
	if !present {
		t.Fatalf("task_slice.dropped_sections missing: %v — a declared section with no session member must never be a silent drop", ts)
	}
	arr, _ := dropped.([]any)
	if len(arr) != 2 || arr[0] != "commands" || arr[1] != "environment" {
		t.Fatalf("dropped_sections = %v, want [commands environment] in declaration order", dropped)
	}

	// Text mode carries the marker.
	code, text := runCLI(t, "session", "--task", "build", repo)
	if code != 0 {
		t.Fatalf("text exit = %d, want 0\n%s", code, text)
	}
	if !strings.Contains(text, "dropped_sections: commands, environment") {
		t.Fatalf("text mode must carry the dropped-section marker:\n%s", text)
	}

	// A route with no dropped sections serves the additive key as an empty
	// array — always present, never null.
	plainRepo := envelopeFixtureRepo(t, sessionTaskManifest)
	code, stdout = runCLI(t, "session", "--task", "please build the project", "--json", plainRepo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, stdout)
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ = doc["data"].(map[string]any)
	ts, _ = data["task_slice"].(map[string]any)
	dropped, present = ts["dropped_sections"]
	if !present {
		t.Fatalf("task_slice.dropped_sections missing on a no-drop route: %v", ts)
	}
	arr, isArr := dropped.([]any)
	if !isArr || len(arr) != 0 {
		t.Fatalf("dropped_sections = %v, want an empty array", dropped)
	}
}
