// Package guard implements the advisory boundary check (SPEC §3.2, §4.3,
// v2 acceptance criterion 5). It inspects a command line and/or file paths
// against the manifest's boundaries.deny_paths and boundaries.deny_commands
// and reports violations. Guard is advisory by design (L9): the real
// security boundary is the grant (invariant 6), not guard.
//
// Matching rules (SPEC §3.2):
//   - deny_commands: token-prefix on whitespace-normalized command lines.
//     Each entry is split on whitespace; an entry matches when its tokens
//     are a prefix of the command's normalized tokens.
//   - deny_paths: glob match on repo-relative file paths. Patterns use
//     standard glob syntax (* matches within a path component, ** matches
//     across components, ? matches one character).
//
// Invariant 9: guard spawns no process, makes no network call, and writes
// nothing. It is a pure read.
package guard

import (
	"path"
	"strings"
)

// Violation is one boundary violation detected by the guard check.
type Violation struct {
	Code   string `json:"code"`
	Pattern string `json:"pattern"`
	Input   string `json:"input"`
}

// CheckCommands checks a single command line against deny_commands entries.
// Matching uses the token-prefix normalized rule (SPEC §3.2): whitespace
// runs collapse into single spaces, the command is split into tokens, and
// an entry matches when its tokens are a prefix of the command's tokens.
// This is not a shell parser and does not defeat reordered flags; it is
// advisory against accidents and agent mistakes, not against a malicious
// manifest author (SPEC §10, risk 2).
func CheckCommands(cmdline string, denyCommands []string) []Violation {
	normalized := normalizeCommand(cmdline)
	cmdTokens := strings.Fields(normalized)
	var violations []Violation
	for _, entry := range denyCommands {
		entryTokens := strings.Fields(normalizeCommand(entry))
		if len(entryTokens) == 0 {
			continue
		}
		if tokenPrefixMatch(cmdTokens, entryTokens) {
			violations = append(violations, Violation{
				Code:    "deny_command",
				Pattern: entry,
				Input:   cmdline,
			})
		}
	}
	return violations
}

// CheckPaths checks file paths (repo-relative) against deny_paths entries.
// Each path is matched against each glob pattern. Patterns use standard
// glob syntax: * matches within a path component, ** matches across
// components, ? matches one character.
func CheckPaths(paths []string, denyPaths []string) []Violation {
	var violations []Violation
	for _, p := range paths {
		for _, pattern := range denyPaths {
			if globMatch(pattern, p) {
				violations = append(violations, Violation{
					Code:    "deny_path",
					Pattern: pattern,
					Input:   p,
				})
			}
		}
	}
	return violations
}

// normalizeCommand collapses runs of whitespace (tabs, repeated spaces,
// padding across quotes) into single spaces, per SPEC §3.2.
func normalizeCommand(s string) string {
	fields := strings.Fields(s)
	return strings.Join(fields, " ")
}

// tokenPrefixMatch returns true when prefix tokens are a prefix of
// full tokens (case-sensitive, element-by-element).
func tokenPrefixMatch(full, prefix []string) bool {
	if len(prefix) > len(full) {
		return false
	}
	for i, p := range prefix {
		if full[i] != p {
			return false
		}
	}
	return true
}

// globMatch implements standard glob matching for deny_paths entries:
//
//   - * matches any sequence of non-separator characters within a path
//     component (matches "foo" but not "foo/bar")
//   - ** matches any sequence of characters including path separators
//     (matches "foo/bar/baz")
//   - ? matches exactly one non-separator character
//   - All other characters match literally
//
// This is the same glob semantics as path.Match but with ** support.
func globMatch(pattern, name string) bool {
	if pattern == "**" {
		return true
	}
	// Fast paths.
	if pattern == "*" {
		return true
	}
	// Handle patterns with ** (cross-component wildcard).
	if strings.Contains(pattern, "**") {
		return globMatchDoubleStar(pattern, name)
	}
	// Standard glob match (no ** in pattern).
	matched, err := path.Match(pattern, name)
	if err != nil {
		// Malformed pattern: treat as no match (the pattern is a
		// string from the manifest, which is data, not an error
		// source).
		return false
	}
	return matched
}

// globMatchDoubleStar handles patterns containing **. Splits the pattern
// on ** and tries to match the segments in order, allowing ** to absorb
// any sequence of characters including path separators.
func globMatchDoubleStar(pattern, name string) bool {
	parts := strings.Split(pattern, "**")
	// Must start with a literal segment (may be empty).
	if len(parts) == 0 {
		return false
	}
	// Handle the prefix before the first **.
	if parts[0] != "" {
		if !strings.HasPrefix(name, parts[0]) {
			return false
		}
		name = name[len(parts[0]):]
	}
	// For a single ** at the end, everything matches.
	if len(parts) == 2 && parts[1] == "" {
		return true
	}
	// Middle segment after ** must be a path.Match-compatible suffix.
	// Try each possible split point.
	for i := 0; i <= len(name); i++ {
		if globMatchSingle(parts[len(parts)-1], name[i:]) {
			return true
		}
	}
	return false
}

// globMatchSingle is path.Match with error treated as false.
func globMatchSingle(pattern, name string) bool {
	matched, err := path.Match(pattern, name)
	if err != nil {
		return false
	}
	return matched
}