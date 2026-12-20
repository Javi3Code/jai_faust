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

	"github.com/Javi3Code/jai_faust/internal/manifest"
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

	// faust-audit-backlog T2 (S2): the additive --task flag embeds the
	// task_slice object next to the session document. The route comes from
	// the nearest manifest's context.tasks — the same manifest session.Resolve
	// just decoded successfully, re-read through the same manifest.Parse so
	// the route selection runs on exactly the document the session was
	// composed from. Read-only: no spawn, no network, no write.
	if f.HasTask {
		slice, code := sessionTaskSliceFor(f, s, manifestPath, stdout)
		if code != 0 {
			return code
		}
		if f.JSON {
			writeJSON(stdout, Envelope{
				Schema:   "faust/v1",
				Command:  "session",
				OK:       true,
				Data:     sessionTaskData{Session: s, TaskSlice: slice},
				Warnings: []string{},
				Error:    nil,
				Meta:     Meta{ExitCode: 0},
				Next:     []NextEntry{},
			})
			return 0
		}
		fmt.Fprintf(stdout, "session: %s\n", s.RepoRoot)
		if s.ParentRoot != "" {
			fmt.Fprintf(stdout, "parent: %s\n", s.ParentRoot)
		} else {
			fmt.Fprint(stdout, "parent: -\n")
		}
		fmt.Fprintf(stdout, "task: %s\n", f.Task)
		fmt.Fprint(stdout, slice.Content)
		fmt.Fprintf(stdout, "tokens_estimate: %d budget_tokens: %d over_budget: %t truncated: %t\n",
			slice.TokensEstimate, slice.BudgetTokens, slice.OverBudget, slice.Truncated)
		if slice.Truncated {
			fmt.Fprintf(stdout, "[truncated: slice exceeded the %d-token budget]\n", slice.BudgetTokens)
		}
		return 0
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

// ── task slice (faust-audit-backlog T2, S2) ─────────────────────────────
//
// The additive --task flag of `jai_faust session [path]`: with it, the
// --json data carries an extra task_slice object selected through the SAME
// route selection rule and budget/truncation `show --task` uses
// (manifest.SelectTaskRoute*, the route's budget_tokens or
// ContextTaskBudgetDefault, estimateTokens/truncateToBudget), mapping the
// declared section names (boundaries→rules, tools→tools, tooling→subagents,
// context→prompts) onto the resolved Session. Capabilities and
// contract_generation are always retained because they are authorization
// facts; unmatched sections are empty arrays. Without the flag the output is
// byte-identical to what it was before the flag existed. Read-only: no
// spawn, no network, no write; exit codes stay 0/1/2/3.

// sessionTaskData is the --json data of `session --task`: the resolved
// Session document with the additive task_slice member riding after it, so
// every pre-existing key keeps its position, name, type and meaning
// (additive-only JSON).
type sessionTaskData struct {
	*session.Session
	TaskSlice *sessionTaskSlice `json:"task_slice"`
}

// sessionTaskSlice is the additive task_slice object: the route the task
// matched ("none" when nothing matched), the mapped session sections, the
// always-retained authorization facts, and the same budget measurement
// `show --task` serves (tokens_estimate is the untruncated cost; content is
// the rendered slice, truncated at the budget when over).
type sessionTaskSlice struct {
	Task               string               `json:"task"`
	Route              string               `json:"route"`
	Sections           []string             `json:"sections"`
	Rules              session.Rules        `json:"rules"`
	Tools              session.Tools        `json:"tools"`
	Subagents          []session.Subagent   `json:"subagents"`
	Prompts            []session.Prompt     `json:"prompts"`
	Capabilities       []session.Capability `json:"capabilities"`
	ContractGeneration string               `json:"contract_generation"`
	TokensEstimate     int                  `json:"tokens_estimate"`
	BudgetTokens       int                  `json:"budget_tokens"`
	OverBudget         bool                 `json:"over_budget"`
	Truncated          bool                 `json:"truncated"`
	Content            string               `json:"content"`
}

// sessionTaskSliceFor loads the nearest manifest the session was composed
// from (the same file session.Resolve decoded successfully, through the same
// manifest.Parse) and builds the task slice. A re-read that cannot decode is
// fail-closed config_invalid (2) — the same class every core reader serves;
// it is unreachable in practice because Resolve already decoded the file.
func sessionTaskSliceFor(f flags, s *session.Session, manifestPath string, stdout io.Writer) (*sessionTaskSlice, int) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, sessionFailure(f, "config_invalid", err.Error(), manifestPath, 2,
			[]NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the violations in jai_faust.yml, then re-run jai_faust validate",
			}}, stdout)
	}
	m, issues := manifest.Parse(data)
	if len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, iss := range issues {
			msgs = append(msgs, iss.Code+": "+iss.Message)
		}
		return nil, sessionFailure(f, "config_invalid", strings.Join(msgs, "; "), manifestPath, 2,
			[]NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the violations in jai_faust.yml, then re-run jai_faust validate",
			}}, stdout)
	}
	slice := buildSessionTaskSlice(m, s, f.Task)
	return &slice, 0
}

