// Behavior-level tests of the trust core (SPEC §5.1, §5.3, §5.5), pinned
// through the EXPORTED API only (S4.2): the external test package cannot see
// unexported state, every file lives under t.TempDir (no writes inside the
// repository), and no test spawns a process or touches the network.
//
// Contracts pinned here:
//   - fingerprint equality and drift: the same capability document hashes to
//     the same fingerprint (canonical JSON, key order irrelevant); one changed
//     byte changes the fingerprint (fail-closed drift, SPEC §5.3).
//   - grant states active | orphaned | stale | expired as computed live by
//     Store.List (SPEC §5.1 one-line definitions).
//   - expiry at consumption: an expired grant is never granted — State returns
//     GrantExpired and IsGranted is false at every consumption point, the API
//     level of the documented exit-5 grant_expired condition; an unparseable
//     expiry fails closed too, and a file with an unparseable expires_at is a
//     named ErrGrantsParse at load (exit 2 config_invalid, never a silent
//     allow).
//   - idempotency of a second identical write (invariant 5): a repeated Add of
//     the same grant is a no-op, a second Save is byte-identical, and revoking
//     an absent key writes nothing.
//   - re-granting never auto-renews: an empty expires_at keeps the existing
//     expiry; only an explicit stamp changes it.

package grant_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// fakeCapChecker is a deterministic CapChecker: it resolves a fixed manifest
// short and capability set, or fails like a missing/unreadable manifest.
type fakeCapChecker struct {
	short string
	caps  map[string]suite.Capability
	err   error
}

func (f fakeCapChecker) Resolve(repoRoot string) (string, map[string]suite.Capability, error) {
	if f.err != nil {
		return "", nil, f.err
	}
	return f.short, f.caps, nil
}

func capDoc(typ, command string) map[string]any {
	return map[string]any{"type": typ, "command": command}
}

func TestFingerprintEqualityAndDrift(t *testing.T) {
	docA := map[string]any{"type": "mcp", "command": "npx", "args": []any{"-y", "server-postgres"}}
	// Same content, different insertion order: the canonical JSON encoding
	// sorts keys, so the fingerprint must be identical.
	docB := map[string]any{"args": []any{"-y", "server-postgres"}, "command": "npx", "type": "mcp"}
	fpA := suite.Fingerprint(docA)
	fpB := suite.Fingerprint(docB)
	if fpA != fpB {
		t.Fatalf("the same capability document produced two fingerprints: %s != %s", fpA, fpB)
	}
	if !strings.HasPrefix(fpA, "sha256:") || len(fpA) != len("sha256:")+64 {
		t.Fatalf("fingerprint %q must be sha256:<64 hex>", fpA)
	}
	// One byte of drift changes the fingerprint (fail-closed, SPEC §5.3).
	drifted := map[string]any{"type": "mcp", "command": "npx", "args": []any{"-y", "server-postgres", "--extra"}}
	if fpD := suite.Fingerprint(drifted); fpD == fpA {
		t.Fatalf("one byte of a declared command left the fingerprint unchanged: %s", fpA)
	}
	// Nested maps are canonicalised too.
	envA := map[string]any{"env": map[string]any{"A": "1", "B": "2"}}
	envB := map[string]any{"env": map[string]any{"B": "2", "A": "1"}}
	if suite.Fingerprint(envA) != suite.Fingerprint(envB) {
		t.Fatal("nested key order changed the fingerprint; the canonical document must sort keys")
	}
}

