package cli

// acp implements `jai_faust acp connect` (E1 of
// odd/tasks/faust-execution-halves.md, S2+S3): the second EXECUTION half of
// the declared acp surface, under the machine-grant trust model.
//
// The contract (SPEC §10.16):
//
//   - the declared `acp` surface ({enabled?, endpoint?, protocol?,
//     capabilities?, env_policy?}) is read from the validated manifest. No
//     surface → exit 2 (config: not declared). `enabled: false` → exit 2
//     (config: disabled). No endpoint → exit 2. An endpoint neither transport
//     can serve — a non-http(s) URL, or a stdio endpoint that does not declare
//     an absolute command path (bare-name authority form, no command,
//     malformed) — → exit 2.
//   - grant gate: the capability `acp/<endpoint-hash>` is checked through the
//     existing grant machinery (the launch/memory precedent: the same
//     fingerprint function and the same store) BEFORE any network call and
//     before any spawn. No matching grant → exit 5 and NO request sent and NO
//     child started. --dry-run needs no grant (the launch/up/memory
//     precedent).
//   - transport v1: HTTP and stdio, both hand-rolled JSON-RPC 2.0 clients (no
//     new dependency), both a single bounded exchange bounded by a context
//     timeout (--timeout <s>, default 10). The HTTP transport is ONE POST
//     with a single JSON-RPC request, ONE response read back, no child
//     process of any kind. The stdio transport (canonical stdio:// endpoint
//     form, SPEC §10.16) spawns the declared connector child as argv — the
//     command MUST be an absolute path; the bare-name authority form
//     (stdio://<command>) is refused exit 2, no PATH resolution at exec —
//     writes the request to its stdin, reads the response from its stdout and
//     reaps the child before returning — nothing is resident after the
//     invocation ends (invariant 11: no daemon, no resident child, no SIGKILL
//     waiter; the invocation itself reaps the child it spawned). The child's
//     environment follows the declared acp.env_policy (the 2026-12-22
//     decision): "inherit" (the default, byte-identical to an absent member)
//     inherits the parent environment; "minimal" gives the child ONLY PATH
//     and HOME. env_policy applies to stdio connectors only: declaring it on
//     an http(s) endpoint is refused exit 2 ("env_policy applies to stdio
//     connectors only"), never silently ignored. The member rides in the
//     canonical capability document only when it is the non-default policy on
//     a stdio endpoint — an explicit "inherit" is byte-identical to an absent
//     member (the preservation floor covers the explicit equivalent) — so
//     changing it to "minimal" changes the fingerprint and needs a new grant.
//   - request body: --request <file> supplies the JSON-RPC payload
//     ({method, params?, id?}); without it the documented default — a minimal
//     ACP v1 initialize announcing protocolVersion 1 — is sent.
//   - the response is wrapped into a faust/v1 envelope on stdout (--json
//     face); the text face prints a compact summary.
//   - the stdio transport reports the descendant-containment outcome of its
//     reap (faust-deferred-batch T4/S4): the --json data face carries it as
//     a `containment` object (the acp.ContainmentOutcome wire names —
//     supported, descendants, survivors, verified, note, omitempty members),
//     and the execution audit event carries the same outcome as an additive
//     tail field. The HTTP transport has no containment and carries neither;
//     --dry-run carries neither. Non-unix reports supported=false with the
//     documented limitation in note — never a silent omission.
//   - unreachable endpoint / timeout / protocol error → exit 4 with the named
//     error code (acp_unreachable, acp_timeout, acp_protocol_error,
//     acp_rpc_error).
//
// Exit codes (SPEC §4.4): 0 ok, 1 usage, 2 config_invalid (no surface,
// disabled, no endpoint, an endpoint neither transport can serve, invalid
// manifest, unusable grants file, malformed --request document), 3 not_found
// (missing manifest, missing --request file), 4 external_failure (the named
// acp transport failures), 5 capability_not_granted / grant_expired. No new
// codes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/acp"
	"github.com/Javi3Code/jai_faust/v2/internal/audit"
	"github.com/Javi3Code/jai_faust/v2/internal/grant"
	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
	"github.com/Javi3Code/jai_faust/v2/internal/validate"
)

