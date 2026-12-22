package manifest

// Tests for the additive guard.mode member (faust-open-loops T3/S3): the
// optional top-level guard section {mode} with the two documented values
// enforce (the default, byte-identical to absent) and observe. The member
// follows the established additive recipe (audit.policy): absent decodes and
// encodes byte-identically to a manifest without the section; an unknown
// mode value is invalid_enum (exit 2 at every manifest reader, fail-closed
// at decode); an unknown member under guard is unknown_field (strict decode).

import (
	"strings"
	"testing"
)

const guardModeManifestBase = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

const guardModeObserveManifest = guardModeManifestBase + `guard:
  mode: observe
`

const guardModeEnforceManifest = guardModeManifestBase + `guard:
  mode: enforce
`

// ---- absent is the default and encodes byte-identically ---------------------

func TestGuardAbsentDecodesCleanAndDefaultsToEnforce(t *testing.T) {
	m, issues := Parse([]byte(guardModeManifestBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Guard != nil {
		t.Fatalf("Guard = %v, want nil when the section is absent", m.Guard)
	}
	if got := m.Guard.ModeOrDefault(); got != GuardModeEnforce {
		t.Fatalf("ModeOrDefault = %q, want enforce (the default)", got)
	}
}

func TestGuardAbsentEncodesByteIdentical(t *testing.T) {
	// A manifest without the guard section encodes exactly as before the
	// member existed: no guard key anywhere on the wire.
	m, issues := Parse([]byte(guardModeManifestBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if strings.Contains(string(got), "guard") {
		t.Fatalf("a manifest without the guard section must not encode a guard key: %q", got)
	}
	// Round-trip: the encoded bytes decode back to an equal manifest.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	if m2.Guard != nil {
		t.Fatalf("re-parsed Guard = %v, want nil", m2.Guard)
	}
}

// ---- declared values decode, validate and encode -----------------------------

func TestGuardModeObserveDecodesAndEncodes(t *testing.T) {
	m, issues := Parse([]byte(guardModeObserveManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Guard == nil || m.Guard.Mode != "observe" {
		t.Fatalf("Guard = %v, want {mode: observe}", m.Guard)
	}
	if got := m.Guard.ModeOrDefault(); got != GuardModeObserve {
		t.Fatalf("ModeOrDefault = %q, want observe", got)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(got), "guard:\n  mode: observe\n") {
		t.Fatalf("encoded manifest must carry the guard section: %q", got)
	}
	// Round-trip stable.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	if m2.Guard == nil || m2.Guard.Mode != "observe" {
		t.Fatalf("re-parsed Guard = %v, want {mode: observe}", m2.Guard)
	}
}

func TestGuardModeEnforceDecodesExplicitly(t *testing.T) {
	m, issues := Parse([]byte(guardModeEnforceManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Guard == nil || m.Guard.Mode != "enforce" {
		t.Fatalf("Guard = %v, want {mode: enforce}", m.Guard)
	}
	if got := m.Guard.ModeOrDefault(); got != GuardModeEnforce {
		t.Fatalf("ModeOrDefault = %q, want enforce", got)
	}
}

func TestGuardEmptySectionDecodesClean(t *testing.T) {
	// `guard:` with no members is a valid empty section: the mode defaults
	// to enforce and the section encodes back as an empty mapping.
	m, issues := Parse([]byte(guardModeManifestBase + "guard: {}\n"))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Guard == nil {
		t.Fatalf("Guard = nil, want an empty non-nil section for `guard: {}`")
	}
	if got := m.Guard.ModeOrDefault(); got != GuardModeEnforce {
		t.Fatalf("ModeOrDefault = %q, want enforce", got)
	}
}

// ---- fail-closed at decode: unknown values and unknown members ---------------

func TestGuardModeUnknownValueIsInvalidEnum(t *testing.T) {
	m, issues := Parse([]byte(strings.Replace(guardModeObserveManifest, "observe", "observe-only", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "invalid_enum" {
		t.Fatalf("code = %q, want invalid_enum", iss.Code)
	}
	if iss.Field != "guard.mode" {
		t.Fatalf("field = %q, want guard.mode", iss.Field)
	}
	if !strings.Contains(iss.Message, "enforce") || !strings.Contains(iss.Message, "observe") {
		t.Fatalf("message must name the documented values: %q", iss.Message)
	}
	// The partial result is still usable: the mode is kept as declared so
	// every reader reports the same violation.
	if m.Guard == nil || m.Guard.Mode != "observe-only" {
		t.Fatalf("Guard = %v, want the declared value kept for reporting", m.Guard)
	}
}

func TestGuardUnknownMemberIsUnknownField(t *testing.T) {
	m, issues := Parse([]byte(guardModeObserveManifest + "  extra: 1\n"))
	if len(issues) == 0 {
		t.Fatalf("an unknown member under guard must be rejected (strict decode)")
	}
	_ = m
	found := false
	for _, iss := range issues {
		if iss.Code == "unknown_field" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %v, want an unknown_field for the unknown member", issues)
	}
}

// ---- the code-owned order slice ------------------------------------------------

func TestGuardModeOrderIsTheDocumentedSet(t *testing.T) {
	if len(GuardModeOrder) != 2 ||
		GuardModeOrder[0] != GuardModeEnforce ||
		GuardModeOrder[1] != GuardModeObserve {
		t.Fatalf("GuardModeOrder = %v, want [enforce observe]", GuardModeOrder)
	}
}
