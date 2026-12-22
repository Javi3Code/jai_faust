package schema

// Boundaries schema tests (T1, S3): the emitted JSON Schema describes the
// boundary entry union — a bare string or an object {pattern, why} with
// additionalProperties false — so the schema stays honest with the strict
// decoder.

import (
	"testing"
)

func TestBoundariesSchemaEntryUnion(t *testing.T) {
	s := manifestSchema()
	props, ok := s["properties"].(map[string]any)
	if !ok {
		t.Fatal("schema has no properties")
	}
	boundaries, ok := props["boundaries"].(map[string]any)
	if !ok {
		t.Fatal("schema has no boundaries")
	}
	if boundaries["additionalProperties"] != false {
		t.Error("boundaries must stay closed (additionalProperties false)")
	}
	bProps, ok := boundaries["properties"].(map[string]any)
	if !ok {
		t.Fatal("boundaries has no properties")
	}
	for _, key := range []string{"deny_paths", "deny_commands"} {
		list, ok := bProps[key].(map[string]any)
		if !ok {
			t.Fatalf("boundaries.%s is not an object", key)
		}
		if list["type"] != "array" {
			t.Errorf("boundaries.%s must be an array", key)
		}
		items, ok := list["items"].(map[string]any)
		if !ok {
			t.Fatalf("boundaries.%s has no items schema", key)
		}
		oneOf, ok := items["oneOf"].([]any)
		if !ok || len(oneOf) != 2 {
			t.Fatalf("boundaries.%s items must be the string-or-object union, got: %v", key, items)
		}
		// Branch 1: the bare string (the existing form, unchanged).
		strBranch, ok := oneOf[0].(map[string]any)
		if !ok || strBranch["type"] != "string" {
			t.Errorf("boundaries.%s union branch 0 must be a string, got: %v", key, oneOf[0])
		}
		// Branch 2: {pattern required, why optional, closed}.
		objBranch, ok := oneOf[1].(map[string]any)
		if !ok || objBranch["type"] != "object" {
			t.Fatalf("boundaries.%s union branch 1 must be an object, got: %v", key, oneOf[1])
		}
		if objBranch["additionalProperties"] != false {
			t.Errorf("boundaries.%s entry object must stay closed", key)
		}
		req, ok := objBranch["required"].([]string)
		if !ok || len(req) != 1 || req[0] != "pattern" {
			t.Errorf("boundaries.%s entry object must require pattern, got: %v", key, objBranch["required"])
		}
		objProps, ok := objBranch["properties"].(map[string]any)
		if !ok {
			t.Fatalf("boundaries.%s entry object has no properties", key)
		}
		pattern, ok := objProps["pattern"].(map[string]any)
		if !ok || pattern["type"] != "string" {
			t.Errorf("boundaries.%s entry pattern must be a string", key)
		}
		why, ok := objProps["why"].(map[string]any)
		if !ok || why["type"] != "string" {
			t.Errorf("boundaries.%s entry why must be an optional string", key)
		}
	}
}
