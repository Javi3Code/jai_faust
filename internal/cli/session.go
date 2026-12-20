package cli

// session implements `jai_faust session [path] [--parent <dir>]`: the thin
// read-only CLI surface over the session/ integration layer (the decoupled
// integration library of odd/tasks/faust-session-config.md). It resolves the
// session document for the repository at [path] (default cwd) with the
// optional --parent manifest — per section the nearest wins, absent sections
// fall back to the parent, every section carries its provenance, and every
// grant status is computed from the grant store — and serves it.
//
// It is a pure read (invariant 9): no writes, no spawns, no network. The
// output is deterministic: the library keeps declaration order, capabilities
// are sorted by id and no timestamp ever appears, so two runs against the
// same inputs are byte-identical.
//
// Exit codes come from the existing six (SPEC §4.4): 0 ok, 1 usage,
// 2 config_invalid (an invalid nearest manifest, an unusable grants file, or
// a --parent whose manifest is missing or invalid), 3 not_found (no
// jai_faust.yml at [path]). No other code is reachable.
//
// Text mode (no --json) prints a compact deterministic rendering — the
// session/parent/rules/tools/subagents/prompts/capabilities/contract_generation
// lines — documented in the help text; --json serves the resolved Session
// document as exactly one faust/v1 envelope whose data carries it.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_faust/session"
)

// runSession resolves the session document and serves it. positional holds
// at most one path (the repository root; default: the working directory).
func runSession(f flags, prog string, positional []string, stdout, stderr io.Writer) int {
	repoRoot, err := os.Getwd()
	if err != nil {
		return usageError(prog, f, "cannot determine the working directory: "+err.Error(), "session", stdout, stderr)
	}
	if len(positional) > 0 {
		p := positional[0]
		fi, serr := os.Stat(p)
		if serr != nil || !fi.IsDir() {
			return usageError(prog, f, fmt.Sprintf("session expects a repository directory, got %q", p), "session", stdout, stderr)
		}
		repoRoot = p
	}

	// Fail-closed classification before the library call: a missing nearest
	// manifest is not_found (3), the same verdict every core read surface
	// serves; a --parent whose manifest is missing is config_invalid (2) —
	// the parent is an explicit input the caller named, and the nearest repo
	// exists.
	manifestPath := filepath.Join(repoRoot, session.ManifestFileName)
	if _, err := os.Stat(manifestPath); err != nil {
		return sessionFailure(f, "not_found", fmt.Sprintf("jai_faust.yml not found at %s", manifestPath), manifestPath, 3,
			[]NextEntry{{
				By:          "user",
				Command:     strPtr("jai_faust init"),
				Description: "create jai_faust.yml at the repository root",
			}}, stdout)
	}
	if f.Parent != "" {
		parentManifest := filepath.Join(f.Parent, session.ManifestFileName)
		if _, err := os.Stat(parentManifest); err != nil {
			return sessionFailure(f, "config_invalid",
				fmt.Sprintf("jai_faust.yml not found at %s (--parent)", parentManifest), parentManifest, 2,
				[]NextEntry{{
					By:          "user",
					Command:     nil,
					Description: "point --parent at a repository root that declares jai_faust.yml",
				}}, stdout)
		}
	}

	s, err := session.Resolve(session.Options{RepoRoot: repoRoot, ParentRoot: f.Parent})
	if err != nil {
		// An invalid manifest, an unreadable manifest or an unusable grants
		// file: config_invalid (2), the same class every core reader serves.
		return sessionFailure(f, "config_invalid", err.Error(), manifestPath, 2,
			[]NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the violations in jai_faust.yml, then re-run jai_faust validate",
			}}, stdout)
	}

	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "session",
			OK:       true,
			Data:     s,
			Warnings: []string{},
			Error:    nil,
			Meta:     Meta{ExitCode: 0},
			Next:     []NextEntry{},
		})
		return 0
	}
	fmt.Fprint(stdout, renderSessionText(s))
	return 0
}

// sessionFailure writes the failure envelope (JSON) or the message line
// (text) and returns the exit code, following the manifestFailure pattern of
// the core read surfaces.
func sessionFailure(f flags, code, msg, path string, exitCode int, next []NextEntry, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema:   "faust/v1",
			Command:  "session",
			OK:       false,
			Data:     nil,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code:      code,
				Message:   msg,
				Path:      path,
				Retryable: false,
			},
			Meta: Meta{ExitCode: exitCode},
			Next: next,
		})
	} else {
		fmt.Fprintf(stdout, "%s\n", msg)
	}
	return exitCode
}

// renderSessionText is the compact deterministic text rendering of the
// resolved session document: one line per section, counts instead of entries,
// grant status per subagent and capability, "-" for an empty section. The
// rendering is part of the contract (documented in the help text): same
// inputs, same bytes.
func renderSessionText(s *session.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "session: %s\n", s.RepoRoot)
	if s.ParentRoot != "" {
		fmt.Fprintf(&b, "parent: %s\n", s.ParentRoot)
	} else {
		b.WriteString("parent: -\n")
	}
	fmt.Fprintf(&b, "rules: source=%s deny_paths=%d deny_commands=%d deny_classes=%d protected_paths=%d\n",
		s.Rules.Source.Repo, len(s.Rules.DenyPaths), len(s.Rules.DenyCommands),
		len(s.Rules.DenyClasses), len(s.Rules.ProtectedPaths))
	fmt.Fprintf(&b, "tools: source=%s allowed=%d denied=%d\n",
		s.Tools.Source.Repo, len(s.Tools.Allowed), len(s.Tools.Denied))

	subs := make([]string, 0, len(s.Subagents))
	for _, sa := range s.Subagents {
		subs = append(subs, sa.Name+"="+sa.GrantStatus)
	}
	b.WriteString("subagents: " + joinOrDash(subs) + "\n")

	prompts := make([]string, 0, len(s.Prompts))
	for _, p := range s.Prompts {
		prompts = append(prompts, p.ID+":"+p.When)
	}
	b.WriteString("prompts: " + joinOrDash(prompts) + "\n")

	caps := make([]string, 0, len(s.Capabilities))
	for _, c := range s.Capabilities {
		caps = append(caps, c.ID+"="+c.Status)
	}
	b.WriteString("capabilities: " + joinOrDash(caps) + "\n")

	fmt.Fprintf(&b, "contract_generation: %s\n", s.ContractGeneration)
	return b.String()
}

// joinOrDash joins the rendered entries with ", ", or "-" when the section is
// empty: the text rendering never prints an empty list.
func joinOrDash(entries []string) string {
	if len(entries) == 0 {
		return "-"
	}
	return strings.Join(entries, ", ")
}