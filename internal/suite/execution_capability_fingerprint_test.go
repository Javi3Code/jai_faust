package suite_test

// The fingerprint-equality pins closing the advisory from the independent
// verification of b064543: the display-gap tests in
// execution_capability_test.go pin the presence/absence of the execution
// capabilities in suite.Resolve, but the exact fingerprint equality between
// the Resolve-emitted capability and the gate's capability (the one
// internal/memory.Capability and internal/acp.Capability build) deserves its
// own dedicated pins, so a future refactor of either side that diverges the
// two identities fails here and nowhere else silently.
//
// For a manifest declaring BOTH surfaces (memory backend file, acp enabled
// with an http endpoint):
//
//  1. the memory/<backend> capability Resolve emits carries the same
//     fingerprint and document as memory.Capability builds (the gate identity);
//  2. the same for acp/<endpoint-hash> vs acp.Capability;
//  3. drift: changing the declared endpoint changes the acp fingerprint (and
//     the id), so the gate and the display cannot disagree silently.
//
// External test package (suite_test) on purpose: internal/memory and
// internal/acp import internal/suite, so an in-package test could not import
// them without a cycle. Helpers (parseExecManifest, findCap, acpEndpointHash,
// capIDs, docEqual) are the ones execution_capability_test.go defines in this
// same package.

