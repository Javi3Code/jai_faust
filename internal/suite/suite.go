// Package suite resolves capabilities from a manifest and diffs them against
// faust.lock (SPEC §4.3, §5.1, §7 v3). It imports manifest and atomicfs only.
//
// A capability is one declared thing the repo wants enabled: a service, an MCP
// server, a skill, a subagent, a permission token set, or the model hint, or the
// declared check set the attribution commands execute (S24). Each
// gets a stable id (<type>/<name>, SPEC §5.4) and a fingerprint: sha256 of the
// canonical JSON encoding of its document (deterministic across runs and
// machines — v3 criterion 5). T37 (grant) consumes these fingerprints; T38
// (mcp) exposes the granted ones as tools.
//
// The lockfile (faust.lock) stores version, short and the resolved
// capabilities sorted by id, each with its fingerprint and document. It has no
// timestamps: regenerating from an unchanged manifest is byte-identical
// (SPEC §4.3 lock row, invariant 5).
package suite

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Javi3Code/jai_faust/v2/internal/atomicfs"
	"github.com/Javi3Code/jai_faust/v2/internal/baseline"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// FileName is the lockfile name at the repository root (SPEC §1.3).
const FileName = "faust.lock"

// ── capability ─────────────────────────────────────────────────────────────

// Capability is one declared capability with its resolved identity.
type Capability struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Fingerprint string         `json:"fingerprint"`
	Doc         map[string]any `json:"doc"`
}

