package manifest

// Intelligent triggers + auto-injectable procedures (T1 of
// odd/tasks/faust-harness-major.md, Spec S1): the additive `match` field on
// prompts[] entries and the new top-level procedures[] surface —
// {id, triggers[], match, when, path} — whose documents `show` and `session`
// auto-inject when a trigger matches the task.
//
// Both surfaces are declarative knowledge like tools: nothing here is
// executed, resolved to a binary path, spawned or granted. Matching is
// deterministic (same input, same verdict); an invalid regex/glob pattern or
// an out-of-enum match value is a decode error (exit 2); a procedures path
// that escapes the repo or does not exist is a containment violation (exit
// 2), judged by the same machinery skills/subagents/context.docs use. A
// manifest without either surface decodes and encodes exactly as before
// (additive within version 1): match absent means substring, the existing
// lowercase-substring behavior, byte-identically.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// MatchOrder is the documented match enum shared by prompts[] and
// procedures[]: the values a trigger list may be matched under. The list
// lives in code and the served schema derives its enum from it, so the
// schema cannot drift from the decoder; a manifest can use a value, never
// invent one (an outside value is invalid_match, exit 2 at decode).
var MatchOrder = []string{"substring", "regex", "glob"}

const (
	// MatchSubstring is the default (and the absent value): triggers are
	// lowercase substrings matched against the task string, both sides
	// lowercased at match time — the existing behavior, byte-identical.
	MatchSubstring = "substring"
	// MatchRegex matches each trigger as a RE2 regular expression against
	// the task string verbatim (case-sensitive; a pattern that does not
	// compile is invalid_trigger_pattern at decode).
	MatchRegex = "regex"
	// MatchGlob matches each trigger as a filepath.Match glob against the
	// whole task string verbatim (case-sensitive; a malformed pattern is
	// invalid_trigger_pattern at decode).
	MatchGlob = "glob"
)

// Procedure is one procedures[] entry (harness-major T1): an auto-injectable
// procedure document. id (stable, unique within the section), triggers (the
// match surface, judged under match), when (PromptWhenOrder, the same enum
// prompts use) and path (the repo-relative markdown procedure document, under
// the existing containment rule) are required; match is optional and
// defaults to substring. The document itself is data: `show` and `session`
// render it, nothing executes it (invariant 9).
type Procedure struct {
	ID       string   `yaml:"id"`
	Triggers []string `yaml:"triggers"`
	Match    string   `yaml:"match,omitempty"`
	When     string   `yaml:"when"`
	Path     string   `yaml:"path"`
}

// TriggerMatches reports whether any trigger of the entry matches the task
// string under the entry's match mode — the one deterministic matching rule
// every surface uses (show --task composition, launch-time prompt selection,
// the session/ layer and the procedures injection):
//
//   - substring (the default and the absent value): the trigger is a
//     lowercase substring of the task string, both sides lowercased at match
//     time — the existing behavior, byte-identical;
//   - regex: the trigger is a RE2 pattern matched against the task string
//     verbatim (case-sensitive);
//   - glob: the trigger is a filepath.Match pattern matched against the
//     whole task string verbatim (case-sensitive).
//
// A match value outside MatchOrder matches nothing (fail-closed): decode
// rejects it (invalid_match), so the verdict never depends on an invented
// value. An invalid pattern likewise matches nothing here (decode rejects
// it as invalid_trigger_pattern), so a match verdict is never produced from
// a pattern the decoder refused.
func TriggerMatches(match string, triggers []string, task string) bool {
	switch match {
	case "", MatchSubstring:
		lower := strings.ToLower(task)
		for _, tr := range triggers {
			if strings.Contains(lower, strings.ToLower(tr)) {
				return true
			}
		}
		return false
	case MatchRegex:
		for _, tr := range triggers {
			if ok, err := regexp.MatchString(tr, task); err == nil && ok {
				return true
			}
		}
		return false
	case MatchGlob:
		for _, tr := range triggers {
			if ok, err := filepath.Match(tr, task); err == nil && ok {
				return true
			}
		}
		return false
	default:
		// Fail-closed: an unknown match mode matches nothing. Decode
		// rejects it (invalid_match), so this is unreachable for a valid
		// manifest and never turns an invented value into a verdict.
		return false
	}
}

// validateMatchValue reports an out-of-enum match as invalid_match. The
// absent value ("") is the documented default (substring) and is valid.
func validateMatchValue(field, match string) *Issue {
	if match == "" {
		return nil
	}
	for _, m := range MatchOrder {
		if m == match {
			return nil
		}
	}
	return &Issue{
		Code: "invalid_match",
		Message: fmt.Sprintf("match %q is not one of the documented values: %s",
			match, strings.Join(MatchOrder, ", ")),
		Field: field,
	}
}