// acpDefaultTimeout is the documented default exchange timeout: the single
// bounded exchange never waits longer than this unless --timeout <s> says
// otherwise. A timeout is exit 4 (acp_timeout), never a hang.
const acpDefaultTimeout = 10 * time.Second

// ── data shapes ───────────────────────────────────────────────────────────

// acpConnectData is the envelope data of `acp connect`. Action is exchanged
// (the exchange happened and the peer answered a result) or would_connect
// (dry-run: nothing was sent). Request is the exact JSON-RPC request that was
// sent (or would be); Response is the exact JSON-RPC response received
// (omitted under dry-run).
//
// Containment is the descendant-containment outcome of the stdio transport's
// reap (faust-deferred-batch T4/S4): present on the stdio path on every
// exchange outcome, with the acp.ContainmentOutcome wire names (supported,
// descendants, survivors, verified, note — omitempty members). The HTTP path
// and dry-run have no containment and omit the field entirely; non-unix
// carries supported=false with the documented limitation in note — never a
// silent omission.
type acpConnectData struct {
	Endpoint    string                  `json:"endpoint"`
	Protocol    string                  `json:"protocol"`
	Method      string                  `json:"method"`
	Request     json.RawMessage         `json:"request"`
	Response    json.RawMessage         `json:"response,omitempty"`
	Action      string                  `json:"action"`
	DryRun      bool                    `json:"dry_run,omitempty"`
	Containment *acp.ContainmentOutcome `json:"containment,omitempty"`
}

// acpRequestFile is the --request document: the JSON-RPC params/method
// payload. Method is required; Params and ID are optional (the client
// supplies the documented default id 1).
type acpRequestFile struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	ID     json.RawMessage `json:"id,omitempty"`
}

// ── runAcp ─────────────────────────────────────────────────────────────────

func runAcp(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	if len(positional) < 2 {
		return usageError(prog, f, "acp requires a verb: jai_faust acp connect", "acp", stdout, stderr)
	}
	switch positional[1] {
	case "connect":
		return runAcpConnect(f, prog, stdout, stderr, positional)
	default:
		return usageError(prog, f, fmt.Sprintf("unknown acp verb %q: jai_faust acp connect", positional[1]), "acp", stdout, stderr)
	}
}

