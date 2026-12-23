package manifest

// The agent profile surface (U4 of odd/tasks/faust-next-units.md, S3 of
// odd/tasks/faust-backlog-sweep.md): the optional top-level `agent_profile`
// object — RESTRICT-ONLY by construction. The profile has NO allow members:
// it can only ADD restrictions on top of the manifest's own boundaries
// (deny_paths, deny_commands, deny_classes), plus an optional `why`
// documentation string. A profile NEVER grants (invariants 6-7): no
// capability, no fingerprint, no lockfile entry, no grant interaction, no
// spawn, no activation. It is declarative knowledge the harness loads and
// composes as ADDITIONAL restrictions; jai_faust renders it and nothing more
// — it never changes a guard verdict, never widens or removes a boundary,
// and never exits differently because of one.
//
// Strict decode like the rest of the document: an unknown member under
// agent_profile is unknown_field (exit 2 at every reader); a non-mapping
// agent_profile, a non-list deny_paths/deny_commands/deny_classes, a
// non-string list entry or a non-string why is decode_error (exit 2); an
// unknown deny_classes id is unknown_class — the existing class validation
// is reused, the profile can use a class, never invent one. The section is
// decoded by hand from the YAML node (like boundaries, hooks, acp and
// memory): yaml.v3's struct decode is lenient where the contract is strict
// (scalars coerce into strings), so the node tags are the authority. No
// exit-code meaning changes and no error code changes meaning: the surface
// reuses the existing decode codes.
//
// Additive and byte-identical when absent: a null or absent node yields a
// nil *AgentProfile; an empty mapping yields a non-nil profile with no
// members (the faces drop it — the key is never empty); a manifest without
// the surface decodes and encodes exactly as before.

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// AgentProfile is the optional top-level agent_profile surface: the
// restrict-only declarative restrictions an agent working in this repository
// must respect ON TOP of the manifest's own boundaries. Every member is
// optional; the surface itself is optional. There are no allow members —
// the profile can only add restrictions, never remove, widen or lift one
// (invariants 6-7: a profile never grants).
type AgentProfile struct {
	// DenyPaths carries the same path semantics as boundaries.deny_paths:
	// repo-relative globs the harness composes as additional restrictions.
	DenyPaths []string `yaml:"deny_paths,omitempty"`
	// DenyCommands carries the same lexical semantics as the boundaries
	// deny_commands token prefixes.
	DenyCommands []string `yaml:"deny_commands,omitempty"`
	// DenyClasses lists existing boundaries.deny_classes ids only: the class
	// table lives in code and a profile can use a class, never define or
	// extend one (an unknown id is unknown_class at decode).
	DenyClasses []string `yaml:"deny_classes,omitempty"`
	// Why is documentation carried in show, never in matching — the same
	// rule the boundary why follows.
	Why string `yaml:"why,omitempty"`
}

// decodeAgentProfile strictly decodes the agent_profile node by delegating
// to the shared restrict-profile decoder (decodeRestrictProfile): the same
// contract the per-agent constraints member of the Faust Agent Spec reuses —
// the deny model is REUSED, never duplicated. See decodeRestrictProfile for
// the full decode contract.
func decodeAgentProfile(node *yaml.Node) (*AgentProfile, []Issue) {
	return decodeRestrictProfile(node, "agent_profile")
}

// decodeRestrictProfile strictly decodes one restrict-only profile node —
// the agent_profile surface and the per-agent constraints member of the
// Faust Agent Spec share it, so the deny model is REUSED, never duplicated:
// the only keys are deny_paths, deny_commands, deny_classes and why; each
// list is a sequence of strings (deny_classes entries are validated against
// the existing class table), why is a string. prefix names the section in
// every field path ("agent_profile" for the top-level surface,
// "tooling.agents[i].constraints" for an agent's constraints). A null or
// absent node yields a nil *AgentProfile; an empty mapping yields a non-nil
// profile with no members and no issues.
//
// The section is decoded by hand rather than through the struct decode
// because yaml.v3's struct decoding is lenient where the contract is strict:
// it coerces any scalar into a string (deny_paths: 5 would decode as "5").
// The node tags are the authority here: a non-mapping profile, a non-list
// member, a non-string entry and a non-string why are decode_error, an
// unknown member is unknown_field and an unknown class id is unknown_class —
// all exit 2 at every reader, fail-closed, like every other section of the
// document.
func decodeRestrictProfile(node *yaml.Node, prefix string) (*AgentProfile, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: prefix + " must be a mapping",
			Field:   prefix,
		}}
	}
	ap := &AgentProfile{}
	var issues []Issue
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		field := prefix + "." + key
		switch key {
		case "deny_paths":
			strs, iss := decodeAgentProfileStringList(val, field)
			issues = append(issues, iss...)
			ap.DenyPaths = strs
		case "deny_commands":
			strs, iss := decodeAgentProfileStringList(val, field)
			issues = append(issues, iss...)
			ap.DenyCommands = strs
		case "deny_classes":
			// The existing class validation is reused: an id outside the
			// documented set is unknown_class, a non-string entry is
			// decode_error — the profile can use a class, never invent one.
			classes, iss := decodeClassList(val, field)
			issues = append(issues, iss...)
			ap.DenyClasses = classes
		case "why":
			if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
				continue // a null member is absent
			}
			if val.Kind != yaml.ScalarNode || val.Tag != "!!str" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: field + " must be a string",
					Field:   field,
				})
				continue
			}
			ap.Why = val.Value
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.AgentProfile", key),
				Field:   field,
			})
		}
	}
	return ap, issues
}

// decodeAgentProfileStringList decodes one agent_profile string list
// (deny_paths, deny_commands): a null node is absent (nil, no issue); a
// non-sequence is decode_error; every entry must be a string (a non-string
// entry is decode_error naming the indexed field). A null entry (`~`/`null`)
// or an empty entry is decode_error, never a declared value — the deny model
// is REUSED, never duplicated: this decoder and the agent_spec list decoder
// agree on null/empty entries (fail closed, the hooks R1-002 convention: the
// raw scalar text would otherwise become a literal deny entry). A DECLARED
// sequence (even an empty one) yields a non-nil slice, so presence stays
// distinguishable from absence.
func decodeAgentProfileStringList(node *yaml.Node, field string) ([]string, []Issue) {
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
				Message: itemField + " must not be null or empty: a deny entry is a path, a command prefix or a class id",
				Field:   itemField,
			})
			continue
		}
		strs = append(strs, item.Value)
	}
	return strs, issues
}
