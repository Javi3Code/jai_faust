package cli

// Behavior-level tests of `jai_faust migrate check|plan|apply` (SPEC §8
// migration boundary, odd/tasks/faust-migrate-mechanism.md S3/S5). State is
// built hermetically in t.TempDir() (the compat fixtures carry no grants or
// locks): a stale grant + stale lock, a clean state, a key collision, and the
// dry-run/idempotency guarantees. Every case pins the observable effect
// through the public interface (Main): exit code, the single faust/v1 JSON
// document on stdout, and the bytes of the grants file, its backup and the
// lockfile.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
)

// migrateManifestV1/V2 differ only in the service cmd, so the services/api
// capability fingerprint changes between them — the canonicalization-change
// scenario migrate exists for.
const migrateManifestV1 = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
services:
  - name: api
    cmd: echo READY
    readiness:
      log:
        pattern: READY
`

const migrateManifestV2 = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
services:
  - name: api
    cmd: echo READY2
    readiness:
      log:
        pattern: READY
`

// migrateEnv builds a hermetic repo (manifest v1) plus isolated grants/state
// dirs and returns the repo dir, the grants path and the manifest path.
func migrateEnv(t *testing.T) (repo, grantsPath, manifestPath string) {
	t.Helper()
	grantsPath = hermeticCLI(t)
	stateDir := filepath.Join(t.TempDir(), "state")
	t.Setenv("FAUST_STATE_DIR", stateDir)
	repo = envelopeFixtureRepo(t, migrateManifestV1)
	manifestPath = filepath.Join(repo, "jai_faust.yml")
	return repo, grantsPath, manifestPath
}

