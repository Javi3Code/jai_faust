// Package schema owns the contract document that `jai_faust schema --json`
// serves (SPEC §4.3): the command tree with flags and read/write class, the
// exit-code registry, the stable error/violation-code registry, and the JSON
// Schema of jai_faust.yml. The document is computed from the binary itself: it
// reads no manifest, needs no repository, spawns no process and makes no
// network call, so repeated invocations are byte-identical.
//
// The JSON Schema must stay honest with internal/manifest's strict decoder:
// additionalProperties is false at every level, version is enum [1], and
// commands.<key> is the string-or-object union the decoder implements. Rules
// a JSON Schema cannot express (SPEC §3.5: exactly-one readiness, uniqueness
// against the index, containment on disk) stay with jai_faust validate and are
// named in the registry and in descriptions, not faked in the schema.
package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Document is the data payload of the schema envelope.
type Document struct {
	ManifestVersion int            `json:"manifest_version"`
	Commands        []Command      `json:"commands"`
	GlobalFlags     []GlobalFlag   `json:"global_flags"`
	ExitCodes       []ExitCode     `json:"exit_codes"`
	ErrorCodes      ErrorCodes     `json:"error_codes"`
	ManifestSchema  map[string]any `json:"manifest_schema"`
	// ReceiptSchema is the additive T2 surface: the JSON Schema (draft
	// 2020-12) of the work-unit receipt document `jai_faust receipt verify`
	// validates. Absent consumers are unaffected; the key is new.
	ReceiptSchema map[string]any `json:"receipt_schema"`
	// ContractGeneration is the additive S1 surface: the deterministic
	// identifier of the contract generation this binary serves — "sha256:"
	// + hex of the SHA-256 over the canonical JSON of the served contract
	// itself (every member above, the marker excluded). Computed by the
	// binary, never hand-maintained: byte-identical across reruns of the
	// same binary (invariant 5) and changed when any served surface
	// changes. The schema-skew hint on a manifest failure names it, so a
	// stale binary can be told apart from a wrong manifest.
	ContractGeneration string `json:"contract_generation"`
}

// Command is one entry of the SPEC §4.3 tree. Class is "read" or "write".
type Command struct {
	Name        string   `json:"name"`
	Class       string   `json:"class"`
	Flags       []string `json:"flags"`
	Description string   `json:"description"`
}

// GlobalFlag is one SPEC §4.1 flag accepted by every command.
type GlobalFlag struct {
	Flag        string `json:"flag"`
	AppliesTo   string `json:"applies_to"`
	Description string `json:"description"`
}

// ExitCode is one entry of the SPEC §4.4 registry. Codes never change meaning
// inside a major version and none is ever added inside 0-5.
type ExitCode struct {
	Code    int    `json:"code"`
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
}

// ErrorCodes is the stable code registry: envelope codes (error.code of the
// faust/v1 envelope, SPEC §4.2/§4.4) and violation codes as implemented by
// internal/validate and internal/manifest (SPEC §3.5 plus the decode and
// whitelist additions).
type ErrorCodes struct {
	Envelope   map[string]string `json:"envelope"`
	Violations map[string]string `json:"violations"`
}

// Build returns the whole contract document. Deterministic: maps marshal
// with sorted keys and every slice is in contract order.
func Build() Document {
	d := contractDocument()
	d.ContractGeneration = contractGeneration(d)
	return d
}

// ContractGeneration returns the contract-generation identifier this binary
// serves without building the full envelope: the schema-skew hint and any
// comparison surface read the one computed value (S1).
func ContractGeneration() string {
	return contractGeneration(contractDocument())
}

func contractDocument() Document {
	return Document{
		ManifestVersion: 1,
		Commands:        commandTree(),
		GlobalFlags:     globalFlags(),
		ExitCodes:       exitCodes(),
		ErrorCodes: ErrorCodes{
			Envelope:   envelopeCodes(),
			Violations: violationCodes(),
		},
		ManifestSchema: manifestSchema(),
		ReceiptSchema:  receiptSchema(),
	}
}

// generationPayload mirrors the served contract surface with the marker
// excluded: the hash input of the contract-generation identifier. Struct
// fields marshal in declaration order and maps with sorted keys, so the
// payload — and with it the digest — is deterministic (invariant 5).
type generationPayload struct {
	ManifestVersion int            `json:"manifest_version"`
	Commands        []Command      `json:"commands"`
	GlobalFlags     []GlobalFlag   `json:"global_flags"`
	ExitCodes       []ExitCode     `json:"exit_codes"`
	ErrorCodes      ErrorCodes     `json:"error_codes"`
	ManifestSchema  map[string]any `json:"manifest_schema"`
	ReceiptSchema   map[string]any `json:"receipt_schema"`
}

