package manifest

// The composition→profiles resolution chain (odd/tasks/
// faust-composition-profiles-chain.md, S1-S5; SPEC §7-8 as revised): the two
// existing resolvers compose into ONE deterministic chain —
//
//	composition.refs → effective document → profile selection → final document
//
// When the manifest declares composition.refs, the refs compose first into
// the effective document under the §7 nearest-wins semantics (the composition
// resolver, untouched), and only THEN is the selected profile applied OVER
// that composed result (the profiles resolver, untouched): profile members
// override the composed document's members, and the composed boundaries and
// members survive profile selection. Profile-to-profile `inherits` resolution
// is unchanged and happens before the profile is applied over the composed
// document.
//
// The chain reuses the existing resolvers' semantics verbatim — nearest-wins,
// LIST replacement, cycle detection and the depth bound are the resolvers'
// own; the chain only sequences them. Every failure fails closed: no partial
// effective manifest is ever returned alongside issues. Composition failures
// (an unreadable or invalid ref, composition_cycle, composition_depth) fire
// first (the refs compose before the selection is judged); profile failures
// (profile_not_found, an inherits cycle, a chain beyond the depth bound) fire
// after a clean composition.
//
// Provenance and fingerprint reflect the FINAL chain (S5): the provenance
// record carries the composed sources (composition.sources[] — the ref and
// the referring manifest, no longer dropped to zero when a profile is
// selected) AND the additive profiles face (one record per selected profile,
// in selection order), and the fingerprint is the sha256 of the canonical
// Faust YAML encoding of the final (composed + profiled) document — the
// resolver encodes the final document once and the fingerprint is the digest
// of those exact bytes.
//
// Backward compatibility (S4): a manifest without composition.refs renders
// byte-identically (the chain delegates to the profiles resolver — profile
// over base is today's behavior), and a manifest with refs but no selection
// renders byte-identically (the chain delegates to the composition resolver).
// Only the combination of refs plus a selected profile changes.
//
// The result is ALWAYS a defensive deep copy on the non-identity paths —
// exactly like the resolvers it sequences: the chain never aliases the
// inputs, so mutating the final document never changes an input. The identity
// path (no refs AND no selection) returns the caller's own document, exactly
// like the underlying resolvers' identity paths.

// ResolveCompositionProfiles is the full resolution chain (SPEC §7-8): when
// the manifest declares composition.refs, the refs compose first into the
// effective document under the §7 nearest-wins semantics and only then is the
// selection applied OVER the composed result; without refs the chain is the
// profiles resolution over the base manifest, and without a selection it is
// the composition resolution. selection is the ordered list of profile names
// (the combinatoria: later selections override earlier ones, last wins); an
// empty selection is the identity for the profile axis.
//
// Every failure — an unreadable or invalid ref, a composition cycle, a chain
// beyond CompositionMaxDepth, an unknown selection, an inherits cycle — is
// returned as Issues (exit 2 at every manifest reader), fail closed: no
// partial effective manifest is ever returned alongside issues.
func ResolveCompositionProfiles(m *Manifest, manifestPath string, selection []string) (*Manifest, []Issue) {
	effective, _, issues := ResolveCompositionProfilesWithProvenance(m, manifestPath, selection)
	return effective, issues
}

// ResolveCompositionProfilesWithProvenance is ResolveCompositionProfiles plus
// the provenance record: it returns the final effective manifest, the
// provenance (the composed sources AND the per-profile contribution, plus the
// fingerprint of the FINAL composed+profiled document) and the issues. The
// resolution semantics are exactly ResolveCompositionProfiles' — the chain
// only sequences the two resolvers; the provenance only observes the merge.
func ResolveCompositionProfilesWithProvenance(m *Manifest, manifestPath string, selection []string) (*Manifest, *CompositionProvenance, []Issue) {
	effective, _, prov, issues := ResolveCompositionProfilesWithEncoding(m, manifestPath, selection)
	return effective, prov, issues
}

// ResolveCompositionProfilesWithEncoding is
// ResolveCompositionProfilesWithProvenance plus the canonical encoding of the
// final effective manifest: the exact bytes the fingerprint hashes. The chain
// encodes the final document once to fingerprint it; this path carries those
// same bytes out alongside the document and the provenance, so a caller that
// re-emits the final document (show --composed-yaml over a --profile
// selection on a refs manifest) reuses the one encoding instead of encoding
// the document a second time. When the manifest declares composition.refs
// AND a selection, the selection pool is the REFERRING manifest's declared
// profiles: the composition merge consumes the profiles member and the chain
// re-attaches the referring manifest's pool, so a profile declared only by a
// referenced manifest is not selectable (selecting it fails closed with
// profile_not_found). The identity path (no refs AND no selection)
// carries a nil encoding with the nil provenance, exactly like the
// underlying resolvers' identity paths.
func ResolveCompositionProfilesWithEncoding(m *Manifest, manifestPath string, selection []string) (*Manifest, []byte, *CompositionProvenance, []Issue) {
	if m == nil {
		return nil, nil, nil, []Issue{{Code: "decode_error", Message: "composition/profiles: manifest is nil"}}
	}
	hasRefs := m.Composition != nil && len(m.Composition.Refs) > 0
	if !hasRefs {
		// No composition refs: the chain is the profiles resolution over the
		// base manifest — exactly ResolveProfiles' semantics (S4: a manifest
		// without composition.refs renders byte-identically).
		return resolveProfilesWithEncoding(m, selection)
	}
	if len(selection) == 0 {
		// No selection: the chain is the composition resolution — exactly
		// ResolveComposition's semantics (S4: a manifest with refs but no
		// --profile renders byte-identically).
		return resolveCompositionWithEncoding(m, manifestPath)
	}
	// The chain (S1): composition.refs compose first into the effective
	// document under the §7 nearest-wins semantics, and only then is the
	// selected profile applied OVER the composed result. Keep the sources,
	// but skip encoding here: the profile resolver fingerprints the final YAML.
	composed, _, compProv, iss := resolveCompositionWithEncodingMode(m, manifestPath, skipIntermediateDigest)
	if len(iss) > 0 {
		return nil, nil, nil, iss
	}
	// The composition merge consumes the composition member and does not carry
	// the profiles member (the merge tracks only the base manifest members):
	// re-attach the referring manifest's declared profiles — a deep copy, so
	// the chain never aliases the input — as the selection pool the profile
	// axis resolves against.
	base := deepCopyManifest(composed)
	base.Profiles = copyProfiles(m.Profiles)
	final, enc, profProv, iss := resolveProfilesWithEncoding(base, selection)
	if len(iss) > 0 {
		return nil, nil, nil, iss
	}
	if profProv == nil {
		// Fail-closed guard: the profiles resolver's contract is to carry a
		// provenance record on every non-identity success path; a nil record
		// here is a resolver contract violation the chain cannot rule out
		// from here — fail closed with a named issue instead of panicking on
		// the dereference below.
		return nil, nil, nil, []Issue{{
			Code:    "profile_provenance_missing",
			Message: "composition/profiles: the profiles resolver returned no provenance record (resolver contract violation)",
		}}
	}
	// Provenance of the FINAL chain (S5): the composed sources (no longer
	// dropped to zero when a profile is selected) AND the per-profile
	// contribution, with the fingerprint of the final (composed + profiled)
	// document — the digest of the carried encoding's exact bytes.
	prov := &CompositionProvenance{
		Fingerprint: profProv.Fingerprint,
		Sources:     compProv.Sources,
		Profiles:    profProv.Profiles,
	}
	return final, enc, prov, nil
}