// Fingerprint hashes the canonical document: sha256 over the JSON encoding
// (map keys sorted by encoding/json), prefixed "sha256:". Deterministic across
// runs, machines and restarts.
func Fingerprint(doc map[string]any) string {
	b, err := json.Marshal(doc)
	if err != nil {
		// Doc values are JSON-serialisable by construction; unreachable.
		panic("suite: non-serialisable capability doc")
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Resolve returns every capability the manifest declares, sorted by id. The
// repo root is used to hash skill and subagent file content (§5.3: content
// changes produce new fingerprints). An unreadable file yields an empty
// content hash rather than an error: validate already gates containment, and
// the fingerprint stays deterministic either way.
func Resolve(m *manifest.Manifest, repoRoot string) []Capability {
	var caps []Capability

	add := func(id, typ, name string, doc map[string]any) {
		caps = append(caps, Capability{
			ID: id, Type: typ, Name: name,
			Fingerprint: Fingerprint(doc), Doc: doc,
		})
	}

	// services/<name>
	for _, svc := range m.Services {
		add("services/"+svc.Name, "services", svc.Name, map[string]any{
			"type":      "services",
			"name":      svc.Name,
			"cmd":       svc.Cmd,
			"cwd":       svc.Cwd,
			"env":       svc.Env,
			"readiness": readinessDoc(svc.Readiness),
			"stop":      stopDoc(svc.Stop),
		})
	}

	if t := m.Tooling; t != nil {
		// mcp/<name> (§5.4 identity fields: transport, command, args, url,
		// env_allow)
		for _, srv := range t.MCP {
			doc := map[string]any{"type": "mcp", "name": srv.Name, "transport": srv.Transport}
			if srv.Transport == "stdio" {
				doc["command"] = srv.Command
				doc["args"] = srv.Args
			} else {
				doc["url"] = srv.URL
			}
			doc["env_allow"] = srv.EnvAllow
			// S3: the canonical per-tool digest list always rides in the MCP
			// capability document (empty when none are declared). The input set
			// changed by design, so pre-S3 MCP grants are stale and fail closed.
			doc["tools"] = manifest.ToolIdentities(srv.Name, srv.Tools)
			add("mcp/"+srv.Name, "mcp", srv.Name, doc)
		}

		// skills/<path>: fingerprint covers the file content (§5.1, §5.3).
		for _, sk := range t.Skills {
			add("skills/"+sk, "skills", sk, map[string]any{
				"type":         "skills",
				"path":         sk,
				"content_hash": contentHash(repoRoot, sk),
			})
		}

		// subagents/<name>
		for _, sa := range t.Subagents {
			add("subagents/"+sa.Name, "subagents", sa.Name, map[string]any{
				"type":         "subagents",
				"name":         sa.Name,
				"path":         sa.Path,
				"description":  sa.Description,
				"content_hash": contentHash(repoRoot, sa.Path),
			})
		}

		// agents/<name> (v5 provisioning, D4; OQ4 activation): every declared
		// agent is a capability. The canonical document carries the EFFECTIVE
		// declaration — manifest.ResolveAgentSpecs applies inheritance first —
		// plus the agent-spec members (id, capabilities, references,
		// constraints) alongside the name/why/when, the sorted tools.allowed
		// names, the context.docs repo-relative paths in declaration order and
		// every declared prompt's {id, text} in declaration order — so a
		// provisioning-input OR agent-spec edit stales the grant (fail-closed
		// drift) and the fingerprint stays clone-invariant. The agent
		// fingerprint rides this capability fingerprint: there is no fifth
		// identity (OQ5). Launch and prompt resolution are W3/W4; this only
		// resolves the identity.
		resolvedAgents, _ := manifest.ResolveAgentSpecs(t.Agents)
		for _, ag := range resolvedAgents {
			add("agents/"+ag.Name, "agents", ag.Name, agentDoc(m, ag))
		}

		// permissions/allow and permissions/deny (§5.4: "permissions.allow").
		if p := t.Permissions; p != nil {
			if len(p.Allow) > 0 {
				add("permissions/allow", "permissions", "allow", map[string]any{
					"type": "permissions", "tokens": sortedCopy(p.Allow),
				})
			}
			if len(p.Deny) > 0 {
				add("permissions/deny", "permissions", "deny", map[string]any{
					"type": "permissions", "tokens": sortedCopy(p.Deny),
				})
			}
		}

		// model (§5.1 capability_type includes model).
		if mo := t.Model; mo != nil {
			add("model", "model", "model", map[string]any{
				"type": "model", "hint": mo.Hint, "reason": mo.Reason,
			})
		}
	}

	// jobs/<id> (v5 provisioning, D4): every declared job is a capability.
	// The canonical document is the job's declared {id, cmd, cwd, env,
	// depends_on, when}; jobs run on demand and never as a resident service.
	// Running a job is W3/W4; this only resolves the identity.
	for _, j := range m.Jobs {
		add("jobs/"+j.ID, "jobs", j.ID, jobDoc(j))
	}

	// checks/declared (S24, §5.1): executing the checks a manifest declares is
	// a capability, with or without any other capability in the repo. The
	// document is the resolved check set — each check's name, command, cwd,
	// env, timeout, output cap and stdin mode — so a change to any byte of the
	// set produces a new fingerprint and therefore needs a new grant.
	if checkSet := CheckSet(m, repoRoot); checkSet != nil {
		caps = append(caps, *checkSet)
	}

	// setup/validation (T78/S41): executing the declared setup validation
	// commands is a capability, derived from setup.validation_commands as it
	// already is. `jai_faust up` gates on it before any service starts.
	if setupSet := SetupSet(m); setupSet != nil {
		caps = append(caps, *setupSet)
	}

	// memory/<backend> and acp/<endpoint-hash> (the execution halves, SPEC
	// §10.15/§10.16): the declared execution surfaces are capabilities like
	// every other one — the grant gate, the grant command paths and the
	// display faces (plan, suite plan, mcp --list, session) all read the
	// identity from here, so they can never disagree (the display-gap closure
	// of E1). An unusable surface emits nothing: no memory surface, an empty
	// or `none` no-op backend, a disabled acp surface, an acp surface without
	// an endpoint, an acp surface with an endpoint neither transport can serve
	// (a non-http(s) URL, or a stdio endpoint without a runnable command) —
	// the display equals the gate's resolvability exactly: every state
	// `acp connect` refuses with exit 2 emits no capability.
	if c := MemorySet(m); c != nil {
		caps = append(caps, *c)
	}
	if c := ACPCapability(m); c != nil {
		caps = append(caps, *c)
	}

	sort.Slice(caps, func(i, j int) bool { return caps[i].ID < caps[j].ID })
	return caps
}

// CheckSet resolves the declared check set as a capability (S24), or nil when
// the manifest declares no check. The document is baseline.SetDoc over the
// declared checks, so the fingerprint covers each check's name, command, cwd,
// env, timeout, output cap and stdin mode; `grant`, `suite` and the attribution
// commands all read the identity from here instead of recomputing it.
//
// The `${VAR}` table is deliberately nil (S28.7): the document carries the
// declared forms of cwd and env, never the resolved ones, because the
// fingerprint is committed to faust.lock and must be identical on every machine.
func CheckSet(m *manifest.Manifest, repoRoot string) *Capability {
	checks := baseline.Enumerate(m, repoRoot, nil)
	if len(checks) == 0 {
		return nil
	}
	doc := baseline.SetDoc(checks)
	return &Capability{
		ID:          baseline.CheckSetID,
		Type:        baseline.CheckSetType,
		Name:        baseline.CheckSetName,
		Fingerprint: Fingerprint(doc),
		Doc:         doc,
	}
}

func contentHash(repoRoot, rel string) string {
	data, err := os.ReadFile(filepath.Join(repoRoot, rel))
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ── the setup validation command set as a capability (T78/S41) ─────────────

const (
	// SetupCapID is the capability id of the declared setup validation
	// command set (<type>/<name>, SPEC §5.1).
	SetupCapID = "setup/validation"
	// SetupCapType is the capability type.
	SetupCapType = "setup"
	// SetupCapName is the capability name.
	SetupCapName = "validation"
)

// SetupSet resolves the declared setup.validation_commands as a capability
// (S41), or nil when the manifest declares none. The document covers the
// complete declared set — every command in declaration order, each with the
// repo-root cwd in declared form — so a change to any byte of the set
// produces a new fingerprint and therefore needs a new grant (fail-closed
// drift, S44). Like CheckSet, the document carries the declared forms and
// never machine-resolved paths: the fingerprint is committed to faust.lock
// and must be identical in every clone (S28.7). The repo root is recorded as
// ${REPO_ROOT}, the whitelisted declared form (§3.4) that resolves to the
// repository root when the commands run.
func SetupSet(m *manifest.Manifest) *Capability {
	if m.Setup == nil || len(m.Setup.ValidationCommands) == 0 {
		return nil
	}
	items := make([]any, 0, len(m.Setup.ValidationCommands))
	for i, cmd := range m.Setup.ValidationCommands {
		items = append(items, map[string]any{
			"name": fmt.Sprintf("setup.validation_commands[%d]", i),
			"cmd":  cmd,
			"cwd":  "${REPO_ROOT}",
		})
	}
	doc := map[string]any{
		"type":     SetupCapType,
		"name":     SetupCapName,
		"commands": items,
	}
	return &Capability{
		ID: SetupCapID, Type: SetupCapType, Name: SetupCapName,
		Fingerprint: Fingerprint(doc), Doc: doc,
	}
}

// ── the execution halves as capabilities (E1/E2, SPEC §10.15/§10.16) ────────

// MemoryBackendNone is the documented no-op memory backend (SPEC §10.15):
// the memory surface with this backend needs no grant and performs no I/O.
// memory.BackendNone aliases this constant, so the skip rule in MemorySet and
// the memory command share one source.
const MemoryBackendNone = "none"

// MemoryCapabilityDoc builds the canonical document of the memory/<backend>
// capability: the declared forms only (backend, and endpoint/scope/ttl_seconds
// when declared), so a change to any declared member produces a new
// fingerprint and therefore needs a new grant (fail-closed drift, the
// agents/<name> rule). internal/memory.Capability delegates here so the gate,
// the grant paths and suite.Resolve share one builder.
func MemoryCapabilityDoc(mem *manifest.Memory) map[string]any {
	doc := map[string]any{"type": "memory", "name": mem.Backend}
	if mem.Endpoint != "" {
		doc["endpoint"] = mem.Endpoint
	}
	if mem.Scope != "" {
		doc["scope"] = mem.Scope
	}
	if mem.TTLSeconds != nil {
		doc["ttl_seconds"] = *mem.TTLSeconds
	}
	return doc
}

// MemorySet resolves the declared memory surface as a capability (SPEC
// §10.15), or nil when the surface is absent, the backend is empty, or the
// backend is the documented no-op "none" (which needs no grant and performs
// no I/O). The type is "memory" — the same type internal/memory.CapType
// carries.
func MemorySet(m *manifest.Manifest) *Capability {
	if m == nil || m.Memory == nil {
		return nil
	}
	if m.Memory.Backend == "" || m.Memory.Backend == MemoryBackendNone {
		return nil
	}
	doc := MemoryCapabilityDoc(m.Memory)
	return &Capability{
		ID:          "memory/" + m.Memory.Backend,
		Type:        "memory",
		Name:        m.Memory.Backend,
		Fingerprint: Fingerprint(doc),
		Doc:         doc,
	}
}

// EndpointHash is the capability name of the acp surface: the first 16 hex
// chars of the sha256 of the declared endpoint. The id is stable for a given
// endpoint and carries no URL structure; the full declared surface rides in
// the canonical document and its fingerprint. internal/acp.EndpointHash
// aliases this function so the gate, the grant paths and suite.Resolve share
// one source.
func EndpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])[:16]
}

