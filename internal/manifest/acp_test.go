package manifest

// The declarative ACP connector surface (T5 of odd/tasks/faust-harness-major.md,
// Spec S5): the additive top-level `acp` object declaring how a connector
// would speak ACP (Agent Client Protocol — the JSON-RPC editor↔agent standard,
// protocol v1). These tests pin the decode contract:
//
//   - a manifest declaring the surface decodes clean, with every member;
//   - an absent acp decodes clean and yields nil (the preservation floor at
//     the decode layer);
//   - an unknown member under acp is unknown_field (strict decode, exit 2 at
//     every reader);
//   - a non-boolean enabled, a non-string endpoint/protocol or a non-string
//     capabilities entry is decode_error (exit 2 at every reader);
//   - idempotency: encode/decode round-trips are byte-stable, and a manifest
//     without the surface encodes without the key.
//
// The surface is config/knowledge, never an activation surface: nothing
// connects, no socket is opened, no LLM is called, no grant, capability,
// fingerprint or spawn behavior is involved.

import (
	"strings"
	"testing"
)

const acpManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "ws://127.0.0.1:9000/acp"
  protocol: "1"
  capabilities:
    - prompt
    - cancel
`

const acpPlainManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// --- decode: declared surface ----------------------------------------------

func TestACPDecodeDeclared(t *testing.T) {
	m, issues := Parse([]byte(acpManifest))
	if len(issues) != 0 {
		t.Fatalf("acp manifest must decode clean: %v", issues)
	}
	if m.ACP == nil {
		t.Fatal("ACP = nil, want the declared surface")
	}
	if m.ACP.Enabled == nil || !*m.ACP.Enabled {
		t.Fatalf("ACP.Enabled = %v, want pointer to true", m.ACP.Enabled)
	}
	if m.ACP.Endpoint != "ws://127.0.0.1:9000/acp" {
		t.Fatalf("ACP.Endpoint = %q", m.ACP.Endpoint)
	}
	if m.ACP.Protocol != "1" {
		t.Fatalf("ACP.Protocol = %q, want \"1\"", m.ACP.Protocol)
	}
	if len(m.ACP.Capabilities) != 2 || m.ACP.Capabilities[0] != "prompt" || m.ACP.Capabilities[1] != "cancel" {
		t.Fatalf("ACP.Capabilities = %v, want [prompt cancel]", m.ACP.Capabilities)
	}
}

// --- preservation floor: absent surface -------------------------------------

func TestACPAbsentDecodesClean(t *testing.T) {
	m, issues := Parse([]byte(acpPlainManifest))
	if len(issues) != 0 {
		t.Fatalf("plain manifest must decode clean: %v", issues)
	}
	if m.ACP != nil {
		t.Fatalf("ACP = %+v, want nil (the key is absent, not empty)", m.ACP)
	}
}

// --- strict decode: unknown member under acp ---------------------------------

func TestACPUnknownMember(t *testing.T) {
	_, issues := Parse([]byte(strings.Replace(acpManifest,
		"  protocol: \"1\"\n", "  protocol: \"1\"\n  bogus: yes\n", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "unknown_field" {
		t.Fatalf("code = %q, want unknown_field", iss.Code)
	}
	if !strings.Contains(iss.Message, "bogus") {
		t.Fatalf("message = %q, want it to name the bogus member", iss.Message)
	}
}

// --- strict decode: wrong-typed members --------------------------------------

func TestACPWrongTypedMembers(t *testing.T) {
	cases := []struct {
		name     string
		manifest string
	}{
		{"enabled non-boolean", strings.Replace(acpManifest,
			"  enabled: true\n", "  enabled: \"yes\"\n", 1)},
		{"endpoint non-string", strings.Replace(acpManifest,
			"  endpoint: \"ws://127.0.0.1:9000/acp\"\n", "  endpoint: 5\n", 1)},
		{"protocol non-string", strings.Replace(acpManifest,
			"  protocol: \"1\"\n", "  protocol: true\n", 1)},
		{"capabilities non-string entry", strings.Replace(acpManifest,
			"    - prompt\n", "    - 5\n", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.manifest))
			if len(issues) == 0 {
				t.Fatal("issues = none, want a decode_error")
			}
			for _, iss := range issues {
				if iss.Code != "decode_error" {
					t.Fatalf("code = %q, want decode_error (%v)", iss.Code, issues)
				}
			}
		})
	}
}

// --- idempotency: encode round-trips are byte-stable --------------------------

func TestACPEncodeRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(acpManifest))
	if len(issues) != 0 {
		t.Fatalf("acp manifest must decode clean: %v", issues)
	}
	first, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("encodes are not byte-identical:\nA: %s\nB: %s", first, second)
	}
	if !strings.Contains(string(first), "acp:") {
		t.Fatalf("encoded manifest must carry the acp key:\n%s", first)
	}
	// The round-trip decodes clean and yields the same declaration.
	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("re-decode must be clean: %v", issues)
	}
	if m2.ACP == nil || m2.ACP.Endpoint != m.ACP.Endpoint || m2.ACP.Protocol != m.ACP.Protocol {
		t.Fatalf("round-trip changed the declaration: %+v vs %+v", m2.ACP, m.ACP)
	}
}

// --- env_policy: the environment-inheritance strategy (2026-12-22 decision) ----
//
// The additive acp.env_policy member pins the environment-inheritance
// strategy of the stdio connector child: "inherit" (the default; the child
// inherits the parent environment — the byte-identical behavior of an absent
// member) or "minimal" (the child receives ONLY PATH and HOME). The member is
// validated at decode time: only those two values decode, anything else is a
// decode_error (exit 2, fail-closed at decode), like every other member of
// the surface.

const acpEnvPolicyManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: true
  endpoint: "stdio:///usr/bin/connector"
  env_policy: minimal
`

