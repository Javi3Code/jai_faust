package manifest

// The additive guard enforcement member (faust-open-loops T3/S3): the
// optional top-level guard section {mode} declares how the guard verdict is
// enforced. The member follows the established additive recipe (audit.policy):
// optional and omitempty, so a manifest without the section decodes and
// encodes exactly as before; the strict decoder rejects an unknown member
// under guard (unknown_field) and an unknown mode value (invalid_enum, exit 2
// at every manifest reader, fail-closed at decode).
//
// The two documented values:
//
//   - enforce (the DEFAULT, byte-identical to absent): the guard verdict is
//     served as today — a boundary deny exits 5 (advisory), the always-blocked
//     tier denies, and the fail-closed refusals (unjudgeable_*, unreadable
//     input) deny. No behavior change anywhere.
//   - observe: verdicts are still computed and audited, but enforcement does
//     not deny: the guard exit stays 0 and the would-deny verdict is annotated
//     additively — a would_deny field in the audit event tail (the guard event
//     in internal/audit) and in the guard JSON data. The mode never changes
//     grants, fingerprints or the always-blocked tier: the tier still denies
//     in observe mode, and the code-enforced fail-closed refusals still deny
//     (unknown never looks clean).

import (
	"fmt"
	"strings"
)

const (
	// GuardModeEnforce is the default guard enforcement mode: a boundary deny
	// serves exit 5 exactly as before the member existed. It is
	// byte-identical to an absent guard section.
	GuardModeEnforce = "enforce"

	// GuardModeObserve keeps the verdict computed and audited but does not
	// enforce: the guard exit stays 0 and the would-deny verdict is annotated
	// additively (would_deny in the audit event tail and the guard JSON data).
	// The always-blocked tier and the fail-closed refusals still deny.
	GuardModeObserve = "observe"
)

// GuardModeOrder is the documented guard-mode set. The list lives in code and
// the served schema derives its enum from it, so the schema cannot drift from
// the decoder; a manifest can use a value, never invent one (an outside value
// is invalid_enum, exit 2 at decode).
var GuardModeOrder = []string{GuardModeEnforce, GuardModeObserve}

// Guard is the optional top-level guard section: {mode} declares the guard
// enforcement mode of the verdict paths. Every member is optional; the absence
// of the section, or of the member, means enforce — the current behavior,
// byte-identical everywhere.
type Guard struct {
	Mode string `yaml:"mode,omitempty"`
}

// ModeOrDefault returns the declared guard mode, defaulting to
// GuardModeEnforce when the section, the member or the receiver is absent. It
// is the one accessor every guard-verdict caller uses, so the default is
// decided in exactly one place.
func (g *Guard) ModeOrDefault() string {
	if g == nil || g.Mode == "" {
		return GuardModeEnforce
	}
	return g.Mode
}

// validateGuard fails closed at decode time like the rest of the document:
// a mode outside GuardModeOrder is invalid_enum, reported as an Issue so
// every manifest reader (validate, show, guard, …) exits 2 on it. An absent
// section or member is the default and reports nothing.
func validateGuard(g *Guard) []Issue {
	if g == nil || g.Mode == "" {
		return nil
	}
	for _, m := range GuardModeOrder {
		if g.Mode == m {
			return nil
		}
	}
	return []Issue{{
		Code: "invalid_enum",
		Message: fmt.Sprintf("guard mode %q is not one of the documented values: %s",
			g.Mode, strings.Join(GuardModeOrder, ", ")),
		Field: "guard.mode",
	}}
}
