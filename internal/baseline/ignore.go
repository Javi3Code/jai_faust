package baseline

// The ignore mechanism of the content identity (faust-content-identity S4):
// a documented subset of gitignore semantics, implemented here — not through
// a git invocation — so the identity is the same on every machine, with or
// without a git binary, and never depends on VCS internals. What ships is
// exactly this, and SPEC §4.3 and the served limits say the same:
//
//   - `.gitignore` files are read from the repository root and from every
//     subdirectory (never from `.git`, and there is no global
//     `core.excludesFile`);
//   - blank lines and lines starting with `#` are skipped;
//   - a trailing `/` makes the pattern match directories only;
//   - a leading `/`, or a separator in the middle, anchors the pattern to the
//     directory of the `.gitignore` that carries it; otherwise the pattern
//     matches the basename of a path at any depth;
//   - `*` and `?` match within one path component, and a `**` component
//     matches zero or more components; character classes (`[...]`) and
//     backslash escapes are not part of the subset and are matched literally;
//   - a leading `!` negates: rules are evaluated from the repository root
//     down to the file's directory, in file order, and the last matching rule
//     wins; as in git itself, a negation cannot re-include a path under a
//     directory an earlier rule already excluded;
//   - trailing whitespace is significant: patterns are matched verbatim.

import (
	"errors"
	"os"
	"path"
	"strings"
)

// ignoreRule is one parsed .gitignore pattern.
type ignoreRule struct {
	negate   bool
	dirOnly  bool
	anchored bool
	// dir is the repo-relative directory of the .gitignore that carries the
	// rule ("" for the repository root).
	dir   string
	parts []string
}

// ignoreSet holds the rules of every .gitignore read so far, keyed by the
// repo-relative directory that carries the file.
type ignoreSet struct {
	byDir map[string][]ignoreRule
}

// loadDir reads the .gitignore of one directory (if any) into the set. An
// unreadable file is an error: the identity fails closed rather than guessing
// which rules apply.
func (s *ignoreSet) loadDir(dirRel, absDir string) error {
	data, err := os.ReadFile(absDir + string(os.PathSeparator) + ".gitignore")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var rules []ignoreRule
	for _, line := range strings.Split(string(data), "\n") {
		if r, ok := parseIgnoreLine(line); ok {
			r.dir = dirRel
			rules = append(rules, r)
		}
	}
	s.byDir[dirRel] = rules
	return nil
}

// active returns every rule that applies to an entry whose parent directory
// is dirRel: the root's rules and those of every ancestor directory, in order
// root-first, so the last match wins.
func (s *ignoreSet) active(dirRel string) []ignoreRule {
	var out []ignoreRule
	out = append(out, s.byDir[""]...)
	if dirRel == "." || dirRel == "" {
		return out
	}
	comps := strings.Split(dirRel, "/")
	for i := range comps {
		out = append(out, s.byDir[strings.Join(comps[:i+1], "/")]...)
	}
	return out
}

// ignored reports whether rel is ignored under the given rules: the last
// matching rule wins, negation included.
func (s *ignoreSet) ignored(rel string, isDir bool, rules []ignoreRule) bool {
	ignored := false
	for _, r := range rules {
		if r.matches(rel, isDir) {
			ignored = !r.negate
		}
	}
	return ignored
}

// matches reports whether the rule matches rel (a slash-separated path
// relative to the repository root).
func (r ignoreRule) matches(rel string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}
	if r.anchored {
		prefix := r.dir
		if prefix == "" {
			prefix = "."
		}
		target := rel
		if prefix != "." {
			if !strings.HasPrefix(rel, prefix+"/") {
				return false
			}
			target = strings.TrimPrefix(rel, prefix+"/")
		}
		return matchGlob(r.parts, strings.Split(target, "/"))
	}
	// Unanchored: the pattern matches the basename at any depth (a directory
	// match skips its subtree before its children are ever examined).
	return matchGlob(r.parts, strings.Split(path.Base(rel), "/"))
}

// matchGlob matches pattern components against path components: `**` matches
// zero or more components, everything else matches exactly one (via
// matchSegment).
func matchGlob(pat, parts []string) bool {
	if len(pat) == 0 {
		return len(parts) == 0
	}
	if pat[0] == "**" {
		for i := 0; i <= len(parts); i++ {
			if matchGlob(pat[1:], parts[i:]) {
				return true
			}
		}
		return false
	}
	if len(parts) == 0 {
		return false
	}
	if !matchSegment(pat[0], parts[0]) {
		return false
	}
	return matchGlob(pat[1:], parts[1:])
}

// matchSegment matches one pattern against one path component. `*` matches
// zero or more characters within the component and `?` exactly one; `**`
// never reaches here (matchGlob handles it), character classes and escapes
// are not part of the subset and are matched literally.
func matchSegment(pat, name string) bool {
	for {
		if pat == "" {
			return name == ""
		}
		switch pat[0] {
		case '*':
			// A run of `*` inside a segment behaves as a single `*`: the
			// recursion consumes each one against the same component.
			for i := 0; i <= len(name); i++ {
				if matchSegment(pat[1:], name[i:]) {
					return true
				}
			}
			return false
		case '?':
			if name == "" {
				return false
			}
			pat = pat[1:]
			name = name[1:]
		default:
			if name == "" || name[0] != pat[0] {
				return false
			}
			pat = pat[1:]
			name = name[1:]
		}
	}
}

// parseIgnoreLine parses one .gitignore line into a rule. The second result
// is false for blank lines and comments.
func parseIgnoreLine(line string) (ignoreRule, bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}
	var r ignoreRule
	if strings.HasPrefix(line, "!") {
		r.negate = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if strings.HasPrefix(line, "/") {
		r.anchored = true
		line = strings.TrimPrefix(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}
	if strings.Contains(line, "/") {
		r.anchored = true
	}
	r.parts = strings.Split(line, "/")
	return r, true
}
