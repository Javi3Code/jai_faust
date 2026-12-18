package main

// Golden pin for `faust show --agents-md --mode pointer` through the public
// CLI: the pointer block names `faust plan --json` and the attribution verbs
// (`faust check`, with `faust baseline` and `faust delta` as its siblings) in
// its expand list, so a harness reading the block has the reason to call
// `plan` — the command that serves the orientation envelope — and the verb
// that attributes a failure to the base. The unit-level exact-byte pins of
// the block live in internal/cli/show_agents_md_test.go; this one pins what
// the binary emits for a fixture repository, note tail included.

import (
	"testing"
)

// wantAgentsMDPointer is the full stdout of the pointer block for
// lsShowManifest: the pointer skeleton with the plan and check lines in the
// expand list, followed by the machine-state note `show` prints after the
// block (the manifest declares build and test commands, so the check set is
// declared and the hermetic machine has granted nothing).
const wantAgentsMDPointer = "<!-- faust:begin -->\n" +
	"## faust\n" +
	"\n" +
	"Pointer mode: the contract of this repository is `faust.yml`; no compiled copy lives here, so none can rot. Read the contract with the faust CLI, never paraphrase it from memory.\n" +
	"\n" +
	"Expand the contract with:\n" +
	"- `faust show --task \"<task>\"` — the task-relevant slice under a measured token budget\n" +
	"- `faust show` — the full contract in text\n" +
	"- `faust plan --json` — what is granted here, what is next, and the orientation prompt for an agent\n" +
	"- `faust check` — record the declared checks at this tree and attribute failures against the recorded base; siblings: `faust baseline` and `faust delta`\n" +
	"\n" +
	"Degraded mode: the committed `faust.yml` at the repository root is the contract to read directly when `faust` is unavailable or reports `unknown_field`; machine grants are not in it. `faust show --task \"<task>\"` with a task matching no route renders the whole contract.\n" +
	"<!-- faust:end -->\n" +
	"declared checks: not granted on this machine (checks/declared); `faust grant --allow checks/declared` grants them\n"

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