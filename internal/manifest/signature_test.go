package manifest

// registry_signature unit tests (T43/S11, W4). The signature is an optional
// top-level field: "sha256:<64 lowercase hex>", the hex being the SHA-256 of
// the canonical form of the manifest (file bytes with every top-level
// registry_signature line removed). These tests pin the contract: strict
// decode accepts the field, verification is fail-closed, absent field means
// zero behavior change, and Encode round-trips the field.

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

const sigDoc = `version: 1
name: signed
short: signed
purpose: A demo repository for jai_faust registry_signature tests.
path: .
`

// sigDocQuoted is the same manifest in non-canonical (quoted) YAML form:
// used to pin the documented byte-pinning limitation — re-encoding a
// non-canonical file normalizes the bytes, which invalidates a signature
// made over the original formatting.
const sigDocQuoted = `version: 1
name: signed
short: signed
purpose: A demo repository for jai_faust registry_signature tests.
path: "."
`

// testSig is the independent contract implementation used only to build
// fixtures: strip registry_signature lines, sha256, lowercase hex.
func testSig(doc string) string {
	var kept []string
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "registry_signature:") {
			continue
		}
		kept = append(kept, line)
	}
	sum := sha256.Sum256([]byte(strings.Join(kept, "\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func TestRegistrySignatureFieldDecodes(t *testing.T) {
	doc := sigDoc + "registry_signature: " + testSig(sigDoc) + "\n"
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("valid signed manifest must parse clean: %v", issues)
	}
	if m.RegistrySignature == "" {
		t.Fatal("registry_signature must decode into Manifest.RegistrySignature")
	}
}

func TestRegistrySignatureAbsentNoIssues(t *testing.T) {
	m, issues := Parse([]byte(sigDoc))
	if len(issues) != 0 {
		t.Fatalf("absent signature must not change decode: %v", issues)
	}
	if m.RegistrySignature != "" {
		t.Fatal("absent signature must decode empty")
	}
}

func TestRegistrySignatureTamperedFailsClosed(t *testing.T) {
	// Sign sigDoc, then tamper with the content: mismatch.
	doc := sigDoc + "registry_signature: " + testSig(sigDoc) + "\n"
	tampered := strings.Replace(doc, "purpose: A demo repository for jai_faust registry_signature tests.",
		"purpose: Tampered.", 1)
	m, issues := Parse([]byte(tampered))
	if m == nil {
		t.Fatal("Parse returned nil manifest")
	}
	var found *Issue
	for i := range issues {
		if issues[i].Code == "registry_signature_mismatch" {
			found = &issues[i]
		}
	}
	if found == nil {
		t.Fatalf("tampered manifest must report registry_signature_mismatch: %v", issues)
	}
	if found.Field != "registry_signature" {
		t.Fatalf("issue field = %q, want registry_signature", found.Field)
	}
}

func TestRegistrySignatureMalformedFormat(t *testing.T) {
	for _, bad := range []string{
		"sha256:nope",
		"sha256:" + strings.Repeat("AB", 32), // uppercase hex is not the contract
		"md5:" + strings.Repeat("0", 32),
		"",
	} {
		doc := sigDoc + "registry_signature: " + bad + "\n"
		_, issues := Parse([]byte(doc))
		if bad == "" {
			// An empty value decodes as absent: no issue, no behavior change.
			if len(issues) != 0 {
				t.Fatalf("empty signature value must be treated as absent: %v", issues)
			}
			continue
		}
		var found bool
		for _, iss := range issues {
			if iss.Code == "registry_signature_invalid" {
				found = true
			}
		}
		if !found {
			t.Fatalf("malformed signature %q must report registry_signature_invalid: %v", bad, issues)
		}
	}
}

func TestRegistrySignatureCanonicalization(t *testing.T) {
	// The canonical form is the file bytes minus the top-level signature
	// line: the digest of a signed file equals the digest of the same file
	// without the line, and the signature line itself never enters the hash.
	doc := sigDoc + "registry_signature: " + testSig(sigDoc) + "\n"
	withLine := RegistrySignatureDigest([]byte(doc))
	withoutLine := RegistrySignatureDigest([]byte(sigDoc))
	if withLine != withoutLine {
		t.Fatalf("signature line must not enter the hash:\n%s\n%s", withLine, withoutLine)
	}
	if withLine != testSig(sigDoc) {
		t.Fatalf("digest %q does not match the independently computed %q", withLine, testSig(sigDoc))
	}
	// Nested keys named like the prefix must never be stripped: indentation
	// anchors the contract at column 0.
	nested := sigDoc + "context:\n  docs:\n    - registry_signature: not-a-key\n"
	if string(RegistryCanonicalBytes([]byte(nested))) != nested {
		t.Fatal("indented registry_signature-like line must be kept")
	}
}

func TestRegistrySignatureRoundTripEncode(t *testing.T) {
	// Canonical-form manifest (the form jai_faust itself writes): Encode is
	// idempotent, so a signature made over the file survives tool rewrites.
	doc := sigDoc + "registry_signature: " + testSig(sigDoc) + "\n"
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("parse: %v", issues)
	}
	encoded, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if string(encoded) != doc {
		t.Fatalf("canonical-form re-encode must be byte-identical:\n%q\n%q", encoded, doc)
	}
	if !strings.Contains(string(encoded), "registry_signature: ") {
		t.Fatalf("Encode must preserve the signature field: %q", encoded)
	}
	// Re-parse of the re-encoded file verifies clean (round trip stable).
	_, issues2 := Parse(encoded)
	if len(issues2) != 0 {
		t.Fatalf("re-encoded signed manifest must verify clean: %v\n%s", issues2, encoded)
	}
}

func TestRegistrySignatureReformatInvalidates(t *testing.T) {
	// Documented limitation of byte-pinning: a signature made over a
	// non-canonical file stops matching once the bytes are normalized
	// (yaml.v3 drops the quotes around "."). Fail-closed, as designed.
	doc := sigDocQuoted + "registry_signature: " + testSig(sigDocQuoted) + "\n"
	m, issues := Parse([]byte(doc))
	if len(issues) != 0 {
		t.Fatalf("quoted-form signed manifest must parse clean: %v", issues)
	}
	encoded, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	_, issues2 := Parse(encoded)
	var found bool
	for _, iss := range issues2 {
		if iss.Code == "registry_signature_mismatch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("reformatting a signed non-canonical file must fail closed: %v", issues2)
	}
}
