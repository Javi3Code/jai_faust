package suite_test

// The display-gap closure (E1 of odd/tasks/faust-execution-halves.md, S2):
// suite.Resolve must emit BOTH execution capabilities — memory/<backend> and
// acp/<endpoint-hash> — so the capability lists consumed by plan, suite plan,
// mcp --list and session carry the same identity the grant gate and the grant
// command paths check. The gate/grant capability and the displayed capability
// are the same: this test pins that the resolved identity equals the one
// internal/memory.Capability and internal/acp.Capability build (the same
// canonical document, the same suite.Fingerprint), and that an unusable
// surface emits nothing: undeclared, disabled, no-op, or an acp endpoint
// that is neither a valid http(s) URL nor a stdio endpoint with a runnable
// command (the display must equal the gate's resolvability exactly — the
// advisory closed by the stdio pins below: a stdio endpoint with a command
// emits the capability, a stdio endpoint without one emits nothing).
//
// External test package (suite_test) on purpose: internal/memory and
// internal/acp import internal/suite, so an in-package test could not import
// them without a cycle.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/Javi3Code/jai_faust/internal/acp"
	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/memory"
	"github.com/Javi3Code/jai_faust/internal/suite"
)

func parseExecManifest(t *testing.T, body string) *manifest.Manifest {
	t.Helper()
	m, issues := manifest.Parse([]byte(body))
	if len(issues) > 0 {
		t.Fatalf("manifest issues: %v", issues)
	}
	if m == nil {
		t.Fatal("manifest did not decode")
	}
	return m
}

const execManifestBody = `version: 1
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
  endpoint: "http://127.0.0.1:9000/acp"
  protocol: "1"
  capabilities:
    - prompt
`

// findCap returns the resolved capability with the given id.
func findCap(t *testing.T, caps []suite.Capability, id string) *suite.Capability {
	t.Helper()
	for i := range caps {
		if caps[i].ID == id {
			return &caps[i]
		}
	}
	return nil
}

// TestResolveEmitsBothExecutionCapabilities: a manifest declaring both
// execution surfaces resolves both capabilities, with the identity the gate
// and the grant paths use (memory.Capability / acp.Capability — the same
// canonical document and fingerprint).
func TestResolveEmitsBothExecutionCapabilities(t *testing.T) {
	m := parseExecManifest(t, execManifestBody)
	caps := suite.Resolve(m, t.TempDir())

	mem := findCap(t, caps, "memory/file")
	if mem == nil {
		t.Fatalf("memory/file missing from the resolved capabilities: %v", capIDs(caps))
	}
	wantMem := memory.Capability(m.Memory)
	if mem.Fingerprint != wantMem.Fingerprint {
		t.Fatalf("memory/file fingerprint %q != the gate capability %q", mem.Fingerprint, wantMem.Fingerprint)
	}
	if mem.Type != "memory" || mem.Name != "file" {
		t.Fatalf("memory/file identity wrong: %+v", mem)
	}
	wantMemDoc := map[string]any{
		"type": "memory", "name": "file",
		"endpoint": "/tmp/store", "scope": "project", "ttl_seconds": 3600,
	}
	if !docEqual(mem.Doc, wantMemDoc) {
		t.Fatalf("memory/file doc = %v, want %v", mem.Doc, wantMemDoc)
	}

	endpoint := "http://127.0.0.1:9000/acp"
	acpID := "acp/" + acpEndpointHash(endpoint)
	a := findCap(t, caps, acpID)
	if a == nil {
		t.Fatalf("%s missing from the resolved capabilities: %v", acpID, capIDs(caps))
	}
	wantAcp := acp.Capability(m.ACP)
	if a.Fingerprint != wantAcp.Fingerprint {
		t.Fatalf("acp fingerprint %q != the gate capability %q", a.Fingerprint, wantAcp.Fingerprint)
	}
	if a.Type != "acp" || a.Name != acpEndpointHash(endpoint) {
		t.Fatalf("acp identity wrong: %+v", a)
	}
	wantAcpDoc := map[string]any{
		"type": "acp", "name": acpEndpointHash(endpoint),
		"endpoint":     endpoint,
		"protocol":     "1",
		"capabilities": []any{"prompt"},
	}
	if !docEqual(a.Doc, wantAcpDoc) {
		t.Fatalf("acp doc = %v, want %v", a.Doc, wantAcpDoc)
	}
}