func runAcpConnect(f flags, prog string, stdout, stderr io.Writer, positional []string) int {
	const cmd = "acp connect"
	if len(positional) != 2 {
		return usageError(prog, f, "acp connect takes no arguments: jai_faust acp connect [--request <file>] [--timeout <s>] [--dry-run]", cmd, stdout, stderr)
	}
	timeout, code := acpTimeout(f, prog, stdout, stderr)
	if code != 0 {
		return code
	}
	// Manifest load: the surface is read from the validated manifest.
	mp := resolveManifestPath(f, nil)
	res := validate.Run(validate.Options{ManifestPath: mp, ConfigPath: f.Config})
	if code := manifestFailure(cmd, f, res, stdout); code != 0 {
		return code
	}
	m := res.Manifest
	// Surface resolution: the refused states — no surface, disabled, no
	// endpoint, an endpoint neither transport can serve (a non-http(s) URL,
	// or a stdio endpoint without a runnable command) — are config errors,
	// served before the grant gate and before any network call or spawn of
	// any kind.
	if m.ACP == nil {
		return acpConfigInvalid(f, cmd,
			"no acp surface declared: the manifest declares no acp connector surface; add an `acp` section to declare one (SPEC §10.12)", stdout)
	}
	if m.ACP.Enabled != nil && !*m.ACP.Enabled {
		return acpConfigInvalid(f, cmd,
			"acp surface disabled: the manifest declares acp.enabled: false; set it to true (or remove it) to connect (SPEC §10.12)", stdout)
	}
	if m.ACP.Endpoint == "" {
		return acpConfigInvalid(f, cmd,
			"acp surface declares no endpoint: the v1 transports are HTTP and stdio and need one; declare acp.endpoint (SPEC §10.12)", stdout)
	}
	// The endpoint must be one the v1 transports can serve: an http(s) URL,
	// or a canonical stdio:// endpoint declaring an absolute command path (the
	// one stdio parse — suite.ACPStdioTarget / suite.ACPStdioRefusal — the
	// gate, the transport and suite.Resolve share). Anything else is a config
	// error, refused before the grant gate and before any network call or
	// spawn of any kind. A stdio refusal names the three distinct defects: the
	// bare `stdio://` that declares no runnable command, the bare-name
	// authority form whose command is not an absolute path (the 2026-12-22
	// identity decision: no PATH resolution at exec), and a malformed stdio
	// endpoint (ambiguous authority+path, userinfo, fragment, unknown query
	// member, undecodable query, empty arg).
	stdioEndpoint := false
	if u, err := url.Parse(m.ACP.Endpoint); err == nil && u.Scheme == "stdio" {
		switch suite.ACPStdioRefusal(m.ACP.Endpoint) {
		case "":
			// A resolvable stdio endpoint: the transport can serve it.
		case "no_command":
			return acpConfigInvalid(f, cmd,
				fmt.Sprintf("acp endpoint %q is a stdio endpoint that declares no runnable command: a stdio endpoint carries its command in the endpoint itself (stdio:///<command>?arg=<a>&arg=<b>) (SPEC §10.16)", m.ACP.Endpoint), stdout)
		case "relative_command":
			return acpConfigInvalid(f, cmd,
				fmt.Sprintf("acp endpoint %q: stdio endpoint must declare an absolute command path — the authority form (stdio://<command>?arg=<a>) resolves the command through PATH and is refused fail-closed; declare the absolute-path form (stdio:///<command>?arg=<a>&arg=<b>) (SPEC §10.16)", m.ACP.Endpoint), stdout)
		default: // "malformed"
			return acpConfigInvalid(f, cmd,
				fmt.Sprintf("acp endpoint %q is a malformed stdio endpoint: a stdio endpoint carries its command in the endpoint itself (stdio:///<command>?arg=<a>&arg=<b>) and must not carry a userinfo, a fragment, both an authority and a path, an unknown query member, an undecodable query, or an empty arg (SPEC §10.16)", m.ACP.Endpoint), stdout)
		}
		stdioEndpoint = true
	} else if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return acpConfigInvalid(f, cmd,
			fmt.Sprintf("acp endpoint %q is not an http(s) URL or a stdio endpoint with a runnable command: the v1 transports are HTTP and stdio (SPEC §10.16)", m.ACP.Endpoint), stdout)
	}
	// env_policy applies to stdio connectors only (SPEC §10.16, the 2026-12-22
	// follow-up advisory): declaring it on an http(s) endpoint is refused
	// fail-closed with the distinct diagnostic — it is never silently ignored
	// (the exchange never runs) and never fingerprinted for http (the
	// canonical document drops the member there, the suite-level pin).
	if !stdioEndpoint && m.ACP.EnvPolicy != "" {
		return acpConfigInvalid(f, cmd,
			fmt.Sprintf("acp endpoint %q is an http(s) endpoint: env_policy applies to stdio connectors only — remove acp.env_policy or declare a stdio endpoint (SPEC §10.16)", m.ACP.Endpoint), stdout)
	}
	// Request payload: --request <file> or the documented default.
	req, code := loadAcpRequest(f, cmd, f.AcpRequest, stdout)
	if code != 0 {
		return code
	}
	reqRaw, err := json.Marshal(req)
	if err != nil {
		return acpFailureExit(f, cmd, &acp.Error{Code: acp.ErrProtocolError, Msg: fmt.Sprintf("cannot encode the request: %v", err)}, stdout)
	}
	protocol := m.ACP.Protocol
	if protocol == "" {
		protocol = manifest.ACPDefaultProtocol
	}
	// --dry-run: no grant needed (the launch/up/memory precedent), no network
	// call of any kind — the exchange it reports is exactly the one that would
	// run.
	if f.DryRun {
		writeAcpConnect(f, cmd, acpConnectData{
			Endpoint: m.ACP.Endpoint, Protocol: protocol, Method: req.Method,
			Request: reqRaw, Action: "would_connect", DryRun: true,
		}, stdout)
		return 0
	}
	// Grant gate BEFORE any network call (invariant 7, the launch/memory
	// precedent): an absent, stale or expired grant exits 5 with no request
	// sent.
	c := acp.Capability(m.ACP)
	code, gs := checkAcpGrant(f, cmd, c, stdout)
	if code != 0 {
		// The exit-5 refusal is a decision too: one execution audit event
		// (U6, SPEC §8.7) with the real verdict — capability id + fingerprint
		// + verdict not_granted, and NO request sent. Under fail_closed a
		// failed audit write aborts with exit 4.
		if err := appendExecutionAudit(f, stderr, cmd, c, code, gs, auditPolicyOf(m)); err != nil {
			return auditAbortExit
		}
		return code
	}
	// The single bounded exchange (S3): one request, one response, bounded by
	// a context timeout. The stdio transport spawns the connector child for
	// the exchange and reaps it before returning — nothing is resident after
	// the invocation ends (invariant 11). The stdio path reports the
	// descendant-containment outcome of the reap (faust-deferred-batch T4/S4):
	// containment is non-nil on every stdio outcome (success, timeout,
	// protocol error or spawn death — the reap runs on every outcome) and rides
	// both operator-visible faces additively: the JSON data face below and the
	// execution audit event. The HTTP path has no containment and leaves it
	// nil.
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var respRaw json.RawMessage
	var containment *acp.ContainmentOutcome
	if stdioEndpoint {
		var outcome acp.ContainmentOutcome
		respRaw, outcome, err = acp.ExchangeStdioWithContainment(ctx, m.ACP.Endpoint, req, m.ACP.EnvPolicy)
		containment = &outcome
	} else {
		respRaw, err = acp.Exchange(ctx, m.ACP.Endpoint, req)
	}
	if err != nil {
		var acpErr *acp.Error
		if errors.As(err, &acpErr) {
			code = acpFailureExit(f, cmd, acpErr, stdout)
			if err := appendAcpExecutionAudit(f, stderr, cmd, c, code, gateStateGranted, auditPolicyOf(m), containment); err != nil {
				return auditAbortExit
			}
			return code
		}
		code = acpFailureExit(f, cmd, &acp.Error{Code: acp.ErrUnreachable, Msg: err.Error()}, stdout)
		if err := appendAcpExecutionAudit(f, stderr, cmd, c, code, gateStateGranted, auditPolicyOf(m), containment); err != nil {
			return auditAbortExit
		}
		return code
	}
	writeAcpConnect(f, cmd, acpConnectData{
		Endpoint: m.ACP.Endpoint, Protocol: protocol, Method: req.Method,
		Request: reqRaw, Response: respRaw, Action: "exchanged",
		Containment: containment,
	}, stdout)
	// One execution audit event per invocation, appended AFTER the verdict is
	// decided so the recorded verdict is the real one (U6, SPEC §8.7). The
	// request/response bodies are never logged — fingerprint and ids only.
	// Under fail_closed a failed audit write aborts with exit 4.
	if err := appendAcpExecutionAudit(f, stderr, cmd, c, 0, gateStateGranted, auditPolicyOf(m), containment); err != nil {
		return auditAbortExit
	}
	return 0
}

