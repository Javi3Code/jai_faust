package schema

// Boundary class schema tests (T5 of the agent-toolbox batch, S1-S3): the
// served contract describes the additive boundary surface — deny_classes
// with the documented class enum, protected_paths with the same entry
// union as deny_paths — and the command tree carries `diff check` as a
// read command with the new codes in the registries.

import (
	"testing"
)

func TestBoundariesSchemaClasses(t *testing.T) {
	s := manifestSchema()
	props, ok := s["properties"].(map[string]any)
	if !ok {
		t.Fatal("schema has no properties")
	}
	boundaries, ok := props["boundaries"].(map[string]any)
	if !ok {
		t.Fatal("schema has no boundaries")
	}
	bProps, ok := boundaries["properties"].(map[string]any)
	if !ok {
		t.Fatal("boundaries has no properties")
	}

	denyClasses, ok := bProps["deny_classes"].(map[string]any)
	if !ok {
		t.Fatal("boundaries.deny_classes is not described")
	}
	if denyClasses["type"] != "array" {
		t.Errorf("boundaries.deny_classes must be an array, got %v", denyClasses["type"])
	}
	items, ok := denyClasses["items"].(map[string]any)
	if !ok {
		t.Fatal("boundaries.deny_classes has no items schema")
	}
	enum, ok := items["enum"].([]string)
	if !ok || len(enum) != 5 {
		t.Fatalf("boundaries.deny_classes items must carry the documented class enum, got: %v", items["enum"])
	}
	wantSet := map[string]bool{"git_hooks": true, "ci_workflows": true, "lifecycle_scripts": true, "shell_startup": true, "agent_config": true}
	for _, id := range enum {
		if !wantSet[id] {
			t.Errorf("deny_classes enum carries an undocumented class %q", id)
		}
		delete(wantSet, id)
	}
	if len(wantSet) != 0 {
		t.Errorf("deny_classes enum is missing classes: %v", wantSet)
	}

	protected, ok := bProps["protected_paths"].(map[string]any)
	if !ok {
		t.Fatal("boundaries.protected_paths is not described")
	}
	if protected["type"] != "array" {
		t.Errorf("boundaries.protected_paths must be an array, got %v", protected["type"])
	}
	pItems, ok := protected["items"].(map[string]any)
	if !ok {
		t.Fatal("boundaries.protected_paths has no items schema")
	}
	if _, isUnion := pItems["oneOf"].([]any); !isUnion {
		t.Errorf("boundaries.protected_paths items must be the string-or-object union, got: %v", pItems)
	}
}

func TestSchemaCommandTreeCarriesDiffCheck(t *testing.T) {
	doc := Build()
	found := false
	for _, c := range doc.Commands {
		if c.Name != "diff check" {
			continue
		}
		found = true
		if c.Class != "read" {
			t.Errorf("diff check class = %q, want read", c.Class)
		}
		hasJSON := false
		for _, fl := range c.Flags {
			if fl == "--json" {
				hasJSON = true
			}
		}
		if !hasJSON {
			t.Errorf("diff check must carry --json: %v", c.Flags)
		}
	}
	if !found {
		t.Fatal("command tree missing `diff check`")
	}
	if msg, ok := doc.ErrorCodes.Violations["unknown_class"]; !ok || msg == "" {
		t.Error("violation registry missing unknown_class")
	}
	if msg, ok := doc.ErrorCodes.Envelope["diff_violations"]; !ok || msg == "" {
		t.Error("envelope registry missing diff_violations")
	}
}
