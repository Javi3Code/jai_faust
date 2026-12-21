package manifest

// Tools and handoff sections (T7 of the agent-toolbox batch, S1-S4):
// declarative knowledge an agent reads, never code jai_faust runs. The tools
// allowlist names the sanctioned tools for this repo so an agent does not
// have to guess from training data or carry a full tool manifest in its
// window; the handoff section names what a work unit must report at its
// end. Nothing here is ever executed and nothing is resolved to a binary
// path — jai_faust must not pretend to verify a tool exists, because that
// would be execution (invariant 9). Both sections fail closed at decode
// time, like the rest of the document, and a manifest without them behaves
// byte-identically everywhere (S3: additive only within version 1).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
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

// ── MCP tool identity metadata (S3) ──────────────────────────────────────

// ToolIdentity is one entry of an MCP capability's canonical per-tool digest
// list. ID is the stable tool identity <capability id>/<tool name>
// (for example mcp/postgres/query); Digest is the lowercase sha256:<64 hex>
// over the canonical JSON of the tool's declared name, description and input
// schema.
type ToolIdentity struct {
	ID     string `json:"id" yaml:"id"`
	Digest string `json:"digest" yaml:"digest"`
}

// ToolID returns the stable id of a declared MCP tool: <capability id>/<name>.
func ToolID(serverName, toolName string) string {
	return "mcp/" + serverName + "/" + toolName
}