func TestGrantStatesActiveOrphanedStaleExpired(t *testing.T) {
	const repo = "/repo/demo"
	store := grant.NewStore(filepath.Join(t.TempDir(), "grants.yml"))

	docPG := capDoc("mcp", "postgres")
	docDocs := capDoc("mcp", "acme-docs")
	docLegacyOld := capDoc("mcp", "legacy-old")
	docLegacyNew := capDoc("mcp", "legacy-new")
	docBilling := capDoc("skills", "billing-domain")
	docGone := capDoc("mcp", "gone")

	fpPG := suite.Fingerprint(docPG)
	fpDocs := suite.Fingerprint(docDocs)
	fpLegacyOld := suite.Fingerprint(docLegacyOld)
	fpLegacyNew := suite.Fingerprint(docLegacyNew)
	fpBilling := suite.Fingerprint(docBilling)
	fpGone := suite.Fingerprint(docGone)

	past := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)

	// active: matches the declared capability, no expiry, short unchanged.
	store.Add(fpPG, repo, "mcp", "postgres", docPG, "demo", "", "owner")
	// expired: fingerprint matches but expires_at is in the past.
	store.Add(fpDocs, repo, "mcp", "acme-docs", docDocs, "demo", past, "owner")
	// stale (fingerprint drift): the capability is still declared, but its
	// fingerprint changed since the grant (SPEC §5.3: new fingerprint, old
	// grant does not match).
	store.Add(fpLegacyOld, repo, "mcp", "legacy", docLegacyOld, "demo", "", "owner")
	// stale (short renamed, invariant 12): fingerprint matches but the
	// manifest short changed under the grant.
	store.Add(fpBilling, repo, "skills", "billing-domain", docBilling, "old-short", "", "owner")
	// orphaned (capability removed): the manifest no longer declares it.
	store.Add(fpGone, repo, "mcp", "gone", docGone, "demo", "", "owner")

	checker := fakeCapChecker{
		short: "demo",
		caps: map[string]suite.Capability{
			"mcp/postgres":          {ID: "mcp/postgres", Type: "mcp", Name: "postgres", Fingerprint: fpPG},
			"mcp/acme-docs":         {ID: "mcp/acme-docs", Type: "mcp", Name: "acme-docs", Fingerprint: fpDocs},
			"mcp/legacy":            {ID: "mcp/legacy", Type: "mcp", Name: "legacy", Fingerprint: fpLegacyNew},
			"skills/billing-domain": {ID: "skills/billing-domain", Type: "skills", Name: "billing-domain", Fingerprint: fpBilling},
		},
	}

	res, err := store.List(checker)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byFP := map[string]string{}
	for _, g := range res.Grants {
		byFP[g.Fingerprint] = g.Status
	}
	for fp, want := range map[string]string{
		fpPG:        "active",
		fpDocs:      "expired",
		fpLegacyOld: "stale",
		fpBilling:   "stale",
		fpGone:      "orphaned",
	} {
		if got := byFP[fp]; got != want {
			t.Errorf("grant %s: status %q, want %q", fp, got, want)
		}
	}
	if res.ActiveCount != 1 || res.ExpiredCount != 1 || res.StaleCount != 2 || res.OrphanedCount != 1 {
		t.Errorf("counts active=%d expired=%d stale=%d orphaned=%d, want 1/1/2/1",
			res.ActiveCount, res.ExpiredCount, res.StaleCount, res.OrphanedCount)
	}

	// orphaned (repo root gone): the manifest cannot be resolved at all.
	goneChecker := fakeCapChecker{err: errors.New("manifest not found")}
	res2, err := store.List(goneChecker)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if res2.OrphanedCount != len(res.Grants) || res2.ActiveCount != 0 {
		t.Errorf("with the repo root gone every grant must be orphaned, got orphaned=%d active=%d of %d",
			res2.OrphanedCount, res2.ActiveCount, len(res.Grants))
	}
}