func TestACPEnvPolicyDecode(t *testing.T) {
	// The two valid values decode verbatim.
	for _, v := range []string{"inherit", "minimal"} {
		m, issues := Parse([]byte(strings.Replace(acpEnvPolicyManifest, "minimal", v, 1)))
		if len(issues) != 0 {
			t.Fatalf("env_policy: %s must decode clean: %v", v, issues)
		}
		if m.ACP == nil || m.ACP.EnvPolicy != v {
			t.Fatalf("ACP.EnvPolicy = %q, want %q", m.ACP.EnvPolicy, v)
		}
	}
	// Absent member: the empty string (the inherit default is behavior, never
	// a materialized declaration — the declared-members-only convention).
	m, issues := Parse([]byte(strings.Replace(acpEnvPolicyManifest,
		"  env_policy: minimal\n", "", 1)))
	if len(issues) != 0 {
		t.Fatalf("absent env_policy must decode clean: %v", issues)
	}
	if m.ACP == nil || m.ACP.EnvPolicy != "" {
		t.Fatalf("ACP.EnvPolicy = %q, want \"\" (absent member)", m.ACP.EnvPolicy)
	}
	// A null member is absent, like every other member of the surface.
	m, issues = Parse([]byte(strings.Replace(acpEnvPolicyManifest,
		"  env_policy: minimal\n", "  env_policy: null\n", 1)))
	if len(issues) != 0 {
		t.Fatalf("null env_policy must decode clean: %v", issues)
	}
	if m.ACP == nil || m.ACP.EnvPolicy != "" {
		t.Fatalf("ACP.EnvPolicy = %q, want \"\" (null member is absent)", m.ACP.EnvPolicy)
	}
	// Any other value is a decode_error naming the allowed values — including
	// the empty string and a wrong-cased "MINIMAL" (the enum is exact).
	for _, bad := range []string{"bogus", "MINIMAL", "Inherit", `""`} {
		manifest := strings.Replace(acpEnvPolicyManifest, "  env_policy: minimal\n",
			"  env_policy: "+bad+"\n", 1)
		_, issues := Parse([]byte(manifest))
		if len(issues) != 1 {
			t.Fatalf("env_policy: %s: issues = %v, want exactly one decode_error", bad, issues)
		}
		iss := issues[0]
		if iss.Code != "decode_error" {
			t.Fatalf("env_policy: %s: code = %q, want decode_error", bad, iss.Code)
		}
		if iss.Field != "acp.env_policy" {
			t.Fatalf("env_policy: %s: field = %q, want acp.env_policy", bad, iss.Field)
		}
		if !strings.Contains(iss.Message, "must be one of") ||
			!strings.Contains(iss.Message, "inherit") ||
			!strings.Contains(iss.Message, "minimal") {
			t.Fatalf("env_policy: %s: message = %q, want it to name the allowed values", bad, iss.Message)
		}
	}
	// A non-string env_policy — the int 5 and the bool true (the verifier
	// probe) — is a decode_error saying "must be a string", like every other
	// member: the node tag is the authority, never a silent coercion.
	for _, bad := range []string{"5", "true"} {
		_, issues = Parse([]byte(strings.Replace(acpEnvPolicyManifest,
			"  env_policy: minimal\n", "  env_policy: "+bad+"\n", 1)))
		if len(issues) != 1 || issues[0].Code != "decode_error" {
			t.Fatalf("env_policy: %s: issues = %v, want exactly one decode_error", bad, issues)
		}
		if issues[0].Field != "acp.env_policy" {
			t.Fatalf("env_policy: %s: field = %q, want acp.env_policy", bad, issues[0].Field)
		}
		if !strings.Contains(issues[0].Message, "must be a string") {
			t.Fatalf("env_policy: %s: message = %q, want it to say \"must be a string\"", bad, issues[0].Message)
		}
	}
}

