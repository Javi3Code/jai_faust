package schema

// Task-routed context schema tests (T6 of the agent-toolbox batch, S4): the
// served contract describes the additive context.tasks surface — strict at
// every level, the section vocabulary and the budget floor carried in
// descriptions — and the command tree and code registries carry the new
// surface: `show --task <s>` and the decode-time codes unknown_section,
// task_id_dup and invalid_budget_tokens.

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

func TestContextTasksSchema(t *testing.T) {
	s := manifestSchema()
	props, ok := s["properties"].(map[string]any)
	if !ok {
		t.Fatal("schema has no properties")
	}
	context, ok := props["context"].(map[string]any)
	if !ok {
		t.Fatal("schema has no context")
	}
	if context["additionalProperties"] != false {
		t.Fatal("context must stay strict")
	}
	cProps, ok := context["properties"].(map[string]any)
	if !ok {
		t.Fatal("context has no properties")
	}
	tasks, ok := cProps["tasks"].(map[string]any)
	if !ok {
		t.Fatal("context.tasks is not described")
	}
	if tasks["type"] != "array" {
		t.Fatalf("context.tasks type = %v, want array", tasks["type"])
	}
	items, ok := tasks["items"].(map[string]any)
	if !ok || items["additionalProperties"] != false {
		t.Fatalf("context.tasks items must be a strict object: %v", tasks["items"])
	}
	req, _ := items["required"].([]string)
	reqSet := map[string]bool{}
	for _, r := range req {
		reqSet[r] = true
	}
	for _, field := range []string{"id", "triggers", "sections"} {
		if !reqSet[field] {
			t.Fatalf("context.tasks item must require %q: %v", field, req)
		}
	}
	iProps, ok := items["properties"].(map[string]any)
	if !ok {
		t.Fatal("context.tasks item has no properties")
	}
	budget, ok := iProps["budget_tokens"].(map[string]any)
	if !ok || budget["type"] != "integer" {
		t.Fatalf("budget_tokens must be an integer: %v", iProps["budget_tokens"])
	}
	if min, ok := budget["minimum"].(float64); !ok || min != float64(manifest.ContextTaskBudgetFloor) {
		t.Fatalf("budget_tokens minimum must be the documented floor (%d): %v", manifest.ContextTaskBudgetFloor, budget["minimum"])
	}
	sections, ok := iProps["sections"].(map[string]any)
	if !ok || sections["type"] != "array" {
		t.Fatalf("sections must be an array: %v", iProps["sections"])
	}
	desc, _ := sections["description"].(string)
	for _, want := range []string{"commands", "services", "boundaries", "tooling", "context", "environment", "unknown_section"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("sections description must carry %q: %q", want, desc)
		}
	}
}

func TestContextTasksErrorCodesRegistered(t *testing.T) {
	doc := Build()
	for _, code := range []string{"unknown_section", "task_id_dup", "invalid_budget_tokens"} {
		msg, ok := doc.ErrorCodes.Violations[code]
		if !ok || msg == "" {
			t.Fatalf("violation code %q missing from the registry: %v", code, doc.ErrorCodes.Violations)
		}
	}
}

func TestShowTaskInCommandTree(t *testing.T) {
	doc := Build()
	for _, cmd := range doc.Commands {
		if cmd.Name != "show" {
			continue
		}
		found := false
		for _, f := range cmd.Flags {
			if f == "--task <s>" {
				found = true
			}
		}
		if !found {
			t.Fatalf("show command tree must carry --task <s>: %v", cmd.Flags)
		}
		return
	}
	t.Fatal("show command missing from the tree")
}