// appendAcpExecutionAudit appends the execution audit event for one acp
// connect invocation (U6, SPEC §8.7). The stdio path carries the
// descendant-containment outcome of the reap as the additive containment tail
// (faust-deferred-batch T4/S4); every other path — the HTTP transport, the
// dry-run, and the pre-exchange refusals — carries no containment (nil) and
// rides the shared appendExecutionAudit unchanged, so its wire bytes are
// byte-identical to before. The stdio variant builds the event here because
// the shared helper (execution_audit.go, outside this unit's edit surface)
// has no containment parameter; the event shape, verdict vocabulary and
// fail-open/fail-closed handling are identical to it.
func appendAcpExecutionAudit(f flags, stderr io.Writer, command string, cap suite.Capability, code int, state executionGrantState, policy string, containment *acp.ContainmentOutcome) error {
	if containment == nil {
		return appendExecutionAudit(f, stderr, command, cap, code, state, policy)
	}
	ev := audit.ExecutionEvent{
		Kind:        "execution",
		Timestamp:   time.Now().UTC().Format(time.RFC3339),
		Command:     command,
		Capability:  cap.ID,
		Fingerprint: cap.Fingerprint,
		Verdict:     executionVerdict(code, state),
		Containment: &audit.Containment{
			Supported:   containment.Supported,
			Descendants: containment.Descendants,
			Survivors:   containment.Survivors,
			Verified:    containment.Verified,
			Note:        containment.Note,
		},
	}
	switch state {
	case gateStateGranted:
		ev.GrantState = "granted"
	case gateStateExpired:
		ev.GrantState = "expired"
	case gateStateNone:
		ev.GrantState = "none"
	}
	if err := audit.AppendExecution(auditStateDir(f), ev); err != nil {
		if policy == manifest.AuditPolicyFailClosed {
			fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): audit.policy is fail_closed — the operation aborts with exit 4 (external_failure)\n", err)
			return err
		}
		fmt.Fprintf(stderr, "jai_faust: audit log write failed (%v): the verdict stands — the audit log is observability, never a gate\n", err)
	}
	return nil
}

