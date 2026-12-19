package cli

// Behavior-level tests for the MCP consumption path and grant expiry (declared
// debt in odd/tasks/faust-agent-toolbox.md, L12/L20): an expired grant at
// `mcp --serve` is refused with exit 5 and error.code grant_expired, never as
// capability_not_granted (SPEC §4.4 row 5, §5.1, §5.5), and `mcp --list`
// reports the same `expired` status `grant --list` reports so the two surfaces
// agree. Pinned through the public interface (Main) and the documented grants
// file only; every refused path must write nothing and spawn nothing.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const mcpExpiryManifest = `version: 1
name: mcpexp
short: mcpexp
purpose: A demo repository for MCP grant expiry tests.
path: "."
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
`

// mcpExpiryStamp is a fixed expiry in the past: expiry is a static check at
// consumption time against the clock, so no test waits for time to pass.
const mcpExpiryStamp = "2020-01-01T00:00:00Z"

// mcpExpiryEnv isolates the machine (home, config dir, grants file, state dir)
// and writes a repo declaring one stdio MCP capability.
func mcpExpiryEnv(t *testing.T) (repo, grantsPath, stateDir string) {
	t.Helper()
	grantsPath = hermeticCLI(t)
	stateDir = filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	repo = envelopeFixtureRepo(t, mcpExpiryManifest)
	return repo, grantsPath, stateDir
}

// mcpExpiryGrant grants the declared mcp capability through the public CLI.
func mcpExpiryGrant(t *testing.T, repo string) {
	t.Helper()
	code, out := runCLI(t, "grant", "--allow", "mcp/demo", repo)
	if code != 0 {
		t.Fatalf("grant --allow mcp/demo: exit %d, want 0\n%s", code, out)
	}
}

type mcpListCapability struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Transport   string `json:"transport"`
	Fingerprint string `json:"fingerprint"`
	Granted     bool   `json:"granted"`
	Status      string `json:"status"`
}

type mcpListDoc struct {
	Schema   string `json:"schema"`
	Command  string `json:"command"`
	OK       bool   `json:"ok"`
	Warnings []any  `json:"warnings"`
	Data     struct {
		Capabilities []mcpListCapability `json:"capabilities"`
		GrantedCount int                 `json:"granted_count"`
		Total        int                 `json:"total"`
	} `json:"data"`
	Meta struct {
		ExitCode int `json:"exit_code"`
	} `json:"meta"`
	Next []any `json:"next"`
}

// listDoc parses one `mcp --list --json` document and pins the envelope shape
// (invariant 1): one faust/v1 document, ok true, exit 0, non-null warnings.
func listDoc(t *testing.T, out string) mcpListDoc {
	t.Helper()
	assertEnvelopeWarnings(t, "mcp --list --json", out)
	var doc mcpListDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	if doc.Schema != "faust/v1" || doc.Command != "mcp --list" || !doc.OK || doc.Meta.ExitCode != 0 {
		t.Fatalf("envelope wrong: %+v\n%s", doc, out)
	}
	if doc.Next == nil {
		t.Fatalf("next must be a JSON array, never null:\n%s", out)
	}
	return doc
}

// namesGrantAll reports whether s names the blanket grant command. It is not a
// plain substring test: `jai_faust grant --allow <capability>` starts with the same
// bytes and is the narrow command, so an occurrence only counts when it is not
// continued by "ow" (same rule as cmd/jai_faust's namesGrantAll).
func namesGrantAll(s string) bool {
	const blanket = "jai_faust grant --all"
	for i := 0; ; {
		j := strings.Index(s[i:], blanket)
		if j < 0 {
			return false
		}
		j += i
		if !strings.HasPrefix(s[j+len(blanket):], "ow") {
			return true
		}
		i = j + 1
	}
}

// ---- S2: mcp --list reports the same expired status grant --list does ----

func TestMcpListExpiredStatusJSON(t *testing.T) {
	repo, grantsPath, _ := mcpExpiryEnv(t)
	mcpExpiryGrant(t, repo)
	expireGrantsFile(t, grantsPath, mcpExpiryStamp)

	code, out, stderr := runCLIWithStderr(t, "mcp", "--list", "--json", repo)
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want exit 0 and empty stderr\n%s", code, stderr, out)
	}
	doc := listDoc(t, out)
	if len(doc.Data.Capabilities) != 1 {
		t.Fatalf("capabilities = %d, want 1\n%s", len(doc.Data.Capabilities), out)
	}
	cap := doc.Data.Capabilities[0]
	// Existing fields keep their names, types and meaning.
	if cap.ID != "mcp/demo" || cap.Name != "demo" || cap.Transport != "stdio" || cap.Fingerprint == "" {
		t.Fatalf("existing capability fields wrong: %+v", cap)
	}
	if cap.Granted {
		t.Fatalf("an expired grant must never be reported granted: %+v", cap)
	}
	if cap.Status != "expired" {
		t.Fatalf("status = %q, want expired (the same status grant --list reports)\n%s", cap.Status, out)
	}
	if doc.Data.GrantedCount != 0 || doc.Data.Total != 1 {
		t.Fatalf("granted_count/total = %d/%d, want 0/1: an expired grant is not granted",
			doc.Data.GrantedCount, doc.Data.Total)
	}
}

func TestMcpListExpiredStatusText(t *testing.T) {
	repo, grantsPath, _ := mcpExpiryEnv(t)
	mcpExpiryGrant(t, repo)
	expireGrantsFile(t, grantsPath, mcpExpiryStamp)

	_, jout := runCLI(t, "mcp", "--list", "--json", repo)
	fp := listDoc(t, jout).Data.Capabilities[0].Fingerprint

	code, out, stderr := runCLIWithStderr(t, "mcp", "--list", repo)
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want exit 0 and empty stderr\n%s", code, stderr, out)
	}
	want := "declared mcp capabilities:\n  mcp/demo  expired  " + fp + "\n"
	if out != want {
		t.Fatalf("text = %q, want %q", out, want)
	}
	if strings.Contains(out, "not_granted") {
		t.Fatalf("an expired grant must not render as not_granted: %q", out)
	}
}

// ---- S2 preserve: granted and not_granted keep their status ----

func TestMcpListStatusesWithoutAndWithAValidGrant(t *testing.T) {
	repo, grantsPath, _ := mcpExpiryEnv(t)

	code, out, stderr := runCLIWithStderr(t, "mcp", "--list", "--json", repo)
	if code != 0 || stderr != "" {
		t.Fatalf("no grants: exit = %d, stderr = %q\n%s", code, stderr, out)
	}
	doc := listDoc(t, out)
	if len(doc.Data.Capabilities) != 1 || doc.Data.Capabilities[0].Granted ||
		doc.Data.Capabilities[0].Status != "not_granted" || doc.Data.GrantedCount != 0 {
		t.Fatalf("missing grant must stay not_granted and not granted: %+v", doc.Data)
	}
	fp := doc.Data.Capabilities[0].Fingerprint
	code, text, _ := runCLIWithStderr(t, "mcp", "--list", repo)
	if code != 0 {
		t.Fatalf("text list exit = %d, want 0\n%s", code, text)
	}
	if want := "declared mcp capabilities:\n  mcp/demo  not_granted  " + fp + "\n"; text != want {
		t.Fatalf("no-grant text = %q, want %q", text, want)
	}

	mcpExpiryGrant(t, repo)
	if _, err := os.Stat(grantsPath); err != nil {
		t.Fatalf("grant --allow wrote no grants file: %v", err)
	}
	code, out = runCLI(t, "mcp", "--list", "--json", repo)
	if code != 0 {
		t.Fatalf("granted list exit = %d, want 0\n%s", code, out)
	}
	doc = listDoc(t, out)
	if !doc.Data.Capabilities[0].Granted || doc.Data.Capabilities[0].Status != "granted" ||
		doc.Data.GrantedCount != 1 || doc.Data.Total != 1 {
		t.Fatalf("a valid grant must stay granted: %+v", doc.Data)
	}
	code, text, _ = runCLIWithStderr(t, "mcp", "--list", repo)
	if code != 0 {
		t.Fatalf("granted text list exit = %d, want 0\n%s", code, text)
	}
	if want := "declared mcp capabilities:\n  mcp/demo  granted  " + fp + "\n"; text != want {
		t.Fatalf("granted text = %q, want %q", text, want)
	}
}

// ---- S1: an expired grant at mcp --serve is refused as grant_expired ----

func TestMcpServeExpiredGrantRefusedAsGrantExpired(t *testing.T) {
	repo, grantsPath, _ := mcpExpiryEnv(t)
	mcpExpiryGrant(t, repo)
	expireGrantsFile(t, grantsPath, mcpExpiryStamp)
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	code, out, stderr := runCLIWithStderr(t, "mcp", "--serve", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (expiry never degrades to a silent granted)\nstdout: %s", code, out)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	want := "mcp --serve: grant_expired: grant expired: mcp/demo expired at " + mcpExpiryStamp +
		"; nothing was executed\n" +
		"run `jai_faust grant --allow mcp/demo` to grant it again\n"
	if out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
	if strings.Contains(out, "capability not granted") {
		t.Fatalf("an expired grant must never be refused as capability_not_granted: %q", out)
	}
	if namesGrantAll(out) {
		t.Fatalf("a refusal must never name jai_faust grant --all: %q", out)
	}

	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("a refused serve rewrote the grants file:\n--- before ---\n%s\n--- after ---\n%s", before, after)
	}
}

// ---- S1/S3 preserve: a missing grant keeps its existing refusal ----

func TestMcpServeMissingGrantStaysCapabilityNotGranted(t *testing.T) {
	repo, _, _ := mcpExpiryEnv(t)

	code, out, stderr := runCLIWithStderr(t, "mcp", "--serve", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (fail-closed: no grants, nothing spawned)\n%s", code, out)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if want := "mcp --serve: capability not granted: mcp/demo\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
	if strings.Contains(out, "grant_expired") {
		t.Fatalf("a missing grant is not an expired one: %q", out)
	}
}

// ---- S3 preserve: --serve and --json stay mutually exclusive (exit 1) ----

func TestMcpServeJSONConflictStaysUsageEvenWithExpiredGrant(t *testing.T) {
	repo, grantsPath, _ := mcpExpiryEnv(t)
	mcpExpiryGrant(t, repo)
	expireGrantsFile(t, grantsPath, mcpExpiryStamp)

	code, out, stderr := runCLIWithStderr(t, "mcp", "--serve", "--json", repo)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (usage: --serve is stdio protocol)\n%s", code, out)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty with --json", stderr)
	}
	assertEnvelopeWarnings(t, "mcp --serve --json", out)
	var doc struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
		Meta struct {
			ExitCode int `json:"exit_code"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK || doc.Error.Code != "usage" || doc.Meta.ExitCode != 1 {
		t.Fatalf("envelope wrong: %+v\n%s", doc, out)
	}
}

