package guard

// compiled.go — the per-invocation compiled boundary rules
// (faust-scalability-pass T2/S2+S3+S5-guard).
//
// Compile freezes the manifest boundary rules ONCE per guard invocation:
// deny_commands entries are tokenized once (normalizeCommand + Fields),
// deny_paths patterns are pre-parsed once — including the single-pass **
// matcher (S3) — and the declared pre-tool limits are captured once. The
// batch surface (`--stage pre-tool --batch`) builds one Compiled before its
// JSONL loop and judges every line through it; verdicts and envelopes stay
// byte-identical to the per-line rebuild the old code did (the existing
// guard suite, the 87-case red-team corpus and the redteam pins pass
// unedited — the differential and characterization tests pin the
// equivalence).
//
// S5 (root memo): one Compiled also carries the invocation-scoped path
// memo — the resolved repo roots and the symlink-resolved path forms — so
// the EvalSymlinks calls and ancestor walks of insideRepo/resolveExistingPath
// run once per distinct path per invocation instead of once per token per
// line. The memo is a field of Compiled, never process-global: every
// invocation (and every test with a hermetic temp repo or HOME) gets a
// fresh one, so a memo can never go stale across invocations.
//
// Invariant 9: none of this spawns, writes or reaches the network; it is
// the same pure read the old per-line rebuild did, done once.

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Compiled is the compiled form of the manifest boundary rules for one
// guard invocation: pre-tokenized deny_commands entries, pre-parsed
// deny_paths patterns, the declared limits captured once, and the
// invocation-scoped path memo. Build it with Compile; the exported Check*
// functions delegate to it so there is exactly one judging implementation.
type Compiled struct {
	denyCommands []compiledCommandRule
	denyPaths    []compiledPathRule
	limits       []string
	resolver     pathResolver
}

// compiledCommandRule is one deny_commands entry with its tokens computed
// once (the old CheckCommands re-tokenized every entry per command line).
type compiledCommandRule struct {
	tokens  []string
	pattern string
	why     string
}

// compiledPathRule is one deny_paths entry with its pattern pre-parsed once.
type compiledPathRule struct {
	pattern string
	why     string
	glob    compiledGlob
}

// Compile builds the compiled rules once: every deny_commands entry is
// normalized and tokenized, every deny_paths pattern is pre-parsed (the
// single-pass ** matcher for patterns containing **, path.Match kept for
// the rest), and the declared limits are captured once for the invocation.
func Compile(denyCommands, denyPaths []Rule) *Compiled {
	c := &Compiled{
		limits:   PreToolLimits(),
		resolver: newPathResolver(),
	}
	for _, r := range denyCommands {
		c.denyCommands = append(c.denyCommands, compiledCommandRule{
			tokens:  strings.Fields(normalizeCommand(r.Pattern)),
			pattern: r.Pattern,
			why:     r.Why,
		})
	}
	for _, r := range denyPaths {
		c.denyPaths = append(c.denyPaths, compiledPathRule{
			pattern: r.Pattern,
			why:     r.Why,
			glob:    compileGlob(r.Pattern),
		})
	}
	return c
}

// Limits returns the declared pre-tool limits, captured once per compiled
// invocation (S2): the batch surface serves them per line from this single
// capture instead of rebuilding them per line.
func (c *Compiled) Limits() []string { return c.limits }

// CheckCommands checks one command line against the compiled deny_commands
// entries: the same token-prefix rule as the old CheckCommands, with the
// entry tokens precomputed at compile time.
func (c *Compiled) CheckCommands(cmdline string) []Violation {
	cmdTokens := strings.Fields(normalizeCommand(cmdline))
	var violations []Violation
	for i, rule := range c.denyCommands {
		if len(rule.tokens) == 0 {
			continue
		}
		if tokenPrefixMatch(cmdTokens, rule.tokens) {
			boundary := fmt.Sprintf("boundaries.deny_commands[%d]", i)
			violations = append(violations, Violation{
				Code:     "deny_command",
				Pattern:  rule.pattern,
				Input:    cmdline,
				Boundary: boundary,
				Rule:     fmt.Sprintf("deny_commands[%d]", i),
				Reason:   commandReason(boundary, rule.why),
			})
		}
	}
	return violations
}