// ACPDocument builds the canonical document of the acp/<endpoint-hash>
// capability (SPEC §10.16): the declared forms only — the endpoint-hash name,
// and endpoint/protocol/capabilities when declared — so a change to any
// declared member produces a new fingerprint and therefore needs a new grant
// (fail-closed drift). env_policy rides the document only when it is the
// non-default policy on a stdio endpoint: an absent member AND an explicit
// `env_policy: inherit` both leave the document byte-identical to before the
// member existed (the preservation floor covers the explicit equivalent —
// only `minimal` changes the document), and an http(s) endpoint never
// fingerprints it at all (`acp connect` refuses env_policy on http with
// exit 2, "env_policy applies to stdio connectors only", so the member is
// never silently ignored into a fingerprint the HTTP transport cannot act
// on). internal/acp.Capability delegates here so the gate, the grant paths
// and suite.Resolve share one builder.
func ACPDocument(a *manifest.ACP) map[string]any {
	doc := map[string]any{"type": "acp", "name": EndpointHash(a.Endpoint)}
	if a.Endpoint != "" {
		doc["endpoint"] = a.Endpoint
	}
	if a.Protocol != "" {
		doc["protocol"] = a.Protocol
	}
	if len(a.Capabilities) > 0 {
		doc["capabilities"] = a.Capabilities
	}
	if a.EnvPolicy == manifest.ACPEnvPolicyMinimal && acpEndpointStdio(a.Endpoint) {
		doc["env_policy"] = a.EnvPolicy
	}
	return doc
}

// ACPCapability resolves the declared acp surface as a capability (SPEC
// §10.16), or nil when the surface is absent, disabled (enabled: false),
// declares no endpoint, or declares an endpoint the v1 transports cannot
// serve — neither a valid http(s) URL nor a stdio endpoint declaring an
// absolute command path. Those are the states `jai_faust acp connect` refuses
// with exit 2 before the grant gate, so no capability exists for them and the
// display faces never show a surface the gate would refuse.
func ACPCapability(m *manifest.Manifest) *Capability {
	if m == nil || m.ACP == nil {
		return nil
	}
	if m.ACP.Enabled != nil && !*m.ACP.Enabled {
		return nil
	}
	if !acpEndpointHTTP(m.ACP.Endpoint) && !acpEndpointStdio(m.ACP.Endpoint) {
		return nil
	}
	doc := ACPDocument(m.ACP)
	return &Capability{
		ID:          "acp/" + EndpointHash(m.ACP.Endpoint),
		Type:        "acp",
		Name:        EndpointHash(m.ACP.Endpoint),
		Fingerprint: Fingerprint(doc),
		Doc:         doc,
	}
}

