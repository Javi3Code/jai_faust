// Behavior-level tests of the proposal side of the trust split (SPEC §5.5:
// the agent asks, the human disposes), pinned through the EXPORTED API only
// (S4.2): external test package, scratch files under t.TempDir, no process,
// no network.
//
// Contracts pinned here:
//   - proposal creation: Propose records the request (fingerprint, requested_by,
//     context, repo root, manifest short) and stamps proposed_at; a missing
//     proposals file is not an error; List is deterministically sorted.
//   - idempotency (invariant 5): re-proposing identical arguments is a no-op —
//     no new proposed_at is stamped; a re-propose after manifest drift (a
//     different fingerprint) refreshes the entry, because a proposal pins the
//     fingerprint it saw.
//   - consumption into a grant: the owner's disposition consumes the proposal
//     and the grant becomes valid; a proposal grants nothing until then, a
//     second consume fails closed, and the file is removed when no proposals
//     remain.

package grant_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

func TestProposeIdempotentAndDriftRefresh(t *testing.T) {
	path := filepath.Join(t.TempDir(), grant.ProposalFileName)
	ps := grant.NewProposalStore(path)

	// A missing proposals file is not an error; there are no proposals yet.
	if err := ps.Load(); err != nil {
		t.Fatalf("Load of a missing proposals file: %v", err)
	}
	if len(ps.List()) != 0 {
		t.Fatalf("a fresh store must hold no proposals, got %d", len(ps.List()))
	}

	p := &grant.Proposal{
		Capability:     "mcp/postgres",
		CapabilityType: "mcp",
		CapabilityName: "postgres",
		Fingerprint:    "sha256:aaa",
		RequestedBy:    "agent",
		Context:        "needs the database to run the suite",
		RepoRoot:       "/repo/demo",
		ManifestShort:  "demo",
	}
	if !ps.Propose(p) {
		t.Fatal("the first Propose of a capability must record it")
	}
	stored, ok := ps.Get("mcp/postgres")
	if !ok {
		t.Fatal("the proposed capability must be retrievable by id")
	}
	if _, err := time.Parse(time.RFC3339, stored.ProposedAt); err != nil {
		t.Fatalf("proposed_at %q is not RFC3339: %v", stored.ProposedAt, err)
	}
	recordedAt := stored.ProposedAt

	// Re-proposing identical arguments is a no-op (invariant 5): no new
	// proposed_at is stamped.
	identical := &grant.Proposal{
		Capability:     "mcp/postgres",
		CapabilityType: "mcp",
		CapabilityName: "postgres",
		Fingerprint:    "sha256:aaa",
		RequestedBy:    "agent",
		Context:        "needs the database to run the suite",
		RepoRoot:       "/repo/demo",
		ManifestShort:  "demo",
	}
	if ps.Propose(identical) {
		t.Fatal("re-proposing identical arguments must be a no-op (invariant 5)")
	}
	stored, ok = ps.Get("mcp/postgres")
	if !ok || stored.ProposedAt != recordedAt {
		t.Fatalf("a no-op re-propose changed the record: ok=%v proposed_at=%q, want %q", ok, stored.ProposedAt, recordedAt)
	}

	// Persist and reload: the proposal survives the round trip with its fields.
	if err := ps.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("proposals file not written: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("proposals file mode %04o, want 0600 (SPEC §5.5)", info.Mode().Perm())
	}
	fresh := grant.NewProposalStore(path)
	if err := fresh.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	reloaded, ok := fresh.Get("mcp/postgres")
	if !ok {
		t.Fatal("the reloaded store lost the proposal")
	}
	if reloaded.Fingerprint != "sha256:aaa" || reloaded.RequestedBy != "agent" ||
		reloaded.RepoRoot != "/repo/demo" || reloaded.ManifestShort != "demo" ||
		reloaded.ProposedAt != recordedAt {
		t.Fatalf("reloaded proposal = %+v, want the recorded fields unchanged", reloaded)
	}

	// Drift refresh: a re-propose after manifest drift (a different fingerprint)
	// refreshes the entry — a proposal pins the fingerprint it saw, and a stale
	// one fails closed at disposition time.
	drifted := &grant.Proposal{
		Capability:     "mcp/postgres",
		CapabilityType: "mcp",
		CapabilityName: "postgres",
		Fingerprint:    "sha256:bbb",
		RequestedBy:    "agent",
		Context:        "needs the database to run the suite",
		RepoRoot:       "/repo/demo",
		ManifestShort:  "demo",
	}
	if !ps.Propose(drifted) {
		t.Fatal("a re-propose after drift must refresh the entry")
	}
	stored, ok = ps.Get("mcp/postgres")
	if !ok || stored.Fingerprint != "sha256:bbb" {
		t.Fatalf("after drift the stored fingerprint = %v, want sha256:bbb", stored)
	}

	// List is deterministically sorted by capability id.
	if !ps.Propose(&grant.Proposal{Capability: "mcp/aaa", CapabilityType: "mcp", CapabilityName: "aaa", Fingerprint: "sha256:ccc", RepoRoot: "/repo/demo"}) {
		t.Fatal("Propose of a second capability must record it")
	}
	list := ps.List()
	if len(list) != 2 || list[0].Capability != "mcp/aaa" || list[1].Capability != "mcp/postgres" {
		t.Fatalf("List order = %v, want capability ids sorted ascending", list)
	}
}

