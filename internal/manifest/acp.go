package manifest

// The declarative ACP connector surface (T5 of odd/tasks/faust-harness-major.md,
// Spec S5): the additive top-level `acp` object that DECLARES how a connector
// would speak ACP (Agent Client Protocol — the JSON-RPC editor↔agent standard,
// protocol v1, versioned JSON Schema; see odd/tasks/faust-harness-major.md L2).
// Provider-agnostic: it names the endpoint and the protocol version without
// knowing or binding a provider.
//
// DECLARED ONLY in this unit: jai_faust never connects, never opens a socket,
// never starts a connector and never calls an LLM (execution is a later unit).
// The surface is config/knowledge, never an activation surface: nothing here
// is executed, spawned or granted — no capability, no fingerprint, no grant
// interaction, no exit-code change, no spawn behavior (invariant 9).
//
// Strict decode like the rest of the document: an unknown member under acp is
// unknown_field (exit 2 at every reader); a non-boolean enabled, a non-string
// endpoint/protocol, a non-string capabilities entry or an env_policy outside
// "inherit"/"minimal" is decode_error (exit 2). Every member is optional; the
// surface itself is optional. A manifest without the surface decodes and
// encodes exactly as before (additive within version 1): the key is absent,
// not empty.

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// ACPDefaultProtocol is the documented default of acp.protocol: the ACP
// protocol version a connector speaks when the manifest declares none. The
// default is documented (schema, SPEC §10.12) and consumed by the connector
// unit that executes the declaration; the declaration faces carry the declared
// members only, never a materialized default.
const ACPDefaultProtocol = "1"

// The two valid values of acp.env_policy (the 2026-12-22 environment-
// inheritance decision): "inherit" — the default, the stdio connector child
// inherits the parent environment, the byte-identical behavior of an absent
// member — and "minimal", where the child receives ONLY PATH and HOME, nothing
// else from the parent environment. The member is validated at decode time:
// only these two values decode; anything else is a decode_error (exit 2,
// fail-closed at decode), like every other member of the surface.
const (
	// ACPEnvPolicyInherit is the default environment-inheritance strategy.
	ACPEnvPolicyInherit = "inherit"
	// ACPEnvPolicyMinimal gives the stdio connector child ONLY PATH and HOME.
	ACPEnvPolicyMinimal = "minimal"
)

// ACP is the optional top-level acp connector surface: the declaration of how
// a connector would speak ACP. Enabled is a pointer so a declared `enabled:
// false` is distinguishable from an absent member (the declared-members-only
// convention budgets and hooks follow); Endpoint names where a connector
// would connect; Protocol is the ACP protocol version (ACPDefaultProtocol
// when absent); Capabilities lists the ACP capabilities the connector would
// use. The surface is data: `show` and `session` render it, nothing executes
// it (invariant 9).
type ACP struct {
	Enabled      *bool    `yaml:"enabled,omitempty"`
	Endpoint     string   `yaml:"endpoint,omitempty"`
	Protocol     string   `yaml:"protocol,omitempty"`
	Capabilities []string `yaml:"capabilities,omitempty"`
	// EnvPolicy is the environment-inheritance strategy of the stdio connector
	// child (the 2026-12-22 decision): ACPEnvPolicyInherit (the default; the
	// child inherits the parent environment — the byte-identical behavior of an
	// absent member) or ACPEnvPolicyMinimal (the child receives ONLY PATH and
	// HOME). The member rides in the canonical acp/<endpoint-hash> capability
	// document only when it is the non-default policy on a stdio endpoint: an
	// explicit "inherit" is byte-identical to an absent member (the
	// preservation floor covers the explicit equivalent), so only "minimal"
	// changes the fingerprint and needs a new grant (fail-closed drift). On an
	// http(s) endpoint the member is never fingerprinted and `acp connect`
	// refuses it with exit 2 ("env_policy applies to stdio connectors only").
	EnvPolicy string `yaml:"env_policy,omitempty"`
}

// decodeACP strictly decodes the acp node: the only keys are enabled,
// endpoint, protocol, capabilities and env_policy; enabled must be a boolean,
// endpoint and protocol strings, capabilities a list of strings, env_policy
// one of "inherit"/"minimal" (ACPEnvPolicyInherit/ACPEnvPolicyMinimal — any
// other value is a decode_error, fail-closed at decode). A null or absent
// node yields a nil *ACP; an empty mapping yields an empty non-nil one.
//
// The section is decoded by hand rather than through the struct decode
// because yaml.v3's struct decoding is lenient where the contract is strict:
// it coerces any scalar into a string (endpoint: 5 would decode as "5") and
// parses the string "yes" as a bool (enabled: "yes" would decode as true).
// The node tags are the authority here: a non-boolean enabled, a non-string
// endpoint/protocol, a non-string capabilities entry or an env_policy outside
// "inherit"/"minimal" are decode_error, and an unknown member is unknown_field
// — both exit 2 at every reader, fail-closed, like every other section of the
// document.
func decodeACP(node *yaml.Node) (*ACP, []Issue) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: "acp must be a mapping",
			Field:   "acp",
		}}
	}
	a := &ACP{}
	var issues []Issue
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		field := "acp." + key
		switch key {
		case "enabled":
			if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
				continue // a null member is absent
			}
			if val.Kind != yaml.ScalarNode || val.Tag != "!!bool" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: field + " must be a boolean",
					Field:   field,
				})
				continue
			}
			v := val.Value == "true" || val.Value == "True" || val.Value == "TRUE"
			a.Enabled = &v
		case "endpoint":
			s, ok, iss := decodeACPString(val, field)
			issues = append(issues, iss...)
			if ok {
				a.Endpoint = s
			}
		case "protocol":
			s, ok, iss := decodeACPString(val, field)
			issues = append(issues, iss...)
			if ok {
				a.Protocol = s
			}
		case "env_policy":
			s, ok, iss := decodeACPString(val, field)
			issues = append(issues, iss...)
			if ok {
				if s != ACPEnvPolicyInherit && s != ACPEnvPolicyMinimal {
					issues = append(issues, Issue{
						Code:    "decode_error",
						Message: field + " must be one of \"inherit\", \"minimal\"",
						Field:   field,
					})
					continue
				}
				a.EnvPolicy = s
			}
		case "capabilities":
			if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
				continue // a null member is absent
			}
			if val.Kind != yaml.SequenceNode {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: field + " must be a list",
					Field:   field,
				})
				continue
			}
			for j, item := range val.Content {
				itemField := fmt.Sprintf("%s[%d]", field, j)
				if item.Kind != yaml.ScalarNode || (item.Tag != "!!str" && item.Tag != "!!null") {
					issues = append(issues, Issue{
						Code:    "decode_error",
						Message: itemField + " must be a string",
						Field:   itemField,
					})
					continue
				}
				a.Capabilities = append(a.Capabilities, item.Value)
			}
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.ACP", key),
				Field:   field,
			})
		}
	}
	return a, issues
}

// decodeACPString decodes one string member of the acp surface: a null node
// is absent (ok=false, no issue); a non-string scalar is decode_error.
func decodeACPString(val *yaml.Node, field string) (string, bool, []Issue) {
	if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
		return "", false, nil
	}
	if val.Kind != yaml.ScalarNode || val.Tag != "!!str" {
		return "", false, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a string",
			Field:   field,
		}}
	}
	return val.Value, true, nil
}