// CheckPaths checks file paths (repo-relative) against the compiled
// deny_paths entries: the same glob match as the old CheckPaths, with the
// patterns pre-parsed at compile time.
func (c *Compiled) CheckPaths(paths []string) []Violation {
	var violations []Violation
	for _, p := range paths {
		for j, rule := range c.denyPaths {
			if rule.glob.match(p) {
				boundary := fmt.Sprintf("boundaries.deny_paths[%d]", j)
				violations = append(violations, Violation{
					Code:     "deny_path",
					Pattern:  rule.pattern,
					Input:    p,
					Boundary: boundary,
					Rule:     fmt.Sprintf("deny_paths[%d]", j),
					Reason:   pathReason(boundary, rule.why),
				})
			}
		}
	}
	return violations
}

// CheckCommandLine judges ONE command line against both sides of boundaries
// through the compiled rules: the always-blocked tier fires first and
// deny-wins, then the T4 normalization (pretool.go) judges every segment.
// Same verdicts as the old CheckCommandLine — the tier, the normalization
// and both boundary sides are the same code, with the rules precompiled.
func (c *Compiled) CheckCommandLine(cmdline, repoRoot string) []Violation {
	if tv := CheckAlwaysBlockedCommand(cmdline, repoRoot); len(tv) > 0 {
		return tv
	}
	return judgePreToolLine(cmdline, c, repoRoot, 0)
}

// commandLinePaths extracts the lexical path tokens a command line names
// (S50) through the compiled invocation: the same quote-aware scan, redirect
// classification and repo reduction as the exported CommandLinePaths, with
// the repo roots and symlink resolutions memoized for the invocation (S5).
func (c *Compiled) commandLinePaths(cmdline, repoRoot string) []string {
	tokens := tokenizeCommandLine(cmdline)
	var paths []string
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if strings.HasPrefix(tok.raw, "-") {
			continue
		}
		if target, hasTarget, isRedirect := redirectTarget(tok.raw); isRedirect {
			if !hasTarget {
				// Detached operator (> file): the target is the next token.
				if i+1 >= len(tokens) {
					continue
				}
				i++
				tgt := tokens[i]
				if harmlessRedirectTarget(unquoteToken(tgt.raw)) {
					continue
				}
				// A `> file` / `>> file` target is a WRITE of that path:
				// judged exactly like any path token the line names.
				paths = append(paths, c.judgePathToken(tgt, repoRoot)...)
				continue
			}
			if harmlessRedirectTarget(target) {
				continue
			}
			// An attached target (>file) is not a standalone token: judge
			// it as the write path it is.
			paths = append(paths, c.judgeRawPath(target, strings.ContainsAny(unquoteToken(target), " \t\n"), repoRoot)...)
			continue
		}
		paths = append(paths, c.judgePathToken(tok, repoRoot)...)
	}
	return paths
}

// judgePathToken judges one command-line token as a path token through the
// compiled invocation (the rules documented on CommandLinePaths).
func (c *Compiled) judgePathToken(tok token, repoRoot string) []string {
	if strings.HasPrefix(tok.raw, "-") {
		return nil
	}
	return c.judgeRawPath(tok.raw, tok.quotedSpace, repoRoot)
}

// judgeRawPath judges one path string (a command-line token or an attached
// redirect target) through the compiled invocation: unquote run by run,
// strip a leading `./`, judge quoted-whitespace strings as BOTH the whole
// string and its inner pieces, and reduce every candidate through judgeToken.
func (c *Compiled) judgeRawPath(raw string, quotedSpace bool, repoRoot string) []string {
	t := unquoteToken(raw)
	t = strings.TrimPrefix(t, "./")
	if t == "" {
		return nil
	}
	candidates := []string{t}
	if quotedSpace {
		candidates = append(candidates, strings.Fields(t)...)
	}
	var paths []string
	for _, cand := range candidates {
		if cand == "" {
			continue
		}
		if rel, ok := c.judgeToken(cand, repoRoot); ok {
			paths = append(paths, rel)
		}
	}
	return paths
}

// judgeToken reduces one candidate path token to the repo-relative form the
// gate judges, or reports that the token is not the repo's boundary: `~/`
// expansion, lexical cleaning of relative tokens joined with the memoized
// absolute repo root, and the insideRepo check through the memoized
// resolver (S5).
func (c *Compiled) judgeToken(cand, repoRoot string) (string, bool) {
	if strings.HasPrefix(cand, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			// Home unresolvable: the token stays unjudged, as today.
			return "", false
		}
		cand = filepath.Join(home, cand[2:])
	}
	if !filepath.IsAbs(cand) {
		cand = filepath.Clean(cand)
		rs := c.resolver.rootsFor(repoRoot)
		if !rs.ok {
			return "", false
		}
		cand = filepath.Join(rs.roots[0], cand)
	}
	return c.resolver.insideRepo(cand, repoRoot)
}

