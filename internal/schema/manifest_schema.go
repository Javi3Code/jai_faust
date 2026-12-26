package schema

import (
	"fmt"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// manifestSchema is the JSON Schema (draft 2020-12) of jai_faust.yml. It describes
// the schema as implemented by internal/manifest's strict decoder and stays
// honest with it: additionalProperties false at every level, version enum [1],
// commands.<key> as the string-or-object union the decoder accepts, any key in
// the commands map (the build/test/lint/run restriction is a validate rule,
// invalid_command_key, not a decoder rule). Rules a JSON Schema cannot express
// (SPEC §3.5) are named in descriptions and carried by the violation registry,
// not faked here.
func manifestSchema() map[string]any {
	const varNote = "May contain ${NAME} substitutions from the machine whitelist " +
		"(env_allowed in ~/.config/jai_faust/config.yml; ${REPO_ROOT} always allowed). " +
		"No $NAME, no defaults, no command substitution (SPEC §3.4)."

	strMap := func(valueDesc string) map[string]any {
		return map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"patternProperties": map[string]any{
				"^.+$": map[string]any{"type": "string", "description": valueDesc},
			},
		}
	}

	commandObject := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"cmd"},
		"properties": map[string]any{
			"cmd":       map[string]any{"type": "string", "description": "Run as sh -lc <cmd>, verbatim; the one place a shell exists."},
			"cwd":       map[string]any{"type": "string", "description": "Defaults to \".\" (repo root). " + varNote},
			"timeout_s": map[string]any{"type": "integer", "minimum": float64(1), "description": "Defaults to 600."},
			"env":       strMap(varNote),
			"stdin_mode": map[string]any{
				"type": "string", "enum": []string{"inherit", "close", "null"},
				"description": "Defaults to close: an agent runs commands unattended; an inherited stdin that fills with nothing is a silent hang.",
			},
			"max_output_bytes": map[string]any{"type": "integer", "minimum": float64(1024), "description": "Caps combined stdout+stderr; defaults to 65536. Truncation is always reported, never silent."},
			"require_tools":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Executables the command needs on PATH; missing tools are warnings, errors under --strict."},
		},
	}

	commandsSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"description":          "Build/test/lint/run drivers. Canonical keys are build, test, lint, run; other keys must start with x- (jai_faust validate: invalid_command_key).",
		"patternProperties": map[string]any{
			"^.+$": map[string]any{
				"oneOf": []any{
					map[string]any{"type": "string", "description": "Shorthand for {cmd: <string>}."},
					commandObject,
				},
			},
		},
	}

	// Readiness probes are NESTED (SPEC §3.3, manifest.Readiness, validate):
	// readiness.port, readiness.http, readiness.log. Each anyOf branch is
	// therefore a single-key wrapper {"required":[<key>],"properties":{<key>:
	// <probe>},"additionalProperties":false}, which keeps "exactly one of the
	// three" true at the schema level: an entry offering two keys matches no
	// branch (each wrapper forbids the sibling key), and an entry offering
	// none matches no branch (each wrapper requires its key).
	portProbe := map[string]any{
		"type": "integer", "minimum": float64(1), "maximum": float64(65535),
		"description": "Ready when a TCP connect to 127.0.0.1:<port> succeeds.",
	}
	httpProbe := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"url"},
		"properties": map[string]any{
			"url":           map[string]any{"type": "string", "description": "Probed with GET."},
			"expect_status": map[string]any{"type": "array", "description": "Status codes or ranges; defaults to [200-399]."},
		},
	}
	logProbe := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"pattern"},
		"properties": map[string]any{
			"pattern": map[string]any{"type": "string", "description": "RE2 pattern; ready when a matching line appears."},
			"stream":  map[string]any{"type": "string", "enum": []string{"stdout", "stderr"}, "description": "Defaults to stdout."},
		},
	}
	keyedProbe := func(key string, probe map[string]any) map[string]any {
		return map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{key},
			"properties":           map[string]any{key: probe},
		}
	}

	servicesSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"name", "cmd", "readiness"},
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "Stable identity; duplicates are service_name_dup."},
				"cmd":  map[string]any{"type": "string"},
				"cwd":  map[string]any{"type": "string", "description": "Defaults to \".\". " + varNote},
				"env":  strMap(varNote),
				"readiness": map[string]any{
					"anyOf":       []any{keyedProbe("port", portProbe), keyedProbe("http", httpProbe), keyedProbe("log", logProbe)},
					"description": "Exactly one of the nested keys port, http, log (SPEC §3.3): each anyOf branch is a single-key wrapper, so two keys at once or none match no branch. The exactly-one rule is also jai_faust validate (readiness_missing / readiness_ambiguous, SPEC §3.5).",
				},
				"stop": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"properties": map[string]any{
						"signal":    map[string]any{"type": "string", "description": "Defaults to SIGTERM; jai_faust down then signals the service's process group, waits, and sends SIGKILL to the group."},
						"timeout_s": map[string]any{"type": "integer", "minimum": float64(0), "description": "Defaults to 10."},
					},
					"description": "Defaults to {signal: SIGTERM, timeout_s: 10}. Never targets a process without this service's pidfile and command fingerprint.",
				},
				"check_input": map[string]any{
					"type":        "boolean",
					"description": "Output-liveness gate (T44/S11): when true, jai_faust verifies the service ACTED — at least 1 byte on stdout or stderr since spawn — before reporting ready. Combined with the declared readiness probe, ready = probe ready AND output bytes > 0. Absent or false → no output check (behavior unchanged). Default: false.",
				},
			},
		},
	}

	// boundaryItem is the entry union of a boundaries list (T1): a bare
	// string (the pattern, the existing form) or an object {pattern, why}
	// whose keys are closed. The why is optional pure documentation: jai_faust
	// renders it in `show` and carries it in guard verdict reasons; it never
	// changes matching.
	boundaryItem := map[string]any{
		"oneOf": []any{
			map[string]any{"type": "string", "description": "The pattern: repo-relative globs (deny_paths) or command-token prefixes (deny_commands)."},
			map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"pattern"},
				"properties": map[string]any{
					"pattern": map[string]any{"type": "string", "description": "The pattern, as the bare-string form."},
					"why":     map[string]any{"type": "string", "description": "Optional documentation of why the boundary exists. Pure text: rendered by `jai_faust show` and carried in guard verdict reasons; it never changes matching."},
				},
			},
		},
	}

	boundariesSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"deny_paths": map[string]any{
				"type":        "array",
				"items":       boundaryItem,
				"description": "Repo-relative globs; absolute or escaping entries are deny_path_absolute / deny_path_escape (§3.5). Entries are bare strings or {pattern, why} objects (T1). Also judged by `jai_faust guard --stage pre-tool`, which matches the lexical path tokens a command line names against these globs, and by `jai_faust diff check`, which judges the working-tree diff.",
			},
			"deny_commands": map[string]any{
				"type":        "array",
				"items":       boundaryItem,
				"description": "Command-token prefixes matched against whitespace-normalized token sequences; advisory (jai_faust guard). Entries are bare strings or {pattern, why} objects (T1). `jai_faust guard --stage pre-tool` judges one command line against both sides: this token-prefix rule and deny_paths against the path tokens the line names.",
			},
			// T5 additions (additive): boundary classes and protected/generated paths.
			"deny_classes": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "string",
					// The enum is derived from the code table (internal/manifest) so
					// the served schema cannot drift from the expansion.
					"enum": manifest.BoundaryClassOrder,
				},
				"description": "Boundary class ids (T5): families of self-executing files that expand to documented repo-relative globs, so a repo can name a whole family instead of listing every path. git_hooks = .git/hooks/** (plus any configured core.hooksPath, resolved repo-relative by `jai_faust diff check`); ci_workflows = .github/workflows/**, .gitlab-ci.yml, .circleci/**, azure-pipelines.yml; lifecycle_scripts = Makefile, Taskfile*, justfile, *.mk (package.json/deno.json lifecycle keys live in a file and are judged statically by `jai_faust diff check`); shell_startup = .envrc, .bashrc, .zshrc, .profile, .config/fish/**; agent_config = .claude/**, .cursor/**, .agents/**, AGENTS.md, CLAUDE.md, jai_faust.yml. The table lives in code: a manifest can use a class, never define or extend one (an unknown id is unknown_class, exit 2). Judged by `jai_faust diff check` and reported by `jai_faust show` with the expansion.",
			},
			"protected_paths": map[string]any{
				"type":        "array",
				"items":       boundaryItem,
				"description": "Protected/generated paths (T5): repo-relative globs with the same entry union as deny_paths, declaring paths that must not change in the working-tree diff. `jai_faust diff check` reports every changed path matching one, with the rule/reason pair and the exact manifest field (boundaries.protected_paths[i]).",
			},
		},
	}

	// toolsSchema and handoffSchema (T7): the declarative tools allowlist and
	// the work-unit reporting obligations. Both are closed objects with
	// enums derived from the code tables (manifest.ToolCostOrder,
	// manifest.HandoffItemOrder) so the served schema cannot drift from the
	// strict decoder. Nothing here is executable: the sections name tools and
	// obligations, jai_faust never resolves a tool to a path nor runs one.
	toolsSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"allowed": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"name"},
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "The sanctioned tool; required and unique within tools.allowed (tool_name_dup). Never resolved to a binary path: declarative knowledge only."},
						"why":  map[string]any{"type": "string", "description": "Optional but recommended: why the tool is sanctioned. Pure documentation, rendered by `jai_faust show`."},
						"cost": map[string]any{
							"type":        "string",
							"enum":        manifest.ToolCostOrder,
							"description": "Optional budget class so an agent can weigh the call: cheap, moderate or expensive. An outside value is unknown_tool_cost (exit 2, fail-closed at decode).",
						},
						"when": map[string]any{"type": "string", "description": "Optional free string naming the condition under which the tool is used (e.g. services)."},
					},
				},
				"description": "The sanctioned tools for this repository. Declarative knowledge an agent reads so it does not guess from training data or carry a full tool manifest in its window; jai_faust never executes or path-resolves these names.",
			},
			"denied": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Tool names this repository does not sanction.",
			},
		},
		"description": "Optional declarative tools allowlist (T7): which tools the repo sanctions, with why/cost/when. Rendered by `jai_faust show` (text, --json), the AGENTS.md block, and a `--task` slice via the tools section; never executed, never resolved to a binary path.",
	}

	handoffSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"must_report": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "string",
					"enum": manifest.HandoffItemOrder,
				},
				"description": "What a work unit must report at its end: changed_files, proof, assumptions, open_loops. An item outside the vocabulary is unknown_handoff_item (exit 2, fail-closed at decode). Required and non-empty when the section is declared.",
			},
		},
		"description": "Optional handoff obligations (T7): what a work unit must report at the end. Rendered declaratively as a checklist by `jai_faust show` and the AGENTS.md block; the receipt cross-check belongs to `jai_faust receipt verify`, which stays untouched.",
	}

	// restrictProfileProperties is the closed member set of the restrict-only
	// profile shape, shared by the top-level agent_profile surface (U4) and
	// the per-agent constraints member of the Faust Agent Spec surface (S1 of
	// faust-external-review-consolidation): the deny model is REUSED, never
	// duplicated, so the served schema cannot drift between the two. The
	// deny_classes enum is derived from the code table
	// (manifest.BoundaryClassOrder) so the served schema cannot drift from
	// the strict decoder.
	restrictProfileProperties := map[string]any{
		"deny_paths": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: repo-relative globs with the same path semantics as boundaries.deny_paths, composed by the harness as ADDITIONAL restrictions on top of the manifest's own boundaries. A non-string entry is decode_error (exit 2, fail-closed at decode). Restrict-only: the profile can only add restrictions, never remove or widen a boundary.",
		},
		"deny_commands": map[string]any{
			"type":        "array",
			"items":       map[string]any{"type": "string"},
			"description": "Optional: command-token prefixes with the same lexical semantics as the boundaries deny_commands side. A non-string entry is decode_error (exit 2, fail-closed at decode). Restrict-only: the profile can only add restrictions, never remove or widen a boundary.",
		},
		"deny_classes": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "string",
				// The enum is derived from the code table (internal/manifest)
				// so the served schema cannot drift from the expansion.
				"enum": manifest.BoundaryClassOrder,
			},
			"description": "Optional: existing boundaries.deny_classes ids only — the class table lives in code and a profile can use a class, never define or extend one (an unknown id is unknown_class, exit 2, reusing the existing class validation). Restrict-only: the profile can only add restrictions, never remove or widen a boundary.",
		},
		"why": map[string]any{
			"type":        "string",
			"description": "Optional documentation of why the profile exists, carried in `jai_faust show` and never in matching — the same rule the boundary why follows. A non-string value is decode_error (exit 2, fail-closed at decode).",
		},
	}

	// agentProfileSchema (U4 of odd/tasks/faust-next-units.md, S3 of
	// odd/tasks/faust-backlog-sweep.md): the optional top-level agent_profile
	// surface. Closed object with four optional members — the profile has NO
	// allow members, it can only ADD restrictions on top of the manifest's
	// own boundaries. A profile NEVER grants (invariants 6-7).
	agentProfileSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           restrictProfileProperties,
		"description":          "Optional restrict-only agent profile surface (U4): {deny_paths?, deny_commands?, deny_classes?, why?} — declarative restrictions an agent working in this repository must respect ON TOP of the manifest's own boundaries. The profile has NO allow members: it can only ADD restrictions, never remove, widen or lift one. A profile NEVER grants (invariants 6-7): no capability, no fingerprint, no lockfile entry, no grant interaction, no spawn, no activation — declarative knowledge the harness loads and composes; jai_faust renders it and nothing more, never changes a guard verdict and never exits differently because of one. Strict decode like the rest of the document: an unknown member under agent_profile is unknown_field (exit 2); a non-mapping agent_profile, a non-list deny_paths/deny_commands/deny_classes, a non-string list entry or a non-string why is decode_error (exit 2); an unknown deny_classes id is unknown_class (exit 2). Rendered by `jai_faust show` and `jai_faust session` (the agent_profile key carries the declared members only and is omitted when the manifest declares none or declares an empty surface; `session` carries it from the nearest manifest only — it does not compose across --parent). A manifest without agent_profile behaves byte-identically everywhere.",
	}

	// agentConstraintsSchema (S1 of faust-external-review-consolidation): the
	// per-agent constraints member of the Faust Agent Spec surface REUSES the
	// agent_profile deny model — the same closed member set, the same strict
	// decode and the same unknown_class rule — so the served schema cannot
	// drift from the decoder that shares it.
	agentConstraintsSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           restrictProfileProperties,
		"description":          "Optional per-agent constraints (Faust Agent Spec, S1 of faust-external-review-consolidation): {deny_paths?, deny_commands?, deny_classes?, why?} — the agent_profile deny model REUSED, never duplicated: the same restrict-only members, the same strict decode (an unknown member is unknown_field, a non-list member or a non-string entry is decode_error, an unknown deny_classes id is unknown_class — all exit 2) and the same rule that it can only ADD restrictions on top of the manifest's own boundaries, never remove or widen one (invariants 6-7). Inheritance composes constraints MONOTONICALLY: a child agent can add restrictions, never lift one its parent declared. Declarative knowledge: never a grant, never an activation surface.",
	}

	toolingSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"mcp": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"name", "transport"},
					"properties": map[string]any{
						"name":      map[string]any{"type": "string"},
						"transport": map[string]any{"type": "string", "enum": []string{"stdio", "http"}, "description": "stdio requires command; http requires url (mcp_transport_fields, §3.5)."},
						"command":   map[string]any{"type": "string"},
						"args":      map[string]any{"type": "array", "items": map[string]any{"type": "string", "description": varNote}},
						"url":       map[string]any{"type": "string"},
						"env_allow": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Explicit variable names passed through; unlisted variables are not passed."},
						"tools": map[string]any{
							"type":        "array",
							"description": "Optional declared tool identity metadata (S3): each entry's canonical sha256 over name, description and input schema enters the mcp capability fingerprint document as a per-tool digest. Data only: jai_faust never contacts or launches the server, so runtime server-side tool drift is NOT detected — a declared-metadata change makes the fingerprint change and existing MCP grants stale (exit 5, fail-closed).",
							"items": map[string]any{
								"type":                 "object",
								"additionalProperties": false,
								"required":             []string{"name"},
								"properties": map[string]any{
									"name":         map[string]any{"type": "string", "description": "Tool name; required and unique within its server (missing_field / mcp_tool_name_dup)."},
									"description":  map[string]any{"type": "string", "description": "Declared tool description; hashed into the tool digest."},
									"input_schema": map[string]any{"type": "object", "description": "Declared JSON Schema object of the tool input; canonicalized and hashed into the tool digest. Never fetched from the server."},
								},
							},
						},
					},
				},
			},
			"skills": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string", "description": "Repo-relative skill documents; must exist inside the repo (containment_violation, §3.5)."},
			},
			"subagents": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"name", "path", "description"},
					"properties": map[string]any{
						"name":        map[string]any{"type": "string"},
						"path":        map[string]any{"type": "string", "description": "Repo-relative agent definition; same containment rules as skills."},
						"description": map[string]any{"type": "string"},
					},
				},
			},
			"agents": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"name"},
					"properties": map[string]any{
						"name": map[string]any{"type": "string", "description": "The agent's name; required and unique within tooling.agents (agent_name_dup)."},
						"why":  map[string]any{"type": "string", "description": "Optional documentation of what the agent is for. Pure text, rendered by `jai_faust show`."},
						"when": map[string]any{"type": "string", "description": "Optional free string naming the condition under which the agent is used."},
						"cmd": map[string]any{
							"type":        "string",
							"description": "The command `jai_faust launch` spawns via sh -c when the agent is launched (invariant 11: sh runs the manifest's own cmd string, verbatim, once). Optional at decode so existing agent declarations stay valid; `jai_faust launch` rejects an agent that declares none (exit 2). " + varNote,
						},
						"cwd": map[string]any{
							"type":        "string",
							"description": "Repo-relative working directory of the launched agent; defaults to \".\". An absolute path or a .. escape is containment_violation (exit 2, fail-closed at decode). " + varNote,
						},
						"env": strMap(varNote),
						// The Faust Agent Spec surface (S1 of
						// faust-external-review-consolidation): the additive
						// agent-definition fields — identity, capabilities,
						// references, constraints (the agent_profile deny model
						// reused) and inheritance. Optional and additive: an
						// agent without them decodes and encodes exactly as
						// before.
						"id": map[string]any{
							"type":        "string",
							"description": "Optional identity id (Faust Agent Spec): a stable machine-readable identifier distinct from the section-unique name. Declarative knowledge: never a grant, never an activation. A non-string value is decode_error (exit 2, fail-closed at decode).",
						},
						"version": map[string]any{
							"type":        "string",
							"description": "Optional version string of the agent definition (Faust Agent Spec). A non-string value is decode_error (exit 2, fail-closed at decode).",
						},
						"description": map[string]any{
							"type":        "string",
							"description": "Optional human-readable description of the agent (Faust Agent Spec): what it is for; declarative knowledge, never executed. The CLI `show` face renders name/why/when only; full Agent Spec resolution is served by the pkg/faust facade (ResolveAgentSpecs). A non-string value is decode_error (exit 2, fail-closed at decode).",
						},
						"capabilities": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Optional declared tool/capability references the agent works with (Faust Agent Spec): declarative knowledge like tools.allowed — never a grant, never resolved to a binary path, never an activation surface. An empty entry is decode_error (exit 2, fail-closed at decode).",
						},
						"references": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Optional links to other Faust documents or agents (Faust Agent Spec): repo-relative paths in the composition.refs grammar or the name of an agent declared in this section. Declarative knowledge: jai_faust never resolves it (unlike composition.refs, which the resolver consumes). An empty entry is decode_error (exit 2, fail-closed at decode).",
						},
						"constraints": agentConstraintsSchema,
						"inherits": map[string]any{
							"type":        "string",
							"description": "Optional parent agent reference (Faust Agent Spec): the name of another agent declared in tooling.agents whose fields this declaration inherits and overrides. Resolution is deterministic (the parent's effective declaration first, the child's declared fields winning, LIST members replaced, constraints composed monotonically — a child can add restrictions, never lift one its parent declared) and the link is consumed by the resolution. An inherits cycle is agent_inherit_cycle, a chain beyond the depth limit of 8 is agent_inherit_depth and an unknown parent is agent_inherit_unknown — all fail closed at decode (exit 2), reusing the composition cycle conventions. An empty value is decode_error (exit 2).",
						},
					},
				},
				"description": "Optional agent declarations (S1 of faust-agent-contract-ergonomics, extended by v5 provisioning and by the Faust Agent Spec surface, S1 of faust-external-review-consolidation): declarative knowledge — the CLI `show` face (text, --json) renders name/why/when, and full Agent Spec resolution (identity, capabilities, references, constraints, inheritance) is served by the pkg/faust facade (ResolveAgentSpecs). The optional cmd/cwd/env fields declare how `jai_faust launch` spawns the agent — the declaration itself never spawns; launch does, only under a matching agents/<name> machine grant. The optional id/version/description/capabilities/references/constraints/inherits fields are the Faust Agent Spec surface: identity, declared capabilities, references to other Faust documents or agents, the agent_profile deny model reused as per-agent constraints, and deterministic inheritance with cycle detection and a depth limit. Faust never writes another harness's configuration.",
			},
			"permissions": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"allow": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"deny":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "A token in both allow and deny is deny_overflow (§3.5)."},
				},
			},
			"model": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"hint":   map[string]any{"type": "string", "description": "Free-form capability hint, e.g. long-context. Advisory only."},
					"reason": map[string]any{"type": "string"},
				},
			},
		},
		"description": "Capability requests. Any field that can activate something needs a fingerprint, a lockfile entry and a grant before it can run.",
	}

	contextSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"links": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"title", "url"},
					"properties": map[string]any{
						"title": map[string]any{"type": "string"},
						"url":   map[string]any{"type": "string", "description": "Must be http://, https:// or file:// (invalid_link_url)."},
					},
				},
			},
			"docs": map[string]any{
				"type":  "array",
				"items": map[string]any{"type": "string", "description": "Repo-relative paths an agent should read first (containment_violation, §3.5)."},
			},
			// tasks: the additive T6 routing surface. The section vocabulary
			// and the budget rules are validate rules a JSON Schema cannot
			// express (SPEC §3.5), named in the descriptions like the rest of
			// the document: unknown_section, task_id_dup, invalid_budget_tokens.
			"tasks": map[string]any{
				"type":        "array",
				"description": "Route declarations for `jai_faust show --task <s>` (T6/S4): each entry maps task triggers (lowercase substrings matched against the task string) to the contract sections it renders, under a measured token budget. Optional: a context without tasks behaves byte-identically everywhere.",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"id", "triggers", "sections"},
					"properties": map[string]any{
						"id": map[string]any{
							"type":        "string",
							"description": "Stable route id, unique within the section (task_id_dup).",
						},
						"triggers": map[string]any{
							"type":        "array",
							"minItems":    1,
							"items":       map[string]any{"type": "string", "minLength": 1},
							"description": "Lowercase substrings matched against the task string (both sides lowercased at match time); at least one, none empty.",
						},
						"sections": map[string]any{
							"type":        "array",
							"minItems":    1,
							"items":       map[string]any{"type": "string"},
							"description": "Contract sections the route renders, in order: commands, commands.<key> (a declared command key), services, boundaries, tooling, tools, context, environment. An unknown section is unknown_section (exit 2, fail-closed at decode).",
						},
						"budget_tokens": map[string]any{
							"type":        "integer",
							"minimum":     float64(manifest.ContextTaskBudgetFloor),
							"description": fmt.Sprintf("Measured budget in approximate tokens (one token per four characters); defaults to %d, floor %d (invalid_budget_tokens below it). A slice over the budget is truncated and reported (truncated:true), never silent.", manifest.ContextTaskBudgetDefault, manifest.ContextTaskBudgetFloor),
						},
						"hints": map[string]any{
							"type":        "array",
							"items":       map[string]any{"type": "string"},
							"description": "Optional task→hint routing (S2 of faust-agent-contract-ergonomics): text for the harness to read, rendered by `show --task` after the route's sections and carried additively in its --json envelope (data.hints). Never an injected prompt, never executed, never interactive. They participate in the route's budget_tokens and truncation.",
						},
						"rules": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "string",
								// The enum is derived from the code table (internal/manifest)
								// so the served schema cannot drift from the decoder.
								"enum": manifest.BoundaryClassOrder,
							},
							"description": "Optional rule composition (S3 of faust-agent-contract-ergonomics): each entry is an existing boundaries.deny_classes id; `show --task` composes the matching declared why text of the boundary entries into the rendered slice. An id outside the documented set is unknown_class (exit 2). Read-only: guard verdicts and the always-blocked tier are unchanged.",
						},
					},
				},
			},
		},
	}

	// setupSchema: optional section declaring dependencies, environment expectations,
	// and deterministic validation commands that run after services are ready (T40/S11).
	setupSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"dependencies": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"properties": map[string]any{
					"language":        map[string]any{"type": "string", "description": "The project's primary language (e.g., go, python, node)."},
					"version":         map[string]any{"type": "string", "description": "The required version (e.g., 1.21, 3.11)."},
					"package_manager": map[string]any{"type": "string", "description": "The package manager (e.g., go_modules, pip, npm)."},
				},
				"description": "Language, version pins, and package manager.",
			},
			"environment": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "description": varNote},
				"description": "Environment expectations the project needs.",
			},
			"validation_commands": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "description": varNote},
				"description": "Deterministic success commands that verify the setup is correct. `jai_faust up` runs them after services are ready only on a machine that has granted the resolved command set as the capability setup/validation (`jai_faust grant --allow setup/validation` grants it); without the grant up exits 5 and runs nothing, and changing any declared command changes the fingerprint and re-requires the grant. `--dry-run` prints them and executes nothing. Skip cleanly when absent.",
			},
		},
		"description": "Optional setup declarations: language, version pins, environment expectations, and validation commands (T40/S11).",
	}

	// verificationSchema: optional section declaring lightweight state-check commands
	// that assert the repo/task state independently (T40/S11).
	// Reads never execute them (invariant 9); the only commands that do are
	// `jai_faust baseline` and `jai_faust delta`, behind a grant of the resolved check set
	// (`checks/declared`, SPEC §5.1). Served text is contract: it must not claim
	// jai_faust never runs these (S25.7).
	verificationSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"checks": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string", "description": varNote},
				"description": "Lightweight state-check commands that assert the repo/task state independently. `jai_faust baseline` measures and records them and `jai_faust delta` attributes a later run against that record, both behind a grant of the resolved check set (checks/declared); every other read surfaces them without executing.",
			},
		},
		"description": "Optional verification declarations: lightweight state-check commands (T40/S11, execution S24). `jai_faust validate` and `jai_faust suite check` read them without executing; `jai_faust baseline` and `jai_faust delta` execute them through `sh -c` only after the machine granted the resolved check set (checks/declared, SPEC 5.1).",
	}

	// promptsSchema and jobsSchema (v5 provisioning, W1 of
	// odd/tasks/faust-v5-provisioning.md): the injection surface and the
	// on-demand job shape. Both are closed objects with the when enum derived
	// from the code table (manifest.PromptWhenOrder) so the served schema
	// cannot drift from the strict decoder. W1 decodes, validates and encodes
	// the declarations; nothing is executed, resolved or spawned — capability
	// resolution, grant gating and `launch` are W2-W4.
	promptsSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"id", "triggers", "when", "text"},
			"properties": map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "Stable prompt id, unique within the section (prompt_id_dup).",
				},
				"triggers": map[string]any{
					"type":        "array",
					"minItems":    1,
					"items":       map[string]any{"type": "string", "minLength": 1},
					"description": "Trigger strings matched against the task string under the entry's match mode (default substring: lowercase substrings, both sides lowercased at match time, exactly like the context.tasks triggers); at least one, none empty. Under regex/glob every entry must compile (invalid_trigger_pattern, exit 2).",
				},
				"match": map[string]any{
					"type":        "string",
					"enum":        manifest.MatchOrder,
					"description": "Optional trigger grammar (harness-major T1): substring (the default and the absent value — the existing lowercase-substring behavior, byte-identical), regex (RE2 pattern matched against the task string verbatim) or glob (filepath.Match pattern matched against the whole task string verbatim). An outside value is invalid_match (exit 2, fail-closed at decode); a trigger that does not compile under the declared mode is invalid_trigger_pattern (exit 2). Matching is deterministic: same input, same verdict.",
				},
				"when": map[string]any{
					"type":        "string",
					"enum":        manifest.PromptWhenOrder,
					"description": "task_match | check_failed | always. An outside value is invalid_prompt_when (exit 2, fail-closed at decode).",
				},
				"text": map[string]any{
					"type":        "string",
					"description": "The prompt text. " + varNote + " Resolved into the context of an agent jai_faust itself launches (jai_faust launch, W4); jai_faust never writes another harness's configuration.",
				},
			},
		},
		"description": "Optional prompt declarations (v5 provisioning): the injection surface. Each entry is resolved at launch time into the context of an agent jai_faust itself launches by when and triggers. Faust never writes another harness's configuration file. A manifest without prompts behaves byte-identically everywhere.",
	}

	jobsSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"id", "cmd"},
			"properties": map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "Stable job id, unique within the section (job_id_dup).",
				},
				"cmd": map[string]any{
					"type":        "string",
					"description": "The job command: a single string run as sh -lc <cmd>, exactly like commands.*.cmd. " + varNote,
				},
				"cwd": map[string]any{
					"type":        "string",
					"description": "Repo-relative working directory; defaults to \".\". An absolute path or a .. escape is containment_violation (exit 2, fail-closed at decode). " + varNote,
				},
				"env": strMap(varNote),
				"depends_on": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Job ids this job depends on; the dependency graph must be acyclic. An entry naming no declared job is job_depends_unknown and a cycle is job_dep_cycle (both exit 2, fail-closed at decode).",
				},
				"when": map[string]any{
					"type":        "string",
					"enum":        manifest.PromptWhenOrder,
					"description": "Optional; when declared, one of task_match | check_failed | always (the same enum prompts use). An outside value is invalid_job_when (exit 2, fail-closed at decode).",
				},
			},
		},
		"description": "Optional on-demand job declarations (v5 provisioning): the flexible, extensible job shape. No resident scheduler: jobs run on demand, never on a timer and never as a background service. Each job is a jobs/<name> capability (W2) and runs only under a matching grant (W3). A manifest without jobs behaves byte-identically everywhere.",
	}

	// proceduresSchema (harness-major T1 of odd/tasks/faust-harness-major.md,
	// Spec S1): the auto-injectable procedure surface. Each entry is
	// {id, triggers, match, when, path}: when a trigger matches the task
	// under the entry's match mode, `show` and `session` auto-inject the
	// procedure document the path names. Declarative knowledge like tools:
	// the document is data, never executed, never an activation surface — no
	// fingerprint, no grant interaction, no exit-code change. The when enum
	// and the match enum are derived from the code tables
	// (manifest.PromptWhenOrder, manifest.MatchOrder) so the served schema
	// cannot drift from the strict decoder.
	proceduresSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"id", "triggers", "when", "path"},
			"properties": map[string]any{
				"id": map[string]any{
					"type":        "string",
					"description": "Stable procedure id, unique within the section (procedure_id_dup).",
				},
				"triggers": map[string]any{
					"type":        "array",
					"minItems":    1,
					"items":       map[string]any{"type": "string", "minLength": 1},
					"description": "Trigger strings matched against the task string under the entry's match mode (default substring: lowercase substrings, both sides lowercased at match time); at least one, none empty. Under regex/glob every entry must compile (invalid_trigger_pattern, exit 2).",
				},
				"match": map[string]any{
					"type":        "string",
					"enum":        manifest.MatchOrder,
					"description": "Optional trigger grammar (harness-major T1): substring (the default and the absent value — the existing lowercase-substring behavior, byte-identical), regex (RE2 pattern matched against the task string verbatim) or glob (filepath.Match pattern matched against the whole task string verbatim). An outside value is invalid_match (exit 2, fail-closed at decode); a trigger that does not compile under the declared mode is invalid_trigger_pattern (exit 2). Matching is deterministic: same input, same verdict.",
				},
				"when": map[string]any{
					"type":        "string",
					"enum":        manifest.PromptWhenOrder,
					"description": "task_match | check_failed | always (the same enum prompts use). task_match injects when a trigger matches the task; always injects unconditionally; check_failed is the check-failure remediation surface the task surfaces never inject. An outside value is invalid_procedure_when (exit 2, fail-closed at decode).",
				},
				"path": map[string]any{
					"type":        "string",
					"description": "Repo-relative markdown procedure document; must exist inside the repo (containment_violation, §3.5 — the same machinery skills/subagents/context.docs use). The document is data: `show` and `session` render it, nothing executes it (invariant 9).",
				},
			},
		},
		"description": "Optional auto-injectable procedure declarations (harness-major T1): each entry is {id, triggers, match, when, path}; when a trigger matches the task under the entry's match mode, `jai_faust show --task` and `jai_faust session --task` auto-inject the procedure document the path names (its content rides in the --json faces and the text render), and `jai_faust session` carries the resolved documents with their provenance. Declarative knowledge like tools: never executed, never an activation surface — no fingerprint, no grant interaction, no exit-code change. A manifest without procedures behaves byte-identically everywhere.",
	}

	// budgetsSchema (U7 of odd/tasks/faust-next-units.md, C1/C2 decisions):
	// the declarative budgets group. Closed object with four optional integer
	// members; absence of the group or of a member means unlimited. The
	// descriptions carry the enforcement boundary the schema cannot express:
	// jai_faust never enforces, never spawns and never exits differently
	// because of a budget.
	budgetsSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"max_tokens": map[string]any{
				"type":        "integer",
				"description": "Optional ceiling on the tokens an agent session may spend on this repo. Absent = unlimited. Declarative: jai_faust never enforces it — the host or harness loads and enforces it.",
			},
			"max_commands": map[string]any{
				"type":        "integer",
				"description": "Optional ceiling on the commands an agent session may run on this repo. Absent = unlimited. Declarative: jai_faust never enforces it — the host or harness loads and enforces it.",
			},
			"max_wall_seconds": map[string]any{
				"type":        "integer",
				"description": "Optional wall-clock ceiling in seconds for a job/launch. Absent = unlimited. The deadline pattern: the host enforces it (container, unprivileged user, harness-side timeout) or the documented pidfile + command-fingerprint kill pattern is used; jai_faust stays non-resident and never spawns a waiter.",
			},
			"max_writes_bytes": map[string]any{
				"type":        "integer",
				"description": "Optional ceiling on the bytes an agent session may write on this repo. Absent = unlimited. Declarative: jai_faust never enforces it — the host or harness loads and enforces it.",
			},
		},
		"description": "Optional declarative budgets group (U7): max_tokens, max_commands, max_wall_seconds, max_writes_bytes — all optional integers; absence of the group or of a member means unlimited for that dimension. Declarative only: jai_faust never enforces, never spawns and never exits differently because of a budget (\"faust states, harness loads\"); enforcement is host-side or harness-side. Knowledge like tools: never an activation surface — no fingerprint, no grant interaction, no exit-code change. Rendered by `jai_faust show` and `jai_faust session` (the budgets key carries the declared members only and is omitted when the group is absent; text mode renders one compact line when declared). A per-manifest declaration: `session` carries it from the nearest manifest only — it does not compose across --parent.",
	}

	// hooksSchema (harness-major T2 of odd/tasks/faust-harness-major.md,
	// Spec S2): the declarative hooks surface. Closed object with the three
	// optional keys in the canonical order; each value is the string-or-object
	// union the strict decoder implements: a repo-relative script path (bare
	// string — the preferred, deterministic form) or {cmd} (inline command).
	// Declarative knowledge wired by `jai_faust hooks emit`: never executed by
	// jai_faust, never written into .git/, never an activation surface — no
	// fingerprint, no grant interaction, no exit-code change.
	hookEntrySchema := map[string]any{
		"oneOf": []any{
			map[string]any{
				"type": "string",
				"description": "Repo-relative path to the hook script (the preferred form): must exist inside the repo " +
					"(containment_violation, §3.5 — the same machinery skills/subagents/context.docs/procedures use). " +
					"The emitted hook runs it with sh; jai_faust never executes it (invariant 9). " + varNote,
			},
			map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"cmd"},
				"properties": map[string]any{
					"cmd": map[string]any{
						"type":        "string",
						"description": "The inline command the emitted hook runs via sh -c, verbatim, once (invariant 11). " + varNote,
					},
				},
			},
		},
	}
	hooksSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"pre_commit": hookEntrySchema,
			"pre_push":   hookEntrySchema,
			"ci":         hookEntrySchema,
		},
		"description": "Optional declarative hooks surface (harness-major T2): pre_commit, pre_push, ci — each a repo-relative script path (bare string, the preferred deterministic form) or {cmd} inline command. `jai_faust hooks emit` emits the declared hooks as deterministic installable artifacts (POSIX sh pre-commit/pre-push scripts, a CI pre-job fragment) in the canonical order pre_commit, pre_push, ci; jai_faust never executes a hook, never writes into .git/ and never spawns — hooks are knowledge/config, never an activation surface. An unknown key under hooks (or under an entry) is unknown_field (exit 2); a path that is absolute, escapes the repo or does not exist is containment_violation (exit 2); an entry with neither a path nor a cmd is missing_field (exit 2). Rendered by `jai_faust show` and `jai_faust session` (the hooks key is omitted when the manifest declares no hooks; `session` carries it from the nearest manifest only — it does not compose across --parent). A manifest without hooks behaves byte-identically everywhere.",
	}

	// harnessSchema (harness-major T3 of odd/tasks/faust-harness-major.md,
	// Spec S3): the declarative harness surface — an ordered list of stages
	// composing deterministic and probabilistic stages as configuration.
	// Each stage is {kind, gate?, stage?, when?, endpoint?, prompt?,
	// budget_tokens?}: kind is required
	// (deterministic | probabilistic); a deterministic stage references an
	// existing deterministic gate (gate: guard | contract | grant),
	// evaluated read-only to a verdict by the harness that loads the
	// document — it does not change guard behavior; a probabilistic stage
	// declares an LLM stage (stage: llm) — DECLARED ONLY: jai_faust never
	// executes it, never calls a connector or an LLM. The optional when
	// reuses the existing trigger grammar restricted to task_match | always
	// (absent = unconditional). The optional invocation-plan members
	// (faust-open-loops T6/S6, E3) — endpoint, prompt, budget_tokens — are
	// the deterministic plan the harness executes for a probabilistic stage:
	// pure data emitted on the show/session JSON faces, never called by
	// jai_faust. All enums are derived from the code tables
	// (manifest.HarnessStageKindOrder, manifest.HarnessGateOrder,
	// manifest.HarnessStageOrder, manifest.HarnessWhenOrder) and the plan
	// member shapes from manifest.HarnessStage, so the served
	// schema cannot drift from the strict decoder. Config/knowledge, never
	// an activation surface: nothing executes, no fingerprint, no grant
	// interaction, no exit-code change.
	harnessSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"kind"},
			"properties": map[string]any{
				"kind": map[string]any{
					"type":        "string",
					"enum":        manifest.HarnessStageKindOrder,
					"description": "The stage kind: deterministic (references an existing deterministic gate, evaluated read-only to a verdict by the harness that loads the document — it does not change guard behavior) or probabilistic (declares an LLM stage — DECLARED ONLY: jai_faust never executes it, never calls a connector or an LLM). An outside value is invalid_enum (exit 2, fail-closed at decode).",
				},
				"gate": map[string]any{
					"type":        "string",
					"enum":        manifest.HarnessGateOrder,
					"description": "Required when kind is deterministic: the existing deterministic gate the stage references (guard, contract, grant). The gate set lives in code and a manifest can use a gate, never invent one (an outside value is invalid_enum, exit 2). A reference only: jai_faust evaluates nothing here (invariant 9). Does not belong to a probabilistic stage (decode_error, exit 2).",
				},
				"stage": map[string]any{
					"type":        "string",
					"enum":        manifest.HarnessStageOrder,
					"description": "Required when kind is probabilistic: the LLM stage the stage declares (llm). DECLARED ONLY — jai_faust never executes it and never calls a connector or an LLM; the declaration renders as a declaration. The set lives in code and a manifest can use a value, never invent one (an outside value is invalid_enum, exit 2). Does not belong to a deterministic stage (decode_error, exit 2).",
				},
				"when": map[string]any{
					"type":        "string",
					"enum":        manifest.HarnessWhenOrder,
					"description": "Optional; when declared, one of task_match | always (the subset of the existing trigger grammar a harness stage may carry; check_failed is not a harness-stage condition). Absent means unconditional. An outside value is invalid_enum (exit 2, fail-closed at decode).",
				},
				"endpoint": map[string]any{
					"type":        "string",
					"description": "Optional invocation-plan member (faust-open-loops T6/S6): names where the model would be reached (a URL or host:port the harness resolves). Pure data: jai_faust never connects, never calls a model and never spawns — the harness that loads the document executes the plan. Omitted when absent.",
				},
				"prompt": map[string]any{
					"type":        "string",
					"description": "Optional invocation-plan member (faust-open-loops T6/S6): the prompt text the harness would send. Pure data: never an injected prompt, never executed by jai_faust. Omitted when absent.",
				},
				"budget_tokens": map[string]any{
					"type":        "integer",
					"description": "Optional invocation-plan member (faust-open-loops T6/S6): the stage's token ceiling (U7 style, like the budgets group). Declarative: jai_faust never enforces it — the host or harness loads and enforces it. Absent means unlimited. Omitted when absent.",
				},
			},
		},
		"description": "Optional declarative harness surface (harness-major T3): an ordered list of stages composing deterministic and probabilistic stages as configuration — \"faust states, harness loads\". Each stage is {kind, gate?, stage?, when?, endpoint?, prompt?, budget_tokens?}: a deterministic stage references an existing deterministic gate (guard, contract, grant), evaluated read-only to a verdict by the harness that loads the document; a probabilistic stage declares an LLM stage (llm) — DECLARED ONLY, never executed (no connector, no LLM call). The optional invocation-plan members (endpoint, prompt, budget_tokens; faust-open-loops T6/S6) are the deterministic plan the harness executes: pure data emitted on the show/session JSON faces, never called by jai_faust. Config/knowledge, never an activation surface: nothing executes, no capability, no fingerprint, no grant interaction, no exit-code change, no spawn behavior. Strict decode like the rest of the document: an unknown member under a stage is unknown_field (exit 2); an unknown stage kind, gate, stage or when is invalid_enum (exit 2); a missing kind-specific reference is missing_field (exit 2); the other kind's member does not belong to a stage (decode_error, exit 2). Rendered by `jai_faust show` and `jai_faust session` (the harness key carries the stages in declaration order and is omitted when the manifest declares none; `session` carries it from the nearest manifest only — it does not compose across --parent). A manifest without harness behaves byte-identically everywhere.",
	}

	// acpSchema (harness-major T5 of odd/tasks/faust-harness-major.md, Spec
	// S5): the declarative ACP connector surface — the optional top-level
	// acp object declaring how a connector would speak ACP (Agent Client
	// Protocol: the JSON-RPC editor↔agent standard, protocol v1, versioned
	// JSON Schema). Provider-agnostic: {enabled?, endpoint?, protocol?,
	// capabilities?, env_policy?} — every member optional. DECLARED ONLY at
	// the surface: the declaration is inert knowledge and confers no
	// capability; execution happens only under an `acp/<endpoint-hash>`
	// machine grant via `acp connect`, which performs one bounded JSON-RPC
	// 2.0 exchange over HTTP or by spawning a stdio connector child that is
	// reaped at invocation end — nothing stays resident. Strict decode like
	// the rest of the document; rendered by `jai_faust show` and `jai_faust
	// session`; a manifest without acp behaves byte-identically everywhere.
	acpSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"enabled": map[string]any{
				"type":        "boolean",
				"description": "Optional: whether the connector surface is enabled. A declared false rides as false (the face distinguishes declared-false from absent); an absent member is omitted. A non-boolean value is decode_error (exit 2, fail-closed at decode). DECLARED ONLY: jai_faust never activates anything from this flag.",
			},
			"endpoint": map[string]any{
				"type":        "string",
				"description": "Optional: where a connector would connect (the ACP endpoint). A non-string value is decode_error (exit 2, fail-closed at decode). DECLARED ONLY at the surface: `acp connect` reaches this endpoint only under an `acp/<endpoint-hash>` machine grant — one bounded JSON-RPC 2.0 exchange, over HTTP or by spawning a stdio connector child that is reaped at invocation end; nothing stays resident.",
			},
			"protocol": map[string]any{
				"type":        "string",
				"description": "Optional: the ACP protocol version the connector would speak; the documented default is \"1\" (manifest.ACPDefaultProtocol) when absent — the default is documented, never materialized in the declaration faces. A non-string value is decode_error (exit 2, fail-closed at decode).",
			},
			"capabilities": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Optional: the ACP capabilities the connector would use, as strings. A non-string entry is decode_error (exit 2, fail-closed at decode). DECLARED ONLY: a capability here is not a jai_faust capability — no fingerprint, no grant interaction.",
			},
			"env_policy": map[string]any{
				"type":        "string",
				"enum":        []string{"inherit", "minimal"},
				"description": "Optional: the environment-inheritance strategy of the stdio connector child (the 2026-12-22 decision). \"inherit\" (the default; the byte-identical behavior of an absent member): the child inherits the parent environment. \"minimal\": the child receives ONLY PATH and HOME, nothing else from the parent environment. Only these two values decode; any other value is decode_error (exit 2, fail-closed at decode). The member rides in the canonical acp/<endpoint-hash> capability document, so changing it changes the fingerprint and needs a new grant (fail-closed drift); an absent member leaves the document byte-identical, so existing grants never stale on it.",
			},
		},
		"description": "Optional declarative ACP connector surface (harness-major T5): {enabled?, endpoint?, protocol?, capabilities?, env_policy?} — it DECLARES how a connector would speak ACP (Agent Client Protocol: the JSON-RPC editor↔agent standard, protocol v1, versioned JSON Schema), provider-agnostic. DECLARED ONLY at the surface: the declaration is inert knowledge — execution happens only under an `acp/<endpoint-hash>` machine grant via `acp connect`, which performs one bounded JSON-RPC 2.0 exchange over HTTP or by spawning a stdio connector child that is reaped at invocation end; nothing stays resident. The declaration itself confers no capability, no fingerprint and no exit-code change. Strict decode like the rest of the document: an unknown member under acp is unknown_field (exit 2); a non-boolean enabled, a non-string endpoint/protocol (or a non-string capabilities entry) or an env_policy outside \"inherit\"/\"minimal\" is decode_error (exit 2). Rendered by `jai_faust show` and `jai_faust session` (the acp key carries the declared members only and is omitted when the manifest declares none; `session` carries it from the nearest manifest only — it does not compose across --parent). A manifest without acp behaves byte-identically everywhere.",
	}

	// memorySchema (harness-major T6 of odd/tasks/faust-harness-major.md,
	// Spec S6): the declarative memory protocol surface — the optional
	// top-level memory object, a user-configurable memory protocol pointer
	// ({backend, endpoint?, scope?, ttl_seconds?}) declaring how a memory
	// protocol would be reached ("especie de hermes" pointed at from the
	// faust YAML). Provider-agnostic: backend is required, the rest optional.
	// DECLARED ONLY: jai_faust never reads or writes memory, never opens a
	// socket and never starts anything (execution is a later unit).
	// Config/knowledge, never an activation surface: no capability, no
	// fingerprint, no grant interaction, no exit-code change, no spawn
	// behavior.
	memorySchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"backend"},
		"properties": map[string]any{
			"backend": map[string]any{
				"type":        "string",
				"description": "Required: the memory backend the protocol would use (e.g. \"engram\", \"file\", \"none\" — a free string; the documented examples are not a closed set). A non-string value is decode_error (exit 2, fail-closed at decode). A memory surface without a backend is missing_field (exit 2). DECLARED ONLY: jai_faust never reads or writes memory from this declaration (execution is a later unit).",
			},
			"endpoint": map[string]any{
				"type":        "string",
				"description": "Optional: where the memory backend would be reached. A non-string value is decode_error (exit 2, fail-closed at decode). DECLARED ONLY: jai_faust never opens a socket or connects here (execution is a later unit).",
			},
			"scope": map[string]any{
				"type":        "string",
				"description": "Optional: the memory scope the backend would use. A non-string value is decode_error (exit 2, fail-closed at decode).",
			},
			"ttl_seconds": map[string]any{
				"type":        "integer",
				"description": "Optional: the declared retention hint in seconds. A non-integer value is decode_error (exit 2, fail-closed at decode). DECLARED ONLY: jai_faust never enforces or reads a TTL from this declaration.",
			},
		},
		"description": "Optional declarative memory protocol surface (harness-major T6): {backend, endpoint?, scope?, ttl_seconds?} — a user-configurable memory protocol pointer that DECLARES how a memory protocol would be reached (\"especie de hermes\" pointed at from the faust YAML), provider-agnostic. DECLARED ONLY: jai_faust never reads or writes memory, never opens a socket, never starts a memory backend and never calls a memory provider (execution is a later unit). Config/knowledge, never an activation surface: nothing executes, no capability, no fingerprint, no grant interaction, no exit-code change, no spawn behavior. Strict decode like the rest of the document: an unknown member under memory is unknown_field (exit 2); a memory surface without a backend is missing_field (exit 2); a non-string backend/endpoint/scope or a non-integer ttl_seconds is decode_error (exit 2). Rendered by `jai_faust show` and `jai_faust session` (the memory key carries the declared members only and is omitted when the manifest declares none; `session` carries it from the nearest manifest only — it does not compose across --parent). A manifest without memory behaves byte-identically everywhere.",
	}

	// auditSchema (audit priority 3): the additive audit policy member. Closed
	// object {policy} with the enum derived from the code table
	// (manifest.AuditPolicyOrder) so the served schema cannot drift from the
	// strict decoder. fail_open is the default (byte-identical to absent);
	// fail_closed aborts the operation on a failed audit write with exit 4
	// (external_failure).
	auditSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"policy": map[string]any{
				"type": "string",
				// The enum is derived from the code table (internal/manifest)
				// so the served schema cannot drift from the decoder.
				"enum":        manifest.AuditPolicyOrder,
				"description": "Optional audit policy: fail_open (the DEFAULT, byte-identical to absent) — an audit-write failure warns on stderr and never changes a verdict or its exit code (the audit log is observability, never a gate); fail_closed — an audit-write failure aborts the operation and exits 4 (external_failure): the six-code contract already assigns 4 to a failed invoked operation, and the audit write is failed I/O on the machine state dir. An outside value is invalid_enum (exit 2, fail-closed at decode). Every audit event additionally carries the prev_sha256 hash-chain tail field (SPEC §8.7): the sha256 of the previous event's serialized form, so an external reader can detect tampering.",
			},
		},
		"description": "Optional audit policy section (audit priority 3): {policy} — fail_open (the default) or fail_closed. The audit log itself (SPEC §8.7) is an append-only JSONL stream in the machine state dir with the prev_sha256 hash chain; this member decides whether a failed audit write is warn-only (fail_open) or aborts the operation with exit 4 (fail_closed). A manifest without the section behaves byte-identically everywhere.",
	}

	// guardSchema (faust-open-loops T3/S3): the additive guard enforcement
	// member. Closed object {mode} with the enum derived from the code table
	// (manifest.GuardModeOrder) so the served schema cannot drift from the
	// strict decoder. enforce is the default (byte-identical to absent);
	// observe keeps the verdict computed and audited but does not deny.
	guardSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"mode": map[string]any{
				"type": "string",
				// The enum is derived from the code table (internal/manifest)
				// so the served schema cannot drift from the decoder.
				"enum":        manifest.GuardModeOrder,
				"description": "Optional guard enforcement mode: enforce (the DEFAULT, byte-identical to absent) — a boundary deny serves exit 5 (advisory) exactly as before the member existed; observe — verdicts are still computed and audited, but enforcement does not deny: the guard exit stays 0 and the would-deny verdict is annotated additively (would_deny in the audit event tail and in the guard JSON data). The mode never changes grants, fingerprints or the always-blocked tier: the tier still denies in observe mode, and the code-enforced fail-closed refusals (unjudgeable_*, unreadable input) still deny. An outside value is invalid_enum (exit 2, fail-closed at decode).",
			},
		},
		"description": "Optional guard enforcement section (faust-open-loops T3/S3): {mode} — enforce (the default) or observe. The guard verdict paths (SPEC §4.3) judge the manifest boundaries and the hardcoded always-blocked tier; this member decides whether a boundary deny is served as exit 5 (enforce) or annotated would_deny with exit 0 (observe). A manifest without the section behaves byte-identically everywhere.",
	}

	// compositionSchema (faust-composition-resolver T1/S4): the additive
	// composition member. Closed object {refs}: an ordered list of paths to
	// other Faust manifests, relative to the referring manifest's directory
	// (SPEC §13 principle 5: declarative composition). The resolver composes
	// them into the effective config the session faces compute from: later
	// refs override earlier refs, the referring manifest's own members
	// override all refs (nearest wins), and LIST members are REPLACED by the
	// nearest layer that sets them, never concatenated. A cycle is
	// composition_cycle and a chain beyond the depth limit (8) is
	// composition_depth — both exit 2, fail closed, like an invalid ref.
	compositionSchema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties": map[string]any{
			"refs": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"description": "Ordered list of paths to other Faust manifests, relative to the referring manifest's directory (`..` segments are allowed — monorepo composition). The resolver loads, parses and validates each ref in order (fail closed, exit 2, on any issue) and composes them: later refs override earlier refs, the referring manifest's own members override all refs (nearest wins), and LIST members — boundaries' deny lists, prompts, jobs, procedures, harness stages, tooling lists, services, stack — are REPLACED by the nearest layer that sets them, never concatenated. A ref resolving to a path already in the resolution chain is composition_cycle (exit 2); a chain beyond the depth limit of 8 is composition_depth (exit 2). A non-list refs is decode_error (exit 2); an empty ref is decode_error (exit 2). Declarative knowledge: composition never grants, never activates — no capability, no fingerprint beyond the manifest document, no new exit code.",
			},
		},
		"description": "Optional composition section (faust-composition-resolver T1/S1): {refs} — an ordered list of paths to other Faust manifests this manifest composes with, relative to the referring manifest's directory (SPEC §13 principle 5: declarative composition). The composed effective manifest is what the session faces compute from: later refs override earlier refs, the referring manifest's own members override all refs (nearest wins), and LIST members are REPLACED by the nearest layer that sets them, never concatenated. Cycle (composition_cycle) and depth (composition_depth, limit 8) fail closed with exit 2, like every composition failure. Profiles (§8) apply OVER the composed result (the composition→profiles resolution chain, SPEC §7-8): when a manifest declares both composition.refs and profiles and a profile is selected, the refs compose first into the effective document and only then is the selected profile applied over that composed result — profile members override the composed document's members and the composed boundaries and members survive profile selection; provenance and fingerprint reflect the final (composed + profiled) document. A manifest without the section behaves byte-identically everywhere.",
	}

	// profilesSchema (faust-profiles T1/S2, S2/S3/S6): the additive profiles
	// member. An ordered list of named faust-yaml fragments nested INLINE
	// within the manifest — each profile carries every base faust field
	// inline (the same subschemas as the root, reused so the served schema
	// cannot drift from the decoder) plus the one profile-only member
	// inherits. name is the required unique identity (the --profile selector
	// and the effective manifest name when active); version is fixed at the
	// base (a profile declaring a version other than "1" is decode_error,
	// exit 2). ResolveProfiles composes the selected profiles over the base
	// manifest (the default bottom layer), reusing the composition merge:
	// selection order is the composition order (last wins), each profile
	// first resolved against its inherits chain, LIST members REPLACED
	// wholesale, fail-closed (composition_cycle / composition_depth, exit 2).
	// Profiles never grant, never activate — no capability, no new exit code.
	profilesSchema := map[string]any{
		"type": "array",
		"items": map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"name"},
			"properties": map[string]any{
				"name": map[string]any{
					"type": "string", "minLength": 1,
					"description": "The profile's identity: required, unique within the section (profile_name_dup), the --profile selector and the effective manifest name when the profile is active.",
				},
				"inherits": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"description": "Optional: the profiles this profile inherits from (multiple inheritance). Each inherited profile is itself resolved (recursively) first, the inherited profiles compose in declaration order (last wins) and the profile's own members override all of them (nearest wins). An entry naming an undeclared profile is profile_inherit_unknown, an empty entry is decode_error, an inherits cycle is composition_cycle and a chain beyond the depth limit of 8 is composition_depth — all exit 2, fail closed, reusing the composition codes. The member is consumed by the resolution and never rides into the composed effective manifest.",
				},
				"version": map[string]any{
					"type": "integer", "enum": []int{1},
					"description": "The contract version is fixed at the base (\"1\"): a profile cannot change it. A profile declaring a version other than the base is decode_error (exit 2, fail-closed at decode). Absent: the base version applies.",
				},
				"short":              map[string]any{"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,15}$", "description": "The base short member, as a fragment member: when the profile is active and declares it, it composes into the effective manifest."},
				"purpose":            map[string]any{"type": "string", "description": "The base purpose member, as a fragment member."},
				"path":               map[string]any{"type": "string", "description": "The base path member, as a fragment member. " + varNote},
				"stack":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "The base stack member, as a fragment member: LIST members are REPLACED wholesale by the nearest layer that declares them, never concatenated."},
				"commands":           commandsSchema,
				"services":           servicesSchema,
				"boundaries":         boundariesSchema,
				"tooling":            toolingSchema,
				"tools":              toolsSchema,
				"handoff":            handoffSchema,
				"context":            contextSchema,
				"prompts":            promptsSchema,
				"jobs":               jobsSchema,
				"procedures":         proceduresSchema,
				"hooks":              hooksSchema,
				"harness":            harnessSchema,
				"memory":             memorySchema,
				"acp":                acpSchema,
				"setup":              setupSchema,
				"verification":       verificationSchema,
				"budgets":            budgetsSchema,
				"agent_profile":      agentProfileSchema,
				"audit":              auditSchema,
				"guard":              guardSchema,
				"composition":        compositionSchema,
				"registry_signature": map[string]any{"type": "string", "pattern": "^sha256:[0-9a-f]{64}$", "description": "The base registry_signature member, as a fragment member. The root document's signature is verified against the raw document bytes; a profile-level value is fragment data composed into the effective manifest."},
			},
		},
		"description": "Optional profiles section (faust-profiles T1/S2, S2/S3/S6): an ordered list of named faust-yaml fragments nested INLINE within the manifest — \"faust yaml dentro de faust yaml\". Each profile carries every base faust field inline plus the one profile-only member inherits; name is the required unique identity (the --profile selector and the effective manifest name when active); version is fixed at the base. ResolveProfiles composes the selected profiles over the base manifest (the default bottom layer, the \"standard\"): selection order is the composition order (combinatoria, last wins), each profile first resolved against its inherits chain (multiple inheritance, resolved recursively first), reusing the composition merge — nearest-wins, LIST members REPLACED wholesale, fail-closed. When the manifest declares composition.refs, the refs compose FIRST into the effective document and the selected profile is applied OVER that composed result (the composition→profiles resolution chain, SPEC §7-8) — profile members override the composed document's members, the composed boundaries and members survive profile selection, and provenance and fingerprint reflect the final (composed + profiled) document; a manifest without composition.refs renders byte-identically (profile over base). An unknown member under a profile is unknown_field (exit 2); a profile declaring a version other than the base \"1\" is decode_error (exit 2); an unknown selection, an inherits cycle (composition_cycle) or a chain beyond the depth limit of 8 (composition_depth) fail closed with exit 2. Profiles never grant, never activate — no capability, no new exit code. A manifest without the section behaves byte-identically everywhere.",
	}

	return map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"title":   "jai_faust.yml",
		"description": "The contract between a repository and your agent (SPEC §3). Strict decode: unknown fields are errors at every level. " +
			"The only substitution is ${NAME} from the machine whitelist (SPEC §3.4); the manifest is data, not an expression.",
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"version", "name", "short", "purpose", "path"},
		"properties": map[string]any{
			"version":       map[string]any{"type": "integer", "enum": []int{1}, "description": "Manifest schema version; must be 1 (unsupported_version otherwise). Bumped only for a breaking change."},
			"name":          map[string]any{"type": "string", "pattern": "^[a-z0-9][a-z0-9._-]{1,62}$", "description": "Human-readable identity; unique per machine index."},
			"short":         map[string]any{"type": "string", "pattern": "^[a-z0-9][a-z0-9-]{0,15}$", "description": "Stable handle: the primary key of the index, grants and commands. Renaming requires --force and marks grants stale."},
			"purpose":       map[string]any{"type": "string", "description": "One paragraph, 1-1000 characters: what this repo is for and what an agent must not assume (jai_faust validate enforces the length)."},
			"path":          map[string]any{"type": "string", "description": "Where the repo lives. \".\" means the directory containing this manifest. " + varNote},
			"stack":         map[string]any{"type": "array", "items": map[string]any{"type": "string", "description": "Lowercase toolchain tokens (go, node, python, postgres, docker); unknown tokens must be prefixed x- (warning; error under --strict)."}},
			"commands":      commandsSchema,
			"services":      servicesSchema,
			"boundaries":    boundariesSchema,
			"tooling":       toolingSchema,
			"tools":         toolsSchema,
			"handoff":       handoffSchema,
			"context":       contextSchema,
			"prompts":       promptsSchema,
			"jobs":          jobsSchema,
			"procedures":    proceduresSchema,
			"hooks":         hooksSchema,
			"harness":       harnessSchema,
			"acp":           acpSchema,
			"memory":        memorySchema,
			"setup":         setupSchema,
			"verification":  verificationSchema,
			"budgets":       budgetsSchema,
			"agent_profile": agentProfileSchema,
			"audit":         auditSchema,
			"guard":         guardSchema,
			"composition":   compositionSchema,
			"profiles":      profilesSchema,
			"registry_signature": map[string]any{
				"type":        "string",
				"pattern":     "^sha256:[0-9a-f]{64}$",
				"description": "Optional integrity attestation (T43/S11). Value form sha256:<64 lowercase hex>: the SHA-256 of the canonical form of this manifest — the file bytes with every top-level registry_signature line removed (split on \\n, prefix anchored at column 0, remaining lines rejoined with \\n). jai_faust recomputes and compares fail-closed: a present-but-wrong signature refuses grant and mcp serving and fails validate (exit 2, config_invalid, violation registry_signature_mismatch / registry_signature_invalid); an absent field changes nothing. Keyless by design: no PKI, no key management (L26 scope boundary) — it pins content against drift, exactly like jai_faust's grant fingerprints.",
			},
		},
	}
}
