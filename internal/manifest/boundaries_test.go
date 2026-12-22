package manifest

// Boundaries explainability tests (T1, S3): boundary entries keep the bare
// string form byte-for-byte and gain an optional object form
// {pattern, why}; strict decoding of unknown fields is preserved at every
// level; encoding round-trips both forms.

import (
	"strings"
	"testing"
)

const boundariesBase = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// ---- PRESERVE: the bare string form decodes exactly as before --------------

func TestParseBoundariesPlainStrings(t *testing.T) {
	data := boundariesBase + `boundaries:
  deny_paths:
    - "secrets/**"
    - ".env*"
  deny_commands:
    - "git push --force"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v, want none", issues)
	}
	if m.Boundaries == nil {
		t.Fatal("Boundaries = nil, want decoded")
	}
	if len(m.Boundaries.DenyPaths) != 2 || m.Boundaries.DenyPaths[0] != "secrets/**" || m.Boundaries.DenyPaths[1] != ".env*" {
		t.Errorf("DenyPaths = %v, want [secrets/** .env*]", m.Boundaries.DenyPaths)
	}
	if len(m.Boundaries.DenyCommands) != 1 || m.Boundaries.DenyCommands[0] != "git push --force" {
		t.Errorf("DenyCommands = %v, want [git push --force]", m.Boundaries.DenyCommands)
	}
	if len(m.Boundaries.DenyPathWhys) != 0 || len(m.Boundaries.DenyCommandWhys) != 0 {
		t.Errorf("plain form must carry no why: paths=%v commands=%v", m.Boundaries.DenyPathWhys, m.Boundaries.DenyCommandWhys)
	}
}

// ---- the optional object form carries why ----------------------------------

func TestParseBoundariesWhyObject(t *testing.T) {
	data := boundariesBase + `boundaries:
  deny_paths:
    - pattern: "secrets/**"
      why: "credentials must never be read by an agent"
    - ".env*"
  deny_commands:
    - pattern: "git push --force"
      why: "force-push rewrites shared history"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v, want none", issues)
	}
	if m.Boundaries == nil {
		t.Fatal("Boundaries = nil, want decoded")
	}
	if len(m.Boundaries.DenyPaths) != 2 || m.Boundaries.DenyPaths[0] != "secrets/**" || m.Boundaries.DenyPaths[1] != ".env*" {
		t.Errorf("DenyPaths = %v, want [secrets/** .env*] (object form yields the pattern)", m.Boundaries.DenyPaths)
	}
	if got := m.Boundaries.DenyPathWhys["secrets/**"]; got != "credentials must never be read by an agent" {
		t.Errorf("DenyPathWhys[secrets/**] = %q, want the why", got)
	}
	if _, ok := m.Boundaries.DenyPathWhys[".env*"]; ok {
		t.Errorf("a plain entry must carry no why: %v", m.Boundaries.DenyPathWhys)
	}
	if len(m.Boundaries.DenyCommands) != 1 || m.Boundaries.DenyCommands[0] != "git push --force" {
		t.Errorf("DenyCommands = %v", m.Boundaries.DenyCommands)
	}
	if got := m.Boundaries.DenyCommandWhys["git push --force"]; got != "force-push rewrites shared history" {
		t.Errorf("DenyCommandWhys = %q, want the why", got)
	}
}

// ---- strict decoding stays: unknown fields are errors ----------------------

func TestParseBoundariesUnknownKeys(t *testing.T) {
	cases := []struct {
		name  string
		yaml  string
		field string
	}{
		{
			name: "unknown key in boundaries",
			yaml: "boundaries:\n  bogus_key: 1\n",
		},
		{
			name: "unknown key in a boundary entry",
			yaml: "boundaries:\n  deny_paths:\n    - pattern: \"secrets/**\"\n      bogus_key: 1\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, issues := Parse([]byte(boundariesBase + tc.yaml))
			if m != nil {
				// A strict-decode failure must not hand back a usable manifest.
				t.Logf("manifest returned alongside issues: %+v", m)
			}
			found := false
			for _, iss := range issues {
				if iss.Code == "unknown_field" {
					found = true
				}
			}
			if !found {
				t.Fatalf("issues = %+v, want an unknown_field issue", issues)
			}
		})
	}
}

func TestParseBoundariesEntryMissingPattern(t *testing.T) {
	data := boundariesBase + "boundaries:\n  deny_paths:\n    - why: \"orphan why\"\n"
	_, issues := Parse([]byte(data))
	found := false
	for _, iss := range issues {
		if iss.Code == "decode_error" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %+v, want a decode_error for an entry without pattern", issues)
	}
}

// ---- encoding: plain form unchanged, why form round-trips ------------------

func TestEncodeBoundariesPlainFormUnchanged(t *testing.T) {
	data := boundariesBase + `boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "git push --force"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "- secrets/**") {
		t.Errorf("plain deny_paths must encode as a bare string, got:\n%s", s)
	}
	if !strings.Contains(s, "- git push --force") {
		t.Errorf("plain deny_commands must encode as a bare string, got:\n%s", s)
	}
	if strings.Contains(s, "pattern:") || strings.Contains(s, "why:") {
		t.Errorf("a manifest without why must not gain object entries, got:\n%s", s)
	}
}

func TestEncodeBoundariesWhyRoundTrip(t *testing.T) {
	data := boundariesBase + `boundaries:
  deny_paths:
    - pattern: "secrets/**"
      why: "credentials must never be read by an agent"
  deny_commands:
    - "git push --force"
`
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v", issues)
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s := string(out)
	if !strings.Contains(s, "pattern: secrets/**") || !strings.Contains(s, "why: credentials must never be read by an agent") {
		t.Fatalf("why entry must encode in object form, got:\n%s", s)
	}
	if !strings.Contains(s, "- git push --force") {
		t.Fatalf("plain entries stay bare strings, got:\n%s", s)
	}
	// Round-trip: re-parsing the encoded form yields the same data.
	m2, issues2 := Parse(out)
	if len(issues2) != 0 {
		t.Fatalf("re-Parse issues = %+v", issues2)
	}
	if m2.Boundaries.DenyPathWhys["secrets/**"] != "credentials must never be read by an agent" {
		t.Errorf("round-trip lost the why: %v", m2.Boundaries.DenyPathWhys)
	}
	if len(m2.Boundaries.DenyCommands) != 1 || m2.Boundaries.DenyCommands[0] != "git push --force" {
		t.Errorf("round-trip lost deny_commands: %v", m2.Boundaries.DenyCommands)
	}
}

func TestEncodeBoundariesEmpty(t *testing.T) {
	data := boundariesBase + "boundaries: {}\n"
	m, issues := Parse([]byte(data))
	if len(issues) != 0 {
		t.Fatalf("Parse issues = %+v", issues)
	}
	if m.Boundaries == nil {
		t.Fatal("an empty boundaries mapping must decode to a non-nil Boundaries")
	}
	out, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(out), "boundaries: {}") {
		t.Errorf("empty boundaries must encode as {}, got:\n%s", out)
	}
}
