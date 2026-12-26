// Package acp implements the execution half of the declared `acp` surface
// (E1 of odd/tasks/faust-execution-halves.md, S2+S3): the capability identity
// and the single bounded JSON-RPC 2.0 exchange behind `jai_faust acp connect`.
//
// The surface itself ({enabled?, endpoint?, protocol?, capabilities?}) is
// declared in the manifest and decoded by internal/manifest (SPEC §10.12).
// This package turns that declaration into the two things the command needs:
//
//   - the capability identity `acp/<endpoint-hash>` (SPEC §10.16): the
//     canonical document of the declared surface and its suite.Fingerprint —
//     the same fingerprint machinery every other capability uses, built by
//     the one suite.ACPDocument function suite.Resolve also uses, so the
//     grant gate, the grant command paths and the display faces can never
//     disagree;
//   - the transport v1: HTTP and stdio, both hand-rolled JSON-RPC 2.0
//     clients (no new dependency), both a single bounded exchange: ONE
//     request, ONE response, bounded by a context timeout. The HTTP
//     transport is ONE POST over net/http with no child process of any kind.
//     The stdio transport spawns the declared connector child, writes the
//     request to its stdin, reads the response from its stdout and reaps the
//     child before returning — nothing is resident after the invocation ends
//     (invariant 11: no daemon, no resident child, no SIGKILL waiter; the
//     invocation itself reaps the child it spawned) (SPEC §10.16).
//
// The single-exchange bound (S3): one invocation performs one request and
// reads one response; there is no multi-turn session and no state carried
// between invocations.
package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/internal/suite"
)

// CapType is the capability type of the acp surface.
const CapType = "acp"

// The named failure codes of the transport v1. Every one of them maps to
// exit 4 (external_failure) at the command, and every one is served by the
// envelope error-code registry (internal/schema): the failure is named, never
// collapsed into a generic external failure.
const (
	// ErrUnreachable names an endpoint that could not be reached: connection
	// refused, DNS failure, or any other transport error before a response.
	ErrUnreachable = "acp_unreachable"
	// ErrTimeout names an exchange that exceeded its context timeout.
	ErrTimeout = "acp_timeout"
	// ErrProtocolError names a response that is not a JSON-RPC 2.0 response:
	// a non-JSON body, a wrong jsonrpc version, neither result nor error, or
	// a body over the read bound.
	ErrProtocolError = "acp_protocol_error"
	// ErrRPCError names a well-formed JSON-RPC response that carries an error
	// object: the exchange happened, the peer answered a failure.
	ErrRPCError = "acp_rpc_error"
)

// maxResponseBytes bounds the response read: one bounded exchange reads one
// bounded body. A response over the bound is a protocol error, never a
// partial success.
const maxResponseBytes = 1 << 20 // 1 MiB

// Request is one JSON-RPC 2.0 request document. The field order below is the
// wire order: encoding/json marshals struct fields in declaration order, so
// the same request always produces byte-identical bytes. Params is omitted
// when absent (JSON-RPC allows a request without params).
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// DefaultRequest is the documented default request (SPEC §10.16): a minimal
// ACP v1 initialize announcing protocolVersion 1 and empty client
// capabilities. The v1 transport speaks ACP protocol v1, so the default
// always announces protocolVersion 1; the declared `protocol` member
// identifies the surface (it rides in the capability document and the
// envelope data) and `--request <file>` replaces the whole payload.
func DefaultRequest() Request {
	return Request{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  "initialize",
		Params:  json.RawMessage(`{"protocolVersion":1,"clientCapabilities":{}}`),
	}
}

// EndpointHash is the capability name of the acp surface: the first 16 hex
// chars of the sha256 of the declared endpoint. It aliases the one
// suite.EndpointHash function so the gate, the grant paths and suite.Resolve
// share one source.
func EndpointHash(endpoint string) string {
	return suite.EndpointHash(endpoint)
}

