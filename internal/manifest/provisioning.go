package manifest

// v5 provisioning sections (odd/tasks/faust-v5-provisioning.md W1, S1-S5):
// prompts[] — the injection surface, declarations resolved at launch time
// into the context of an agent jai_faust itself launches — and jobs[] — the
// flexible, extensible on-demand job shape. Both are declarative data in W1:
// nothing here is executed, resolved to a binary path or spawned (invariant
// 9); capability resolution, grant gating, rendering and `launch` are W2-W4.
//
// Like every other section, both fail closed at decode time: structural
// problems are reported as Issues with stable codes (prompt_id_dup,
// invalid_prompt_when, job_id_dup, invalid_job_when, job_depends_unknown,
// job_dep_cycle) so every manifest reader exits 2 on them, and the ${VAR}
// whitelist of SPEC §3.4 judges the new string fields. A manifest without
// either section decodes and encodes exactly as before (additive within
// version 1).

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// PromptWhenOrder is the documented when enum shared by prompts[] (required)
// and jobs[] (optional): the values a declaration may carry. The list lives
// in code and the served schema derives its enum from it, so the schema
// cannot drift from the decoder; a manifest can use a value, never invent
// one (an outside value is invalid_prompt_when / invalid_job_when).
var PromptWhenOrder = []string{"task_match", "check_failed", "always"}

// Prompt is one prompts[] entry (v5 provisioning): the injection surface.
// All four fields are required: id (stable, unique within the section),
// triggers (matched against the task string under the entry's match mode),
// when (PromptWhenOrder) and text (the prompt text, subject to the ${VAR}
// whitelist like every other manifest string). The optional match field
// (harness-major T1) is the trigger grammar: substring (the default and the
// absent value — lowercase substrings, both sides lowercased at match time,
// exactly like the context.tasks triggers), regex or glob (see
// TriggerMatches). Resolution into a launched agent's context is W4; W1
// decodes, validates and encodes the declaration and nothing more.
type Prompt struct {
	ID       string   `yaml:"id"`
	Triggers []string `yaml:"triggers"`
	Match    string   `yaml:"match,omitempty"`
	When     string   `yaml:"when"`
	Text     string   `yaml:"text"`
}

// Job is one jobs[] entry (v5 provisioning): the flexible, extensible job
// shape. id and cmd are required; cwd (repo-relative, the existing
// containment rule), env (${VAR} whitelist), depends_on (declared job ids,
// acyclic) and when (PromptWhenOrder when present) are optional. Jobs run on
// demand, never on a timer and never as a background service; each job is a
// jobs/<name> capability (W2) and runs only under a matching grant (W3).
type Job struct {
	ID        string            `yaml:"id"`
	Cmd       string            `yaml:"cmd"`
	Cwd       string            `yaml:"cwd,omitempty"`
	Env       map[string]string `yaml:"env,omitempty"`
	DependsOn []string          `yaml:"depends_on,omitempty"`
	When      string            `yaml:"when,omitempty"`
}

// validatePrompts reports every structural problem of the prompts section as
// an Issue, fail-closed at decode time:
//
//   - id: required, unique within the section (missing_field / prompt_id_dup)
//   - triggers: required, non-empty, every entry non-empty (missing_field)
//   - when: required, one of PromptWhenOrder (missing_field /
//     invalid_prompt_when)
//   - text: required (missing_field); the ${VAR} whitelist judges it in
//     checkProvisioningVars
func validatePrompts(prompts []Prompt) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for i := range prompts {
		p := &prompts[i]
		idField := fmt.Sprintf("prompts[%d].id", i)
		switch {
		case p.ID == "":
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "prompts[].id is required",
				Field:   idField,
			})
		case seen[p.ID]:
			issues = append(issues, Issue{
				Code:    "prompt_id_dup",
				Message: fmt.Sprintf("prompt %q is declared more than once in prompts", p.ID),
				Field:   idField,
			})
		}
		seen[p.ID] = true
		if len(p.Triggers) == 0 {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "prompts[].triggers is required",
				Field:   fmt.Sprintf("prompts[%d].triggers", i),
			})
		}
		for j, tr := range p.Triggers {
			if tr == "" {
				issues = append(issues, Issue{
					Code:    "missing_field",
					Message: "a trigger must not be empty",
					Field:   fmt.Sprintf("prompts[%d].triggers[%d]", i, j),
				})
			}
		}
		if p.When == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "prompts[].when is required",
				Field:   fmt.Sprintf("prompts[%d].when", i),
			})
		} else if !isPromptWhen(p.When) {
			issues = append(issues, Issue{
				Code: "invalid_prompt_when",
				Message: fmt.Sprintf("when %q is not one of the documented values: %s",
					p.When, strings.Join(PromptWhenOrder, ", ")),
				Field: fmt.Sprintf("prompts[%d].when", i),
			})
		}
		if p.Text == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "prompts[].text is required",
				Field:   fmt.Sprintf("prompts[%d].text", i),
			})
		}
		// harness-major T1: the optional match field (substring|regex|glob,
		// default substring) and the pattern grammar it declares. An
		// out-of-enum value is invalid_match; a trigger that does not compile
		// under the declared mode is invalid_trigger_pattern — both fail
		// closed at decode, so a match surface is never served from an
		// invented value or an invalid pattern.
		if iss := validateMatchValue(fmt.Sprintf("prompts[%d].match", i), p.Match); iss != nil {
			issues = append(issues, *iss)
		}
		issues = append(issues, validateTriggerPatterns(p.Match, p.Triggers,
			fmt.Sprintf("prompts[%d].triggers", i))...)
	}
	return issues
}

