package main

// Golden pin for `jai_faust show --agents-md --mode pointer` through the public
// CLI: the pointer block names `jai_faust plan --json` and the attribution verbs
// (`jai_faust check`, with `jai_faust baseline` and `jai_faust delta` as its siblings) in
// its expand list, so a harness reading the block has the reason to call
// `plan` — the command that serves the orientation envelope — and the verb
// that attributes a failure to the base. The unit-level exact-byte pins of
// the block live in internal/cli/show_agents_md_test.go; this one pins what
// the binary emits for a fixture repository, note tail included.

import (
	"path/filepath"
	"strings"
	"testing"
)

// wantAgentsMDPointer is the full stdout of the pointer block for
// lsShowManifest: the pointer skeleton with the plan and check lines in the
// expand list, followed by the machine-state note `show` prints after the
// block (the manifest declares build and test commands, so the check set is
// declared and the hermetic machine has granted nothing).
const wantAgentsMDPointer = "<!-- jai_faust:begin -->\n" +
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
	"<!-- jai_faust:end -->\n" +
	"declared checks: not granted on this machine (checks/declared); `jai_faust grant --allow checks/declared` grants them\n"

func TestShowAgentsMDPointerNamesPlanAndCheck(t *testing.T) {
	bin := faustBin(t)
	repo := lsShowRepo(t)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "show", "--agents-md", "--mode", "pointer")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != wantAgentsMDPointer {
		t.Fatalf("pointer block =\n%s\nwant =\n%s", r.stdout, wantAgentsMDPointer)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	// Pure read: the pointer block names commands, writes nothing.
	assertSnapshotUnchanged(t, repo, before)
}

// The compact digest travels in the show --task --json envelope and survives
// python3 -m json.tool as one document; its tokens_estimate is strictly lower
// than the full task-slice render of the same manifest, and the pointer golden
// already pins the line naming it.
func TestShowTaskDigestJSONPipesAndCheaperThanFullRender(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "nothing matches this task", "--json")
	if r.exit != 0 {
		t.Fatalf("show --task (no match) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	jsonToolPretty(t, "show --task --json (no match)", r.stdout)
	fullData, _ := oneEnvelope(t, r)["data"].(map[string]any)
	fullEst, _ := fullData["tokens_estimate"].(float64)
	digest, ok := fullData["digest"].(map[string]any)
	if !ok {
		t.Fatalf("data.digest missing from show --task --json: %v", fullData)
	}
	dest, _ := digest["tokens_estimate"].(float64)
	if dest <= 0 || dest >= fullEst {
		t.Fatalf("digest tokens_estimate = %v, want > 0 and strictly lower than the full slice render %v", dest, fullEst)
	}

	// A routed task serves the digest too, in the same shape.
	r2 := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "build it", "--json")
	if r2.exit != 0 {
		t.Fatalf("show --task exit = %d, want 0 (stdout: %q stderr: %q)", r2.exit, r2.stdout, r2.stderr)
	}
	jsonToolPretty(t, "show --task --json", r2.stdout)
	data, _ := oneEnvelope(t, r2)["data"].(map[string]any)
	if d, ok := data["digest"].(map[string]any); !ok || d["route"] != "build-task" {
		t.Fatalf("routed digest wrong: %v", data["digest"])
	}
}

// TestShowTaskJSONCarriesContractGeneration (S1.1/S1.2/S1.3): `show --task
// --json` emits the additive data.contract_generation key — the value `schema
// --json` serves for the same binary — as the last key of data; a repeat
// invocation is byte-identical, the text output stays byte-identical and
// carries no hash, and the read writes nothing.
func TestShowTaskJSONCarriesContractGeneration(t *testing.T) {
	bin := faustBin(t)
	repo := planFixtureRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	want := servedContractGeneration(t)

	before := snapshot(t, repo)
	first := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "build", "--json")
	if first.exit != 0 {
		t.Fatalf("show --task --json exit = %d (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	data, _ := oneEnvelope(t, first)["data"].(map[string]any)
	if got, _ := data["contract_generation"].(string); got != want {
		t.Fatalf("show --task data.contract_generation = %q, want schema --json's %q", got, want)
	}
	if !strings.Contains(first.stdout, `"contract_generation":"`+want+`"},"warnings":`) {
		t.Fatalf("data.contract_generation must ride as the last key of data: %q", first.stdout)
	}

	second := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "build", "--json")
	if second != first {
		t.Fatalf("show --task --json is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", first, second)
	}

	textFirst := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "build")
	textSecond := runPlanCLI(t, bin, repo, grants, state, "show", "--task", "build")
	if textFirst.exit != 0 || textFirst != textSecond {
		t.Fatalf("show --task text not byte-identical on repeat: %+v vs %+v", textFirst, textSecond)
	}
	if strings.Contains(textFirst.stdout, "contract_generation") {
		t.Fatalf("show --task text must stay byte-identical (no contract_generation): %q", textFirst.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
}