// ---- S5: the invocation-scoped path memo ----------------------------------

// pathResolver memoizes, for one guard invocation: the candidate roots of
// each repoRoot (the cleaned absolute form and its symlink-resolved form)
// and the symlink-resolved form of each path token. The same cwd within one
// invocation resolves the same way, so the EvalSymlinks calls and ancestor
// walks run once per distinct input instead of once per token per line.
type pathResolver struct {
	roots    map[string]rootSet
	resolved map[string]string
}

// rootSet is the memoized root set for one repoRoot: ok=false when the
// root cannot be made absolute (the old insideRepo returned no roots then).
type rootSet struct {
	roots []string
	ok    bool
}

func newPathResolver() pathResolver {
	return pathResolver{
		roots:    map[string]rootSet{},
		resolved: map[string]string{},
	}
}

// rootsFor returns the candidate roots for repoRoot: the cleaned absolute
// form first, then the symlink-resolved form when it resolves (a /var ->
// /private/var style temp-dir alias is judged as what it points at). The
// result is memoized per invocation.
func (r *pathResolver) rootsFor(repoRoot string) rootSet {
	if rs, ok := r.roots[repoRoot]; ok {
		return rs
	}
	rs := rootSet{}
	rootAbs, err := filepath.Abs(repoRoot)
	if err != nil {
		rs.ok = false
	} else {
		rs.roots = []string{filepath.Clean(rootAbs)}
		if resolved, err := filepath.EvalSymlinks(rootAbs); err == nil {
			rs.roots = append(rs.roots, filepath.Clean(resolved))
		}
		rs.ok = true
	}
	r.roots[repoRoot] = rs
	return rs
}

// insideRepo reports whether a path falls inside repoRoot and, when it
// does, returns its repo-relative form — the old insideRepo semantics, with
// the roots and the symlink resolution memoized for the invocation. Both
// the raw and the symlink-resolved repo root are considered; the form the
// path RESOLVES to is judged when it resolves elsewhere; when the resolved
// form leaves the repo while the token as written stays inside, the written
// form is judged.
func (r *pathResolver) insideRepo(absPath, repoRoot string) (string, bool) {
	abs := filepath.Clean(absPath)
	rs := r.rootsFor(repoRoot)
	if !rs.ok {
		return "", false
	}
	if resolved := r.resolveExistingPath(abs); resolved != abs {
		if rel, ok := relInside(rs.roots, resolved); ok {
			return rel, true
		}
	}
	if rel, ok := relInside(rs.roots, abs); ok {
		return rel, true
	}
	return "", false
}

// relInside returns the path of p relative to the first root that contains
// it; the root itself (".") and anything escaping it ("..") are not inside.
func relInside(roots []string, p string) (string, bool) {
	for _, root := range roots {
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		return rel, true
	}
	return "", false
}

// resolveExistingPath resolves symlinks along a path that may not exist
// yet, memoized per invocation: it resolves the deepest existing ancestor
// and re-appends the remaining components. A path with no existing ancestor
// is cleaned only. Ancestor resolutions are memoized too, so repeated walks
// over the same directory tree (the common batch case) resolve once.
func (r *pathResolver) resolveExistingPath(p string) string {
	if resolved, ok := r.resolved[p]; ok {
		return resolved
	}
	resolved := r.resolveExistingPathUncached(p)
	r.resolved[p] = resolved
	return resolved
}

// resolveExistingPathUncached is the pre-memo resolution: EvalSymlinks on
// the whole path first; on failure, the deepest existing ancestor resolved
// recursively and the remaining components re-appended.
func (r *pathResolver) resolveExistingPathUncached(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	dir := filepath.Dir(p)
	if dir == p || dir == "." || dir == string(filepath.Separator) {
		return filepath.Clean(p)
	}
	return filepath.Join(r.resolveExistingPath(dir), filepath.Base(p))
}

// ---- S3: the single-pass ** matcher ---------------------------------------