// acpTimeout parses the --timeout <s> flag: a positive number of seconds, or
// the documented default. An invalid value is a usage error (exit 1).
func acpTimeout(f flags, prog string, stdout, stderr io.Writer) (time.Duration, int) {
	if f.AcpTimeout == "" {
		return acpDefaultTimeout, 0
	}
	n, err := strconv.Atoi(f.AcpTimeout)
	if err != nil || n <= 0 {
		return 0, usageError(prog, f, "acp connect --timeout must be a positive number of seconds", "acp", stdout, stderr)
	}
	return time.Duration(n) * time.Second, 0
}

// loadAcpRequest resolves the request payload: the documented default when
// --request is absent, or the --request <file> document. A missing file is
// not_found (exit 3); an unreadable, malformed or method-less document is
// config_invalid (exit 2) — the payload is input data, and a bad one is
// refused before the grant gate, never sent.
func loadAcpRequest(f flags, cmdName, path string, stdout io.Writer) (acp.Request, int) {
	if path == "" {
		return acp.DefaultRequest(), 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return acp.Request{}, notFoundErrorExit(f, cmdName, fmt.Sprintf("request file not found: %s", path), stdout)
		}
		return acp.Request{}, acpConfigInvalid(f, cmdName, fmt.Sprintf("cannot read the request file %s: %v", path, err), stdout)
	}
	var rf acpRequestFile
	if err := json.Unmarshal(data, &rf); err != nil {
		return acp.Request{}, acpConfigInvalid(f, cmdName, fmt.Sprintf("the request file %s is not a valid JSON request document: %v", path, err), stdout)
	}
	if rf.Method == "" {
		return acp.Request{}, acpConfigInvalid(f, cmdName, fmt.Sprintf("the request file %s carries no method: the request document must carry a method string", path), stdout)
	}
	id := rf.ID
	if len(id) == 0 || string(id) == "null" {
		id = json.RawMessage("1")
	}
	params := rf.Params
	if string(params) == "null" {
		params = nil
	}
	return acp.Request{JSONRPC: "2.0", ID: id, Method: rf.Method, Params: params}, 0
}

