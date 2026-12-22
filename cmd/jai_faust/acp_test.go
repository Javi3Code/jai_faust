package main

// acp command tests (E1 of odd/tasks/faust-execution-halves.md, S2+S3):
// `jai_faust acp connect [--request <file>]` — the second EXECUTION half of
// the declared acp surface, under the machine-grant trust model.
//
// The rules pinned here:
//   - the declared `acp` surface is read from the validated manifest; no
//     surface → exit 2 (config: not declared); `enabled: false` → exit 2
//     (config: disabled); no endpoint → exit 2; an endpoint neither
//     transport can serve — a non-http(s) URL, or a stdio endpoint without a
//     runnable command — → exit 2;
//   - grant gate: the capability `acp/<endpoint-hash>` is checked through the
//     existing grant machinery BEFORE any network call and any spawn; no
//     matching grant → exit 5 and the test server never received a call and
//     the connector child was never started;
//   - transport v1: HTTP and stdio, both a single bounded exchange — one
//     request, one response, bounded by a context timeout. The HTTP transport
//     is one POST with no child process; the stdio transport spawns the
//     connector child for the exchange and reaps it before returning — no
//     detached process, no resident process (invariant 11);
//   - the default request (no --request) is a minimal ACP v1 initialize
//     announcing protocolVersion 1; --request <file> supplies the
//     method/params/id payload and is forwarded verbatim;
//   - the response is wrapped into a faust/v1 envelope on stdout (--json);
//     the text face prints a compact summary;
//   - unreachable endpoint / timeout / protocol error → exit 4 with the named
//     error code (acp_unreachable, acp_timeout, acp_protocol_error,
//     acp_rpc_error);
//   - --dry-run performs no network call and needs no grant;
//   - exit codes only 0/1/2/3/4/5; non-interactive; no spawn.
//
// Hermetic: every test gets its own HOME, config dir and state dir. The only
// network is the httptest server the test itself runs on loopback; the stdio
// tests spawn a tiny test connector script (sh) as the child and pin that it
// is reaped when the invocation ends.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// acpManifest builds a minimal valid manifest declaring the acp surface with
// the given YAML body (the members under `acp:`).
func acpManifest(t *testing.T, acpBody string) string {
	t.Helper()
	return fmt.Sprintf(`version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust acp tests.
path: "."
%s
`, acpBody)
}

// acpEndpointHash is the test-side independent implementation of the
// capability name rule: the first 16 hex chars of the sha256 of the endpoint
// string. Pinning it here (not importing internal/acp) keeps the golden test
// honest about the contract the binary serves.
func acpEndpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])[:16]
}

// acpGrant grants the acp/<endpoint-hash> capability through the grant CLI —
// the owner's act, the same path a human takes.
func acpGrant(t *testing.T, bin, repo string, env []string, capID string) {
	t.Helper()
	r := runIn(t, bin, repo, env, "grant", "--allow", capID, "--json")
	if r.exit != 0 {
		t.Fatalf("grant --allow %s exit = %d, want 0 (stdout: %q stderr: %q)", capID, r.exit, r.stdout, r.stderr)
	}
}

// acpErrorFrom decodes the faust/v1 envelope error object.
func acpErrorFrom(t *testing.T, r runResult) map[string]any {
	t.Helper()
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v (stdout: %q)", err, r.stdout)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil {
		t.Fatalf("envelope carries no error object: %q", r.stdout)
	}
	return errObj
}

// acpCapture is one httptest server that records every request it receives
// and answers with a fixed JSON-RPC result. The hit counter is what the
// no-grant test asserts stayed at zero: no grant → no network call of any
// kind.
type acpCapture struct {
	mu       sync.Mutex
	hits     int
	body     string
	contentT string
	method   string
}

func (c *acpCapture) handler(result string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, 0, 4096)
		tmp := make([]byte, 1024)
		for {
			n, err := r.Body.Read(tmp)
			buf = append(buf, tmp[:n]...)
			if err != nil {
				break
			}
		}
		c.mu.Lock()
		c.hits++
		c.body = string(buf)
		c.contentT = r.Header.Get("Content-Type")
		c.method = r.Method
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, result)
	}
}

func (c *acpCapture) snapshot() (hits int, body, contentT, method string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.body, c.contentT, c.method
}

// closedEndpoint returns an http endpoint on a port nothing listens on: the
// unreachable-endpoint failure mode without a firewall or a race on a fixed
// port.
func closedEndpoint(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// ---- no declared surface: exit 2, config error --------------------------------

func TestAcpNoSurfaceExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, ``))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "no acp surface declared") {
		t.Fatalf("message must name the missing surface: %q", msg)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 2 {
		t.Fatalf("meta.exit_code must mirror 2: %v", envDoc["meta"])
	}
}

// ---- enabled: false: exit 2, config error (disabled) --------------------------

func TestAcpDisabledExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: false\n  endpoint: \"http://127.0.0.1:9000/acp\"\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "disabled") {
		t.Fatalf("message must name the disabled surface: %q", msg)
	}
}

// ---- no endpoint: exit 2 (the v1 transport needs one) -------------------------

func TestAcpNoEndpointExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "no endpoint") {
		t.Fatalf("message must name the missing endpoint: %q", msg)
	}
	// The v1 transports are HTTP and stdio: the message must not claim the
	// transport is HTTP-only.
	if !strings.Contains(msg, "stdio") {
		t.Fatalf("the no-endpoint message must name both v1 transports (HTTP and stdio), not claim HTTP-only: %q", msg)
	}
}

// ---- non-http(s), non-stdio endpoint: exit 2 --------------------------------

func TestAcpNonHTTPSchemeExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n  endpoint: \"ws://127.0.0.1:9000/acp\"\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "http(s)") {
		t.Fatalf("message must name the HTTP-only transport: %q", msg)
	}
}

// ---- stdio endpoint without a runnable command: exit 2 -----------------------
//
// The stdio transport (SPEC §10.16) accepts a stdio:// endpoint that declares
// a runnable command; one that declares none (the bare `stdio://` form) is a
// config error, refused with exit 2 before the grant gate and before any
// spawn of any kind. A stdio endpoint WITH a command is resolvable and is
// covered by the stdio golden tests below.
func TestAcpStdioWithoutCommandExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n  endpoint: \"stdio://\"\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, "no runnable command") {
		t.Fatalf("message must name the missing stdio command: %q", msg)
	}
	// The bare stdio:// refusal is the "no runnable command" diagnostic, kept
	// distinct from the "malformed stdio endpoint" one.
	if strings.Contains(msg, "malformed") {
		t.Fatalf("the bare stdio:// refusal must be distinct from the malformed diagnostic: %q", msg)
	}
}