// Resolvable reports whether the declared acp surface is declared, not
// disabled (enabled: false), and declares an endpoint one of the v1
// transports can serve: an http:// or https:// URL with a non-empty host, or
// a canonical stdio:// endpoint declaring an absolute command path (the one
// suite.ACPStdioTarget parser the gate and the transport share — the
// 2026-12-22 identity decision refuses the bare-name authority form, so a
// stdio endpoint without an absolute command path is not resolvable). A parse
// error, an empty endpoint, any other scheme, or a stdio endpoint without an
// absolute command path is not resolvable. The refused states of the surface
// are exactly: absent, disabled, empty endpoint, an endpoint neither transport
// can serve.
// Both the gate in `jai_faust acp connect` — which refuses each of them with
// exit 2 before any network call and before any spawn — and the grant paths
// (--allow/--all/--add/--propose, which resolve the capability through this
// rule and therefore find none for a refused state: `grant --allow
// acp/<hash>` fails as capability-not-declared) share it, and suite.Resolve
// emits the acp capability for exactly the complement — the resolvable
// states — so the display, the gate and the grant paths can never disagree
// and no capability exists for a refused state (SPEC §10.16).
func Resolvable(a *manifest.ACP) bool {
	if a == nil || (a.Enabled != nil && !*a.Enabled) || a.Endpoint == "" {
		return false
	}
	u, err := url.Parse(a.Endpoint)
	if err != nil {
		return false
	}
	if (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		return true
	}
	_, _, ok := suite.ACPStdioTarget(a.Endpoint)
	return ok
}

// Capability resolves the acp/<endpoint-hash> capability of the declared acp
// surface: the canonical document is built by the one suite.ACPDocument
// function (the same builder suite.Resolve uses, so the gate, the grant paths
// and the display faces can never disagree), carrying the declared forms
// only, so a change to any declared member produces a new fingerprint and
// therefore needs a new grant (fail-closed drift, the agents/<name>
// precedent). The fingerprint is the one suite.Fingerprint computes for every
// other capability.
func Capability(a *manifest.ACP) suite.Capability {
	doc := suite.ACPDocument(a)
	return suite.Capability{
		ID:          "acp/" + EndpointHash(a.Endpoint),
		Type:        CapType,
		Name:        EndpointHash(a.Endpoint),
		Fingerprint: suite.Fingerprint(doc),
		Doc:         doc,
	}
}

// RPCError is the error object of a JSON-RPC 2.0 response.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Error is one named transport failure. Code is one of the four named codes
// above; Msg is the human sentence; RPC carries the peer's error object for
// ErrRPCError.
type Error struct {
	Code string
	Msg  string
	RPC  *RPCError
}

func (e *Error) Error() string { return e.Msg }

// Exchange performs the single bounded exchange over the HTTP transport:
// ONE POST of the JSON-RPC request to the endpoint, ONE response read back,
// bounded by ctx. It never spawns anything (the stdio transport is
// ExchangeStdio) and never retries — a failure is returned as a named
// *Error, never silently retried. The response is validated as JSON-RPC 2.0
// (parseRPCResponse, shared with the stdio transport): a non-JSON body, a
// wrong jsonrpc version, or a response carrying neither result nor error is
// ErrProtocolError; a response carrying an error object is ErrRPCError; a
// deadline is ErrTimeout; any other transport failure is ErrUnreachable.
func Exchange(ctx context.Context, endpoint string, request Request) (json.RawMessage, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("cannot encode the request: %v", err)}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot build the request for %s: %v", endpoint, err)}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, &Error{Code: ErrTimeout, Msg: fmt.Sprintf("the exchange with %s timed out", endpoint)}
		}
		return nil, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot reach the acp endpoint %s: %v", endpoint, err)}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return nil, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot read the response from %s: %v", endpoint, err)}
	}
	if len(raw) > maxResponseBytes {
		return nil, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("the response from %s exceeds the %d-byte bound", endpoint, maxResponseBytes)}
	}
	return parseRPCResponse(raw, endpoint)
}

// parseRPCResponse validates one response body as a JSON-RPC 2.0 response:
// a non-JSON body, a wrong jsonrpc version, or a response carrying neither
// result nor error is ErrProtocolError; a response carrying an error object
// is ErrRPCError. Shared by the HTTP and the stdio transports so both speak
// exactly the same protocol contract.
func parseRPCResponse(raw []byte, endpoint string) (json.RawMessage, error) {
	var rpc struct {
		JSONRPC string          `json:"jsonrpc"`
		Result  json.RawMessage `json:"result"`
		Error   *RPCError       `json:"error"`
	}
	if err := json.Unmarshal(raw, &rpc); err != nil {
		return nil, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("the response from %s is not a JSON document: %v", endpoint, err)}
	}
	if rpc.JSONRPC != "2.0" {
		return nil, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("the response from %s is not JSON-RPC 2.0 (jsonrpc = %q)", endpoint, rpc.JSONRPC)}
	}
	if rpc.Error != nil {
		return nil, &Error{
			Code: ErrRPCError,
			Msg:  fmt.Sprintf("the acp endpoint answered an error: %d %s", rpc.Error.Code, rpc.Error.Message),
			RPC:  rpc.Error,
		}
	}
	if len(rpc.Result) == 0 {
		return nil, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("the response from %s carries neither result nor error", endpoint)}
	}
	return raw, nil
}

