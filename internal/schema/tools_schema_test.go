package schema

// Tools/handoff schema tests (T7 of the agent-toolbox batch): the served
// JSON Schema must describe the new sections exactly as the strict decoder
// implements them — closed objects, the cost and handoff-item enums derived
// from the code tables so the schema cannot drift from the decoder — and
// the violation registry must name the new fail-closed codes.

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

func props(t *testing.T, node any) map[string]any {
	t.Helper()
	m, ok := node.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %T", node)
	}
	return m
}

func TestManifestSchemaToolsAndHandoff(t *testing.T) {
	doc := Build()
	root := props(t, doc.ManifestSchema)
	top := props(t, root["properties"])

	tools, ok := top["tools"].(map[string]any)
	if !ok {
		t.Fatal("tools missing from the manifest schema properties")
	}
	if tools["additionalProperties"] != false {
		t.Fatal("tools must be a closed object (strict decode)")
	}
	toolsProps := props(t, tools["properties"])
	allowed, ok := toolsProps["allowed"].(map[string]any)
	if !ok {
		t.Fatal("tools.allowed missing")
	}
	item := props(t, allowed["items"])
	if item["additionalProperties"] != false {
		t.Fatal("tools.allowed items must be closed")
	}
	itemProps := props(t, item["properties"])
	cost := props(t, itemProps["cost"])
	enum, ok := cost["enum"].([]string)
	if !ok {
		t.Fatalf("cost enum missing or wrong type: %v", cost["enum"])
	}
	if len(enum) != len(manifest.ToolCostOrder) {
		t.Fatalf("cost enum %v must match the code table %v", enum, manifest.ToolCostOrder)
	}
	for i := range enum {
		if enum[i] != manifest.ToolCostOrder[i] {
			t.Fatalf("cost enum drift: %v vs %v", enum, manifest.ToolCostOrder)
		}
	}
	for _, key := range []string{"name", "why", "cost", "when"} {
		if _, ok := itemProps[key]; !ok {
			t.Fatalf("tools.allowed items missing %q", key)
		}
	}
	if _, ok := toolsProps["denied"]; !ok {
		t.Fatal("tools.denied missing")
	}

	handoff, ok := top["handoff"].(map[string]any)
	if !ok {
		t.Fatal("handoff missing from the manifest schema properties")
	}
	if handoff["additionalProperties"] != false {
		t.Fatal("handoff must be a closed object")
	}
	hProps := props(t, handoff["properties"])
	mr, ok := hProps["must_report"].(map[string]any)
	if !ok {
		t.Fatal("handoff.must_report missing")
	}
	hItem := props(t, mr["items"])
	hEnum, ok := hItem["enum"].([]string)
	if !ok {
		t.Fatalf("must_report enum missing: %v", hItem["enum"])
	}
	if len(hEnum) != len(manifest.HandoffItemOrder) {
		t.Fatalf("must_report enum %v must match %v", hEnum, manifest.HandoffItemOrder)
	}
	for i := range hEnum {
		if hEnum[i] != manifest.HandoffItemOrder[i] {
			t.Fatalf("must_report enum drift: %v vs %v", hEnum, manifest.HandoffItemOrder)
		}
	}
}

func TestViolationRegistryToolsHandoffCodes(t *testing.T) {
	doc := Build()
	for _, code := range []string{"tool_name_dup", "unknown_tool_cost", "unknown_handoff_item"} {
		if _, ok := doc.ErrorCodes.Violations[code]; !ok {
			t.Fatalf("violation code %s missing from the registry", code)
		}
	}
	// The section vocabulary grew tools: the unknown_section description
	// must name it.
	desc := doc.ErrorCodes.Violations["unknown_section"]
	if desc == "" || !strings.Contains(desc, "tools") {
		t.Fatalf("unknown_section description must name the tools section: %q", desc)
	}
}

// The show command entry documents the --mode flag.
func TestCommandTreeShowModeFlag(t *testing.T) {
	doc := Build()
	var show *Command
	for i := range doc.Commands {
		if doc.Commands[i].Name == "show" {
			show = &doc.Commands[i]
		}
	}
	if show == nil {
		t.Fatal("show command missing")
	}
	found := false
	for _, f := range show.Flags {
		if f == "--mode <pointer|compiled>" {
			found = true
		}
	}
	if !found {
		t.Fatalf("show flags must document --mode <pointer|compiled>: %v", show.Flags)
	}
}
