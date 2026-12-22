package two_harnesses

// Two-harness governance parity demo (deferred audit item: "two-harness
// integration demo").
//
// What it demonstrates: faust governs TWO DIFFERENT harnesses identically on
// every governance surface, while the harness-specific invocation plan is
// allowed to differ. Two manifests (harness A and harness B) carry the same
// governance boundaries — guard boundaries, the memory surface, the acp
// surface — and differ only in their declarative `harness` stage shape:
// harness A declares a probabilistic (llm) stage carrying the E3
// invocation-plan members (endpoint, prompt, budget_tokens); harness B
// declares a deterministic (guard-gate) stage with no plan members.
//
// Under BOTH manifests the test drives the governance surfaces through the
// built binary and asserts IDENTICAL outcomes:
//
//   - guard deny: `guard --stage pre-tool` on a denied command line exits 5
//     with the same rule in both harnesses;
//   - guard allow: the same surface on a benign command line exits 0 in both;
//   - memory put/get round-trip: identical key/value round-trips through the
//     file backend under the memory/file grant in both;
//   - audit: the guard and execution verdicts append to the machine audit
//     log and `audit show` verifies a valid chain under both;
//   - acp: one bounded JSON-RPC 2.0 HTTP exchange against an in-process
//     httptest server (loopback only, started by this test) under the
//     acp/<endpoint-hash> grant in both.
//
// And the contrast that is the demo's point: the E3 invocation-plan face
// (`show --json` data.harness) DIFFERS per harness — the plan is
// harness-specific data, governance is harness-agnostic.
//
// No model calls, no external network (the only socket is the httptest
// server this test starts on loopback), no new dependencies, no new exit
// codes. The invocation-plan endpoint member is pure data: jai_faust never
// connects to it (the harness that loads the document executes the plan).
//
// How to run it as a demo:
//
//	go test ./e2e/ -run TestTwoHarnessGovernanceParity -v
//
// The transcript (t.Log) reads as a runnable demo: the manifest summary per
// harness, each governance surface's verdict, the chain result, and the plan
// diff.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// ---- binary: build once, or honor FAUST_BIN (house pattern) ----------------

var (
	binOnce sync.Once
	binPath string
	binErr  error
)

func faustBin(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("FAUST_BIN"); p != "" {
		return p
	}
	binOnce.Do(func() {
		repoRoot, err := filepath.Abs("..")
		if err != nil {
			binErr = err
			return
		}
		dir, err := os.MkdirTemp("", "jai_faust-two-harness-bin-")
		if err != nil {
			binErr = err
			return
		}
		binPath = filepath.Join(dir, "jai_faust")
		build := exec.Command("go", "build", "-o", binPath, "./cmd/jai_faust")
		build.Dir = repoRoot
		out, err := build.CombinedOutput()
		if err != nil {
			binErr = fmt.Errorf("build jai_faust binary: %v: %s", err, out)
			return
		}
	})
	if binErr != nil {
		t.Fatalf("%v", binErr)
	}
	return binPath
}

// ---- run helpers (house pattern: subprocess, hermetic env) -----------------

type runResult struct {
	exit   int
	stdout string
	stderr string
}

// runFaust runs the binary in dir with the harness env, feeding stdin, and
// captures exit/stdout/stderr. FAUST_* inherited from the test process are
// stripped first (the hermetic base), so the fixture env is the only source
// of state-dir and grants-file location.
func runFaust(t *testing.T, bin, dir string, env map[string]string, stdin string, args ...string) runResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	var fullEnv []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "FAUST_") {
			fullEnv = append(fullEnv, e)
		}
	}
	for k, v := range env {
		fullEnv = append(fullEnv, k+"="+v)
	}
	cmd.Env = fullEnv
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// decodeEnvelope parses stdout as one faust/v1 JSON document.
func decodeEnvelope(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q (stderr: %q)", r.stdout, r.stderr)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" {
		t.Fatalf("envelope schema = %v, want faust/v1", env["schema"])
	}
	return env
}