// acpEndpointHTTP reports whether the declared acp endpoint is one the HTTP
// transport can serve: an http:// or https:// URL with a host (an empty
// endpoint fails the same check). It restates the rule the gate enforces in
// internal/cli/acp_cmd.go — the v1 transports are HTTP and stdio — because
// suite cannot import internal/acp (it imports suite); the two checks must
// never diverge, so the display equals the gate's resolvability exactly.
func acpEndpointHTTP(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// ACPStdioTarget parses the canonical stdio endpoint form (SPEC §10.16): the
// `stdio` scheme whose path is the command, an ABSOLUTE path, e.g.
// `stdio:///usr/bin/connector`, with the arguments carried as repeated
// percent-encoded `arg` query members in declaration order. The command MUST
// be an absolute path (the 2026-12-22 identity decision): the
// authority/bare-name form (`stdio://sh`, `stdio://sh?arg=-c`) resolves the
// command through PATH at exec time and is refused fail-closed — no PATH
// resolution, ever. It is the one parser the gate (internal/cli), the
// transport (internal/acp) and this resolver share, so a stdio endpoint is
// resolvable iff it declares an absolute command path, and the same endpoint
// always yields the same argv.
//
// It reports ok=false — the refused state, fail-closed, never guessed — for
// any endpoint that is not a `stdio://` URL, for a stdio URL that declares no
// command (the bare `stdio://` form), for a stdio URL whose command is not an
// absolute path (the bare-name authority form), and for a malformed stdio URL:
// both an authority and a path (ambiguous), userinfo, a fragment, an unknown
// query member (a typo in `arg` must never silently drop arguments), an
// undecodable query, or an empty / value-less `arg` member — the same typo
// the unknown-member rule guards, since an empty argument is never a runnable
// argument. The command is spawned as argv directly — no shell — and the
// endpoint string rides verbatim in the capability document, so the
// fingerprint covers the command and every argument.
func ACPStdioTarget(endpoint string) (name string, args []string, ok bool) {
	name, args, refusal := parseACPStdio(endpoint)
	return name, args, refusal == ""
}

// ACPStdioRefusal classifies WHY a stdio endpoint is refused, so the CLI can
// serve the distinct diagnostics (SPEC §10.16): "" when the endpoint is a
// resolvable stdio target, "no_command" for the bare `stdio://` form that
// declares no command, "relative_command" for a command that is not an
// absolute path (the bare-name authority form — no PATH resolution at exec),
// and "malformed" for every other refusal — both an authority and a path
// (ambiguous), userinfo, a fragment, an unknown query member, an undecodable
// query, or an empty / value-less `arg`. It shares ACPStdioTarget's single
// parse (parseACPStdio), so the gate, the transport, the resolver and the
// CLI's message can never diverge.
func ACPStdioRefusal(endpoint string) string {
	_, _, refusal := parseACPStdio(endpoint)
	return refusal
}

// parseACPStdio is the one stdio endpoint parse behind ACPStdioTarget and
// ACPStdioRefusal. It returns the command, its arguments and a refusal kind
// ("" when the endpoint is a resolvable stdio target, "no_command" for the
// bare `stdio://` form, "relative_command" for a command that is not an
// absolute path, "malformed" for every other refusal).
func parseACPStdio(endpoint string) (name string, args []string, refusal string) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "stdio" {
		return "", nil, "malformed"
	}
	if u.User != nil || u.Fragment != "" {
		return "", nil, "malformed"
	}
	switch {
	case u.Host != "" && u.Path != "":
		return "", nil, "malformed" // ambiguous: authority AND path
	case u.Host != "":
		name = u.Host
	case u.Path != "":
		name = u.Path
	default:
		return "", nil, "no_command" // no command declared (bare stdio://)
	}
	// The 2026-12-22 identity decision: the command MUST be an absolute path.
	// The check applies to the resolved command from both the authority and
	// the path positions, so the bare-name authority form (stdio://sh) and any
	// other relative command are refused fail-closed — no PATH resolution at
	// exec, ever.
	if !strings.HasPrefix(name, "/") {
		return "", nil, "relative_command"
	}
	if u.RawQuery == "" {
		return name, nil, ""
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", nil, "malformed"
	}
	for k := range q {
		if k != "arg" {
			return "", nil, "malformed" // unknown query member: fail closed
		}
	}
	for _, a := range q["arg"] {
		if a == "" {
			return "", nil, "malformed" // empty or value-less arg: fail closed
		}
	}
	return name, q["arg"], ""
}

// acpEndpointStdio reports whether the declared acp endpoint is one the stdio
// transport can serve: a canonical stdio:// endpoint declaring an absolute
// command path (ACPStdioTarget ok). The stdio half of the resolvability rule
// the gate enforces in internal/cli/acp_cmd.go; the two must never diverge.
func acpEndpointStdio(endpoint string) bool {
	_, _, ok := ACPStdioTarget(endpoint)
	return ok
}