// ── capability resolution shared with the grant paths ─────────────────────

// resolveAcpCapability resolves the acp/<endpoint-hash> capability for the
// manifest's declared acp surface, or nil when the surface is absent,
// disabled, declares no endpoint, or declares an endpoint neither transport
// can serve (a non-http(s) URL, or a stdio endpoint that does not declare an
// absolute command path) — the refused states, checked by the one
// acp.Resolvable rule.
// `acp connect` refuses each of them with exit 2 before the gate; the grant
// paths (--allow/--all/--add/--propose) resolve the
// capability through the same rule, so a refused state has no capability to
// grant — `grant --allow acp/<hash>` fails as capability-not-declared (exit
// 3) — and suite.Resolve emits no acp capability for it either, so the
// display faces never show a surface the gate would refuse. Both the acp
// command's grant gate and the grant command paths resolve the capability
// through the one acp.Capability function, so the gate and the grant path can
// never disagree on the fingerprint.
func resolveAcpCapability(m *manifest.Manifest) *suite.Capability {
	if m == nil || !acp.Resolvable(m.ACP) {
		return nil
	}
	c := acp.Capability(m.ACP)
	return &c
}

// withAcpCapability appends the manifest's acp/<endpoint-hash> capability
// (when declared, enabled, and with an http(s) endpoint — the four refused
// states of acp.Resolvable have no capability) to a resolved capability set,
// keeping the id-sorted order suite.Resolve guarantees. It is idempotent:
// suite.Resolve already emits the execution capabilities, so the wrapper
// never duplicates one — it exists so the grant paths resolve the execution
// capabilities through the same one function the gate uses, whatever Resolve
// emits.
func withAcpCapability(caps []suite.Capability, m *manifest.Manifest) []suite.Capability {
	c := resolveAcpCapability(m)
	if c == nil {
		return caps
	}
	for _, existing := range caps {
		if existing.ID == c.ID {
			return caps
		}
	}
	caps = append(caps, *c)
	sort.Slice(caps, func(i, j int) bool { return caps[i].ID < caps[j].ID })
	return caps
}

// ── grant gate ────────────────────────────────────────────────────────────

// checkAcpGrant verifies the acp/<endpoint-hash> capability is granted before
// any network call (invariant 7, the launch/memory precedent): the capability
// fingerprint is computed by the one acp.Capability function and compared
// against the grant store exactly the way the agents/<name> grant is. Exit 0
// when the grant is active; exit 5 (capability_not_granted, or grant_expired)
// otherwise, with no request sent. The refusal names the capability and asks
// a human — never a runnable grant command in next (S28.1). It also returns
// the grant state the gate decided, so the caller can append the execution
// audit event (U6) with the real verdict; gateStateUnknown covers the
// grants-mode refusal, where no state was decided.
func checkAcpGrant(f flags, cmdName string, cap suite.Capability, stdout io.Writer) (int, executionGrantState) {
	store := grant.NewStore(grant.GrantsPath())
	if err := store.Load(); err != nil {
		var modeErr *grant.ErrGrantsMode
		if errors.As(err, &modeErr) {
			return grantsModeError(f, cmdName, modeErr, nil, stdout), gateStateUnknown
		}
		// A missing grants file is OK: no grants → exit 5 below.
	}
	switch store.State(cap.Fingerprint) {
	case grant.GrantActive:
		return 0, gateStateGranted
	case grant.GrantExpired:
		return grantExpiredExit(f, cmdName, []expiredGrantItem{
			{id: cap.ID, fingerprint: cap.Fingerprint, expiresAt: store.Expiry(cap.Fingerprint)},
		}, stdout), gateStateExpired
	default: // GrantMissing
		return acpNotGrantedExit(f, cmdName, cap, stdout), gateStateNone
	}
}