// migrateStaleEnv builds the stale scenario: lock + grant created against v1,
// then the manifest rewritten to v2 so the resolved fingerprint, the lock
// entry and the grant key all disagree. It returns the repo, grants path,
// manifest path and the old (v1) fingerprint the grant carries.
func migrateStaleEnv(t *testing.T) (repo, grantsPath, manifestPath, oldFP string) {
	t.Helper()
	repo, grantsPath, manifestPath = migrateEnv(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", manifestPath); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	if code, out := runCLI(t, "grant", "--allow", "services/api", "--expires-in", "720h",
		"--granted-by", "alice", "--manifest", manifestPath); code != 0 {
		t.Fatalf("grant --allow: exit %d\n%s", code, out)
	}
	oldFP = soleGrantFP(t, grantsPath)
	if err := os.WriteFile(manifestPath, []byte(migrateManifestV2), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, grantsPath, manifestPath, oldFP
}

// soleGrantFP returns the single fingerprint key in the grants file.
func soleGrantFP(t *testing.T, grantsPath string) string {
	t.Helper()
	raw := readGrantsFile(t, grantsPath)
	if len(raw.Grants) != 1 {
		t.Fatalf("grants file has %d entries, want 1", len(raw.Grants))
	}
	for fp := range raw.Grants {
		return fp
	}
	return ""
}

type grantsFileRaw struct {
	Version int                     `yaml:"version"`
	Grants  map[string]*grant.Entry `yaml:"grants"`
}

func readGrantsFile(t *testing.T, path string) grantsFileRaw {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw grantsFileRaw
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

// migrateCheckDoc is the parsed data payload of a migrate check/plan envelope.
type migrateCheckDoc struct {
	Data struct {
		Clean        bool `json:"clean"`
		Capabilities int  `json:"capabilities_checked"`
		GrantDrift   []struct {
			ID             string   `json:"id"`
			Kind           string   `json:"kind"`
			OldFingerprint string   `json:"old_fingerprint"`
			NewFingerprint string   `json:"new_fingerprint"`
			Fields         []string `json:"fields"`
		} `json:"grant_drift"`
		ProposalDrift []struct {
			ID             string `json:"id"`
			Kind           string `json:"kind"`
			OldFingerprint string `json:"old_fingerprint"`
			NewFingerprint string `json:"new_fingerprint"`
		} `json:"proposal_drift"`
		LockDrift []struct {
			ID             string   `json:"id"`
			State          string   `json:"state"`
			OldFingerprint string   `json:"old_fingerprint"`
			NewFingerprint string   `json:"new_fingerprint"`
			Fields         []string `json:"fields"`
		} `json:"lock_drift"`
		Rekey []struct {
			ID             string   `json:"id"`
			OldFingerprint string   `json:"old_fingerprint"`
			NewFingerprint string   `json:"new_fingerprint"`
			Fields         []string `json:"fields"`
		} `json:"rekey"`
		Writes *struct {
			GrantsChanged bool   `json:"grants_changed"`
			Rekeyed       int    `json:"rekeyed"`
			Dropped       int    `json:"dropped"`
			BackupPath    string `json:"backup_path"`
			LockChanged   bool   `json:"lock_changed"`
		} `json:"writes"`
	} `json:"data"`
	Error *struct {
		Code       string `json:"code"`
		Violations []struct {
			Code string `json:"code"`
		} `json:"violations"`
	} `json:"error"`
	Meta struct {
		ExitCode int `json:"exit_code"`
	} `json:"meta"`
}

func parseMigrateDoc(t *testing.T, stdout string) migrateCheckDoc {
	t.Helper()
	var doc migrateCheckDoc
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not exactly one JSON document: %v\n%s", err, stdout)
	}
	return doc
}

// ---- check -----------------------------------------------------------------

// TestMigrateCheckStaleGrantAndLockExit2: a stale grant + stale lock make
// `migrate check` exit 2, naming both drifts with the old→new fingerprint and
// the changed field (cmd).
func TestMigrateCheckStaleGrantAndLockExit2(t *testing.T) {
	_, _, manifestPath, oldFP := migrateStaleEnv(t)

	code, stdout := runCLI(t, "migrate", "check", "--json", "--manifest", manifestPath)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (drift)\n%s", code, stdout)
	}
	doc := parseMigrateDoc(t, stdout)
	if doc.Data.Clean {
		t.Fatalf("clean = true, want false on drift")
	}
	if len(doc.Data.GrantDrift) != 1 {
		t.Fatalf("grant_drift rows = %d, want 1: %s", len(doc.Data.GrantDrift), stdout)
	}
	g := doc.Data.GrantDrift[0]
	if g.ID != "services/api" || g.Kind != "grant" {
		t.Fatalf("grant_drift row = %+v, want services/api grant", g)
	}
	if g.OldFingerprint != oldFP {
		t.Fatalf("grant_drift old = %q, want the stale grant fingerprint %q", g.OldFingerprint, oldFP)
	}
	if g.NewFingerprint == oldFP || g.NewFingerprint == "" {
		t.Fatalf("grant_drift new = %q, want a different (current) fingerprint", g.NewFingerprint)
	}
	if !containsString(g.Fields, "cmd") {
		t.Fatalf("grant_drift fields = %v, want cmd named", g.Fields)
	}
	if len(doc.Data.LockDrift) != 1 {
		t.Fatalf("lock_drift rows = %d, want 1: %s", len(doc.Data.LockDrift), stdout)
	}
	l := doc.Data.LockDrift[0]
	if l.ID != "services/api" || l.State != "changed" {
		t.Fatalf("lock_drift row = %+v, want services/api changed", l)
	}
	if l.OldFingerprint != oldFP || l.NewFingerprint != g.NewFingerprint {
		t.Fatalf("lock_drift old/new = %q/%q, want %q/%q", l.OldFingerprint, l.NewFingerprint, oldFP, g.NewFingerprint)
	}
	if !containsString(l.Fields, "cmd") {
		t.Fatalf("lock_drift fields = %v, want cmd named", l.Fields)
	}
	// The envelope carries the additive grant_drift/lock_drift violation codes.
	codes := map[string]bool{}
	if doc.Error == nil {
		t.Fatal("envelope carries no error on drift")
	}
	for _, v := range doc.Error.Violations {
		codes[v.Code] = true
	}
	if !codes["grant_drift"] || !codes["lock_drift"] {
		t.Fatalf("violations codes = %v, want grant_drift and lock_drift", codes)
	}
	if doc.Meta.ExitCode != 2 {
		t.Fatalf("meta.exit_code = %d, want 2", doc.Meta.ExitCode)
	}
}

