package manifest

// v5 provisioning sections (odd/tasks/faust-v5-provisioning.md W1, S1-S5):
// prompts[] — the injection surface, declarations resolved at launch time
// into the context of an agent faust itself launches — and jobs[] — the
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
// triggers (lowercase substrings matched against the task string, exactly
// like the context.tasks triggers), when (PromptWhenOrder) and text (the
// prompt text, subject to the ${VAR} whitelist like every other manifest
// string). Resolution into a launched agent's context is W4; W1 decodes,
// validates and encodes the declaration and nothing more.
type Prompt struct {
	ID       string   `yaml:"id"`
	Triggers []string `yaml:"triggers"`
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
			} else if jobCwdEscapes(j.Cwd) {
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

// jobCwdEscapes reports whether a declared cwd escapes the repository root:
// a .. component anywhere in the path, or a cleaned path that resolves above
// the root. The same lexical shape the deny_paths escape rule uses — the
// manifest is data, and the check judges the declared string, never a
// resolved one.
func jobCwdEscapes(cwd string) bool {
	for _, part := range strings.Split(cwd, "/") {
		if part == ".." {
			return true
		}
	}
	cleaned := filepath.Clean(cwd)
	return cleaned == ".." || strings.HasPrefix(cleaned, "../")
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
// string fields: prompts[].text, jobs[].cmd, jobs[].cwd and the jobs[].env
// values. It runs only when a section is declared, so a manifest without
// prompts or jobs never reads the machine config and behaves byte-identically
// everywhere. A machine config that cannot be read is reported by the
// whitelist-owning surfaces (faust validate reports config_invalid and exits
// 2); skipping here avoids double-reporting the same cause.
func checkProvisioningVars(m *Manifest) []Issue {
	if len(m.Prompts) == 0 && len(m.Jobs) == 0 {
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
	return issues
}

func isPromptWhen(s string) bool {
	for _, w := range PromptWhenOrder {
		if w == s {
			return true
		}
	}
	return false
}
