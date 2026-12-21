package guard

// The always-blocked tier (T3, S5-S6): command shapes and path targets that
// NO manifest, NO grant and NO flag can ever allow. The tier is hardcoded in
// this file — it is not in jai_faust.yml, not in the machine config, and not in
// grants.yml — so it cannot be edited through the very surfaces it protects
// (the safety-guard-inoX lesson: "if it lived in the rules file, the
// protection list could be edited through itself"). There is no config path
// that disables, extends or shrinks it: CheckAlwaysBlockedCommand and
// CheckAlwaysBlockedPath take no manifest, rules or config parameter, and a
// manifest that tries to allow a tier command changes nothing (deny-wins).
//
// The tier fires BEFORE the manifest boundaries are consulted on every guard
// verdict path (--stage pre-tool, --stdin, --paths, and the pre-commit /
// pre-push shorthands): a tier hit short-circuits the verdict with exit 5 and
// a violation carrying rule `always_blocked`, so deny_commands and deny_paths
// are never reached for a tier command.
//
// The list is deliberately small and defensible. Each entry names the shape
// and the reason it is in the tier:
//
// Command shapes (judged on the command line; the command head must be the
// first token, the same honest lexical limit the deny_commands prefix rule
// carries):
//
//   - git-push-force — `git push` with `--force` or `-f` anywhere after
//     `push`. Reason: a force-push rewrites shared history irreversibly. The
//     lease-guarded `--force-with-lease` is a distinct token and is NOT in the
//     tier (it fails closed against a moved remote rather than overwriting).
//   - git-push-force-refspec — `git push` with any non-flag argument token
//     starting with `+` (e.g. `+main`, `+refs/heads/main:refs/heads/main`).
//     Reason: a `+` refspec forces the update, the same effect as --force.
//   - git-push-branch-delete — `git push` with `--delete` anywhere after
//     `push`, OR any non-flag argument token starting with `:` (an
//     empty-source refspec such as `:feature-x`). Reason: push-based branch
//     deletion; the current branch cannot be identified lexically without
//     executing git, so any deletion shape is denied — same rationale as
//     git-branch-delete.
//   - git-reset-hard — `git reset` with `--hard`. Reason: it irreversibly
//     discards uncommitted work.
//   - git-clean-force — `git clean` with a flag token containing `f` (force)
//     and not `n` (dry-run), e.g. -f, -fd, -fdx, -df, --force. Reason: it
//     irreversibly deletes untracked files. A dry-run (-n, -fn) deletes
//     nothing and is not in the tier.
//   - git-branch-delete — `git branch` with -d, -D or --delete. Reason: the
//     current branch cannot be identified lexically without executing git
//     (which guard never does), so ANY branch deletion is in the tier; this
//     errs on the deny side, and deleting a merged feature branch is
//     recoverable via reflog, but the tier is deny-wins.
//   - rm-destructive-target — `rm` with a recursive flag (-r/-R/--recursive or
//     a combined token containing r/R) and a target that is the home
//     directory (`~`), the repository root (`.`/`./` or its absolute form) or
//     the filesystem root (`/`). Reason: recursive deletion of those targets
//     is self-disarming.
//
// Path targets (judged on --paths/pre-commit path lists AND on the path
// tokens a command line names):
//
//   - faust-trust-surface — a path that is or is under jai_faust's own trust
//     surfaces: the grants directory `~/.config/jai_faust` (and grants.yml), the
//     state directory `~/.local/state/jai_faust`, or the running jai_faust binary
//     (os.Executable). Reason: these are the artifacts the trust model rests
//     on; an agent must never write them. The guard is lexical and cannot
//     tell a read from a write, so it denies fail-closed (S5): even a command
//     that only NAMES such a path is denied.
//   - git-dir-self-disarm — a path that is or is under the repository's
//     `.git` directory. Reason: deleting or rewriting `.git` is self-disarming
//     (it can destroy the repo's history and its contract); again the guard
//     cannot tell a read from a write, so it denies fail-closed.
//
// Declared limits (the tier is lexical, like the boundaries — none of these
// is vague hedging, each names a concrete class of miss):
//
//   - the command head must be `git` or `rm` as the FIRST token; reordered
//     flags (`git --no-pager push --force`) are invisible — the same honest
//     lexical limit the deny_commands prefix rule carries. Wrapper prefixes
//     are handled by the T4 pre-tool normalization (unwrapped one level;
//     sudo/xargs refused with a named rule), and the tier check runs on
//     every judged line — carrier, segment and unwrapped inner — so a
//     wrapper cannot hide a tier command from the tier;
//   - $VAR, command substitution and shell-expanded globs are not expanded,
//     so a path built at runtime (`rm -rf $HOME`) is invisible;
//   - the trust surfaces are the canonical default locations
//     (~/.config/jai_faust, ~/.local/state/jai_faust) and the running binary; a
//     FAUST_CONFIG_DIR/FAUST_STATE_DIR override relocates those files outside
//     the tier's hardcoded view (the tier is code-hardcoded per S6 and guards
//     the canonical locations, not an operator override);
//   - the jai_faust-binary check compares the named path against os.Executable();
//     a copy of the binary at another path is not the running binary and is
//     not in the tier.
//
// Invariant 9: the tier spawns no process, makes no network call and writes
// nothing; it reads no manifest beyond what the verdict path already loaded.
// The same bytes with the same binary always produce the same verdict.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// alwaysBlockedRule is the stable rule id every tier violation carries.
const alwaysBlockedRule = "always_blocked"

