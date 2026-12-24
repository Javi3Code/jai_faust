package manifest

// The Faust Agent Spec surface (S1 of odd/tasks/faust-external-review-consolidation.md,
// task T1): the additive agent-definition fields of tooling.agents — identity
// (id, version, description), capabilities, references, constraints (the
// agent_profile deny model reused, never duplicated) and inheritance (a
// parent agent reference whose fields the child inherits/overrides).
//
// The surface is additive to the existing manifest contract: every member is
// optional and omitempty, so a manifest whose agents declare none of them
// decodes and encodes exactly as before (the preservation floor is pinned by
// TestAgentSpecAbsentByteIdentical). The section is decoded by hand from the
// YAML node (like boundaries, hooks, acp, memory and agent_profile):
// yaml.v3's struct decode is lenient where the contract is strict (scalars
// coerce into strings), so the node tags are the authority. An unknown member
// under an agent entry or under constraints is unknown_field, a non-string
// member, a non-list capabilities/references, a non-mapping constraints and a
// non-string list entry are decode_error (the PRE-EXISTING members name,
// why, when, cmd, cwd and env keep the baseline lenient scalar acceptance),
// and an unknown constraints deny_classes id is unknown_class — the existing
// class validation is reused exactly like agent_profile. All exit 2 at every
// reader, fail closed.
//
// Inheritance (inherits) names another agent declared in the same
// tooling.agents section. It fails closed at decode time like the rest of
// the document, reusing the composition cycle conventions: an inherits cycle
// is agent_inherit_cycle, a chain beyond AgentInheritMaxDepth is
// agent_inherit_depth and an unknown parent is agent_inherit_unknown (all
// exit 2). Resolution (ResolveAgentSpecs) is deterministic: the parent's
// effective declaration is resolved first (memoized), the child's declared
// fields override it, LIST members are REPLACED by the nearest layer that
// declares them (the composition rule), and constraints compose
// MONOTONICALLY — the child's restrictions are added to the parent's, never
// replacing or lifting them (the restrict-only rule inherited). The resolved
// declaration does not carry the inherits member: the link is consumed by
// the resolution, exactly like composition.refs.
//
// The surface is declarative knowledge (SPEC §13 principle 5): it never
// grants, never activates — no capability, no fingerprint, no grant
// interaction, no spawn, no new exit code.

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// AgentInheritMaxDepth is the documented agent-inheritance depth limit,
// consistent with CompositionMaxDepth: the inheriting agent itself is depth
// 1, so a chain of exactly AgentInheritMaxDepth agents resolves clean and
// the next link is agent_inherit_depth (exit 2).
const AgentInheritMaxDepth = CompositionMaxDepth

// ── decode: the tooling section ────────────────────────────────────────────
//
// tooling is decoded by hand because its agents section is the Faust Agent
// Spec surface and needs the strict member typing the lenient struct decode
// cannot express (and the constraints member reuses the agent_profile deny
// model, whose strict decode is hand-rolled by construction). The remaining
// members (mcp, skills, subagents, permissions, model) keep the semantics
// the top-level struct decode gave them — strict unknown-field rejection and
// the same type errors — through the established node→bytes→struct pattern
// the commands section already uses.

// decodeTooling strictly decodes the tooling node: the only keys are mcp,
// skills, subagents, agents, permissions and model; an unknown key is
// unknown_field. A null or absent node yields a nil *Tooling.
func decodeTooling(node *yaml.Node) (*Tooling, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: "tooling must be a mapping",
			Field:   "tooling",
		}}
	}
	t := &Tooling{}
	var issues []Issue
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		field := "tooling." + key
		switch key {
		case "mcp":
			issues = append(issues, decodeToolingMember(val, field, &t.MCP)...)
		case "skills":
			issues = append(issues, decodeToolingMember(val, field, &t.Skills)...)
		case "subagents":
			issues = append(issues, decodeToolingMember(val, field, &t.Subagents)...)
		case "agents":
			agents, iss := decodeAgents(val)
			issues = append(issues, iss...)
			t.Agents = agents
		case "permissions":
			issues = append(issues, decodeToolingMember(val, field, &t.Permissions)...)
		case "model":
			issues = append(issues, decodeToolingMember(val, field, &t.Model)...)
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.Tooling", key),
				Field:   field,
			})
		}
	}
	return t, issues
}

