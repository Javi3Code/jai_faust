package guard

// T4 (S5): lexical, fail-closed pre-tool normalization. Before the manifest
// boundaries are judged, the pre-tool verdict normalizes the command line
// lexically — pure: no execution, no shell parser, no new dependencies:
//
//   - WRAPPER UNWRAP (depth 1, fail-closed beyond): a leading chain of
//     wrapper tokens whose only effect is re-dispatch — env (and env VAR=x
//     assignments), nice, time, exec, command — is stripped, and one level of
//     a CARRIER from the carrier table (unwrapCarriers: sh/bash with
//     -c/-lc, zsh/dash/ksh/fish with -c, python3 -c, node -e — T10b) whose
//     payload is a single quoted run is unwrapped. BOTH the carrier line and
//     the unwrapped line are judged; the inner line of a carrier is itself
//     judged (its chaining split and refusals apply) but is NOT unwrapped
//     again. Judging beats refusing inside the table (T10b): a benign payload
//     (`python3 -c "print(1)"`) allows through the judged inner line, while
//     `zsh -c "<tier command>"` denies through the tier. A carrier outside the
//     table is not unwrapped — it is judged as written (a declared miss).
//     The bound is enforced fail-closed (T10a, S5): when the unwrapped inner
//     line still begins with a carrier the gate cannot unwrap further — a
//     carrier in the table or a wrapper in the declared list — the
//     verdict DENIES with the named rule `unjudgeable_nested_carrier`. A
//     declared limit that lets a tier command through is not a limit, it is
//     a bypass; ordinary commands (no carrier) are unaffected at any depth.
//   - CHAINING SPLIT, STRICTEST WINS: the line is split on &&, ||, ; and |
//     (quote-aware: a chaining operator inside a quoted run does not split)
//     and EVERY segment is judged. The verdict denies if ANY segment denies;
//     violations are carried from each denying segment.
//   - NAMED FAIL-CLOSED REFUSALS: constructs the code cannot judge lexically
//     DENY with a named rule — never allow, never prompt (S5): command
//     substitution $(…) and backticks, process substitution <(…)/>(…),
//     heredocs <<, variable expansion $VAR/${VAR}, eval, sudo, xargs and
//     find -exec, and an escaped quote (\" or \') inside a quoted run
//     (T10b). Each class carries one distinct rule name (unjudgeable_*)
//     and the reason "jai_faust cannot judge this lexically; fail-closed". The
//     escaped-quote reason additionally states the backslash cause — and
//     the refusals are code-enforced like the tier: they fire even with no
//     manifest boundaries at all.
//   - REDIRECT CLASSIFICATION: a `> file` / `>> file` target is a WRITE of
//     that path, judged against deny_paths (and, when the target is attached
//     and so invisible to the tier's token scan, against the tier's path
//     targets); /dev/null, 2>/dev/null, 2>&1 and &> with /dev/null are
//     harmless and produce no path.
//
// The always-blocked tier (T3) still fires FIRST: CheckCommandLine consults
// it on the whole line before any normalization, and every judged line (each
// segment, the carrier, the unwrapped inner) carries its own tier check
// before its boundaries, so no wrapper, chain or carrier can hide a tier
// command from the tier.
//
// Invariant 9: none of this executes, spawns, writes or reaches the network;
// the same bytes with the same manifest always produce the same verdict.

import (
	"strings"
)

// Refusal rule names (S5): one distinct name per unjudgeable class. The old
// declared limits ("$VAR … invisible", "command substitution … invisible")
// become enforced refusals under these names.
const (
	ruleUnjudgeableSubstitution        = "unjudgeable_substitution"
	ruleUnjudgeableProcessSubstitution = "unjudgeable_process_substitution"
	ruleUnjudgeableHeredoc             = "unjudgeable_heredoc"
	ruleUnjudgeableVariableExpansion   = "unjudgeable_variable_expansion"
	ruleUnjudgeableEval                = "unjudgeable_eval"
	ruleUnjudgeableSudo                = "unjudgeable_sudo"
	ruleUnjudgeableXargs               = "unjudgeable_xargs"
	ruleUnjudgeableFindExec            = "unjudgeable_find_exec"
	ruleUnjudgeableNestedCarrier       = "unjudgeable_nested_carrier"
	ruleUnjudgeableEscapedQuote        = "unjudgeable_escaped_quote"
)

