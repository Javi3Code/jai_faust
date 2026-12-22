package guard

// The guard policy suite (T9, S3-S5): a committed JSON document — default
// `faust-guard-suite.json` at the repo root — declaring expected-decision
// cases the repository runs in CI, plus the runner that judges them against
// the current manifest boundaries and the code-hardcoded tier. The idea is
// the guard cluster's most transferable one (research refs/nomos.md,
// refs/toolgate.md): a rule change that frees an incident case or denies a
// benign command fails loudly instead of silently.
//
// The document is faust/guard-suite/v1:
//
//	{
//	  "schema": "faust/guard-suite/v1",
//	  "cases": [
//	    {"id": "deny-secret-write", "line": "cat secrets/key.pem",
//	     "stage": "pre-tool", "expect": "deny", "rule": "deny_path"},
//	    {"id": "allow-go-test", "line": "go test ./...",
//	     "stage": "pre-tool", "expect": "allow"},
//	    {"id": "paths-deny-env", "paths": [".env.local"],
//	     "stage": "paths", "expect": "deny"}
//	  ]
//	}
//
// Case rules (all fail-closed — a malformed suite is exit 2, never a silent
// pass): `id` required and unique (a duplicate is case_id_dup); `expect` is
// `allow` or `deny`; exactly one input — `line` or `paths` (both together are
// malformed: one input per case, no silent ignore); `stage` is `pre-tool` or
// `paths` and must match the input (omitted: inferred from it — line is
// pre-tool, paths is paths); `rule` optionally pins WHICH rule must fire and
// is only meaningful on a deny case; `why` is optional documentation (same
// precedent as the `why` on manifest boundary entries): it is carried for
// readers, never used in matching. Decode is strict: unknown fields at any
// level are errors.
//
// RunSuite is read-only (invariant 9): it judges every case with the same
// checks the verdict paths use — CheckCommandLine for a pre-tool line (tier
// first, then the T4 normalization, then both manifest sides) and
// CheckAlwaysBlockedPath + CheckPaths for a paths-stage entry (tier first,
// deny-wins, then deny_paths) — and never executes a judged line, spawns
// nothing and writes nothing. Deterministic: same bytes + same manifest, same
// results.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// SuiteSchemaID is the only schema id the suite format accepts.
const SuiteSchemaID = "faust/guard-suite/v1"

// SuiteCase is one expected-decision case. Exactly one of Line/Paths is set.
// Why is optional, documentation-only text (same precedent as the `why` on
// manifest boundary entries and Rule.Why in guard.go): it is carried for
// readers of the suite, never used in matching or verdicts.
type SuiteCase struct {
	ID     string   `json:"id"`
	Line   *string  `json:"line,omitempty"`
	Paths  []string `json:"paths,omitempty"`
	Stage  string   `json:"stage,omitempty"`
	Expect string   `json:"expect"`
	Rule   string   `json:"rule,omitempty"`
	Why    string   `json:"why,omitempty"`
}

// Suite is the parsed faust/guard-suite/v1 document.
type Suite struct {
	Schema string      `json:"schema"`
	Cases  []SuiteCase `json:"cases"`
}

// CaseResult is the runner's verdict for one case: what was expected, what
// the guard actually served, whether the case holds, and — when it does not —
// why (the message names the expectation gap and the rules that fired).
type CaseResult struct {
	ID         string      `json:"id"`
	Stage      string      `json:"stage"`
	Expect     string      `json:"expect"`
	Actual     string      `json:"actual"`
	Rule       string      `json:"rule"` // the pinned rule ("" when unpinned)
	Pass       bool        `json:"pass"`
	Message    string      `json:"message"`
	Violations []Violation `json:"violations,omitempty"`
}