// decodeToolingMember decodes one non-agents tooling member through the
// node→bytes→struct pattern (the commands pattern): strict unknown-field
// rejection and the same type errors the top-level struct decode produced,
// with the member's field path named on every issue.
func decodeToolingMember(node *yaml.Node, field string, out any) []Issue {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil
	}
	b, err := yaml.Marshal(node)
	if err != nil {
		return []Issue{{
			Code:    "decode_error",
			Message: field + ": " + err.Error(),
			Field:   field,
		}}
	}
	sub := yaml.NewDecoder(bytes.NewReader(b))
	sub.KnownFields(true)
	if err := sub.Decode(out); err != nil {
		var te *yaml.TypeError
		if errors.As(err, &te) {
			var issues []Issue
			for _, e := range te.Errors {
				code := "decode_error"
				if strings.Contains(e, "not found in type") {
					code = "unknown_field"
				}
				issues = append(issues, Issue{Code: code, Message: e, Field: field})
			}
			return issues
		}
		return []Issue{{Code: "decode_error", Message: err.Error(), Field: field}}
	}
	return nil
}

// ── decode: the agents section (the Faust Agent Spec surface) ─────────────

// decodeAgents strictly decodes the tooling.agents node: a sequence of agent
// declarations, each decoded by decodeAgentEntry. A null or absent node
// yields a nil slice; a non-sequence is decode_error.
func decodeAgents(node *yaml.Node) ([]AgentDecl, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: "tooling.agents must be a list",
			Field:   "tooling.agents",
		}}
	}
	agents := make([]AgentDecl, 0, len(node.Content))
	var issues []Issue
	for i, item := range node.Content {
		field := fmt.Sprintf("tooling.agents[%d]", i)
		ag, iss := decodeAgentEntry(item, field)
		issues = append(issues, iss...)
		agents = append(agents, ag)
	}
	return agents, issues
}

// decodeAgentEntry strictly decodes one tooling.agents entry — the Faust
// Agent Spec surface. The closed member set is name, why, when, cmd, cwd,
// env (the existing declaration) plus id, version, description,
// capabilities, references, constraints and inherits (the additive agent
// spec): an unknown member is unknown_field naming the member. The NEW
// members are strict — a non-string scalar is decode_error (the node tags
// are the authority — yaml.v3's struct decode would coerce 42 into "42") —
// while the PRE-EXISTING members (name, why, when, cmd, cwd, env) keep the
// baseline lenient acceptance (any scalar coerces), so a manifest that
// parsed clean at baseline never fails closed here. A null member is absent,
// and constraints is decoded by the shared restrict-profile decoder with the
// agent_profile semantics reused verbatim (including the unknown_class rule
// for deny_classes). An entry that is not a mapping is decode_error.
func decodeAgentEntry(node *yaml.Node, field string) (AgentDecl, []Issue) {
	var ag AgentDecl
	var issues []Issue
	if node.Kind != yaml.MappingNode {
		return ag, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a mapping",
			Field:   field,
		}}
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		member := field + "." + key
		switch key {
		case "name", "why", "when", "cmd", "cwd":
			s, ok, iss := decodeAgentLegacyString(val, member)
			issues = append(issues, iss...)
			if !ok {
				continue
			}
			switch key {
			case "name":
				ag.Name = s
			case "why":
				ag.Why = s
			case "when":
				ag.When = s
			case "cmd":
				ag.Cmd = s
			case "cwd":
				ag.Cwd = s
			}
		case "id", "version", "description":
			s, ok, iss := decodeAgentString(val, member)
			issues = append(issues, iss...)
			if !ok {
				continue
			}
			switch key {
			case "id":
				ag.ID = s
			case "version":
				ag.Version = s
			case "description":
				ag.Description = s
			}
		case "env":
			if val.Kind == 0 || (val.Kind == yaml.ScalarNode && val.Tag == "!!null") {
				continue // a null member is absent
			}
			if val.Kind != yaml.MappingNode {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: member + " must be a mapping",
					Field:   member,
				})
				continue
			}
			env := map[string]string{}
			for j := 0; j+1 < len(val.Content); j += 2 {
				k := val.Content[j].Value
				v := val.Content[j+1]
				envField := member + "." + k
				if v.Kind != yaml.ScalarNode {
					// the baseline lenient decode coerced any scalar env value.
					issues = append(issues, Issue{
						Code:    "decode_error",
						Message: envField + " must be a string",
						Field:   envField,
					})
					continue
				}
				env[k] = v.Value
			}
			ag.Env = env
		case "capabilities", "references":
			strs, iss := decodeAgentStringList(val, member)
			issues = append(issues, iss...)
			if key == "capabilities" {
				ag.Capabilities = strs
			} else {
				ag.References = strs
			}
		case "constraints":
			if val.Kind == 0 || (val.Kind == yaml.ScalarNode && val.Tag == "!!null") {
				continue // a null member is absent
			}
			// The agent_profile deny model is REUSED, never duplicated: the
			// same restrict-only decoder, the same codes, the same class
			// validation — only the field prefix differs.
			c, iss := decodeRestrictProfile(val, member)
			issues = append(issues, iss...)
			ag.Constraints = c
		case "inherits":
			s, ok, iss := decodeAgentString(val, member)
			issues = append(issues, iss...)
			if !ok {
				continue
			}
			if s == "" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: member + " must not be empty: an inherits reference is the name of a parent agent declared in tooling.agents",
					Field:   member,
				})
				continue
			}
			ag.Inherits = s
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.AgentDecl", key),
				Field:   member,
			})
		}
	}
	return ag, issues
}

