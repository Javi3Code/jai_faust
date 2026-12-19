package cli

// Behavior-level tests of T8/S7: grant expiry (expires_at), provenance
// (granted_by) and the proposal -> disposition split (--propose / --pending /
// --allow --from-proposal). Pinned here through the public interface (Main):
// exit codes from the existing six, the faust/v1 envelope on every path,
// atomic writes, idempotency, and the trust-model invariants: a proposal
// grants nothing, expiry is a static check at consumption time (no daemon, no
// reaper), and no path auto-renews an expired grant.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const t8Manifest = `version: 1
name: t8demo
short: t8demo
purpose: A demo repository for grant expiry and proposal tests.
path: "."
services:
  - name: greeter
    cmd: echo READY
    readiness:
      log:
        pattern: READY
`

// t8Env isolates the machine: home, config dir (grants.yml) and state dir
// (pending proposals) all live under the temp dir. Returns the repo, the
// grants path and the state dir.
func t8Env(t *testing.T) (repo, grantsPath, stateDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_CONFIG_DIR", cfg)
	grantsPath = filepath.Join(home, "grants.yml")
	t.Setenv("FAUST_GRANTS", grantsPath)
	stateDir = filepath.Join(home, "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	repo = envelopeFixtureRepo(t, t8Manifest)
	return repo, grantsPath, stateDir
}

func t8ProposalsPath(stateDir string) string {
	return filepath.Join(stateDir, "grant-proposals.yml")
}

func t8ManifestPath(repo string) string {
	return filepath.Join(repo, "jai_faust.yml")
}

// expireGrantsFile stamps expires_at onto every grant entry of the file,
// leaving every other byte exactly as jai_faust wrote it.
func expireGrantsFile(t *testing.T, grantsPath, expiresAt string) {
	t.Helper()
	data, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	var out []string
	stamped := false
	for _, ln := range lines {
		out = append(out, ln)
		if idx := strings.Index(ln, "granted_at:"); idx >= 0 {
			out = append(out, ln[:idx]+"expires_at: \""+expiresAt+"\"")
			stamped = true
		}
	}
	if !stamped {
		t.Fatalf("no granted_at line found in %s:\n%s", grantsPath, data)
	}
	if err := os.WriteFile(grantsPath, []byte(strings.Join(out, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func t8Grant(t *testing.T, repo string, extra ...string) {
	t.Helper()
	args := append([]string{"grant", "--allow", "services/greeter"}, extra...)
	args = append(args, repo)
	code, out := runCLI(t, args...)
	if code != 0 {
		t.Fatalf("grant --allow failed: exit %d\n%s", code, out)
	}
}

// ---- expiry: consumption refuses with a named error, exit 5 ----

func TestT8ExpiredGrantConsumptionExit5JSON(t *testing.T) {
	repo, grantsPath, _ := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	t8Grant(t, repo)
	expireGrantsFile(t, grantsPath, "2020-01-01T00:00:00Z")

	code, out := runCLI(t, "suite", "check", "--require-grants", "--json", "--manifest", t8ManifestPath(repo))
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (expired grant must never be consumed)\n%s", code, out)
	}
	assertEnvelopeWarnings(t, "suite check expired", out)
	var doc struct {
		OK    bool `json:"ok"`
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
		Meta struct {
			ExitCode int `json:"exit_code"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OK {
		t.Fatalf("envelope ok = true, want false:\n%s", out)
	}
	if doc.Error.Code != "grant_expired" {
		t.Fatalf("error.code = %q, want grant_expired:\n%s", doc.Error.Code, out)
	}
	if !strings.Contains(doc.Error.Message, "services/greeter") {
		t.Fatalf("message must name the capability:\n%s", out)
	}
	if !strings.Contains(doc.Error.Message, "2020-01-01T00:00:00Z") {
		t.Fatalf("message must name the expiry:\n%s", out)
	}
	if doc.Meta.ExitCode != 5 {
		t.Fatalf("meta.exit_code = %d, want 5", doc.Meta.ExitCode)
	}
}

func TestT8ExpiredGrantConsumptionExit5Text(t *testing.T) {
	repo, grantsPath, _ := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	t8Grant(t, repo)
	expireGrantsFile(t, grantsPath, "2020-01-01T00:00:00Z")

	code, out := runCLI(t, "suite", "check", "--require-grants", "--manifest", t8ManifestPath(repo))
	if code != 5 {
		t.Fatalf("exit = %d, want 5\n%s", code, out)
	}
	if !strings.Contains(out, "grant_expired") {
		t.Fatalf("text output must carry the named error:\n%s", out)
	}
	if !strings.Contains(out, "services/greeter") || !strings.Contains(out, "2020-01-01T00:00:00Z") {
		t.Fatalf("text output must name the capability and the expiry:\n%s", out)
	}
}