import (
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/acp"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/memory"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// fpEndpoint is the declared acp endpoint of the fingerprint-pin manifests.
const fpEndpoint = "http://127.0.0.1:9000/acp"

// fpManifestBody renders a manifest declaring BOTH execution surfaces — the
// memory surface on the file backend and the acp surface enabled with the
// given http endpoint — so the two pins below run against one declaration.
func fpManifestBody(endpoint string) string {
	return `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
memory:
  backend: file
  endpoint: /tmp/store
  scope: project
  ttl_seconds: 3600
acp:
  enabled: true
  endpoint: "` + endpoint + `"
  protocol: "1"
  capabilities:
    - prompt
`
}

// TestResolveMemoryFingerprintEqualsGateCapability: the memory/<backend>
// capability suite.Resolve emits for the declared memory surface carries
// exactly the fingerprint and document the gate identity builds —
// memory.Capability(m.Memory) — so the display faces and the grant gate can
// never disagree about what memory/file is.
func TestResolveMemoryFingerprintEqualsGateCapability(t *testing.T) {
	m := parseExecManifest(t, fpManifestBody(fpEndpoint))
	caps := suite.Resolve(m, t.TempDir())

	mem := findCap(t, caps, "memory/file")
	if mem == nil {
		t.Fatalf("memory/file missing from the resolved capabilities: %v", capIDs(caps))
	}
	gate := memory.Capability(m.Memory)
	if mem.Fingerprint != gate.Fingerprint {
		t.Fatalf("memory/file fingerprint %q != the gate capability fingerprint %q",
			mem.Fingerprint, gate.Fingerprint)
	}
	if !docEqual(mem.Doc, gate.Doc) {
		t.Fatalf("memory/file doc %v != the gate capability doc %v", mem.Doc, gate.Doc)
	}
	// The emitted fingerprint is the one suite.Fingerprint computes over the
	// gate document: the two sides share the one fingerprint machinery.
	if want := suite.Fingerprint(gate.Doc); mem.Fingerprint != want {
		t.Fatalf("memory/file fingerprint %q != suite.Fingerprint(gate doc) %q",
			mem.Fingerprint, want)
	}
}

// TestResolveACPFingerprintEqualsGateCapability: the acp/<endpoint-hash>
// capability suite.Resolve emits for the declared acp surface carries exactly
// the fingerprint and document the gate identity builds —
// acp.Capability(m.ACP) — so the display faces and the grant gate can never
// disagree about what the acp surface is.
func TestResolveACPFingerprintEqualsGateCapability(t *testing.T) {
	m := parseExecManifest(t, fpManifestBody(fpEndpoint))
	caps := suite.Resolve(m, t.TempDir())

	acpID := "acp/" + acpEndpointHash(fpEndpoint)
	a := findCap(t, caps, acpID)
	if a == nil {
		t.Fatalf("%s missing from the resolved capabilities: %v", acpID, capIDs(caps))
	}
	gate := acp.Capability(m.ACP)
	if a.Fingerprint != gate.Fingerprint {
		t.Fatalf("acp fingerprint %q != the gate capability fingerprint %q",
			a.Fingerprint, gate.Fingerprint)
	}
	if !docEqual(a.Doc, gate.Doc) {
		t.Fatalf("acp doc %v != the gate capability doc %v", a.Doc, gate.Doc)
	}
	if want := suite.Fingerprint(gate.Doc); a.Fingerprint != want {
		t.Fatalf("acp fingerprint %q != suite.Fingerprint(gate doc) %q",
			a.Fingerprint, want)
	}
}

// TestResolveStdioACPFingerprintEqualsGateCapability: the stdio half of the
// fingerprint pin — a stdio endpoint that declares a runnable command emits
// the acp/<endpoint-hash> capability with exactly the fingerprint and
// document the gate identity builds (acp.Capability), through the one
// suite.Fingerprint builder: the display faces and the grant gate can never
// disagree about what a stdio acp surface is (S4 lockstep).
func TestResolveStdioACPFingerprintEqualsGateCapability(t *testing.T) {
	const stdioEndpoint = "stdio:///usr/bin/connector?arg=--stdio"

	m := parseExecManifest(t, fpManifestBody(stdioEndpoint))
	caps := suite.Resolve(m, t.TempDir())

	acpID := "acp/" + acpEndpointHash(stdioEndpoint)
	a := findCap(t, caps, acpID)
	if a == nil {
		t.Fatalf("%s missing from the resolved capabilities: %v", acpID, capIDs(caps))
	}
	gate := acp.Capability(m.ACP)
	if a.Fingerprint != gate.Fingerprint {
		t.Fatalf("stdio acp fingerprint %q != the gate capability fingerprint %q",
			a.Fingerprint, gate.Fingerprint)
	}
	if !docEqual(a.Doc, gate.Doc) {
		t.Fatalf("stdio acp doc %v != the gate capability doc %v", a.Doc, gate.Doc)
	}
	if want := suite.Fingerprint(gate.Doc); a.Fingerprint != want {
		t.Fatalf("stdio acp fingerprint %q != suite.Fingerprint(gate doc) %q",
			a.Fingerprint, want)
	}
}

// TestResolveACPFingerprintDriftsOnStdioArgs: changing the declared stdio
// arguments changes the resolved acp fingerprint and id (the endpoint string
// carries the arguments, and the endpoint hash is part of both), and the
// gate identity drifts in lockstep — a stdio surface cannot be re-targeted
// silently (fail-closed drift, the agents/<name> rule).
func TestResolveACPFingerprintDriftsOnStdioArgs(t *testing.T) {
	const baseEndpoint = "stdio:///usr/bin/connector?arg=--stdio"
	const driftedEndpoint = "stdio:///usr/bin/connector?arg=--stdio&arg=--verbose"

	mBase := parseExecManifest(t, fpManifestBody(baseEndpoint))
	mDrift := parseExecManifest(t, fpManifestBody(driftedEndpoint))

	baseCaps := suite.Resolve(mBase, t.TempDir())
	driftCaps := suite.Resolve(mDrift, t.TempDir())
	base := findCap(t, baseCaps, "acp/"+acpEndpointHash(baseEndpoint))
	driftedCap := findCap(t, driftCaps, "acp/"+acpEndpointHash(driftedEndpoint))
	if base == nil || driftedCap == nil {
		t.Fatalf("stdio acp capability missing: base=%v drift=%v", capIDs(baseCaps), capIDs(driftCaps))
	}
	if base.Fingerprint == driftedCap.Fingerprint {
		t.Fatalf("a stdio argument change must change the acp fingerprint, both are %q", base.Fingerprint)
	}
	if gateDrift := acp.Capability(mDrift.ACP); driftedCap.Fingerprint != gateDrift.Fingerprint {
		t.Fatalf("drifted stdio acp fingerprint %q != the drifted gate capability %q",
			driftedCap.Fingerprint, gateDrift.Fingerprint)
	}
}

// TestResolveACPFingerprintDriftsOnEnvPolicy: the additive acp.env_policy
// member (2026-12-22 decision) rides in the canonical capability document
// only when it is the non-default policy, so changing it to `minimal`
// changes the resolved acp fingerprint and the gate identity drifts in
// lockstep — the environment-inheritance strategy of a granted stdio surface
// cannot be re-targeted silently (fail-closed drift, the agents/<name> rule).
// The preservation floor covers the explicit equivalent (the 2026-12-22
// follow-up advisory): an explicit `env_policy: inherit` produces the SAME
// document and fingerprint as an absent member — only `minimal` changes the
// document — while the capability id stays endpoint-derived and stable
// across every env_policy value (the id carries no policy, the fingerprint
// does).
func TestResolveACPFingerprintDriftsOnEnvPolicy(t *testing.T) {
	const stdioEndpoint = "stdio:///usr/bin/connector?arg=--stdio"

	fpOf := func(t *testing.T, envPolicyLine string) (string, *suite.Capability) {
		t.Helper()
		body := `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "` + stdioEndpoint + `"
` + envPolicyLine
		m := parseExecManifest(t, body)
		caps := suite.Resolve(m, t.TempDir())
		c := findCap(t, caps, "acp/"+acpEndpointHash(stdioEndpoint))
		if c == nil {
			t.Fatalf("acp capability missing for %q: %v", envPolicyLine, capIDs(caps))
		}
		return c.Fingerprint, c
	}

	absentFP, absentCap := fpOf(t, "")
	inheritFP, inheritCap := fpOf(t, "  env_policy: inherit\n")
	minimalFP, minimalCap := fpOf(t, "  env_policy: minimal\n")

	// The id is endpoint-derived and stable across every env_policy value:
	// the capability name carries no policy, the fingerprint does.
	wantID := "acp/" + acpEndpointHash(stdioEndpoint)
	for _, c := range []*suite.Capability{absentCap, inheritCap, minimalCap} {
		if c.ID != wantID {
			t.Fatalf("acp id %q must be the endpoint-derived %q across env_policy values", c.ID, wantID)
		}
	}

	// The preservation floor covers the explicit equivalent: declaring
	// env_policy: inherit produces the SAME document and fingerprint as
	// omitting the member. Only minimal changes the document.
	if absentFP != inheritFP {
		t.Fatalf("explicit env_policy: inherit must equal the absent member, fingerprints %q != %q", inheritFP, absentFP)
	}
	if _, ok := inheritCap.Doc["env_policy"]; ok {
		t.Fatalf("explicit env_policy: inherit must leave the document byte-identical, got %v", inheritCap.Doc)
	}
	if !docEqual(inheritCap.Doc, absentCap.Doc) {
		t.Fatalf("explicit inherit doc %v != absent doc %v", inheritCap.Doc, absentCap.Doc)
	}

	// Changing the policy to minimal changes the fingerprint: absent→minimal,
	// inherit→minimal.
	if absentFP == minimalFP {
		t.Fatalf("env_policy minimal must change the acp fingerprint, both are %q", absentFP)
	}
	if inheritFP == minimalFP {
		t.Fatalf("inherit and minimal must differ, both are %q", inheritFP)
	}
	if v, ok := minimalCap.Doc["env_policy"]; !ok || v != "minimal" {
		t.Fatalf("env_policy: minimal must ride the canonical document, got %v", minimalCap.Doc)
	}
	// The gate identity drifts in lockstep: the gate capability of the minimal
	// manifest equals the newly resolved one.
	if gate := acp.Capability(&manifest.ACP{Enabled: boolPtr(true), Endpoint: stdioEndpoint, EnvPolicy: "minimal"}); minimalCap.Fingerprint != gate.Fingerprint {
		t.Fatalf("minimal acp fingerprint %q != the gate capability %q", minimalCap.Fingerprint, gate.Fingerprint)
	}
}

func boolPtr(b bool) *bool { return &b }

// TestResolveACPFingerprintDriftsOnEndpointChange: changing the declared acp
// endpoint changes the resolved acp fingerprint and id (the endpoint hash is
// part of both), and the gate capability of the changed manifest drifts in
// lockstep with the resolved one — the gate and the display cannot disagree
// silently about which acp surface is granted.
func TestResolveACPFingerprintDriftsOnEndpointChange(t *testing.T) {
	const drifted = "http://127.0.0.1:9100/acp"

	mBase := parseExecManifest(t, fpManifestBody(fpEndpoint))
	mDrift := parseExecManifest(t, fpManifestBody(drifted))

	baseID := "acp/" + acpEndpointHash(fpEndpoint)
	driftID := "acp/" + acpEndpointHash(drifted)

	baseCaps := suite.Resolve(mBase, t.TempDir())
	driftCaps := suite.Resolve(mDrift, t.TempDir())
	base := findCap(t, baseCaps, baseID)
	driftedCap := findCap(t, driftCaps, driftID)
	if base == nil {
		t.Fatalf("%s missing from the base resolution: %v", baseID, capIDs(baseCaps))
	}
	if driftedCap == nil {
		t.Fatalf("%s missing from the drifted resolution: %v", driftID, capIDs(driftCaps))
	}

	if base.Fingerprint == driftedCap.Fingerprint {
		t.Fatalf("an endpoint change must change the acp fingerprint, both are %q", base.Fingerprint)
	}
	if base.ID == driftedCap.ID {
		t.Fatalf("an endpoint change must change the acp id, both are %q", base.ID)
	}

	// The gate identity drifts in lockstep: the gate capability of the changed
	// manifest equals the newly resolved one, and differs from the base one.
	gateDrift := acp.Capability(mDrift.ACP)
	if driftedCap.Fingerprint != gateDrift.Fingerprint {
		t.Fatalf("drifted acp fingerprint %q != the drifted gate capability %q",
			driftedCap.Fingerprint, gateDrift.Fingerprint)
	}
	if gateDrift.Fingerprint == acp.Capability(mBase.ACP).Fingerprint {
		t.Fatal("the gate capability must drift with the endpoint too")
	}
}