// TestMigrateCheckCleanExit0: a locked + granted repo with no drift exits 0.
func TestMigrateCheckCleanExit0(t *testing.T) {
	_, _, manifestPath := migrateEnv(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", manifestPath); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	if code, out := runCLI(t, "grant", "--allow", "services/api", "--manifest", manifestPath); code != 0 {
		t.Fatalf("grant --allow: exit %d\n%s", code, out)
	}

	code, stdout := runCLI(t, "migrate", "check", "--json", "--manifest", manifestPath)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (clean)\n%s", code, stdout)
	}
	doc := parseMigrateDoc(t, stdout)
	if !doc.Data.Clean {
		t.Fatalf("clean = false, want true: %s", stdout)
	}
	if len(doc.Data.GrantDrift) != 0 || len(doc.Data.ProposalDrift) != 0 || len(doc.Data.LockDrift) != 0 {
		t.Fatalf("clean state reports drift: %s", stdout)
	}
}

// ---- plan ------------------------------------------------------------------

// TestMigratePlanByteStableAndMapping: plan output is byte-identical across
// runs and lists the exact old→new mapping apply would perform.
func TestMigratePlanByteStableAndMapping(t *testing.T) {
	_, _, manifestPath, oldFP := migrateStaleEnv(t)

	code1, stdout1 := runCLI(t, "migrate", "plan", "--json", "--manifest", manifestPath)
	code2, stdout2 := runCLI(t, "migrate", "plan", "--json", "--manifest", manifestPath)
	if code1 != 2 || code2 != 2 {
		t.Fatalf("exit = %d/%d, want 2/2 (drift)\n%s", code1, code2, stdout1)
	}
	if stdout1 != stdout2 {
		t.Fatalf("plan output not byte-stable across runs:\n%s\n---\n%s", stdout1, stdout2)
	}
	doc := parseMigrateDoc(t, stdout1)
	if len(doc.Data.Rekey) != 1 {
		t.Fatalf("rekey rows = %d, want 1: %s", len(doc.Data.Rekey), stdout1)
	}
	r := doc.Data.Rekey[0]
	if r.ID != "services/api" || r.OldFingerprint != oldFP {
		t.Fatalf("rekey row = %+v, want services/api from %q", r, oldFP)
	}
	if r.NewFingerprint == oldFP || r.NewFingerprint == "" {
		t.Fatalf("rekey new = %q, want a different (current) fingerprint", r.NewFingerprint)
	}
	if doc.Data.Writes == nil {
		t.Fatal("plan carries no writes description")
	}
	if !doc.Data.Writes.GrantsChanged || doc.Data.Writes.Rekeyed != 1 {
		t.Fatalf("writes = %+v, want grants_changed with 1 rekey", doc.Data.Writes)
	}
	if !strings.HasSuffix(doc.Data.Writes.BackupPath, "grants.yml.bak") {
		t.Fatalf("backup path = %q, want a grants.yml.bak", doc.Data.Writes.BackupPath)
	}
	if !doc.Data.Writes.LockChanged {
		t.Fatalf("writes.lock_changed = false, want true (stale lock)")
	}
}

// ---- apply -----------------------------------------------------------------