func TestT8UpExpiredGrantExit5(t *testing.T) {
	repo, grantsPath, _ := t8Env(t)
	t8Grant(t, repo)
	expireGrantsFile(t, grantsPath, "2020-01-01T00:00:00Z")

	code, out := runCLI(t, "up", "--json", "--manifest", t8ManifestPath(repo))
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (up must refuse an expired grant before spawning)\n%s", code, out)
	}
	if !strings.Contains(out, "grant_expired") {
		t.Fatalf("envelope must carry grant_expired:\n%s", out)
	}
}

// ---- no expiry: today's behavior, unchanged ----

func TestT8NoExpiryGrantStillValid(t *testing.T) {
	repo, _, _ := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	t8Grant(t, repo)

	code, out := runCLI(t, "suite", "check", "--require-grants", "--json", "--manifest", t8ManifestPath(repo))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (a grant without expires_at stays valid indefinitely)\n%s", code, out)
	}
}

func TestT8GrantsFileBytesUnchangedWithoutNewFields(t *testing.T) {
	repo, grantsPath, _ := t8Env(t)
	t8Grant(t, repo)
	first, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	t8Grant(t, repo) // second identical grant: no write, bytes unchanged
	second, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("grants.yml changed on a no-op re-grant:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

func TestT8RegrantDoesNotRenew(t *testing.T) {
	repo, grantsPath, _ := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	t8Grant(t, repo)
	expireGrantsFile(t, grantsPath, "2020-01-01T00:00:00Z")

	// Plain --allow without --expires-in must not renew: the grant stays
	// expired and consumption still refuses (no path auto-renews).
	t8Grant(t, repo)
	code, out := runCLI(t, "suite", "check", "--require-grants", "--json", "--manifest", t8ManifestPath(repo))
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (re-granting without --expires-in must not renew)\n%s", code, out)
	}
	if !strings.Contains(out, "grant_expired") {
		t.Fatalf("expected grant_expired:\n%s", out)
	}
}

func TestT8InvalidExpiresAtExit2(t *testing.T) {
	_, grantsPath, _ := t8Env(t)
	content := "version: 1\ngrants:\n  sha256:deadbeef:\n    granted_at: \"2026-01-01T00:00:00Z\"\n    expires_at: \"not-a-time\"\n"
	seedGrantsFile(t, grantsPath, content, 0o600)

	code, out := runCLI(t, "grant", "--list", "--json")
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (an unparseable expires_at fails closed)\n%s", code, out)
	}
	if !strings.Contains(out, "config_invalid") {
		t.Fatalf("expected config_invalid:\n%s", out)
	}
}

