package manifest

// The declarative memory protocol surface (T6 of odd/tasks/faust-harness-major.md,
// Spec S6): the additive top-level `memory` object — a user-configurable
// memory protocol pointer ({backend, endpoint?, scope?, ttl_seconds?}) that
// DECLARES how a memory protocol would be reached ("especie de hermes"
// pointed at from the faust YAML; see odd/tasks/faust-harness-major.md S6,
// L1). Provider-agnostic: it names the backend and where it would be reached
// without knowing or binding a provider.
//
// DECLARED ONLY in this unit: jai_faust never reads or writes memory, never
// opens a socket, never starts anything and never calls a memory backend
// (execution is a later unit). The surface is config/knowledge, never an
// activation surface: nothing here is executed, spawned or granted — no
// capability, no fingerprint, no grant interaction, no exit-code change, no
// spawn behavior (invariant 9).
//
// Strict decode like the rest of the document: an unknown member under memory
// is unknown_field (exit 2 at every reader); a memory surface without a
// backend is missing_field (exit 2); a non-string backend/endpoint/scope or a
// non-integer ttl_seconds is decode_error (exit 2). backend is required
// within the surface; endpoint, scope and ttl_seconds are optional. A null or
// absent node yields a nil *Memory; a manifest without the surface decodes
// and encodes exactly as before (additive within version 1): the key is
// absent, not empty.

import (
	"fmt"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Memory is the optional top-level memory protocol surface: the declaration
// of how a memory protocol would be reached. Backend names the memory
// backend (e.g. "engram", "file", "none" — a free string, the documented
// examples are not a closed set); Endpoint is where the backend would be
// reached; Scope is the memory scope the backend would use; TTLSeconds is the
// declared retention hint in seconds. The surface is data: `show` and
// `session` render it, nothing reads or writes memory from it (invariant 9).
type Memory struct {
	Backend    string `yaml:"backend"`
	Endpoint   string `yaml:"endpoint,omitempty"`
	Scope      string `yaml:"scope,omitempty"`
	TTLSeconds *int   `yaml:"ttl_seconds,omitempty"`
}

// decodeMemory strictly decodes the memory node: the only keys are backend,
// endpoint, scope and ttl_seconds; backend is required, endpoint and scope
// must be strings and ttl_seconds an integer. A null or absent node yields a
// nil *Memory; an empty mapping yields a missing_field issue (backend is
// required).
//
// The section is decoded by hand rather than through the struct decode
// because yaml.v3's struct decoding is lenient where the contract is strict:
// it coerces any scalar into a string (backend: 5 would decode as "5"). The
// node tags are the authority here: a non-string backend/endpoint/scope and a
// non-integer ttl_seconds are decode_error, a missing backend is
// missing_field, and an unknown member is unknown_field — all exit 2 at every
// reader, fail-closed, like every other section of the document.
func decodeMemory(node *yaml.Node) (*Memory, []Issue) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: "memory must be a mapping",
			Field:   "memory",
		}}
	}
	m := &Memory{}
	var issues []Issue
	backendSeen := false // the backend key appeared at all (any value)
	backendNull := false // the backend key appeared as null (a null member is absent)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		field := "memory." + key
		switch key {
		case "backend":
			backendSeen = true
			if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
				backendNull = true
				continue
			}
			s, ok, iss := decodeMemoryString(val, field)
			issues = append(issues, iss...)
			if ok {
				m.Backend = s
			}
		case "endpoint":
			s, ok, iss := decodeMemoryString(val, field)
			issues = append(issues, iss...)
			if ok {
				m.Endpoint = s
			}
		case "scope":
			s, ok, iss := decodeMemoryString(val, field)
			issues = append(issues, iss...)
			if ok {
				m.Scope = s
			}
		case "ttl_seconds":
			if val.Kind == yaml.ScalarNode && val.Tag == "!!null" {
				continue // a null member is absent
			}
			if val.Kind != yaml.ScalarNode || val.Tag != "!!int" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: field + " must be an integer",
					Field:   field,
				})
				continue
			}
			n, err := strconv.Atoi(val.Value)
			if err != nil {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: field + " must be an integer",
					Field:   field,
				})
				continue
			}
			m.TTLSeconds = &n
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.Memory", key),
				Field:   field,
			})
		}
	}
	// missing_field only when the backend key never appeared or appeared as
	// null (a null member is absent). A key that appeared with a wrong-typed
	// value is already reported as decode_error — fail-closed either way, no
	// duplicate issue.
	if !backendSeen || backendNull {
		issues = append(issues, Issue{
			Code:    "missing_field",
			Message: "memory requires a backend",
			Field:   "memory.backend",
		})
	}
	return m, issues
}

// decodeMemoryString decodes one string member of the memory surface: a null
// node is absent (ok=false, no issue); a non-string scalar is decode_error.
func decodeMemoryString(val *yaml.Node, field string) (string, bool, []Issue) {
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