// ---- grant paths: a refused endpoint has no capability to grant ---------------
//
// The grant paths (--allow/--all/--add/--propose) resolve the acp capability
// through acp.Resolvable, so a refused endpoint — an unknown scheme or a
// stdio endpoint without a runnable command, states `acp connect` refuses
// with exit 2 — has no acp capability at all: `grant --allow acp/<hash>`
// fails as capability-not-declared (exit 3, not_found), the same shape every
// unknown capability gets. The http and stdio happy paths still grant and
// connect (TestAcpHappyPathDefaultRequest and the stdio golden tests).
func TestAcpGrantRefusedEndpointNotDeclaredExit3(t *testing.T) {
	bin := faustBin(t)
	for _, endpoint := range []string{"ws://x", "stdio://"} {
		t.Run(endpoint, func(t *testing.T) {
			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
			env := runtimeEnv(t)

			r := runIn(t, bin, repo, env, "grant", "--allow", "acp/"+acpEndpointHash(endpoint), "--json")
			if r.exit != 3 {
				t.Fatalf("grant --allow on a refused endpoint exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			errObj := acpErrorFrom(t, r)
			if errObj["code"] != "not_found" {
				t.Fatalf("error.code wrong: %v", errObj)
			}
			msg, _ := errObj["message"].(string)
			if !strings.Contains(msg, "is not declared in jai_faust.yml") {
				t.Fatalf("message must name the not-declared capability: %q", msg)
			}
			var envDoc map[string]any
			json.Unmarshal([]byte(r.stdout), &envDoc)
			if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 3 {
				t.Fatalf("meta.exit_code must mirror 3: %v", envDoc["meta"])
			}
		})
	}
}

// ---- grant gate: no grant → exit 5 and the server never received a call --------

func TestAcpNoGrantExit5NoRequestSent(t *testing.T) {
	bin := faustBin(t)
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	defer srv.Close()

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", srv.URL)))
	env := runtimeEnv(t)
	// No grant: the acp/<endpoint-hash> capability is not granted.

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 5 {
		t.Fatalf("acp connect exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 5 {
		t.Fatalf("meta.exit_code must mirror 5: %v", envDoc["meta"])
	}
	// The refusal names the capability and asks a human — never a runnable
	// grant command in next (S28.1).
	next, _ := envDoc["next"].([]any)
	if len(next) == 0 {
		t.Fatalf("next must carry the ask-the-human entry: %v", envDoc["next"])
	}
	for _, n := range next {
		row, _ := n.(map[string]any)
		if row["command"] != nil {
			t.Fatalf("a refusal must not hand a runnable grant command in next: %v", row)
		}
	}
	// NO network call of any kind: the test server never received a request.
	if hits, _, _, _ := cap.snapshot(); hits != 0 {
		t.Fatalf("ungranted run sent %d request(s) to the endpoint", hits)
	}
}

// ---- happy path: default request, envelope shape, request forwarded -----------

func TestAcpHappyPathDefaultRequest(t *testing.T) {
	bin := faustBin(t)
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"server":"demo"}}`))
	defer srv.Close()

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n  protocol: \"1\"\n", srv.URL)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(srv.URL))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v", err)
	}
	if envDoc["ok"] != true || envDoc["schema"] != "faust/v1" || envDoc["command"] != "acp connect" {
		t.Fatalf("envelope shape wrong: %v", envDoc)
	}
	data, _ := envDoc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %v", envDoc)
	}
	if data["endpoint"] != srv.URL {
		t.Fatalf("data.endpoint = %v, want %q", data["endpoint"], srv.URL)
	}
	if data["method"] != "initialize" {
		t.Fatalf("data.method = %v, want initialize (the documented default request)", data["method"])
	}
	if data["action"] != "exchanged" {
		t.Fatalf("data.action = %v, want exchanged", data["action"])
	}
	if data["protocol"] != "1" {
		t.Fatalf("data.protocol = %v, want the declared \"1\"", data["protocol"])
	}
	// The default request: a minimal ACP v1 initialize.
	req, _ := data["request"].(map[string]any)
	if req == nil {
		t.Fatalf("data.request missing: %v", data)
	}
	if req["jsonrpc"] != "2.0" || req["method"] != "initialize" {
		t.Fatalf("data.request wrong: %v", req)
	}
	params, _ := req["params"].(map[string]any)
	if params == nil || params["protocolVersion"].(float64) != 1 {
		t.Fatalf("the default request must announce protocolVersion 1: %v", req)
	}
	// The response is wrapped into the envelope.
	resp, _ := data["response"].(map[string]any)
	if resp == nil {
		t.Fatalf("data.response missing: %v", data)
	}
	result, _ := resp["result"].(map[string]any)
	if result == nil || result["ok"] != true || result["server"] != "demo" {
		t.Fatalf("data.response.result wrong: %v", resp)
	}

	// The request was forwarded: one POST, JSON content type, the exact
	// default request body.
	hits, body, contentT, method := cap.snapshot()
	if hits != 1 {
		t.Fatalf("the endpoint received %d requests, want exactly 1 (single bounded exchange)", hits)
	}
	if method != "POST" || contentT != "application/json" {
		t.Fatalf("request must be one POST with Content-Type application/json, got %s %s", method, contentT)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatalf("forwarded body is not JSON: %q", body)
	}
	if sent["jsonrpc"] != "2.0" || sent["method"] != "initialize" {
		t.Fatalf("forwarded request wrong: %v", sent)
	}
	if sent["id"].(float64) != 1 {
		t.Fatalf("forwarded request id wrong: %v", sent["id"])
	}
}

// ---- happy path text face: compact summary ------------------------------------

func TestAcpHappyPathTextFace(t *testing.T) {
	bin := faustBin(t)
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	defer srv.Close()

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", srv.URL)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(srv.URL))

	r := runIn(t, bin, repo, env, "acp", "connect")
	if r.exit != 0 {
		t.Fatalf("text acp connect exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "exchanged") || !strings.Contains(r.stdout, "initialize") {
		t.Fatalf("text face must print the compact summary, got %q", r.stdout)
	}
}

// ---- --request <file>: the payload is forwarded --------------------------------

func TestAcpRequestFileForwarded(t *testing.T) {
	bin := faustBin(t)
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":7,"result":{"answered":true}}`))
	defer srv.Close()

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", srv.URL)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(srv.URL))

	reqFile := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(reqFile, []byte(`{"method":"prompt","params":{"text":"hi"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "acp", "connect", "--request", reqFile, "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect --request exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["method"] != "prompt" {
		t.Fatalf("data.method = %v, want prompt", data["method"])
	}
	_, body, _, _ := cap.snapshot()
	var sent map[string]any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		t.Fatalf("forwarded body is not JSON: %q", body)
	}
	if sent["method"] != "prompt" {
		t.Fatalf("forwarded method wrong: %v", sent)
	}
	params, _ := sent["params"].(map[string]any)
	if params == nil || params["text"] != "hi" {
		t.Fatalf("forwarded params wrong: %v", sent)
	}
	if sent["id"].(float64) != 1 {
		t.Fatalf("a request file without an id gets the documented default id 1: %v", sent["id"])
	}
}

// ---- --request failures: missing file exit 3, malformed exit 2 -----------------

func TestAcpRequestFileFailures(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n  endpoint: \"http://127.0.0.1:9000/acp\"\n"))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash("http://127.0.0.1:9000/acp"))

	// Missing file: not_found, exit 3.
	r := runIn(t, bin, repo, env, "acp", "connect", "--request", filepath.Join(repo, "nope.json"), "--json")
	if r.exit != 3 {
		t.Fatalf("missing --request file exit = %d, want 3 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if errObj := acpErrorFrom(t, r); errObj["code"] != "not_found" {
		t.Fatalf("error.code wrong: %v", errObj)
	}

	// Malformed JSON: config_invalid, exit 2.
	badFile := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badFile, []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = runIn(t, bin, repo, env, "acp", "connect", "--request", badFile, "--json")
	if r.exit != 2 {
		t.Fatalf("malformed --request file exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if errObj := acpErrorFrom(t, r); errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}

	// A JSON document without a method: config_invalid, exit 2.
	noMethod := filepath.Join(t.TempDir(), "nomethod.json")
	if err := os.WriteFile(noMethod, []byte(`{"params":{"x":1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = runIn(t, bin, repo, env, "acp", "connect", "--request", noMethod, "--json")
	if r.exit != 2 {
		t.Fatalf("method-less --request file exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
}

// ---- unreachable endpoint: exit 4, acp_unreachable ------------------------------

func TestAcpUnreachableExit4(t *testing.T) {
	bin := faustBin(t)
	endpoint := closedEndpoint(t)
	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 4 {
		t.Fatalf("unreachable endpoint exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "acp_unreachable" {
		t.Fatalf("error.code = %v, want acp_unreachable", errObj["code"])
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	if meta, _ := envDoc["meta"].(map[string]any); meta["exit_code"].(float64) != 4 {
		t.Fatalf("meta.exit_code must mirror 4: %v", envDoc["meta"])
	}
}

// ---- timeout: exit 4, acp_timeout (the exchange is bounded by a context) -------

func TestAcpTimeoutExit4(t *testing.T) {
	bin := faustBin(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never answer before the client's context deadline (1s): the handler
		// sleeps past it, so the client's bounded exchange times out. The
		// write after the sleep goes to a closed connection and is ignored.
		time.Sleep(2 * time.Second)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer srv.Close()

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", srv.URL)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(srv.URL))

	r := runIn(t, bin, repo, env, "acp", "connect", "--timeout", "1", "--json")
	if r.exit != 4 {
		t.Fatalf("timed-out exchange exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "acp_timeout" {
		t.Fatalf("error.code = %v, want acp_timeout", errObj["code"])
	}
}

// ---- protocol errors: exit 4 with the named codes -------------------------------

func TestAcpProtocolErrorExit4(t *testing.T) {
	bin := faustBin(t)
	cases := []struct {
		name string
		body string
		code string
	}{
		{"non-JSON body", "this is not json", "acp_protocol_error"},
		{"JSON but not JSON-RPC", `{"hello":"world"}`, "acp_protocol_error"},
		{"JSON-RPC without result or error", `{"jsonrpc":"2.0","id":1}`, "acp_protocol_error"},
		{"JSON-RPC error response", `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`, "acp_rpc_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()

			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", srv.URL)))
			env := runtimeEnv(t)
			acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(srv.URL))

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 4 {
				t.Fatalf("%s: exit = %d, want 4 (stdout: %q stderr: %q)", tc.name, r.exit, r.stdout, r.stderr)
			}
			errObj := acpErrorFrom(t, r)
			if errObj["code"] != tc.code {
				t.Fatalf("%s: error.code = %v, want %s", tc.name, errObj["code"], tc.code)
			}
		})
	}
}

// ---- --dry-run: no network call, no grant needed --------------------------------

func TestAcpDryRunNoNetworkNoGrant(t *testing.T) {
	bin := faustBin(t)
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	defer srv.Close()

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", srv.URL)))
	env := runtimeEnv(t)
	// No grant: --dry-run needs no grant (the launch/up/memory precedent).

	r := runIn(t, bin, repo, env, "acp", "connect", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["action"] != "would_connect" || data["dry_run"] != true {
		t.Fatalf("dry-run data wrong: %v", data)
	}
	if data["method"] != "initialize" || data["endpoint"] != srv.URL {
		t.Fatalf("dry-run must report the exchange it would perform: %v", data)
	}
	if hits, _, _, _ := cap.snapshot(); hits != 0 {
		t.Fatalf("dry-run sent %d request(s), want 0", hits)
	}
}

// ---- usage: missing/unknown verb, wrong arity, bad flags ------------------------

func TestAcpUsage(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n  endpoint: \"http://127.0.0.1:9000/acp\"\n"))
	env := runtimeEnv(t)

	for _, verb := range [][]string{
		{"acp", "--json"},
		{"acp", "frobnicate", "--json"},
		{"acp", "connect", "extra", "--json"},
		{"acp", "connect", "--timeout", "0", "--json"},
		{"acp", "connect", "--timeout", "abc", "--json"},
		{"acp", "connect", "--request"},
		{"memory", "list", "--request", "x", "--json"},
	} {
		r := runIn(t, bin, repo, env, verb...)
		if r.exit != 1 {
			t.Fatalf("%v exit = %d, want 1 (stdout: %q stderr: %q)", verb, r.exit, r.stdout, r.stderr)
		}
	}
}

// ---- the command is served: schema tree and help text ---------------------------

func TestAcpServedInSchemaAndHelp(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n  endpoint: \"http://127.0.0.1:9000/acp\"\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("schema exit = %d, want 0", r.exit)
	}
	data := envelopeData(t, r)
	commands, _ := data["commands"].([]any)
	seen := map[string]string{}
	for _, c := range commands {
		row, _ := c.(map[string]any)
		name, _ := row["name"].(string)
		class, _ := row["class"].(string)
		seen[name] = class
	}
	if got, ok := seen["acp connect"]; !ok {
		t.Fatalf("command %q missing from the served command tree", "acp connect")
	} else if got != "write" {
		t.Fatalf("command %q class = %q, want write", "acp connect", got)
	}

	h := runIn(t, bin, repo, env, "--help")
	if h.exit != 0 {
		t.Fatalf("help exit = %d", h.exit)
	}
	if !strings.Contains(h.stdout, "acp connect") {
		t.Fatalf("help must document the acp command: %q", h.stdout)
	}
}

// ---- display gap closed: both execution capabilities ride the read faces --------

func TestAcpExecutionCapabilitiesDisplayed(t *testing.T) {
	bin := faustBin(t)
	env := runtimeEnv(t)

	// Declared: both execution capabilities appear in plan and session.
	both := acpManifest(t, "memory:\n  backend: file\nacp:\n  enabled: true\n  endpoint: \"http://127.0.0.1:9000/acp\"\n")
	repo := fixtureRepo(t, both)

	r := runIn(t, bin, repo, env, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	planIDs := capabilityIDs(t, r)
	if !planIDs["memory/file"] {
		t.Fatalf("plan must display the memory/<backend> capability: %v", planIDs)
	}
	if !planIDs["acp/"+acpEndpointHash("http://127.0.0.1:9000/acp")] {
		t.Fatalf("plan must display the acp/<endpoint-hash> capability: %v", planIDs)
	}

	r = runIn(t, bin, repo, env, "session", "--json")
	if r.exit != 0 {
		t.Fatalf("session exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	sessionIDs := capabilityIDs(t, r)
	if !sessionIDs["memory/file"] || !sessionIDs["acp/"+acpEndpointHash("http://127.0.0.1:9000/acp")] {
		t.Fatalf("session must display both execution capabilities: %v", sessionIDs)
	}

	// Not declared: neither appears.
	plain := fixtureRepo(t, acpManifest(t, ``))
	r = runIn(t, bin, plain, env, "plan", "--json")
	if r.exit != 0 {
		t.Fatalf("plan (plain) exit = %d, want 0", r.exit)
	}
	plainIDs := capabilityIDs(t, r)
	for id := range plainIDs {
		if strings.HasPrefix(id, "memory/") || strings.HasPrefix(id, "acp/") {
			t.Fatalf("an undeclared execution surface must not display a capability: %v", plainIDs)
		}
	}
}

// ---- the stdio transport (SPEC §10.16): golden tests -------------------------
//
// The stdio half of `acp connect`: a declared stdio:// endpoint spawns the
// connector child for ONE bounded JSON-RPC 2.0 exchange over the child's
// stdio — one request line written to the child's stdin, one response line
// read from its stdout — under the same acp/<endpoint-hash> machine grant as
// the HTTP transport. The child is reaped when the invocation ends: nothing
// is resident after exit (invariant 11). The grant gate runs before any
// spawn: no matching grant → exit 5 and the child is NEVER started.

// stdioConnectorFixture writes a test connector script into dir. The script
// records its own pid (the spawn marker and the residency pin), reads one
// request line from stdin, logs it, then per mode:
//
//   - "answer": prints the response line (from the response argument);
//   - "sleep":  sleeps past any bounded timeout (the timeout case);
//   - "silent": exits without answering (the dead-connector case).
//
// The script also writes noise to stderr before answering, pinning that the
// child's stderr never corrupts the JSON-RPC stream (the transport discards
// it). It returns the script path; the pid and request-log files are
// child.pid and request.log beside it.
func stdioConnectorFixture(t *testing.T, dir, mode, response string) string {
	t.Helper()
	pidFile := filepath.Join(dir, "child.pid")
	logFile := filepath.Join(dir, "request.log")
	respFile := filepath.Join(dir, "response.txt")
	if mode == "answer" {
		if err := os.WriteFile(respFile, []byte(response+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var tail string
	switch mode {
	case "answer":
		tail = fmt.Sprintf("cat %s\n", respFile)
	case "sleep":
		tail = "sleep 30\n"
	case "silent":
	default:
		t.Fatalf("unknown connector mode %q", mode)
	}
	body := fmt.Sprintf(`#!/bin/sh
echo $$ > %s
echo "connector stderr noise" >&2
read -r req || true
printf '%%s\n' "$req" > %s
%s`, pidFile, logFile, tail)
	script := filepath.Join(dir, "connector.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// stdioChildPid reads the pid the connector script recorded, waiting briefly
// for the child to have started.
func stdioChildPid(t *testing.T, dir string) int {
	t.Helper()
	var pid int
	waitFor(t, func() bool {
		data, err := os.ReadFile(filepath.Join(dir, "child.pid"))
		if err != nil {
			return false
		}
		_, err = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid)
		return err == nil && pid > 0
	}, "the connector child never started (no child.pid)")
	return pid
}

// TestAcpStdioHappyPathDefaultRequest: the stdio exchange end to end — the
// default initialize request is written to the child's stdin as ONE
// newline-delimited JSON-RPC 2.0 line, the child's response line is wrapped
// into the faust/v1 envelope, and the child is reaped: nothing is resident
// after the invocation ends (invariant 11).
func TestAcpStdioHappyPathDefaultRequest(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioConnectorFixture(t, dir, "answer",
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}`)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n  protocol: \"1\"\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect (stdio) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("stdout not JSON: %v (stdout: %q)", err, r.stdout)
	}
	if envDoc["ok"] != true || envDoc["schema"] != "faust/v1" || envDoc["command"] != "acp connect" {
		t.Fatalf("envelope shape wrong: %v", envDoc)
	}
	data, _ := envDoc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data missing: %v", envDoc)
	}
	if data["endpoint"] != endpoint {
		t.Fatalf("data.endpoint = %v, want %q", data["endpoint"], endpoint)
	}
	if data["method"] != "initialize" || data["action"] != "exchanged" || data["protocol"] != "1" {
		t.Fatalf("data wrong: %v", data)
	}
	req, _ := data["request"].(map[string]any)
	if req == nil || req["jsonrpc"] != "2.0" || req["method"] != "initialize" {
		t.Fatalf("data.request wrong: %v", data["request"])
	}
	resp, _ := data["response"].(map[string]any)
	result, _ := resp["result"].(map[string]any)
	if result == nil || result["ok"] != true || result["connector"] != "stdio" {
		t.Fatalf("data.response.result wrong: %v", resp)
	}

	// The request was forwarded: ONE line, the exact default request, written
	// to the child's stdin.
	logData, err := os.ReadFile(filepath.Join(dir, "request.log"))
	if err != nil {
		t.Fatalf("the connector never received the request: %v", err)
	}
	var sent map[string]any
	if err := json.Unmarshal(logData, &sent); err != nil {
		t.Fatalf("the forwarded request line is not JSON: %q", logData)
	}
	if sent["jsonrpc"] != "2.0" || sent["method"] != "initialize" || sent["id"].(float64) != 1 {
		t.Fatalf("forwarded request wrong: %v", sent)
	}
	params, _ := sent["params"].(map[string]any)
	if params == nil || params["protocolVersion"].(float64) != 1 {
		t.Fatalf("the default request must announce protocolVersion 1: %v", sent)
	}

	// Nothing resident: the child is reaped when the invocation ended.
	waitFor(t, func() bool { return !pidAlive(stdioChildPid(t, dir)) },
		"the stdio connector child is still resident after the invocation ended")
}

// TestAcpStdioRequestFileForwarded: --request <file> is forwarded to the
// stdio child exactly as to the HTTP endpoint.
func TestAcpStdioRequestFileForwarded(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioConnectorFixture(t, dir, "answer",
		`{"jsonrpc":"2.0","id":7,"result":{"answered":true}}`)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	reqFile := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(reqFile, []byte(`{"method":"prompt","params":{"text":"hi"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "acp", "connect", "--request", reqFile, "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect --request (stdio) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["method"] != "prompt" {
		t.Fatalf("data.method = %v, want prompt", data["method"])
	}
	logData, err := os.ReadFile(filepath.Join(dir, "request.log"))
	if err != nil {
		t.Fatalf("the connector never received the request: %v", err)
	}
	var sent map[string]any
	if err := json.Unmarshal(logData, &sent); err != nil {
		t.Fatalf("the forwarded request line is not JSON: %q", logData)
	}
	if sent["method"] != "prompt" {
		t.Fatalf("forwarded method wrong: %v", sent)
	}
	params, _ := sent["params"].(map[string]any)
	if params == nil || params["text"] != "hi" {
		t.Fatalf("forwarded params wrong: %v", sent)
	}
}

// TestAcpStdioNoGrantNoSpawn: the trust pin — no matching grant → exit 5 and
// the child is NEVER started (no pidfile, no request log): the grant gate
// runs before any spawn of any kind (invariant 7).
func TestAcpStdioNoGrantNoSpawn(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioConnectorFixture(t, dir, "answer",
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	// No grant: the acp/<endpoint-hash> capability is not granted.

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 5 {
		t.Fatalf("acp connect (stdio, no grant) exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if errObj := acpErrorFrom(t, r); errObj["code"] != "capability_not_granted" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	// NO spawn of any kind: the child never started.
	if _, err := os.Stat(filepath.Join(dir, "child.pid")); !os.IsNotExist(err) {
		t.Fatalf("an ungranted run started the stdio connector child (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "request.log")); !os.IsNotExist(err) {
		t.Fatalf("an ungranted run sent a request to the stdio connector (%v)", err)
	}
}

// TestAcpStdioTimeoutExit4NothingResident: the exchange is bounded by the
// --timeout context deadline: a child that never answers is killed and
// reaped, the invocation exits 4 acp_timeout, and nothing is resident after
// exit (invariant 11: no SIGKILL waiter, no resident child).
func TestAcpStdioTimeoutExit4NothingResident(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	// The path form of the stdio endpoint: the absolute script path is the
	// command, no arguments.
	script := stdioConnectorFixture(t, dir, "sleep", "")
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--timeout", "1", "--json")
	if r.exit != 4 {
		t.Fatalf("timed-out stdio exchange exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if errObj := acpErrorFrom(t, r); errObj["code"] != "acp_timeout" {
		t.Fatalf("error.code = %v, want acp_timeout", errObj["code"])
	}
	// The child started (it was granted and spawned) and is gone after the
	// invocation: killed and reaped, nothing resident.
	pid := stdioChildPid(t, dir)
	waitFor(t, func() bool { return !pidAlive(pid) },
		"the timed-out stdio connector child is still resident")
}

// TestAcpStdioProtocolErrorExit4: a child whose stdout line is not a
// JSON-RPC 2.0 response → exit 4 acp_protocol_error; a well-formed JSON-RPC
// error object → exit 4 acp_rpc_error.
func TestAcpStdioProtocolErrorExit4(t *testing.T) {
	bin := faustBin(t)
	cases := []struct {
		name     string
		response string
		code     string
	}{
		{"non-JSON line", "this is not json", "acp_protocol_error"},
		{"JSON but not JSON-RPC", `{"hello":"world"}`, "acp_protocol_error"},
		{"JSON-RPC without result or error", `{"jsonrpc":"2.0","id":1}`, "acp_protocol_error"},
		{"JSON-RPC error response", `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`, "acp_rpc_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			script := stdioConnectorFixture(t, dir, "answer", tc.response)
			endpoint := "stdio://" + script

			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
			env := runtimeEnv(t)
			acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 4 {
				t.Fatalf("%s: exit = %d, want 4 (stdout: %q stderr: %q)", tc.name, r.exit, r.stdout, r.stderr)
			}
			if errObj := acpErrorFrom(t, r); errObj["code"] != tc.code {
				t.Fatalf("%s: error.code = %v, want %s", tc.name, errObj["code"], tc.code)
			}
		})
	}
}

// TestAcpStdioSpawnFailureExit4: a stdio endpoint whose absolute command
// path cannot be spawned is a transport failure: exit 4 acp_unreachable.
func TestAcpStdioSpawnFailureExit4(t *testing.T) {
	bin := faustBin(t)
	endpoint := "stdio:///nonexistent-dir-xyz/jai-faust-no-such-connector-binary"

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 4 {
		t.Fatalf("unspawnable stdio endpoint exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if errObj := acpErrorFrom(t, r); errObj["code"] != "acp_unreachable" {
		t.Fatalf("error.code = %v, want acp_unreachable", errObj["code"])
	}
}

// TestAcpStdioSilentChildExit4: a child that exits without answering is a
// transport failure: exit 4 acp_unreachable.
func TestAcpStdioSilentChildExit4(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioConnectorFixture(t, dir, "silent", "")
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 4 {
		t.Fatalf("silent stdio child exit = %d, want 4 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if errObj := acpErrorFrom(t, r); errObj["code"] != "acp_unreachable" {
		t.Fatalf("error.code = %v, want acp_unreachable", errObj["code"])
	}
}

// TestAcpStdioDryRunNoSpawn: --dry-run needs no grant and spawns nothing —
// the stdio child is never started under it.
func TestAcpStdioDryRunNoSpawn(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioConnectorFixture(t, dir, "answer",
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	// No grant: --dry-run needs no grant (the launch/up/memory precedent).

	r := runIn(t, bin, repo, env, "acp", "connect", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run (stdio) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["action"] != "would_connect" || data["dry_run"] != true {
		t.Fatalf("dry-run data wrong: %v", data)
	}
	if data["method"] != "initialize" || data["endpoint"] != endpoint {
		t.Fatalf("dry-run must report the exchange it would perform: %v", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "child.pid")); !os.IsNotExist(err) {
		t.Fatalf("dry-run started the stdio connector child (%v)", err)
	}
}

// ---- success-path group kill (invariant 11): nothing resident ------------
//
// The stdio transport runs the child in its own process group so a timeout
// kills the child and everything it started. The same group kill applies on
// the SUCCESS path: a connector that forks a background descendant and exits
// after answering must not leave the descendant resident once `acp connect`
// returns (invariant 11: no daemon, no resident child).

// stdioForkingConnectorFixture writes a test connector script into dir that
// forks a background grandchild FIRST, records its pid, then answers the
// request and exits. The grandchild redirects its own stderr and stdout
// (2>/dev/null, the daemon pattern: a detached descendant keeps none of the
// connector's pipes open) and stays resident (sleep 30).
//
// The ordering is what makes the pin honest: the grandchild exists before the
// response is written, and the direct child exits right after answering, so by
// the time the invocation reaps, cmd.Wait() has returned (the grandchild holds
// none of the pipes, so nothing blocks it) and the grandchild is resident.
// The ONLY thing that can kill it is then the success-path group kill
// (SPEC §10.16, invariant 11) — a pre-fix reap that only kills while the
// child is still running leaves it resident.
// It returns the script path; the pid files are child.pid and
// grandchild.pid beside it.
func stdioForkingConnectorFixture(t *testing.T, dir, response string) string {
	t.Helper()
	pidFile := filepath.Join(dir, "child.pid")
	gpidFile := filepath.Join(dir, "grandchild.pid")
	logFile := filepath.Join(dir, "request.log")
	body := fmt.Sprintf(`#!/bin/sh
echo $$ > %s
read -r req || true
printf '%%s\n' "$req" > %s
(
  sleep 30
) 2>/dev/null &
echo $! > %s
printf '%%s\n' '%s'
`, pidFile, logFile, gpidFile, response)
	script := filepath.Join(dir, "connector.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// stdioGrandchildPid reads the pid the forking connector recorded for its
// background grandchild. The connector writes grandchild.pid BEFORE it answers,
// so by the time the invocation has read the response the file exists; the
// brief wait only absorbs filesystem scheduling.
func stdioGrandchildPid(t *testing.T, dir string) int {
	t.Helper()
	var pid int
	waitFor(t, func() bool {
		data, err := os.ReadFile(filepath.Join(dir, "grandchild.pid"))
		if err != nil {
			return false
		}
		_, err = fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid)
		return err == nil && pid > 0
	}, "the forking connector never recorded its grandchild pid")
	return pid
}

// TestAcpStdioSuccessPathKillsProcessGroup: the success-path group kill.
// A connector that forks a background descendant, answers and exits must not
// leave the descendant resident: after the invocation returns (exit 0), the
// child's whole process group — the direct child and its forked grandchild —
// is dead (invariant 11: nothing resident after exit).
func TestAcpStdioSuccessPathKillsProcessGroup(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioForkingConnectorFixture(t, dir,
		`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}`)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect (stdio, forking connector) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	// The exchange happened (exit 0). The forked background grandchild must be
	// dead: the success-path group kill left nothing resident (invariant 11).
	gpid := stdioGrandchildPid(t, dir)
	waitFor(t, func() bool { return !pidAlive(gpid) },
		"the forked background grandchild is still resident after the invocation ended")
}

// ---- bounded reap: the invocation always returns ---------------------------
//
// A descendant that escapes the child's process group (setsid) and keeps the
// inherited stderr pipe open blocks the stderr copier, so cmd.Wait() never
// returns and the done channel stays empty. A reap that kills the group and
// then waits on done WITHOUT a bound blocks forever: the invocation hangs even
// though the exchange already succeeded. The bounded reap (SPEC §10.16) selects
// on done with a short deadline and proceeds regardless, so the invocation
// always returns.

// stdioSetsidConnectorFixture writes a connector script into dir whose child
// forks a grandchild that calls setsid() — escaping the child's process group —
// then keeps the inherited stderr pipe open and sleeps. The child waits until
// the grandchild has detached (setsid.done) before answering, so the descendant
// is already outside the group when the reap kills it. The grandchild records
// its pid in setsid.pid so the test can clean it up. Returns the script path.
func stdioSetsidConnectorFixture(t *testing.T, dir string) string {
	t.Helper()
	body := fmt.Sprintf(`#!/bin/sh
read -r req || true
python3 -c 'import os,time; os.setsid(); open(%q,"w").write(str(os.getpid())); open(%q,"w").write("1"); time.sleep(60)' &
while [ ! -f %q ]; do sleep 0.01; done
printf '%%s\n' '{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}'
`, filepath.Join(dir, "setsid.pid"), filepath.Join(dir, "setsid.done"), filepath.Join(dir, "setsid.done"))
	script := filepath.Join(dir, "connector.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// TestAcpStdioBoundedReapReturns: the bounded reap. A connector whose
// background descendant escapes the process group and holds the stderr pipe
// open must not hang the invocation: the exchange succeeds, the reap kills the
// group, and — because the escaped descendant keeps done empty — the bounded
// reap proceeds after its deadline and the invocation returns (exit 0).
//
// Pre-fix this hangs: the reap kills the group and then waits on done with no
// bound, and the escaped descendant holds the stderr copier (and thus Wait) open
// forever, so the invocation never returns and the test's deadline fires.
func TestAcpStdioBoundedReapReturns(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioSetsidConnectorFixture(t, dir)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	// Clean up the escaped descendant: it survives the group kill by design, so
	// the test must not leave it resident.
	t.Cleanup(func() {
		if data, err := os.ReadFile(filepath.Join(dir, "setsid.pid")); err == nil {
			var pid int
			if _, err := fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &pid); err == nil && pid > 0 {
				if proc, err := os.FindProcess(pid); err == nil {
					proc.Kill()
				}
			}
		}
	})

	// The invocation must RETURN. A generous deadline (well past the bounded
	// reap's few-second deadline plus exchange overhead) distinguishes "returned"
	// from "hung": pre-fix the reap blocks forever and this deadline fires.
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "acp", "connect", "--json")
	cmd.Dir = repo
	cmd.Env = env
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		t.Fatalf("acp connect (stdio, escaped descendant holding the stderr pipe) did not return within 12s: " +
			"the invocation hung after the group kill (the bounded-reap defect, SPEC §10.16)")
	}
	if runErr != nil {
		t.Fatalf("acp connect (stdio, escaped descendant) returned an error: %v (stdout: %q stderr: %q)",
			runErr, stdout.String(), stderr.String())
	}
}

// ---- empty or value-less arg: refused fail-closed (exit 2) ------------------
//
// A typo in `arg` must never silently drop arguments, and an empty or
// value-less `arg` member is such a typo: it is refused fail-closed with
// exit 2, never run as a runnable empty argument. A non-empty arg stays
// resolvable (the stdio happy-path tests above). The endpoints carry an
// absolute command path so these cases pin the arg rule itself, not the
// bare-name refusal (the 2026-12-22 identity decision).
func TestAcpStdioEmptyArgRefusedExit2(t *testing.T) {
	bin := faustBin(t)
	for _, endpoint := range []string{
		"stdio:///bin/sh?arg=",         // empty value
		"stdio:///bin/sh?arg",          // value-less member
		"stdio:///bin/sh?arg=--x&arg=", // one empty among non-empty
	} {
		t.Run(endpoint, func(t *testing.T) {
			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
			env := runtimeEnv(t)

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 2 {
				t.Fatalf("acp connect with an empty arg exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			if errObj := acpErrorFrom(t, r); errObj["code"] != "config_invalid" {
				t.Fatalf("error.code wrong: %v", errObj)
			}
		})
	}
}

// ---- malformed stdio endpoint: a distinct diagnostic (exit 2) ---------------
//
// The stdio refusal distinguishes a malformed stdio endpoint (ambiguous
// authority+path, userinfo, a fragment, an unknown query member, an
// undecodable query, an empty arg) from the bare `stdio://` "no runnable
// command" refusal and from the bare-name "absolute command path" refusal
// (the 2026-12-22 identity decision). All are exit 2, but the messages name
// the distinct defects. The query-defect cases carry an absolute command
// path so they pin the query rule itself, not the bare-name refusal.
func TestAcpStdioMalformedEndpointExit2(t *testing.T) {
	bin := faustBin(t)
	cases := []string{
		"stdio://sh/some/path",   // ambiguous: authority AND path
		"stdio://user@sh",        // userinfo
		"stdio://sh#frag",        // fragment
		"stdio:///bin/sh?argx=1", // unknown query member
		"stdio:///bin/sh?%zz",    // undecodable query
		"stdio:///bin/sh?arg=",   // empty arg
	}
	for _, endpoint := range cases {
		t.Run(endpoint, func(t *testing.T) {
			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
			env := runtimeEnv(t)

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 2 {
				t.Fatalf("malformed stdio endpoint exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			errObj := acpErrorFrom(t, r)
			if errObj["code"] != "config_invalid" {
				t.Fatalf("error.code wrong: %v", errObj)
			}
			msg, _ := errObj["message"].(string)
			if !strings.Contains(msg, "malformed stdio endpoint") {
				t.Fatalf("message must name the malformed stdio endpoint: %q", msg)
			}
		})
	}
}

// ---- bare-name stdio command: refused fail-closed (exit 2) -------------------
//
// The 2026-12-22 identity decision ("La que lo solucione" for the
// PATH-shadowing advisory): stdio commands MUST be absolute paths. The
// authority/bare-name form — stdio://sh, stdio://sh?arg=-c — resolves the
// command through PATH at exec time and is refused fail-closed with exit 2
// and the distinct "absolute command path" diagnostic, before the grant gate
// and before any spawn of any kind. The absolute-path form (stdio:///abs/path)
// remains the only accepted form and is covered by the stdio golden tests.
func TestAcpStdioBareNameRefusedExit2(t *testing.T) {
	bin := faustBin(t)
	for _, endpoint := range []string{
		"stdio://sh",        // authority = bare name
		"stdio://sh?arg=-c", // authority = bare name with arguments
		"stdio://connector", // authority = bare name, no arguments
	} {
		t.Run(endpoint, func(t *testing.T) {
			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
			env := runtimeEnv(t)

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 2 {
				t.Fatalf("acp connect with a bare-name stdio command exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
			}
			errObj := acpErrorFrom(t, r)
			if errObj["code"] != "config_invalid" {
				t.Fatalf("error.code wrong: %v", errObj)
			}
			msg, _ := errObj["message"].(string)
			if !strings.Contains(msg, "stdio endpoint must declare an absolute command path") {
				t.Fatalf("the bare-name refusal must carry the absolute-path diagnostic: %q", msg)
			}
			// The refusal is distinct from the malformed and the no-runnable-
			// command diagnostics: each names its own defect.
			if strings.Contains(msg, "malformed") {
				t.Fatalf("the bare-name refusal must be distinct from the malformed diagnostic: %q", msg)
			}
			if strings.Contains(msg, "no runnable command") {
				t.Fatalf("the bare-name refusal must be distinct from the no-runnable-command diagnostic: %q", msg)
			}
		})
	}
}

// ---- env_policy: the environment-inheritance strategy (2026-12-22 decision) ----
//
// The additive acp.env_policy member pins the environment the stdio connector
// child receives. "minimal": the child receives ONLY PATH and HOME, nothing
// else from the parent environment. "inherit" (the default, and the
// byte-identical behavior of an absent member): the child inherits the parent
// environment exactly as before the member existed. The probes below spawn a
// connector that dumps its own environment and pin both faces.

// stdioEnvDumpConnectorFixture writes a test connector script into dir that
// reads one request line, dumps its FULL environment to env.log (one
// KEY=VALUE per line, the `env` output), and answers with a fixed JSON-RPC
// result. It returns the script path; the env dump is env.log beside it.
func stdioEnvDumpConnectorFixture(t *testing.T, dir string) string {
	t.Helper()
	envFile := filepath.Join(dir, "env.log")
	body := fmt.Sprintf(`#!/bin/sh
read -r req || true
env > %s
printf '%%s\n' '{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}'
`, envFile)
	script := filepath.Join(dir, "connector.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

// envDumpKeys parses an `env` dump (one KEY=VALUE per line) into its key set.
func envDumpKeys(t *testing.T, data string) map[string]bool {
	t.Helper()
	keys := map[string]bool{}
	for _, line := range strings.Split(data, "\n") {
		if line == "" {
			continue
		}
		k, _, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("env dump line is not KEY=VALUE: %q", line)
		}
		keys[k] = true
	}
	return keys
}

// TestAcpStdioEnvPolicyMinimalChildEnv: env_policy: minimal — the child
// receives ONLY PATH and HOME. The probe marker planted in the parent
// environment (and every other inherited variable) must be invisible to the
// child; PATH and HOME still ride.
func TestAcpStdioEnvPolicyMinimalChildEnv(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	script := stdioEnvDumpConnectorFixture(t, dir)
	endpoint := "stdio://" + script

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n  env_policy: minimal\n", endpoint)))
	env := append(runtimeEnv(t), "ACP_ENV_PROBE=leak-me")
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect (stdio, env_policy minimal) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "env.log"))
	if err != nil {
		t.Fatalf("the connector never dumped its environment: %v", err)
	}
	keys := envDumpKeys(t, string(raw))
	if !keys["PATH"] || !keys["HOME"] {
		t.Fatalf("the minimal policy must still carry PATH and HOME, got keys %v", keys)
	}
	// The child receives ONLY PATH and HOME from the parent environment. The
	// connector is a POSIX shell, and a shell sets its own startup variables
	// (PWD, SHLVL, _) at exec — those are the shell's own, not inherited from
	// the parent, so the pin is: no parent variable beyond PATH/HOME is
	// visible, and the key set is exactly PATH/HOME plus the shell startup
	// variables.
	shellStartup := map[string]bool{"PWD": true, "SHLVL": true, "_": true}
	for k := range keys {
		if k != "PATH" && k != "HOME" && !shellStartup[k] {
			t.Fatalf("env_policy: minimal leaked %q to the child (keys: %v)", k, keys)
		}
	}
	if strings.Contains(string(raw), "ACP_ENV_PROBE") {
		t.Fatalf("env_policy: minimal must not inherit the parent environment, but the probe marker is visible:\n%s", raw)
	}
	// The hermetic test vars must not ride either: they are parent
	// environment, and the minimal policy strips them.
	for _, k := range []string{"FAUST_CONFIG_DIR", "FAUST_STATE_DIR"} {
		if keys[k] {
			t.Fatalf("env_policy: minimal leaked the parent variable %q to the child (keys: %v)", k, keys)
		}
	}
}

// TestAcpStdioEnvPolicyInheritInherits: the preservation floor — with no
// env_policy declared, or with env_policy: inherit declared, the child
// inherits the parent environment exactly as before the member existed
// (byte-identical behavior: the probe marker is visible to the child).
func TestAcpStdioEnvPolicyInheritInherits(t *testing.T) {
	bin := faustBin(t)
	for _, policyLine := range []string{"", "  env_policy: inherit\n"} {
		name := "absent"
		if policyLine != "" {
			name = "inherit"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			script := stdioEnvDumpConnectorFixture(t, dir)
			endpoint := "stdio://" + script

			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n%s", endpoint, policyLine)))
			env := append(runtimeEnv(t), "ACP_ENV_PROBE=leak-me")
			acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 0 {
				t.Fatalf("acp connect (stdio, env_policy %s) exit = %d, want 0 (stdout: %q stderr: %q)", name, r.exit, r.stdout, r.stderr)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "env.log"))
			if err != nil {
				t.Fatalf("the connector never dumped its environment: %v", err)
			}
			if !strings.Contains(string(raw), "ACP_ENV_PROBE=leak-me") {
				t.Fatalf("env_policy %s must inherit the parent environment, but the probe marker is missing:\n%s", name, raw)
			}
		})
	}
}

// ---- invalid env_policy value: exit 2 (decode_error at the manifest) ----------
//
// The additive member is validated at decode time: only "inherit" and
// "minimal" decode; any other value is a decode_error (exit 2,
// config_invalid), fail-closed at the manifest — never a silent fallback to
// the default.
func TestAcpInvalidEnvPolicyExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, acpManifest(t, "acp:\n  enabled: true\n  endpoint: \"http://127.0.0.1:9000/acp\"\n  env_policy: bogus\n"))
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect with an invalid env_policy exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	errObj := acpErrorFrom(t, r)
	if errObj["code"] != "config_invalid" {
		t.Fatalf("error.code wrong: %v", errObj)
	}
	violations, _ := errObj["violations"].([]any)
	if len(violations) != 1 {
		t.Fatalf("violations = %v, want exactly one decode_error", violations)
	}
	v, _ := violations[0].(map[string]any)
	if v["code"] != "decode_error" {
		t.Fatalf("violation.code = %v, want decode_error", v["code"])
	}
	if v["field"] != "acp.env_policy" {
		t.Fatalf("violation.field = %v, want acp.env_policy", v["field"])
	}
	msg, _ := v["message"].(string)
	if !strings.Contains(msg, "must be one of") || !strings.Contains(msg, "inherit") || !strings.Contains(msg, "minimal") {
		t.Fatalf("violation.message = %q, want it to name the allowed values", msg)
	}
}

// ---- env_policy on an http(s) endpoint: refused fail-closed (exit 2) ---------
//
// The 2026-12-22 follow-up advisory: env_policy applies to stdio connectors
// only. Declaring it on an http(s) endpoint is refused fail-closed with exit
// 2 and the distinct diagnostic "env_policy applies to stdio connectors
// only" — it is never silently ignored (the exchange never runs) and never
// fingerprinted for http (the canonical document drops the member there, the
// suite-level pin TestResolveACPCapabilityNeverFingerprintsEnvPolicyOnHTTP).
// The refusal precedes the grant gate, the dry-run branch and any network
// call of any kind.
func TestAcpHttpEnvPolicyRefusedExit2(t *testing.T) {
	bin := faustBin(t)
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`))
	defer srv.Close()

	for _, policy := range []string{"minimal", "inherit"} {
		t.Run(policy, func(t *testing.T) {
			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n  env_policy: %s\n", srv.URL, policy)))
			env := runtimeEnv(t)
			// Grant first: the only obstacle left is the refusal itself.
			acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(srv.URL))

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 2 {
				t.Fatalf("acp connect (http + env_policy: %s) exit = %d, want 2 (stdout: %q stderr: %q)", policy, r.exit, r.stdout, r.stderr)
			}
			errObj := acpErrorFrom(t, r)
			if errObj["code"] != "config_invalid" {
				t.Fatalf("error.code wrong: %v", errObj)
			}
			msg, _ := errObj["message"].(string)
			if !strings.Contains(msg, "env_policy applies to stdio connectors only") {
				t.Fatalf("message must carry the distinct diagnostic: %q", msg)
			}
			// Never silently ignored: no request was sent.
			if hits, _, _, _ := cap.snapshot(); hits != 0 {
				t.Fatalf("the refused run sent %d request(s) to the endpoint", hits)
			}
		})
	}

	// The refusal precedes the dry-run branch too: --dry-run is a config
	// error as well, and sends nothing.
	dryRepo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n  env_policy: minimal\n", srv.URL)))
	r := runIn(t, bin, dryRepo, runtimeEnv(t), "acp", "connect", "--dry-run", "--json")
	if r.exit != 2 {
		t.Fatalf("acp connect --dry-run (http + env_policy) exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if hits, _, _, _ := cap.snapshot(); hits != 0 {
		t.Fatalf("the refused dry-run sent %d request(s) to the endpoint", hits)
	}
}

// ---- non-string env_policy: exit 2 "must be a string" -------------------------
//
// The verifier probe (2026-12-22 follow-up): a non-string env_policy — the
// int 5 and the bool true — is a decode_error at the manifest (the node tag
// is the authority, like every other member of the surface): exit 2,
// config_invalid, the violation field acp.env_policy and the message
// "must be a string". Never a silent coercion.
func TestAcpNonStringEnvPolicyExit2(t *testing.T) {
	bin := faustBin(t)
	for _, raw := range []string{"5", "true"} {
		t.Run(raw, func(t *testing.T) {
			repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: \"http://127.0.0.1:9000/acp\"\n  env_policy: %s\n", raw)))
			env := runtimeEnv(t)

			r := runIn(t, bin, repo, env, "acp", "connect", "--json")
			if r.exit != 2 {
				t.Fatalf("acp connect with env_policy: %s exit = %d, want 2 (stdout: %q stderr: %q)", raw, r.exit, r.stdout, r.stderr)
			}
			errObj := acpErrorFrom(t, r)
			if errObj["code"] != "config_invalid" {
				t.Fatalf("error.code wrong: %v", errObj)
			}
			violations, _ := errObj["violations"].([]any)
			if len(violations) != 1 {
				t.Fatalf("violations = %v, want exactly one decode_error", violations)
			}
			v, _ := violations[0].(map[string]any)
			if v["code"] != "decode_error" {
				t.Fatalf("violation.code = %v, want decode_error", v["code"])
			}
			if v["field"] != "acp.env_policy" {
				t.Fatalf("violation.field = %v, want acp.env_policy", v["field"])
			}
			msg, _ := v["message"].(string)
			if !strings.Contains(msg, "must be a string") {
				t.Fatalf("violation.message = %q, want it to say \"must be a string\"", msg)
			}
		})
	}
}

// ---- stdio arg plumbing: percent-decode + declaration order (golden) ---------
//
// The verifier probe (2026-12-22 follow-up): the non-empty stdio arguments
// ride the endpoint as repeated percent-encoded `arg` query members and
// reach the spawned child EXACTLY as declared — percent-decoded (%2D → -,
// %20 → space, %26 → &) and in declaration order. The golden pin spawns a
// connector that records its own argv and answers, so the plumbing is pinned
// end to end through the binary, not just at the parser.
func TestAcpStdioArgPlumbingGolden(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.log")
	body := fmt.Sprintf(`#!/bin/sh
printf '%%s\n' "$@" > %s
read -r req || true
printf '%%s\n' '{"jsonrpc":"2.0","id":1,"result":{"ok":true,"connector":"stdio"}}'
`, argsFile)
	script := filepath.Join(dir, "connector.sh")
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// Percent-encoded args in declaration order: %2D%2Dverbose → --verbose,
	// hello%20world → "hello world", a%26b → "a&b".
	endpoint := "stdio://" + script + "?arg=--stdio&arg=%2D%2Dverbose&arg=hello%20world&arg=a%26b"

	repo := fixtureRepo(t, acpManifest(t, fmt.Sprintf("acp:\n  enabled: true\n  endpoint: %q\n", endpoint)))
	env := runtimeEnv(t)
	acpGrant(t, bin, repo, env, "acp/"+acpEndpointHash(endpoint))

	r := runIn(t, bin, repo, env, "acp", "connect", "--json")
	if r.exit != 0 {
		t.Fatalf("acp connect (stdio args) exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("the connector never recorded its argv: %v", err)
	}
	got := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	want := []string{"--stdio", "--verbose", "hello world", "a&b"}
	if len(got) != len(want) {
		t.Fatalf("the child received argv %q, want %q (percent-decode + declaration order)", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("the child received argv %q, want %q (percent-decode + declaration order)", got, want)
		}
	}
}

// capabilityIDs collects the capability ids of a plan/session envelope.
func capabilityIDs(t *testing.T, r runResult) map[string]bool {
	t.Helper()
	data := envelopeData(t, r)
	caps, _ := data["capabilities"].([]any)
	out := map[string]bool{}
	for _, c := range caps {
		row, _ := c.(map[string]any)
		if id, ok := row["id"].(string); ok {
			out[id] = true
		}
	}
	return out
}