// TestMigrateApplyRekeysPreservingFields: apply re-keys the grant preserving
// granted_at/expires_at/granted_by, creates grants.yml.bak with the prior
// content, and regenerates faust.lock.
func TestMigrateApplyRekeysPreservingFields(t *testing.T) {
	_, grantsPath, manifestPath, oldFP := migrateStaleEnv(t)

	orig := readGrantsFile(t, grantsPath).Grants[oldFP]
	if orig == nil {
		t.Fatalf("no grant under %q", oldFP)
	}
	if orig.GrantedBy != "alice" || orig.ExpiresAt == "" {
		t.Fatalf("seeded grant missing provenance: %+v", orig)
	}

	code, stdout := runCLI(t, "migrate", "apply", "--confirm", "--json", "--manifest", manifestPath)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, stdout)
	}

	// The new fingerprint carries the preserved provenance; the old key is gone.
	newRaw := readGrantsFile(t, grantsPath)
	if _, ok := newRaw.Grants[oldFP]; ok {
		t.Fatalf("stale grant %q still present after apply", oldFP)
	}
	var newFP string
	for fp := range newRaw.Grants {
		newFP = fp
	}
	e := newRaw.Grants[newFP]
	if e == nil {
		t.Fatalf("no grant after apply: %s", stdout)
	}
	if e.GrantedAt != orig.GrantedAt {
		t.Fatalf("granted_at = %q, want preserved %q", e.GrantedAt, orig.GrantedAt)
	}
	if e.ExpiresAt != orig.ExpiresAt {
		t.Fatalf("expires_at = %q, want preserved %q", e.ExpiresAt, orig.ExpiresAt)
	}
	if e.GrantedBy != orig.GrantedBy {
		t.Fatalf("granted_by = %q, want preserved %q", e.GrantedBy, orig.GrantedBy)
	}
	if newFP == oldFP {
		t.Fatalf("grant not re-keyed: new == old == %q", newFP)
	}

	// The backup holds the prior (stale) content.
	bak := grantsPath + ".bak"
	bakData, err := os.ReadFile(bak)
	if err != nil {
		t.Fatalf("backup not created: %v", err)
	}
	bakRaw := grantsFileRaw{}
	if err := yaml.Unmarshal(bakData, &bakRaw); err != nil {
		t.Fatal(err)
	}
	if bakRaw.Grants[oldFP] == nil {
		t.Fatalf("backup does not carry the prior grant %q", oldFP)
	}

	// The lock is regenerated to the current fingerprint.
	if code, out := runCLI(t, "suite", "check", "--json", "--manifest", manifestPath); code != 0 {
		t.Fatalf("suite check after apply: exit %d\n%s", code, out)
	}
}

