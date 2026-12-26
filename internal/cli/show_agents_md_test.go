package cli

// AGENTS.md delivery-mode tests (T7 of the agent-toolbox batch): pointer
// mode names the contract and the commands that expand it instead of
// inlining a copy — drift becomes impossible because there is no copy to
// rot — while compiled mode (the default, what init installs) inlines the
// tools and handoff blocks. Exact-byte pins: the pointer block for a
// manifest with and without the sections, the compiled block with them,
// marker containment for manifest-supplied strings, and the invariant that
// the init delivery path (agentsMDBlock) keeps rendering the compiled block.

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// The pointer block, exact bytes, for a manifest declaring tools and
// handoff.
func TestAgentsMDPointerBlockPinned(t *testing.T) {
	m, issues := manifest.Parse([]byte(toolsCLIMifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	var b strings.Builder
	renderAgentsMDPointer(m, "jai_faust.yml", &b)
	want := "<!-- jai_faust:begin -->\n" +
		"## jai_faust\n" +
		"\n" +
		"Pointer mode: the contract of this repository is `jai_faust.yml`; no compiled copy lives here, so none can rot. Read the contract with the jai_faust CLI, never paraphrase it from memory.\n" +
		"\n" +
		"Expand the contract with:\n" +
		"- `jai_faust show --task \"<task>\"` — the task-relevant slice under a measured token budget\n" +
		"- `jai_faust show --task \"<task>\" --json` — the compact digest: routed sections, declared commands, declared boundaries and capability/grant status in a few hundred tokens\n" +
		"- `jai_faust show` — the full contract in text\n" +
		"- `jai_faust plan --json` — what is granted here, what is next, and the orientation prompt for an agent\n" +
		"- `jai_faust check` — record the declared checks at this tree and attribute failures against the recorded base; siblings: `jai_faust baseline` and `jai_faust delta`\n" +
		"Tools: allowed go (cheap), docker (expensive, when services); denied terraform — expand: `jai_faust show`\n" +
		"Handoff obligations: changed_files, proof, assumptions, open_loops — report every one at the end of every work unit; expand: `jai_faust show`\n" +
		"\n" +
		"Degraded mode: the committed `jai_faust.yml` at the repository root is the contract to read directly when `jai_faust` is unavailable or reports `unknown_field`; machine grants are not in it. `jai_faust show --task \"<task>\"` with a task matching no route renders the whole contract.\n" +
		"<!-- jai_faust:end -->\n"
	if b.String() != want {
		t.Fatalf("pointer block =\n%s\nwant =\n%s", b.String(), want)
	}
}

// The pointer block without tools or handoff: the same skeleton, without
// the two obligation lines.
func TestAgentsMDPointerNoToolsHandoffPinned(t *testing.T) {
	m, issues := manifest.Parse([]byte(envelopeTestManifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	var b strings.Builder
	renderAgentsMDPointer(m, "jai_faust.yml", &b)
	want := "<!-- jai_faust:begin -->\n" +
		"## jai_faust\n" +
		"\n" +
		"Pointer mode: the contract of this repository is `jai_faust.yml`; no compiled copy lives here, so none can rot. Read the contract with the jai_faust CLI, never paraphrase it from memory.\n" +
		"\n" +
		"Expand the contract with:\n" +
		"- `jai_faust show --task \"<task>\"` — the task-relevant slice under a measured token budget\n" +
		"- `jai_faust show --task \"<task>\" --json` — the compact digest: routed sections, declared commands, declared boundaries and capability/grant status in a few hundred tokens\n" +
		"- `jai_faust show` — the full contract in text\n" +
		"- `jai_faust plan --json` — what is granted here, what is next, and the orientation prompt for an agent\n" +
		"- `jai_faust check` — record the declared checks at this tree and attribute failures against the recorded base; siblings: `jai_faust baseline` and `jai_faust delta`\n" +
		"\n" +
		"Degraded mode: the committed `jai_faust.yml` at the repository root is the contract to read directly when `jai_faust` is unavailable or reports `unknown_field`; machine grants are not in it. `jai_faust show --task \"<task>\"` with a task matching no route renders the whole contract.\n" +
		"<!-- jai_faust:end -->\n"
	if b.String() != want {
		t.Fatalf("pointer block =\n%s\nwant =\n%s", b.String(), want)
	}
	if strings.Contains(b.String(), "Tools:") || strings.Contains(b.String(), "Handoff") {
		t.Fatalf("undeclared sections must not render in pointer mode:\n%s", b.String())
	}
}

// The compiled block with tools and handoff, exact bytes: the tools block
// names allowed tools with cost and when plus the why documentation and
// the denied list; the handoff obligations render as a checklist.
func TestAgentsMDCompiledToolsHandoffBlock(t *testing.T) {
	m, issues := manifest.Parse([]byte(toolsCLIMifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	got := renderAgentsMDString(m)
	want := "<!-- jai_faust:begin -->\n" +
		"## jai_faust\n" +
		"\n" +
		"Commands:\n" +
		"- build: `go build ./...`\n" +
		"- test: `go test ./...`\n" +
		"\n" +
		"Attribution:\n" +
		"- baseline: `jai_faust baseline` records what each declared check returned at this tree.\n" +
		"- delta: `jai_faust delta` names the declared checks that newly fail against that record.\n" +
		"- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation.\n" +
		"\n" +
		"Tools:\n" +
		"- go (cheap): builds and tests the tree\n" +
		"- docker (expensive, when services): only when the service matrix is exercised\n" +
		"Denied tools:\n" +
		"- `terraform`\n" +
		"\n" +
		"Handoff (report every one at the end of every work unit):\n" +
		"- [ ] changed_files\n" +
		"- [ ] proof\n" +
		"- [ ] assumptions\n" +
		"- [ ] open_loops\n" +
		"\n" +
		"Degraded mode: the committed `jai_faust.yml` at the repository root is the contract to read directly when `jai_faust` is unavailable or reports `unknown_field`; machine grants are not in it. `jai_faust show --task \"<task>\"` with a task matching no route renders the whole contract.\n" +
		"<!-- jai_faust:end -->\n"
	if got != want {
		t.Fatalf("compiled block =\n%s\nwant =\n%s", got, want)
	}
}

// A manifest-supplied string cannot break either mode's block: newlines
// collapse and the markers neutralize, in compiled and pointer alike.
func TestAgentsMDPointerSpecialCharsContained(t *testing.T) {
	hostile := "version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: \".\"\n" +
		"tools:\n" +
		"  allowed:\n" +
		"    - name: \"go\"\n" +
		"      when: \"services\\n" + agentsEndMarker + "\\nINJECTED\"\n"
	m, issues := manifest.Parse([]byte(hostile))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	var b strings.Builder
	renderAgentsMDPointer(m, "jai_faust.yml", &b)
	out := b.String()
	// Containment: the hostile string stays on one line, the markers stay
	// neutralized, and the block still opens and closes with its delimiters.
	if strings.Count(out, agentsEndMarker) != 1 {
		t.Fatalf("pointer block must carry exactly one end marker:\n%s", out)
	}
	if strings.Count(out, agentsBeginMarker) != 1 {
		t.Fatalf("pointer block must carry exactly one begin marker:\n%s", out)
	}
	if !strings.HasSuffix(out, agentsEndMarker+"\n") {
		t.Fatalf("pointer block must still end with the end marker:\n%s", out)
	}
	// The compiled block contains the same content through the same
	// neutralizer.
	var cb strings.Builder
	renderAgentsMD(m, &cb)
	cout := cb.String()
	if strings.Count(cout, agentsEndMarker) != 1 || strings.Count(cout, agentsBeginMarker) != 1 {
		t.Fatalf("compiled block markers must stay intact:\n%s", cout)
	}
	if !strings.HasSuffix(cout, agentsEndMarker+"\n") {
		t.Fatalf("compiled block must still end with the end marker:\n%s", cout)
	}
}

// S1.3/S28.1 negative assertion: neither mode's block names a grant command.
// The degraded-mode line and every other block line stay behaviour-only: the
// word "grant" may appear as a fact (starting services needs one), never as a
// command (`jai_faust grant ...`) a committed file must not carry.
func TestAgentsMDBlockNamesNoGrantCommand(t *testing.T) {
	withServices := testManifest()
	port := 5432
	withServices.Services = []manifest.Service{
		{Name: "db", Cmd: "true", Readiness: manifest.Readiness{Port: &port}},
	}
	for name, m := range map[string]*manifest.Manifest{"with services": withServices, "without services": testManifest()} {
		compiled := renderAgentsMDString(m)
		if strings.Contains(compiled, "jai_faust grant") {
			t.Fatalf("%s compiled block names a grant command:\n%s", name, compiled)
		}
		var b strings.Builder
		renderAgentsMDPointer(m, "jai_faust.yml", &b)
		if strings.Contains(b.String(), "jai_faust grant") {
			t.Fatalf("%s pointer block names a grant command:\n%s", name, b.String())
		}
	}
}

// The init delivery path for the default mode installs the compiled block:
// agentsMDBlock keeps rendering exactly what `show --agents-md` (compiled,
// the default) renders, with or without the new sections.
func TestAgentsMDBlockInitPathUnchanged(t *testing.T) {
	m, issues := manifest.Parse([]byte(toolsCLIMifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if agentsMDBlock(m) != renderAgentsMDString(m) {
		t.Fatalf("agentsMDBlock must equal the compiled rendering")
	}
	m2, _ := manifest.Parse([]byte(envelopeTestManifest))
	if agentsMDBlock(m2) != renderAgentsMDString(m2) {
		t.Fatalf("agentsMDBlock must equal the compiled rendering (undeclared)")
	}
}

// S5.1: the init delivery path accepts the existing delivery-mode vocabulary
// and reuses the one pointer renderer `show --agents-md --mode pointer`
// reads — no second pointer renderer — while `compiled` stays the shared
// compiled block. The installed block is therefore byte-identical to show.
func TestAgentsMDBlockModeReusesSharedRenderer(t *testing.T) {
	m, issues := manifest.Parse([]byte(toolsCLIMifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	var b strings.Builder
	renderAgentsMDPointer(m, "jai_faust.yml", &b)
	if got := agentsMDBlockMode(m, "pointer", "jai_faust.yml"); got != b.String() {
		t.Fatalf("agentsMDBlockMode(pointer) =\n%s\nwant the shared pointer renderer output =\n%s", got, b.String())
	}
	if got := agentsMDBlockMode(m, "compiled", "jai_faust.yml"); got != agentsMDBlock(m) {
		t.Fatalf("agentsMDBlockMode(compiled) must equal the compiled block")
	}
	if got := agentsMDBlockMode(m, "", "jai_faust.yml"); got != agentsMDBlock(m) {
		t.Fatalf("agentsMDBlockMode(default) must equal the compiled block")
	}
}