// refusalReason is the fixed reason every named refusal carries (S5).
const refusalReason = "jai_faust cannot judge this lexically; fail-closed"

// nestedCarrierReason is the fixed reason the depth-exhausted carrier refusal
// carries (T10a, S5): unlike the lexical-class refusals it also states the
// depth limit and that the gate fails closed on the nested carrier.
const nestedCarrierReason = "jai_faust cannot judge this lexically; fail-closed: " +
	"the unwrap depth limit (1 level) is exhausted and the line still carries " +
	"a nested carrier — the gate refuses instead of allowing a line it cannot judge"

// escapedQuoteReason is the fixed reason the escaped-quote refusal carries
// (T10b, S5): it states the cause — the tokenizer does not interpret
// backslash escapes, so a quoted run containing an escaped quote can never be
// read as the payload it claims to be — and that the gate fails closed.
const escapedQuoteReason = "jai_faust cannot judge this lexically; fail-closed: " +
	"the line contains an escaped quote inside a quoted run — jai_faust does not " +
	"interpret backslash escapes, so the quoted run cannot be read as a " +
	"judgeable payload and the gate refuses instead of allowing a line it " +
	"cannot judge"

// maxUnwrapDepth is the bounded unwrap depth (T4/T10a): ONE level of carrier
// unwrap. Beyond it a carrier is refused fail-closed (S5), never judged
// through — judging through it is what let a tier command hide behind a
// second carrier.
const maxUnwrapDepth = 1

// refusalViolation builds the violation for one named refusal: code and rule
// are both the rule name, pattern is the offending token as written, input is
// the judged segment, and the reason is the fixed fail-closed clause.
// Boundary is empty: a refusal is not a manifest boundary — it is
// code-enforced (S5), like the always-blocked tier.
func refusalViolation(ruleName, pattern, input string) Violation {
	return Violation{
		Code:    ruleName,
		Pattern: pattern,
		Input:   input,
		Rule:    ruleName,
		Reason:  refusalReason,
	}
}

// judgePreToolLine judges one command line through the full T4 normalization:
// the chaining split, then every segment through judgeSegment. depth counts
// sh -c unwrap levels; at depth >= maxUnwrapDepth the line's segments are
// judged WITHOUT further unwrapping, and a segment that still begins with a
// carrier is refused fail-closed (T10a, S5). The boundary rules arrive
// precompiled (c, S2): the same rules the old per-line rebuild produced,
// judged once per invocation instead of once per line.
func judgePreToolLine(line string, c *Compiled, repoRoot string, depth int) []Violation {
	var vs []Violation
	for _, seg := range splitChaining(line) {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		vs = append(vs, judgeSegment(seg, c, repoRoot, depth)...)
	}
	return vs
}

// judgeSegment judges ONE chaining segment: the tier first (deny-wins, T3),
// then the tier path check for attached redirect WRITE targets, then the
// named refusals, then both manifest sides — and when a wrapper was stripped,
// the unwrapped line too (both lines judged). The unwrapped inner line
// recurses through judgePreToolLine at depth+1, so its chaining split and
// refusals apply but its own sh -c carriers are not unwrapped again; when the
// depth bound is exhausted and the segment still begins with a carrier the
// gate cannot unwrap further, the segment is refused fail-closed (T10a, S5).
func judgeSegment(seg string, c *Compiled, repoRoot string, depth int) []Violation {
	// The always-blocked tier fires FIRST on every judged line and deny-wins
	// (T3): a tier segment short-circuits this segment's boundaries.
	if tv := CheckAlwaysBlockedCommand(seg, repoRoot); len(tv) > 0 {
		return tv
	}
	var vs []Violation
	// An attached redirect WRITE target (>path) is invisible to the tier's
	// token scan as a standalone token, so it gets the tier's path check here
	// (a detached target is already a token the tier scans).
	for _, tgt := range attachedRedirectTargets(seg) {
		if v, ok := sensitivePathViolation(resolveTierPath(tgt, repoRoot), tgt, repoRoot); ok {
			vs = append(vs, v)
		}
	}
	vs = append(vs, checkRefusals(seg)...)
	vs = append(vs, c.CheckCommands(seg)...)
	vs = append(vs, c.CheckPaths(c.commandLinePaths(seg, repoRoot))...)
	if inner, ok := unwrapWrapper(seg); ok {
		if depth < maxUnwrapDepth {
			vs = append(vs, judgePreToolLine(inner, c, repoRoot, depth+1)...)
		} else {
			// T10a (S5): the unwrap depth is exhausted and the segment still
			// begins with a carrier (a carrier in the table or a wrapper in
			// the declared list). Judging through it is what let a tier
			// command hide behind a second carrier, so the gate refuses
			// fail-closed instead of allowing an unjudgeable line.
			vs = append(vs, nestedCarrierViolation(seg))
		}
	}
	return vs
}

