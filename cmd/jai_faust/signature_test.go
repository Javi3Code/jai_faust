package main

// Golden tests for the optional registry_signature field (T43/S11, W4).
//
// Contract under test (also documented in the JSON Schema description and in
// internal/manifest): registry_signature is an optional top-level string of
// the form "sha256:<64 lowercase hex>". The hex is the SHA-256 of the
// canonical form of the manifest: the file bytes with every top-level
// registry_signature line removed (lines split on \n, the prefix
// "registry_signature:" anchored at column 0, remaining lines rejoined with
// \n). Verification recomputes and compares, fail-closed.
//
// The digest helper below is an INDEPENDENT implementation of that contract
// (stdlib only): if it cannot reproduce jai_faust's expected value, the contract
// is not externally reproducible and the test fails.
//
// Hermetic: every test gets its own HOME/config/state/repo temp dirs.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sigManifestBody is the manifest under test WITHOUT the signature line.
// It declares one service and one MCP capability so the grant/mcp gating
// paths are exercised.
const sigManifestBody = `version: 1
name: signed
short: signed
purpose: A demo repository for jai_faust registry_signature tests.
path: "."
services:
  - name: greeter
    cmd: echo READY; sleep 30
    readiness:
      log:
        pattern: READY
tooling:
  mcp:
    - name: demo
      transport: stdio
      command: echo
      args: ["hello"]
`

// computeSig is the independent implementation of the documented
// canonicalization: strip top-level registry_signature lines, sha256 the
// remainder, lowercase hex, "sha256:" prefix.
func computeSig(t *testing.T, doc string) string {
	t.Helper()
	var kept []string
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "registry_signature:") {
			continue
		}
		kept = append(kept, line)
	}
	sum := sha256.Sum256([]byte(strings.Join(kept, "\n")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// signedManifest returns the manifest file with a CORRECT signature appended.
func signedManifest(t *testing.T) string {
	t.Helper()
	return sigManifestBody + "registry_signature: " + computeSig(t, sigManifestBody) + "\n"
}

// tamperedManifest returns the manifest with a CORRECTLY FORMATTED but WRONG
// signature: the content after the signature was computed was modified.
func tamperedManifest(t *testing.T) string {
	t.Helper()
	doc := strings.Replace(sigManifestBody,
		"purpose: A demo repository for jai_faust registry_signature tests.",
		"purpose: A tampered purpose that no signature covers.", 1)
	return doc + "registry_signature: " + computeSig(t, sigManifestBody) + "\n"
}

func sigRepo(t *testing.T, manifestYaml string) string {
	t.Helper()
	return fixtureRepo(t, manifestYaml)
}

// ---- valid signature: validate passes, idempotent, writes nothing ---------

func TestSignatureValidValidateOK(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, signedManifest(t))
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: OK\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: OK\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	// Idempotency: second run byte-identical.
	r2 := runFaust(t, bin, repo, "validate")
	if r2.exit != r.exit || r2.stdout != r.stdout || r2.stderr != r.stderr {
		t.Fatalf("validate not idempotent:\n%+v\n%+v", r, r2)
	}

	// Read-only: tree unchanged.
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("validate changed the repo tree: %d -> %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("validate changed %q", k)
		}
	}
}

func TestSignatureValidValidateJSON(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, signedManifest(t))
	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" || env["ok"] != true || env["error"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
}

func TestSignatureValidJSONPipesToPythonJSONTool(t *testing.T) {
	bin := faustBin(t)
	if _, err := lookupPython3(); err != nil {
		t.Skip("python3 not available")
	}
	repo := sigRepo(t, signedManifest(t))
	faustCmd := runPipe(t, bin, repo, "validate", "--json")
	pyOut, pyErr := pipeThroughJSONTool(t, faustCmd)
	if !strings.Contains(pyOut, `"schema": "faust/v1"`) {
		t.Fatalf("json.tool output unexpected: %q (stderr: %q)", pyOut, pyErr)
	}
}

// ---- tampered manifest: validate refuses, exit 2, exact code, no writes ---

func TestSignatureTamperedValidateExit2Exact(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, tamperedManifest(t))
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.HasPrefix(r.stdout, "jai_faust.yml: INVALID\nregistry_signature_mismatch: ") {
		t.Fatalf("stdout = %q, want registry_signature_mismatch violation line", r.stdout)
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}

	// Rejected input leaves the tree unchanged.
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("rejected input changed the repo tree")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rejected input changed %q", k)
		}
	}
}

func TestSignatureTamperedValidateJSONEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, tamperedManifest(t))
	r := runFaust(t, bin, repo, "validate", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("failure stdout is not one JSON document: %q", r.stdout)
	}
	var env struct {
		OK    bool `json:"ok"`
		Data  any  `json:"data"`
		Error *struct {
			Code       string `json:"code"`
			Retryable  bool   `json:"retryable"`
			Violations []struct {
				Code string `json:"code"`
			} `json:"violations"`
		} `json:"error"`
		Meta struct {
			ExitCode int `json:"exit_code"`
		} `json:"meta"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env.OK || env.Data != nil {
		t.Fatalf("failure envelope wrong: %+v", env)
	}
	// Envelope code stays within the documented enumeration (config_invalid);
	// the stable violation code is carried additively.
	if env.Error == nil || env.Error.Code != "config_invalid" || env.Error.Retryable {
		t.Fatalf("error wrong: %+v", env.Error)
	}
	if len(env.Error.Violations) != 1 || env.Error.Violations[0].Code != "registry_signature_mismatch" {
		t.Fatalf("violations wrong: %+v", env.Error.Violations)
	}
	if env.Meta.ExitCode != 2 {
		t.Fatalf("meta.exit_code = %d, want 2", env.Meta.ExitCode)
	}
}

// ---- malformed signature format: exit 2, registry_signature_invalid -------

func TestSignatureMalformedExit2(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, sigManifestBody+"registry_signature: sha256:nope\n")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "validate")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "registry_signature_invalid") {
		t.Fatalf("stdout = %q, want registry_signature_invalid", r.stdout)
	}
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("rejected input changed the repo tree")
	}
}

// ---- grant --add: refuses tampered manifest, writes nothing ---------------

func TestSignatureTamperedGrantAddRefusesNoWrite(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, tamperedManifest(t))
	env := hermeticEnv(t)
	repoBefore := snapshot(t, repo)
	cfgBefore := snapshot(t, envConfigDir(env))

	r := runIn(t, bin, repo, env, "grant", "--add", "--confirm", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "config_invalid") || !strings.Contains(r.stdout, "registry_signature_mismatch") {
		t.Fatalf("expected config_invalid + registry_signature_mismatch, got: %s", r.stdout)
	}

	// Refusal happens before any grant write: grants.yml must not exist.
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err == nil {
		t.Fatal("grants.yml must not be written when the signature is bad")
	}
	cfgAfter := snapshot(t, envConfigDir(env))
	if len(cfgBefore) != len(cfgAfter) {
		t.Fatalf("refusal changed the config dir: %d -> %d", len(cfgBefore), len(cfgAfter))
	}
	repoAfter := snapshot(t, repo)
	if len(repoBefore) != len(repoAfter) {
		t.Fatalf("refusal changed the repo tree")
	}
	for k, v := range repoBefore {
		if repoAfter[k] != v {
			t.Fatalf("refusal changed %q", k)
		}
	}
}

func TestSignatureTamperedGrantAllRefusesNoWrite(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, tamperedManifest(t))
	env := hermeticEnv(t)

	r := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err == nil {
		t.Fatal("grants.yml must not be written when the signature is bad")
	}
}

// ---- grant --add: succeeds on a correctly signed manifest -----------------

func TestSignatureValidGrantAddSucceeds(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, signedManifest(t))
	env := hermeticEnv(t)

	r := runIn(t, bin, repo, env, "grant", "--add", "--confirm", "--json")
	if r.exit != 0 {
		t.Fatalf("grant --add --confirm failed: exit %d stdout %s", r.exit, r.stdout)
	}
	var data struct {
		Data struct {
			Changed bool `json:"changed"`
			Wrote   bool `json:"wrote"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &data); err != nil {
		t.Fatal(err)
	}
	if !data.Data.Changed || !data.Data.Wrote {
		t.Fatalf("expected changed:true wrote:true, got %+v", data.Data)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err != nil {
		t.Fatalf("grants.yml should exist after grant: %v", err)
	}
}

// ---- mcp --serve: refuses tampered manifest before spawning ---------------