// decodeAgentString decodes one string member of an agent entry: a null node
// is absent (ok false, no issue); a non-string scalar is decode_error (the
// node tag is the authority — 42 is not "42" here, unlike the lenient struct
// decode the section used before the agent spec). It applies only to the NEW
// members (id, version, description, inherits).
func decodeAgentString(node *yaml.Node, field string) (string, bool, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return "", false, nil
	}
	if node.Kind != yaml.ScalarNode || node.Tag != "!!str" {
		return "", false, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a string",
			Field:   field,
		}}
	}
	return node.Value, true, nil
}

// decodeAgentLegacyString decodes one string member of the PRE-EXISTING agent
// declaration (name, why, when, cmd, cwd): the baseline lenient struct decode
// accepted any scalar here (yaml.v3 coerces 42 into "42") and that
// acceptance is part of the contract (review finding
// R4-STRICT-LEGACY-AGENT-SCALARS). A null node is absent (ok false, no
// issue); a non-scalar is decode_error, as the baseline also refused it.
func decodeAgentLegacyString(node *yaml.Node, field string) (string, bool, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return "", false, nil
	}
	if node.Kind != yaml.ScalarNode {
		return "", false, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a string",
			Field:   field,
		}}
	}
	return node.Value, true, nil
}

// decodeAgentStringList decodes one capabilities/references list: a null node
// is absent; a non-sequence is decode_error; every entry must be a non-empty
// string (a capability is a name and a reference is a path or an agent name —
// nothing fails closed, the composition.refs empty-ref rule reused). A null
// entry (`~`/`null`) or an empty entry is decode_error, never a declared
// value: yaml.v3 keeps the raw scalar text in the node value, so `~`/`null`
// would otherwise become a literal capability/reference name — the same
// fail-closed rule the hooks decoder follows (R1-002) and the agent_profile
// deny-model list decoder shares. A DECLARED sequence (even an empty one)
// yields a non-nil slice, so the inheritance override can tell "declared
// empty" (wins with an empty result, the composition section-presence rule)
// from "absent" (nil, inherits the parent).
func decodeAgentStringList(node *yaml.Node, field string) ([]string, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a list",
			Field:   field,
		}}
	}
	// Non-nil from the start: a declared empty sequence is a declared member.
	strs := []string{}
	var issues []Issue
	for i, item := range node.Content {
		itemField := fmt.Sprintf("%s[%d]", field, i)
		if item.Kind != yaml.ScalarNode || (item.Tag != "!!str" && item.Tag != "!!null") {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: itemField + " must be a string",
				Field:   itemField,
			})
			continue
		}
		if item.Tag == "!!null" || item.Value == "" {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: itemField + " must not be null or empty: a capability is a name and a reference is a path or an agent name",
				Field:   itemField,
			})
			continue
		}
		strs = append(strs, item.Value)
	}
	return strs, issues
}

// ── inheritance: validation and resolution ─────────────────────────────────

