package manifest

// Tools and handoff section tests (T7 of the agent-toolbox batch, S1-S4):
// the tools allowlist is declarative knowledge — never executed, never
// resolved to a binary path — and the handoff section declares what a work
// unit must report at its end. Both fail closed at decode time (duplicate
// name, cost outside the enum, handoff item outside the vocabulary), both
// round-trip through Encode/Parse, and a manifest without either section
// encodes byte-identically to what it encoded before (S3: additive only
// within version 1).

import (
	"strings"
	"testing"
)

const toolsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tools:
  allowed:
    - name: go
      why: builds and tests the tree
      cost: cheap
    - name: docker
      why: only when the service matrix is exercised
      cost: expensive
      when: services
  denied:
    - terraform
handoff:
  must_report:
    - changed_files
    - proof
`

// The declared sections decode into the structs with every field intact.
func TestParseToolsAndHandoffSections(t *testing.T) {
	m, issues := Parse([]byte(toolsManifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if m.Tools == nil {
		t.Fatal("tools section missing")
	}
	if len(m.Tools.Allowed) != 2 {
		t.Fatalf("allowed entries = %d, want 2", len(m.Tools.Allowed))
	}
	go0 := m.Tools.Allowed[0]
	if go0.Name != "go" || go0.Why != "builds and tests the tree" || go0.Cost != "cheap" || go0.When != "" {
		t.Fatalf("go entry wrong: %+v", go0)
	}
	dk := m.Tools.Allowed[1]
	if dk.Name != "docker" || dk.Cost != "expensive" || dk.When != "services" {
		t.Fatalf("docker entry wrong: %+v", dk)
	}
	if len(m.Tools.Denied) != 1 || m.Tools.Denied[0] != "terraform" {
		t.Fatalf("denied wrong: %+v", m.Tools.Denied)
	}
	if m.Handoff == nil || len(m.Handoff.MustReport) != 2 ||
		m.Handoff.MustReport[0] != "changed_files" || m.Handoff.MustReport[1] != "proof" {
		t.Fatalf("handoff wrong: %+v", m.Handoff)
	}
}

// Strict decode holds inside the new sections: an unknown key at the
// section level or inside an entry is unknown_field, like everywhere else.
func TestParseToolsStrictDecode(t *testing.T) {
	cases := []struct{ label, yaml, wantField string }{
		{"section key", "tools:\n  bogus: 1\n", "tools.bogus"},
		{"entry key", "tools:\n  allowed:\n    - name: go\n      colour: red\n", "tools.allowed[0].colour"},
		{"handoff key", "handoff:\n  should: maybe\n", "handoff.should"},
	}
	for _, c := range cases {
		m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n" + c.yaml))
		if m == nil {
			// A strict-decode type error still yields a usable manifest.
			m = &Manifest{}
		}
		found := false
		for _, iss := range issues {
			if iss.Code == "unknown_field" {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: no unknown_field among %+v", c.label, issues)
		}
	}
}

// name is required: an allowed entry without one is missing_field.
func TestParseToolNameRequired(t *testing.T) {
	m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n" +
		"tools:\n  allowed:\n    - why: no name here\n      cost: cheap\n"))
	if m == nil {
		m = &Manifest{}
	}
	found := false
	for _, iss := range issues {
		if iss.Code == "missing_field" && strings.Contains(iss.Field, "tools.allowed[0].name") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no missing_field on tools.allowed[0].name: %+v", issues)
	}
}

// A duplicate name is tool_name_dup, reported on the second occurrence.
func TestParseToolNameDup(t *testing.T) {
	m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n" +
		"tools:\n  allowed:\n    - name: go\n      cost: cheap\n    - name: go\n      cost: expensive\n"))
	if m == nil {
		m = &Manifest{}
	}
	dups := 0
	for _, iss := range issues {
		if iss.Code == "tool_name_dup" {
			dups++
			if !strings.Contains(iss.Field, "tools.allowed[1].name") {
				t.Fatalf("tool_name_dup field wrong: %+v", iss)
			}
		}
	}
	if dups != 1 {
		t.Fatalf("tool_name_dup count = %d, want 1: %+v", dups, issues)
	}
}

// cost is an enum: anything outside cheap|moderate|expensive is
// unknown_tool_cost; the three documented values decode clean.
func TestParseToolCostEnum(t *testing.T) {
	m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n" +
		"tools:\n  allowed:\n    - name: go\n      cost: verycheap\n"))
	if m == nil {
		m = &Manifest{}
	}
	found := false
	for _, iss := range issues {
		if iss.Code == "unknown_tool_cost" && strings.Contains(iss.Field, "tools.allowed[0].cost") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no unknown_tool_cost: %+v", issues)
	}
	for _, cost := range []string{"cheap", "moderate", "expensive"} {
		m, issues := Parse([]byte("version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n" +
			"tools:\n  allowed:\n    - name: go\n      cost: " + cost + "\n"))
		if m == nil {
			m = &Manifest{}
		}
		for _, iss := range issues {
			if iss.Code == "unknown_tool_cost" {
				t.Fatalf("cost %q must be valid: %+v", cost, issues)
			}
		}
	}
}

// The handoff vocabulary is validated fail-closed: an item outside the
// documented set is unknown_handoff_item, and a declared handoff section
// without must_report is missing_field. A null handoff is absent.
func TestParseHandoffVocabulary(t *testing.T) {
	base := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n"

	m, issues := Parse([]byte(base + "handoff:\n  must_report:\n    - changed_files\n    - bogus\n"))
	if m == nil {
		m = &Manifest{}
	}
	found := false
	for _, iss := range issues {
		if iss.Code == "unknown_handoff_item" && strings.Contains(iss.Field, "handoff.must_report[1]") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no unknown_handoff_item: %+v", issues)
	}

	// Every documented item is valid.
	for _, item := range HandoffItemOrder {
		m, issues := Parse([]byte(base + "handoff:\n  must_report:\n    - " + item + "\n"))
		if m == nil {
			m = &Manifest{}
		}
		for _, iss := range issues {
			if iss.Code == "unknown_handoff_item" {
				t.Fatalf("item %q must be valid: %+v", item, issues)
			}
		}
	}

	// A declared handoff section without must_report declares nothing:
	// missing_field, fail-closed.
	m, issues = Parse([]byte(base + "handoff: {}\n"))
	if m == nil {
		m = &Manifest{}
	}
	found = false
	for _, iss := range issues {
		if iss.Code == "missing_field" && strings.Contains(iss.Field, "handoff.must_report") {
			found = true
		}
	}
	if !found {
		t.Fatalf("empty handoff must be missing_field: %+v", issues)
	}

	// A null handoff is absent: no issue at all.
	m, issues = Parse([]byte(base + "handoff:\n"))
	if m == nil {
		m = &Manifest{}
	}
	if m.Handoff != nil {
		t.Fatalf("null handoff must decode absent: %+v", m.Handoff)
	}
	for _, iss := range issues {
		if strings.Contains(iss.Field, "handoff") {
			t.Fatalf("null handoff must be silent: %+v", issues)
		}
	}
}

// Encode emits the sections in the canonical order (after tooling, before
// context), omitempty on every optional field, and round-trips.
func TestEncodeToolsAndHandoff(t *testing.T) {
	m, issues := Parse([]byte(toolsManifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: A demo repository.\npath: .\n" +
		"tools:\n" +
		"  allowed:\n" +
		"    - name: go\n" +
		"      why: builds and tests the tree\n" +
		"      cost: cheap\n" +
		"    - name: docker\n" +
		"      why: only when the service matrix is exercised\n" +
		"      cost: expensive\n" +
		"      when: services\n" +
		"  denied:\n" +
		"    - terraform\n" +
		"handoff:\n" +
		"  must_report:\n" +
		"    - changed_files\n" +
		"    - proof\n"
	if string(got) != want {
		t.Fatalf("Encode =\n%s\nwant =\n%s", got, want)
	}
	// Round-trip and determinism.
	m2, issues := Parse(got)
	if len(issues) != 0 {
		t.Fatalf("round-trip issues: %+v", issues)
	}
	again, _ := Encode(m2)
	if string(again) != string(got) {
		t.Fatalf("encode not deterministic:\n%s\n%s", got, again)
	}
}

// A manifest without the sections encodes byte-identically to what it
// encoded before they existed (S3 preservation gate).
func TestEncodeOmitsToolsAndHandoffWhenUndeclared(t *testing.T) {
	m := &Manifest{
		Version: 1,
		Name:    "demo",
		Short:   "demo",
		Purpose: "p.",
		Path:    ".",
	}
	got, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	want := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: .\n"
	if string(got) != want {
		t.Fatalf("Encode = %q, want %q", got, want)
	}
}

// The tools vocabulary constants drive both the decoder and the served
// schema; pin their documented values.
func TestToolVocabularyConstants(t *testing.T) {
	if strings.Join(ToolCostOrder, ",") != "cheap,moderate,expensive" {
		t.Fatalf("ToolCostOrder = %v", ToolCostOrder)
	}
	if strings.Join(HandoffItemOrder, ",") != "changed_files,proof,assumptions,open_loops" {
		t.Fatalf("HandoffItemOrder = %v", HandoffItemOrder)
	}
}

const mcpToolsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
tooling:
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      tools:
        - name: query
          description: "Run a read-only SQL query"
          input_schema:
            type: object
            properties:
              sql:
                type: string
            required: [sql]
        - name: list_tables
          description: "List tables"
          input_schema:
            type: object
`

