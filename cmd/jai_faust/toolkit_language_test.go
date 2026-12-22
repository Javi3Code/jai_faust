package main

// Tests for `jai_faust show --toolkit` (odd/tasks/faust-toolkit-language.md,
// S1-S3): one compact, deterministic pseudo-language rendering of the
// declared toolkit — tools, denied tools, MCP servers, skills, subagents,
// permissions and the model hint, each with its declared purpose/cost/when
// and its computed grant status. The block is a pure rendering of jai_faust.yml
// plus machine grant state: never a loader, never policy, and it executes
// nothing (S2). These tests pin the full grammar on a rich manifest, the
// header-only case, the deterministic ordering of every section, newline
// flattening, all three grant states, and the --toolkit --json refusal with
// empty stdout.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// toolkitRichManifest declares every surface the grammar renders: two
// tools.allowed entries (one with all three optional fields, one with only
// cost), one denied name, one MCP server with one declared tool identity,
// one skill, one subagent, both permission sides and a model hint, plus two
// handoff obligations.
const toolkitRichManifest = `version: 1
name: toolkit-demo
short: tkdemo
purpose: A demo repository for the toolkit pseudo-language tests.
path: "."
stack:
  - go
tools:
  allowed:
    - name: rg
      why: search the tree
      cost: cheap
      when: locating code
    - name: docker
      cost: expensive
  denied:
    - rm -rf
tooling:
  mcp:
    - name: pg
      transport: stdio
      command: npx
      args: ["-y", "pg-server"]
      tools:
        - name: query
          description: run a read-only query
  skills:
    - skills/demo/SKILL.md
  subagents:
    - name: reviewer
      path: agents/reviewer.md
      description: reviews working-tree diffs
  permissions:
    allow:
      - "git push"
    deny:
      - "git reset"
  model:
    hint: local-only
    reason: cost discipline
handoff:
  must_report:
    - changed_files
    - proof
`