// validateJobs reports every structural problem of the jobs section as an
// Issue, fail-closed at decode time:
//
//   - id: required, unique within the section (missing_field / job_id_dup)
//   - cmd: required (missing_field)
//   - cwd: repo-relative under the existing containment rule — an absolute
//     path or a .. escape is containment_violation
//   - when: when declared, one of PromptWhenOrder (invalid_job_when)
//   - depends_on: every entry a declared job id (job_depends_unknown) and
//     the dependency graph acyclic (job_dep_cycle)
//
// The ${VAR} whitelist judges cmd, cwd and the env values in
// checkProvisioningVars.
func validateJobs(jobs []Job) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for i := range jobs {
		j := &jobs[i]
		idField := fmt.Sprintf("jobs[%d].id", i)
		switch {
		case j.ID == "":
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "jobs[].id is required",
				Field:   idField,
			})
		case seen[j.ID]:
			issues = append(issues, Issue{
				Code:    "job_id_dup",
				Message: fmt.Sprintf("job %q is declared more than once in jobs", j.ID),
				Field:   idField,
			})
		}
		seen[j.ID] = true
		if j.Cmd == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "jobs[].cmd is required",
				Field:   fmt.Sprintf("jobs[%d].cmd", i),
			})
		}
		if j.Cwd != "" {
			if filepath.IsAbs(j.Cwd) {
				issues = append(issues, Issue{
					Code:    "containment_violation",
					Message: "cwd is absolute; must be repo-relative",
					Field:   fmt.Sprintf("jobs[%d].cwd", i),
				})
			} else if lexicalPathEscapes(j.Cwd) {
				issues = append(issues, Issue{
					Code:    "containment_violation",
					Message: "cwd escapes the repository root",
					Field:   fmt.Sprintf("jobs[%d].cwd", i),
				})
			}
		}
		if j.When != "" && !isPromptWhen(j.When) {
			issues = append(issues, Issue{
				Code: "invalid_job_when",
				Message: fmt.Sprintf("when %q is not one of the documented values: %s",
					j.When, strings.Join(PromptWhenOrder, ", ")),
				Field: fmt.Sprintf("jobs[%d].when", i),
			})
		}
	}
	// depends_on: every entry must name a job this section declares. The
	// unknown-id check runs after the id pass so the declared set is complete.
	for i := range jobs {
		for k, dep := range jobs[i].DependsOn {
			if !seen[dep] {
				issues = append(issues, Issue{
					Code:    "job_depends_unknown",
					Message: fmt.Sprintf("job %q depends on %q, which no job declares", jobs[i].ID, dep),
					Field:   fmt.Sprintf("jobs[%d].depends_on[%d]", i, k),
				})
			}
		}
	}
	return append(issues, jobDepCycles(jobs)...)
}

// jobDepCycles reports every dependency cycle of the jobs graph as one
// job_dep_cycle Issue per cycle, deterministic: jobs are explored in
// declaration order, dependencies in declaration order, and a cycle is
// reported once — at the back edge that closes it — naming the cycle path.
// Unknown dependency ids are not cycles (they are job_depends_unknown,
// reported by the caller) and are skipped here.
func jobDepCycles(jobs []Job) []Issue {
	index := map[string]int{}
	for i := range jobs {
		index[jobs[i].ID] = i
	}
	const (
		white = 0 // unvisited
		gray  = 1 // on the current path
		black = 2 // fully explored
	)
	color := make([]int, len(jobs))
	var issues []Issue
	var visit func(i int, stack []int)
	visit = func(i int, stack []int) {
		color[i] = gray
		stack = append(stack, i)
		for k, dep := range jobs[i].DependsOn {
			j, ok := index[dep]
			if !ok {
				continue
			}
			switch color[j] {
			case gray:
				// Back edge: a cycle. Name it from the gray node the edge
				// closes back to, in declaration order.
				start := 0
				for s, node := range stack {
					if node == j {
						start = s
					}
				}
				path := make([]string, 0, len(stack)-start+1)
				for _, node := range stack[start:] {
					path = append(path, jobs[node].ID)
				}
				path = append(path, jobs[j].ID)
				issues = append(issues, Issue{
					Code:    "job_dep_cycle",
					Message: fmt.Sprintf("job dependency cycle: %s", strings.Join(path, " -> ")),
					Field:   fmt.Sprintf("jobs[%d].depends_on[%d]", i, k),
				})
			case white:
				visit(j, stack)
			}
		}
		color[i] = black
	}
	for i := range jobs {
		if color[i] == white {
			visit(i, nil)
		}
	}
	return issues
}