// acpNotGrantedExit is the exit-5 refusal for an ungranted acp capability
// (invariant 7, S28.1): the JSON refusal asks a human with the capability
// named and no runnable command; the human text carries the narrow grant
// command. The full fingerprint travels in error.details.fingerprint
// (S27.3).
func acpNotGrantedExit(f flags, cmdName string, cap suite.Capability, stdout io.Writer) int {
	msg := fmt.Sprintf("ungranted capability: %s; no request was sent", cap.ID)
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			// The envelope shape never varies (cli.go): a refusal carries an
			// empty warnings array, never null.
			Warnings: []string{},
			Error: &EnvelopeError{
				Code: "capability_not_granted", Message: msg, Retryable: false,
				Details: map[string]any{"fingerprint": cap.Fingerprint},
			},
			Meta: Meta{ExitCode: 5},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "a human has to grant " + cap.ID + " on this machine before `jai_faust acp connect` can use it",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
		fmt.Fprintf(stdout, "run 'jai_faust grant --allow %s' to grant it\n", cap.ID)
	}
	return 5
}

// ── reporting ─────────────────────────────────────────────────────────────

// acpConfigInvalid is exit 2 for an acp configuration refusal: no surface
// declared, a disabled surface, no endpoint, a non-http(s) endpoint, or a
// malformed --request document. It is never a silent success.
func acpConfigInvalid(f flags, cmdName, msg string, stdout io.Writer) int {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{},
			Error:    &EnvelopeError{Code: "config_invalid", Message: msg, Retryable: false},
			Meta:     Meta{ExitCode: 2},
			Next: []NextEntry{{
				By:          "user",
				Command:     nil,
				Description: "fix the acp declaration in jai_faust.yml, then re-run jai_faust acp connect",
			}},
		})
	} else {
		fmt.Fprintf(stdout, "%s: %s\n", cmdName, msg)
	}
	return 2
}

// acpFailureExit is exit 4 for a named transport failure: the error.code is
// the named acp code (acp_unreachable, acp_timeout, acp_protocol_error,
// acp_rpc_error — all served by the envelope error-code registry), never a
// generic external failure. Unreachable and timeout are retryable while the
// failure is transient; a protocol or RPC error is not retryable as-is.
func acpFailureExit(f flags, cmdName string, err *acp.Error, stdout io.Writer) int {
	retryable := err.Code == acp.ErrUnreachable || err.Code == acp.ErrTimeout
	if f.JSON {
		var details map[string]any
		if err.RPC != nil {
			details = map[string]any{"rpc_code": err.RPC.Code}
		}
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: false,
			Warnings: []string{},
			Error: &EnvelopeError{
				Code: err.Code, Message: err.Msg, Retryable: retryable, Details: details,
			},
			Meta: Meta{ExitCode: 4},
			Next: []NextEntry{},
		})
		return 4
	}
	fmt.Fprintf(stdout, "%s: EXTERNAL FAILURE (%s)\n%s\n", cmdName, err.Code, err.Msg)
	return 4
}

// writeAcpConnect serves the exchange result: the faust/v1 envelope on the
// --json face, a compact one-line summary on the text face.
func writeAcpConnect(f flags, cmdName string, data acpConnectData, stdout io.Writer) {
	if f.JSON {
		writeJSON(stdout, Envelope{
			Schema: "faust/v1", Command: cmdName, OK: true,
			Data: data, Warnings: []string{}, Meta: Meta{ExitCode: 0}, Next: []NextEntry{},
		})
		return
	}
	if data.DryRun {
		fmt.Fprintf(stdout, "%s: would connect method=%s endpoint=%s (no request sent)\n", cmdName, data.Method, data.Endpoint)
		return
	}
	fmt.Fprintf(stdout, "%s: exchanged method=%s endpoint=%s\n", cmdName, data.Method, data.Endpoint)
}
