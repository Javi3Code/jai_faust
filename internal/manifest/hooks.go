package manifest

// Declarative hooks surface (harness-major T2 of
// odd/tasks/faust-harness-major.md, Spec S2): the optional top-level hooks
// map with the optional keys pre_commit, pre_push and ci. Each value is
// either a repo-relative path to a script (the bare-string form — the
// preferred representation, deterministic: the committed script is the hook)
// or an inline command (the {cmd} object form, run via sh -c verbatim once,
// invariant 11).
//
// The surface is declarative knowledge wired by the internal/hook generator
// (`jai_faust hooks emit`): jai_faust never executes a hook, never writes
// into .git/ and never spawns — hooks are knowledge/config, never an
// activation surface (no capability, no fingerprint, no grant interaction,
// no exit-code change, no spawn behavior). Strict decode like the rest of
// the document: an unknown key under hooks (or under an entry) is
// unknown_field, exit 2; a path that is absolute or escapes the repo is a
// containment violation, exit 2 — the lexical half of the rule judged here,
// the existence half by the validate machinery skills/subagents/context.docs
// use. A manifest without hooks decodes and encodes exactly as before.

import (
	"fmt"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// HookOrder is the canonical key order of the hooks surface: the order the
// emitter, the schema and every renderer serve the declared hooks in.
var HookOrder = []string{"pre_commit", "pre_push", "ci"}

// HookEntry is one declared hooks entry. The YAML value is either a bare
// string (Shorthand: the repo-relative script path, the preferred form) or an
// object with the single cmd member (the inline command). Encode picks the
// form per SPEC §3.3 (MarshalYAML below): the bare string when the entry is
// a script path, the {cmd} object when it is an inline command.
type HookEntry struct {
	Shorthand string `yaml:"-"`
	Cmd       string `yaml:"cmd,omitempty"`
}

// Hooks is the top-level hooks surface: the three optional keys in the
// canonical HookOrder. A nil *Hooks means the manifest declares no hooks at
// all (the key is absent, not empty).
type Hooks struct {
	PreCommit *HookEntry `yaml:"pre_commit,omitempty"`
	PrePush   *HookEntry `yaml:"pre_push,omitempty"`
	Ci        *HookEntry `yaml:"ci,omitempty"`
}

// MarshalYAML emits one entry per the SPEC §3.3 union: the bare string when
// the entry is a script path, the {cmd} object when it is an inline command.
func (h *HookEntry) MarshalYAML() (any, error) {
	if h == nil {
		return nil, nil
	}
	if h.Cmd != "" {
		return map[string]string{"cmd": h.Cmd}, nil
	}
	return h.Shorthand, nil
}

// decodeHooks strictly decodes the hooks node: the only keys are pre_commit,
// pre_push and ci (HookOrder); each value is a bare string (the repo-relative
// script path) or an object with the single cmd member. A null or absent node
// yields a nil *Hooks; an empty mapping yields an empty non-nil one. Every
// problem is reported as an Issue like the rest of Parse.
func decodeHooks(node *yaml.Node) (*Hooks, []Issue) {
	if node.Kind == 0 || (node.Kind == yaml.ScalarNode && node.Tag == "!!null") {
		return nil, nil
	}
	if node.Kind != yaml.MappingNode {
		return nil, []Issue{{
			Code:    "decode_error",
			Message: "hooks must be a mapping",
			Field:   "hooks",
		}}
	}
	h := &Hooks{}
	var issues []Issue
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i].Value
		val := node.Content[i+1]
		switch key {
		case "pre_commit":
			e, iss := decodeHookEntry(val, "hooks.pre_commit")
			issues = append(issues, iss...)
			h.PreCommit = e
		case "pre_push":
			e, iss := decodeHookEntry(val, "hooks.pre_push")
			issues = append(issues, iss...)
			h.PrePush = e
		case "ci":
			e, iss := decodeHookEntry(val, "hooks.ci")
			issues = append(issues, iss...)
			h.Ci = e
		default:
			issues = append(issues, Issue{
				Code:    "unknown_field",
				Message: fmt.Sprintf("field %s not found in type manifest.Hooks", key),
				Field:   "hooks." + key,
			})
		}
	}
	return h, issues
}