// contractGeneration computes the identifier: "sha256:" + hex of the
// SHA-256 over the canonical JSON of the served contract document with the
// marker itself excluded. d.ContractGeneration is ignored, so this never
// recurses into its own result.
func contractGeneration(d Document) string {
	payload, err := json.Marshal(generationPayload{
		ManifestVersion: d.ManifestVersion,
		Commands:        d.Commands,
		GlobalFlags:     d.GlobalFlags,
		ExitCodes:       d.ExitCodes,
		ErrorCodes:      d.ErrorCodes,
		ManifestSchema:  d.ManifestSchema,
		ReceiptSchema:   d.ReceiptSchema,
	})
	if err != nil {
		// Unreachable for these fixed types; stay deterministic rather than
		// panic on a read path.
		payload = []byte("jai_faust schema document serialization error: " + err.Error())
	}
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// PlanCommandDescription is the single source of the plan command's
// description in the served command tree (faust-audit-round2 S6, R2-003):
// commandTree serves it verbatim and tests pin to this one string, so no
// test-local copy can drift from it.
const PlanCommandDescription = "resolve the environment plan an agent consumes on landing: manifest_path and grants_path; every declared capability with id, type, name, fingerprint, grant status (granted|not_granted|expired, expires_at when present) and the additive one-line summary stating what the capability is in jai_faust's vocabulary (declaration vs invocation; tooling types are declared and never loaded by jai_faust), on granted and ungranted alike, never presenting an ungranted capability as usable and never naming a runnable grant; a granted capability carries the additive one-line how naming the jai_faust invocation that exercises it (checks -> jai_faust check, services -> jai_faust up <name>, setup -> jai_faust up, agents -> jai_faust launch <name>, jobs -> jai_faust job <id>; types without an invocation omit how); every not_granted/expired capability yields one next entry (by user, command null) naming the capability as type/name and stating that only the machine's owner grants it; counts (total, granted, not_granted, expired); the declared commands and their cmd strings; the declared verification checks in declaration order; boundaries (deny_paths, deny_commands, deny_classes, protected_paths); the context.tasks route ids; the additive context_route_triggers array of {id, triggers} mirroring the declared context.tasks routes in declaration order (empty when none); the manifest's declared context.docs paths as context_docs and context.links ({title, url} objects) as context_links (empty arrays when the manifest declares none); the manifest's version as manifest_version; and the tooling declarations (model, tools allowed/denied names, mcp/skills/subagents/permissions counts); the additive session object: rules (the boundaries as the guard verdicts and diff check judge them — deny_paths, deny_commands and protected_paths entries as {pattern, why} objects carrying the declared why text, deny_classes as class ids), tools (the manifest tools allowlist entries {name, why, cost, when} and the denied list), subagents (the tooling.agents declarations {name, why, when} with grant_status per agents/<name> capability — granted|not_granted|expired, the same store.State mapping data.capabilities uses), prompts (the declared prompts[] verbatim: id, triggers, when, text), procedures (the declared procedures[] in the exact show declaration shape: id, triggers, match when declared, when, path — the additive harness-major T1 section, its key omitted when the manifest declares none so an undeclared manifest's envelope is byte-identical), capabilities (the same resolved capabilities array data.capabilities serves, fingerprint and status included) and contract_generation (the same computed identifier data carries); every list is an empty array when the manifest declares none, never omitted (procedures excepted, above), and nothing in it executes; the additive orientation object (schema faust/orientation/v1, source plan): the verbatim self-orientation prompt, the fixed exit-code vocabulary 0-5 (each with code and meaning), the limiting invariants (no daemon, no auto-grant, fail-closed, additive JSON) and an envelope_fingerprint sha256: digest binding the machine facts to the manifest and grants state they were computed from (same state: same digest; a manifest edit or a grants-state change: a different digest); nothing in it executes; a pure read: loads nothing, executes nothing, writes nothing, no network call (invariant 9); exit 0 with a valid manifest even when capabilities are ungranted (statuses travel in data), 2 on an invalid manifest or an unusable grants file (mode != 0600 or unparseable, with the chmod next), a missing grants file reports every capability not_granted; next never carries a runnable grant; deterministic: same inputs, byte-identical output; --task <s> embeds the routed contract slice under the additive task_slice key: the same object show --task --json serves (task, route, sections, tokens_estimate, budget_tokens, over_budget, truncated, content, digest, plus the additive routes_declared, matched_triggers and matched_route_ids), built by the same route selection, measured budget, truncation and route: none full-render fallback; the key is absent without the flag, so plan --json without it stays byte-identical; data.contract_generation rides last in data: the contract-generation identifier schema --json serves for the same binary (computed, never hand-maintained), and the embedded task_slice of plan --task carries the same value because it is the same object show --task --json serves"

func commandTree() []Command {
	return []Command{
		{Name: "validate", Class: "read",
			Flags:       []string{"--profile <name>", "--strict", "--json"},
			Description: "check jai_faust.yml against the contract; exit 0 ok, 2 config_invalid, 3 not_found; read-only, repeat is identical; --profile <name> resolves the named inline profile(s) composed over the base manifest (§3.7): comma-separated or repeated combines in order, last wins, the base is the bottom overlay layer; resolution failures (profile_not_found, composition_cycle, composition_depth) exit 2 (fail-closed)"},
		{Name: "schema", Class: "read",
			Flags:       []string{"--json"},
			Description: "serve the contract itself as JSON: command tree, exit-code and error-code registries, and the JSON Schema of jai_faust.yml; reads no manifest, spawns nothing, byte-identical on repeat; the document carries contract_generation, the computed sha256 identifier of the contract generation this binary serves (never hand-maintained; the schema-skew hint on a manifest failure names it); without --json exits 1 (usage)"},
		{Name: "detect", Class: "read",
			Flags:       []string{"--json"},
			Description: "print an inferred `boundaries` candidate list for one repository (default ./jai_faust.yml, or [path]) — a draft for a human, never authority (SPEC §11): it reads the manifest through the existing parser (exit 0 ok, 2 config_invalid, 3 not_found) and walks the repository tree to propose boundaries.deny_paths (dotenv files, key material, secret stores), boundaries.protected_paths (generated/vendored root directories) and boundaries.deny_classes (the documented class ids whose globs match a real file, reusing the code-owned class table; a .sample git hook never counts) candidates; --json is mandatory as on schema (without it exit 1 usage); data carries manifest_path, root and boundaries[] — every row is {field, value, evidence: [{kind, path, detail}], evidence_count, provenance} sorted by field then value, with evidence capped at 5 rows (evidence_count the total) and the additive provenance key last, always `inferred` (the S2 vocabulary class this command is the only emitter of, SPEC §4.6); no row is a measurement and no row is policy: no code path from detect reaches manifest edit/save, the lockfile, grants or any write, nothing is spawned and no network call is made (invariant 9); byte-identical on repeat: the second run prints the same document and exits 0, and the manifest, grants and state stay byte-identical; inferred candidates are declared only by a human editing the committed jai_faust.yml"},
		{Name: "ls", Class: "read",
			Flags:       []string{"--json", "--all", "--stale", "--short"},
			Description: "list the contract surfaces of jai_faust.yml"},
		{Name: "show", Class: "read",
			Flags:       []string{"--profile <name>", "--json", "--field <path>", "--section <name>", "--agents-md", "--task <s>", "--routes", "--mode <pointer|compiled>", "--cost", "--toolkit", "--composed-yaml"},
			Description: "render jai_faust.yml (text, --json, or the AGENTS.md delivery block); --agents-md and --json are mutually exclusive (exit 1); --task <s> renders only the contract sections context.tasks routes to tasks like <s>, measured against a token budget (task, route, sections, tokens_estimate, budget_tokens, over_budget, truncated, content in data), plus the additive routes_declared (integer count of declared context.tasks routes, 0 when the manifest declares none), matched_triggers (the winning route's literal trigger strings that matched the task, in declaration order; [] on route: none; observed in the same selection pass, never a second matching rule) and matched_route_ids (every route id whose triggers match the task, in declaration order; [] when none match and when the manifest declares no routes; the same one lowercase-substring matching rule as the selector, observed beside it — it reports which routes the task touches, the winning route is still the one the selector picks) and the additive compact digest key carrying route, sections, commands, boundaries, capabilities, tokens_estimate, budget_tokens, truncated and content under a 300-token digest budget (the routed section names, the declared command route, the declared boundaries and the capability/grant status); a task matching no route falls back to the full render marked route: none under the default budget; --routes lists the manifest's declared context.tasks routes deterministically — one row per route with id, sections, budget (the declared value, or the default when none), trigger count and hint count — in text and --json (faust/v1 envelope carrying the additive data.routes array and data.routes_declared integer); exit 0 even when the manifest declares no routes (routes: [] / 0); two runs are byte-identical; pure read: no spawn, no network, no write; mutually exclusive with --task, --agents-md, --toolkit, --field and --section (exit 1 usage); --mode <pointer|compiled> governs the --agents-md block alone (without --agents-md, or with a value outside the pair, exit 1): pointer emits a short block naming the contract and the commands that expand it — including the compact task digest named as the cheap expansion — no compiled copy to rot — compiled is the default and the full delivery block; --cost (text-only, with --agents-md alone) reports the deterministic token cost of the rendered block as exactly one factual stderr line, `tokens_estimate: N (mode: compiled|pointer)`, N the existing estimateTokens value of the block bytes the effective mode renders — stdout stays byte-identical to `show --agents-md`; --cost with --json is a usage error (exit 1) emitting no JSON document, and --cost without --agents-md is a usage error (exit 1); no new exit code or error code; --toolkit is a text-only flag that renders one deterministic pseudo-language block of the declared toolkit on stdout — the toolkit: v1 header, then one record per line in fixed field order (tool <name> cost=<cheap|moderate|expensive|-> when=<text|-> why=<text|->, denied <name>, mcp <server> transport=<stdio|http> tools=<int> grant=<granted|not_granted|expired>, skill <path> grant=<...>, subagent <name> grant=<...>, perm allow=<int> deny=<int>, model hint=<text|->, report <item>, procedure <id> when=<text|-> triggers=<comma-joined triggers> match=<substring|regex|glob|-> path=<text> — the additive harness-major T1 record, rendered only when the manifest declares procedures[], declarative knowledge with no grant status) — derived only from jai_faust.yml and computed grant state (suite.Resolve + grant.Store.State, the task digest's fail-closed rule): values verbatim with newlines flattened by the line-safety helper, missing or unknown values as -, empty sections omitted, a manifest with no tooling declarations emits only the header, two runs on the same manifest + grants byte-identical; --toolkit with --json is a usage error (exit 1) emitting no JSON document, and --toolkit with --agents-md or --task is a usage error (exit 1); no new exit code, error code, manifest field or JSON key; --composed-yaml re-emits the composed effective manifest as Faust YAML — exactly one deterministic document on stdout, the canonical encoding of the effective manifest, so the emitted document re-parses to the same fingerprint the composition face carries (a manifest without composition.refs re-emits itself; two runs are byte-identical) — text-only and mutually exclusive with the other show output modes: --json, --agents-md, --task, --routes and --toolkit are each a usage error (exit 1) with it, and with --json no JSON document is emitted (the refusal goes to stderr, like the --cost and --toolkit refusals); --task --json carries the additive data.contract_generation key as the last key of data — the contract-generation identifier schema --json serves for the same binary (computed, never hand-maintained; plain show --json is unchanged); read-only, deterministic: same manifest + same task, same bytes; --profile <name> selects the named inline profile(s) composed over the effective document (§3.7) — comma-separated or repeated combines in order, last wins, the effective document is the bottom overlay layer (the composed document when the manifest declares composition.refs — the composition→profiles resolution chain, SPEC §7-8: the refs compose first and the selected profile applies OVER the composed result, the composed boundaries and members survive profile selection, provenance and fingerprint reflect the final composed+profiled document — otherwise the base manifest); show also lists the declared profiles with their inheritance (data.profiles on --json, a profiles section in text); resolution failures exit 2 (fail-closed)"},
		{Name: "init", Class: "write",
			Flags:       []string{"--name", "--short", "--purpose", "--path", "--stack", "--pack", "--print", "--force", "--json", "--dry-run", "--agents-md", "--mode <pointer|compiled>"},
			Description: "create jai_faust.yml (and optionally the AGENTS.md block); atomic temp+validate+rename, idempotent, byte-identical on re-run with identical inputs; --agents-md installs the AGENTS.md block with the delivery-mode vocabulary shared with show: --mode pointer installs the block byte-identical to `show --agents-md --mode pointer` (reusing the same pointer renderer) and --mode compiled (the default) keeps today's compiled block byte-identical; --mode without --agents-md, or with a value outside pointer|compiled, exits 1 (usage) writing nothing; the installed block never carries a grant command; with --agents-md the JSON envelope (including --dry-run) carries one additive key, data.agents_md_tokens_estimate: the same deterministic estimateTokens value of the block init would install, in the same mode — present and > 0 with --agents-md, absent without it, riding after every pre-existing key so no key changes name, type, meaning or position, and the installed block bytes and the idempotency statement stay byte-identical; --pack <lang> generates scaffold from language pack templates (go, python, node, rust)"},
		{Name: "add", Class: "write",
			Flags:       []string{"--json", "--dry-run"},
			Description: "add an entry to the manifest, addressed by section and name/short/key/token (never list position); an entry identical to an existing one is a no-op (changed:false, exit 0); a mutation that would produce an invalid manifest exits 2 with no write"},
		{Name: "edit", Class: "write",
			Flags:       []string{"--json", "--force", "--dry-run"},
			Description: "edit a manifest key with --set k=v / --unset k; setting a key to its current value is a no-op; --unset of an absent key is not_found (exit 3) and writes nothing; --force is required to rename short (invariant 12: reported as short_changed, marks existing grants stale)"},
		{Name: "rm", Class: "write",
			Flags:       []string{"--yes", "--if-exists", "--json", "--dry-run"},
			Description: "remove an entry addressed by name/key/token (never list position); a second identical call exits 3 with no write, or 0 with --if-exists; never deletes the manifest; removing a whole section requires --yes"},
		{Name: "scan", Class: "write",
			Flags:       []string{"--root", "--depth", "--prune", "--json", "--dry-run"},
			Description: "rebuild the disposable machine-wide index (a cache, never the source of truth): walk --root (default: configured roots, then $HOME) up to --depth (default 3), decode and validate every jai_faust.yml, write index.json atomically only when all are valid; exit 0, 2 on an invalid discovered manifest (no write), 3 on a missing --root; sorted by short, no timestamps, byte-identical on re-run"},
		{Name: "up", Class: "write",
			Flags:       []string{"--all", "--timeout", "--follow", "--json", "--dry-run"},
			Description: "start declared services: fork detached children via sh -c (the manifest's own cmd string, verbatim, once), tracked by pidfile + command fingerprint in the state dir; a matching running service is left alone, not restarted, not duplicated (invariant 5); readiness-gated (port, http or log); check_input:true services additionally require at least 1 byte of output since spawn before ready (T44/S11 output-liveness gate); grant check before spawn: missing/mismatched grant → exit 5, no spawn (fail-closed, v4); declared setup.validation_commands are gated the same way behind the setup/validation capability: without a grant up exits 5 before any service starts, no pidfile, no command; with the grant they run after readiness (a failure is exit 4); --dry-run prints them without executing or starting anything; exit 4 when a service crashes or readiness times out within --timeout, with no orphan left; no daemon: up forks and returns"},
		{Name: "down", Class: "write",
			Flags:       []string{"--all", "--signal", "--timeout", "--json", "--dry-run"},
			Description: "stop running services: send the configured signal, escalate to SIGKILL after stop.timeout_s; never signal a pid whose recorded command fingerprint does not match (pid reuse protection); stopping an already-stopped service exits 0 with changed:false"},
		{Name: "status", Class: "read",
			Flags:       []string{"--json", "--watch <dur>", "--service <name>"},
			Description: "report each service as ready|starting|failed|stopped with the probe that decided it; a pure read of the state dir: spawns no service and writes nothing"},
		{Name: "plan", Class: "read",
			Flags:       []string{"--json", "--task <s>"},
			Description: PlanCommandDescription},
		{Name: "session", Class: "read",
			Flags:       []string{"--profile <name>", "--json", "--parent <dir>", "--task <s>"},
			Description: "resolve the session document for the repository at [path] (default cwd) over the session/ integration layer: rules, tools, subagents and prompts composed with the optional --parent <dir> manifest — per section the nearest wins, absent sections fall back to the parent, every section carrying its provenance (repo role and manifest path) — capabilities with the store-computed grant status (granted|not_granted|expired, the same store.State mapping plan serves) and contract_generation; the additive budgets group (U7), hooks surface (harness-major T2), harness surface (harness-major T3 — the declarative composition of deterministic and probabilistic stages, config/knowledge that never executes: a probabilistic stage is DECLARED ONLY, no connector, no LLM call) and acp connector surface (harness-major T5 — the provider-agnostic ACP declaration, DECLARED ONLY: never connects, no socket, no LLM call) from the nearest manifest when declared — per-manifest declarations that never compose across --parent, their keys omitted when the nearest manifest declares no group; --json serves the resolved Session document as exactly one faust/v1 envelope whose data carries it; text mode prints a compact deterministic summary (session/parent/rules/tools/budgets/hooks/harness/acp/subagents/prompts/capabilities/contract_generation lines, counts instead of entries, \"-\" for an empty section, the budgets, hooks, harness and acp lines only when the nearest manifest declares them); the additive --task <s> flag embeds data.task_slice: the session sections the context.tasks route maps (boundaries→rules, tools→tools, tooling→subagents, context→prompts), capabilities and contract_generation always retained because they are authorization facts, unmatched sections empty arrays, selected through the same route rule, budget and truncation show --task uses; without the flag the output is byte-identical; read-only: no writes, no spawns, no network, and two runs against the same inputs are byte-identical; exit 0 ok, 1 usage, 2 config_invalid (invalid nearest manifest, unusable grants file, or a --parent whose manifest is missing or invalid), 3 not_found (no jai_faust.yml at [path]); --parent belongs to session alone — every other command refuses it; --profile <name> composes the named inline profile(s) over the effective document before section composition (§3.7) — comma-separated or repeated combines in order, last wins, the effective document is the bottom overlay layer (the composed document when the nearest manifest declares composition.refs — the composition→profiles resolution chain, SPEC §7-8: the refs compose first and the selected profile applies OVER the composed result, the composed boundaries and members survive profile selection, provenance and fingerprint reflect the final composed+profiled document — otherwise the nearest manifest); resolution failures exit 2 (fail-closed)"},
		{Name: "hooks emit", Class: "read",
			Flags:       []string{"--json"},
			Description: "emit the manifest's declarative hooks surface (hooks.pre_commit, hooks.pre_push, hooks.ci — each a repo-relative script path or a {cmd} inline command) as deterministic installable artifacts through the internal/hook generator: a POSIX sh pre-commit/pre-push script for pre_commit/pre_push, a CI pre-job fragment for ci, in the canonical order pre_commit, pre_push, ci; every artifact header names the declared source and the install step. Read-only: never executes a hook, never writes into .git/ (installation is the user's explicit step), no spawn, no network (invariant 9) — hooks are knowledge/config, never an activation surface; exit 0 ok (an empty data.hooks list when the manifest declares none), 1 usage (a missing or unknown subcommand, extra arguments), 2 config_invalid (invalid manifest: unknown key under hooks, containment violation, empty entry), 3 not_found (no manifest); text mode prints the artifact bodies in canonical order separated by blank lines, or `hooks: none declared` when none are declared; --json wraps them in data.hooks[] as {hook, kind, form, value, body}; byte-identical on repeat; no new exit code, envelope error code, capability, fingerprint, grant or spawn behavior"},
		{Name: "agent", Class: "read",
			Flags:       []string{"--json"},
			Description: "serve the minimal companion guidance for the repository at [path] (default cwd): derive install/config guidance from the current manifest — the services it would set up (name, readiness, cmd), the declared hooks surface, the declared procedures[], the declared budgets group, the short companion config it would use (a deterministic YAML text naming the manifest and the declared surfaces, never written anywhere) and the next steps (validate, plan, plus hooks emit when hooks are declared and up <name> per service) — and print and exit; text by default, --json serves one faust/v1 envelope whose data carries manifest, services[], hooks[], procedures[], budgets (omitted when undeclared), companion (config included) and steps[]; every list is an empty array (never null); read-only and non-resident (invariant 11): never starts a daemon, never spawns, never writes into .git/, no pidfile and no state-dir document; no grant, capability or fingerprint interaction and no network call (invariant 9); a manifest without any companion config still works (minimal guidance, exit 0); exit 0 ok, 1 usage (too many arguments), 2 config_invalid (invalid manifest), 3 not_found (no manifest); byte-identical on repeat: two runs against the same manifest print the same guidance and the repository tree never changes"},
		{Name: "baseline", Class: "write",
			Flags:       []string{"--ref <rev>", "--only <substr>", "--remeasure", "--json", "--dry-run"},
			Description: "measure every check jai_faust.yml already declares (verification.checks[] in declaration order, then commands.* in sorted-key order: commands is a map in the manifest model, so its declaration order does not survive decoding; S25.8) and record it under the identity (sha, tree_hash, diff_hash, dirty) at <state dir>/baseline/<repo-key>.json, keeping at most 8 entries; where no git commit resolves (no git binary, no repository, or a repository with no commit) the identity is a content identity instead — kind \"content\", empty sha, and tree_hash a sha256 digest over the repository's files, with no diff and no dirty flag because there is no base commit to compare against — deterministic across clones and machines, independent of VCS internals, and computed without writing anything into the repository: .git and the state dir never enter the digest, and ignored paths follow the documented .gitignore subset declared in SPEC §4.3 (root and nested .gitignore files; * ? ** components; directory and root-anchored patterns; ! negation with last-match-wins; character classes and backslash escapes matched literally); incomparable remains reachable when no identity can be computed at all: an explicit --ref that does not resolve, or a content walk that fails (unreadable file, walk error) (observations, not identities: an entry that can serve as a base is never replaced, so one identity measured twice keeps both observations, and retention drops the oldest entry when it has to; S28.2); dirty is part of the identity; only a record covering every check declared now is replayed (a --only record never reproduces or serves as a base), a replay executes nothing and rewrites nothing, and --remeasure executes again; --dry-run comes before the replay, prints each check (cmd, cwd, env keys) and executes nothing; exit 0 when a record exists for the identity and every declared check in it was measured (passed or failed), measured now or replayed, and the text says which (`baseline`'s contract is \"there is a base\", not \"everything passes\"), 4 when a declared check could not be measured, when the identity is incomparable or when the state file is unreadable, 2 invalid manifest or a --only that matches no declared check, 5 without a grant of the resolved check set (nothing executed, message names `jai_faust grant --allow checks/declared`, never `jai_faust grant --all`); a --only that leaves declared checks unmeasured reports them not_measured; output beyond max_output_bytes (default 4 MiB per stream) is reported in warnings and a truncated run is never classified as the same output"},
		{Name: "delta", Class: "write",
			Flags:       []string{"--ref <rev>", "--only <substr>", "--remeasure", "--json", "--dry-run"},
			Description: "attribute the current identity against the recorded baseline of the same commit — in content-identity mode (no git commit resolves), against the recorded content identity of the same repo key: the first observation of the same content identity, failing that the most recent recorded content identity covering the declared set; the two identity kinds never compare, and registration (exit 3), replay (exit 4) and every exit code are as in git mode: newly_failing (base passed, head fails), still_failing_same_output, still_failing_changed_output, still_failing_output_truncated (either side's captured output was cut at the cap, so equal digests prove nothing), fixed, not_measured, incomparable, unstable (the same identity measured twice, disagreeing: a fact about the measurement, never a cause; S28.2/S28.3); newly_failing is never emitted when the base run did not pass, and a check not measured in head is not_measured, never green; with no recorded baseline (or none covering the declared check set) it registers one and exits 3 naming `jai_faust delta` to repeat, so the short path is one invocation; exit 0 only when every declared check was measured now and passes in head, 4 on any failing or unmeasured check (a --only filter leaves the rest not_measured), on an incomparable identity, or on a replay — a replay measures nothing now, so it says replayed:true and names --remeasure; 3 when it registered the baseline (no attribution key: nothing was compared), 2 invalid manifest or a --only that matches no declared check, 5 without a grant of the resolved check set; each data.checks[] row carries the additive provenance key last (observed when measured in this invocation, declared on a replay, not_measured when excluded by --only, planned by --dry-run or otherwise unmeasured; inferred is reserved and never emitted)"},
		{Name: "check", Class: "write",
			Flags:       []string{"--ref <rev>", "--only <substr>", "--remeasure", "--json", "--dry-run"},
			Description: "the daily verb: measure the declared check set now and attribute it against the recorded base in one invocation (S27.1) — the base being the commit's baseline or, where no git commit resolves, the recorded content identity of the same repo key — composing what baseline and delta do without replacing either; with no base for this identity it measures, records the base, exits 3 and names `jai_faust check` to repeat; exit 0 only when every declared check was measured now, passed and compared against a real base, 4 on any failing, unmeasured, truncated, incomparable, unstable or replayed check (a replay says nothing was measured now and names --remeasure), 3 when it registered the base, 2 invalid manifest or a --only that matches no declared check, 5 without a grant of the resolved check set (checks/declared); the exit-4 message separates how many declared checks failed from how many could not be measured, naming both counts (S28.4); retryable is false on a measured failure and true on the exit-3 registration (S28.5/S28.6); --dry-run comes before the replay, prints each check and executes nothing; text is one line per check (name: verdict), with the sample count when it is greater than one; every data.checks[] row carries samples (S28.2, observations of this identity) and the attribution vocabulary, in which two disagreeing observations of one identity are `unstable`, never newly_failing or fixed (S28.3); data.base says recorded-now, replayed or compared-against; data.contract_generation rides last in data: the contract-generation identifier schema --json serves for the same binary (computed, never hand-maintained), carried on every envelope that carries data (the data-null failure envelopes stay byte-identical); each data.checks[] row carries the additive provenance key last (observed when measured in this invocation, declared on a replay, not_measured when excluded by --only, planned by --dry-run or otherwise unmeasured; inferred is reserved and never emitted)"},
		{Name: "guard", Class: "read",
			Flags:       []string{"--stage pre-commit|pre-push|pre-tool", "--stdin", "--paths", "--hook git|ci", "--batch", "--json", "--suite [path]"},
			Description: "advisory boundary check (deny_paths, deny_commands by normalized token prefix); same input, same verdict; --stage pre-tool reads one command line from stdin and serves a deterministic verdict judging both boundary sides: deny_commands by token-prefix and deny_paths against the lexical path tokens the line names (tokens are scanned quote-aware: a quoted run is one token so whitespace inside quotes does not split a path, a token starting with - is not a path, the token's quoted runs are unquoted run by run so adjacent quoted runs join (\"secrets/key\"\"pem\" is secrets/key.pem), whitespace inside quotes is preserved verbatim and never collapsed, a leading ./ is stripped, a leading ~/ is expanded through the user's home directory and judged as an absolute path, a quoted token containing whitespace is judged both whole and as its inner pieces, `..` and `.` components collapse lexically, and tokens are judged as the paths they resolve to (symlink aliases included), absolute tokens are judged only inside the repo root); the verdict is a function of the repository's own manifest AND a code-hardcoded always-blocked tier that no manifest, grant or flag lifts (a tier command denies with rule `always_blocked` before the boundaries are consulted, so a manifest that allows it changes nothing): --manifest naming a different manifest than the one discovered from the working directory is exit 1 usage, pointing it at the same discovered file stays allowed; a command line the reader cannot read (over the 1 MiB limit or a read error) fails closed with decision deny and exit 5 under error code guard_unreadable_input — unknown never looks clean; the verdict declares its limits in data.limits (lexical gate, not a sandbox and not a shell parser: wrapper prefixes are unwrapped one level, chaining with &&, ||, ; and | is split strictest-wins, redirection targets are classified as writes, and $VAR and command substitution are refused fail-closed with a named unjudgeable_* rule) and carries data.decision allow|deny with violations naming the exact manifest boundary field; exit 5 deny, 0 allow, no new exit code and no flag-based escape — jai_faust never wraps, spawns or kills the process, the harness decides; --batch turns pre-tool into a JSONL batch surface (requires --stage pre-tool and --json, exit 1 usage otherwise): one JSON string per stdin line — the command line to judge — and one faust/v1 envelope per input line on stdout, byte-identical to the verdict the single-line surface serves for that line (same rule, reason and data.next fields); the aggregated exit is 5 when any line denies — a malformed line (not a JSON string, empty, or over the reader limit) fails closed with guard_unreadable_input — and 0 otherwise, while usage and config errors (1/2/3) are served before stdin is read; it spawns nothing and writes nothing (invariant 9); --hook git|ci prints a deterministic integration script wiring jai_faust guard into a git pre-commit hook or a CI pre-job (pure read: no spawn, no network, no write; text mode emits the script as the entire stdout, --json wraps it in data.hook/kind/body; exit 0 ok, 1 usage on an unknown kind, 2 config_invalid, 3 not_found); --suite --json carries the additive data.contract_generation key as the last key of data — the contract-generation identifier schema --json serves for the same binary (computed, never hand-maintained), with the data-null failure envelopes byte-identical; the verdict object carries the additive data.provenance key last (declared) on the pre-tool verdict and the advisory success verdict, each guard --suite case row carries data.cases[].provenance last (declared), and inferred is reserved and never emitted"},
		{Name: "diff check", Class: "read",
			Flags:       []string{"--json"},
			Description: "judge the working-tree diff against the contract: reads the tracked modifications (git diff --name-only) and the untracked paths (git ls-files --others --exclude-standard), never executing repository code, and reports every changed path that falls in deny_paths, in a boundaries.deny_classes class (expanded to its documented globs; git_hooks additionally resolves a configured core.hooksPath), in boundaries.protected_paths (protected/generated paths), or that introduces or modifies a lifecycle script key (preinstall, install, postinstall, prepare, prepublish) in a changed package.json/deno.json read statically against HEAD; every violation carries the rule/reason pair and the exact manifest field; exit 0 clean, 1 usage, 2 invalid manifest, 3 not found (not a git repository), 5 when blocked paths are found; read-only, idempotent: two invocations against the same tree are byte-identical"},
		{Name: "receipt verify", Class: "read",
			Flags:       []string{"--json"},
			Description: "validate a committed work-unit receipt (default faust-receipt.json at the repository root, overridable by path) against the receipt contract: strict JSON (unknown fields are errors), schema faust/receipt/v1, required schema/task/proof, proof entries {command, status: passed|failed|skipped, note?}; cross-checks what the manifest can: every proof entry whose command jai_faust.yml declares (a key of commands) must record passed; never executes anything recorded in the receipt (invariant 9: reads never execute) and writes nothing; exit 0 verified, 1 usage, 2 invalid receipt or config, 3 not found; idempotent: two invocations are byte-identical; each data.proof[] row carries the additive provenance key last (declared: a recorded proof entry; inferred is reserved and never emitted)"},
		{Name: "suite plan", Class: "read",
			Flags:       []string{"--json", "--lock <path>"},
			Description: "deterministic diff of declared vs locked capabilities: every declared capability gets an id (<type>/<name>) and a fingerprint (sha256 of its canonical document); a missing lockfile makes every capability an add; read-only, no spawn, no network (invariant 9); text output prints only actionable entries (+/!/-), JSON carries the full diff sorted by id"},
		{Name: "suite apply", Class: "write",
			Flags:       []string{"--yes", "--json", "--dry-run"},
			Description: "record the locked resolutions locally in the state dir (no execution, no grant): refuses with exit 2 when faust.lock is missing or drifted until jai_faust suite lock; without --yes (and without --dry-run) exits 1 (usage); an already-applied plan writes nothing (changed:false, exit 0)"},
		{Name: "suite check", Class: "read",
			Flags:       []string{"--json", "--lock <path>", "--require-grants"},
			Description: "verify faust.lock matches the manifest: exit 0 when every declared capability is locked and matches, exit 2 with code lock_drift naming each drifted capability and its changed fields, exit 2 when the lockfile is missing or malformed; with --require-grants also checks grants; missing grant exits 5, drift exits 2 grant_drift; read-only"},
		{Name: "suite lock", Class: "write",
			Flags:       []string{"--update", "--json", "--dry-run"},
			Description: "regenerate faust.lock (sorted by capability id, fingerprinted, no timestamps): byte-identical from unchanged inputs, changed:false and no write when already up to date; atomic temp+fsync+validate+rename; exit 2 on an invalid manifest; --update is the same pure regeneration. JSON output includes granted/missing capability counts."},
		{Name: "migrate check", Class: "read",
			Flags:       []string{"--json"},
			Description: "re-resolve the manifest's capabilities and compare them against grants.yml, faust.lock and the pending proposals: exit 0 clean, exit 2 with additive grant_drift/lock_drift violations naming the old→new fingerprint and the changed fields (the registry already serves both codes; no new code); a stale pending proposal is reported as grant_drift and never rewritten — it pins the request the agent made and fails closed at disposition; read-only, no spawn, no write (invariant 9); idempotent: a second run against the same state is byte-identical with the same exit code"},
		{Name: "migrate plan", Class: "read",
			Flags:       []string{"--json"},
			Description: "the migrate check computation plus the exact old→new re-key mapping and the writes apply would perform (dry-run semantics): exit 0 clean, exit 2 on drift; read-only, no spawn, no write; idempotent: a second run against the same state is byte-identical with the same exit code"},
		{Name: "migrate apply", Class: "write",
			Flags:       []string{"--confirm", "--json", "--dry-run"},
			Description: "re-key grants across a canonicalization change — the sole exception to 'never writes grants implicitly' (SPEC §5), an explicit human authorization act equivalent to grant --allow --confirm: requires --confirm (or --dry-run to preview, which writes nothing and makes no backup); grants re-keyed preserving granted_at/expires_at/granted_by, faust.lock regenerated via suite lock, atomic 0600 writes with a grants.yml.bak backup in the same dir; key collisions (two old keys → same new key) fail closed exit 2, never overwrite; grants are machine-wide: only entries of this repo root are re-keyed; it never grants a new capability, so exit 5 is unreachable; idempotent: a second apply after a successful apply is a converged no-op (changed:false, exit 0, byte-identical state — no grants change, no backup rewrite, lock up to date)"},
		{Name: "grant", Class: "write",
			Flags:       []string{"--list", "--allow <cap>", "--revoke <cap>", "--all", "--add", "--confirm", "--json", "--dry-run", "--propose <cap>", "--requested-by <actor>", "--context <text>", "--pending", "--from-proposal", "--expires-in <dur>", "--granted-by <actor>"},
			Description: "manage machine grants in ~/.config/jai_faust/grants.yml (0600, never committed); the repo requests, the machine grants; --propose records a request (--requested-by, --context) and grants nothing; --pending lists requests; the owner uses --allow <cap> --from-proposal to consume a proposal, with optional --expires-in and --granted-by; granting an already-granted capability is a no-op; drift fail-closed; exit 0 success, 1 usage, 2 invalid configuration or wrong mode, 3 not found (including a missing proposal), 5 not granted"},
		{Name: "launch", Class: "write",
			Flags:       []string{"--json", "--dry-run", "--task <s>"},
			Description: "spawn a declared agent (tooling.agents[].name == <name>) under its agents/<name> grant: assembles the provisioning document — the declared tools allowlist, the declared context.docs paths and the launch-time prompt selection (every when: always prompt, plus the when: task_match prompts whose lowercase-substring triggers match --task <s>; when: check_failed prompts are never selected) — and spawns the declared cmd via sh -c (invariant 11) in the declared cwd with the whitelisted env; the provisioning document is written into the machine state dir only and its path is handed to the child through FAUST_PROVISIONING; jai_faust never writes another harness's configuration file; grant check before spawn: an absent, stale or expired grant exits 5 with no spawn, no pidfile, no state-dir document and no runnable grant text in next (fail-closed); a launch whose recorded pidfile and command fingerprint match the declaration is an idempotent no-op with exit 0 (the up precedent); a changed declaration changes the agents/<name> fingerprint and is refused until re-granted; 2 for an invalid config (an invalid manifest, an agent name the manifest does not declare, an agent that declares no cmd), 4 for a spawn failure; --dry-run renders the provisioning document with no spawn, no state-dir write and no network call, exit 0, and needs no grant"},
		{Name: "job", Class: "write",
			Flags:       []string{"--json", "--dry-run"},
			Description: "run a declared job (jobs[].id == <id>) under its jobs/<id> grant: runs the declared cmd verbatim via sh -c (invariant 11) in the declared cwd with the whitelisted env; the job's depends_on closure runs first, in dependency order, on demand — no resident scheduler and no background process, jai_faust job is the only trigger; grant check before any side effect: an absent, stale or expired grant — for the requested job or for any job in its dependency closure — exits 5 with no spawn, no pidfile, no state-dir write and no runnable grant text in next (fail-closed); a run whose recorded pidfile and command fingerprint match the declaration is an idempotent no-op with exit 0 (the up/launch precedent); a changed declaration changes the jobs/<id> fingerprint and is refused until re-granted; 2 for an invalid config (an invalid manifest, a job id the manifest does not declare), 4 for a spawn failure; --dry-run renders the job commands with no spawn, no state-dir write and no network call, exit 0, and needs no grant"},
		{Name: "memory put", Class: "write",
			Flags:       []string{"--json", "--dry-run"},
			Description: "write one memory record under the memory/<backend> grant (the execution half of the declared memory surface, §10.15): put <key> <value> stores the record through the declared file backend — the store root is the declared endpoint when present, else <state dir>/memory/ — atomically (temp+validate+rename, invariant 3) and idempotently (an identical put writes nothing: changed:false, exit 0); ttl_seconds rides as advisory data stored with the record, never a reaper (no daemon, invariant 11); no memory surface is exit 2 (config: no memory backend declared), backend none is a documented no-op (exit 0, no I/O), an unimplemented backend is exit 2 (a config error, never a silent success); the memory/<backend> grant is checked before any storage I/O — an absent grant exits 5 with no file created; --dry-run performs no write and needs no grant"},
		{Name: "memory get", Class: "read",
			Flags:       []string{"--json", "--dry-run"},
			Description: "read one memory record under the memory/<backend> grant: get <key> serves the record (key, value, backend, and the advisory ttl_seconds when declared) as one faust/v1 envelope with --json; a missing key is exit 3; backend none is a documented no-op (exit 0, no I/O); an absent grant exits 5 with no read of the store"},
		{Name: "memory list", Class: "read",
			Flags:       []string{"--json", "--dry-run"},
			Description: "list the memory store keys under the memory/<backend> grant: list serves keys (sorted) + count as one faust/v1 envelope with --json; an empty store is exit 0 with an empty array, never null; backend none is a documented no-op (exit 0, no I/O); an absent grant exits 5 with no read of the store"},
		{Name: "acp connect", Class: "write",
			Flags:       []string{"--json", "--dry-run", "--request <file>", "--timeout <s>"},
			Description: "perform one bounded JSON-RPC 2.0 exchange against the declared acp endpoint under the acp/<endpoint-hash> grant (the execution half of the acp surface, §10.16): without --request a minimal ACP v1 initialize announcing protocolVersion 1 is sent; --request <file> supplies the {method, params?, id?} payload; the response is wrapped into a faust/v1 envelope (--json) or a compact summary (text); no acp surface or enabled: false is exit 2 (config), an absent grant is exit 5 with no request sent and no child started (the grant gate runs before any network call and any spawn); an unreachable endpoint, a timeout or a protocol error is exit 4 with the named error code (acp_unreachable, acp_timeout, acp_protocol_error, acp_rpc_error); --timeout <s> bounds the exchange (default 10); --dry-run sends nothing, spawns nothing and needs no grant; the endpoint is an http(s) URL (one POST, no child process) or a canonical stdio:// endpoint whose command is an ABSOLUTE path (stdio:///<command>?arg=<a>&arg=<b>) — a bare-name authority form (stdio://<command>) is refused exit 2 (no PATH resolution at exec); acp.env_policy (inherit default | minimal = the child receives ONLY PATH and HOME) pins the child's environment inheritance: minimal is the only value that rides in the acp/<endpoint-hash> capability fingerprint (an explicit inherit is equivalent to an absent member), and env_policy on an http(s) endpoint is refused exit 2; the stdio transport spawns the child for the single exchange and reaps it before returning, so nothing stays resident"},
		{Name: "mcp", Class: "read",
			Flags:       []string{"--list", "--serve", "--json"},
			Description: "list or serve capabilities over MCP (stdio transport); --list is read-only; --serve is a long-lived resident process bounded by invocation; exposes exactly the granted MCP capabilities as tools; when at least one skills capability is granted, --serve also declares the MCP Skills extension io.modelcontextprotocol/skills, serves skills/list (granted only: uri skill://<repo-relative path>, name from the document's YAML frontmatter with the path-derived name as fallback, additive description when the frontmatter carries one, malformed frontmatter an MCP error naming the skill, size, sha256 = the capability's content digest) and skills/get (granted only; the content is read at get and verified against the granted digest — drift, revocation, expiry or an unknown uri is an MCP error naming the skill, withholding the content and reading nothing), and registers one MCP resource per granted skill (skill://<repo-relative path>, name, size, text/markdown; registration stats only, never reads) whose resources/read applies the same digest verification; with no granted skill no extension is declared, no skills method registered and no resource registered; mcp tool behaviour and every exit code unchanged; ungranted → exit 5 (fail-closed)"},
		{Name: "audit show", Class: "read",
			Flags:       []string{"--json"},
			Description: "read the machine audit log (§8.7) from the state dir and verify its additive hash chain (§10.17): the payload carries the events (the pre-tool verdicts and the execution events — the existing wire structs, decoded per line) plus the chain result (valid, verified count, broken_at — the 1-based event number of the first broken link, null when the chain holds), with the rotated generations included in chain order (the chain continues across generations by design); --json serves exactly one faust/v1 document, text mode one line per event (timestamp, kind, verdict, capability or fingerprint summary — never raw command text, the log stores hashes by design) plus a chain summary line; read-only: writes nothing, spawns nothing, no network (invariant 9), and never creates the state dir; exit 0 whenever the log was read — chain valid OR broken, the broken state is reported in the data, it is not a verdict; 1 usage; 4 read/IO failure (unreadable state dir); a missing log is the normal fresh case: exit 0, zero events, chain valid; byte-identical on repeat"},
	}
}

func globalFlags() []GlobalFlag {
	return []GlobalFlag{
		{Flag: "--json", AppliesTo: "all commands", Description: "stdout becomes exactly one faust/v1 JSON envelope; no banner, no color, nothing else on stdout; logs go to stderr"},
		{Flag: "--dry-run", AppliesTo: "all commands", Description: "no state change; print the effect that would apply; a documented no-op on read-only commands"},
		{Flag: "--manifest <path>", AppliesTo: "all", Description: "manifest location (default ./jai_faust.yml)"},
		{Flag: "--index <path>", AppliesTo: "read commands; scan writes the index there", Description: "index location"},
		{Flag: "--config <path>", AppliesTo: "all", Description: "machine config location"},
		{Flag: "--state <path>", AppliesTo: "runtime commands", Description: "state directory"},
		{Flag: "--no-color", AppliesTo: "all", Description: "disable ANSI; implied by --json and by a non-TTY stdout"},
		{Flag: "-q, --quiet", AppliesTo: "all", Description: "suppress human progress on stderr"},
		{Flag: "-v, --verbose", AppliesTo: "all", Description: "extra diagnostics on stderr; never on stdout"},
		{Flag: "--version, --help", AppliesTo: "all", Description: "print and exit 0"},
	}
}

func exitCodes() []ExitCode {
	return []ExitCode{
		{Code: 0, Name: "ok", Meaning: "Success, including a converged no-op."},
		{Code: 1, Name: "usage", Meaning: "Bad invocation: unknown command or flag, missing required argument, conflicting flags."},
		{Code: 2, Name: "config_invalid", Meaning: "Manifest, machine config, index or lockfile is invalid or drifted."},
		{Code: 3, Name: "not_found", Meaning: "The addressed object does not exist."},
		{Code: 4, Name: "external_failure", Meaning: "A tool jai_faust invoked failed or timed out: sh, a child service, a probe target."},
		{Code: 5, Name: "capability_not_granted", Meaning: "The operation requires a capability the machine has not granted."},
	}
}

// ExitCodes returns the SPEC §4.4 exit-code registry. Exported so the other
// surfaces that serve the fixed 0-5 vocabulary (plan's orientation envelope,
// faust-orientation S1) read the one registry instead of restating it.
func ExitCodes() []ExitCode { return exitCodes() }

func envelopeCodes() map[string]string {
	return map[string]string{
		"usage":                  "Bad invocation; exit 1. Never retryable.",
		"config_invalid":         "Manifest, machine config, index or lockfile is invalid or drifted; exit 2. Never retryable.",
		"not_found":              "The addressed object does not exist; exit 3.",
		"external_failure":       "An invoked tool failed or timed out; exit 4. Retryable only while the failure is transient.",
		"capability_not_granted": "The operation requires a capability the machine has not granted; exit 5. Never retryable without a grant.",
		"guard_suite_mismatch":   "A case of the committed guard policy suite (faust-guard-suite.json) disagreed with its expectation (T9): `jai_faust guard --suite` exits 4 and the message names the count of disagreeing cases — a failing check, not a config error. Never retryable; fix the rule that changed or the expectation the case documented.",
		"grant_expired":          "A grant exists but its expires_at is in the past (T8/S7): exit 5, naming the capability and the expiry. Expiry is a static check at consumption time — no daemon, no reaper. Never retryable; a human must re-grant.",
		"diff_violations":        "A changed path in the working-tree diff matched deny_paths, a boundaries.deny_classes class, a boundaries.protected_paths entry, or introduced/modified a lifecycle script key in a changed package.json/deno.json: `jai_faust diff check` exits 5 with every violation row carrying the rule/reason pair and the exact manifest field. Advisory only; the real boundary is the grant (L9, invariant 6).",
		"acp_unreachable":        "The declared acp endpoint could not be reached (connection refused, DNS failure, a stdio connector command that could not be spawned, a connector that exited without answering, or any other transport error before a response): `jai_faust acp connect` exits 4. Retryable only while the failure is transient.",
		"acp_timeout":            "The bounded acp exchange exceeded its context timeout (--timeout <s>, default 10): `jai_faust acp connect` exits 4; a stdio connector child is killed with its process group and reaped, so nothing stays resident. Retryable only while the failure is transient.",
		"acp_protocol_error":     "The acp endpoint answered something that is not a JSON-RPC 2.0 response (a non-JSON body or line, a wrong jsonrpc version, neither result nor error, or a body over the 1 MiB bound): `jai_faust acp connect` exits 4. Never retryable as-is.",
		"acp_rpc_error":          "The acp endpoint answered a well-formed JSON-RPC error response: `jai_faust acp connect` exits 4, the message names the RPC error code and message, and error.details.rpc_code carries the code. Never retryable as-is.",
		"internal":               "An unexpected jai_faust defect; report it.",
	}
}

// violationCodes is the stable registry of codes jai_faust validate reports
// (SPEC §3.5 codes as implemented, plus the decode and §3.4 whitelist
// additions). The index-level uniqueness codes name_not_unique and
// short_not_unique are emitted by validate/ls when the machine index exists
// and skipped when it does not (invariant 10); short_changed is emitted by
// `jai_faust edit --force` when the manifest's short differs from the value the
// index records for this repo root (invariant 12: the rename is reported,
// never silent, and marks existing grants stale).
func violationCodes() map[string]string {
	return map[string]string{
		"decode_error":             "Manifest YAML syntax or type error at decode time. Unknown-field rejections are not decode errors: they are reported as unknown_field, and a manifest failure carrying them also carries the additive schema-skew hint pointing at `jai_faust schema --json` (S1).",
		"unknown_field":            "Strict decode rejects an unknown key at every level (§3.5): a typo must not silently drop a boundary. A manifest failure carrying this code also carries the additive schema-skew hint: the manifest may declare fields this binary does not know because this binary may be older than the manifest, and `jai_faust schema --json` names the contract generation this binary serves (contract_generation) — the skew cause, named distinctly from a wrong manifest (S1).",
		"unsupported_version":      "version is not 1 (§3.5).",
		"symlinked_manifest":       "jai_faust.yml is a symlink; the manifest must be a regular file inside the repo (§3.5).",
		"config_invalid":           "Machine config (~/.config/jai_faust/config.yml) is unreadable or malformed.",
		"missing_field":            "A required field is absent.",
		"invalid_name":             "name does not match ^[a-z0-9][a-z0-9._-]{1,62}$.",
		"invalid_short":            "short does not match ^[a-z0-9][a-z0-9-]{0,15}$.",
		"invalid_purpose":          "purpose is not 1-1000 characters.",
		"env_var_invalid":          "${VAR} is malformed or outside the machine whitelist env_allowed (SPEC §3.4): only ${NAME}, no $NAME, no defaults, no substitution.",
		"path_missing":             "path does not exist after interpolation (§3.5).",
		"path_not_dir":             "path exists but is not a directory (§3.5).",
		"path_not_repo_root":       "path does not contain .git, go.mod, or the manifest (§3.5).",
		"invalid_command_key":      "commands key is not build/test/lint/run and does not start with x-.",
		"invalid_enum":             "An enum field (stdin_mode, readiness stream, harness stage kind/gate/stage/when) holds a value outside its enumeration.",
		"invalid_max_output_bytes": "max_output_bytes is below the 1024 minimum.",
		"invalid_port":             "readiness port is outside 1-65535.",
		"service_name_dup":         "Two services share a name (§3.5).",
		"readiness_missing":        "A service declares none of port, http, log (§3.5).",
		"readiness_ambiguous":      "A service declares more than one readiness probe (§3.5): exactly one.",
		"mcp_name_dup":             "Two MCP servers share a name (§3.5).",
		"mcp_transport_fields":     "stdio without command, http without url, or url on a stdio entry (§3.5).",
		"mcp_tool_name_dup":        "Two declared tool identity entries under the same tooling.mcp[] server share a name (S3): a tool is identified by <capability id>/<name>, so the name is unique within its server. Reported at decode time, exit 2.",
		"deny_path_absolute":       "A deny_paths entry is absolute; boundary globs are repo-relative by construction (§3.5).",
		"deny_path_escape":         "A deny_paths entry contains .. or resolves outside the repo root (§3.5).",
		"unknown_class":            "boundaries.deny_classes holds an id outside the documented boundary class set (git_hooks, ci_workflows, lifecycle_scripts, shell_startup, agent_config): the class table lives in code and a manifest can use a class, never invent one; reported at decode time, so validate exits 2 (T5). context.tasks[].rules entries are judged against the same documented set with the same error (S3 of faust-agent-contract-ergonomics).",
		"deny_overflow":            "A token appears in both permissions.allow and permissions.deny (§3.5).",
		"containment_violation":    "A skills/subagents/context.docs/procedures path is absolute, escapes the repo, resolves outside via symlink, or does not exist (§3.5).",
		"guard_violations":         "A command line or file path matched a boundary deny rule (deny_commands token-prefix, deny_paths glob) or the code-hardcoded always-blocked tier (rule `always_blocked`, which no manifest or grant lifts). Advisory only; the real boundary is the grant (L9, invariant 6). `guard --stage pre-tool` serves a structured pre-execution verdict for one command line (data.decision allow|deny, data.stage pre-tool, violations carrying the exact manifest boundary field, data.limits declaring the lexical limits); exit 5 deny, 0 allow, no flag-based escape.",
		"guard_unreadable_input":   "A `guard --stage pre-tool` command line could not be read (over the documented 1 MiB scanner limit, or a read error): the verdict fails closed with data.decision deny and exit 5 — unknown input never looks clean.",
		"invalid_link_url":         "A context link url is not http://, https:// or file://.",
		"name_not_unique":          "name collides with another manifest in the index at a different repo root (§3.5); emitted by validate/ls when the index exists.",
		"short_not_unique":         "short collides with another manifest in the index; short addresses a workspace globally (§3.5); emitted by validate/ls when the index exists.",
		"short_changed":            "short differs from the value the index records for this repo root; jai_faust edit --force accepts the rename, reports short_changed and marks existing grants stale — never silently retargeted (invariant 12, §3.5); emitted by edit, not by validate.",
		"lock_drift":               "a declared capability differs from its faust.lock entry (missing, changed fingerprint or no longer declared): suite check and suite apply exit 2 until jai_faust suite lock regenerates the lockfile (§5.3). The changed document fields are named in the violation message.",
		"grant_drift":              "a capability's grant fingerprint differs from its current fingerprint (manifest changed since grant): suite check --require-grants exits 2 until the human re-grants; up/mcp --serve exit 5 (fail-closed, invariant 7, v4 criterion 3).",
		// T43/S11 (W4): registry_signature verification codes (fail-closed at parse time).
		"registry_signature_invalid":  "registry_signature is present but does not match the form sha256:<64 lowercase hex> (T43/S11).",
		"registry_signature_mismatch": "registry_signature is well-formed but does not match the manifest content (T43/S11): the SHA-256 of the canonical form differs from the declared value.",
		// T44/S11: check_input output-liveness gate (improvement 5 from L26).
		"check_input_timeout": "A service with check_input:true produced no output on stdout or stderr within the readiness window (T44/S11): the service did not ACT. Exit 4 external_failure, retryable.",
		// T2 (agent-toolbox): work-unit receipt contract.
		"receipt_invalid":  "A committed work-unit receipt fails the receipt contract (unknown field, missing required field, unsupported schema version, or a proof entry outside passed|failed|skipped): `jai_faust receipt verify` exits 2 with the issue as a violation row.",
		"proof_not_passed": "A receipt proof entry for a command jai_faust.yml declares (a key of commands) records status failed or skipped: the receipt does not verify and `jai_faust receipt verify` exits 2 until every declared command the receipt proves records passed.",
		// T6 (agent-toolbox): task-routed context (context.tasks).
		"unknown_section":       "A context.tasks sections entry is not a declared contract section (commands, commands.<key>, services, boundaries, tooling, tools, context, environment): the vocabulary lives in code and a manifest can use a section, never invent one; reported at decode time, so validate exits 2 (T6).",
		"task_id_dup":           "Two context.tasks entries share an id (T6): route ids address routes, so they must be unique.",
		"invalid_budget_tokens": "A context.tasks budget_tokens is below the documented floor of 100 (T6): a budget so small every slice truncates to noise is refused.",
		// T7 (agent-toolbox): declarative tools allowlist and handoff obligations.
		"tool_name_dup":  "Two tools.allowed entries share a name (T7): a sanctioned tool is named once, so the allowlist stays a list of facts, not a merge of duplicates.",
		"agent_name_dup": "Two tooling.agents entries share a name (S1 of faust-agent-contract-ergonomics): an agent is declared once, so the section stays a list of facts, not a merge of duplicates. Reported at decode time, exit 2.",
		// S1 of faust-external-review-consolidation: the Faust Agent Spec
		// inheritance codes, fail-closed at decode time (exit 2), reusing the
		// composition cycle conventions.
		"agent_inherit_unknown": "A tooling.agents[].inherits entry names an agent no tooling.agents entry declares (Faust Agent Spec): inheritance addresses declared agents, like jobs[].depends_on. Reported at decode time, exit 2.",
		"agent_inherit_cycle":   "A tooling.agents[].inherits chain contains a cycle (Faust Agent Spec): the inheritance graph must be acyclic, like the job dependency graph. Reported at decode time, exit 2.",
		"agent_inherit_depth":   "A tooling.agents[].inherits chain exceeds the depth limit of 8 (Faust Agent Spec, consistent with the composition depth limit): the chain itself is depth 1, so a chain of exactly 8 agents resolves clean and the next link fails. Reported at decode time, exit 2.",
		// faust-profiles T1 (odd/tasks/faust-profiles.md, S2/S3/S6): the
		// profiles member codes, fail-closed at decode time (exit 2).
		"profile_name_dup":        "Two profiles[] entries share a name (faust-profiles T1): a profile's name is its identity and its --profile selector, so it must be unique. Reported at decode time, exit 2.",
		"profile_inherit_unknown": "A profiles[].inherits entry names a profile no profiles[] entry declares (faust-profiles T1): inheritance addresses declared profiles, like jobs[].depends_on. Reported at decode time, exit 2.",
		"unknown_tool_cost":       "A tools.allowed cost is outside the documented enum cheap|moderate|expensive (T7): the enum lives in code and the served schema derives from it, so a manifest can use a cost, never invent one.",
		"unknown_handoff_item":    "A handoff.must_report item is outside the documented vocabulary changed_files|proof|assumptions|open_loops (T7): the vocabulary lives in code and a manifest can use an item, never invent one.",
		// v5 provisioning (W1 of odd/tasks/faust-v5-provisioning.md): the
		// prompts[] and jobs[] declaration codes, fail-closed at decode time.
		"prompt_id_dup":       "Two prompts[] entries share an id (v5 provisioning): prompt ids address prompts, so they must be unique. Reported at decode time, exit 2.",
		"invalid_prompt_when": "A prompts[].when is outside the documented enum task_match|check_failed|always (v5 provisioning): the enum lives in code and the served schema derives from it, so a manifest can use a value, never invent one. Reported at decode time, exit 2.",
		"job_id_dup":          "Two jobs[] entries share an id (v5 provisioning): job ids address jobs (the jobs/<name> capability), so they must be unique. Reported at decode time, exit 2.",
		"invalid_job_when":    "A jobs[].when is outside the documented enum task_match|check_failed|always (v5 provisioning): the same enum prompts use, optional on jobs. Reported at decode time, exit 2.",
		"job_depends_unknown": "A jobs[].depends_on entry names an id no job declares (v5 provisioning): dependencies address declared jobs. Reported at decode time, exit 2.",
		"job_dep_cycle":       "jobs[].depends_on contains a dependency cycle (v5 provisioning): the job graph must be acyclic. Reported at decode time, exit 2.",
		// harness-major T1 (odd/tasks/faust-harness-major.md, Spec S1): the
		// intelligent-trigger and auto-injectable-procedure codes, fail-closed
		// at decode time.
		"procedure_id_dup":        "Two procedures[] entries share an id (harness-major T1): procedure ids address procedures, so they must be unique. Reported at decode time, exit 2.",
		"invalid_procedure_when":  "A procedures[].when is outside the documented enum task_match|check_failed|always (harness-major T1): the same enum prompts use. Reported at decode time, exit 2.",
		"invalid_match":           "A prompts[].match or procedures[].match is outside the documented enum substring|regex|glob (harness-major T1): the enum lives in code and the served schema derives from it, so a manifest can use a value, never invent one. Reported at decode time, exit 2.",
		"invalid_trigger_pattern": "A prompts[].triggers or procedures[].triggers entry does not compile under the entry's match mode (harness-major T1): a regex that does not compile, a glob that filepath.Match rejects. Reported at decode time, exit 2.",
	}
}