// ---- S7: an expired grant outranks a missing one (same as up / suite check) ----

const mcpMixedManifest = `version: 1
name: mcpexp
short: mcpexp
purpose: A demo repository with one missing and one expired MCP grant.
path: "."
tooling:
  mcp:
    - name: aaa
      transport: stdio
      command: echo
    - name: zzz
      transport: stdio
      command: echo
`

// TestMcpServeExpiredOutranksMissing pins the precedence: with mcp/aaa missing
// and mcp/zzz expired (aaa sorts first), the refusal names the expiry, the same
// way `up` and `suite check` collect expired first. Nothing is served.
func TestMcpServeExpiredOutranksMissing(t *testing.T) {
	hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	repo := envelopeFixtureRepo(t, mcpMixedManifest)
	if code, out := runCLI(t, "grant", "--allow", "mcp/zzz", repo); code != 0 {
		t.Fatalf("grant --allow mcp/zzz: exit %d\n%s", code, out)
	}
	grantsPath := os.Getenv("FAUST_GRANTS")
	expireGrantsFile(t, grantsPath, mcpExpiryStamp)
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	// The list says which is which: aaa not_granted, zzz expired.
	_, jout := runCLI(t, "mcp", "--list", "--json", repo)
	doc := listDoc(t, jout)
	got := map[string]string{}
	for _, c := range doc.Data.Capabilities {
		got[c.ID] = c.Status
	}
	if got["mcp/aaa"] != "not_granted" || got["mcp/zzz"] != "expired" {
		t.Fatalf("list statuses wrong: %v (want mcp/aaa not_granted, mcp/zzz expired)", got)
	}
	if doc.Data.GrantedCount != 0 || doc.Data.Total != 2 {
		t.Fatalf("granted_count/total = %d/%d, want 0/2", doc.Data.GrantedCount, doc.Data.Total)
	}

	code, out, stderr := runCLIWithStderr(t, "mcp", "--serve", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5\nstdout: %s", code, out)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	want := "mcp --serve: grant_expired: grant expired: mcp/zzz expired at " + mcpExpiryStamp +
		"; nothing was executed\n" +
		"run `jai_faust grant --allow mcp/zzz` to grant it again\n"
	if out != want {
		t.Fatalf("stdout = %q, want the expired capability named first (%q)", out, want)
	}
	if strings.Contains(out, "capability not granted") || strings.Contains(out, "mcp/aaa") {
		t.Fatalf("the refusal named the missing capability instead of the expired one: %q", out)
	}

	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("a refused serve rewrote the grants file:\n%s\n%s", before, after)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("the refusal wrote state under %s (err=%v)", stateDir, err)
	}
}