// compiledGlob is the pre-parsed form of one deny_paths pattern. The
// semantics are the OLD globMatch semantics, byte-for-byte:
//
//   - the "*" and "**" fast paths (both match every name, including across
//     separators — the old globMatch returned true for both);
//   - patterns containing "**": the literal segment before the first "**"
//     must prefix the name, and the segment after the LAST "**" must match
//     some remainder of the name (the old split-point loop over path.Match)
//     — an empty last segment matches every remainder;
//   - patterns without "**": path.Match, kept as path.Match.
//
// A malformed segment (path.Match ErrBadPattern) matches nothing, as the
// old globMatchSingle did with the error.
type compiledGlob struct {
	pattern    string
	alwaysTrue bool       // the "*" / "**" fast paths
	doubleStar bool       // the pattern contains "**"
	prefix     string     // the literal before the first "**"
	suffix     []globAtom // the atoms of the segment after the last "**"
	suffixBad  bool       // the suffix is malformed: it matches nothing
}

// compileGlob pre-parses one deny_paths pattern once, at Compile time.
func compileGlob(pattern string) compiledGlob {
	g := compiledGlob{pattern: pattern}
	switch {
	case pattern == "**" || pattern == "*":
		// The old fast paths: both match every name.
		g.alwaysTrue = true
	case strings.Contains(pattern, "**"):
		g.doubleStar = true
		parts := strings.Split(pattern, "**")
		g.prefix = parts[0]
		suffix := parts[len(parts)-1]
		if suffix != "" {
			atoms, ok := parseGlobAtoms(suffix)
			if !ok {
				g.suffixBad = true
			} else {
				g.suffix = atoms
			}
		}
	}
	return g
}

// match reports whether the name matches the pattern, with the old
// globMatch semantics (see compiledGlob).
func (g compiledGlob) match(name string) bool {
	if g.alwaysTrue {
		return true
	}
	if !g.doubleStar {
		// No ** in the pattern: path.Match, kept as path.Match.
		matched, err := path.Match(g.pattern, name)
		return err == nil && matched
	}
	if g.prefix != "" {
		if !strings.HasPrefix(name, g.prefix) {
			return false
		}
		name = name[len(g.prefix):]
	}
	if g.suffixBad {
		// A malformed suffix matches nothing (the old globMatchSingle
		// treated path.Match's ErrBadPattern as no match). Checked
		// BEFORE the empty-suffix case: a failed parse leaves no atoms.
		return false
	}
	if len(g.suffix) == 0 {
		// Empty last segment: every remainder matches (the old
		// len(parts)==2 && parts[1]=="" case, and the split-point loop
		// matching the empty pattern at the end otherwise).
		return true
	}
	return suffixExists(g.suffix, name)
}

// suffixExists reports whether atoms matches SOME suffix of name: the old
// matcher asked path.Match(suffix, name[i:]) for every split point i and
// took the first hit; this answers the same question in one pass over the
// atoms x name grid (S3), with path.Match's exact atom semantics:
//
//   - '*' matches any sequence of non-'/' characters (including none);
//   - '?' matches exactly one non-'/' character (one rune);
//   - a character class matches exactly one rune in its set — a class CAN
//     match '/' (path.Match excludes the separator only for * and ?);
//   - a literal matches one byte (path.Match compares literals byte-wise).
func suffixExists(atoms []globAtom, name string) bool {
	n := len(name)
	// next[k]: atoms[j+1:] matches name[k:]. Row j is built from row j+1
	// right-to-left; the star atom also reads its own row (cur[k+1]).
	next := make([]bool, n+1)
	next[n] = true
	cur := make([]bool, n+1)
	for j := len(atoms) - 1; j >= 0; j-- {
		switch atoms[j].kind {
		case atomStar:
			cur[n] = next[n]
			for k := n - 1; k >= 0; k-- {
				cur[k] = next[k] || (name[k] != '/' && cur[k+1])
			}
		case atomQuestion:
			cur[n] = false
			for k := 0; k < n; k++ {
				r, sz := utf8.DecodeRuneInString(name[k:])
				cur[k] = r != '/' && next[k+sz]
			}
		case atomClass:
			cls := atoms[j].cls
			cur[n] = false
			for k := 0; k < n; k++ {
				r, sz := utf8.DecodeRuneInString(name[k:])
				cur[k] = cls.matches(r) && next[k+sz]
			}
		case atomLiteral:
			c := atoms[j].lit
			cur[n] = false
			for k := 0; k < n; k++ {
				cur[k] = name[k] == c && next[k+1]
			}
		}
		cur, next = next, cur
	}
	for k := 0; k <= n; k++ {
		if next[k] {
			return true
		}
	}
	return false
}