// splitChaining splits a command line on the chaining operators &&, ||, ;
// and | OUTSIDE quoted runs (quote-aware: `sh -c "a; b"` is one segment —
// the operator inside the quoted run does not split). Backslash escapes are
// not interpreted (declared limit), so `\;` splits like `;`.
func splitChaining(line string) []string {
	var segs []string
	var cur strings.Builder
	i := 0
	for i < len(line) {
		c := line[i]
		if c == '"' || c == '\'' {
			// Quoted run: consume through the matching closing quote; an
			// unclosed quote runs to the end of the line (declared limit).
			cur.WriteByte(c)
			i++
			for ; i < len(line); i++ {
				cur.WriteByte(line[i])
				if line[i] == c {
					i++
					break
				}
			}
			continue
		}
		if strings.HasPrefix(line[i:], "&&") || strings.HasPrefix(line[i:], "||") {
			segs = append(segs, cur.String())
			cur.Reset()
			i += 2
			continue
		}
		if c == ';' || c == '|' {
			segs = append(segs, cur.String())
			cur.Reset()
			i++
			continue
		}
		cur.WriteByte(c)
		i++
	}
	segs = append(segs, cur.String())
	return segs
}

// redispatchTokens are the leading wrapper tokens whose only effect is
// re-dispatch (T4): stripping them cannot change what the line does.
var redispatchTokens = map[string]bool{
	"env": true, "nice": true, "time": true, "exec": true, "command": true,
}

