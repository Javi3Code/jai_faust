package guard

// Differential pin for the single-pass ** matcher (faust-scalability-pass
// T2/S3-guard): the new compiled matcher must agree with the PRE-REFACTOR
// path.Match-based reference on every generated pattern/name pair. The
// reference below is a frozen copy of the old globMatch/globMatchDoubleStar/
// globMatchSingle (the split-on-** loop over every split point calling
// path.Match) — the behavior the refactor must preserve byte-for-byte.
//
// This is the RED/GREEN exception for a behavior-preserving refactor: there
// is no new behavior to drive RED-first; instead the differential corpus
// pins that the new single-pass matcher is indistinguishable from the old
// one across the edge classes the task names — leading/middle/trailing **,
// consecutive **, ** alone, empty segments, and patterns with ? and []
// mixed with ** — plus malformed patterns (path.Match ErrBadPattern, which
// the old matcher treated as no match).

import (
	"path"
	"strings"
	"testing"
)

// ---- frozen reference: the pre-refactor implementation, verbatim ----------

// referenceGlobMatch is the pre-refactor globMatch.
func referenceGlobMatch(pattern, name string) bool {
	if pattern == "**" {
		return true
	}
	if pattern == "*" {
		return true
	}
	if strings.Contains(pattern, "**") {
		return referenceGlobMatchDoubleStar(pattern, name)
	}
	matched, err := referenceGlobMatchSingle(pattern, name)
	if err != nil {
		return false
	}
	return matched
}

// referenceGlobMatchDoubleStar is the pre-refactor split-point loop.
func referenceGlobMatchDoubleStar(pattern, name string) bool {
	parts := strings.Split(pattern, "**")
	if len(parts) == 0 {
		return false
	}
	if parts[0] != "" {
		if !strings.HasPrefix(name, parts[0]) {
			return false
		}
		name = name[len(parts[0]):]
	}
	if len(parts) == 2 && parts[1] == "" {
		return true
	}
	for i := 0; i <= len(name); i++ {
		if ok, _ := referenceGlobMatchSingle(parts[len(parts)-1], name[i:]); ok {
			return true
		}
	}
	return false
}

// referenceGlobMatchSingle is path.Match with error treated as false.
func referenceGlobMatchSingle(pattern, name string) (bool, error) {
	return path.Match(pattern, name)
}

// ---- corpus generation ----------------------------------------------------