func TestProposalConsumeIntoGrant(t *testing.T) {
	propPath := filepath.Join(t.TempDir(), grant.ProposalFileName)
	grantsPath := filepath.Join(t.TempDir(), "grants.yml")
	const repo = "/repo/demo"

	doc := capDoc("mcp", "postgres")
	fp := suite.Fingerprint(doc)

	ps := grant.NewProposalStore(propPath)
	ps.Propose(&grant.Proposal{
		Capability:     "mcp/postgres",
		CapabilityType: "mcp",
		CapabilityName: "postgres",
		Fingerprint:    fp,
		RequestedBy:    "agent",
		RepoRoot:       repo,
		ManifestShort:  "demo",
	})
	if err := ps.Save(); err != nil {
		t.Fatalf("Save proposal: %v", err)
	}

	// A proposal grants nothing: until the owner acts, the grants store stays
	// empty and every consumption point keeps refusing (SPEC §5.5).
	gs := grant.NewStore(grantsPath)
	if gs.State(fp) != grant.GrantMissing || gs.IsGranted(fp) {
		t.Fatal("a proposal must not grant anything: the fingerprint must stay ungranted")
	}

	// The owner's disposition: consume the proposal and turn it into a grant.
	fresh := grant.NewProposalStore(propPath)
	if err := fresh.Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	p, ok := fresh.Consume("mcp/postgres")
	if !ok {
		t.Fatal("Consume of a stored proposal must return it")
	}
	if !gs.Add(p.Fingerprint, p.RepoRoot, p.CapabilityType, p.CapabilityName, doc, p.ManifestShort, "", p.RequestedBy) {
		t.Fatal("the disposition Add must record the grant")
	}
	if !gs.IsGranted(fp) {
		t.Fatal("after consumption into a grant the fingerprint must be granted")
	}

	// The consumed proposal is gone; a second consume fails closed.
	if _, ok := fresh.Consume("mcp/postgres"); ok {
		t.Fatal("a second Consume of the same proposal must fail")
	}
	if _, ok := fresh.Get("mcp/postgres"); ok {
		t.Fatal("the consumed proposal must not be retrievable anymore")
	}

	// With no proposals left, Save removes the file (invariant 5).
	if err := fresh.Save(); err != nil {
		t.Fatalf("Save after consume: %v", err)
	}
	if _, err := os.Stat(propPath); !os.IsNotExist(err) {
		t.Fatalf("proposals file still exists after the last proposal was consumed (stat err = %v)", err)
	}
}