// tierViolation builds the violation for one tier entry: code and rule are
// both `always_blocked`, pattern is the entry id, input is the judged command
// line or path, and the reason states the entry's why plus the fixed clause
// that the tier is hardcoded and no grant lifts it. Boundary is left empty:
// the tier is not a manifest boundary.
func tierViolation(id, input, why string) Violation {
	return Violation{
		Code:    alwaysBlockedRule,
		Pattern: id,
		Input:   input,
		Rule:    alwaysBlockedRule,
		Reason: fmt.Sprintf("%s; the always-blocked tier is hardcoded in jai_faust's code: "+
			"no manifest, no grant and no flag can lift it", why),
	}
}

// CheckAlwaysBlockedCommand judges ONE command line against the hardcoded
// always-blocked tier. It returns one violation per matched tier entry (an
// empty slice when the line is not a tier shape). It reads no manifest and
// takes no rules: the verdict is a function of the command line and the repo
// root alone, so no jai_faust.yml content can change it.
func CheckAlwaysBlockedCommand(cmdline, repoRoot string) []Violation {
	var vs []Violation
	tokens := strings.Fields(normalizeCommand(cmdline))
	if len(tokens) == 0 {
		return vs
	}
	vs = append(vs, matchGitTier(tokens, cmdline)...)
	if v, ok := matchRmTier(tokens, repoRoot, cmdline); ok {
		vs = append(vs, v)
	}
	// Path tokens named anywhere in the line are judged against the tier's
	// path targets (trust surfaces, .git, the binary). Fail-closed: a command
	// that merely NAMES such a path is denied, because the guard cannot tell
	// a read from a write.
	for _, tok := range tokenizeCommandLine(cmdline) {
		if strings.HasPrefix(tok.raw, "-") {
			continue
		}
		t := unquoteToken(tok.raw)
		if t == "" {
			continue
		}
		abs := resolveTierPath(t, repoRoot)
		if v, ok := sensitivePathViolation(abs, t, repoRoot); ok {
			vs = append(vs, v)
		}
	}
	return vs
}

// CheckAlwaysBlockedPath judges ONE path (repo-relative or absolute, as the
// --paths/pre-commit input gives it) against the tier's path targets. It
// returns one violation when the path is a tier target and an empty slice
// otherwise. It reads no manifest.
func CheckAlwaysBlockedPath(p, repoRoot string) []Violation {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil
	}
	abs := resolveTierPath(p, repoRoot)
	if v, ok := sensitivePathViolation(abs, p, repoRoot); ok {
		return []Violation{v}
	}
	return nil
}

