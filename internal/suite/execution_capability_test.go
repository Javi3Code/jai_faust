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
		{"acp stdio with bare-name command", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio://sh?arg=-c"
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
  endpoint: "stdio:///bin/sh?arg="
`},
		{"acp stdio with value-less arg", `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio:///bin/sh?arg"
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
// command (the canonical stdio:// form: the command is an ABSOLUTE path in
// the path position, the arguments as repeated percent-encoded `arg` query
// members — the 2026-12-22 identity decision refuses the bare-name authority
// form) emits the acp/<endpoint-hash> capability with exactly the identity
// the gate builds — acp.Capability — so the display, the gate and the grant
// paths agree on the stdio surface too (S4 lockstep).
func TestResolveStdioACPCapability(t *testing.T) {
	endpoint := "stdio:///usr/bin/connector?arg=--stdio&arg=%2D%2Dverbose"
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

// TestACPStdioTargetAbsoluteCommandOnly: the 2026-12-22 identity decision —
// stdio commands MUST be absolute paths. The authority/bare-name form
// (stdio://sh, stdio://sh?arg=-c) is refused fail-closed with the distinct
// "relative_command" kind (no PATH resolution at exec, ever); the absolute
// path form (stdio:///usr/bin/connector, with or without arguments) is the
// only accepted form. The opaque form (stdio:sh) declares no command the
// parser reads and keeps its "no_command" refusal; the structural defects
// (ambiguous authority+path, userinfo) keep their "malformed" refusal.
func TestACPStdioTargetAbsoluteCommandOnly(t *testing.T) {
	cases := []struct {
		endpoint string
		ok       bool
		name     string
		args     []string
		refusal  string
	}{
		{"stdio:///usr/bin/connector", true, "/usr/bin/connector", nil, ""},
		{"stdio:///usr/bin/connector?arg=--stdio&arg=%2D%2Dverbose", true, "/usr/bin/connector", []string{"--stdio", "--verbose"}, ""},
		{"stdio://sh", false, "", nil, "relative_command"},
		{"stdio://sh?arg=-c", false, "", nil, "relative_command"},
		{"stdio://connector", false, "", nil, "relative_command"},
		{"stdio:sh", false, "", nil, "no_command"},
		{"stdio://", false, "", nil, "no_command"},
		{"stdio://sh/some/path", false, "", nil, "malformed"},
		{"stdio://user@sh", false, "", nil, "malformed"},
	}
	for _, tc := range cases {
		t.Run(tc.endpoint, func(t *testing.T) {
			name, args, ok := suite.ACPStdioTarget(tc.endpoint)
			if ok != tc.ok {
				t.Fatalf("ACPStdioTarget(%q) ok = %v, want %v", tc.endpoint, ok, tc.ok)
			}
			if ok {
				if name != tc.name {
					t.Fatalf("ACPStdioTarget(%q) name = %q, want %q", tc.endpoint, name, tc.name)
				}
				if !docEqualArgs(args, tc.args) {
					t.Fatalf("ACPStdioTarget(%q) args = %v, want %v", tc.endpoint, args, tc.args)
				}
			}
			if refusal := suite.ACPStdioRefusal(tc.endpoint); refusal != tc.refusal {
				t.Fatalf("ACPStdioRefusal(%q) = %q, want %q", tc.endpoint, refusal, tc.refusal)
			}
		})
	}
}

func docEqualArgs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestResolveStdioACPCapabilityEnvPolicy: the additive acp.env_policy member
// (2026-12-22 decision) rides in the canonical capability document when
// declared, so the acp/<endpoint-hash> fingerprint pins the policy; an absent
// member leaves the document byte-identical to before the member existed
// (the preservation floor: existing grants never stale on an absent member).
func TestResolveStdioACPCapabilityEnvPolicy(t *testing.T) {
	const endpoint = "stdio:///usr/bin/connector?arg=--stdio"

	// Declared minimal: the document carries env_policy.
	m := parseExecManifest(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "`+endpoint+`"
  env_policy: minimal
`)
	caps := suite.Resolve(m, t.TempDir())
	a := findCap(t, caps, "acp/"+acpEndpointHash(endpoint))
	if a == nil {
		t.Fatalf("acp capability missing: %v", capIDs(caps))
	}
	wantDoc := map[string]any{
		"type": "acp", "name": acpEndpointHash(endpoint),
		"endpoint": endpoint, "env_policy": "minimal",
	}
	if !docEqual(a.Doc, wantDoc) {
		t.Fatalf("acp doc = %v, want %v (env_policy must ride the canonical document)", a.Doc, wantDoc)
	}
	if want := acp.Capability(m.ACP); a.Fingerprint != want.Fingerprint {
		t.Fatalf("acp fingerprint %q != the gate capability %q", a.Fingerprint, want.Fingerprint)
	}

	// Absent: the document carries no env_policy key at all.
	m2 := parseExecManifest(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "`+endpoint+`"
`)
	caps2 := suite.Resolve(m2, t.TempDir())
	a2 := findCap(t, caps2, "acp/"+acpEndpointHash(endpoint))
	if a2 == nil {
		t.Fatalf("acp capability missing: %v", capIDs(caps2))
	}
	if _, ok := a2.Doc["env_policy"]; ok {
		t.Fatalf("an absent env_policy must leave the document byte-identical, got %v", a2.Doc)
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