// decodeHookEntry strictly decodes one hooks entry: a bare string (the
// repo-relative script path) or an object whose only allowed member is cmd.
// An unknown member is unknown_field, a non-string/non-object value is
// decode_error, an empty object is missing_field — the same codes the strict
// top-level decode produces for the rest of the document. A null entry
// (`~` / `null`) is missing_field too (R1-002): it is an entry with neither
// a script path nor a cmd, and it must never decode into a declared entry —
// yaml.v3 keeps the raw scalar text in the node value, so `~`/`null` would
// otherwise become a literal script path.
func decodeHookEntry(val *yaml.Node, field string) (*HookEntry, []Issue) {
	switch val.Kind {
	case yaml.ScalarNode:
		if val.Tag == "!!null" {
			return nil, []Issue{{
				Code:    "missing_field",
				Message: field + " requires a repo-relative script path or a cmd",
				Field:   field,
			}}
		}
		if val.Tag != "!!str" {
			return nil, []Issue{{
				Code:    "decode_error",
				Message: field + " must be a string or an object",
				Field:   field,
			}}
		}
		return &HookEntry{Shorthand: val.Value}, nil
	case yaml.MappingNode:
		e := &HookEntry{}
		var issues []Issue
		seenCmd := false
		for i := 0; i+1 < len(val.Content); i += 2 {
			k := val.Content[i].Value
			v := val.Content[i+1]
			switch k {
			case "cmd":
				if v.Kind != yaml.ScalarNode || (v.Tag != "!!str" && v.Tag != "!!null") {
					issues = append(issues, Issue{
						Code:    "decode_error",
						Message: field + ".cmd must be a string",
						Field:   field + ".cmd",
					})
					continue
				}
				e.Cmd = v.Value
				seenCmd = true
			default:
				issues = append(issues, Issue{
					Code:    "unknown_field",
					Message: fmt.Sprintf("field %s not found in type manifest.hookEntry", k),
					Field:   field + "." + k,
				})
			}
		}
		if !seenCmd && len(issues) == 0 {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: field + " requires a cmd",
				Field:   field,
			})
		}
		return e, issues
	default:
		return nil, []Issue{{
			Code:    "decode_error",
			Message: field + " must be a string or an object",
			Field:   field,
		}}
	}
}

// validateHooks reports the decode-time problems of the hooks surface,
// fail-closed like the rest of Parse:
//
//   - an entry with neither a script path nor a cmd is missing_field
//   - a declared value that contains a newline is decode_error (R1-001): the
//     CI fragment embeds the value into a YAML literal block scalar
//     (`run: |`), where a newline cannot be neutralized by shell quoting —
//     it breaks out of the block. The value is rejected at decode instead,
//     in both forms (script path and cmd), so the generator never sees one
//   - a script path that is absolute or escapes the repo is
//     containment_violation — the lexical half of the rule, the same shape
//     the jobs cwd and procedures path rules use; the existence half (the
//     script must exist and be a regular file) is judged by the validate
//     machinery, which has the repository root
//
// The cmd form is judged by the ${VAR} whitelist in checkProvisioningVars,
// like every other manifest command string.
func validateHooks(h *Hooks) []Issue {
	var issues []Issue
	check := func(key string, e *HookEntry) {
		if e == nil {
			return
		}
		field := "hooks." + key
		if e.Shorthand == "" && e.Cmd == "" {
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: field + " requires a repo-relative script path or a cmd",
				Field:   field,
			})
			return
		}
		if strings.ContainsAny(e.Shorthand, "\n\r") {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: field + " must not contain newlines",
				Field:   field,
			})
			return
		}
		if strings.ContainsAny(e.Cmd, "\n\r") {
			issues = append(issues, Issue{
				Code:    "decode_error",
				Message: field + ".cmd must not contain newlines",
				Field:   field + ".cmd",
			})
			return
		}
		if e.Shorthand != "" {
			if filepath.IsAbs(e.Shorthand) {
				issues = append(issues, Issue{
					Code:    "containment_violation",
					Message: "path is absolute; must be repo-relative",
					Field:   field,
				})
			} else if lexicalPathEscapes(e.Shorthand) {
				issues = append(issues, Issue{
					Code:    "containment_violation",
					Message: "path escapes the repository root",
					Field:   field,
				})
			}
		}
	}
	check("pre_commit", h.PreCommit)
	check("pre_push", h.PrePush)
	check("ci", h.Ci)
	return issues
}
