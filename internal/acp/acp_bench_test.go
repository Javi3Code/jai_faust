package acp

// Benchmarks for the acp hot paths WITHOUT any network: the client-side
// request build and encode, the endpoint hashing, the capability identity
// build, the resolvability gate and the response parse.
//
// Choice: pure-function benchmarks only — no httptest server. The task
// allows a loopback httptest server for the connect path, but the pure
// functions are preferred because they are fully deterministic (no socket
// bind, no loopback scheduling, no port contention in CI) and they carry
// the actual per-invocation CPU cost: the transport (Exchange) is a thin
// net/http wrapper whose own cost is the syscall/network time these
// benchmarks cannot measure deterministically anyway. The request encode
// (json.Marshal of Request) and the response parse (parseRPCResponse) are
// exactly the two CPU-bound halves of one exchange.
//
// Determinism contract: these benchmarks only report ns/op — no wall-clock
// assertions, no thresholds. Fixed synthetic endpoints and payloads (no
// clock, no randomness), so a run is reproducible up to the usual scheduler
// noise.

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// benchEndpoint is a fixed synthetic http endpoint (never dialed: nothing
// here touches the network).
const benchEndpoint = "https://acp.bench.invalid/v1"

// benchStdioEndpoint is a fixed canonical stdio endpoint (absolute command
// path, the one form suite.ACPStdioTarget resolves).
const benchStdioEndpoint = "stdio:///usr/local/bin/acp-bench-connector"

// benchSink keeps the benchmark results observable so the compiler cannot
// elide any of the measured work.
var benchSink any

// BenchmarkDefaultRequest measures the request build: constructing the
// documented default ACP v1 initialize request (DefaultRequest).
func BenchmarkDefaultRequest(b *testing.B) {
	for i := 0; i < b.N; i++ {
		benchSink = DefaultRequest()
	}
}

// BenchmarkRequestMarshal measures the request encode: the json.Marshal of
// the default request — the exact bytes Exchange POSTs as the body.
func BenchmarkRequestMarshal(b *testing.B) {
	req := DefaultRequest()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		body, err := json.Marshal(req)
		if err != nil {
			b.Fatalf("marshal: %v", err)
		}
		benchSink = body
		if len(body) == 0 {
			b.Fatal("marshal: empty body")
		}
	}
}

// BenchmarkEndpointHash measures the endpoint hashing: the first 16 hex
// chars of the sha256 of the declared endpoint — the acp/<hash> capability
// name the gate and the grant paths share.
func BenchmarkEndpointHash(b *testing.B) {
	for i := 0; i < b.N; i++ {
		h := EndpointHash(benchEndpoint)
		benchSink = h
		if len(h) != 16 {
			b.Fatalf("endpoint hash %q is not 16 hex chars", h)
		}
	}
}

// BenchmarkResolvable measures the resolvability gate (the exit-2 refusal
// check the connect command runs before any network call or spawn): the
// http and stdio endpoint forms.
func BenchmarkResolvable(b *testing.B) {
	httpSurface := &manifest.ACP{Endpoint: benchEndpoint}
	stdioSurface := &manifest.ACP{Endpoint: benchStdioEndpoint}
	b.Run("http", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if !Resolvable(httpSurface) {
				b.Fatal("http surface should be resolvable")
			}
		}
	})
	b.Run("stdio", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if !Resolvable(stdioSurface) {
				b.Fatal("stdio surface should be resolvable")
			}
		}
	})
}

// BenchmarkCapability measures the capability identity build: the canonical
// document (suite.ACPDocument) plus its suite.Fingerprint and the
// acp/<endpoint-hash> id — the identity the grant gate resolves per
// invocation.
func BenchmarkCapability(b *testing.B) {
	surface := &manifest.ACP{
		Endpoint:     benchEndpoint,
		Protocol:     "1",
		Capabilities: []string{"tools"},
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c := Capability(surface)
		benchSink = c
		if c.ID == "" || c.Fingerprint == "" {
			b.Fatal("capability identity incomplete")
		}
	}
}

// BenchmarkParseRPCResponse measures the response parse against canned
// payloads — the JSON-RPC 2.0 validation both transports share: a success
// result, an error object, and a malformed body.
func BenchmarkParseRPCResponse(b *testing.B) {
	success := []byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"serverCapabilities":{}}}`)
	rpcError := []byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`)
	malformed := []byte(`this is not json`)
	b.Run("success", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			raw, err := parseRPCResponse(success, benchEndpoint)
			if err != nil {
				b.Fatalf("parse: %v", err)
			}
			benchSink = raw
		}
	})
	b.Run("error_object", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, err := parseRPCResponse(rpcError, benchEndpoint)
			var e *Error
			if !errors.As(err, &e) || e.Code != ErrRPCError {
				b.Fatalf("want %s error, got %v", ErrRPCError, err)
			}
		}
	})
	b.Run("malformed", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, err := parseRPCResponse(malformed, benchEndpoint)
			var e *Error
			if !errors.As(err, &e) || e.Code != ErrProtocolError {
				b.Fatalf("want %s error, got %v", ErrProtocolError, err)
			}
		}
	})
}