// dataOf returns the envelope's data member.
func dataOf(t *testing.T, env map[string]any) map[string]any {
	t.Helper()
	data, ok := env["data"].(map[string]any)
	if !ok {
		t.Fatalf("envelope has no data member: %v", env)
	}
	return data
}

// ---- the two harness fixtures ----------------------------------------------

// acpEndpointHash is the test-side independent implementation of the
// capability name rule: the first 16 hex chars of the sha256 of the endpoint
// string (the same pin cmd/jai_faust/acp_test.go keeps).
func acpEndpointHash(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])[:16]
}

// governanceSections is the governance surface BOTH manifests declare
// identically: the same guard boundaries, the same memory surface and the
// same acp surface. This is the harness-agnostic part of the contract.
func governanceSections(acpEndpoint string) string {
	return fmt.Sprintf(`
boundaries:
  deny_commands:
    - rm
  deny_paths:
    - .env

memory:
  backend: file

acp:
  enabled: true
  endpoint: %q
`, acpEndpoint)
}

// harnessManifest builds one harness's manifest: the shared header, the
// identical governance sections, and that harness's own declarative stage
// shape (the only part that differs).
func harnessManifest(t *testing.T, name, harnessSection string) string {
	t.Helper()
	return fmt.Sprintf(`version: 1
name: demo.%s
short: demo
purpose: >
  Two-harness governance parity demo repository for harness %s.
path: "."
%s%s
`, name, name, governanceSections(acpEndpointForManifest), harnessSection)
}

// acpEndpointForManifest is set by the test before the manifests are built:
// the loopback httptest server URL both harnesses declare.
var acpEndpointForManifest string

// harnessFixture is one disposable harness repo with its own machine state.
type harnessFixture struct {
	name string
	dir  string
	env  map[string]string
}

func newHarnessFixture(t *testing.T, name, manifestBody string) *harnessFixture {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	home := filepath.Join(dir, "home")
	for _, d := range []string{state, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestBody), 0o644); err != nil {
		t.Fatal(err)
	}
	return &harnessFixture{
		name: name,
		dir:  dir,
		env: map[string]string{
			"FAUST_STATE_DIR": state,
			"FAUST_GRANTS":    filepath.Join(dir, "grants.yml"),
			"HOME":            home,
		},
	}
}

// ---- governance surfaces: one run per harness --------------------------------

// governanceOutcome is the observable outcome of every governance surface for
// one harness. Parity is the field-by-field equality of two of these.
type governanceOutcome struct {
	validateExit int

	guardDenyExit     int
	guardDenyDecision string
	guardDenyCode     string
	guardDenyPattern  string
	guardDenyRule     string

	guardAllowExit     int
	guardAllowDecision string

	memPutExit   int
	memPutAction string
	memGetExit   int
	memGetValue  string

	acpExit   int
	acpAction string

	chainValid    bool
	chainVerified int
}