// toolkitRichRepo builds the rich fixture: the manifest plus the files the
// containment rule requires (the skill document and the subagent file exist
// on disk, SPEC §3.5 containment_violation).
func toolkitRichRepo(t *testing.T) string {
	t.Helper()
	repo := fixtureRepo(t, toolkitRichManifest)
	for _, p := range []string{
		filepath.Join(repo, "skills", "demo", "SKILL.md"),
		filepath.Join(repo, "agents", "reviewer.md"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("demo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

// TestToolkitFullGrammarRichManifest pins the whole grammar on the rich
// manifest: the header, then one record per line in the fixed field order of
// S1.2 — tool, denied, mcp, skill, subagent, perm, model, report — with
// missing values as "-", the declared tool count, and every capability
// not_granted on a machine that granted nothing. Two runs are byte-identical
// (invariant 5) and the read writes nothing (invariant 9).
func TestToolkitFullGrammarRichManifest(t *testing.T) {
	bin := faustBin(t)
	repo := toolkitRichRepo(t)
	before := snapshot(t, repo)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "show", "--toolkit")
	if r.exit != 0 {
		t.Fatalf("show --toolkit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "toolkit: v1\n" +
		"tool rg cost=cheap when=locating code why=search the tree\n" +
		"tool docker cost=expensive when=- why=-\n" +
		"denied rm -rf\n" +
		"mcp pg transport=stdio tools=1 grant=not_granted\n" +
		"skill skills/demo/SKILL.md grant=not_granted\n" +
		"subagent reviewer grant=not_granted\n" +
		"perm allow=1 deny=1\n" +
		"model hint=local-only\n" +
		"report changed_files\n" +
		"report proof\n"
	if r.stdout != want {
		t.Fatalf("show --toolkit stdout =\n%s\nwant =\n%s", r.stdout, want)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	// Deterministic: a second run on the same manifest + grants state is
	// byte-identical (invariant 5).
	r2 := runPlanCLI(t, bin, repo, grants, state, "show", "--toolkit")
	if r2 != r {
		t.Fatalf("show --toolkit is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", r, r2)
	}

	// Pure read: the tree is untouched — no file written, no process spawned
	// (invariant 9: reads execute nothing and write nothing).
	assertSnapshotUnchanged(t, repo, before)
}

// TestToolkitGrantStates pins all three grant states in one block: the
// capability granted actively renders granted, the one granted with a 1ns
// expiry is deterministically expired by read time (the seedPlanGrants
// rule: RFC3339 truncates it to the current second), and the untouched one
// renders not_granted. The vocabulary is exactly the one plan/digest serve.
func TestToolkitGrantStates(t *testing.T) {
	bin := faustBin(t)
	repo := toolkitRichRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	state := filepath.Join(t.TempDir(), "state")
	for _, args := range [][]string{
		{"grant", "--allow", "mcp/pg"},
		{"grant", "--allow", "skills/skills/demo/SKILL.md", "--expires-in", "1ns"},
	} {
		g := runPlanCLI(t, bin, repo, grants, state, args...)
		if g.exit != 0 {
			t.Fatalf("%v exit = %d, want 0 (stdout: %q stderr: %q)", args, g.exit, g.stdout, g.stderr)
		}
	}

	r := runPlanCLI(t, bin, repo, grants, state, "show", "--toolkit")
	if r.exit != 0 {
		t.Fatalf("show --toolkit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "toolkit: v1\n" +
		"tool rg cost=cheap when=locating code why=search the tree\n" +
		"tool docker cost=expensive when=- why=-\n" +
		"denied rm -rf\n" +
		"mcp pg transport=stdio tools=1 grant=granted\n" +
		"skill skills/demo/SKILL.md grant=expired\n" +
		"subagent reviewer grant=not_granted\n" +
		"perm allow=1 deny=1\n" +
		"model hint=local-only\n" +
		"report changed_files\n" +
		"report proof\n"
	if r.stdout != want {
		t.Fatalf("show --toolkit stdout =\n%s\nwant =\n%s", r.stdout, want)
	}
}

// TestToolkitHeaderOnly: a manifest with no tooling declarations emits only
// the header line (S1.1).
func TestToolkitHeaderOnly(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, e2eManifest)
	r := runFaust(t, bin, repo, "show", "--toolkit")
	if r.exit != 0 {
		t.Fatalf("show --toolkit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "toolkit: v1\n" {
		t.Fatalf("stdout = %q, want exactly %q", r.stdout, "toolkit: v1\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
}

// toolkitMultilineManifest declares free-text values that carry newlines:
// the renderer flattens them with the existing line-safety helper, so one
// record stays exactly one line.
const toolkitMultilineManifest = `version: 1
name: multiline-demo
short: mldemo
purpose: A demo repository for newline flattening in the toolkit block.
path: "."
stack:
  - go
tools:
  allowed:
    - name: multi
      why: "first line\nsecond line"
      when: "x\ny"
`

// TestToolkitNewlineFlattening: a multi-line why/when renders as one line
// with the newlines flattened to spaces (the agents-line-safety helper), and
// the record count does not move.
func TestToolkitNewlineFlattening(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, toolkitMultilineManifest)
	r := runFaust(t, bin, repo, "show", "--toolkit")
	if r.exit != 0 {
		t.Fatalf("show --toolkit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "toolkit: v1\n" +
		"tool multi cost=- when=x y why=first line second line\n"
	if r.stdout != want {
		t.Fatalf("stdout =\n%q\nwant =\n%q", r.stdout, want)
	}
}

// toolkitPartialManifest declares only some sections: one tool with no
// optional fields and one MCP server with no declared tools. The empty
// sections (denied, skill, subagent, perm, model, report) are omitted and
// the present ones keep their fixed order.
const toolkitPartialManifest = `version: 1
name: partial-demo
short: ptdemo
purpose: A demo repository with only some tooling sections declared.
path: "."
stack:
  - go
tooling:
  mcp:
    - name: pg
      transport: stdio
      command: npx
tools:
  allowed:
    - name: rg
      cost: cheap
`

// TestToolkitEmptySectionsOmitted: empty sections are omitted and the
// deterministic ordering of the present ones holds (S1.2).
func TestToolkitEmptySectionsOmitted(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, toolkitPartialManifest)
	r := runFaust(t, bin, repo, "show", "--toolkit")
	if r.exit != 0 {
		t.Fatalf("show --toolkit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	want := "toolkit: v1\n" +
		"tool rg cost=cheap when=- why=-\n" +
		"mcp pg transport=stdio tools=0 grant=not_granted\n"
	if r.stdout != want {
		t.Fatalf("stdout =\n%q\nwant =\n%q", r.stdout, want)
	}
}

// toolkitRefusalStderr is the exact refusal the --cost precedent sets: the
// --json document is never emitted for a text-only flag, so the refusal goes
// to stderr and stdout stays empty.
const toolkitRefusalStderr = "jai_faust: --toolkit is text-only: --json is a usage error, no JSON document is emitted\n"

// TestToolkitWithJSONIsUsageError: --toolkit --json is a usage error —
// exit 1, empty stdout, the refusal on stderr (S1.3, the --cost precedent).
// No new exit code, no new error code, no JSON key.
func TestToolkitWithJSONIsUsageError(t *testing.T) {
	bin := faustBin(t)
	repo := toolkitRichRepo(t)
	r := runFaust(t, bin, repo, "show", "--toolkit", "--json")
	if r.exit != 1 {
		t.Fatalf("show --toolkit --json exit = %d, want 1 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must be empty, got %q", r.stdout)
	}
	if r.stderr != toolkitRefusalStderr {
		t.Fatalf("stderr = %q, want exactly %q", r.stderr, toolkitRefusalStderr)
	}
}

// TestToolkitMutualExclusionsAndOwnership: --toolkit renders exactly one
// block, so it is mutually exclusive with --agents-md and --task (each would
// put more than the block on stdout), and it belongs to show alone — every
// other command keeps the plain unknown-flag refusal. All usage errors:
// exit 1, empty stdout.
func TestToolkitMutualExclusionsAndOwnership(t *testing.T) {
	bin := faustBin(t)
	repo := toolkitRichRepo(t)
	for _, args := range [][]string{
		{"show", "--toolkit", "--agents-md"},
		{"show", "--toolkit", "--task", "build"},
		{"plan", "--toolkit"},
	} {
		r := runFaust(t, bin, repo, args...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (stdout: %q stderr: %q)", args, r.exit, r.stdout, r.stderr)
		}
		if r.stdout != "" {
			t.Fatalf("%v stdout must be empty, got %q", args, r.stdout)
		}
		if r.stderr == "" {
			t.Fatalf("%v stderr must carry the refusal", args)
		}
	}
}

// TestToolkitCorruptedGrantsFailClosed pins the S1.2 fail-closed rule on a
// grants file the read cannot trust: a corrupted grants file (present at the
// store's 0600 mode but unparsable) leaves the store empty, so every
// capability reports not_granted — never granted, never expired — while the
// read itself stays exit 0 and stdout stays exactly the one block. The
// independent verifier confirmed the behaviour; this test pins it.
func TestToolkitCorruptedGrantsFailClosed(t *testing.T) {
	bin := faustBin(t)
	repo := toolkitRichRepo(t)
	grants := filepath.Join(t.TempDir(), "grants.yml")
	// A corrupted grants file: mode 0600 (the store's hard requirement, so
	// the mode check passes) but unparsable YAML, so the load fails and the
	// store stays empty.
	if err := os.WriteFile(grants, []byte("this is not a grants file: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "state")

	r := runPlanCLI(t, bin, repo, grants, state, "show", "--toolkit")
	if r.exit != 0 {
		t.Fatalf("show --toolkit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if strings.Contains(r.stdout, "grant=granted") {
		t.Fatalf("a corrupted grants file must fail closed, but stdout carries grant=granted:\n%s", r.stdout)
	}
	if strings.Contains(r.stdout, "grant=expired") {
		t.Fatalf("a corrupted grants file must fail closed, but stdout carries grant=expired:\n%s", r.stdout)
	}
	// Every capability reports not_granted: the full block, identical to the
	// never-granted rendering.
	want := "toolkit: v1\n" +
		"tool rg cost=cheap when=locating code why=search the tree\n" +
		"tool docker cost=expensive when=- why=-\n" +
		"denied rm -rf\n" +
		"mcp pg transport=stdio tools=1 grant=not_granted\n" +
		"skill skills/demo/SKILL.md grant=not_granted\n" +
		"subagent reviewer grant=not_granted\n" +
		"perm allow=1 deny=1\n" +
		"model hint=local-only\n" +
		"report changed_files\n" +
		"report proof\n"
	if r.stdout != want {
		t.Fatalf("show --toolkit stdout =\n%s\nwant =\n%s", r.stdout, want)
	}
}