func TestSignatureTamperedMcpServeRefuses(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, tamperedManifest(t))
	env := hermeticEnv(t)

	// Grant everything first: the refusal must be about the signature, not
	// about grants (which would be exit 5).
	g := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if g.exit != 2 {
		t.Fatalf("setup grant --all unexpectedly failed: %s", g.stdout)
	}

	r := runIn(t, bin, repo, env, "mcp", "--serve")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "registry_signature_mismatch") {
		t.Fatalf("stdout = %q, want registry_signature_mismatch", r.stdout)
	}
	if strings.Contains(r.stdout, "capability not granted") {
		t.Fatalf("refusal must precede grant gating, got: %s", r.stdout)
	}
	// Nothing spawned: no service pidfiles, no grants written.
	if pfs := pidFiles(t, env); len(pfs) > 0 {
		t.Fatalf("expected no children, got pidfiles %v", pfs)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	if _, err := os.Stat(grantsPath); err == nil {
		t.Fatal("grants.yml must not be written by mcp --serve")
	}
}

// ---- mcp --serve: signature passes, grant gating still applies ------------

func TestSignatureValidMcpServeGrantGateStillApplies(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, signedManifest(t))
	env := hermeticEnv(t)

	// Valid signature but no grants: the grant gate (exit 5) must still fire.
	r := runIn(t, bin, repo, env, "mcp", "--serve")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5 (grant gate; stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "capability not granted") {
		t.Fatalf("stdout = %q, want capability not granted", r.stdout)
	}
}

func TestSignatureValidMcpServeGatingPasses(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, signedManifest(t))
	env := hermeticEnv(t)

	// Grant all first: signature check passes and the grant gate is satisfied.
	g := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if g.exit != 0 {
		t.Fatalf("setup grant --all failed: %s", g.stdout)
	}

	// stdio transport with empty stdin: the server must not refuse on the
	// signature (exit != 5) nor report invalid config (no INVALID banner).
	r := runIn(t, bin, repo, env, "mcp", "--serve")
	if r.exit == 5 || strings.Contains(r.stdout, "capability not granted") {
		t.Fatalf("gating must pass with a valid signature and grants: exit %d stdout %q", r.exit, r.stdout)
	}
	if strings.Contains(r.stdout, "INVALID") || strings.Contains(r.stdout, "registry_signature") {
		t.Fatalf("valid signature must not produce a refusal: %q", r.stdout)
	}
}

// ---- absent signature: no behavior change anywhere (PRESERVE) -------------

func TestSignatureAbsentBehavesAsBefore(t *testing.T) {
	bin := faustBin(t)
	repo := sigRepo(t, sigManifestBody) // no registry_signature line
	env := hermeticEnv(t)

	v := runIn(t, bin, repo, env, "validate", "--json")
	if v.exit != 0 || !json.Valid([]byte(v.stdout)) {
		t.Fatalf("validate without signature broken: exit %d stdout %q", v.exit, v.stdout)
	}
	g := runIn(t, bin, repo, env, "grant", "--all", "--json")
	if g.exit != 0 {
		t.Fatalf("grant --all without signature broken: exit %d stdout %q", g.exit, g.stdout)
	}
	m := runIn(t, bin, repo, env, "mcp", "--list", "--json")
	if m.exit != 0 || !json.Valid([]byte(m.stdout)) {
		t.Fatalf("mcp --list without signature broken: exit %d stdout %q", m.exit, m.stdout)
	}
}

// ---- schema honesty: the emitted JSON Schema declares the property --------

func TestSignatureSchemaDeclaresProperty(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	r := runFaust(t, bin, dir, "schema", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	var env struct {
		Data struct {
			ManifestSchema struct {
				Properties map[string]struct {
					Type    string `json:"type"`
					Pattern string `json:"pattern"`
				} `json:"properties"`
			} `json:"manifest_schema"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	prop, present := env.Data.ManifestSchema.Properties["registry_signature"]
	if !present {
		t.Fatal("manifest_schema.properties must declare registry_signature")
	}
	if prop.Type != "string" {
		t.Fatalf("registry_signature type = %q, want string", prop.Type)
	}
	if prop.Pattern != "^sha256:[0-9a-f]{64}$" {
		t.Fatalf("registry_signature pattern = %q, want ^sha256:[0-9a-f]{64}$", prop.Pattern)
	}
}