// ToolDigest computes the canonical per-tool sha256 over the declared tool
// name, description and input schema. Absent and empty input schemas normalize
// to {} so the digest does not depend on whether a manifest wrote an empty
// mapping or omitted the field. Nothing here contacts or launches the server
// (invariant 9): this is a fingerprint of committed manifest data only.
func ToolDigest(t MCPTool) string {
	schema := t.InputSchema
	if schema == nil {
		schema = map[string]any{}
	}
	doc := map[string]any{
		"name":         t.Name,
		"description":  t.Description,
		"input_schema": schema,
	}
	b, err := json.Marshal(doc)
	if err != nil {
		// Values decoded from YAML into map[string]any are JSON-serialisable
		// by construction; keep the read path deterministic rather than panic.
		panic("manifest: non-serialisable MCP tool schema")
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ToolIdentities returns the canonical per-tool digest list for one MCP
// server, sorted by tool id. The result is non-nil so the capability document
// always carries a "tools" list (empty when the manifest declares none): the
// fingerprint input changed by design and existing MCP grants become stale.
func ToolIdentities(serverName string, tools []MCPTool) []ToolIdentity {
	out := make([]ToolIdentity, 0, len(tools))
	for _, t := range tools {
		out = append(out, ToolIdentity{ID: ToolID(serverName, t.Name), Digest: ToolDigest(t)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ToolsFromDoc extracts the per-tool identity list from a capability document's
// "tools" field. It accepts both the in-memory []ToolIdentity shape and the
// generic []any/map shape decoded from faust.lock or grants.yml, so callers
// compare old and new documents through one path. Missing or malformed yields
// nil.
func ToolsFromDoc(doc map[string]any) []ToolIdentity {
	if doc == nil {
		return nil
	}
	raw, ok := doc["tools"]
	if !ok || raw == nil {
		return nil
	}
	var out []ToolIdentity
	switch v := raw.(type) {
	case []ToolIdentity:
		out = append(out, v...)
	case []any:
		for _, item := range v {
			id, digest, ok := toolIdentityFields(item)
			if ok {
				out = append(out, ToolIdentity{ID: id, Digest: digest})
			}
		}
	default:
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func toolIdentityFields(item any) (id, digest string, ok bool) {
	switch v := item.(type) {
	case ToolIdentity:
		return v.ID, v.Digest, v.ID != ""
	case map[string]any:
		id, _ = v["id"].(string)
		digest, _ = v["digest"].(string)
		return id, digest, id != ""
	case map[any]any:
		id, _ = v["id"].(string)
		digest, _ = v["digest"].(string)
		return id, digest, id != ""
	default:
		return "", "", false
	}
}

// ChangedTools compares the per-tool digests of two capability documents and
// returns the sorted ids whose digest differs, was added or was removed.
func ChangedTools(oldDoc, newDoc map[string]any) []string {
	oldMap := map[string]string{}
	for _, t := range ToolsFromDoc(oldDoc) {
		oldMap[t.ID] = t.Digest
	}
	newMap := map[string]string{}
	for _, t := range ToolsFromDoc(newDoc) {
		newMap[t.ID] = t.Digest
	}
	seen := map[string]bool{}
	var out []string
	for id, oldDigest := range oldMap {
		seen[id] = true
		if newDigest, ok := newMap[id]; !ok || newDigest != oldDigest {
			out = append(out, id)
		}
	}
	for id := range newMap {
		if !seen[id] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// validateMCPTools reports every structural problem of declared MCP tool
// identity metadata as an Issue, fail-closed at decode time:
//
//   - name: required and unique within its server (missing_field /
//     mcp_tool_name_dup)
//   - description and input_schema: strict decoder types only
func validateMCPTools(servers []MCPServer) []Issue {
	var issues []Issue
	for i := range servers {
		seen := map[string]bool{}
		for j, tool := range servers[i].Tools {
			base := fmt.Sprintf("tooling.mcp[%d].tools[%d]", i, j)
			if tool.Name == "" {
				issues = append(issues, Issue{
					Code:    "missing_field",
					Message: base + ".name is required",
					Field:   base + ".name",
				})
				continue
			}
			if seen[tool.Name] {
				issues = append(issues, Issue{
					Code: "mcp_tool_name_dup",
					Message: fmt.Sprintf("%q is declared more than once under mcp server %q",
						tool.Name, servers[i].Name),
					Field: base + ".name",
				})
			}
			seen[tool.Name] = true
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

// validateAgents reports every structural problem of the tooling.agents
// section as an Issue, fail-closed at decode time (S1 of
// faust-agent-contract-ergonomics):
//
//   - name: required, unique within tooling.agents (missing_field /
//     agent_name_dup) — the existing duplicate-name validation pattern
//   - why and when: free strings, judged by the strict decoder's types only
//   - cwd (v5 W1b): repo-relative under the same lexical containment rule
//     jobs use — an absolute path or a .. escape is containment_violation
//
// The section is declarative knowledge: validation judges the declaration,
// never an activation — nothing here creates a grant or spawns anything. The
// ${VAR} whitelist judges cmd/cwd/env in checkProvisioningVars.
func validateAgents(agents []AgentDecl) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for i := range agents {
		a := &agents[i]
		itemField := fmt.Sprintf("tooling.agents[%d]", i)
		if a.Name == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "tooling.agents[].name is required",
				Field:   itemField + ".name",
			})
			continue
		}
		if seen[a.Name] {
			issues = append(issues, Issue{
				Code:    "agent_name_dup",
				Message: fmt.Sprintf("agent %q is declared more than once in tooling.agents", a.Name),
				Field:   itemField + ".name",
			})
		}
		seen[a.Name] = true
		// v5 W1b: the agent cwd is repo-relative under the same lexical
		// containment rule jobs use — an absolute path or a .. escape is
		// containment_violation, fail-closed at decode.
		if a.Cwd != "" {
			if filepath.IsAbs(a.Cwd) {
				issues = append(issues, Issue{
					Code:    "containment_violation",
					Message: "cwd is absolute; must be repo-relative",
					Field:   itemField + ".cwd",
				})
			} else if lexicalPathEscapes(a.Cwd) {
				issues = append(issues, Issue{
					Code:    "containment_violation",
					Message: "cwd escapes the repository root",
					Field:   itemField + ".cwd",
				})
			}
		}
	}
	return issues
}

func isHandoffItem(s string) bool {
	for _, item := range HandoffItemOrder {
		if item == s {
			return true
		}
	}
	return false
}