func TestExpiryAtConsumptionFailsClosed(t *testing.T) {
	const repo = "/repo/demo"
	store := grant.NewStore(filepath.Join(t.TempDir(), "grants.yml"))
	doc := capDoc("mcp", "postgres")
	fp := suite.Fingerprint(doc)
	past := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)
	future := time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339)

	// Missing fingerprint: never granted.
	if store.State(fp) != grant.GrantMissing || store.IsGranted(fp) {
		t.Fatal("an absent grant must be GrantMissing and not granted")
	}
	if store.Expiry(fp) != "" {
		t.Fatalf("Expiry of an absent grant = %q, want empty", store.Expiry(fp))
	}

	// No expires_at: valid indefinitely (existing grant files keep working).
	store.Add(fp, repo, "mcp", "postgres", doc, "demo", "", "owner")
	if store.State(fp) != grant.GrantActive || !store.IsGranted(fp) {
		t.Fatal("a grant without expires_at must be active and granted")
	}

	// Future expiry: still active until the clock passes it.
	store.Add(fp, repo, "mcp", "postgres", doc, "demo", future, "owner")
	if store.State(fp) != grant.GrantActive || !store.IsGranted(fp) {
		t.Fatal("a grant with a future expires_at must be active and granted")
	}

	// Past expiry: the documented exit-5 grant_expired condition at the API
	// level — every consumption point asks State/IsGranted and must fail
	// closed; an expired grant is never valid.
	store.Add(fp, repo, "mcp", "postgres", doc, "demo", past, "owner")
	if store.State(fp) != grant.GrantExpired {
		t.Fatalf("State of an expired grant = %v, want GrantExpired", store.State(fp))
	}
	if store.IsGranted(fp) {
		t.Fatal("an expired grant must not be granted (exit-5 grant_expired at every consumption point)")
	}
	if store.Expiry(fp) != past {
		t.Fatalf("Expiry = %q, want the recorded %q", store.Expiry(fp), past)
	}

	// Unparseable expiry: fail closed too — never silently granted.
	store.SetGrants(map[string]*grant.Entry{
		fp: {Status: "active", ExpiresAt: "tomorrow-ish", RepoRoot: repo,
			CapabilityType: "mcp", CapabilityName: "postgres"},
	})
	if store.State(fp) != grant.GrantExpired || store.IsGranted(fp) {
		t.Fatal("an unparseable expires_at must fail closed as expired, never granted")
	}
}

func TestLoadRejectsUnparseableExpiryFailClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "grants.yml")
	bad := []byte("version: 1\ngrants:\n  sha256:deadbeef:\n    granted_at: \"2026-01-01T00:00:00Z\"\n" +
		"    expires_at: \"tomorrow-ish\"\n    status: active\n    short: demo\n    repo_root: /repo\n" +
		"    capability_type: mcp\n    capability_name: postgres\n")
	if err := os.WriteFile(path, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	err := grant.NewStore(path).Load()
	var parseErr *grant.ErrGrantsParse
	if !errors.As(err, &parseErr) {
		t.Fatalf("load with an unparseable expires_at: err = %v, want *grant.ErrGrantsParse (named config error, never a silent allow)", err)
	}

	// A valid file with a future expiry loads clean and is granted.
	good := []byte("version: 1\ngrants:\n  sha256:deadbeef:\n    granted_at: \"2026-01-01T00:00:00Z\"\n" +
		"    expires_at: \"" + time.Now().UTC().Add(1*time.Hour).Format(time.RFC3339) + "\"\n" +
		"    status: active\n    short: demo\n    repo_root: /repo\n" +
		"    capability_type: mcp\n    capability_name: postgres\n")
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	store := grant.NewStore(path)
	if err := store.Load(); err != nil {
		t.Fatalf("load of a valid grants file: %v", err)
	}
	if !store.IsGranted("sha256:deadbeef") {
		t.Fatal("a loaded grant with a future expiry must be granted")
	}
}