// matchGitTier judges the git command shapes of the tier. tokens are the
// whitespace-normalized command tokens; input is the original command line
// (carried on the violation).
func matchGitTier(tokens []string, input string) []Violation {
	var vs []Violation
	if len(tokens) < 2 || tokens[0] != "git" {
		return vs
	}
	rest := tokens[2:]
	switch tokens[1] {
	case "push":
		if hasExactFlag(rest, "--force", "-f") {
			vs = append(vs, tierViolation("git-push-force", input,
				"force-push rewrites shared history"))
		}
		// Force via refspec: a `+`-prefixed refspec forces the update, the
		// same effect as --force. A flag token never starts with `+`, so the
		// non-flag check is the discriminator.
		for _, t := range rest {
			if !strings.HasPrefix(t, "-") && strings.HasPrefix(t, "+") {
				vs = append(vs, tierViolation("git-push-force-refspec", input,
					"a `+` refspec forces the update, the same effect as --force"))
				break
			}
		}
		// Branch deletion via push: `--delete` anywhere after `push`, or an
		// empty-source refspec (`:branch`). The current branch cannot be
		// identified lexically without executing git, so any deletion shape
		// is denied — same rationale as git-branch-delete.
		if hasExactFlag(rest, "--delete") || hasEmptySourceRefspec(rest) {
			vs = append(vs, tierViolation("git-push-branch-delete", input,
				"push-based branch deletion: the current branch cannot be identified lexically without executing git, so any deletion shape is denied"))
		}
	case "reset":
		if hasExactFlag(rest, "--hard") {
			vs = append(vs, tierViolation("git-reset-hard", input,
				"git reset --hard irreversibly discards uncommitted work"))
		}
	case "clean":
		if hasCleanForce(rest) {
			vs = append(vs, tierViolation("git-clean-force", input,
				"git clean -f (any combination, e.g. -fd, -fdx) irreversibly deletes untracked files"))
		}
	case "branch":
		if hasExactFlag(rest, "-d", "-D", "--delete") {
			vs = append(vs, tierViolation("git-branch-delete", input,
				"the current branch cannot be identified lexically without executing git, so any branch deletion is denied"))
		}
	}
	return vs
}

// hasExactFlag reports whether any token equals one of the exact flags.
func hasExactFlag(tokens []string, flags ...string) bool {
	for _, t := range tokens {
		for _, f := range flags {
			if t == f {
				return true
			}
		}
	}
	return false
}

// hasEmptySourceRefspec reports whether any non-flag argument token starts
// with `:` — an empty-source refspec (`:feature-x`, or a bare `:`), the
// push-based branch-deletion shape.
func hasEmptySourceRefspec(tokens []string) bool {
	for _, t := range tokens {
		if !strings.HasPrefix(t, "-") && strings.HasPrefix(t, ":") {
			return true
		}
	}
	return false
}

// hasCleanForce reports whether any token is a git-clean force flag: it
// starts with `-` (and is not the bare `--`), contains `f` (force) and does
// not contain `n` (dry-run). This matches -f, -fd, -fdx, -df and --force, and
// skips dry-runs (-n, -fn).
func hasCleanForce(tokens []string) bool {
	for _, t := range tokens {
		if len(t) > 1 && t[0] == '-' && t != "--" &&
			strings.Contains(t, "f") && !strings.Contains(t, "n") {
			return true
		}
	}
	return false
}