// validateAgentInheritance fails closed at decode time like the rest of the
// document, reusing the composition cycle conventions: an inherits reference
// naming no declared agent is agent_inherit_unknown, a cycle is
// agent_inherit_cycle and a chain beyond AgentInheritMaxDepth is
// agent_inherit_depth — all exit 2, all reported at the inherits member of
// the declaration that owns the chain. The walk is deterministic: each
// declaration walks its own chain once, in declaration order, and the first
// occurrence of a name is the parent it resolves to (duplicate names are
// already reported by validateAgents as agent_name_dup).
func validateAgentInheritance(agents []AgentDecl) []Issue {
	index := map[string]int{}
	for i := range agents {
		if agents[i].Name != "" {
			if _, dup := index[agents[i].Name]; !dup {
				index[agents[i].Name] = i
			}
		}
	}
	var issues []Issue
	for i := range agents {
		ag := &agents[i]
		if ag.Inherits == "" {
			continue
		}
		field := fmt.Sprintf("tooling.agents[%d].inherits", i)
		chain := []string{ag.Name}
		seen := map[string]bool{ag.Name: true}
		cur := ag
		for cur.Inherits != "" {
			parentName := cur.Inherits
			pi, ok := index[parentName]
			if !ok {
				issues = append(issues, Issue{
					Code:    "agent_inherit_unknown",
					Message: fmt.Sprintf("agent %q inherits %q, which no tooling.agents entry declares", ag.Name, parentName),
					Field:   field,
				})
				break
			}
			if seen[parentName] {
				issues = append(issues, Issue{
					Code:    "agent_inherit_cycle",
					Message: fmt.Sprintf("agent %q inherits a cycle: %s", ag.Name, strings.Join(append(chain, parentName), " -> ")),
					Field:   field,
				})
				break
			}
			if len(chain)+1 > AgentInheritMaxDepth {
				issues = append(issues, Issue{
					Code:    "agent_inherit_depth",
					Message: fmt.Sprintf("agent %q inheritance chain exceeds the depth limit of %d", ag.Name, AgentInheritMaxDepth),
					Field:   field,
				})
				break
			}
			chain = append(chain, parentName)
			seen[parentName] = true
			cur = &agents[pi]
		}
	}
	return issues
}

// ResolveAgentSpecs resolves the inheritance of the tooling.agents section
// and returns the effective declarations in declaration order: the parent's
// effective declaration (resolved first, memoized) overridden by the fields
// the agent declares. A declared field (non-zero value) wins; LIST members
// (capabilities, references, env) are REPLACED by the nearest layer that
// declares them, never concatenated (the composition rule); constraints
// compose MONOTONICALLY — the child's restrictions are added to the parent's,
// never replacing or lifting them (the restrict-only rule inherited). The
// resolved declaration does not carry the inherits member: the link is
// consumed by the resolution, exactly like composition.refs.
//
// The resolver is defensive: a cyclic, too deep or unknown-parent input is
// reported with the same codes the decode-time validation uses (exit 2 at
// every reader), and duplicate names are reported as agent_name_dup. The
// input slice is never mutated.
func ResolveAgentSpecs(agents []AgentDecl) ([]AgentDecl, []Issue) {
	index := map[string]int{}
	for i := range agents {
		if agents[i].Name != "" {
			if _, dup := index[agents[i].Name]; !dup {
				index[agents[i].Name] = i
			}
		}
	}
	var issues []Issue
	seen := map[string]bool{}
	for i := range agents {
		name := agents[i].Name
		if name != "" && seen[name] {
			issues = append(issues, Issue{
				Code:    "agent_name_dup",
				Message: fmt.Sprintf("agent %q is declared more than once in tooling.agents", name),
				Field:   fmt.Sprintf("tooling.agents[%d].name", i),
			})
		}
		seen[name] = true
	}

	out := make([]AgentDecl, len(agents))
	memo := map[string]AgentDecl{}
	resolving := map[string]bool{}
	for i := range agents {
		eff, iss := resolveAgentSpec(agents, index, memo, resolving, i, 1)
		issues = append(issues, iss...)
		out[i] = eff
	}
	return out, issues
}