// ContainmentOutcome reports the descendant-containment result of one stdio
// invocation's reap (SPEC §10.16, SECURITY.md "ACP stdio connector risk
// model"). At the reap point the invocation takes ONE process-tree snapshot
// (a single `ps -axo pid=,ppid=` invocation — no daemon, nothing resident,
// invariant 11), BFS's the descendant set of the connector child over the
// ppid tree (the walk follows the ppid chain, not the process group, so a
// descendant that escaped the group with setsid() is found too), terminates
// the descendants (SIGTERM, then SIGKILL on the survivors after the direct
// child's group kill and bounded reap), and re-snapshots to verify that no
// descendant of the original child survives.
//
// This containment NARROWS, but does not close, the setsid escape: a
// descendant that double-forks and reparents to init between the snapshot and
// the kill leaves the ppid chain and is not found here. Full containment would
// need an OS sandbox (seatbelt/sandbox-exec/cgroup) — a separate human
// decision (SECURITY.md, SPEC §10.16).
type ContainmentOutcome struct {
	// Supported is false on non-unix platforms: no descendant containment
	// runs there — the reap keeps the process-group kill and bounded reap
	// only. This is a documented limitation, never a silent no-op claim.
	Supported bool `json:"supported"`
	// Descendants are the pids the snapshot BFS found as descendants of the
	// connector child (sorted).
	Descendants []int `json:"descendants,omitempty"`
	// Survivors are the descendant pids still present in the verification
	// re-snapshot after the terminate sequence (empty when containment was
	// clean).
	Survivors []int `json:"survivors,omitempty"`
	// Verified is true when the verification re-snapshot confirmed that no
	// descendant of the original child survives (trivially true when the
	// descendant set was empty).
	Verified bool `json:"verified"`
	// Note carries a non-fatal caveat: a snapshot failure, or the non-unix
	// limitation. Never a verdict on the exchange itself.
	Note string `json:"note,omitempty"`
}

// ExchangeStdio performs the single bounded exchange over a stdio connector
// (SPEC §10.16): spawn the declared child (the canonical stdio endpoint form —
// the command MUST be an absolute path, parsed by the one suite.ACPStdioTarget
// function the gate and suite.Resolve share — the command is spawned as argv
// directly, no shell, no PATH resolution), write ONE newline-delimited
// JSON-RPC 2.0 request to its stdin, read ONE response line from its stdout,
// and reap the child before returning — nothing is resident after the
// invocation ends (invariant 11). The child runs in its own process group, and
// the group kill applies on every outcome — success, timeout, protocol error
// or spawn death; on top of it the reap CONTAINS the child's descendants
// (one process-tree snapshot, a BFS over the ppid tree, SIGTERM/SIGKILL on
// the descendants, a verification re-snapshot — see ContainmentOutcome), so a
// connector that forked a background descendant — even one that escaped the
// process group with setsid() — is contained, narrowing (not closing: the
// double-fork/reparent residual race is documented in SECURITY.md and
// SPEC §10.16) the setsid escape; the invocation itself does the reaping
// (bounded, so an escaped descendant cannot hang it), there is no SIGKILL
// waiter and no detached child. The child's environment follows the declared env_policy (the
// 2026-12-22 decision): manifest.ACPEnvPolicyMinimal gives the child ONLY PATH
// and HOME, nothing else from the parent environment; any other value
// ("inherit", the default, and the byte-identical behavior of an absent
// member) leaves the child inheriting the parent environment exactly as
// before. The child's stderr never rides the JSON-RPC stream: it is discarded,
// so the protocol stream is stdout only (documented choice). The response is
// validated exactly like the HTTP transport's response (parseRPCResponse): a
// deadline is ErrTimeout, a spawn or read failure is ErrUnreachable, a
// non-JSON-RPC line is ErrProtocolError, an error object is ErrRPCError. It
// never retries — a failure is returned as a named *Error. On every outcome
// the reap contains the child's descendants (see ContainmentOutcome):
// ExchangeStdio discards the outcome; ExchangeStdioWithContainment reports it.
func ExchangeStdio(ctx context.Context, endpoint string, request Request, envPolicy string) (json.RawMessage, error) {
	resp, _, err := exchangeStdio(ctx, endpoint, request, envPolicy)
	return resp, err
}