func TestSaveLoadRoundTripAndIdempotentSecondWrite(t *testing.T) {
	const repo = "/repo/demo"
	path := filepath.Join(t.TempDir(), "grants.yml")
	store := grant.NewStore(path)
	doc := capDoc("mcp", "postgres")
	fp := suite.Fingerprint(doc)

	// First write is needed.
	if !store.Add(fp, repo, "mcp", "postgres", doc, "demo", "", "owner") {
		t.Fatal("the first Add of a grant must report a write")
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("grants file not written: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("grants file mode %04o, want 0600 (SPEC §5.1 file mode)", info.Mode().Perm())
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Second identical Add: no write needed — the fingerprint IS the identity
	// (invariant 5).
	if store.Add(fp, repo, "mcp", "postgres", doc, "demo", "", "owner") {
		t.Fatal("a second identical Add must report no write (invariant 5)")
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("a second Save of unchanged grants is not byte-identical (invariant 5):\nbefore:\n%s\nafter:\n%s", before, after)
	}

	// Reload into a fresh store: the grant survives the round trip.
	fresh := grant.NewStore(path)
	if err := fresh.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !fresh.IsGranted(fp) {
		t.Fatal("the reloaded grant must be granted")
	}
	if fresh.Expiry(fp) != "" {
		t.Fatalf("reloaded Expiry = %q, want empty (no expires_at was stamped)", fresh.Expiry(fp))
	}
	res, err := fresh.List(fakeCapChecker{short: "demo", caps: map[string]suite.Capability{
		"mcp/postgres": {ID: "mcp/postgres", Type: "mcp", Name: "postgres", Fingerprint: fp},
	}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(res.Grants) != 1 || res.Grants[0].GrantedBy != "owner" || res.Grants[0].Status != "active" {
		t.Fatalf("reloaded entry = %+v, want one active grant with granted_by owner", res.Grants)
	}

	// Revocation: the first revoke removes it, a second revoke of an absent
	// key is a no-op, and an empty store removes the file (invariant 5: rm on
	// an absent key writes nothing).
	if !store.Revoke(fp) {
		t.Fatal("Revoke of a present fingerprint must report removal")
	}
	if store.Revoke(fp) {
		t.Fatal("Revoke of an absent fingerprint must report no change")
	}
	if err := store.Save(); err != nil {
		t.Fatalf("Save after revoke: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("grants file still exists after the last grant was revoked (stat err = %v)", err)
	}
}

func TestRegrantNeverAutoRenews(t *testing.T) {
	const repo = "/repo/demo"
	store := grant.NewStore(filepath.Join(t.TempDir(), "grants.yml"))
	doc := capDoc("mcp", "postgres")
	fp := suite.Fingerprint(doc)
	first := time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339)
	second := time.Now().UTC().Add(72 * time.Hour).Format(time.RFC3339)

	store.Add(fp, repo, "mcp", "postgres", doc, "demo", first, "alice")
	// Re-grant without --expires-in and without --granted-by: the empty fields
	// keep the existing expiry and provenance — nothing auto-renews (SPEC §5.1).
	store.Add(fp, repo, "mcp", "postgres", doc, "demo", "", "")
	if store.Expiry(fp) != first {
		t.Fatalf("re-grant without --expires-in changed the expiry to %q, want it kept at %q", store.Expiry(fp), first)
	}
	// Only the owner's explicit stamp changes it.
	store.Add(fp, repo, "mcp", "postgres", doc, "demo", second, "bob")
	if store.Expiry(fp) != second {
		t.Fatalf("explicit re-stamp: Expiry = %q, want %q", store.Expiry(fp), second)
	}
	res, err := store.List(fakeCapChecker{short: "demo", caps: map[string]suite.Capability{
		"mcp/postgres": {ID: "mcp/postgres", Type: "mcp", Name: "postgres", Fingerprint: fp},
	}})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(res.Grants) != 1 {
		t.Fatalf("want one grant, got %d", len(res.Grants))
	}
	if res.Grants[0].GrantedBy != "bob" {
		t.Fatalf("granted_by = %q after an explicit --granted-by, want %q", res.Grants[0].GrantedBy, "bob")
	}
}