// TestACPEnvPolicyYAMLPlainScalarTrim: the YAML plain-scalar trim semantics
// of the member (the verifier probe, recorded in SPEC §10.16): an unquoted
// plain scalar trims its trailing whitespace, so `env_policy: minimal ` (a
// trailing space) still decodes to the valid value "minimal"; a quoted form
// preserves the space, so `env_policy: "minimal "` decodes to "minimal " —
// not one of the two values — and is refused as a decode_error naming the
// allowed values.
func TestACPEnvPolicyYAMLPlainScalarTrim(t *testing.T) {
	// Unquoted plain scalars: the trailing space trims to the valid value.
	for _, tc := range []struct{ raw, want string }{
		{"minimal ", "minimal"},
		{"inherit ", "inherit"},
	} {
		m, issues := Parse([]byte(strings.Replace(acpEnvPolicyManifest,
			"  env_policy: minimal\n", "  env_policy: "+tc.raw+"\n", 1)))
		if len(issues) != 0 {
			t.Fatalf("env_policy: %q must decode clean (the plain scalar trims): %v", tc.raw, issues)
		}
		if m.ACP == nil || m.ACP.EnvPolicy != tc.want {
			t.Fatalf("env_policy: %q decoded to %q, want %q", tc.raw, m.ACP.EnvPolicy, tc.want)
		}
	}
	// Quoted forms preserve the space: "minimal " is not a valid value.
	for _, raw := range []string{`"minimal "`, `'minimal '`, `"inherit "`} {
		_, issues := Parse([]byte(strings.Replace(acpEnvPolicyManifest,
			"  env_policy: minimal\n", "  env_policy: "+raw+"\n", 1)))
		if len(issues) != 1 || issues[0].Code != "decode_error" {
			t.Fatalf("env_policy: %s: issues = %v, want exactly one decode_error", raw, issues)
		}
		if issues[0].Field != "acp.env_policy" {
			t.Fatalf("env_policy: %s: field = %q, want acp.env_policy", raw, issues[0].Field)
		}
		if !strings.Contains(issues[0].Message, "must be one of") {
			t.Fatalf("env_policy: %s: message = %q, want it to name the allowed values", raw, issues[0].Message)
		}
	}
}

func TestACPEnvPolicyEncodeRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(acpEnvPolicyManifest))
	if len(issues) != 0 {
		t.Fatalf("acp manifest must decode clean: %v", issues)
	}
	first, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("encodes are not byte-identical:\nA: %s\nB: %s", first, second)
	}
	if !strings.Contains(string(first), "env_policy: minimal") {
		t.Fatalf("a declared env_policy must encode as declared:\n%s", first)
	}
	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("re-decode must be clean: %v", issues)
	}
	if m2.ACP == nil || m2.ACP.EnvPolicy != "minimal" {
		t.Fatalf("round-trip changed the declaration: %+v", m2.ACP)
	}
	// Preservation floor: a manifest without the member encodes without the
	// key (absent env_policy is byte-identical to before the member existed).
	m3, issues := Parse([]byte(strings.Replace(acpEnvPolicyManifest,
		"  env_policy: minimal\n", "", 1)))
	if len(issues) != 0 {
		t.Fatalf("acp manifest without env_policy must decode clean: %v", issues)
	}
	out3, err := Encode(m3)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out3), "env_policy") {
		t.Fatalf("a manifest without env_policy must encode without the key:\n%s", out3)
	}
}

// --- a declared enabled:false rides; an absent surface encodes without the key --

func TestACPEncodeAbsentAndFalseEnabled(t *testing.T) {
	// Absence floor: a manifest without the surface encodes without the key.
	m, issues := Parse([]byte(acpPlainManifest))
	if len(issues) != 0 {
		t.Fatalf("plain manifest must decode clean: %v", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "acp") {
		t.Fatalf("a manifest without acp must encode without the key:\n%s", out)
	}
	// A declared enabled:false rides as false (the pointer distinguishes
	// declared-false from absent).
	m2, issues := Parse([]byte(strings.Replace(acpManifest,
		"  enabled: true\n", "  enabled: false\n", 1)))
	if len(issues) != 0 {
		t.Fatalf("acp manifest must decode clean: %v", issues)
	}
	out2, err := Encode(m2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out2), "enabled: false") {
		t.Fatalf("a declared enabled:false must encode as false:\n%s", out2)
	}
}