// Declared MCP tool identity metadata decodes strictly, validates fail-closed
// and round-trips through Encode.
func TestParseMCPToolDeclarations(t *testing.T) {
	m, issues := Parse([]byte(mcpToolsManifest))
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if m.Tooling == nil || len(m.Tooling.MCP) != 1 || len(m.Tooling.MCP[0].Tools) != 2 {
		t.Fatalf("declared MCP tools missing: %+v", m.Tooling)
	}
	q := m.Tooling.MCP[0].Tools[0]
	if q.Name != "query" || q.Description != "Run a read-only SQL query" || q.InputSchema["type"] != "object" {
		t.Fatalf("query tool decoded wrong: %+v", q)
	}
	enc, err := Encode(m)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	m2, issues := Parse(enc)
	if len(issues) != 0 {
		t.Fatalf("round-trip issues: %+v\n%s", issues, enc)
	}
	if len(m2.Tooling.MCP[0].Tools) != 2 || m2.Tooling.MCP[0].Tools[1].Name != "list_tables" {
		t.Fatalf("round-trip lost tool declarations: %+v", m2.Tooling.MCP[0].Tools)
	}
}

func TestParseMCPToolValidationFailClosed(t *testing.T) {
	base := "version: 1\nname: demo\nshort: demo\npurpose: p.\npath: \".\"\n" +
		"tooling:\n  mcp:\n    - name: postgres\n      transport: stdio\n      command: npx\n      tools:\n"

	cases := []struct {
		label string
		yaml  string
		code  string
		field string
	}{
		{"missing name", base + "        - description: no name\n", "missing_field", "tooling.mcp[0].tools[0].name"},
		{"duplicate name", base + "        - name: query\n        - name: query\n", "mcp_tool_name_dup", "tooling.mcp[0].tools[1].name"},
		{"unknown tool key", base + "        - name: query\n          bogus: x\n", "unknown_field", ""},
	}
	for _, c := range cases {
		m, issues := Parse([]byte(c.yaml))
		if m == nil {
			m = &Manifest{}
		}
		found := false
		for _, iss := range issues {
			if iss.Code == c.code && (c.field == "" || iss.Field == c.field) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: no %s (field %q) among %+v", c.label, c.code, c.field, issues)
		}
	}
}

// Absent and empty input_schema normalize to the same canonical digest, so a
// manifest that omits the field and one that writes `{}` identify the same
// declared tool; a non-empty schema still changes the digest.
func TestToolDigestSchemaNormalization(t *testing.T) {
	nilSchema := ToolDigest(MCPTool{Name: "query", Description: "read-only"})
	emptySchema := ToolDigest(MCPTool{Name: "query", Description: "read-only", InputSchema: map[string]any{}})
	if nilSchema != emptySchema {
		t.Fatalf("nil and empty input_schema produced different digests: %s != %s", nilSchema, emptySchema)
	}
	nonEmpty := ToolDigest(MCPTool{
		Name:        "query",
		Description: "read-only",
		InputSchema: map[string]any{"type": "object"},
	})
	if nonEmpty == nilSchema {
		t.Fatalf("non-empty input_schema left the digest unchanged: %s", nonEmpty)
	}
}