func TestT8GrantListShowsExpiredStatus(t *testing.T) {
	repo, grantsPath, _ := t8Env(t)
	t8Grant(t, repo)
	expireGrantsFile(t, grantsPath, "2020-01-01T00:00:00Z")

	code, out := runCLI(t, "grant", "--list", "--json")
	if code != 0 {
		t.Fatalf("grant --list: exit %d\n%s", code, out)
	}
	var doc struct {
		Data struct {
			Grants []struct {
				Status    string `json:"status"`
				ExpiresAt string `json:"expires_at"`
			} `json:"grants"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Data.Grants) == 0 {
		t.Fatalf("no grants listed:\n%s", out)
	}
	if doc.Data.Grants[0].Status != "expired" {
		t.Fatalf("status = %q, want expired:\n%s", doc.Data.Grants[0].Status, out)
	}
	if doc.Data.Grants[0].ExpiresAt != "2020-01-01T00:00:00Z" {
		t.Fatalf("expires_at not surfaced:\n%s", out)
	}

	code, out = runCLI(t, "grant", "--list")
	if code != 0 || !strings.Contains(out, "expired") {
		t.Fatalf("text list must report expired:\nexit %d\n%s", code, out)
	}
}

// ---- proposals: the agent asks, the human disposes ----

func TestT8ProposeWritesOnlyPendingFile(t *testing.T) {
	repo, grantsPath, stateDir := t8Env(t)

	code, out := runCLI(t, "grant", "--propose", "services/greeter",
		"--requested-by", "agent-x", "--context", "ci bootstrap", "--json", repo)
	if code != 0 {
		t.Fatalf("grant --propose: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(grantsPath); !os.IsNotExist(err) {
		t.Fatalf("propose must never touch grants.yml (stat err = %v)", err)
	}
	pendingPath := t8ProposalsPath(stateDir)
	if _, err := os.Stat(pendingPath); err != nil {
		t.Fatalf("pending file missing: %v", err)
	}

	code, out = runCLI(t, "grant", "--pending", "--json")
	if code != 0 {
		t.Fatalf("grant --pending: exit %d\n%s", code, out)
	}
	var doc struct {
		Data struct {
			Count     int `json:"count"`
			Proposals []struct {
				Capability  string `json:"capability"`
				Fingerprint string `json:"fingerprint"`
				RequestedBy string `json:"requested_by"`
				Context     string `json:"context"`
			} `json:"proposals"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Data.Count != 1 || len(doc.Data.Proposals) != 1 {
		t.Fatalf("want exactly one proposal:\n%s", out)
	}
	p := doc.Data.Proposals[0]
	if p.Capability != "services/greeter" || p.RequestedBy != "agent-x" || p.Context != "ci bootstrap" {
		t.Fatalf("proposal fields wrong: %+v\n%s", p, out)
	}
	if !strings.HasPrefix(p.Fingerprint, "sha256:") {
		t.Fatalf("proposal must carry the capability fingerprint: %+v", p)
	}
}

func TestT8ProposalGrantsNothing(t *testing.T) {
	repo, _, _ := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	if code, out := runCLI(t, "grant", "--propose", "services/greeter", "--json", repo); code != 0 {
		t.Fatalf("grant --propose: exit %d\n%s", code, out)
	}

	code, out := runCLI(t, "suite", "check", "--require-grants", "--json", "--manifest", t8ManifestPath(repo))
	if code != 5 {
		t.Fatalf("exit = %d, want 5 (a proposal never grants)\n%s", code, out)
	}
	if !strings.Contains(out, "capability_not_granted") {
		t.Fatalf("expected capability_not_granted, not a grant-shaped refusal:\n%s", out)
	}
}

func TestT8ProposeDryRunWritesNothing(t *testing.T) {
	repo, _, stateDir := t8Env(t)

	code, out := runCLI(t, "grant", "--propose", "services/greeter", "--dry-run", "--json", repo)
	if code != 0 {
		t.Fatalf("grant --propose --dry-run: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(t8ProposalsPath(stateDir)); !os.IsNotExist(err) {
		t.Fatalf("--dry-run wrote the pending file (stat err = %v)", err)
	}
}

func TestT8ProposeIdempotent(t *testing.T) {
	repo, _, stateDir := t8Env(t)
	pendingPath := t8ProposalsPath(stateDir)

	if code, out := runCLI(t, "grant", "--propose", "services/greeter",
		"--requested-by", "agent-x", "--json", repo); code != 0 {
		t.Fatalf("first --propose: exit %d\n%s", code, out)
	}
	first, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatal(err)
	}
	if code, out := runCLI(t, "grant", "--propose", "services/greeter",
		"--requested-by", "agent-x", "--json", repo); code != 0 {
		t.Fatalf("second --propose: exit %d\n%s", code, out)
	}
	second, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("second identical --propose must be a no-op (byte-identical file):\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

func TestT8AllowFromProposalConsumes(t *testing.T) {
	repo, grantsPath, stateDir := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	if code, out := runCLI(t, "grant", "--propose", "services/greeter",
		"--requested-by", "agent-x", "--json", repo); code != 0 {
		t.Fatalf("grant --propose: exit %d\n%s", code, out)
	}

	before := time.Now().UTC()
	code, out := runCLI(t, "grant", "--allow", "services/greeter",
		"--from-proposal", "--expires-in", "24h", "--granted-by", "alice", "--json", repo)
	if code != 0 {
		t.Fatalf("grant --allow --from-proposal: exit %d\n%s", code, out)
	}

	// The grant carries the recorded provenance and the expiry.
	data, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	var gf struct {
		Version int `yaml:"version"`
		Grants  map[string]struct {
			GrantedBy string `yaml:"granted_by"`
			ExpiresAt string `yaml:"expires_at"`
		} `yaml:"grants"`
	}
	if err := yaml.Unmarshal(data, &gf); err != nil {
		t.Fatal(err)
	}
	if len(gf.Grants) != 1 {
		t.Fatalf("want one grant entry:\n%s", data)
	}
	var entry struct {
		GrantedBy string
		ExpiresAt string
	}
	for _, e := range gf.Grants {
		entry.GrantedBy = e.GrantedBy
		entry.ExpiresAt = e.ExpiresAt
	}
	if entry.GrantedBy != "alice" {
		t.Fatalf("granted_by = %q, want alice:\n%s", entry.GrantedBy, data)
	}
	exp, err := time.Parse(time.RFC3339, entry.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at is not RFC3339 (%q): %v", entry.ExpiresAt, err)
	}
	if exp.Before(before.Add(24*time.Hour-2*time.Minute)) || exp.After(before.Add(24*time.Hour+2*time.Minute)) {
		t.Fatalf("expires_at = %s, want ~now+24h", entry.ExpiresAt)
	}

	// The proposal was consumed.
	if _, err := os.Stat(t8ProposalsPath(stateDir)); !os.IsNotExist(err) {
		t.Fatalf("pending file must be consumed (stat err = %v)", err)
	}
	code, out = runCLI(t, "grant", "--pending", "--json")
	if code != 0 {
		t.Fatalf("grant --pending: exit %d\n%s", code, out)
	}
	if !strings.Contains(out, `"count":0`) {
		t.Fatalf("proposal must be consumed:\n%s", out)
	}

	// And consumption now succeeds.
	code, out = runCLI(t, "suite", "check", "--require-grants", "--json", "--manifest", t8ManifestPath(repo))
	if code != 0 {
		t.Fatalf("exit = %d, want 0 after the owner granted:\n%s", code, out)
	}
}

func TestT8AllowFromProposalMissingExit3(t *testing.T) {
	repo, _, _ := t8Env(t)

	code, out := runCLI(t, "grant", "--allow", "services/greeter", "--from-proposal", "--json", repo)
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (no pending proposal)\n%s", code, out)
	}
	if !strings.Contains(out, "not_found") || !strings.Contains(out, "services/greeter") {
		t.Fatalf("expected not_found naming the capability:\n%s", out)
	}
}

func TestT8AllowFromProposalStaleFingerprintExit3(t *testing.T) {
	repo, _, _ := t8Env(t)
	if code, out := runCLI(t, "grant", "--propose", "services/greeter", "--json", repo); code != 0 {
		t.Fatalf("grant --propose: exit %d\n%s", code, out)
	}
	// Drift the manifest: the service command changes, so the resolved
	// fingerprint no longer matches the proposal's.
	modified := strings.Replace(t8Manifest, "cmd: echo READY", "cmd: echo DRIFT", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out := runCLI(t, "grant", "--allow", "services/greeter", "--from-proposal", "--json", repo)
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (stale proposal fails closed)\n%s", code, out)
	}
	if !strings.Contains(out, "services/greeter") {
		t.Fatalf("expected the capability named:\n%s", out)
	}
}

// ---- revocation stays as is, with the new fields present ----

func TestT8RevokeStillWorksWithNewFields(t *testing.T) {
	repo, _, _ := t8Env(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", t8ManifestPath(repo)); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	t8Grant(t, repo, "--expires-in", "24h", "--granted-by", "alice")

	code, out := runCLI(t, "grant", "--list", "--json")
	if code != 0 {
		t.Fatalf("grant --list: exit %d\n%s", code, out)
	}
	var doc struct {
		Data struct {
			Grants []struct {
				Fingerprint string `json:"fingerprint"`
			} `json:"grants"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Data.Grants) == 0 {
		t.Fatalf("no grants listed:\n%s", out)
	}
	fp := doc.Data.Grants[0].Fingerprint

	code, out = runCLI(t, "grant", "--revoke", fp, "--json")
	if code != 0 {
		t.Fatalf("grant --revoke: exit %d\n%s", code, out)
	}

	code, out = runCLI(t, "suite", "check", "--require-grants", "--json", "--manifest", t8ManifestPath(repo))
	if code != 5 {
		t.Fatalf("exit = %d, want 5 after revocation\n%s", code, out)
	}
	if !strings.Contains(out, "capability_not_granted") {
		t.Fatalf("revoked grant reports as capability_not_granted:\n%s", out)
	}
}

// ---- usage: the new flags stay inside the grant command ----

func TestT8FromProposalRequiresAllow(t *testing.T) {
	repo, _, _ := t8Env(t)
	code, out := runCLI(t, "grant", "--from-proposal", "--list", repo)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (--from-proposal needs --allow)\n%s", code, out)
	}
}

func TestT8ExpiresInRequiresAllow(t *testing.T) {
	repo, _, _ := t8Env(t)
	code, out := runCLI(t, "grant", "--all", "--expires-in", "24h", repo)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (--expires-in applies to --allow)\n%s", code, out)
	}
}

func TestT8ProposeUnknownCapabilityExit3(t *testing.T) {
	repo, _, _ := t8Env(t)
	code, out := runCLI(t, "grant", "--propose", "services/nope", "--json", repo)
	if code != 3 {
		t.Fatalf("exit = %d, want 3 (capability not declared)\n%s", code, out)
	}
}
