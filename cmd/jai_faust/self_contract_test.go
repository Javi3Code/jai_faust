package main

// self_contract_test.go — the repository declares its own contract (S8 of
// odd/tasks/faust-completion-pass.md): the root jai_faust.yml is part of this
// tree and the tool itself accepts it. Every test here runs the built binary
// through the same serve path the CLI uses — `validate`, `show --json` and
// `plan --json` at the repo root — with the hermetic env plus an isolated
// grants file and state dir, so nothing touches the real machine state and no
// network call is made (validate/show/plan are pure reads, invariant 9).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// faustRepoRoot walks up from the test's working directory (cmd/jai_faust) to the
// directory holding go.mod and .git — the repository root whose jai_faust.yml is
// the contract under test. It does not look for jai_faust.yml itself: the point
// of the test is that the manifest must exist there.
func faustRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no repository root (go.mod + .git) found above the test directory")
		}
		dir = parent
	}
}

// selfCLIEnv prepares the isolated grants file and state dir the self
// contract runs use, and returns them. The state dir must stay untouched:
// validate, show and plan write nothing (invariant 9).
func selfCLIEnv(t *testing.T) (grants, state string) {
	t.Helper()
	home := t.TempDir()
	grants = filepath.Join(home, "grants.yml")
	state = filepath.Join(home, "state")
	return grants, state
}

// assertStateUntouched fails when the state dir gained any entry: the three
// commands under test are pure reads.
func assertStateUntouched(t *testing.T, state string) {
	t.Helper()
	entries, err := os.ReadDir(state)
	if err != nil {
		if os.IsNotExist(err) {
			return // never created: also untouched
		}
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("state dir %s must stay untouched by reads, found %d entries", state, len(entries))
	}
}

// decodeEnvelope decodes the faust/v1 JSON document and returns its data.
func decodeEnvelope(t *testing.T, stdout string) map[string]any {
	t.Helper()
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if env["schema"] != "faust/v1" {
		t.Fatalf("envelope schema = %v, want faust/v1", env["schema"])
	}
	if env["ok"] != true {
		t.Fatalf("envelope ok = %v, want true (stderr: %q)", env["ok"], "")
	}
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("envelope data is null: %v", env)
	}
	return data
}

// TestSelfContractManifestValidates pins that the repository's own root
// jai_faust.yml validates through the serve path the CLI uses: `jai_faust validate
// --json` at the repo root exits 0 with a faust/v1 envelope, and the run
// writes nothing.
func TestSelfContractManifestValidates(t *testing.T) {
	bin := faustBin(t)
	repo := faustRepoRoot(t)
	manifestPath := filepath.Join(repo, "jai_faust.yml")
	if _, err := os.Stat(manifestPath); err != nil {
		t.Fatalf("the repository must declare its own contract at %s: %v", manifestPath, err)
	}
	grants, state := selfCLIEnv(t)
	r := runPlanCLI(t, bin, repo, grants, state, "validate", "--json")
	if r.exit != 0 {
		t.Fatalf("jai_faust validate --json at repo root exit = %d, want 0 (stdout: %q stderr: %q)",
			r.exit, r.stdout, r.stderr)
	}
	decodeEnvelope(t, r.stdout)
	assertStateUntouched(t, state)
}

