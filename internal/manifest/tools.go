package manifest

// Tools and handoff sections (T7 of the agent-toolbox batch, S1-S4):
// declarative knowledge an agent reads, never code faust runs. The tools
// allowlist names the sanctioned tools for this repo so an agent does not
// have to guess from training data or carry a full tool manifest in its
// window; the handoff section names what a work unit must report at its
// end. Nothing here is ever executed and nothing is resolved to a binary
// path — faust must not pretend to verify a tool exists, because that
// would be execution (invariant 9). Both sections fail closed at decode
// time, like the rest of the document, and a manifest without them behaves
// byte-identically everywhere (S3: additive only within version 1).

import (
	"fmt"
	"strings"
)

// ToolCostOrder is the documented cost enum of tools.allowed[].cost: the
// values an agent budgets against. The list lives in code and the served
// schema derives its enum from it, so the schema cannot drift from the
// decoder; a manifest can use a cost, never invent one.
var ToolCostOrder = []string{"cheap", "moderate", "expensive"}

// HandoffItemOrder is the documented vocabulary of handoff.must_report:
// the items a work-unit receipt can carry (internal/receipt's reportable
// fields). Fail-closed: an item outside this set is unknown_handoff_item.
var HandoffItemOrder = []string{"changed_files", "proof", "assumptions", "open_loops"}

// Tools is the optional tools section: the sanctioned tools for this
// repository. Allowed entries are declarative knowledge; denied names tools
// the repo does not sanction. Nothing here is executed or path-resolved.
type Tools struct {
	Allowed []ToolEntry `yaml:"allowed,omitempty"`
	Denied  []string    `yaml:"denied,omitempty"`
}

// ToolEntry is one tools.allowed entry: name required and unique within
// the section; why optional but recommended (the reason the tool is
// sanctioned); cost an optional enum over ToolCostOrder so an agent can
// budget; when an optional free string naming the condition under which
// the tool is used.
type ToolEntry struct {
	Name string `yaml:"name"`
	Why  string `yaml:"why,omitempty"`
	Cost string `yaml:"cost,omitempty"`
	When string `yaml:"when,omitempty"`
}

// Handoff is the optional handoff section: what a work unit must report at
// the end. Rendered declaratively — the receipt cross-check lives with the
// receipt owner, not here.
type Handoff struct {
	MustReport []string `yaml:"must_report,omitempty"`
}

// validateTools reports every structural problem of the tools section as an
// Issue, fail-closed at decode time:
//
//   - name: required, unique within tools.allowed (missing_field /
//     tool_name_dup)
//   - cost: when declared, one of ToolCostOrder (unknown_tool_cost)
//   - why and when: free strings, judged by the strict decoder's types only
func validateTools(t *Tools) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for i := range t.Allowed {
		e := &t.Allowed[i]
		itemField := fmt.Sprintf("tools.allowed[%d]", i)
		if e.Name == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "tools.allowed[].name is required",
				Field:   itemField + ".name",
			})
			continue
		}
		if seen[e.Name] {
			issues = append(issues, Issue{
				Code:    "tool_name_dup",
				Message: fmt.Sprintf("tool %q is declared more than once in tools.allowed", e.Name),
				Field:   itemField + ".name",
			})
		}
		seen[e.Name] = true
		if e.Cost != "" && !isToolCost(e.Cost) {
			issues = append(issues, Issue{
				Code: "unknown_tool_cost",
				Message: fmt.Sprintf("cost %q is not one of the documented costs: %s",
					e.Cost, strings.Join(ToolCostOrder, ", ")),
				Field: itemField + ".cost",
			})
		}
	}
	return issues
}

// validateHandoff reports every structural problem of the handoff section
// as an Issue, fail-closed at decode time:
//
//   - must_report: required and non-empty when the section is declared
//     (missing_field); every entry must be a documented handoff item
//     (unknown_handoff_item)
func validateHandoff(h *Handoff) []Issue {
	if len(h.MustReport) == 0 {
		return []Issue{{
			Code:    "missing_field",
			Message: "handoff.must_report is required",
			Field:   "handoff.must_report",
		}}
	}
	var issues []Issue
	for j, item := range h.MustReport {
		if !isHandoffItem(item) {
			issues = append(issues, Issue{
				Code: "unknown_handoff_item",
				Message: fmt.Sprintf("handoff item %q is not in the documented vocabulary: %s",
					item, strings.Join(HandoffItemOrder, ", ")),
				Field: fmt.Sprintf("handoff.must_report[%d]", j),
			})
		}
	}
	return issues
}

func isToolCost(s string) bool {
	for _, c := range ToolCostOrder {
		if c == s {
			return true
		}
	}
	return false
}

func isHandoffItem(s string) bool {
	for _, item := range HandoffItemOrder {
		if item == s {
			return true
		}
	}
	return false
}
