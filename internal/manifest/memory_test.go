package manifest

// The declarative memory protocol surface (T6 of odd/tasks/faust-harness-major.md,
// Spec S6): the additive top-level `memory` object — a user-configurable
// memory protocol pointer ({backend, endpoint?, scope?, ttl_seconds?}) that
// DECLARES how a memory protocol would be reached. These tests pin the decode
// contract:
//
//   - a manifest declaring the surface decodes clean, with every member;
//   - an absent memory decodes clean and yields nil (the preservation floor
//     at the decode layer);
//   - a memory surface without a backend is missing_field (strict decode,
//     exit 2 at every reader);
//   - an unknown member under memory is unknown_field (strict decode, exit 2
//     at every reader);
//   - a non-string backend/endpoint/scope or a non-integer ttl_seconds is
//     decode_error (exit 2 at every reader);
//   - idempotency: encode/decode round-trips are byte-stable, and a manifest
//     without the surface encodes without the key.
//
// The surface is config/knowledge, never an activation surface: jai_faust
// never reads or writes memory, never opens a socket, never starts anything
// (execution is a later unit), no grant, capability, fingerprint or spawn
// behavior is involved.

import (
	"strings"
	"testing"
)

const memoryManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
memory:
  backend: engram
  endpoint: "http://127.0.0.1:7331"
  scope: "project"
  ttl_seconds: 3600
`

const memoryPlainManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// --- decode: declared surface ----------------------------------------------

func TestMemoryDecodeDeclared(t *testing.T) {
	m, issues := Parse([]byte(memoryManifest))
	if len(issues) != 0 {
		t.Fatalf("memory manifest must decode clean: %v", issues)
	}
	if m.Memory == nil {
		t.Fatal("Memory = nil, want the declared surface")
	}
	if m.Memory.Backend != "engram" {
		t.Fatalf("Memory.Backend = %q, want \"engram\"", m.Memory.Backend)
	}
	if m.Memory.Endpoint != "http://127.0.0.1:7331" {
		t.Fatalf("Memory.Endpoint = %q", m.Memory.Endpoint)
	}
	if m.Memory.Scope != "project" {
		t.Fatalf("Memory.Scope = %q, want \"project\"", m.Memory.Scope)
	}
	if m.Memory.TTLSeconds == nil || *m.Memory.TTLSeconds != 3600 {
		t.Fatalf("Memory.TTLSeconds = %v, want pointer to 3600", m.Memory.TTLSeconds)
	}
}

// --- preservation floor: absent surface -------------------------------------

func TestMemoryAbsentDecodesClean(t *testing.T) {
	m, issues := Parse([]byte(memoryPlainManifest))
	if len(issues) != 0 {
		t.Fatalf("plain manifest must decode clean: %v", issues)
	}
	if m.Memory != nil {
		t.Fatalf("Memory = %+v, want nil (the key is absent, not empty)", m.Memory)
	}
}

// --- strict decode: missing backend -----------------------------------------

func TestMemoryMissingBackend(t *testing.T) {
	_, issues := Parse([]byte(strings.Replace(memoryManifest,
		"  backend: engram\n", "", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "missing_field" {
		t.Fatalf("code = %q, want missing_field", iss.Code)
	}
	if !strings.Contains(iss.Message, "backend") {
		t.Fatalf("message = %q, want it to name the backend member", iss.Message)
	}
}

// --- strict decode: unknown member under memory ---------------------------------

func TestMemoryUnknownMember(t *testing.T) {
	_, issues := Parse([]byte(strings.Replace(memoryManifest,
		"  scope: \"project\"\n", "  scope: \"project\"\n  bogus: yes\n", 1)))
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

func TestMemoryWrongTypedMembers(t *testing.T) {
	cases := []struct {
		name     string
		manifest string
	}{
		{"backend non-string", strings.Replace(memoryManifest,
			"  backend: engram\n", "  backend: 5\n", 1)},
		{"endpoint non-string", strings.Replace(memoryManifest,
			"  endpoint: \"http://127.0.0.1:7331\"\n", "  endpoint: 5\n", 1)},
		{"scope non-string", strings.Replace(memoryManifest,
			"  scope: \"project\"\n", "  scope: true\n", 1)},
		{"ttl_seconds non-integer", strings.Replace(memoryManifest,
			"  ttl_seconds: 3600\n", "  ttl_seconds: \"soon\"\n", 1)},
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

func TestMemoryEncodeRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(memoryManifest))
	if len(issues) != 0 {
		t.Fatalf("memory manifest must decode clean: %v", issues)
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
	if !strings.Contains(string(first), "memory:") {
		t.Fatalf("encoded manifest must carry the memory key:\n%s", first)
	}
	// The round-trip decodes clean and yields the same declaration.
	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("re-decode must be clean: %v", issues)
	}
	if m2.Memory == nil || m2.Memory.Backend != m.Memory.Backend ||
		m2.Memory.Endpoint != m.Memory.Endpoint || m2.Memory.Scope != m.Memory.Scope {
		t.Fatalf("round-trip changed the declaration: %+v vs %+v", m2.Memory, m.Memory)
	}
}

// --- a declared surface encodes; an absent surface encodes without the key ----

func TestMemoryEncodeAbsent(t *testing.T) {
	m, issues := Parse([]byte(memoryPlainManifest))
	if len(issues) != 0 {
		t.Fatalf("plain manifest must decode clean: %v", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "memory") {
		t.Fatalf("a manifest without memory must encode without the key:\n%s", out)
	}
}
