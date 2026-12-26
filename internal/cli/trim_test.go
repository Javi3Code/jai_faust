package cli

// faust-v2.0.0 Q6 (gap 7) hot-path trim pins: the performance trims are
// behavior-neutral by decision, so these tests pin the exact bytes of the
// surfaces a trim may touch — the composed YAML face (`show --composed-yaml`)
// and the composition fingerprint (`show --json` data.composition) — on a
// composition fixture. A trim that reuses, carries or reorders the canonical
// encoding must keep every pin below green: the emitted document stays the
// canonical encoding of the composed manifest, the fingerprint stays the
// sha256 of exactly those bytes, and both faces stay deterministic.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

// TestTrimPinComposedYAMLBytes pins the `show --composed-yaml` face against
// the composition fingerprint on a composition.refs fixture:
//
//  1. the emitted bytes ARE the canonical encoding of the composed document
//     (the document is a fixed point of manifest.Encode — a trim that
//     re-encodes or reorders must reproduce these exact bytes);
//  2. sha256 of the emitted bytes equals the fingerprint the composition face
//     carries (the fingerprint identifies exactly this document — a trim that
//     reuses one encoding for both faces must keep them equal);
//  3. both faces are deterministic: repeat runs are byte-identical.
func TestTrimPinComposedYAMLBytes(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)

	// The composition face's fingerprint (the composed document's identity).
	code, jsonOut := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("show --json: exit = %d, want 0\n%s", code, jsonOut)
	}
	var doc struct {
		Data struct {
			Composition *struct {
				Fingerprint string `json:"fingerprint"`
			} `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &doc); err != nil {
		t.Fatalf("show --json: stdout is not one JSON document: %v\n%s", err, jsonOut)
	}
	if doc.Data.Composition == nil || doc.Data.Composition.Fingerprint == "" {
		t.Fatalf("data.composition.fingerprint missing: %s", jsonOut)
	}
	wantFP := doc.Data.Composition.Fingerprint

	// Pin 3 (determinism, JSON face): a second run is byte-identical.
	_, jsonOut2 := runCLI(t, "show", "--json", repo)
	if jsonOut != jsonOut2 {
		t.Fatalf("show --json not byte-identical on repeat:\n%q\n%q", jsonOut, jsonOut2)
	}

	// The composed YAML face.
	code, yamlOut := runCLI(t, "show", "--composed-yaml", repo)
	if code != 0 {
		t.Fatalf("show --composed-yaml: exit = %d, want 0\n%s", code, yamlOut)
	}

	// Pin 1: the emitted document is a fixed point of the canonical encoding —
	// re-parsing and re-encoding reproduces the exact emitted bytes.
	m, issues := manifest.Parse([]byte(yamlOut))
	if len(issues) > 0 {
		t.Fatalf("re-emitted YAML does not parse: %v\n%s", issues, yamlOut)
	}
	reEncoded, err := manifest.Encode(m)
	if err != nil {
		t.Fatalf("manifest.Encode: %v", err)
	}
	if string(reEncoded) != yamlOut {
		t.Fatalf("show --composed-yaml is not the canonical encoding fixed point:\n got: %q\nwant: %q", yamlOut, string(reEncoded))
	}

	// Pin 2: the fingerprint identifies exactly these bytes.
	sum := sha256.Sum256([]byte(yamlOut))
	gotFP := "sha256:" + hex.EncodeToString(sum[:])
	if gotFP != wantFP {
		t.Fatalf("fingerprint does not identify the composed YAML bytes:\n  yaml sha256: %s\n  face fingerprint: %s", gotFP, wantFP)
	}

	// Pin 3 (determinism, YAML face): a second run is byte-identical.
	_, yamlOut2 := runCLI(t, "show", "--composed-yaml", repo)
	if yamlOut != yamlOut2 {
		t.Fatalf("show --composed-yaml not byte-identical on repeat:\n%q\n%q", yamlOut, yamlOut2)
	}

	// The emitted document carries the composed config (nearest wins) and not
	// the composition member (consumed by the resolution) — the same composed
	// document the fingerprint covers.
	if m.Name != "composed-repo" {
		t.Fatalf("re-emitted name = %q, want composed-repo (nearest wins)", m.Name)
	}
	if _, ok := m.Commands["build"]; !ok {
		t.Fatalf("re-emitted commands = %v, want the ref's build (inherited)", m.Commands)
	}
	if m.Composition != nil {
		t.Fatalf("re-emitted Composition = %+v, want nil (consumed by the resolution)", m.Composition)
	}
	// The fingerprint shape is the documented one (no drift in the prefix).
	if !strings.HasPrefix(wantFP, "sha256:") {
		t.Fatalf("fingerprint %q does not carry the sha256: prefix", wantFP)
	}
}

// TestTrimResolverCarriesCanonicalEncoding pins the contract the show.go
// trim relies on (faust-v2.0.0 Q6, gap 7): the resolvers carry the canonical
// encoding of the composed document alongside the document and the
// provenance, so a caller that re-emits the composed document reuses the one
// encoding instead of encoding twice. The carried encoding is exactly the
// bytes ComposedFingerprint hashes, on both axes (composition refs and
// profile selection); the identity paths (no refs / no selection) carry no
// encoding, exactly as they carry no provenance.
func TestTrimResolverCarriesCanonicalEncoding(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, rcCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)
	mp := filepath.Join(repo, "jai_faust.yml")
	data, err := os.ReadFile(mp)
	if err != nil {
		t.Fatalf("read fixture manifest: %v", err)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		t.Fatalf("fixture manifest invalid: %v", issues)
	}

	// Composition axis: the carried encoding is the canonical encoding of the
	// composed document and the fingerprint identifies exactly those bytes.
	composed, enc, prov, iss := manifest.ResolveCompositionWithEncoding(m, mp)
	if len(iss) > 0 {
		t.Fatalf("ResolveCompositionWithEncoding issues = %v, want none", iss)
	}
	if composed == nil || prov == nil {
		t.Fatalf("ResolveCompositionWithEncoding: composed=%v prov=%v, want both non-nil", composed, prov)
	}
	if len(enc) == 0 {
		t.Fatalf("ResolveCompositionWithEncoding carried an empty encoding")
	}
	wantEnc, err := manifest.Encode(composed)
	if err != nil {
		t.Fatalf("manifest.Encode: %v", err)
	}
	if string(enc) != string(wantEnc) {
		t.Fatalf("carried encoding is not the canonical encoding:\n got: %q\nwant: %q", enc, wantEnc)
	}
	sum := sha256.Sum256(enc)
	if gotFP := "sha256:" + hex.EncodeToString(sum[:]); gotFP != prov.Fingerprint {
		t.Fatalf("provenance fingerprint does not identify the carried encoding: fp=%q sha256(enc)=%q", prov.Fingerprint, gotFP)
	}

	// Identity path: a manifest without composition.refs returns unchanged
	// with nil provenance and nil encoding (the byte-identical default).
	plain, plainIssues := manifest.Parse([]byte(rcCompNearest))
	if len(plainIssues) > 0 {
		t.Fatalf("parse: %v", plainIssues)
	}
	plain.Composition = nil
	idComposed, idEnc, idProv, idIss := manifest.ResolveCompositionWithEncoding(plain, mp)
	if len(idIss) > 0 || idComposed != plain || idEnc != nil || idProv != nil {
		t.Fatalf("identity path = (composed=%v enc=%v prov=%v iss=%v), want (self, nil, nil, none)", idComposed, idEnc, idProv, idIss)
	}

	// Profile axis: the same carry contract over a profile selection.
	pm, pissues := manifest.Parse([]byte(profilesCLIManifest))
	if len(pissues) > 0 {
		t.Fatalf("profiles fixture invalid: %v", pissues)
	}
	pComposed, pEnc, pProv, pIss := manifest.ResolveProfilesWithEncoding(pm, []string{"base"})
	if len(pIss) > 0 {
		t.Fatalf("ResolveProfilesWithEncoding issues = %v, want none", pIss)
	}
	if pComposed == nil || pProv == nil || len(pEnc) == 0 {
		t.Fatalf("ResolveProfilesWithEncoding: composed=%v prov=%v enc=%d bytes, want all present", pComposed, pProv, len(pEnc))
	}
	if wantPEnc, err := manifest.Encode(pComposed); err != nil {
		t.Fatalf("manifest.Encode: %v", err)
	} else if string(pEnc) != string(wantPEnc) {
		t.Fatalf("profile carried encoding is not the canonical encoding:\n got: %q\nwant: %q", pEnc, wantPEnc)
	}
	pSum := sha256.Sum256(pEnc)
	if gotFP := "sha256:" + hex.EncodeToString(pSum[:]); gotFP != pProv.Fingerprint {
		t.Fatalf("profile provenance fingerprint does not identify the carried encoding: fp=%q sha256(enc)=%q", pProv.Fingerprint, gotFP)
	}

	// Profile identity path: no selection returns the base unchanged with nil
	// provenance and nil encoding.
	emptyComposed, emptyEnc, emptyProv, emptyIss := manifest.ResolveProfilesWithEncoding(pm, nil)
	if len(emptyIss) > 0 || emptyComposed != pm || emptyEnc != nil || emptyProv != nil {
		t.Fatalf("profile identity path = (composed=%v enc=%v prov=%v iss=%v), want (self, nil, nil, none)", emptyComposed, emptyEnc, emptyProv, emptyIss)
	}
}

// dualAxesManifest carries BOTH composition axes at once: composition.refs
// (the file-composition axis) and a profiles section (the profile-selection
// axis). The two resolvers are independent — each consumes its own member
// and never merges the other's — so one fixture pins both axes.
const dualAxesManifest = `version: 1
name: dual-axes
short: dual
purpose: A manifest carrying both composition axes.
path: "."
commands:
  lint: go vet ./...
composition:
  refs:
    - base/jai_faust.yml
profiles:
  - name: tight
    boundaries:
      deny_paths:
        - "secrets/**"
`

// TestTrimFingerprintCrossChecksPublicComposedFingerprint pins the
// fingerprint definition on BOTH axes against the PUBLIC definition
// (R3-fingerprint-digest-reimplementation, review-bf0c43cfd066b76c): the
// resolvers carry the fingerprint as an inline digest over the canonical
// encoding they computed once (the faust-v2.0.0 Q6 trim), while
// faust.ComposedFingerprint is the public definition of the same digest —
// re-encode the composed document and hash it. On a fixture manifest
// carrying both axes (composition.refs AND a profile selection), the
// resolver-carried fingerprint must equal faust.ComposedFingerprint of the
// composed document the resolver returned, on both axes.
//
// Non-tautological: the two digests are computed by different code paths —
// the resolver's inline sha256 over the carried encoding bytes versus the
// public function's re-encode-and-hash of the returned document. A trim
// that carried an encoding that is not the canonical encoding of the
// returned document, or that fingerprinted a different document than the
// one it returned, makes the two digests diverge. The carried encodings are
// cross-checked against the public canonical encoder (faust.EncodeManifest)
// on both axes as well.
func TestTrimFingerprintCrossChecksPublicComposedFingerprint(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, dualAxesManifest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", rcCompBaseRef)
	mp := filepath.Join(repo, "jai_faust.yml")
	data, err := os.ReadFile(mp)
	if err != nil {
		t.Fatalf("read fixture manifest: %v", err)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		t.Fatalf("fixture manifest invalid: %v", issues)
	}

	// Composition axis: the resolver-carried fingerprint equals the public
	// definition over the composed document the resolver returned.
	composed, enc, prov, iss := manifest.ResolveCompositionWithEncoding(m, mp)
	if len(iss) > 0 {
		t.Fatalf("ResolveCompositionWithEncoding issues = %v, want none", iss)
	}
	if composed == nil || prov == nil || len(enc) == 0 {
		t.Fatalf("composition axis: composed=%v prov=%v enc=%d bytes, want all present", composed, prov, len(enc))
	}
	publicFP, err := faust.ComposedFingerprint(composed)
	if err != nil {
		t.Fatalf("faust.ComposedFingerprint: %v", err)
	}
	if prov.Fingerprint != publicFP {
		t.Fatalf("composition axis: resolver fingerprint diverges from the public definition:\n  resolver: %s\n  faust.ComposedFingerprint: %s", prov.Fingerprint, publicFP)
	}
	publicEnc, err := faust.EncodeManifest(composed)
	if err != nil {
		t.Fatalf("faust.EncodeManifest: %v", err)
	}
	if string(enc) != string(publicEnc) {
		t.Fatalf("composition axis: carried encoding diverges from the public canonical encoding:\n got: %q\nwant: %q", enc, string(publicEnc))
	}
	// The composed document the fingerprint covers: the ref's members ride,
	// the nearest layer's commands win (the map is replaced wholesale), the
	// composition member is consumed by the resolution.
	if composed.Composition != nil {
		t.Fatalf("composition axis: composed Composition = %+v, want nil (consumed)", composed.Composition)
	}
	if _, ok := composed.Commands["lint"]; !ok {
		t.Fatalf("composition axis: composed commands = %v, want the nearest layer's lint (map replaced wholesale)", composed.Commands)
	}
	if _, ok := composed.Commands["build"]; ok {
		t.Fatalf("composition axis: composed commands = %v, want the ref's build replaced by the nearest layer", composed.Commands)
	}
	if composed.Tools == nil {
		t.Fatalf("composition axis: composed Tools = nil, want the ref's tools (fall-through)")
	}

	// Profile axis: the same cross-check over a profile selection.
	pComposed, pEnc, pProv, pIss := manifest.ResolveProfilesWithEncoding(m, []string{"tight"})
	if len(pIss) > 0 {
		t.Fatalf("ResolveProfilesWithEncoding issues = %v, want none", pIss)
	}
	if pComposed == nil || pProv == nil || len(pEnc) == 0 {
		t.Fatalf("profile axis: composed=%v prov=%v enc=%d bytes, want all present", pComposed, pProv, len(pEnc))
	}
	publicPFP, err := faust.ComposedFingerprint(pComposed)
	if err != nil {
		t.Fatalf("faust.ComposedFingerprint: %v", err)
	}
	if pProv.Fingerprint != publicPFP {
		t.Fatalf("profile axis: resolver fingerprint diverges from the public definition:\n  resolver: %s\n  faust.ComposedFingerprint: %s", pProv.Fingerprint, publicPFP)
	}
	publicPEnc, err := faust.EncodeManifest(pComposed)
	if err != nil {
		t.Fatalf("faust.EncodeManifest: %v", err)
	}
	if string(pEnc) != string(publicPEnc) {
		t.Fatalf("profile axis: carried encoding diverges from the public canonical encoding:\n got: %q\nwant: %q", pEnc, string(publicPEnc))
	}
	// The profile-composed document: the selection is consumed, the
	// composition member never rides (composition.refs are the file-composition
	// resolver's input, not this axis's), the profile's boundary won and the
	// base's command fell through.
	if pComposed.Profiles != nil {
		t.Fatalf("profile axis: composed Profiles = %+v, want nil (selection consumed)", pComposed.Profiles)
	}
	if pComposed.Composition != nil {
		t.Fatalf("profile axis: composed Composition = %+v, want nil (not the profile axis's input)", pComposed.Composition)
	}
	if pComposed.Boundaries == nil || len(pComposed.Boundaries.DenyPaths) != 1 || pComposed.Boundaries.DenyPaths[0] != "secrets/**" {
		t.Fatalf("profile axis: composed boundaries = %+v, want the profile's deny_paths [secrets/**]", pComposed.Boundaries)
	}
	if _, ok := pComposed.Commands["lint"]; !ok {
		t.Fatalf("profile axis: composed commands = %v, want the base's lint (fall-through)", pComposed.Commands)
	}
}