// ExchangeStdioWithContainment is the additive reporting face of
// ExchangeStdio: the identical single bounded exchange, plus the
// descendant-containment outcome of the reap (ContainmentOutcome). The
// outcome is reported on every invocation end — success, timeout, protocol
// error or spawn death — because the containment runs at the reap point on
// every outcome. The envelope data and the execution audit live in
// internal/cli; surfacing the outcome there is a follow-up outside this
// package.
func ExchangeStdioWithContainment(ctx context.Context, endpoint string, request Request, envPolicy string) (json.RawMessage, ContainmentOutcome, error) {
	return exchangeStdio(ctx, endpoint, request, envPolicy)
}

// exchangeStdio is the shared body of ExchangeStdio and
// ExchangeStdioWithContainment: the single bounded exchange plus the reap
// with descendant containment. The containment outcome is returned on every
// path (the reap runs on every outcome).
func exchangeStdio(ctx context.Context, endpoint string, request Request, envPolicy string) (json.RawMessage, ContainmentOutcome, error) {
	name, args, ok := suite.ACPStdioTarget(endpoint)
	if !ok {
		return nil, ContainmentOutcome{}, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("the acp endpoint %s declares no runnable stdio command: the command must be an absolute path", endpoint)}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, ContainmentOutcome{}, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("cannot encode the request: %v", err)}
	}
	cmd := exec.Command(name, args...)
	// The environment-inheritance policy (SPEC §10.16): "minimal" gives the
	// child ONLY PATH and HOME — nothing else from the parent environment;
	// "inherit" (the default, and the byte-identical behavior of an absent
	// member) leaves cmd.Env nil, so the child inherits the parent
	// environment exactly as before the member existed.
	if envPolicy == manifest.ACPEnvPolicyMinimal {
		cmd.Env = minimalChildEnv()
	}
	// The child's stderr is discarded: it must never corrupt the JSON-RPC
	// stream, and the single-exchange contract has no use for it.
	cmd.Stderr = io.Discard
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, ContainmentOutcome{}, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot spawn the acp stdio connector %q: %v", name, err)}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, ContainmentOutcome{}, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot spawn the acp stdio connector %q: %v", name, err)}
	}
	// Its own process group, so a timeout kills the child and everything it
	// started instead of leaking grandchildren (the baseline check precedent).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, ContainmentOutcome{}, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot spawn the acp stdio connector %q: %v", name, err)}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	// Write the ONE request line, then close stdin: EOF tells a well-behaved
	// connector the exchange is over. The request is small enough for the
	// pipe buffer, so the write cannot block against a child that never
	// reads; a failed write (the child died) is irrelevant — the read side
	// decides the verdict.
	go func() {
		stdin.Write(append(body, '\n'))
		stdin.Close()
	}()

	raw, perr := readStdioResponse(ctx, stdout, endpoint)
	// The exchange is decided: reap the child now so nothing is resident
	// after the invocation (invariant 11), on every outcome — success,
	// timeout, protocol error or spawn death. The reap contains the child's
	// descendants too (snapshot → BFS → SIGTERM descendants → group kill the
	// child → bounded reap → SIGKILL survivors → verify re-snapshot).
	reapOutcome := reapStdioChild(cmd, done)
	if perr != nil {
		return nil, reapOutcome, perr
	}
	resp, err := parseRPCResponse(raw, endpoint)
	return resp, reapOutcome, err
}

// minimalChildEnv builds the environment of a stdio connector child under the
// minimal env_policy (SPEC §10.16, the 2026-12-22 decision): PATH and HOME
// only, nothing else from the parent environment. Both keys ride with the
// parent's values (possibly empty), so the child's environment is exactly
// these two variables — deterministic and leak-free. The command is an
// absolute path (the identity decision), so PATH is a convenience for the
// child, never the exec resolution.
func minimalChildEnv() []string {
	return []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
	}
}