// TestResolveOmitsUndeclaredExecutionCapabilities: the preservation floor —
// no surface, the `none` no-op backend, a disabled acp surface, an acp
// surface without an endpoint and an acp surface with a non-http(s) endpoint
// each emit nothing. The last case is the advisory from the independent
// verification of b064543: `acp connect` refuses a non-http(s) endpoint with
// exit 2, so Resolve must emit no acp capability for it — the display faces
// (plan, session) read their identities from here and must never show a
// surface the gate would refuse.
func TestResolveOmitsUndeclaredExecutionCapabilities(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"no surfaces", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`},
		{"memory none no-op", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
memory:
  backend: none
`},
		{"acp disabled", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: false
  endpoint: "http://127.0.0.1:9000/acp"
`},
		{"acp without endpoint", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
`},
		{"acp non-http endpoint", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "ws://x"
`},
		{"acp stdio without command", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio://"
`},
		{"acp stdio with authority and path", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio://sh/some/path"
`},
		{"acp stdio with empty arg", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio://sh?arg="
`},
		{"acp stdio with value-less arg", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio://sh?arg"
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := parseExecManifest(t, tc.body)
			for _, c := range suite.Resolve(m, t.TempDir()) {
				if c.Type == "memory" || c.Type == "acp" {
					t.Fatalf("%s: an unusable execution surface must emit no capability, got %s", tc.name, c.ID)
				}
			}
		})
	}
}

// TestResolveStdioACPCapability: a stdio endpoint that declares a runnable
// command (the canonical stdio:// form: the command in the authority or the
// path, the arguments as repeated percent-encoded `arg` query members) emits
// the acp/<endpoint-hash> capability with exactly the identity the gate
// builds — acp.Capability — so the display, the gate and the grant paths
// agree on the stdio surface too (S4 lockstep).
func TestResolveStdioACPCapability(t *testing.T) {
	endpoint := "stdio://connector?arg=--stdio&arg=%2D%2Dverbose"
	m := parseExecManifest(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "`+endpoint+`"
  protocol: "1"
`)
	caps := suite.Resolve(m, t.TempDir())

	acpID := "acp/" + acpEndpointHash(endpoint)
	a := findCap(t, caps, acpID)
	if a == nil {
		t.Fatalf("%s missing from the resolved capabilities: %v", acpID, capIDs(caps))
	}
	wantAcp := acp.Capability(m.ACP)
	if a.Fingerprint != wantAcp.Fingerprint {
		t.Fatalf("stdio acp fingerprint %q != the gate capability %q", a.Fingerprint, wantAcp.Fingerprint)
	}
	if a.Type != "acp" || a.Name != acpEndpointHash(endpoint) {
		t.Fatalf("stdio acp identity wrong: %+v", a)
	}
	wantAcpDoc := map[string]any{
		"type": "acp", "name": acpEndpointHash(endpoint),
		"endpoint": endpoint, "protocol": "1",
	}
	if !docEqual(a.Doc, wantAcpDoc) {
		t.Fatalf("stdio acp doc = %v, want %v", a.Doc, wantAcpDoc)
	}
}

// TestResolveMemoryCapabilityPresentAlone: a manifest declaring only the
// memory surface emits memory/<backend> and no acp capability (and vice
// versa is covered by the acp-only case below).
func TestResolveMemoryCapabilityPresentAlone(t *testing.T) {
	m := parseExecManifest(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
memory:
  backend: engram
`)
	caps := suite.Resolve(m, t.TempDir())
	if findCap(t, caps, "memory/engram") == nil {
		t.Fatalf("memory/engram missing: %v", capIDs(caps))
	}
	for _, c := range caps {
		if c.Type == "acp" {
			t.Fatalf("an acp capability must not appear without the surface: %s", c.ID)
		}
	}
}

// TestResolveACPCapabilityPresentAlone: the acp-only mirror.
func TestResolveACPCapabilityPresentAlone(t *testing.T) {
	m := parseExecManifest(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "http://127.0.0.1:9000/acp"
`)
	caps := suite.Resolve(m, t.TempDir())
	if findCap(t, caps, "acp/"+acpEndpointHash("http://127.0.0.1:9000/acp")) == nil {
		t.Fatalf("acp capability missing: %v", capIDs(caps))
	}
	for _, c := range caps {
		if c.Type == "memory" {
			t.Fatalf("a memory capability must not appear without the surface: %s", c.ID)
		}
	}
}

// acpEndpointHash is the test-side independent implementation of the
// capability name rule: the first 16 hex chars of the sha256 of the endpoint.
func acpEndpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])[:16]
}

func capIDs(caps []suite.Capability) []string {
	out := make([]string, 0, len(caps))
	for _, c := range caps {
		out = append(out, c.ID)
	}
	return out
}

func docEqual(a, b map[string]any) bool {
	ab, err := json.Marshal(a)
	if err != nil {
		return false
	}
	bb, err := json.Marshal(b)
	if err != nil {
		return false
	}
	return string(ab) == string(bb)
}