// TestMcpServeMissingOnlyStillNamesTheMissingOne: with no expired grant in
// play, the first missing capability keeps its own refusal (PRESERVE S7).
func TestMcpServeMissingOnlyStillNamesTheMissingOne(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, mcpMixedManifest)

	code, out, stderr := runCLIWithStderr(t, "mcp", "--serve", repo)
	if code != 5 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want exit 5 and empty stderr\n%s", code, stderr, out)
	}
	if want := "mcp --serve: capability not granted: mcp/aaa\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
}

// ---- S8: an unusable grants file is a named config_invalid at load (SPEC §5.1) ----

// badExpiryGrants is a hand-edited grants file whose expires_at cannot be
// parsed: SPEC §5.1 makes that a named config_invalid (exit 2) at load, never a
// silent allow and never a per-capability verdict.
func badExpiryGrants(repo string) string {
	return "version: 1\ngrants:\n  sha256:deadbeef:\n    granted_at: \"2026-01-01T00:00:00Z\"\n" +
		"    expires_at: \"not-a-time\"\n    status: active\n    short: mcpexp\n" +
		"    repo_root: " + repo + "\n    capability_type: mcp\n    capability_name: demo\n" +
		"    capability_doc:\n      transport: stdio\n      command: echo\n"
}

func TestMcpUnparseableExpiresAtIsConfigInvalid(t *testing.T) {
	cases := []struct {
		name string
		args []string
		json bool
	}{
		{"list text", []string{"mcp", "--list"}, false},
		{"list json", []string{"mcp", "--list", "--json"}, true},
		{"serve text", []string{"mcp", "--serve"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, grantsPath, stateDir := mcpExpiryEnv(t)
			seedGrantsFile(t, grantsPath, badExpiryGrants(repo), 0o600)
			before, err := os.ReadFile(grantsPath)
			if err != nil {
				t.Fatal(err)
			}

			code, out, stderr := runCLIWithStderr(t, append(tc.args, repo)...)
			if code != 2 {
				t.Fatalf("exit = %d, want 2 (config_invalid at load)\nstdout: %s", code, out)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q, want empty", stderr)
			}
			if !strings.Contains(out, "invalid expires_at") || !strings.Contains(out, "not-a-time") {
				t.Fatalf("the refusal must name the unparseable field: %q", out)
			}
			if strings.Contains(out, "capability not granted") || strings.Contains(out, "grant_expired") {
				t.Fatalf("a bad grants file must not collapse into a capability verdict: %q", out)
			}
			if tc.json {
				assertEnvelopeWarnings(t, "mcp --list --json bad grants", out)
				var doc struct {
					Command string          `json:"command"`
					OK      bool            `json:"ok"`
					Data    json.RawMessage `json:"data"`
					Error   struct {
						Code      string `json:"code"`
						Message   string `json:"message"`
						Retryable bool   `json:"retryable"`
					} `json:"error"`
					Meta struct {
						ExitCode int `json:"exit_code"`
					} `json:"meta"`
				}
				if err := json.Unmarshal([]byte(out), &doc); err != nil {
					t.Fatal(err)
				}
				if doc.Command != "mcp --list" || doc.OK || string(doc.Data) != "null" ||
					doc.Error.Code != "config_invalid" || doc.Error.Retryable || doc.Meta.ExitCode != 2 {
					t.Fatalf("envelope wrong: %s", out)
				}
				if !strings.Contains(doc.Error.Message, "invalid expires_at") {
					t.Fatalf("message wrong: %q", doc.Error.Message)
				}
			} else if want := "cannot load grants: cannot parse grants file " + grantsPath +
				": grant sha256:deadbeef has invalid expires_at \"not-a-time\" (want RFC3339)\n"; out != want {
				t.Fatalf("stdout = %q, want %q", out, want)
			}

			after, err := os.ReadFile(grantsPath)
			if err != nil {
				t.Fatal(err)
			}
			if string(before) != string(after) {
				t.Fatalf("the refusal rewrote the grants file:\n%s\n%s", before, after)
			}
			if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
				t.Fatalf("the refusal wrote state under %s (err=%v)", stateDir, err)
			}
		})
	}
}