// buildSessionTaskSlice is the one slice builder: it selects the
// context.tasks route the task string matches through the SAME selector
// `show --task` uses (manifest.SelectTaskRoute: most trigger hits, ties by
// declaration order), maps the route's declared section names onto the
// resolved Session, retains capabilities and contract_generation (the
// authorization facts), leaves unmatched sections as empty arrays, and
// measures the rendered slice against the route's budget with the same
// estimateTokens/truncateToBudget pair `show --task` uses. No match falls
// back to route: none under the documented default budget.
func buildSessionTaskSlice(m *manifest.Manifest, s *session.Session, task string) sessionTaskSlice {
	var route *manifest.ContextTask
	if m.Context != nil {
		route = manifest.SelectTaskRoute(m.Context.Tasks, task)
	}
	routeID := "none"
	sections := []string{}
	budget := manifest.ContextTaskBudgetDefault
	rules := emptySessionRules()
	tools := emptySessionTools()
	subs := []session.Subagent{}
	prompts := []session.Prompt{}
	if route != nil {
		routeID = route.ID
		sections = append(sections, route.Sections...)
		if route.BudgetTokens != nil {
			budget = *route.BudgetTokens
		}
		for _, sec := range route.Sections {
			switch sec {
			case "boundaries":
				rules = s.Rules
			case "tools":
				tools = s.Tools
			case "tooling":
				subs = s.Subagents
			case "context":
				prompts = s.Prompts
			}
		}
	}
	content := renderSessionSliceText(routeID, sections, rules, tools, subs, prompts, s.Capabilities, s.ContractGeneration)
	estimate := estimateTokens(content)
	over := estimate > budget
	truncated := false
	if over {
		content = truncateToBudget(content, budget)
		truncated = true
	}
	return sessionTaskSlice{
		Task:               task,
		Route:              routeID,
		Sections:           sections,
		Rules:              rules,
		Tools:              tools,
		Subagents:          subs,
		Prompts:            prompts,
		Capabilities:       s.Capabilities,
		ContractGeneration: s.ContractGeneration,
		TokensEstimate:     estimate,
		BudgetTokens:       budget,
		OverBudget:         over,
		Truncated:          truncated,
		Content:            content,
	}
}

// emptySessionRules is the unmatched boundaries section: empty arrays, never
// null, and no provenance — provenance describes where a resolved section
// came from, and an unmatched slice section came from no manifest.
func emptySessionRules() session.Rules {
	return session.Rules{
		DenyPaths:      []session.RuleEntry{},
		DenyCommands:   []session.RuleEntry{},
		DenyClasses:    []string{},
		ProtectedPaths: []session.RuleEntry{},
	}
}

// emptySessionTools is the unmatched tools section: empty arrays, never null.
func emptySessionTools() session.Tools {
	return session.Tools{
		Allowed: []session.ToolEntry{},
		Denied:  []string{},
	}
}

// renderSessionSliceText is the compact deterministic rendering of the task
// slice: one line per section, the mapped entries as compact lists, "-" for
// an empty section — the same rendering discipline as renderSessionText.
// It is both the text-mode summary body and the content the budget measures
// and truncates.
func renderSessionSliceText(routeID string, sections []string, rules session.Rules, tools session.Tools,
	subs []session.Subagent, prompts []session.Prompt, caps []session.Capability, contractGeneration string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "route: %s\n", routeID)
	fmt.Fprintf(&b, "sections: %s\n", joinOrDash(sections))
	if len(rules.DenyPaths) > 0 {
		patterns := make([]string, 0, len(rules.DenyPaths))
		for _, e := range rules.DenyPaths {
			patterns = append(patterns, e.Pattern)
		}
		fmt.Fprintf(&b, "rules.deny_paths: %s\n", strings.Join(patterns, ", "))
	}
	if len(rules.DenyCommands) > 0 {
		patterns := make([]string, 0, len(rules.DenyCommands))
		for _, e := range rules.DenyCommands {
			patterns = append(patterns, e.Pattern)
		}
		fmt.Fprintf(&b, "rules.deny_commands: %s\n", strings.Join(patterns, ", "))
	}
	if len(rules.DenyClasses) > 0 {
		fmt.Fprintf(&b, "rules.deny_classes: %s\n", strings.Join(rules.DenyClasses, ", "))
	}
	if len(rules.ProtectedPaths) > 0 {
		patterns := make([]string, 0, len(rules.ProtectedPaths))
		for _, e := range rules.ProtectedPaths {
			patterns = append(patterns, e.Pattern)
		}
		fmt.Fprintf(&b, "rules.protected_paths: %s\n", strings.Join(patterns, ", "))
	}
	if len(tools.Allowed) > 0 {
		allowed := make([]string, 0, len(tools.Allowed))
		for _, e := range tools.Allowed {
			entry := e.Name
			var extras []string
			if e.Cost != "" {
				extras = append(extras, e.Cost)
			}
			if e.When != "" {
				extras = append(extras, "when: "+e.When)
			}
			if len(extras) > 0 {
				entry += " (" + strings.Join(extras, ", ") + ")"
			}
			allowed = append(allowed, entry)
		}
		fmt.Fprintf(&b, "tools.allowed: %s\n", strings.Join(allowed, ", "))
	}
	if len(tools.Denied) > 0 {
		fmt.Fprintf(&b, "tools.denied: %s\n", strings.Join(tools.Denied, ", "))
	}
	saLines := make([]string, 0, len(subs))
	for _, sa := range subs {
		saLines = append(saLines, sa.Name+"="+sa.GrantStatus)
	}
	b.WriteString("subagents: " + joinOrDash(saLines) + "\n")
	promptLines := make([]string, 0, len(prompts))
	for _, p := range prompts {
		promptLines = append(promptLines, p.ID+":"+p.When)
	}
	b.WriteString("prompts: " + joinOrDash(promptLines) + "\n")
	capLines := make([]string, 0, len(caps))
	for _, c := range caps {
		capLines = append(capLines, c.ID+"="+c.Status)
	}
	b.WriteString("capabilities: " + joinOrDash(capLines) + "\n")
	fmt.Fprintf(&b, "contract_generation: %s\n", contractGeneration)
	return b.String()
}