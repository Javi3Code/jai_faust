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
//   - the transport v1: HTTP only. A hand-rolled JSON-RPC 2.0 client over
//     net/http (no new dependency): ONE POST with a single JSON-RPC request,
//     ONE response read back, bounded by a context timeout. No child process
//     of any kind — no SIGKILL waiter, no detached child, no resident
//     process (invariant 11: v1 has no child at all). Spawning a stdio
//     connector is an explicit open loop for a later unit (SPEC §10.16).
//
// The single-exchange bound (S3): one invocation performs one request and
// reads one response; there is no multi-turn session and no state carried
// between invocations.
package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/Javi3Code/jai_faust/internal/manifest"
	"github.com/Javi3Code/jai_faust/internal/suite"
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
// disabled (enabled: false), and declares an endpoint the v1 transport can
// serve: an http:// or https:// URL with a non-empty host (a parse error, an
// empty endpoint, or any other scheme is not resolvable). The refused states
// of the surface are exactly four: absent, disabled, empty endpoint,
// non-http(s) endpoint. Both the gate in `jai_faust acp connect` — which
// refuses each of them with exit 2 before any network call — and the grant
// paths (--allow/--all/--add/--propose, which resolve the capability through
// this rule and therefore find none for a refused state: `grant --allow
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
	return (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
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

// Exchange performs the single bounded exchange: ONE POST of the JSON-RPC
// request to the endpoint, ONE response read back, bounded by ctx. It never
// spawns anything (invariant 11: v1 has no child at all) and never retries —
// a failure is returned as a named *Error, never silently retried. The
// response is validated as JSON-RPC 2.0: a non-JSON body, a wrong jsonrpc
// version, or a response carrying neither result nor error is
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