// validateTriggerPatterns compiles every trigger of the entry under its
// match mode and reports each one that does not compile as
// invalid_trigger_pattern: a regex that does not compile, a glob that
// filepath.Match rejects. Under substring the triggers are literal data and
// are never compiled. Deterministic: the same pattern always reports the
// same verdict, and the decoder refuses the manifest (exit 2) on any of
// them, so a match surface is never served from an invalid pattern.
func validateTriggerPatterns(match string, triggers []string, fieldPrefix string) []Issue {
	if match != MatchRegex && match != MatchGlob {
		return nil
	}
	var issues []Issue
	for j, tr := range triggers {
		var err error
		if match == MatchRegex {
			_, err = regexp.Compile(tr)
		} else {
			// filepath.Match reports a malformed pattern regardless of the
			// name it is matched against.
			_, err = filepath.Match(tr, "")
		}
		if err != nil {
			issues = append(issues, Issue{
				Code: "invalid_trigger_pattern",
				Message: fmt.Sprintf("trigger %q is not a valid %s pattern: %v",
					tr, match, err),
				Field: fmt.Sprintf("%s[%d]", fieldPrefix, j),
			})
		}
	}
	return issues
}

// validateProcedures reports every structural problem of the procedures
// section as an Issue, fail-closed at decode time:
//
//   - id: required, unique within the section (missing_field /
//     procedure_id_dup)
//   - triggers: required, non-empty, every entry non-empty (missing_field);
//     under regex/glob every entry must compile (invalid_trigger_pattern)
//   - match: when present, one of MatchOrder (invalid_match)
//   - when: required, one of PromptWhenOrder (missing_field /
//     invalid_procedure_when)
//   - path: required (missing_field); repo-relative under the existing
//     containment rule — an absolute path or a .. escape is
//     containment_violation (the existence half of the rule is judged by
//     the validate machinery skills/subagents/context.docs use, which has
//     the repository root)
func validateProcedures(procedures []Procedure) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for i := range procedures {
		p := &procedures[i]
		idField := fmt.Sprintf("procedures[%d].id", i)
		switch {
		case p.ID == "":
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "procedures[].id is required",
				Field:   idField,
			})
		case seen[p.ID]:
			issues = append(issues, Issue{
				Code:    "procedure_id_dup",
				Message: fmt.Sprintf("procedure %q is declared more than once in procedures", p.ID),
				Field:   idField,
			})
		}
		seen[p.ID] = true
		if len(p.Triggers) == 0 {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "procedures[].triggers is required",
				Field:   fmt.Sprintf("procedures[%d].triggers", i),
			})
		}
		for j, tr := range p.Triggers {
			if tr == "" {
				issues = append(issues, Issue{
					Code:    "missing_field",
					Message: "a trigger must not be empty",
					Field:   fmt.Sprintf("procedures[%d].triggers[%d]", i, j),
				})
			}
		}
		if iss := validateMatchValue(fmt.Sprintf("procedures[%d].match", i), p.Match); iss != nil {
			issues = append(issues, *iss)
		}
		issues = append(issues, validateTriggerPatterns(p.Match, p.Triggers,
			fmt.Sprintf("procedures[%d].triggers", i))...)
		if p.When == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "procedures[].when is required",
				Field:   fmt.Sprintf("procedures[%d].when", i),
			})
		} else if !isPromptWhen(p.When) {
			issues = append(issues, Issue{
				Code: "invalid_procedure_when",
				Message: fmt.Sprintf("when %q is not one of the documented values: %s",
					p.When, strings.Join(PromptWhenOrder, ", ")),
				Field: fmt.Sprintf("procedures[%d].when", i),
			})
		}
		pathField := fmt.Sprintf("procedures[%d].path", i)
		switch {
		case p.Path == "":
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "procedures[].path is required",
				Field:   pathField,
			})
		case filepath.IsAbs(p.Path):
			issues = append(issues, Issue{
				Code:    "containment_violation",
				Message: "path is absolute; must be repo-relative",
				Field:   pathField,
			})
		case lexicalPathEscapes(p.Path):
			issues = append(issues, Issue{
				Code:    "containment_violation",
				Message: "path escapes the repository root",
				Field:   pathField,
			})
		}
	}
	return issues
}

// lexicalPathEscapes reports whether a repo-relative path escapes the
// repository root: a .. component anywhere in the path, or a cleaned path
// that resolves above the root. The same lexical shape the jobs cwd rule
// uses — the manifest is data, and the check judges the declared string,
// never a resolved one.
func lexicalPathEscapes(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return true
		}
	}
	cleaned := filepath.Clean(rel)
	return cleaned == ".." || strings.HasPrefix(cleaned, "../")
}