func readinessDoc(r manifest.Readiness) map[string]any {
	d := map[string]any{}
	if r.Port != nil {
		d["port"] = *r.Port
	}
	if r.HTTP != nil {
		d["http"] = map[string]any{"url": r.HTTP.URL, "expect_status": r.HTTP.ExpectStatus}
	}
	if r.Log != nil {
		d["log"] = map[string]any{"pattern": r.Log.Pattern, "stream": r.Log.Stream}
	}
	return d
}

func stopDoc(s *manifest.Stop) map[string]any {
	if s == nil {
		return map[string]any{}
	}
	d := map[string]any{}
	if s.Signal != "" {
		d["signal"] = s.Signal
	}
	if s.TimeoutS != nil {
		d["timeout_s"] = *s.TimeoutS
	}
	return d
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// agentDoc builds the canonical capability document for an agents/<name>
// capability (v5 provisioning, decision D4; spawn declaration extended by
// W1b; agent-spec members and effective resolution by OQ4). It carries only
// declared forms — never resolved values — so the fingerprint is
// clone-invariant and ${VAR} strings stay verbatim:
//
//   - type/name: the capability identity; name is the agent's section-unique
//     name (the effective declaration keeps the child's identity);
//   - id: the agent's effective identity id (Faust Agent Spec), "" when none
//     is declared;
//   - why/when: the agent's effective declaration (why/when empty when the
//     agent declares none);
//   - capabilities/references: the agent's effective declared lists in
//     declaration order (empty lists when none are declared). They are
//     declared knowledge — they ride the document, they are never
//     individually gated and never grants (invariants 6-7);
//   - constraints: the agent's effective restrict-only constraint profile, a
//     map with the four deny-model keys (deny_paths, deny_commands,
//     deny_classes, why), each normalized deterministically (empty list /
//     empty string) — data in the provisioning document, never runtime
//     enforcement (invariant 9);
//   - tools: the sorted names of the declared tools.allowed (empty list when
//     the repo sanctions no tool);
//   - paths: the declared context.docs repo-relative paths in declaration
//     order (empty list when none are declared). context.docs is the only
//     agent-facing declared path list, so tooling.skills/subagents paths —
//     each already a capability of its own — are not double-fingerprinted
//     here;
//   - prompts: the {id, text} of every declared prompt in declaration order
//     (empty list when none are declared). At W2 prompt matching is "all
//     declared prompts"; trigger/when resolution belongs to W4 launch.
//   - cmd/cwd/env (v5 W1b): the spawn declaration — the command jai_faust
//     spawns via sh -c, the repo-relative working directory and the
//     environment. The optional fields normalize deterministically (cmd/cwd
//     "", env {}), and the env map keys sort through the JSON encoding, so
//     the document shape is stable and the fingerprint deterministic.
//
// The agent declaration members are the EFFECTIVE declaration: the caller
// resolves inheritance first (manifest.ResolveAgentSpecs), so a child's
// document carries the fields it inherits from its parent and a parent-side
// edit stales the child's grant too.
//
// A provisioning-input edit (tools, paths, prompts, cmd, cwd or env) OR an
// agent-spec edit (id, capabilities, references, constraints) changes the
// document and therefore the fingerprint, staling the grant — fail-closed
// drift (D4, OQ4). A command or working-directory edit is a provisioning-input
// change by the parent's W1b decision: it must stale the grant.
func agentDoc(m *manifest.Manifest, ag manifest.AgentDecl) map[string]any {
	tools := []string{}
	if m.Tools != nil {
		tools = make([]string, 0, len(m.Tools.Allowed))
		for _, e := range m.Tools.Allowed {
			tools = append(tools, e.Name)
		}
		sort.Strings(tools)
	}
	paths := []string{}
	if m.Context != nil {
		paths = make([]string, len(m.Context.Docs))
		copy(paths, m.Context.Docs)
	}
	prompts := make([]map[string]any, 0, len(m.Prompts))
	for _, p := range m.Prompts {
		prompts = append(prompts, map[string]any{"id": p.ID, "text": p.Text})
	}
	// v5 W1b: the spawn declaration rides the canonical document. Absent
	// optionals normalize deterministically; env keys sort via the JSON
	// encoding, so the fingerprint stays deterministic.
	env := ag.Env
	if env == nil {
		env = map[string]string{}
	}
	// OQ4: the agent-spec members ride the canonical document. The lists
	// normalize to empty (never null) and the constraints member to the
	// uniform four-key map, so the shape is stable and the fingerprint
	// deterministic.
	capabilities := make([]string, len(ag.Capabilities))
	copy(capabilities, ag.Capabilities)
	references := make([]string, len(ag.References))
	copy(references, ag.References)
	return map[string]any{
		"type":         "agents",
		"name":         ag.Name,
		"id":           ag.ID,
		"why":          ag.Why,
		"when":         ag.When,
		"capabilities": capabilities,
		"references":   references,
		"constraints":  constraintsDoc(ag.Constraints),
		"tools":        tools,
		"paths":        paths,
		"prompts":      prompts,
		"cmd":          ag.Cmd,
		"cwd":          ag.Cwd,
		"env":          env,
	}
}

// constraintsDoc renders one effective restrict-only constraint profile as
// the canonical document member: the four deny-model keys are always present,
// each normalized deterministically (empty list / empty string) when the
// agent declares no constraints. Declaration order is kept for the lists
// (the same rule paths follow); the JSON encoding sorts the keys, so the
// fingerprint stays deterministic.
func constraintsDoc(c *manifest.AgentProfile) map[string]any {
	denyPaths := []string{}
	denyCommands := []string{}
	denyClasses := []string{}
	why := ""
	if c != nil {
		denyPaths = append(denyPaths, c.DenyPaths...)
		denyCommands = append(denyCommands, c.DenyCommands...)
		denyClasses = append(denyClasses, c.DenyClasses...)
		why = c.Why
	}
	return map[string]any{
		"deny_paths":    denyPaths,
		"deny_commands": denyCommands,
		"deny_classes":  denyClasses,
		"why":           why,
	}
}

// jobDoc builds the canonical capability document for a jobs/<id> capability
// (v5 provisioning, decision D4). It carries the job's declared fields
// {id, cmd, cwd, env, depends_on, when}; the optional fields normalize to
// deterministic empty forms (cwd/when "", env {}, depends_on []) so the document
// shape is stable and the fingerprint deterministic. depends_on keeps declaration
// order. ${VAR} strings stay verbatim (the document never resolves them).
func jobDoc(j manifest.Job) map[string]any {
	env := j.Env
	if env == nil {
		env = map[string]string{}
	}
	dependsOn := make([]string, len(j.DependsOn))
	copy(dependsOn, j.DependsOn)
	return map[string]any{
		"id":         j.ID,
		"cmd":        j.Cmd,
		"cwd":        j.Cwd,
		"env":        env,
		"depends_on": dependsOn,
		"when":       j.When,
	}
}

// ── lockfile ───────────────────────────────────────────────────────────────

// LockEntry is one locked capability: identity + fingerprint + document. The
// document lets `check` name the changed field when fingerprints differ
// (§5.3: "names the changed field").
type LockEntry struct {
	ID          string         `yaml:"id"`
	Type        string         `yaml:"type"`
	Name        string         `yaml:"name"`
	Fingerprint string         `yaml:"fingerprint"`
	Doc         map[string]any `yaml:"doc"`
}

// Lockfile is faust.lock: version, short, capabilities sorted by id. No
// timestamps anywhere (SPEC §4.3, invariant 5).
type Lockfile struct {
	Version      int         `yaml:"version"`
	Short        string      `yaml:"short"`
	Capabilities []LockEntry `yaml:"capabilities"`
}

// Marshal renders the lockfile deterministically: yaml.v3 sorts mapping keys,
// struct fields marshal in declaration order, and capabilities are sorted by
// id here, so unchanged inputs produce byte-identical bytes.
func (lf *Lockfile) Marshal() ([]byte, error) {
	entries := make([]LockEntry, len(lf.Capabilities))
	copy(entries, lf.Capabilities)
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	out := &Lockfile{Version: lf.Version, Short: lf.Short, Capabilities: entries}
	return yaml.Marshal(out)
}

// ReadLock parses faust.lock with strict decoding: unknown fields and wrong
// versions are errors (the lockfile is config: exit 2, config_invalid).
func ReadLock(path string) (*Lockfile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var lf Lockfile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&lf); err != nil {
		return nil, fmt.Errorf("cannot parse %s: %w", filepath.Base(path), err)
	}
	if lf.Version != 1 {
		return nil, fmt.Errorf("%s: unsupported lockfile version %d (want 1)", filepath.Base(path), lf.Version)
	}
	for _, e := range lf.Capabilities {
		if e.ID == "" || e.Fingerprint == "" {
			return nil, fmt.Errorf("%s: capability entry missing id or fingerprint", filepath.Base(path))
		}
	}
	return &lf, nil
}