// resolveAgentSpec resolves the effective declaration of agents[i]: depth is
// the chain length (the agent itself is 1). Only clean resolutions are
// memoized — a parent whose resolution carried issues is re-resolved (and
// re-reported) for every consumer, never silently reused as clean.
func resolveAgentSpec(agents []AgentDecl, index map[string]int, memo map[string]AgentDecl, resolving map[string]bool, i, depth int) (AgentDecl, []Issue) {
	ag := agents[i]
	if eff, ok := memo[ag.Name]; ok {
		return eff, nil
	}
	if resolving[ag.Name] {
		return ag, []Issue{{
			Code:    "agent_inherit_cycle",
			Message: fmt.Sprintf("agent %q inherits a cycle", ag.Name),
			Field:   fmt.Sprintf("tooling.agents[%d].inherits", i),
		}}
	}
	resolving[ag.Name] = true
	defer delete(resolving, ag.Name)

	base := ag
	var issues []Issue
	if ag.Inherits != "" {
		field := fmt.Sprintf("tooling.agents[%d].inherits", i)
		pi, ok := index[ag.Inherits]
		switch {
		case !ok:
			issues = append(issues, Issue{
				Code:    "agent_inherit_unknown",
				Message: fmt.Sprintf("agent %q inherits %q, which no tooling.agents entry declares", ag.Name, ag.Inherits),
				Field:   field,
			})
		case depth+1 > AgentInheritMaxDepth:
			issues = append(issues, Issue{
				Code:    "agent_inherit_depth",
				Message: fmt.Sprintf("agent %q inheritance chain exceeds the depth limit of %d", ag.Name, AgentInheritMaxDepth),
				Field:   field,
			})
		default:
			parent, piss := resolveAgentSpec(agents, index, memo, resolving, pi, depth+1)
			issues = append(issues, piss...)
			if len(piss) == 0 {
				base = overrideAgentSpec(parent, ag)
			}
		}
	}
	// The inherits member is consumed by the resolution, exactly like
	// composition.refs: the effective declaration does not carry it.
	base.Inherits = ""
	// Deep copy at the resolution boundary (the composition-boundary
	// guarantee, S4/L4 of odd/tasks/faust-lts-consolidation.md): the
	// effective declaration never aliases the input declaration or another
	// agent's effective declaration — every slice, map and pointer member
	// (Env, Capabilities, References, Constraints) is a fresh value, so
	// mutating a resolved declaration never changes an input or a sibling.
	// The nil/empty distinction is preserved, so the JSON/YAML output is
	// byte-identical.
	base.Env = copyStringMap(base.Env)
	base.Capabilities = copyStrings(base.Capabilities)
	base.References = copyStrings(base.References)
	base.Constraints = copyAgentProfile(base.Constraints)
	if len(issues) == 0 {
		memo[ag.Name] = base
	}
	return base, issues
}

// overrideAgentSpec composes one inheritance step: the child's declaration
// (its identity — name — is always the child's) with every field the child
// does not declare taken from the parent's effective declaration. LIST
// members are REPLACED by the nearest layer that declares them (the
// composition rule); constraints compose monotonically (the restrict-only
// rule inherited — see mergeAgentConstraints).
func overrideAgentSpec(parent, child AgentDecl) AgentDecl {
	out := child
	if out.Why == "" {
		out.Why = parent.Why
	}
	if out.When == "" {
		out.When = parent.When
	}
	if out.Cmd == "" {
		out.Cmd = parent.Cmd
	}
	if out.Cwd == "" {
		out.Cwd = parent.Cwd
	}
	if out.Env == nil {
		out.Env = parent.Env
	}
	if out.ID == "" {
		out.ID = parent.ID
	}
	if out.Version == "" {
		out.Version = parent.Version
	}
	if out.Description == "" {
		out.Description = parent.Description
	}
	if out.Capabilities == nil {
		out.Capabilities = parent.Capabilities
	}
	if out.References == nil {
		out.References = parent.References
	}
	out.Constraints = mergeAgentConstraints(parent.Constraints, child.Constraints)
	return out
}

// mergeAgentConstraints composes two restrict-only profiles MONOTONICALLY:
// the child's restrictions are added to the parent's (parent entries first,
// declaration order preserved), never replacing or lifting them — a child can
// add restrictions, never remove one its parent declared. why is the child's
// when declared, the parent's otherwise.
func mergeAgentConstraints(parent, child *AgentProfile) *AgentProfile {
	if parent == nil && child == nil {
		return nil
	}
	if parent == nil {
		return child
	}
	if child == nil {
		return parent
	}
	out := &AgentProfile{Why: child.Why}
	if out.Why == "" {
		out.Why = parent.Why
	}
	out.DenyPaths = concatAgentStrings(parent.DenyPaths, child.DenyPaths)
	out.DenyCommands = concatAgentStrings(parent.DenyCommands, child.DenyCommands)
	out.DenyClasses = concatAgentStrings(parent.DenyClasses, child.DenyClasses)
	return out
}

// concatAgentStrings concatenates two restriction lists, parent first; an
// empty result is nil (the key stays absent, never empty).
func concatAgentStrings(parent, child []string) []string {
	if len(parent) == 0 && len(child) == 0 {
		return nil
	}
	out := make([]string, 0, len(parent)+len(child))
	out = append(out, parent...)
	out = append(out, child...)
	return out
}
