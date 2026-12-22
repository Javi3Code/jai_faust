// Package guard implements the advisory boundary check (SPEC §3.2, §4.3,
// v2 acceptance criterion 5). It inspects a command line and/or file paths
// against the manifest's boundaries.deny_paths and boundaries.deny_commands
// and reports violations. Guard is advisory by design (L9): the real
// security boundary is the grant (invariant 6), not guard.
//
// The pre-tool stage (T84, S47-S53) judges BOTH sides of boundaries for a
// single command line: deny_commands with the token-prefix rule below, and
// deny_paths against the lexical path tokens the command line itself names
// (CheckCommandLine). It is a lexical gate served before execution, never a
// sandbox and never a shell parser; the verdict declares its limits
// (PreToolLimits) so nobody mistakes it for a guarantee it does not give.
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
	"fmt"
	"strings"
)

// Violation is one boundary violation detected by the guard check.
// Boundary names the exact manifest field the rule came from
// (e.g. boundaries.deny_commands[0], boundaries.deny_paths[2]); it is
// populated by every check and carried by the pre-tool verdict (S51).
// Rule and Reason are the T1 explainability pair: Rule is the stable
// identifier of the manifest field that fired without the boundaries.
// prefix (deny_commands[2], deny_paths[0]); Reason is the
// human/agent-readable explanation, failure-as-instruction text: it names
// the boundary, carries the entry's why when the manifest declares one,
// and states what to do instead. Both are additive (S3): existing fields
// keep their names, types and semantics.
type Violation struct {
	Code     string `json:"code"`
	Pattern  string `json:"pattern"`
	Input    string `json:"input"`
	Boundary string `json:"boundary,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// Rule is one boundary rule as the guard judges it: the manifest pattern
// plus the optional why documentation the manifest may carry for it (T1).
// Why is pure documentation — it never changes matching, it only enriches
// the reason of a violation.
type Rule struct {
	Pattern string
	Why     string
}

// TextLine renders the violation as the one text line every guard mode
// prints (S4): rule, input, pattern, then the reason. One tight line per
// violation, never a dump.
func (v Violation) TextLine() string {
	return fmt.Sprintf("  %s: %s (pattern: %s): %s", v.Rule, v.Input, v.Pattern, v.Reason)
}

// commandReason is the failure-as-instruction reason for a deny_commands
// violation: it names the exact manifest field, carries the entry's why
// when the manifest declares one, and states what to do instead. It is
// text, never a question (S2: the core never prompts).
func commandReason(boundary, why string) string {
	if why != "" {
		return fmt.Sprintf("this command is denied by %s: %s; ask the repo owner or use an allowed command", boundary, why)
	}
	return fmt.Sprintf("this command is denied by %s; ask the repo owner or use an allowed command", boundary)
}

// pathReason is the failure-as-instruction reason for a deny_paths
// violation: it names the exact manifest field, carries the entry's why
// when the manifest declares one, and states what to do instead. It is
// text, never a question (S2: the core never prompts).
func pathReason(boundary, why string) string {
	if why != "" {
		return fmt.Sprintf("this path is denied by %s: %s; ask the repo owner or use an allowed path", boundary, why)
	}
	return fmt.Sprintf("this path is denied by %s; ask the repo owner or use an allowed path", boundary)
}

// CheckCommands checks a single command line against deny_commands entries.
// Matching uses the token-prefix normalized rule (SPEC §3.2): whitespace
// runs collapse into single spaces, the command is split into tokens, and
// an entry matches when its tokens are a prefix of the command's tokens.
// This is not a shell parser and does not defeat reordered flags; it is
// advisory against accidents and agent mistakes, not against a malicious
// manifest author (SPEC §10, risk 2).
func CheckCommands(cmdline string, denyCommands []Rule) []Violation {
	return Compile(denyCommands, nil).CheckCommands(cmdline)
}

// CheckPaths checks file paths (repo-relative) against deny_paths entries.
// Each path is matched against each glob pattern. Patterns use standard
// glob syntax: * matches within a path component, ** matches across
// components, ? matches one character.
func CheckPaths(paths []string, denyPaths []Rule) []Violation {
	return Compile(nil, denyPaths).CheckPaths(paths)
}

// CheckCommandLine judges ONE command line against both sides of
// boundaries (the pre-tool stage, S49): deny_commands with the existing
// token-prefix rule, and deny_paths against the lexical path tokens the
// command line names. It executes nothing, writes nothing, and reaches no
// network (invariant 9); the same bytes with the same manifest always
// produce the same verdict.
//
// The always-blocked tier (T3, S5-S6) fires FIRST and deny-wins: a command
// line matching a hardcoded tier shape short-circuits here with the tier
// violations, so deny_commands and deny_paths are never consulted and no
// manifest content can allow a tier command. The tier check reads no manifest
// beyond what this verdict path already loaded.
//
// The line is then judged through the T4 lexical normalization (pretool.go):
// chaining split (strictest wins — every segment is judged, deny if ANY
// segment denies), wrapper unwrap (depth 1: env/nice/time/exec/command and
// one level of a carrier from the carrier table — sh/bash -c/-lc,
// zsh/dash/ksh/fish -c, python3 -c, node -e; both carrier and inner line
// judged; a carrier nested beyond that bound is refused fail-closed, T10a),
// named fail-closed refusals for the constructs the code cannot judge lexically
// (unjudgeable_*, including the escaped-quote class of T10b), and redirect
// classification (> file targets are WRITEs of that path; /dev/null and fd
// duplications are harmless). The tier fires on every judged line — carrier,
// segment and unwrapped inner — before that line's boundaries, so no wrapper,
// chain or carrier hides a tier command.
//
// repoRoot is the repository the gate guards: relative tokens are judged
// as repo-relative paths, and absolute tokens are judged only when they
// fall inside repoRoot (outside the repo is not the repo's boundary).
func CheckCommandLine(cmdline string, denyCommands, denyPaths []Rule, repoRoot string) []Violation {
	return Compile(denyCommands, denyPaths).CheckCommandLine(cmdline, repoRoot)
}

// CommandLinePaths extracts the lexical path tokens a command line names
// (S50), in token order, as repo-relative paths:
//
//   - the line is scanned into tokens quote-aware WITHOUT a prior whole-line
//     normalization: whitespace inside quotes is preserved verbatim, so
//     `cat "zone<TAB>a.txt"` is judged as the exact quoted token, never as
//     the collapsed `zone a.txt`; a single- or double-quoted run is part of
//     one token, so whitespace inside quotes does not split a path
//     (`cat "secrets/a b.txt"` is one argument, not two);
//   - a token starting with `-` is not a path;
//   - the token's quoted runs are unquoted run by run, the way the shell
//     reads adjacent quoted runs: `"secrets/key""pem"` is `secrets/key.pem`,
//     then a leading `./` is stripped;
//   - a leading `~/` is expanded through the user's home directory
//     (os.UserHomeDir) and the result is judged as an absolute path, so a
//     home inside the repo is judged; when the home directory cannot be
//     resolved the token stays unjudged;
//   - a quoted token that contains whitespace is judged as BOTH the whole
//     token and its inner whitespace-separated pieces, so
//     `sh -c "cat secrets/x"` is denied on the inner path. No other
//     interpretation.
//   - a relative token has its `..` and `.` components collapsed lexically
//     (filepath.Clean) before anything else, so `other/../secrets/key.pem`
//     is judged as `secrets/key.pem`; this is lexical cleaning, not shell
//     parsing.
//   - every candidate is then judged against the repo root through symlink
//     resolution: an alias into a denied directory is denied as what it
//     points at. A token that does not exist yet behaves as before —
//     resolution only rewrites symlinked components, so nothing fails and
//     nothing is falsely denied.
//   - an absolute token is judged only when it falls inside repoRoot, and is
//     then reduced to its repo-relative form; a token outside the repo is
//     not judged (it is not the repo's boundary).
//
// Redirect classification (T4): a redirection operator token ([fd][&]> or
// [fd][&]>>, e.g. >, >>, 2>, &>, 1>>) is not a path. Its target — attached
// (>file) or the following token (> file) — is a WRITE of that path and is
// judged exactly like any path token the line names; /dev/null and fd
// duplications (2>&1, >&2) are harmless and produce no path.
//
// Declared limits (S50/T4): this is not a shell parser. $VAR, command
// substitution and process substitution are REFUSED with a named rule (they
// are no longer silent misses), but shell-expanded globs are not expanded:
// paths built at runtime by globbing are invisible to the gate; backslash
// escapes are not interpreted (an escaped space or character splits a path
// into tokens the gate cannot rejoin); and a quote that never closes is
// taken literally. Every entry names a concrete class of miss — none is
// vague hedging, and none states a miss that has been closed.
func CommandLinePaths(cmdline, repoRoot string) []string {
	return Compile(nil, nil).commandLinePaths(cmdline, repoRoot)
}

// token is one whitespace-delimited command-line token after quote-aware
// scanning. quotedSpace records that the token contained a quoted run with
// whitespace inside it — whitespace plain splitting would have cut.
type token struct {
	raw         string
	quotedSpace bool
}

// tokenizeCommandLine splits a command line into tokens, quote-aware:
// whitespace outside quotes separates tokens; a single- or double-quoted
// run is part of one token, so whitespace inside quotes does not split it.
// A quote that never closes runs to the end of the line and stays literal.
// This is lexical scanning, not shell parsing: backslash escapes, $VAR and
// command substitution are not interpreted.
func tokenizeCommandLine(s string) []token {
	var tokens []token
	var cur strings.Builder
	inToken := false
	quotedSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' || c == '\'' {
			// Quoted run: consume through the matching closing quote.
			quote := c
			cur.WriteByte(c)
			inToken = true
			i++
			for ; i < len(s); i++ {
				cur.WriteByte(s[i])
				if isSpaceByte(s[i]) {
					quotedSpace = true
				}
				if s[i] == quote {
					break
				}
			}
			continue
		}
		if isSpaceByte(c) {
			if inToken {
				tokens = append(tokens, token{raw: cur.String(), quotedSpace: quotedSpace})
				cur.Reset()
				inToken = false
				quotedSpace = false
			}
			continue
		}
		cur.WriteByte(c)
		inToken = true
	}
	if inToken {
		tokens = append(tokens, token{raw: cur.String(), quotedSpace: quotedSpace})
	}
	return tokens
}

// isSpaceByte reports the whitespace characters a command line separates on.
func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}

// unquoteToken joins a token's quoted runs the way the shell reads adjacent
// quoted runs: a quoted run contributes its inner bytes and the quotes
// disappear, so `"secrets/key""pem"` is `secrets/key.pem` and a trailing
// empty run (`"secrets/key.pem""`) changes nothing. A quote that never
// closes stays literal (declared limit): the remainder of the token, from
// the opening quote, is kept verbatim, so the path it opens is not seen.
// A token without quotes is returned unchanged.
func unquoteToken(tok string) string {
	if !strings.ContainsAny(tok, `"'`) {
		return tok
	}
	var b strings.Builder
	i := 0
	for i < len(tok) {
		c := tok[i]
		if c != '"' && c != '\'' {
			b.WriteByte(c)
			i++
			continue
		}
		j := i + 1
		for j < len(tok) && tok[j] != c {
			j++
		}
		if j < len(tok) {
			b.WriteString(tok[i+1 : j])
			i = j + 1
		} else {
			// Unclosed quote: literal from the opening quote to end of token.
			b.WriteString(tok[i:])
			i = len(tok)
		}
	}
	return b.String()
}

// PreToolLimits returns the limits the pre-tool verdict declares in its
// `limits` field (S50/S51, updated by T4). Every entry states only what is
// still true after the T4 normalization — wrappers are unwrapped one level,
// chaining is split (strictest wins), redirections are classified, and the
// unjudgeable constructs are refused with a named rule instead of degrading
// to a silent miss — and none is vague hedging: each names a concrete class
// of miss that is STILL open. The gate is lexical, it is not a sandbox, it
// is not a shell parser, and jai_faust never wraps, spawns or kills the process —
// it serves the verdict and the harness decides.
func PreToolLimits() []string {
	return []string{
		"lexical gate, not a sandbox: jai_faust judges the tokens the command line names and nothing else",
		"not a shell parser: nothing is executed and nothing is expanded — constructs jai_faust cannot judge lexically are refused with a named rule (unjudgeable_*) and never allowed (fail-closed)",
		"variable expansion ($VAR, ${VAR}), command substitution $(...) and backticks are refused with a named rule, so a path built from a variable or a substitution is refused, not judged",
		"shell-expanded globs are not expanded: a path built at runtime by globbing (ls sec*ets/key.pem) is invisible to the gate",
		"backslash escapes are not interpreted: an escaped quote inside a quoted run is refused with a named rule (unjudgeable_escaped_quote, T10b), but a path with an escaped space (secrets/a\\ b.txt) or another escaped character still splits into tokens the gate cannot rejoin",
		"a quote that never closes is taken literally: the path it opens is not seen",
		"case-insensitive or normalization-insensitive filesystems are invisible: the glob matches bytes, so it cannot see that ZONE/x and zone/x are one file there — a denied zone/** does not judge `cat ZONE/x` on such a filesystem",
		"wrapper prefixes are unwrapped one level and judged (env, env VAR=x, nice, time, exec, command, and one level of a carrier from the table — sh -c/bash -lc, zsh -c/dash -c/ksh -c/fish -c, python3 -c, node -e); a carrier nested beyond that one-level bound is refused with a named rule (unjudgeable_nested_carrier) — fail-closed, never allowed; an interpreter outside the table (e.g. ruby -e) is not unwrapped: it is judged as written, so a command hidden behind it is invisible (a declared miss); sudo and xargs are refused with a named rule; but reordered flags remain invisible: git --no-pager push --force does not match a `git push --force` entry",
		"command lines the reader cannot read (over the 1 MiB limit or a read error) fail closed: the verdict is decision deny and exit 5 — unknown never looks clean",
		"jai_faust serves the verdict only: it never wraps, spawns or kills the process — the harness that wires the gate decides",
		"no flag-based escape: a boundary deny is revisable through the committed manifest (or not declaring the boundary); an always_blocked tier command is hardcoded in code and no manifest, grant or flag lifts it",
	}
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