// WriteLock atomically persists the lockfile (invariant 3): temp + fsync +
// re-read/validate + rename, serialized by the per-path advisory lock.
func WriteLock(path string, lf *Lockfile) error {
	data, err := lf.Marshal()
	if err != nil {
		return err
	}
	return atomicfs.Write(path, data, 0o644, func(staged string) error {
		stagedLF, serr := ReadLock(staged)
		if serr != nil {
			return serr
		}
		if len(stagedLF.Capabilities) != len(lf.Capabilities) {
			return fmt.Errorf("staged lockfile has %d entries, want %d",
				len(stagedLF.Capabilities), len(lf.Capabilities))
		}
		return nil
	})
}

// ── plan ───────────────────────────────────────────────────────────────────

// State is one capability's position in the diff.
type State string

const (
	StateAdded     State = "added"     // declared, not locked
	StateChanged   State = "changed"   // locked, fingerprint differs
	StateRemoved   State = "removed"   // locked, no longer declared
	StateUnchanged State = "unchanged" // locked and matching
)

// Diff is one entry of the plan: the capability id, its state, and (for
// changed) the document fields that differ. Tools and ToolChanges are the
// additive S3 surfaces: Tools carries the capability document's canonical
// per-tool digest list (present for MCP capabilities that declare tools), and
// ToolChanges names by id every tool whose digest differs from the locked entry.
type Diff struct {
	ID          string                  `json:"id"`
	Type        string                  `json:"type"`
	Name        string                  `json:"name"`
	State       State                   `json:"state"`
	Fingerprint string                  `json:"fingerprint"`
	Fields      []string                `json:"fields,omitempty"`       // changed doc fields (§5.3)
	Tools       []manifest.ToolIdentity `json:"tools,omitempty"`        // S3: per-tool digests
	ToolChanges []string                `json:"tool_changes,omitempty"` // S3: changed tool ids
}

