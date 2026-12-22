package manifest

// Agent profile unit tests (U4 of odd/tasks/faust-next-units.md, S3 of
// odd/tasks/faust-backlog-sweep.md): strict decode of the optional top-level
// `agent_profile` object — restrict-only by construction (the profile has no
// allow members: it can only ADD restrictions), additive, and byte-identical
// when absent. A profile NEVER grants (invariants 6-7): no capability, no
// fingerprint, no lockfile entry, no grant interaction, no spawn, no
// activation — it is declarative knowledge the harness loads and composes as
// ADDITIONAL restrictions on top of the manifest's own boundaries.
//
// These tests pin the decode contract:
//   - a valid profile decodes with no issues (deny_paths, deny_commands,
//     deny_classes, why);
//   - an unknown member is unknown_field naming the member;
//   - a non-mapping agent_profile, a non-list deny_paths/deny_commands/
//     deny_classes, a non-string list entry and a non-string why are
//     decode_error;
//   - an unknown deny_classes id is unknown_class — the existing class
//     validation is reused, the profile can use a class, never invent one;
//   - a null or absent node yields a nil *AgentProfile; an empty mapping
//     yields a non-nil profile with no members and no issues;
//   - the encode preservation floor: a manifest without the surface encodes
//     byte-identically to what it encoded before (the key is absent, not
//     empty), and a manifest with it encodes the surface in the canonical
//     position (after budgets, before registry_signature) with a stable
//     round trip.

import (
	"strings"
	"testing"
)

const agentProfileTestManifest = `version: 1
name: demo
short: demo
purpose: demo repo
path: "."
agent_profile:
  deny_paths:
    - "ops/prod/**"
  deny_commands:
    - "kubectl apply"
  deny_classes:
    - git_hooks
  why: extra restrictions this repo's agents must respect
`

// ---- strict decode ------------------------------------------------------------

func TestAgentProfileParseStrict(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	m, issues := Parse([]byte(agentProfileTestManifest))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	if m.AgentProfile == nil {
		t.Fatal("AgentProfile must decode")
	}
	ap := m.AgentProfile
	if len(ap.DenyPaths) != 1 || ap.DenyPaths[0] != "ops/prod/**" {
		t.Fatalf("deny_paths wrong: %v", ap.DenyPaths)
	}
	if len(ap.DenyCommands) != 1 || ap.DenyCommands[0] != "kubectl apply" {
		t.Fatalf("deny_commands wrong: %v", ap.DenyCommands)
	}
	if len(ap.DenyClasses) != 1 || ap.DenyClasses[0] != "git_hooks" {
		t.Fatalf("deny_classes wrong: %v", ap.DenyClasses)
	}
	if ap.Why != "extra restrictions this repo's agents must respect" {
		t.Fatalf("why wrong: %q", ap.Why)
	}

	cases := []struct {
		name      string
		yaml      string
		wantCode  string
		wantField string
	}{
		{
			"unknown member under agent_profile",
			strings.Replace(agentProfileTestManifest,
				"  why: extra restrictions this repo's agents must respect\n",
				"  why: extra restrictions this repo's agents must respect\n  bogus: x\n", 1),
			"unknown_field", "agent_profile.bogus",
		},
		{
			"agent_profile is not a mapping",
			strings.Replace(agentProfileTestManifest,
				"agent_profile:\n  deny_paths:\n    - \"ops/prod/**\"\n  deny_commands:\n    - \"kubectl apply\"\n  deny_classes:\n    - git_hooks\n  why: extra restrictions this repo's agents must respect\n",
				"agent_profile: [a, b]\n", 1),
			"decode_error", "agent_profile",
		},
		{
			"deny_paths is not a list",
			strings.Replace(agentProfileTestManifest,
				"  deny_paths:\n    - \"ops/prod/**\"\n",
				"  deny_paths: \"ops/prod/**\"\n", 1),
			"decode_error", "agent_profile.deny_paths",
		},
		{
			"deny_paths entry is not a string",
			strings.Replace(agentProfileTestManifest,
				"    - \"ops/prod/**\"\n",
				"    - 42\n", 1),
			"decode_error", "agent_profile.deny_paths[0]",
		},
		{
			"deny_commands is not a list",
			strings.Replace(agentProfileTestManifest,
				"  deny_commands:\n    - \"kubectl apply\"\n",
				"  deny_commands: \"kubectl apply\"\n", 1),
			"decode_error", "agent_profile.deny_commands",
		},
		{
			"deny_classes is not a list",
			strings.Replace(agentProfileTestManifest,
				"  deny_classes:\n    - git_hooks\n",
				"  deny_classes: git_hooks\n", 1),
			"decode_error", "agent_profile.deny_classes",
		},
		{
			"deny_classes entry is not a string",
			strings.Replace(agentProfileTestManifest,
				"    - git_hooks\n",
				"    - 42\n", 1),
			"decode_error", "agent_profile.deny_classes[0]",
		},
		{
			"unknown deny_classes id reuses the existing class validation",
			strings.Replace(agentProfileTestManifest,
				"    - git_hooks\n",
				"    - not_a_class\n", 1),
			"unknown_class", "agent_profile.deny_classes[0]",
		},
		{
			"why is not a string",
			strings.Replace(agentProfileTestManifest,
				"  why: extra restrictions this repo's agents must respect\n",
				"  why: 42\n", 1),
			"decode_error", "agent_profile.why",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.yaml))
			if len(issues) == 0 {
				t.Fatalf("expected an issue (%s), got none", tc.wantCode)
			}
			var found bool
			for _, iss := range issues {
				if iss.Code == tc.wantCode && iss.Field == tc.wantField {
					found = true
				}
			}
			if !found {
				t.Fatalf("want %s at %q, issues: %v", tc.wantCode, tc.wantField, issues)
			}
		})
	}
}