// TestSelfContractShowRendersTheRepo pins that `jai_faust show --json` on this
// repo serves the declared contract: identity, the three commands AGENTS.md
// names, the boundary denies and the committed contract documents.
func TestSelfContractShowRendersTheRepo(t *testing.T) {
	bin := faustBin(t)
	repo := faustRepoRoot(t)
	grants, state := selfCLIEnv(t)
	r := runPlanCLI(t, bin, repo, grants, state, "show", "--json")
	if r.exit != 0 {
		t.Fatalf("jai_faust show --json at repo root exit = %d, want 0 (stdout: %q stderr: %q)",
			r.exit, r.stdout, r.stderr)
	}
	data := decodeEnvelope(t, r.stdout)

	if data["name"] != "jai_faust" || data["short"] != "jai-faust" {
		t.Fatalf("show identity = %v/%v, want jai_faust/jai-faust", data["name"], data["short"])
	}

	// The three commands the repo's AGENTS.md already names. `vet` is not a
	// canonical commands key (build/test/lint/run only), so the contract
	// declares it under the documented x- extension.
	cmds, _ := data["commands"].(map[string]any)
	if cmds == nil {
		t.Fatalf("show commands is null: %v", data["commands"])
	}
	wantCmds := map[string]string{
		"build": "go build ./...",
		"x-vet": "go vet ./...",
		"test":  "go test ./... -count=1",
	}
	for key, want := range wantCmds {
		entry, ok := cmds[key].(map[string]any)
		if !ok {
			t.Fatalf("show commands[%q] missing: %v", key, cmds)
		}
		if entry["cmd"] != want {
			t.Fatalf("show commands[%q].cmd = %v, want %q", key, entry["cmd"], want)
		}
	}

	// The boundaries: the untracked agent scaffolding and .git are denied;
	// the deny_commands are tier shapes only.
	bd, _ := data["boundaries"].(map[string]any)
	if bd == nil {
		t.Fatalf("show boundaries is null: %v", data["boundaries"])
	}
	denyPaths, _ := bd["deny_paths"].([]any)
	for _, want := range []string{"odd/**", ".agents/**", ".git/**"} {
		found := false
		for _, p := range denyPaths {
			if p == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("show boundaries.deny_paths missing %q: %v", want, denyPaths)
		}
	}
	denyCommands, _ := bd["deny_commands"].([]any)
	for _, c := range denyCommands {
		s, _ := c.(string)
		if s != "git push --force" && s != "git reset --hard" {
			t.Fatalf("deny_commands carries %q: only always-blocked-tier shapes belong there", s)
		}
	}
	if len(denyCommands) != 2 {
		t.Fatalf("deny_commands = %v, want exactly the two tier shapes", denyCommands)
	}

	// The committed contract document an agent should read first: tracked
	// paths only (docs/ and the root AGENTS.md are local scaffolding).
	ctx, _ := data["context"].(map[string]any)
	if ctx == nil {
		t.Fatalf("show context is null: %v", data["context"])
	}
	docs, _ := ctx["docs"].([]any)
	for _, want := range []string{"README.md"} {
		found := false
		for _, d := range docs {
			if d == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("show context.docs missing %q: %v", want, docs)
		}
	}
	assertStateUntouched(t, state)
}

// TestSelfContractPlanRendersTheRepo pins that `jai_faust plan --json` on this
// repo renders the manifest: version 1, the declared context documents as
// context_docs, no context_links (the repo has no remote), and exactly one
// capability — the checks/declared set the verification section declares —
// not granted: nothing auto-enables, and validate/show need no grant.
func TestSelfContractPlanRendersTheRepo(t *testing.T) {
	bin := faustBin(t)
	repo := faustRepoRoot(t)
	grants, state := selfCLIEnv(t)
	r := runPlanCLI(t, bin, repo, grants, state, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("jai_faust plan --json at repo root exit = %d, want 0 (stdout: %q stderr: %q)",
			r.exit, r.stdout, r.stderr)
	}
	data := decodeEnvelope(t, r.stdout)

	if data["manifest_version"] != float64(1) {
		t.Fatalf("plan manifest_version = %v, want 1", data["manifest_version"])
	}
	docs, ok := data["context_docs"].([]any)
	if !ok {
		t.Fatalf("plan context_docs is not a list: %v", data["context_docs"])
	}
	joined := strings.Join(func() []string {
		out := make([]string, 0, len(docs))
		for _, d := range docs {
			s, _ := d.(string)
			out = append(out, s)
		}
		return out
	}(), ",")
	for _, want := range []string{"README.md"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("plan context_docs missing %q: %v", want, data["context_docs"])
		}
	}
	if links := data["context_links"]; links != nil && len(links.([]any)) != 0 {
		t.Fatalf("plan context_links = %v, want empty: the repo has no remote", links)
	}
	caps, ok := data["capabilities"].([]any)
	if !ok {
		t.Fatalf("plan capabilities is not a list: %v", data["capabilities"])
	}
	if len(caps) != 1 {
		t.Fatalf("plan capabilities = %v, want exactly the checks/declared capability", caps)
	}
	cap0, _ := caps[0].(map[string]any)
	if cap0["id"] != "checks/declared" || cap0["type"] != "checks" {
		t.Fatalf("plan capability = %v, want checks/declared", cap0)
	}
	if cap0["status"] != "not_granted" {
		t.Fatalf("checks/declared status = %v, want not_granted: nothing auto-enables", cap0["status"])
	}
	cmds, _ := data["commands"].(map[string]any)
	if cmds["build"] != "go build ./..." || cmds["test"] != "go test ./... -count=1" {
		t.Fatalf("plan commands = %v, want the AGENTS.md build/test commands", cmds)
	}
	assertStateUntouched(t, state)
}