// ParseSuite decodes and validates one guard-suite document. Decoding is
// strict at every level (unknown fields are errors) and validation is
// fail-closed: every malformed shape returns a named error, so a repo can
// never commit a suite that silently judges nothing.
func ParseSuite(data []byte) (*Suite, error) {
	var doc struct {
		Schema string            `json:"schema"`
		Cases  []json.RawMessage `json:"cases"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("suite: %w", err)
	}
	if doc.Schema != SuiteSchemaID {
		return nil, fmt.Errorf("suite: unknown schema %q: must be %q", doc.Schema, SuiteSchemaID)
	}
	if len(doc.Cases) == 0 {
		return nil, fmt.Errorf("suite: declares no cases: a suite that judges nothing is not a suite")
	}
	suite := &Suite{Schema: doc.Schema, Cases: make([]SuiteCase, 0, len(doc.Cases))}
	seen := map[string]bool{}
	for i, raw := range doc.Cases {
		var c SuiteCase
		cdec := json.NewDecoder(bytes.NewReader(raw))
		cdec.DisallowUnknownFields()
		if err := cdec.Decode(&c); err != nil {
			return nil, fmt.Errorf("suite: case #%d: %w", i+1, err)
		}
		if err := validateSuiteCase(c, i+1, seen); err != nil {
			return nil, err
		}
		suite.Cases = append(suite.Cases, normalizeSuiteCase(c))
	}
	return suite, nil
}

// normalizeSuiteCase fills in the inferred stage for a case that omitted it:
// a line is judged pre-tool, a paths list is judged paths (ParseSuite rejects
// every other shape, so the inference is total on a valid case).
func normalizeSuiteCase(c SuiteCase) SuiteCase {
	if c.Stage == "" {
		if c.Line != nil {
			c.Stage = "pre-tool"
		} else {
			c.Stage = "paths"
		}
	}
	return c
}

// validateSuiteCase enforces the case rules (documented on SuiteCase): id
// required and unique, expect allow|deny, exactly one of line/paths, stage
// matching the input (or inferred), and rule only on a deny case.
func validateSuiteCase(c SuiteCase, num int, seen map[string]bool) error {
	idField := c.ID
	if idField == "" {
		idField = fmt.Sprintf("#%d", num)
	}
	if c.ID == "" {
		return fmt.Errorf("suite: case #%d: id is required", num)
	}
	if seen[c.ID] {
		return fmt.Errorf("suite: case_id_dup: id %q is declared twice", c.ID)
	}
	seen[c.ID] = true
	switch c.Expect {
	case "allow", "deny":
	default:
		return fmt.Errorf("suite: case %q: unknown expect %q: must be allow or deny", c.ID, c.Expect)
	}
	hasLine := c.Line != nil
	hasPaths := c.Paths != nil
	if !hasLine && !hasPaths {
		return fmt.Errorf("suite: case %q: needs at least one of line or paths", c.ID)
	}
	if hasLine && hasPaths {
		return fmt.Errorf("suite: case %q: line and paths are mutually exclusive: one input per case, never a silent ignore", c.ID)
	}
	if hasPaths && len(c.Paths) == 0 {
		return fmt.Errorf("suite: case %q: paths is empty: a paths case needs at least one path", c.ID)
	}
	// Stage: explicit must match the input; omitted is inferred from it
	// (normalizeSuiteCase writes the inferred value back on the stored case).
	switch c.Stage {
	case "":
		// omitted: inferred from the input, nothing to validate here.
	case "pre-tool", "paths":
		if c.Stage == "pre-tool" && !hasLine {
			return fmt.Errorf("suite: case %q: stage pre-tool needs a line", c.ID)
		}
		if c.Stage == "paths" && !hasPaths {
			return fmt.Errorf("suite: case %q: stage paths needs paths", c.ID)
		}
	default:
		return fmt.Errorf("suite: case %q: unknown stage %q: must be pre-tool or paths", c.ID, c.Stage)
	}
	// The pinned rule names a rule that must FIRE: only a deny case can have
	// one, and an allow case carrying a pin is malformed rather than ignored.
	if c.Rule != "" && c.Expect != "deny" {
		return fmt.Errorf("suite: case %q: rule pin %q requires expect deny: a rule that fires is a deny", c.ID, c.Rule)
	}
	return nil
}

// RunSuite judges every case of the suite against the manifest boundaries and
// the code-hardcoded tier, and returns one CaseResult per case in document
// order. It is the same judging code the verdict paths use (CheckCommandLine
// for pre-tool, tier + CheckPaths for paths-stage), so the suite tests the
// guard itself, not a re-implementation of it. Read-only: nothing here
// executes a judged line (invariant 9).
func RunSuite(s *Suite, denyCommands, denyPaths []Rule, repoRoot string) []CaseResult {
	results := make([]CaseResult, 0, len(s.Cases))
	for _, c := range s.Cases {
		var violations []Violation
		if c.Stage == "pre-tool" {
			violations = CheckCommandLine(*c.Line, denyCommands, denyPaths, repoRoot)
		} else {
			// Mirror the --paths verdict path: the tier fires first and
			// deny-wins, deny_paths is consulted only when no tier hit.
			for _, p := range c.Paths {
				violations = append(violations, CheckAlwaysBlockedPath(p, repoRoot)...)
			}
			if len(violations) == 0 {
				violations = CheckPaths(c.Paths, denyPaths)
			}
		}
		results = append(results, judgeSuiteCase(c, violations))
	}
	return results
}

// judgeSuiteCase turns one case plus its violations into the pass/fail verdict:
// actual is deny when anything denied, and the case holds when actual matches
// expect — and, for a pinned deny, when the pinned rule is among the rules
// that fired (a deny by a different rule is a failing case: the pin names
// WHICH rule must fire).
func judgeSuiteCase(c SuiteCase, violations []Violation) CaseResult {
	r := CaseResult{
		ID:         c.ID,
		Stage:      c.Stage,
		Expect:     c.Expect,
		Rule:       c.Rule,
		Violations: violations,
	}
	r.Actual = "allow"
	if len(violations) > 0 {
		r.Actual = "deny"
	}
	switch {
	case r.Actual != c.Expect:
		if c.Expect == "allow" {
			r.Message = fmt.Sprintf("expected allow, actual deny (fired: %s)", firedRules(violations))
		} else {
			r.Message = "expected deny, actual allow"
		}
	case c.Rule != "":
		if !violationsMatchRule(violations, c.Rule) {
			r.Message = fmt.Sprintf("expected deny by the pinned rule %q, but the rules that fired were: %s", c.Rule, firedRules(violations))
		}
	}
	r.Pass = r.Message == ""
	return r
}

// violationsMatchRule reports whether any violation carries the pinned rule.
// A pin names a rule the way every verdict surfaces it: the stable rule id
// (always_blocked, unjudgeable_sudo, deny_paths[0], …), the violation code
// (deny_path, deny_command, …) or the entry pattern (git-push-force, the
// manifest pattern) — all three are the same rule seen from three fields.
func violationsMatchRule(violations []Violation, pin string) bool {
	for _, v := range violations {
		if v.Rule == pin || v.Code == pin || v.Pattern == pin {
			return true
		}
	}
	return false
}

// firedRules renders the rules that fired, for a failure message: rule ids
// with the pattern when the rule id alone would not name it (a tier or
// refusal violation carries its entry pattern where that is more specific).
func firedRules(violations []Violation) string {
	seen := map[string]bool{}
	var out []string
	for _, v := range violations {
		name := v.Rule
		if name == "" {
			name = v.Code
		}
		if name == "" {
			continue
		}
		if v.Pattern != "" && v.Pattern != name && !seen[name+"|"+v.Pattern] {
			name = name + " (" + v.Pattern + ")"
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return "(none)"
	}
	return strings.Join(out, ", ")
}