// Plan is the full diff result. Capabilities is sorted by id; the whole
// document is a pure function of (manifest, lockfile) with no map iteration
// leaking (v3 criterion 5).
type Plan struct {
	ManifestPath string `json:"manifest_path"`
	LockPath     string `json:"lock_path"`
	HasLock      bool   `json:"lock_exists"`
	Capabilities []Diff `json:"capabilities"`
	Added        int    `json:"added"`
	Changed      int    `json:"changed"`
	Removed      int    `json:"removed"`
	Unchanged    int    `json:"unchanged"`
}

// Pending is true when the plan has anything to act on: on an untouched repo
// every declared capability is an add; on an applied repo there is nothing
// pending and text output is empty (v3 criterion 1).
func (p *Plan) Pending() bool {
	return p.Added > 0 || p.Changed > 0 || p.Removed > 0
}

// Plan computes the deterministic diff between declared capabilities and the
// lockfile. A missing lockfile is not an error: every declared capability is
// an add (v3 criterion 1). A malformed lockfile is an error (config_invalid).
func Compute(m *manifest.Manifest, repoRoot, manifestPath, lockPath string) (*Plan, error) {
	declared := Resolve(m, repoRoot)
	declMap := map[string]Capability{}
	for _, c := range declared {
		declMap[c.ID] = c
	}

	p := &Plan{ManifestPath: manifestPath, LockPath: lockPath, Capabilities: []Diff{}}

	lf, err := ReadLock(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			for _, c := range declared {
				p.Capabilities = append(p.Capabilities, Diff{
					ID: c.ID, Type: c.Type, Name: c.Name,
					State: StateAdded, Fingerprint: c.Fingerprint,
					Tools: manifest.ToolsFromDoc(c.Doc),
				})
				p.Added++
			}
			return p, nil
		}
		return nil, err // malformed lockfile: config_invalid
	}
	p.HasLock = true

	lockMap := map[string]LockEntry{}
	for _, e := range lf.Capabilities {
		lockMap[e.ID] = e
	}

	for _, c := range declared {
		e, ok := lockMap[c.ID]
		switch {
		case !ok:
			p.Capabilities = append(p.Capabilities, Diff{
				ID: c.ID, Type: c.Type, Name: c.Name,
				State: StateAdded, Fingerprint: c.Fingerprint,
				Tools: manifest.ToolsFromDoc(c.Doc),
			})
			p.Added++
		case e.Fingerprint != c.Fingerprint:
			fields := diffFields(e.Doc, c.Doc)
			changes := manifest.ChangedTools(e.Doc, c.Doc)
			for _, id := range changes {
				fields = append(fields, "tools["+id+"]")
			}
			sort.Strings(fields)
			p.Capabilities = append(p.Capabilities, Diff{
				ID: c.ID, Type: c.Type, Name: c.Name,
				State: StateChanged, Fingerprint: c.Fingerprint, Fields: fields,
				Tools: manifest.ToolsFromDoc(c.Doc), ToolChanges: changes,
			})
			p.Changed++
		default:
			p.Capabilities = append(p.Capabilities, Diff{
				ID: c.ID, Type: c.Type, Name: c.Name,
				State: StateUnchanged, Fingerprint: c.Fingerprint,
				Tools: manifest.ToolsFromDoc(c.Doc),
			})
			p.Unchanged++
		}
	}
	// Locked entries the manifest no longer declares (§5.3 row 3 is a warning
	// for grants; for the lockfile it is drift).
	for id, e := range lockMap {
		if _, ok := declMap[id]; !ok {
			p.Capabilities = append(p.Capabilities, Diff{
				ID: e.ID, Type: e.Type, Name: e.Name,
				State: StateRemoved, Fingerprint: e.Fingerprint,
				Tools: manifest.ToolsFromDoc(e.Doc),
			})
			p.Removed++
		}
	}
	sort.Slice(p.Capabilities, func(i, j int) bool {
		return p.Capabilities[i].ID < p.Capabilities[j].ID
	})
	return p, nil
}

// diffFields names the top-level document keys whose values differ (sorted).
func diffFields(old, updated map[string]any) []string {
	var fields []string
	for k, nv := range updated {
		ov, ok := old[k]
		if !ok || !jsonEqual(ov, nv) {
			fields = append(fields, k)
		}
	}
	for k := range old {
		if _, ok := updated[k]; !ok {
			fields = append(fields, k)
		}
	}
	sort.Strings(fields)
	return fields
}

func jsonEqual(a, b any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(ab, bb)
}

// ── lock command ───────────────────────────────────────────────────────────

// LockResult reports what `suite lock` did.
type LockResult struct {
	LockPath string `json:"lock_path"`
	Changed  bool   `json:"changed"` // lockfile bytes differ from disk before
	Wrote    bool   `json:"wrote"`   // false under --dry-run
	Count    int    `json:"capabilities"`
}

