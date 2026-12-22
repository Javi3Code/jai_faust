package manifest

// Tests for the additive audit.policy member (audit priority 3): the
// optional top-level audit section {policy} with the two documented values
// fail_open (the default, byte-identical to absent) and fail_closed. The
// member follows the established additive recipe: absent decodes and encodes
// byte-identically to a manifest without the section; an unknown policy value
// is invalid_enum (exit 2 at every manifest reader, fail-closed at decode);
// an unknown member under audit is unknown_field (strict decode).

import (
	"strings"
	"testing"
)

const auditPolicyManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
audit:
  policy: fail_closed
`

// ---- absent is the default and encodes byte-identically ---------------------

func TestAuditAbsentDecodesCleanAndDefaultsToFailOpen(t *testing.T) {
	m, issues := Parse([]byte(auditTestManifestBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Audit != nil {
		t.Fatalf("Audit = %v, want nil when the section is absent", m.Audit)
	}
	if got := m.Audit.PolicyOrDefault(); got != AuditPolicyFailOpen {
		t.Fatalf("PolicyOrDefault = %q, want fail_open (the default)", got)
	}
}

func TestAuditAbsentEncodesByteIdentical(t *testing.T) {
	// A manifest without the audit section encodes exactly as before the
	// member existed: no audit key anywhere on the wire.
	m, issues := Parse([]byte(auditTestManifestBase))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if strings.Contains(string(got), "audit") {
		t.Fatalf("a manifest without the audit section must not encode an audit key: %q", got)
	}
	// Round-trip: the encoded bytes decode back to an equal manifest.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	if m2.Audit != nil {
		t.Fatalf("re-parsed Audit = %v, want nil", m2.Audit)
	}
}

// ---- declared values decode, validate and encode -----------------------------

func TestAuditPolicyFailClosedDecodesAndEncodes(t *testing.T) {
	m, issues := Parse([]byte(auditPolicyManifest))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Audit == nil || m.Audit.Policy != "fail_closed" {
		t.Fatalf("Audit = %v, want {policy: fail_closed}", m.Audit)
	}
	if got := m.Audit.PolicyOrDefault(); got != AuditPolicyFailClosed {
		t.Fatalf("PolicyOrDefault = %q, want fail_closed", got)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(got), "audit:\n  policy: fail_closed\n") {
		t.Fatalf("encoded manifest must carry the audit section: %q", got)
	}
	// Round-trip stable.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("re-parse issues = %v, want none", issues)
	}
	if m2.Audit == nil || m2.Audit.Policy != "fail_closed" {
		t.Fatalf("re-parsed Audit = %v, want {policy: fail_closed}", m2.Audit)
	}
}

func TestAuditPolicyFailOpenDecodesExplicitly(t *testing.T) {
	m, issues := Parse([]byte(strings.Replace(auditPolicyManifest, "fail_closed", "fail_open", 1)))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Audit == nil || m.Audit.Policy != "fail_open" {
		t.Fatalf("Audit = %v, want {policy: fail_open}", m.Audit)
	}
}

func TestAuditEmptySectionDecodesClean(t *testing.T) {
	// `audit:` with no members is a valid empty section: the policy defaults
	// to fail_open and the section encodes back as an empty mapping.
	m, issues := Parse([]byte(auditTestManifestBase + "audit: {}\n"))
	if len(issues) != 0 {
		t.Fatalf("issues = %v, want none", issues)
	}
	if m.Audit == nil {
		t.Fatalf("Audit = nil, want an empty non-nil section for `audit: {}`")
	}
	if got := m.Audit.PolicyOrDefault(); got != AuditPolicyFailOpen {
		t.Fatalf("PolicyOrDefault = %q, want fail_open", got)
	}
}

// ---- fail-closed at decode: unknown values and unknown members ---------------

func TestAuditPolicyUnknownValueIsInvalidEnum(t *testing.T) {
	m, issues := Parse([]byte(strings.Replace(auditPolicyManifest, "fail_closed", "fail-open", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "invalid_enum" {
		t.Fatalf("code = %q, want invalid_enum", iss.Code)
	}
	if iss.Field != "audit.policy" {
		t.Fatalf("field = %q, want audit.policy", iss.Field)
	}
	if !strings.Contains(iss.Message, "fail_open") || !strings.Contains(iss.Message, "fail_closed") {
		t.Fatalf("message must name the documented values: %q", iss.Message)
	}
	// The partial result is still usable: the policy is kept as declared so
	// every reader reports the same violation.
	if m.Audit == nil || m.Audit.Policy != "fail-open" {
		t.Fatalf("Audit = %v, want the declared value kept for reporting", m.Audit)
	}
}

func TestAuditUnknownMemberIsUnknownField(t *testing.T) {
	m, issues := Parse([]byte(auditPolicyManifest + "  extra: 1\n"))
	if len(issues) == 0 {
		t.Fatalf("an unknown member under audit must be rejected (strict decode)")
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

func TestAuditPolicyOrderIsTheDocumentedSet(t *testing.T) {
	if len(AuditPolicyOrder) != 2 ||
		AuditPolicyOrder[0] != AuditPolicyFailOpen ||
		AuditPolicyOrder[1] != AuditPolicyFailClosed {
		t.Fatalf("AuditPolicyOrder = %v, want [fail_open fail_closed]", AuditPolicyOrder)
	}
}

// auditTestManifestBase is the minimal valid manifest the audit tests build on.
const auditTestManifestBase = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`