// reapDeadline bounds how long the reap waits for the child's Wait goroutine
// after the group kill. A descendant that escaped the child's process group
// (setsid) and keeps the inherited stderr pipe open blocks the stderr copier —
// and therefore cmd.Wait() — forever, so an unbounded wait would hang the
// invocation even though the exchange is already decided. After the deadline
// the invocation proceeds and returns: everything the child started inside its
// own group is dead, and an escaped descendant is the connector's own doing,
// not something the invocation can reap.
const reapDeadline = 3 * time.Second

// reapStdioChild reaps the child on EVERY outcome — success, timeout,
// protocol error or spawn death — and contains the child's DESCENDANTS
// (SPEC §10.16, SECURITY.md "ACP stdio connector risk model"):
//
//  1. phase 1 (unix): ONE process-tree snapshot (`ps -axo pid=,ppid=`), the
//     BFS descendant set of the child, SIGTERM to every descendant; on
//     non-unix the branch reports Supported=false and nothing changes
//     (documented limitation, not a silent no-op);
//  2. the existing child kill: the process group (SIGKILL — the invocation
//     itself does the reaping, there is no resident SIGKILL waiter) so a
//     connector that forked a background descendant leaves nothing resident
//     after the invocation (invariant 11), followed by the bounded wait for
//     the Wait goroutine (reapDeadline);
//  3. phase 2 (unix): SIGKILL the descendants that survived the SIGTERM, then
//     re-snapshot (bounded) and verify that no descendant of the original
//     child survives.
//
// It returns the containment outcome. The kill of the child itself is
// prompt, so the window for the child's pid to be recycled is negligible, and
// killing an already-empty group is a harmless ESRCH. The containment
// narrows but does not close the setsid escape: a descendant that double-
// forks and reparents to init between the snapshot and the kill is not found
// (residual race, documented in SECURITY.md and SPEC §10.16).
func reapStdioChild(cmd *exec.Cmd, done <-chan error) ContainmentOutcome {
	var outcome ContainmentOutcome
	if cmd.Process != nil {
		outcome = containStdioDescendants(cmd.Process.Pid)
	}
	if cmd.Process != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	select {
	case <-done:
	case <-time.After(reapDeadline):
	}
	if cmd.Process != nil {
		outcome = finishContainment(cmd.Process.Pid, outcome)
	}
	return outcome
}

// errResponseBound is the sentinel for a response line over the read bound.
var errResponseBound = errors.New("response bound exceeded")

// readStdioResponse reads ONE response line from the child's stdout: the
// first non-empty line, bounded at maxResponseBytes. It never blocks past
// ctx: the read runs in a goroutine and the deadline is observed here, so a
// child that never answers cannot hang the invocation (the caller kills the
// child's group, which closes the pipe and releases the reader). A child
// that exits without answering — or any other read failure — is
// ErrUnreachable; a line over the bound is ErrProtocolError; a deadline is
// ErrTimeout.
func readStdioResponse(ctx context.Context, stdout io.Reader, endpoint string) ([]byte, *Error) {
	type outcome struct {
		line []byte
		err  error
	}
	ch := make(chan outcome, 1)
	go func() {
		r := bufio.NewReader(io.LimitReader(stdout, maxResponseBytes+1))
		var total int
		for {
			line, err := r.ReadBytes('\n')
			total += len(line)
			if total > maxResponseBytes {
				ch <- outcome{nil, errResponseBound}
				return
			}
			trimmed := bytes.Trim(line, " \t\r\n")
			if len(trimmed) > 0 {
				ch <- outcome{trimmed, nil}
				return
			}
			if err != nil {
				ch <- outcome{nil, err}
				return
			}
		}
	}()
	select {
	case res := <-ch:
		if res.err != nil {
			if errors.Is(res.err, errResponseBound) {
				return nil, &Error{Code: ErrProtocolError, Msg: fmt.Sprintf("the response from %s exceeds the %d-byte bound", endpoint, maxResponseBytes)}
			}
			return nil, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("the acp stdio connector %s exited without answering: %v", endpoint, res.err)}
		}
		return res.line, nil
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, &Error{Code: ErrTimeout, Msg: fmt.Sprintf("the exchange with %s timed out", endpoint)}
		}
		return nil, &Error{Code: ErrUnreachable, Msg: fmt.Sprintf("cannot reach the acp endpoint %s: %v", endpoint, ctx.Err())}
	}
}