// runGovernanceSurfaces drives every governance surface in one harness repo
// and records the observable outcome. Every step asserts its own exit code
// first, so a surface that breaks fails here with its own message.
func runGovernanceSurfaces(t *testing.T, bin string, fx *harnessFixture, acpCapID string) governanceOutcome {
	t.Helper()
	var o governanceOutcome

	// The manifest must validate in both harnesses.
	r := runFaust(t, bin, fx.dir, fx.env, "", "validate", "--json")
	o.validateExit = r.exit
	if r.exit != 0 {
		t.Fatalf("%s: validate exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, r.exit, r.stdout, r.stderr)
	}

	// Grants: the owner's act for the two execution capabilities, through the
	// grant CLI (the same path a human takes).
	for _, capID := range []string{"memory/file", acpCapID} {
		g := runFaust(t, bin, fx.dir, fx.env, "", "grant", "--allow", capID, "--json")
		if g.exit != 0 {
			t.Fatalf("%s: grant --allow %s exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, capID, g.exit, g.stdout, g.stderr)
		}
	}

	// Guard deny: one denied command line, pre-tool stage.
	d := runFaust(t, bin, fx.dir, fx.env, "rm -rf dist\n", "guard", "--stage", "pre-tool", "--json")
	o.guardDenyExit = d.exit
	if d.exit != 5 {
		t.Fatalf("%s: guard deny exit = %d, want 5 (stdout: %q stderr: %q)", fx.name, d.exit, d.stdout, d.stderr)
	}
	dEnv := decodeEnvelope(t, d)
	dData := dataOf(t, dEnv)
	o.guardDenyDecision, _ = dData["decision"].(string)
	dViolations, _ := dData["violations"].([]any)
	if len(dViolations) != 1 {
		t.Fatalf("%s: guard deny must carry exactly one violation, got %d: %v", fx.name, len(dViolations), dData["violations"])
	}
	v0, _ := dViolations[0].(map[string]any)
	o.guardDenyCode, _ = v0["code"].(string)
	o.guardDenyPattern, _ = v0["pattern"].(string)
	o.guardDenyRule, _ = v0["rule"].(string)

	// Guard allow: one benign command line, same surface.
	a := runFaust(t, bin, fx.dir, fx.env, "echo hello\n", "guard", "--stage", "pre-tool", "--json")
	o.guardAllowExit = a.exit
	if a.exit != 0 {
		t.Fatalf("%s: guard allow exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, a.exit, a.stdout, a.stderr)
	}
	aEnv := decodeEnvelope(t, a)
	o.guardAllowDecision, _ = dataOf(t, aEnv)["decision"].(string)

	// Memory put/get round-trip: the same key and value in both harnesses, so
	// the round-trip outcome is identical.
	p := runFaust(t, bin, fx.dir, fx.env, "", "memory", "put", "parity-key", "parity-value", "--json")
	o.memPutExit = p.exit
	if p.exit != 0 {
		t.Fatalf("%s: memory put exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, p.exit, p.stdout, p.stderr)
	}
	o.memPutAction, _ = dataOf(t, decodeEnvelope(t, p))["action"].(string)

	g := runFaust(t, bin, fx.dir, fx.env, "", "memory", "get", "parity-key", "--json")
	o.memGetExit = g.exit
	if g.exit != 0 {
		t.Fatalf("%s: memory get exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, g.exit, g.stdout, g.stderr)
	}
	o.memGetValue, _ = dataOf(t, decodeEnvelope(t, g))["value"].(string)

	// ACP HTTP exchange: one bounded JSON-RPC 2.0 exchange against the
	// loopback httptest server, under the acp/<endpoint-hash> grant.
	c := runFaust(t, bin, fx.dir, fx.env, "", "acp", "connect", "--json")
	o.acpExit = c.exit
	if c.exit != 0 {
		t.Fatalf("%s: acp connect exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, c.exit, c.stdout, c.stderr)
	}
	o.acpAction, _ = dataOf(t, decodeEnvelope(t, c))["action"].(string)

	// Audit: the verdicts above appended to the machine audit log; the chain
	// must verify under both.
	s := runFaust(t, bin, fx.dir, fx.env, "", "audit", "show", "--json")
	if s.exit != 0 {
		t.Fatalf("%s: audit show exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, s.exit, s.stdout, s.stderr)
	}
	chain, _ := dataOf(t, decodeEnvelope(t, s))["chain"].(map[string]any)
	if chain == nil {
		t.Fatalf("%s: audit show carries no chain result: %v", fx.name, s.stdout)
	}
	o.chainValid, _ = chain["valid"].(bool)
	if v, ok := chain["verified"].(float64); ok {
		o.chainVerified = int(v)
	}
	if !o.chainValid {
		t.Fatalf("%s: audit chain must be valid, got broken_at=%v", fx.name, chain["broken_at"])
	}
	return o
}

// ---- the demo ----------------------------------------------------------------

func TestTwoHarnessGovernanceParity(t *testing.T) {
	bin := faustBin(t)

	// The only network in the whole demo: an in-process httptest server on
	// loopback that answers the single JSON-RPC request with a fixed result.
	cap := &acpCapture{}
	srv := httptest.NewServer(cap.handler(`{"jsonrpc":"2.0","id":1,"result":{"ok":true,"server":"two-harness-demo"}}`))
	defer srv.Close()
	acpEndpointForManifest = srv.URL
	acpCapID := "acp/" + acpEndpointHash(srv.URL)

	// Harness A: a probabilistic (llm) stage carrying the E3 invocation-plan
	// members. Harness B: a deterministic guard-gate stage, no plan members.
	// Everything else — boundaries, memory, acp — is the identical shared
	// governance section.
	manifestA := harnessManifest(t, "a", `
harness:
  - kind: deterministic
    gate: guard
  - kind: probabilistic
    stage: llm
    when: always
    endpoint: "http://127.0.0.1:9/plan"
    prompt: "Summarize the repository contract for this task."
    budget_tokens: 4096
`)
	manifestB := harnessManifest(t, "b", `
harness:
  - kind: deterministic
    gate: guard
`)

	fx := newHarnessFixture(t, "harness-a", manifestA)
	fy := newHarnessFixture(t, "harness-b", manifestB)

	t.Logf("=== two-harness governance parity demo ===")
	t.Logf("harness A manifest: probabilistic llm stage with E3 invocation plan (endpoint=http://127.0.0.1:9/plan, budget_tokens=4096)")
	t.Logf("harness B manifest: deterministic guard-gate stage, no invocation plan")
	t.Logf("shared governance: boundaries (deny_commands: rm; deny_paths: .env), memory backend=file, acp endpoint=%s (loopback httptest)", srv.URL)

	oa := runGovernanceSurfaces(t, bin, fx, acpCapID)
	ob := runGovernanceSurfaces(t, bin, fy, acpCapID)

	// ---- parity: every governance surface served identically under both ----
	parityChecks := []struct {
		surface string
		a, b    any
	}{
		{"validate exit", oa.validateExit, ob.validateExit},
		{"guard deny exit", oa.guardDenyExit, ob.guardDenyExit},
		{"guard deny decision", oa.guardDenyDecision, ob.guardDenyDecision},
		{"guard deny code", oa.guardDenyCode, ob.guardDenyCode},
		{"guard deny pattern", oa.guardDenyPattern, ob.guardDenyPattern},
		{"guard deny rule", oa.guardDenyRule, ob.guardDenyRule},
		{"guard allow exit", oa.guardAllowExit, ob.guardAllowExit},
		{"guard allow decision", oa.guardAllowDecision, ob.guardAllowDecision},
		{"memory put exit", oa.memPutExit, ob.memPutExit},
		{"memory put action", oa.memPutAction, ob.memPutAction},
		{"memory get exit", oa.memGetExit, ob.memGetExit},
		{"memory get value", oa.memGetValue, ob.memGetValue},
		{"acp exit", oa.acpExit, ob.acpExit},
		{"acp action", oa.acpAction, ob.acpAction},
		{"chain valid", oa.chainValid, ob.chainValid},
		{"chain verified count", oa.chainVerified, ob.chainVerified},
	}
	for _, c := range parityChecks {
		if c.a != c.b {
			t.Fatalf("governance parity broken on %q: harness A = %v, harness B = %v", c.surface, c.a, c.b)
		}
	}

	// The concrete verdicts, pinned (not just equal): the deny is the
	// manifest-boundary deny on the declared rule, the allow is an allow, the
	// round-trip returned the stored value, the exchange happened.
	if oa.guardDenyCode != "deny_command" || oa.guardDenyPattern != "rm" || oa.guardDenyRule != "deny_commands[0]" {
		t.Fatalf("guard deny verdict wrong: code=%q pattern=%q rule=%q", oa.guardDenyCode, oa.guardDenyPattern, oa.guardDenyRule)
	}
	if oa.guardDenyDecision != "deny" || oa.guardAllowDecision != "allow" {
		t.Fatalf("guard decisions wrong: deny=%q allow=%q", oa.guardDenyDecision, oa.guardAllowDecision)
	}
	if oa.memGetValue != "parity-value" || oa.memPutAction != "written" {
		t.Fatalf("memory round-trip wrong: put=%q get=%q", oa.memPutAction, oa.memGetValue)
	}
	if oa.acpAction != "exchanged" {
		t.Fatalf("acp action = %q, want exchanged", oa.acpAction)
	}
	if hits, _, _ := cap.snapshot(); hits != 2 {
		t.Fatalf("the loopback server received %d request(s), want 2 (one per harness)", hits)
	}

	// ---- the contrast: the E3 invocation plan DIFFERS per harness ----------
	planA := harnessPlanFace(t, bin, fx)
	planB := harnessPlanFace(t, bin, fy)
	if !planHasInvocationPlan(planA) {
		t.Fatalf("harness A must carry the E3 invocation-plan members on its llm stage: %v", planA)
	}
	if planHasInvocationPlan(planB) {
		t.Fatalf("harness B must NOT carry invocation-plan members: %v", planB)
	}
	planAJSON, _ := json.Marshal(planA)
	planBJSON, _ := json.Marshal(planB)
	if string(planAJSON) == string(planBJSON) {
		t.Fatalf("the invocation plan must differ per harness, both faces are identical: %s", planAJSON)
	}

	// ---- transcript ---------------------------------------------------------
	t.Logf("--- governance surfaces (identical under both harnesses) ---")
	t.Logf("guard deny  (rm -rf dist):        exit=%d decision=%s code=%s pattern=%s rule=%s", oa.guardDenyExit, oa.guardDenyDecision, oa.guardDenyCode, oa.guardDenyPattern, oa.guardDenyRule)
	t.Logf("guard allow (echo hello):         exit=%d decision=%s", oa.guardAllowExit, oa.guardAllowDecision)
	t.Logf("memory put/get (parity-key):      put exit=%d action=%s; get exit=%d value=%q", oa.memPutExit, oa.memPutAction, oa.memGetExit, oa.memGetValue)
	t.Logf("acp connect (loopback httptest):  exit=%d action=%s; server hits=%d", oa.acpExit, oa.acpAction, 2)
	t.Logf("audit chain:                      valid=%t verified=%d events (both harnesses)", oa.chainValid, oa.chainVerified)
	t.Logf("--- harness-specific invocation plan (differs by design) ---")
	t.Logf("harness A plan face: %s", planAJSON)
	t.Logf("harness B plan face: %s", planBJSON)
	t.Logf("=== parity holds on every governance surface; the plan differs ===")
}

// harnessPlanFace returns the show --json data.harness face of one harness.
func harnessPlanFace(t *testing.T, bin string, fx *harnessFixture) []any {
	t.Helper()
	r := runFaust(t, bin, fx.dir, fx.env, "", "show", "--json")
	if r.exit != 0 {
		t.Fatalf("%s: show exit = %d, want 0 (stdout: %q stderr: %q)", fx.name, r.exit, r.stdout, r.stderr)
	}
	data := dataOf(t, decodeEnvelope(t, r))
	stages, ok := data["harness"].([]any)
	if !ok || len(stages) == 0 {
		t.Fatalf("%s: show data.harness missing or empty: %v", fx.name, data["harness"])
	}
	return stages
}

// planHasInvocationPlan reports whether any stage of the face carries an E3
// invocation-plan member (endpoint, prompt or budget_tokens).
func planHasInvocationPlan(stages []any) bool {
	for _, s := range stages {
		sm, ok := s.(map[string]any)
		if !ok {
			continue
		}
		if _, hasEndpoint := sm["endpoint"]; hasEndpoint {
			return true
		}
		if _, hasPrompt := sm["prompt"]; hasPrompt {
			return true
		}
		if _, hasBudget := sm["budget_tokens"]; hasBudget {
			return true
		}
	}
	return false
}

// acpCapture is one httptest server that records every request it receives
// and answers with a fixed JSON-RPC result (the house pattern from
// cmd/jai_faust/acp_test.go).
type acpCapture struct {
	mu     sync.Mutex
	hits   int
	body   string
	method string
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
		c.method = r.Method
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, result)
	}
}

func (c *acpCapture) snapshot() (hits int, body, method string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.body, c.method
}