// ---- null, absent and empty ---------------------------------------------------

func TestAgentProfileNullAndAbsentYieldNil(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	// Absent: the key is not declared at all.
	m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: demo repo\npath: \".\"\n"))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	if m.AgentProfile != nil {
		t.Fatalf("an absent agent_profile must yield nil, got %+v", m.AgentProfile)
	}

	// Null: the key is declared as null — a null member is absent.
	m, issues = Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: demo repo\npath: \".\"\nagent_profile:\n"))
	if len(issues) != 0 {
		t.Fatalf("Parse issues on null agent_profile: %v", issues)
	}
	if m.AgentProfile != nil {
		t.Fatalf("a null agent_profile must yield nil, got %+v", m.AgentProfile)
	}
}

func TestAgentProfileEmptyMappingDecodesWithNoIssues(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	// An empty mapping declares no member: a non-nil profile with no members
	// and no issues. The faces drop it (the key is never empty), but the
	// decode stays honest about what the document declared.
	m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: demo repo\npath: \".\"\nagent_profile: {}\n"))
	if len(issues) != 0 {
		t.Fatalf("Parse issues on empty agent_profile: %v", issues)
	}
	if m.AgentProfile == nil {
		t.Fatal("an empty agent_profile mapping must decode to a non-nil profile")
	}
	ap := m.AgentProfile
	if len(ap.DenyPaths) != 0 || len(ap.DenyCommands) != 0 || len(ap.DenyClasses) != 0 || ap.Why != "" {
		t.Fatalf("an empty agent_profile must carry no members: %+v", ap)
	}
}

// ---- encode preservation floor and canonical position --------------------------

func TestAgentProfileEncodeAbsentByteIdentical(t *testing.T) {
	// The preservation floor: a manifest without the surface encodes
	// byte-identically to what it encoded before the surface existed — the
	// key is absent, not empty.
	m := &Manifest{Version: 1, Name: "demo", Short: "demo", Purpose: "demo repo", Path: "."}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: demo repo\npath: .\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want %q (no agent_profile key)", got, want)
	}
	if strings.Contains(string(got), "agent_profile") {
		t.Fatalf("agent_profile key must be absent when undeclared: %q", got)
	}
}

func TestAgentProfileEncodeCanonicalPositionAndRoundTrip(t *testing.T) {
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())

	// A manifest with budgets and agent_profile: the surface encodes after
	// budgets and before registry_signature (the canonical position), and the
	// round trip is byte-stable.
	src := agentProfileTestManifest + "budgets:\n  max_tokens: 1000\n"
	m, issues := Parse([]byte(src))
	if len(issues) != 0 {
		t.Fatalf("Parse issues: %v", issues)
	}
	first, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	s := string(first)
	if !strings.Contains(s, "agent_profile:") {
		t.Fatalf("encoded manifest must carry the agent_profile surface:\n%s", s)
	}
	bIdx := strings.Index(s, "budgets:")
	apIdx := strings.Index(s, "agent_profile:")
	if bIdx < 0 || apIdx < 0 || apIdx < bIdx {
		t.Fatalf("agent_profile must encode after budgets (canonical position):\n%s", s)
	}
	if !strings.Contains(s, "deny_paths:") || !strings.Contains(s, "deny_classes:") || !strings.Contains(s, "why:") {
		t.Fatalf("encoded surface must carry the declared members:\n%s", s)
	}

	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("round-trip Parse issues: %v\nencoded:\n%s", issues, first)
	}
	second, err := Encode(m2)
	if err != nil {
		t.Fatalf("re-Encode: %v", err)
	}
	if string(second) != s {
		t.Fatalf("round-trip not byte-stable:\n%s\n---\n%s", s, second)
	}
	if m2.AgentProfile == nil || len(m2.AgentProfile.DenyPaths) != 1 ||
		len(m2.AgentProfile.DenyCommands) != 1 || len(m2.AgentProfile.DenyClasses) != 1 ||
		m2.AgentProfile.Why == "" {
		t.Fatalf("round trip lost the profile: %+v", m2.AgentProfile)
	}
}