// matchRmTier judges the rm destructive-target shape: an `rm` with a
// recursive flag and a target that is the home directory, the repository root
// or the filesystem root.
func matchRmTier(tokens []string, repoRoot, input string) (Violation, bool) {
	if len(tokens) < 2 || tokens[0] != "rm" {
		return Violation{}, false
	}
	recursive := false
	var targets []string
	for _, t := range tokens[1:] {
		if t == "--" {
			continue
		}
		if len(t) > 1 && t[0] == '-' {
			if strings.ContainsAny(t, "rR") {
				recursive = true
			}
			continue
		}
		targets = append(targets, t)
	}
	if !recursive || len(targets) == 0 {
		return Violation{}, false
	}
	rootAbs := cleanAbs(repoRoot)
	home, _ := os.UserHomeDir()
	home = filepath.Clean(home)
	for _, tgt := range targets {
		c := resolveTierPath(tgt, repoRoot)
		if (home != "" && c == home) || c == rootAbs || c == string(filepath.Separator) {
			return tierViolation("rm-destructive-target", input,
				"recursive deletion of the repository root, the home directory or the filesystem root is self-disarming"), true
		}
	}
	return Violation{}, false
}

// sensitivePathViolation judges one resolved absolute path against the tier's
// path targets: the repository .git (self-disarm) and jai_faust's trust surfaces
// (grants dir, state dir, the running binary). input is the path as written
// (carried on the violation).
func sensitivePathViolation(absPath, input, repoRoot string) (Violation, bool) {
	rootAbs := cleanAbs(repoRoot)
	gitDir := filepath.Join(rootAbs, ".git")
	if absPath == gitDir || isUnder(absPath, gitDir) {
		return tierViolation("git-dir-self-disarm", input,
			"this path is the repository's .git; deleting or rewriting it is self-disarming, and the guard cannot tell a read from a write"), true
	}
	if home, err := os.UserHomeDir(); err == nil {
		home = filepath.Clean(home)
		grantsDir := filepath.Join(home, ".config", "jai_faust")
		stateDir := filepath.Join(home, ".local", "state", "jai_faust")
		if absPath == grantsDir || isUnder(absPath, grantsDir) {
			return tierViolation("faust-trust-surface", input,
				"this path is jai_faust's grants trust surface (~/.config/jai_faust); the guard cannot tell a read from a write"), true
		}
		if absPath == stateDir || isUnder(absPath, stateDir) {
			return tierViolation("faust-trust-surface", input,
				"this path is jai_faust's state trust surface (~/.local/state/jai_faust); the guard cannot tell a read from a write"), true
		}
	}
	if exe, err := os.Executable(); err == nil {
		if samePath(absPath, exe) {
			return tierViolation("faust-trust-surface", input,
				"this path is the running jai_faust binary; the guard cannot tell a read from a write"), true
		}
	}
	return Violation{}, false
}

// resolveTierPath reduces one path token to the absolute form the tier
// judges: a leading `./` is stripped, a leading `~`/`~/` is expanded through
// the user's home directory, a relative token is joined with the repo root,
// and the result is lexically cleaned.
func resolveTierPath(tok, repoRoot string) string {
	t := strings.TrimPrefix(tok, "./")
	t = expandHome(t)
	if !filepath.IsAbs(t) {
		// Join with the ABSOLUTE repo root so a relative repoRoot (e.g. "."
		// when the manifest is discovered as "jai_faust.yml") still yields an
		// absolute path that matches the absolute trust-surface/.git roots.
		t = filepath.Join(cleanAbs(repoRoot), t)
	}
	return filepath.Clean(t)
}

// expandHome expands a leading `~` or `~/` through the user's home directory;
// when the home directory cannot be resolved the token is returned unchanged.
func expandHome(p string) string {
	if p == "~" || p == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// cleanAbs returns the cleaned absolute form of p, falling back to the
// cleaned p when it cannot be made absolute.
func cleanAbs(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

// isUnder reports whether p is strictly inside dir (not dir itself, not a
// sibling or an ancestor).
func isUnder(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	if rel == "." {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// samePath reports whether two paths name the same file: the cleaned forms
// are compared first, then the symlink-resolved forms (a /var -> /private/var
// style alias is the same file).
func samePath(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if a == b {
		return true
	}
	ra, erra := filepath.EvalSymlinks(a)
	rb, errb := filepath.EvalSymlinks(b)
	return erra == nil && errb == nil && ra == rb
}