// checkProvisioningVars applies the SPEC §3.4 ${VAR} whitelist to the new
// string fields: prompts[].text, jobs[].cmd, jobs[].cwd, the jobs[].env
// values and — v5 W1b — the agent spawn declaration tooling.agents[].cmd,
// tooling.agents[].cwd and the tooling.agents[].env values. It runs only when
// a section carrying such a string is declared, so a manifest without prompts,
// jobs or an agent spawn declaration never reads the machine config and behaves
// byte-identically everywhere. A machine config that cannot be read is reported
// by the whitelist-owning surfaces (jai_faust validate reports config_invalid and
// exits 2); skipping here avoids double-reporting the same cause.
func checkProvisioningVars(m *Manifest) []Issue {
	if !hasProvisioningVarInputs(m) {
		return nil
	}
	allowed, err := LoadWhitelist("")
	if err != nil {
		return nil
	}
	var issues []Issue
	add := func(iss []Issue, field string) {
		for _, i := range iss {
			i.Field = field
			issues = append(issues, i)
		}
	}
	for i := range m.Prompts {
		add(CheckVars(m.Prompts[i].Text, allowed), fmt.Sprintf("prompts[%d].text", i))
	}
	for i := range m.Jobs {
		j := &m.Jobs[i]
		add(CheckVars(j.Cmd, allowed), fmt.Sprintf("jobs[%d].cmd", i))
		add(CheckVars(j.Cwd, allowed), fmt.Sprintf("jobs[%d].cwd", i))
		keys := make([]string, 0, len(j.Env))
		for k := range j.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(CheckVars(j.Env[k], allowed), fmt.Sprintf("jobs[%d].env.%s", i, k))
		}
	}
	// v5 W1b: the agent spawn declaration (cmd/cwd/env) is subject to the same
	// ${VAR} whitelist as the jobs fields; env keys are judged in sorted order
	// so the violation order is deterministic.
	if m.Tooling != nil {
		for i := range m.Tooling.Agents {
			ag := &m.Tooling.Agents[i]
			add(CheckVars(ag.Cmd, allowed), fmt.Sprintf("tooling.agents[%d].cmd", i))
			add(CheckVars(ag.Cwd, allowed), fmt.Sprintf("tooling.agents[%d].cwd", i))
			keys := make([]string, 0, len(ag.Env))
			for k := range ag.Env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				add(CheckVars(ag.Env[k], allowed), fmt.Sprintf("tooling.agents[%d].env.%s", i, k))
			}
		}
	}
	// harness-major T2: the declared hooks cmd strings are subject to the same
	// ${VAR} whitelist as the jobs fields — the emitted hook runs the command
	// via sh -c, so the command is a manifest command string like every other.
	if m.Hooks != nil {
		hookCmd := func(e *HookEntry) string {
			if e == nil {
				return ""
			}
			return e.Cmd
		}
		add(CheckVars(hookCmd(m.Hooks.PreCommit), allowed), "hooks.pre_commit.cmd")
		add(CheckVars(hookCmd(m.Hooks.PrePush), allowed), "hooks.pre_push.cmd")
		add(CheckVars(hookCmd(m.Hooks.Ci), allowed), "hooks.ci.cmd")
	}
	return issues
}

// hasProvisioningVarInputs reports whether any section carries a string the
// ${VAR} whitelist must judge: prompts, jobs, or an agent spawn declaration
// (cmd/cwd/env). When it is false the machine config is never read, so a
// manifest without any of them behaves byte-identically everywhere (the
// additive-within-version-1 guarantee the provisioning sections keep).
func hasProvisioningVarInputs(m *Manifest) bool {
	if len(m.Prompts) > 0 || len(m.Jobs) > 0 {
		return true
	}
	if m.Tooling != nil {
		for _, ag := range m.Tooling.Agents {
			if ag.Cmd != "" || ag.Cwd != "" || len(ag.Env) > 0 {
				return true
			}
		}
	}
	// harness-major T2: a declared hooks cmd is a provisioning var input.
	if m.Hooks != nil {
		if m.Hooks.PreCommit != nil && m.Hooks.PreCommit.Cmd != "" {
			return true
		}
		if m.Hooks.PrePush != nil && m.Hooks.PrePush.Cmd != "" {
			return true
		}
		if m.Hooks.Ci != nil && m.Hooks.Ci.Cmd != "" {
			return true
		}
	}
	return false
}

func isPromptWhen(s string) bool {
	for _, w := range PromptWhenOrder {
		if w == s {
			return true
		}
	}
	return false
}