// TestMcpWrongModeGrantsFileIsConfigInvalid: SPEC §5.1 makes a grants file whose
// mode is not 0600 a hard error at load on every reader, not a warning that
// degrades to not_granted.
func TestMcpWrongModeGrantsFileIsConfigInvalid(t *testing.T) {
	repo, grantsPath, _ := mcpExpiryEnv(t)
	seedGrantsFile(t, grantsPath, "version: 1\ngrants: {}\n", 0o644)
	msg := "grants file " + grantsPath + " has mode 0644, must be 0600; grants file mode must be 0600\n"

	code, out, stderr := runCLIWithStderr(t, "mcp", "--list", repo)
	if code != 2 || stderr != "" || out != msg {
		t.Fatalf("mcp --list: exit=%d stderr=%q stdout=%q, want exit 2 and %q", code, stderr, out, msg)
	}
	code, out, stderr = runCLIWithStderr(t, "mcp", "--serve", repo)
	if code != 2 || stderr != "" || out != msg {
		t.Fatalf("mcp --serve: exit=%d stderr=%q stdout=%q, want exit 2 and %q", code, stderr, out, msg)
	}

	code, out, stderr = runCLIWithStderr(t, "mcp", "--list", "--json", repo)
	if code != 2 || stderr != "" {
		t.Fatalf("mcp --list --json: exit=%d stderr=%q\n%s", code, stderr, out)
	}
	assertEnvelopeWarnings(t, "mcp --list --json wrong mode", out)
	var doc struct {
		OK    bool `json:"ok"`
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Hint    string `json:"hint"`
		} `json:"error"`
		Meta struct {
			ExitCode int `json:"exit_code"`
		} `json:"meta"`
		Next []struct {
			By          string  `json:"by"`
			Command     *string `json:"command"`
			Description string  `json:"description"`
		} `json:"next"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK || doc.Error.Code != "config_invalid" || doc.Meta.ExitCode != 2 {
		t.Fatalf("envelope wrong: %s", out)
	}
	if doc.Error.Hint != "chmod 0600 "+grantsPath {
		t.Fatalf("hint = %q, want the exact chmod", doc.Error.Hint)
	}
	if len(doc.Next) != 1 || doc.Next[0].By != "user" || doc.Next[0].Command == nil ||
		*doc.Next[0].Command != "chmod 0600 "+grantsPath {
		t.Fatalf("next must carry the by:user chmod entry (SPEC §5.1): %s", out)
	}
}

// ---- S6 preserve (faust-mcp-skills): declared skills never change the mcp
// surface — `mcp --list` keeps listing only mcp capabilities and `mcp --serve`
// keeps its fail-closed verdicts and exit codes.

const mcpSkillsManifest = `version: 1
name: mcpexp
short: mcpexp
purpose: A demo repository declaring skills beside an MCP server.
path: "."
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
  skills:
    - billing-domain/SKILL.md
`

// mcpSkillsRepo isolates the machine and writes a repo declaring one MCP
// capability and one skill (the document exists, per the containment rule).
func mcpSkillsRepo(t *testing.T) string {
	t.Helper()
	hermeticCLI(t)
	t.Setenv("FAUST_STATE_DIR", filepath.Join(t.TempDir(), "state"))
	repo := envelopeFixtureRepo(t, mcpSkillsManifest)
	if err := os.MkdirAll(filepath.Join(repo, "billing-domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "billing-domain/SKILL.md"),
		[]byte("billing skill document\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

// TestMcpListUnchangedWithSkillsDeclared: `mcp --list` keeps its exact output
// when the repo also declares skills — only mcp capabilities are listed,
// granted or not, and the exit codes do not move.
func TestMcpListUnchangedWithSkillsDeclared(t *testing.T) {
	repo := mcpSkillsRepo(t)

	code, out, stderr := runCLIWithStderr(t, "mcp", "--list", "--json", repo)
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q, want exit 0 and empty stderr\n%s", code, stderr, out)
	}
	doc := listDoc(t, out)
	if len(doc.Data.Capabilities) != 1 || doc.Data.Capabilities[0].ID != "mcp/demo" {
		t.Fatalf("capabilities = %+v, want only mcp/demo: skills never enter the mcp list", doc.Data.Capabilities)
	}
	if doc.Data.GrantedCount != 0 || doc.Data.Total != 1 {
		t.Fatalf("granted_count/total = %d/%d, want 0/1", doc.Data.GrantedCount, doc.Data.Total)
	}
	fp := doc.Data.Capabilities[0].Fingerprint
	code, text, stderr := runCLIWithStderr(t, "mcp", "--list", repo)
	if code != 0 || stderr != "" {
		t.Fatalf("text list: exit = %d, stderr = %q", code, stderr)
	}
	if want := "declared mcp capabilities:\n  mcp/demo  not_granted  " + fp + "\n"; text != want {
		t.Fatalf("text = %q, want %q", text, want)
	}

	// Granting the skill changes nothing in the mcp list: the capability set,
	// the statuses and the counts are byte-identical.
	if c, out := runCLI(t, "grant", "--allow", "skills/billing-domain/SKILL.md", repo); c != 0 {
		t.Fatalf("grant --allow skills/billing-domain/SKILL.md: exit %d\n%s", c, out)
	}
	code, out2, stderr := runCLIWithStderr(t, "mcp", "--list", "--json", repo)
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q after the skill grant\n%s", code, stderr, out2)
	}
	doc2 := listDoc(t, out2)
	if len(doc2.Data.Capabilities) != 1 || doc2.Data.Capabilities[0].ID != "mcp/demo" ||
		doc2.Data.Capabilities[0].Status != "not_granted" || doc2.Data.GrantedCount != 0 || doc2.Data.Total != 1 {
		t.Fatalf("the mcp list moved after a skill grant: %+v", doc2.Data)
	}
}

// TestMcpServeStillFailsClosedWithSkillsDeclared: a granted skill never lifts
// the mcp fail-closed verdict — an ungranted mcp capability still exits 5 with
// its existing refusal, and the grants file is untouched.
func TestMcpServeStillFailsClosedWithSkillsDeclared(t *testing.T) {
	grantsPath := hermeticCLI(t)
	t.Setenv("FAUST_STATE_DIR", filepath.Join(t.TempDir(), "state"))
	repo := envelopeFixtureRepo(t, mcpSkillsManifest)
	if err := os.MkdirAll(filepath.Join(repo, "billing-domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "billing-domain/SKILL.md"),
		[]byte("billing skill document\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := runCLI(t, "grant", "--allow", "skills/billing-domain/SKILL.md", repo); code != 0 {
		t.Fatalf("grant --allow skills/billing-domain/SKILL.md: exit %d\n%s", code, out)
	}
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	code, out, stderr := runCLIWithStderr(t, "mcp", "--serve", repo)
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (the granted skill never lifts the mcp verdict)\nstdout: %s", code, out)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if want := "mcp --serve: capability not granted: mcp/demo\n"; out != want {
		t.Fatalf("stdout = %q, want %q", out, want)
	}
	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("a refused serve rewrote the grants file:\n%s\n%s", before, after)
	}
}

// ---- S6: the verdicts are read-only and byte-identical on rerun ----

func TestMcpVerdictsAreIdempotentAndWriteNothing(t *testing.T) {
	repo, grantsPath, stateDir := mcpExpiryEnv(t)
	mcpExpiryGrant(t, repo)
	expireGrantsFile(t, grantsPath, mcpExpiryStamp)
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	for _, args := range [][]string{
		{"mcp", "--list", "--json", repo},
		{"mcp", "--list", repo},
		{"mcp", "--serve", repo},
	} {
		c1, o1, e1 := runCLIWithStderr(t, args...)
		c2, o2, e2 := runCLIWithStderr(t, args...)
		if c1 != c2 || o1 != o2 || e1 != e2 {
			t.Fatalf("%v: not idempotent: (%d,%q,%q) then (%d,%q,%q)",
				args, c1, o1, e1, c2, o2, e2)
		}
		if want := 0; args[1] == "--list" && c1 != want {
			t.Fatalf("%v: exit = %d, want %d", args, c1, want)
		}
		if want := 5; args[1] == "--serve" && c1 != want {
			t.Fatalf("%v: exit = %d, want %d", args, c1, want)
		}
	}

	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("the verdicts rewrote grants.yml:\n%s\n%s", before, after)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("the verdicts created state under %s (err=%v)", stateDir, err)
	}
}