// ---- the glob atom grammar (path.Match's, parsed once) ---------------------

type atomKind uint8

const (
	atomLiteral  atomKind = iota // one literal byte (optionally backslash-escaped)
	atomStar                     // '*'
	atomQuestion                 // '?'
	atomClass                    // '[...]'
)

// globAtom is one parsed atom of a ** -free glob segment.
type globAtom struct {
	kind atomKind
	lit  byte      // atomLiteral: the literal byte
	cls  globClass // atomClass: the character class
}

// globClass is a parsed character class: ranges of runes, optionally
// negated. matches reports whether a rune is in the class, with path.Match's
// semantics (a negated class matches every rune OUTSIDE its ranges, and a
// class can contain '/').
type globClass struct {
	negated bool
	ranges  [][2]rune
}

func (c globClass) matches(r rune) bool {
	in := false
	for _, rng := range c.ranges {
		if rng[0] <= r && r <= rng[1] {
			in = true
			break
		}
	}
	return in != c.negated
}

// parseGlobAtoms parses one ** -free glob segment into atoms with
// path.Match's exact grammar. ok=false mirrors path.Match's ErrBadPattern:
// the old matcher treated a malformed segment as no match for every name,
// and so does this one (the suffixBad flag).
func parseGlobAtoms(s string) (atoms []globAtom, ok bool) {
	i := 0
	for i < len(s) {
		switch s[i] {
		case '*':
			atoms = append(atoms, globAtom{kind: atomStar})
			i++
		case '?':
			atoms = append(atoms, globAtom{kind: atomQuestion})
			i++
		case '[':
			cls, next, ok := parseGlobClass(s, i)
			if !ok {
				return nil, false
			}
			atoms = append(atoms, globAtom{kind: atomClass, cls: cls})
			i = next
		case '\\':
			if i+1 >= len(s) {
				return nil, false // trailing backslash: ErrBadPattern
			}
			atoms = append(atoms, globAtom{kind: atomLiteral, lit: s[i+1]})
			i += 2
		default:
			atoms = append(atoms, globAtom{kind: atomLiteral, lit: s[i]})
			i++
		}
	}
	return atoms, true
}

// parseGlobClass parses the character class starting at s[i] == '[' and
// returns it plus the index just past its closing ']'. It mirrors
// path.Match's matchChunk class parsing and getEsc exactly, including the
// errors: a class must be non-empty, ']' may not open a range, '-' may not
// open or close a range, an escaped character may not end the chunk, and an
// unterminated class is malformed.
func parseGlobClass(s string, i int) (globClass, int, bool) {
	j := i + 1
	cls := globClass{}
	if j < len(s) && s[j] == '^' {
		cls.negated = true
		j++
	}
	nrange := 0
	for {
		if j < len(s) && s[j] == ']' && nrange > 0 {
			j++
			return cls, j, true
		}
		lo, nj, ok := getEscRune(s, j)
		if !ok {
			return globClass{}, 0, false
		}
		hi := lo
		if nj < len(s) && s[nj] == '-' {
			hi, nj, ok = getEscRune(s, nj+1)
			if !ok {
				return globClass{}, 0, false
			}
		}
		cls.ranges = append(cls.ranges, [2]rune{lo, hi})
		nrange++
		j = nj
	}
}

// getEscRune mirrors path.Match's getEsc: one possibly-escaped rune from
// s[i:], with the same error cases — empty chunk, '-' or ']' starting a
// range element, a trailing backslash, an invalid UTF-8 byte, and a range
// element that ends the chunk.
func getEscRune(s string, i int) (r rune, next int, ok bool) {
	if i >= len(s) || s[i] == '-' || s[i] == ']' {
		return 0, 0, false
	}
	if s[i] == '\\' {
		i++
		if i >= len(s) {
			return 0, 0, false
		}
	}
	r, n := utf8.DecodeRuneInString(s[i:])
	if r == utf8.RuneError && n == 1 {
		return 0, 0, false
	}
	next = i + n
	if next >= len(s) {
		return 0, 0, false // getEsc: an empty remainder is ErrBadPattern
	}
	return r, next, true
}