// TestMigrateApplyIdempotent: a second apply is a converged no-op — exit 0,
// changed:false, and the grants file, its backup and the lock stay
// byte-identical.
func TestMigrateApplyIdempotent(t *testing.T) {
	_, grantsPath, manifestPath, _ := migrateStaleEnv(t)

	if code, out := runCLI(t, "migrate", "apply", "--confirm", "--json", "--manifest", manifestPath); code != 0 {
		t.Fatalf("first apply: exit %d\n%s", code, out)
	}
	grantsBefore, _ := os.ReadFile(grantsPath)
	bakBefore, _ := os.ReadFile(grantsPath + ".bak")
	lockBefore, _ := os.ReadFile(filepath.Join(filepath.Dir(manifestPath), "faust.lock"))

	code, stdout := runCLI(t, "migrate", "apply", "--confirm", "--json", "--manifest", manifestPath)
	if code != 0 {
		t.Fatalf("second apply: exit = %d, want 0 (converged no-op)\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			Changed bool `json:"changed"`
			Wrote   bool `json:"wrote"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Data.Changed || doc.Data.Wrote {
		t.Fatalf("second apply changed=%v wrote=%v, want false/false", doc.Data.Changed, doc.Data.Wrote)
	}
	grantsAfter, _ := os.ReadFile(grantsPath)
	bakAfter, _ := os.ReadFile(grantsPath + ".bak")
	lockAfter, _ := os.ReadFile(filepath.Join(filepath.Dir(manifestPath), "faust.lock"))
	if string(grantsBefore) != string(grantsAfter) {
		t.Fatalf("grants.yml not byte-identical on second apply")
	}
	if string(bakBefore) != string(bakAfter) {
		t.Fatalf("grants.yml.bak not byte-identical on second apply (backup rewritten)")
	}
	if string(lockBefore) != string(lockAfter) {
		t.Fatalf("faust.lock not byte-identical on second apply")
	}
}

// TestMigrateApplyCollisionFailsClosed: two old keys mapping to the same new
// key fail closed with exit 2 and leave the original grants byte-identical
// (no write, no backup).
func TestMigrateApplyCollisionFailsClosed(t *testing.T) {
	repo, grantsPath, manifestPath := migrateEnv(t)
	if code, out := runCLI(t, "suite", "lock", "--manifest", manifestPath); code != 0 {
		t.Fatalf("suite lock: exit %d\n%s", code, out)
	}
	seed := fmt.Sprintf(`version: 1
grants:
  sha256:1111111111111111111111111111111111111111111111111111111111111111:
    granted_at: "2026-01-01T00:00:00Z"
    status: active
    short: demo
    repo_root: %q
    capability_type: services
    capability_name: api
    capability_doc:
      type: services
      name: api
  sha256:2222222222222222222222222222222222222222222222222222222222222222:
    granted_at: "2026-01-02T00:00:00Z"
    status: active
    short: demo
    repo_root: %q
    capability_type: services
    capability_name: api
    capability_doc:
      type: services
      name: api
`, repo, repo)
	seedGrantsFile(t, grantsPath, seed, 0o600)
	before, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}

	code, stdout := runCLI(t, "migrate", "apply", "--confirm", "--json", "--manifest", manifestPath)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (collision fails closed)\n%s", code, stdout)
	}
	after, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("collision rewrote the grants file")
	}
	if _, err := os.Stat(grantsPath + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("collision created a backup (err=%v)", err)
	}
}

// TestMigrateApplyDryRunWritesNothing: --dry-run performs no write — no
// backup, grants byte-identical, lock unchanged.
func TestMigrateApplyDryRunWritesNothing(t *testing.T) {
	_, grantsPath, manifestPath, _ := migrateStaleEnv(t)

	grantsBefore, _ := os.ReadFile(grantsPath)
	lockBefore, _ := os.ReadFile(filepath.Join(filepath.Dir(manifestPath), "faust.lock"))

	code, stdout := runCLI(t, "migrate", "apply", "--dry-run", "--json", "--manifest", manifestPath)
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (dry-run preview)\n%s", code, stdout)
	}
	var doc struct {
		Data struct {
			DryRun  bool `json:"dry_run"`
			Changed bool `json:"changed"`
			Wrote   bool `json:"wrote"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.Data.DryRun || !doc.Data.Changed || doc.Data.Wrote {
		t.Fatalf("dry-run data = %+v, want dry_run+changed, wrote=false", doc.Data)
	}
	grantsAfter, _ := os.ReadFile(grantsPath)
	lockAfter, _ := os.ReadFile(filepath.Join(filepath.Dir(manifestPath), "faust.lock"))
	if string(grantsBefore) != string(grantsAfter) {
		t.Fatalf("dry-run rewrote the grants file")
	}
	if string(lockBefore) != string(lockAfter) {
		t.Fatalf("dry-run rewrote faust.lock")
	}
	if _, err := os.Stat(grantsPath + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("dry-run created a backup (err=%v)", err)
	}
}

// TestMigrateApplyRequiresConfirm: apply without --confirm or --dry-run is a
// usage error (exit 1) writing nothing.
func TestMigrateApplyRequiresConfirm(t *testing.T) {
	_, grantsPath, manifestPath, _ := migrateStaleEnv(t)
	before, _ := os.ReadFile(grantsPath)

	code, _ := runCLI(t, "migrate", "apply", "--json", "--manifest", manifestPath)
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (usage: requires --confirm or --dry-run)", code)
	}
	after, _ := os.ReadFile(grantsPath)
	if string(before) != string(after) {
		t.Fatalf("usage refusal rewrote the grants file")
	}
}

// ---- envelope --------------------------------------------------------------

// TestMigrateJSONEnvelope: --json on all three subcommands emits exactly one
// faust/v1 JSON document on stdout (success and drift paths).
func TestMigrateJSONEnvelope(t *testing.T) {
	_, _, manifestPath, _ := migrateStaleEnv(t)

	for _, sub := range []string{"check", "plan", "apply"} {
		args := []string{"migrate", sub, "--json", "--manifest", manifestPath}
		if sub == "apply" {
			args = append(args, "--dry-run")
		}
		code, stdout := runCLI(t, args...)
		if code != 0 && code != 2 {
			t.Fatalf("migrate %s: exit = %d, want 0 or 2\n%s", sub, code, stdout)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
			t.Fatalf("migrate %s: stdout is not exactly one JSON document: %v\n%s", sub, err, stdout)
		}
		if doc["schema"] != "faust/v1" {
			t.Fatalf("migrate %s: schema = %v, want faust/v1", sub, doc["schema"])
		}
		if _, ok := doc["warnings"]; !ok {
			t.Fatalf("migrate %s: envelope has no warnings member", sub)
		}
	}
}

func containsString(s []string, want string) bool {
	for _, v := range s {
		if v == want {
			return true
		}
	}
	return false
}