// isEnvAssignment reports whether a token is an `env VAR=x` assignment: an
// identifier (letters, digits, underscore, not starting with a digit) then
// `=`.
func isEnvAssignment(tok string) bool {
	eq := strings.IndexByte(tok, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := tok[i]
		ok := c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(i > 0 && c >= '0' && c <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// isQuotedRun reports whether a token is a single quoted run: it opens and
// closes with the same quote character.
func isQuotedRun(raw string) bool {
	return len(raw) >= 2 && (raw[0] == '"' || raw[0] == '\'') && raw[len(raw)-1] == raw[0]
}

// unwrapCarriers is the single documented table of carriers the unwrap
// recognizes (T10b): each entry maps a carrier head to the flags whose
// single-quoted payload the unwrap reads. Adding a carrier is a one-line
// change here. The table feeds BOTH the unwrap (a listed carrier with an
// unwrappable payload is unwrapped and JUDGED at the same depth budget —
// judging beats refusing: `python3 -c "print(1)"` allows while
// `zsh -c "<tier command>"` denies through the tier) and the T10a
// nested-carrier refusal (a listed carrier beyond the depth bound refuses).
// A carrier OUTSIDE the table (an unlisted interpreter, e.g. `ruby -e`) is
// not unwrapped: it is judged as written and a command hidden behind it
// stays invisible — a declared miss, stated in PreToolLimits and SPEC.
var unwrapCarriers = map[string][]string{
	"sh":      {"-c", "-lc"},
	"bash":    {"-c", "-lc"},
	"zsh":     {"-c"},
	"dash":    {"-c"},
	"ksh":     {"-c"},
	"fish":    {"-c"},
	"python3": {"-c"},
	"node":    {"-e"},
}

// isUnwrapCarrierFlag reports whether flag is one of the carrier's
// unwrappable payload flags in the table.
func isUnwrapCarrierFlag(carrier, flag string) bool {
	for _, f := range unwrapCarriers[carrier] {
		if f == flag {
			return true
		}
	}
	return false
}

// unwrapWrapper strips the leading wrapper chain of one line and reports the
// unwrapped line; ok=false when the line carries no wrapper. The unwrap is
// lexical and ONE level deep: the redispatch chain (env, env VAR=x, nice,
// time, exec, command) is stripped, then a carrier from the carrier table
// (unwrapCarriers) whose payload flag matches and whose payload is a single
// quoted run is unwrapped to its inner string. The
// carrier tokens are never re-examined by the unwrap itself; what happens to
// a line that still carries a carrier once the depth bound is exhausted is
// judgeSegment's fail-closed refusal (T10a, S5), not this function's concern.
func unwrapWrapper(line string) (string, bool) {
	tokens := tokenizeCommandLine(line)
	i := 0
	stripped := false
	for i < len(tokens) {
		head := unquoteToken(tokens[i].raw)
		if redispatchTokens[head] {
			stripped = true
			i++
			if head == "env" {
				for i < len(tokens) && isEnvAssignment(unquoteToken(tokens[i].raw)) {
					i++
				}
			}
			continue
		}
		break
	}
	if i < len(tokens) {
		carrier := unquoteToken(tokens[i].raw)
		flag := ""
		if i+1 < len(tokens) {
			flag = unquoteToken(tokens[i+1].raw)
		}
		if isUnwrapCarrierFlag(carrier, flag) {
			// One level of `<carrier> <payload flag> "…"`: the inner string
			// must be a single quoted run, so the carrier is re-dispatch and
			// nothing else.
			rest := tokens[i+2:]
			if len(rest) == 1 && isQuotedRun(rest[0].raw) {
				if inner := unquoteToken(rest[0].raw); inner != "" {
					return inner, true
				}
			}
		}
	}
	if !stripped {
		return "", false
	}
	var parts []string
	for _, t := range tokens[i:] {
		parts = append(parts, t.raw)
	}
	return strings.Join(parts, " "), true
}

// checkRefusals returns one named refusal per construct the code cannot judge
// lexically (S5): the head-command classes (eval, sudo, xargs, find -exec)
// and the token classes — command substitution $(…) and backticks, process
// substitution <(…)/(…), heredocs <<, variable expansion $VAR/${VAR}. Every
// violation carries the class's distinct rule name and a reason; a refusal
// is never an allow (S5: fail-closed on every verdict path). The escaped-quote
// class (T10b) is a line-level scan, checked first: an escaped quote
// (\" or \') inside a quoted run makes the line unjudgeable.
func checkRefusals(line string) []Violation {
	var vs []Violation
	if esc, ok := escapedQuoteInQuotedRun(line); ok {
		vs = append(vs, escapedQuoteViolation(esc, line))
	}
	tokens := tokenizeCommandLine(line)
	if len(tokens) > 0 {
		head := unquoteToken(tokens[0].raw)
		switch head {
		case "eval":
			vs = append(vs, refusalViolation(ruleUnjudgeableEval, head, line))
		case "sudo":
			vs = append(vs, refusalViolation(ruleUnjudgeableSudo, head, line))
		case "xargs":
			vs = append(vs, refusalViolation(ruleUnjudgeableXargs, head, line))
		case "find":
			for _, t := range tokens[1:] {
				if u := unquoteToken(t.raw); u == "-exec" || u == "-execdir" || u == "-ok" || u == "-okdir" {
					vs = append(vs, refusalViolation(ruleUnjudgeableFindExec, u, line))
					break
				}
			}
		}
	}
	for _, t := range tokens {
		raw := t.raw
		switch {
		case strings.Contains(raw, "$(") || strings.Contains(raw, "`"):
			vs = append(vs, refusalViolation(ruleUnjudgeableSubstitution, raw, line))
		case strings.Contains(raw, "<(") || strings.Contains(raw, ">("):
			vs = append(vs, refusalViolation(ruleUnjudgeableProcessSubstitution, raw, line))
		case strings.Contains(raw, "<<"):
			vs = append(vs, refusalViolation(ruleUnjudgeableHeredoc, raw, line))
		case strings.Contains(raw, "$"):
			vs = append(vs, refusalViolation(ruleUnjudgeableVariableExpansion, raw, line))
		}
	}
	return vs
}

// nestedCarrierViolation builds the violation for a carrier the bounded unwrap
// depth cannot judge further (T10a, S5): code and rule are both the named
// rule, pattern is the carrier head token as written, input is the judged
// segment, and the reason states the depth limit and the fail-closed refusal.
// Boundary is empty: like every refusal, this is code-enforced, not a
// manifest boundary.
func nestedCarrierViolation(seg string) Violation {
	pattern := ""
	if tokens := tokenizeCommandLine(seg); len(tokens) > 0 {
		pattern = unquoteToken(tokens[0].raw)
	}
	return Violation{
		Code:    ruleUnjudgeableNestedCarrier,
		Pattern: pattern,
		Input:   seg,
		Rule:    ruleUnjudgeableNestedCarrier,
		Reason:  nestedCarrierReason,
	}
}

// escapedQuoteInQuotedRun scans one line with the tokenizer's quote state
// machine (a quoted run consumes through the matching closing quote; an
// unclosed run runs to the end of the line) and reports the first escaped
// quote (\" or \') found INSIDE a quoted run, as written. Backslash escapes
// are otherwise not interpreted anywhere in the gate (declared limit), so a
// quoted run that claims an escaped quote is a payload the gate cannot read:
// the carrier form `sh -c "sh -c \"…\""` is the discovered bypass — the
// tokenizer closes the run at the escaped quote, the payload is never a
// single quoted run, no unwrap happens, and the command behind it is judged
// by nobody (T10b). Narrow: a backslash elsewhere (an escaped space in a
// path, `secrets/a\ b.txt`) is not an escaped quote and does not trip it —
// those lines keep today's verdict.
func escapedQuoteInQuotedRun(line string) (string, bool) {
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		if quote == 0 {
			if c == '"' || c == '\'' {
				quote = c
			}
			continue
		}
		if c == '\\' && i+1 < len(line) && (line[i+1] == '"' || line[i+1] == '\'') {
			return line[i : i+2], true
		}
		if c == quote {
			quote = 0
		}
	}
	return "", false
}

// escapedQuoteViolation builds the violation for an escaped quote inside a
// quoted run (T10b, S5): code and rule are both the named rule, pattern is
// the escaped quote as written, input is the judged line, and the reason
// states the backslash cause and the fail-closed refusal. Boundary is empty:
// like every refusal, this is code-enforced, not a manifest boundary.
func escapedQuoteViolation(esc, input string) Violation {
	return Violation{
		Code:    ruleUnjudgeableEscapedQuote,
		Pattern: esc,
		Input:   input,
		Rule:    ruleUnjudgeableEscapedQuote,
		Reason:  escapedQuoteReason,
	}
}

// redirectTarget classifies one token as a redirection operator. The forms
// are [fd][&]>[target]: optional fd digits, the optional & of the `&>` form,
// `>` or `>>`, then an optional ATTACHED target (>file). An attached target
// is returned with hasTarget=true; a detached operator (> file) returns
// hasTarget=false and the caller takes the next token as the target. fd
// duplication (2>&1, >&2) returns the attached target "&1"/"&2" — the caller
// classifies it harmless.
func redirectTarget(raw string) (target string, hasTarget, ok bool) {
	i := 0
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	if i < len(raw) && raw[i] == '&' {
		i++
	}
	if i >= len(raw) || raw[i] != '>' {
		return "", false, false
	}
	i++
	if i < len(raw) && raw[i] == '>' {
		i++
	}
	if i < len(raw) {
		return raw[i:], true, true
	}
	return "", false, true
}

// harmlessRedirectTarget reports whether a redirect target writes nothing the
// gate must judge: /dev/null discards, and an fd duplication (&1, &2, …)
// points at another stream, not a file.
func harmlessRedirectTarget(t string) bool {
	if t == "/dev/null" {
		return true
	}
	if strings.HasPrefix(t, "&") && len(t) > 1 {
		for i := 1; i < len(t); i++ {
			if t[i] < '0' || t[i] > '9' {
				return false
			}
		}
		return true
	}
	return false
}

// attachedRedirectTargets returns the redirect targets attached to their
// operator (>path, 2>path, &>path): these are invisible to the tier's token
// scan as standalone tokens, so the pre-tool normalization gives them the
// tier's path check. Detached targets (> path) are tokens the tier already
// scans.
func attachedRedirectTargets(line string) []string {
	var targets []string
	for _, tok := range tokenizeCommandLine(line) {
		if tgt, has, ok := redirectTarget(tok.raw); ok && has {
			targets = append(targets, tgt)
		}
	}
	return targets
}