// Lock regenerates faust.lock from the manifest. It is idempotent: when the
// existing file is already byte-identical to the regeneration, nothing is
// written and Changed is false (invariant 5).
func Lock(m *manifest.Manifest, repoRoot, lockPath string, dryRun bool) (*LockResult, error) {
	caps := Resolve(m, repoRoot)
	lf := &Lockfile{Version: 1, Short: m.Short, Capabilities: lockEntriesOf(caps)}

	before, readErr := os.ReadFile(lockPath)
	data, err := lf.Marshal()
	if err != nil {
		return nil, err
	}
	changed := readErr != nil || !bytes.Equal(before, data)

	res := &LockResult{LockPath: lockPath, Changed: changed, Count: len(caps)}
	if !changed || dryRun {
		return res, nil
	}
	if err := WriteLock(lockPath, lf); err != nil {
		return nil, err
	}
	res.Wrote = true
	return res, nil
}

func lockEntriesOf(caps []Capability) []LockEntry {
	entries := make([]LockEntry, 0, len(caps))
	for _, c := range caps {
		entries = append(entries, LockEntry{
			ID: c.ID, Type: c.Type, Name: c.Name,
			Fingerprint: c.Fingerprint, Doc: c.Doc,
		})
	}
	return entries
}

// ── apply ──────────────────────────────────────────────────────────────────

// Resolution is the local record `suite apply` writes into the state dir:
// which capabilities of this repo are resolved, pinned by manifest hash and
// capability fingerprints. It records, never executes (SPEC §5.4), and
// carries no timestamp so the record is deterministic.
type Resolution struct {
	Version      int           `json:"version"`
	Short        string        `json:"short"`
	ManifestHash string        `json:"manifest_hash"`
	Capabilities []ResolvedCap `json:"capabilities"`
}

// ResolvedCap is one recorded capability.
type ResolvedCap struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}

// ApplyResult reports what `suite apply` did.
type ApplyResult struct {
	LockPath       string `json:"lock_path"`
	ResolutionPath string `json:"resolution_path"`
	Changed        bool   `json:"changed"`
	Wrote          bool   `json:"wrote"` // false under --dry-run
	Count          int    `json:"capabilities"`
}

// ApplyError is a refusal: code is the envelope code, exit the exit code.
type ApplyError struct {
	Exit int
	Code string
	Msg  string
}

func (e *ApplyError) Error() string { return e.Msg }

// Apply records the locked resolutions locally. Refusals (§5.3: "suite apply
// refuses until suite lock"): missing lockfile or a drifted lockfile both
// exit 2. Without --yes (and without --dry-run) it is a usage error, exit 1.
// Idempotent: an identical resolution already on disk means no write,
// changed:false, exit 0.
func Apply(m *manifest.Manifest, repoRoot, lockPath, stateDir string, manifestHash string, yes, dryRun bool) (*ApplyResult, error) {
	if !yes && !dryRun {
		return nil, &ApplyError{Exit: 1, Code: "usage", Msg: "suite apply requires --yes (or --dry-run to preview)"}
	}

	lf, err := ReadLock(lockPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &ApplyError{Exit: 2, Code: "config_invalid",
				Msg: "faust.lock not found; run jai_faust suite lock first"}
		}
		return nil, &ApplyError{Exit: 2, Code: "config_invalid",
			Msg: "cannot read lockfile: " + err.Error()}
	}

	// Stale plan check: the lock must match the manifest exactly.
	declared := Resolve(m, repoRoot)
	declMap := map[string]Capability{}
	for _, c := range declared {
		declMap[c.ID] = c
	}
	lockMap := map[string]LockEntry{}
	for _, e := range lf.Capabilities {
		lockMap[e.ID] = e
	}
	for id, dc := range declMap {
		e, ok := lockMap[id]
		if !ok || e.Fingerprint != dc.Fingerprint {
			return nil, &ApplyError{Exit: 2, Code: "config_invalid",
				Msg: "plan is stale: " + id + " is not locked as declared; run jai_faust suite lock"}
		}
	}
	for id := range lockMap {
		if _, ok := declMap[id]; !ok {
			return nil, &ApplyError{Exit: 2, Code: "config_invalid",
				Msg: "plan is stale: " + id + " is locked but no longer declared; run jai_faust suite lock"}
		}
	}

	res := &Resolution{Version: 1, Short: m.Short, ManifestHash: manifestHash}
	for _, c := range declared {
		res.Capabilities = append(res.Capabilities, ResolvedCap{
			ID: c.ID, Type: c.Type, Name: c.Name, Fingerprint: c.Fingerprint,
		})
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return nil, &ApplyError{Exit: 4, Code: "internal", Msg: "cannot encode resolution: " + err.Error()}
	}
	data = append(data, '\n')

	resDir := filepath.Join(stateDir, "resolutions")
	resFile := filepath.Join(resDir, m.Short+".json")

	out := &ApplyResult{
		LockPath:       lockPath,
		ResolutionPath: resFile,
		Count:          len(declared),
	}

	before, _ := os.ReadFile(resFile)
	out.Changed = !bytes.Equal(before, data)
	if !out.Changed || dryRun {
		return out, nil
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return nil, &ApplyError{Exit: 4, Code: "external_failure",
			Msg: "cannot create " + resDir + ": " + err.Error()}
	}
	if err := atomicfs.Write(resFile, data, 0o644, func(staged string) error {
		var check Resolution
		b, rerr := os.ReadFile(staged)
		if rerr != nil {
			return rerr
		}
		return json.Unmarshal(b, &check)
	}); err != nil {
		return nil, &ApplyError{Exit: 4, Code: "external_failure",
			Msg: "cannot write resolution: " + err.Error()}
	}
	out.Wrote = true
	return out, nil
}