// diffPatterns is the curated edge-case set: leading/middle/trailing **,
// consecutive **, ** alone, empty segments, ? and [] mixed with **, class
// patterns that contain ** as a raw substring, and malformed patterns.
var diffPatterns = []string{
	// ** shapes
	"**", "*", "***", "****", "a**", "**a", "/**", "a/**", "a/**/b",
	"**/**", "a/**/**/b", "a/***b", "?/**", "/**?", "a/**?",
	"[a-c]/**", "**/[a-c]", "a/**/[x-z]b?", "[]**", "**[]",
	"[**]", "[a**]", "a/**/**", "**a/**b", "secrets/**", "odd/**",
	".env*", "docs/**", "a/**/b/**/c", "**/**/**", "x/**/y/**/z",
	// malformed (path.Match ErrBadPattern -> old code: no match)
	"[", "[]]", "[a-]", "[-a]", "[a", `a\`, `[\]`, "[^]", "[z-a]",
	"a[b", "[a**", "**[", "[]**[", "[^", "[a-c",
	// plain globs (no **): path.Match semantics, kept as path.Match
	"a?c", "?", "[a-c]", "[^a-c]", "[a/]", "[^/]", `[\\]]`, `a\*b`,
	"a\\b", "src/*.go", "a*b*c", "?*?", "[abc]-*",
}

// diffNames is the curated name set: separators, empty segments, class
// characters, escapes, and the shapes the corpus cases judge.
var diffNames = []string{
	"", "a", "b", "ab", "a/b", "/a", "a/", "//", "a//b", "/a/b",
	".", "..", "a.b", "x", "ax", "xa", "axb", "a-b", "-a", "a-",
	"[", "]", "[]", "[a]", "[a-c]", "a[b", "secrets/key.pem",
	"secrets/a/b.txt", "odd/tasks/x.md", ".env.local", "docs/a/b.md",
	"src/main.go", "a\\b", `\`, `a\`, "a*b", "*", "?", "[x-z]b?",
	"zone a.txt", "A/B", "ab/", "/ab",
}

// generatedDiffPatterns adds every pattern up to length 3 over the glob
// metacharacter alphabet and every pattern up to length 2 over the extended
// alphabet (class, escape, negation characters). Deterministic: no RNG.
func generatedDiffPatterns() []string {
	var out []string
	alphabet := []byte{'a', '/', '*', '?'}
	extended := []byte{'a', '/', '*', '?', '[', ']', '-', '^', '\\'}
	var gen func(prefix []byte, maxLen int, alpha []byte)
	gen = func(prefix []byte, maxLen int, alpha []byte) {
		if len(prefix) > 0 {
			out = append(out, string(prefix))
		}
		if len(prefix) == maxLen {
			return
		}
		for _, c := range alpha {
			gen(append(prefix, c), maxLen, alpha)
		}
	}
	gen(nil, 3, alphabet)
	gen(nil, 2, extended)
	return out
}

// generatedDiffNames adds every name up to length 3 over {a,/,b} and up to
// length 2 over {a,/,[,],-}. Deterministic: no RNG.
func generatedDiffNames() []string {
	var out []string
	var gen func(prefix []byte, maxLen int, alpha []byte)
	gen = func(prefix []byte, maxLen int, alpha []byte) {
		if len(prefix) > 0 {
			out = append(out, string(prefix))
		}
		if len(prefix) == maxLen {
			return
		}
		for _, c := range alpha {
			gen(append(prefix, c), maxLen, alpha)
		}
	}
	gen(nil, 3, []byte{'a', '/', 'b'})
	gen(nil, 2, []byte{'a', '/', '[', ']', '-'})
	return out
}

// ---- the differential ------------------------------------------------------

func TestCompiledGlobDifferentialAgainstPathMatchReference(t *testing.T) {
	patterns := append(append([]string{}, diffPatterns...), generatedDiffPatterns()...)
	names := append(append([]string{}, diffNames...), generatedDiffNames()...)

	// Compile every pattern once, exactly as Compile does for a manifest.
	compiled := make([]compiledGlob, len(patterns))
	for i, p := range patterns {
		compiled[i] = compileGlob(p)
	}

	mismatches := 0
	for i, pattern := range patterns {
		for _, name := range names {
			want := referenceGlobMatch(pattern, name)
			got := compiled[i].match(name)
			if want != got {
				mismatches++
				if mismatches <= 20 {
					t.Errorf("glob differential: pattern %q name %q: reference=%v compiled=%v",
						pattern, name, want, got)
				}
			}
		}
	}
	if mismatches > 0 {
		t.Fatalf("%d mismatches between the single-pass matcher and the "+
			"path.Match-based reference over %d patterns x %d names",
			mismatches, len(patterns), len(names))
	}
	t.Logf("differential: %d patterns x %d names agree", len(patterns), len(names))
}

// TestCompiledGlobDifferentialThroughCheckPaths pins the same equivalence
// through the public interface: a deny_paths rule built from each pattern
// denies exactly the names the reference matcher matches, and the violation
// shape is the existing one.
func TestCompiledGlobDifferentialThroughCheckPaths(t *testing.T) {
	patterns := append(append([]string{}, diffPatterns...), generatedDiffPatterns()...)
	names := append(append([]string{}, diffNames...), generatedDiffNames()...)

	for _, pattern := range patterns {
		rules := []Rule{{Pattern: pattern}}
		compiled := Compile(nil, rules)
		for _, name := range names {
			want := referenceGlobMatch(pattern, name)
			vs := compiled.CheckPaths([]string{name})
			if want && len(vs) != 1 {
				t.Fatalf("pattern %q name %q: reference matches, compiled CheckPaths yielded %d violations", pattern, name, len(vs))
			}
			if !want && len(vs) != 0 {
				t.Fatalf("pattern %q name %q: reference does not match, compiled CheckPaths yielded %+v", pattern, name, vs)
			}
			if want && len(vs) == 1 {
				v := vs[0]
				if v.Code != "deny_path" || v.Pattern != pattern || v.Input != name ||
					v.Boundary != "boundaries.deny_paths[0]" || v.Rule != "deny_paths[0]" {
					t.Fatalf("pattern %q name %q: violation shape changed: %+v", pattern, name, v)
				}
			}
		}
	}
}
