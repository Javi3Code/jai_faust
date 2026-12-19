package main

// Suite command tests (T36/S10, v3 expander): jai_faust suite plan|check|lock|apply.
// Hermetic: every test gets its own HOME, config dir, state dir and repo temp
// dir. No service is ever started and no process is spawned (invariant 9:
// reads never execute; suite never executes either).

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func yamlUnmarshal(data []byte, v any) error { return yaml.Unmarshal(data, v) }

const suiteManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust suite tests.
path: "."
services:
  - name: greeter
    cmd: echo READY-suite; sleep 30
    readiness:
      log:
        pattern: READY-suite
tooling:
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "@modelcontextprotocol/server-postgres"]
  skills:
    - hello/SKILL.md
  permissions:
    allow: [git, go]
`

// suiteRepo builds a hermetic fixture repo with the suite manifest plus the
// skill file the manifest declares (validate gates containment).
func suiteRepo(t *testing.T) string {
	t.Helper()
	repo := fixtureRepo(t, suiteManifest)
	skillDir := filepath.Join(repo, "hello")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

// declared capability ids of suiteManifest, sorted: the expectation basis of
// every plan/lock/check assertion.
var suiteCaps = []string{
	"mcp/postgres",
	"permissions/allow",
	"services/greeter",
	"skills/hello/SKILL.md",
}

func lockPathOf(repo string) string { return filepath.Join(repo, "faust.lock") }

func readLockBytes(t *testing.T, repo string) []byte {
	t.Helper()
	b, err := os.ReadFile(lockPathOf(repo))
	if err != nil {
		t.Fatalf("cannot read faust.lock: %v", err)
	}
	return b
}

// ---- plan: untouched repo prints only "+" adds (v3 criterion 1) -----------

func TestSuitePlanUntouchedRepoOnlyAdds(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "plan")
	if r.exit != 0 {
		t.Fatalf("suite plan exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != len(suiteCaps) {
		t.Fatalf("plan must print one line per declared capability (%d), got %q", len(suiteCaps), r.stdout)
	}
	for i, line := range lines {
		if !strings.HasPrefix(line, "+ ") {
			t.Fatalf("line %d = %q: untouched repo must print only '+' adds", i, line)
		}
		if !strings.Contains(line, suiteCaps[i]) {
			t.Fatalf("line %d = %q, want capability %q", i, line, suiteCaps[i])
		}
	}

	// JSON: one envelope, pending, lock_exists false, full diff sorted by id.
	rj := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if rj.exit != 0 {
		t.Fatalf("suite plan --json exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	data := envelopeData(t, rj)
	if data["lock_exists"] != false || data["pending"] != true {
		t.Fatalf("plan data wrong: %v", data)
	}
	if data["added"].(float64) != float64(len(suiteCaps)) {
		t.Fatalf("added = %v, want %d", data["added"], len(suiteCaps))
	}
	caps, _ := data["capabilities"].([]any)
	if len(caps) != len(suiteCaps) {
		t.Fatalf("capabilities = %v, want %d", caps, len(suiteCaps))
	}
	for i, c := range caps {
		cm := c.(map[string]any)
		if cm["id"] != suiteCaps[i] || cm["state"] != "added" {
			t.Fatalf("capability %d = %v, want %q added", i, cm, suiteCaps[i])
		}
		fp, _ := cm["fingerprint"].(string)
		if !strings.HasPrefix(fp, "sha256:") || len(fp) != len("sha256:")+64 {
			t.Fatalf("fingerprint %q must be sha256:<64 hex>", fp)
		}
	}
}

// plan --json is stable across repeated runs: byte-identical stdout (v3
// criterion 5: no map iteration order leaking).
func TestSuitePlanJSONStable(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	a := runIn(t, bin, repo, env, "suite", "plan", "--json")
	b := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if a.exit != 0 || b.exit != 0 {
		t.Fatalf("exits = %d/%d", a.exit, b.exit)
	}
	if a.stdout != b.stdout {
		t.Fatalf("plan --json not stable:\n%s\n---\n%s", a.stdout, b.stdout)
	}
}

// ---- lock: writes, sorted, byte-identical on re-run ------------------------

func TestSuiteLockWritesSortedAndIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if r.exit != 0 {
		t.Fatalf("suite lock exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["changed"] != true || data["wrote"] != true || data["dry_run"] != false {
		t.Fatalf("first lock data wrong: %v", data)
	}
	if data["capabilities"].(float64) != float64(len(suiteCaps)) {
		t.Fatalf("capabilities = %v, want %d", data["capabilities"], len(suiteCaps))
	}
	first := readLockBytes(t, repo)

	// The lockfile is a valid, sorted, timestamp-free lock: version 1, short,
	// capabilities sorted by id, each with fingerprint + doc.
	var lf struct {
		Version      int    `yaml:"version"`
		Short        string `yaml:"short"`
		Capabilities []struct {
			ID          string         `yaml:"id"`
			Fingerprint string         `yaml:"fingerprint"`
			Doc         map[string]any `yaml:"doc"`
		} `yaml:"capabilities"`
	}
	if err := yamlUnmarshal(first, &lf); err != nil {
		t.Fatalf("lockfile not parseable: %v\n%s", err, first)
	}
	if lf.Version != 1 || lf.Short != "demo" {
		t.Fatalf("lockfile header wrong: %+v", lf)
	}
	if len(lf.Capabilities) != len(suiteCaps) {
		t.Fatalf("lockfile has %d entries, want %d", len(lf.Capabilities), len(suiteCaps))
	}
	for i, e := range lf.Capabilities {
		if e.ID != suiteCaps[i] {
			t.Fatalf("entry %d = %q, want %q (must be sorted by id)", i, e.ID, suiteCaps[i])
		}
		if !strings.HasPrefix(e.Fingerprint, "sha256:") || e.Doc == nil {
			t.Fatalf("entry %q lacks fingerprint or doc: %+v", e.ID, e)
		}
	}
	if strings.Contains(string(first), "granted_at") || strings.Contains(string(first), "locked_at") || strings.Contains(string(first), "timestamp") {
		t.Fatalf("lockfile must carry no timestamps:\n%s", first)
	}

	// Idempotency: second lock is byte-identical, changed:false, no write.
	r2 := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if r2.exit != 0 {
		t.Fatalf("second lock exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	d2 := envelopeData(t, r2)
	if d2["changed"] != false || d2["wrote"] != false {
		t.Fatalf("second lock must be changed:false/wrote:false, got %v", d2)
	}
	if !bytes.Equal(first, readLockBytes(t, repo)) {
		t.Fatal("second lock changed the lockfile bytes")
	}

	// --update is the same pure regeneration: also a converged no-op.
	r3 := runIn(t, bin, repo, env, "suite", "lock", "--update", "--json")
	if r3.exit != 0 {
		t.Fatalf("lock --update exit = %d (stdout: %q)", r3.exit, r3.stdout)
	}
	if envelopeData(t, r3)["changed"] != false {
		t.Fatalf("lock --update must be changed:false on unchanged inputs")
	}
	if !bytes.Equal(first, readLockBytes(t, repo)) {
		t.Fatal("lock --update changed the lockfile bytes")
	}
}

func TestSuiteLockDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)

	r := runIn(t, bin, repo, env, "suite", "lock", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	if data["changed"] != true || data["wrote"] != false || data["dry_run"] != true {
		t.Fatalf("dry-run lock data wrong: %v", data)
	}
	if _, err := os.Stat(lockPathOf(repo)); !os.IsNotExist(err) {
		t.Fatalf("dry-run must write no lockfile, stat err = %v", err)
	}
}

func TestSuiteLockInvalidManifestExit2NoWrite(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	// readiness_ambiguous: two probes on one service.
	changed := strings.Replace(suiteManifest,
		"      log:\n        pattern: READY-suite",
		"      port: 9\n      log:\n        pattern: READY-suite", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runIn(t, bin, repo, env, "suite", "lock", "--json")
	if r.exit != 2 {
		t.Fatalf("lock with invalid manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	if _, err := os.Stat(lockPathOf(repo)); !os.IsNotExist(err) {
		t.Fatal("invalid manifest must not write a lockfile")
	}
}

// ---- plan/check after lock: applied repo prints nothing, exit 0 ------------

func TestSuitePlanAndCheckAfterLockAreConverged(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}

	// plan: an applied repo prints nothing and exits 0 (v3 criterion 1).
	rp := runIn(t, bin, repo, env, "suite", "plan")
	if rp.exit != 0 {
		t.Fatalf("plan after lock exit = %d (stdout: %q)", rp.exit, rp.stdout)
	}
	if strings.TrimSpace(rp.stdout) != "" {
		t.Fatalf("plan after lock must print nothing, got %q", rp.stdout)
	}
	rpj := runIn(t, bin, repo, env, "suite", "plan", "--json")
	dpj := envelopeData(t, rpj)
	if dpj["pending"] != false || dpj["lock_exists"] != true ||
		dpj["unchanged"].(float64) != float64(len(suiteCaps)) {
		t.Fatalf("plan after lock data wrong: %v", dpj)
	}

	// check: up to date, exit 0.
	rc := runIn(t, bin, repo, env, "suite", "check", "--json")
	if rc.exit != 0 {
		t.Fatalf("check after lock exit = %d (stdout: %q)", rc.exit, rc.stdout)
	}
	dc := envelopeData(t, rc)
	if dc["up_to_date"] != true || dc["lock_exists"] != true {
		t.Fatalf("check data wrong: %v", dc)
	}
	if dc["capabilities_checked"].(float64) != float64(len(suiteCaps)) {
		t.Fatalf("capabilities_checked = %v, want %d", dc["capabilities_checked"], len(suiteCaps))
	}
}

// ---- check drift: exit 2, lock_drift, names the changed field -------------

func TestSuiteCheckDriftExit2NamesChangedField(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}
	// Edit a capability: change the MCP server args (v3 criterion 3).
	changed := strings.Replace(suiteManifest,
		`args: ["-y", "@modelcontextprotocol/server-postgres"]`,
		`args: ["-y", "postgres-server-v2"]`, 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runIn(t, bin, repo, env, "suite", "check", "--json")
	if r.exit != 2 {
		t.Fatalf("check after capability edit exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout not JSON: %q", r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	violations, _ := errObj["violations"].([]any)
	found := false
	for _, v := range violations {
		vm := v.(map[string]any)
		if vm["code"] != "lock_drift" {
			continue
		}
		msg, _ := vm["message"].(string)
		// The changed field must be named (§5.3, v3 criterion 3).
		if strings.Contains(msg, "mcp/postgres") && strings.Contains(msg, "args") {
			found = true
		}
	}
	if !found {
		t.Fatalf("check must report lock_drift naming mcp/postgres and field args: %v", violations)
	}
}

func TestSuiteCheckMissingLockExit2(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	r := runIn(t, bin, repo, env, "suite", "check", "--json")
	if r.exit != 2 {
		t.Fatalf("check without lockfile exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	violations, _ := errObj["violations"].([]any)
	if len(violations) == 0 {
		t.Fatalf("missing lockfile must carry lock_drift violations: %v", violations)
	}
}

func TestSuiteCheckMalformedLockExit2(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	if err := os.WriteFile(lockPathOf(repo), []byte("version: 99\nbogus: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"check", "plan"} {
		r := runIn(t, bin, repo, env, "suite", sub, "--json")
		if r.exit != 2 {
			t.Fatalf("suite %s with malformed lock exit = %d, want 2 (stdout: %q)", sub, r.exit, r.stdout)
		}
		var envDoc map[string]any
		json.Unmarshal([]byte(r.stdout), &envDoc)
		errObj, _ := envDoc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "config_invalid" {
			t.Fatalf("suite %s error wrong: %v", sub, envDoc["error"])
		}
	}
}

func TestSuiteCheckLockFlagCustomPath(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	custom := filepath.Join(t.TempDir(), "custom.lock")
	r := runIn(t, bin, repo, env, "suite", "lock", "--lock", custom, "--json")
	if r.exit != 0 {
		t.Fatalf("lock --lock exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	if _, err := os.Stat(custom); err != nil {
		t.Fatalf("custom lockfile not written: %v", err)
	}
	if _, err := os.Stat(lockPathOf(repo)); !os.IsNotExist(err) {
		t.Fatal("--lock must not also write the default faust.lock")
	}
	rc := runIn(t, bin, repo, env, "suite", "check", "--lock", custom, "--json")
	if rc.exit != 0 {
		t.Fatalf("check --lock exit = %d (stdout: %q)", rc.exit, rc.stdout)
	}
	if envelopeData(t, rc)["lock_path"] != custom {
		t.Fatalf("check lock_path = %v, want %q", envelopeData(t, rc)["lock_path"], custom)
	}
}

// ---- apply: --yes gate, staleness refusal, idempotent record ---------------

func TestSuiteApplyRequiresYes(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}
	// v3 criterion 4: apply without --yes exits 1.
	r := runIn(t, bin, repo, env, "suite", "apply", "--json")
	if r.exit != 1 {
		t.Fatalf("apply without --yes exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
}

func TestSuiteApplyNoLockExit2(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	r := runIn(t, bin, repo, env, "suite", "apply", "--yes", "--json")
	if r.exit != 2 {
		t.Fatalf("apply without lock exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
}

func TestSuiteApplyStalePlanExit2(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}
	// Drift the manifest after locking: apply must refuse until suite lock.
	changed := strings.Replace(suiteManifest,
		"allow: [git, go]", "allow: [git, go, npm]", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runIn(t, bin, repo, env, "suite", "apply", "--yes", "--json")
	if r.exit != 2 {
		t.Fatalf("apply with stale plan exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "stale") {
		t.Fatalf("apply refusal must name staleness: %q", r.stdout)
	}
}

func TestSuiteApplyRecordsAndIsIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}

	r := runIn(t, bin, repo, env, "suite", "apply", "--yes", "--json")
	if r.exit != 0 {
		t.Fatalf("apply exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data := envelopeData(t, r)
	if data["changed"] != true || data["wrote"] != true {
		t.Fatalf("first apply data wrong: %v", data)
	}
	resPath, _ := data["resolution_path"].(string)
	if resPath == "" {
		t.Fatalf("apply must report the resolution path: %v", data)
	}
	first, err := os.ReadFile(resPath)
	if err != nil {
		t.Fatalf("resolution file not written: %v", err)
	}
	var res map[string]any
	if err := json.Unmarshal(first, &res); err != nil {
		t.Fatalf("resolution not JSON: %v", err)
	}
	if res["short"] != "demo" || res["manifest_hash"] == "" {
		t.Fatalf("resolution content wrong: %v", res)
	}
	caps, _ := res["capabilities"].([]any)
	if len(caps) != len(suiteCaps) {
		t.Fatalf("resolution capabilities = %v, want %d", caps, len(suiteCaps))
	}
	for _, c := range caps {
		cm := c.(map[string]any)
		fp, _ := cm["fingerprint"].(string)
		if !strings.HasPrefix(fp, "sha256:") {
			t.Fatalf("resolved capability fingerprint wrong: %v", cm)
		}
	}

	// Idempotency: applying the already-applied plan writes nothing,
	// changed:false, exit 0 (SPEC §4.3 apply row).
	r2 := runIn(t, bin, repo, env, "suite", "apply", "--yes", "--json")
	if r2.exit != 0 {
		t.Fatalf("second apply exit = %d (stdout: %q)", r2.exit, r2.stdout)
	}
	d2 := envelopeData(t, r2)
	if d2["changed"] != false || d2["wrote"] != false {
		t.Fatalf("second apply must be changed:false/wrote:false, got %v", d2)
	}
	second, _ := os.ReadFile(resPath)
	if !bytes.Equal(first, second) {
		t.Fatal("second apply changed the resolution bytes")
	}

	// lock then apply = same state: plan prints nothing, check passes.
	rp := runIn(t, bin, repo, env, "suite", "plan")
	if strings.TrimSpace(rp.stdout) != "" || rp.exit != 0 {
		t.Fatalf("after lock+apply plan must be empty, exit 0: %q", rp.stdout)
	}
	if rc := runIn(t, bin, repo, env, "suite", "check"); rc.exit != 0 {
		t.Fatalf("after lock+apply check exit = %d", rc.exit)
	}
}

func TestSuiteApplyDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}
	r := runIn(t, bin, repo, env, "suite", "apply", "--dry-run", "--json")
	if r.exit != 0 {
		t.Fatalf("dry-run apply exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	data := envelopeData(t, r)
	if data["changed"] != true || data["wrote"] != false || data["dry_run"] != true {
		t.Fatalf("dry-run apply data wrong: %v", data)
	}
	if _, err := os.Stat(filepath.Join(stateDirOf(env), "resolutions")); !os.IsNotExist(err) {
		t.Fatalf("dry-run apply must write no resolution, stat err = %v", err)
	}
}

// ---- failure injection: the original lockfile stays byte-identical ---------

// TestSuiteLockWriteFailureOriginalByteIdentical makes the repo directory
// read-only so atomicfs cannot create its lock/temp file: the run must fail
// with exit 4 and the existing lockfile must stay byte-identical with no
// litter (invariant 3).
func TestSuiteLockWriteFailureOriginalByteIdentical(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)
	if r := runIn(t, bin, repo, env, "suite", "lock"); r.exit != 0 {
		t.Fatalf("lock exit = %d", r.exit)
	}
	before := readLockBytes(t, repo)

	// Drift the manifest so the regeneration really would write.
	changed := strings.Replace(suiteManifest, "allow: [git, go]", "allow: [git, go, npm]", 1)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(repo, 0o500); err != nil {
		t.Fatal(err)
	}
	r := runIn(t, bin, repo, env, "suite", "lock", "--json")
	os.Chmod(repo, 0o755) // restore before any assertion can fail the test
	if r.exit != 4 {
		t.Fatalf("failed lock exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	var envDoc map[string]any
	json.Unmarshal([]byte(r.stdout), &envDoc)
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "external_failure" {
		t.Fatalf("error wrong: %v", envDoc["error"])
	}
	after := readLockBytes(t, repo)
	if !bytes.Equal(before, after) {
		t.Fatalf("original lockfile not byte-identical:\nbefore %q\nafter %q", before, after)
	}
	// No temp litter in the repo.
	fis, _ := os.ReadDir(repo)
	for _, fi := range fis {
		if strings.Contains(fi.Name(), "faust.lock.tmp") || strings.HasSuffix(fi.Name(), ".lock") && fi.Name() != "faust.lock" {
			t.Fatalf("litter left behind: %s", fi.Name())
		}
	}
}

// ---- usage / gating ----------------------------------------------------------

func TestSuiteUsageErrors(t *testing.T) {
	bin := faustBin(t)
	repo := suiteRepo(t)
	env := runtimeEnv(t)

	// No subcommand: exit 1.
	if r := runIn(t, bin, repo, env, "suite"); r.exit != 1 {
		t.Fatalf("bare suite exit = %d, want 1", r.exit)
	}
	// Unknown subcommand: exit 1.
	if r := runIn(t, bin, repo, env, "suite", "bogus"); r.exit != 1 {
		t.Fatalf("suite bogus exit = %d, want 1", r.exit)
	}
	// Subcommand-scoped flags: --yes belongs to apply only, --update to lock.
	if r := runIn(t, bin, repo, env, "suite", "lock", "--yes"); r.exit != 1 {
		t.Fatalf("suite lock --yes exit = %d, want 1 (flag scoping)", r.exit)
	}
	if r := runIn(t, bin, repo, env, "suite", "plan", "--update"); r.exit != 1 {
		t.Fatalf("suite plan --update exit = %d, want 1 (flag scoping)", r.exit)
	}
	// --lock is rejected outside suite commands.
	if r := runIn(t, bin, repo, env, "validate", "--lock", "x"); r.exit != 1 {
		t.Fatalf("validate --lock exit = %d, want 1 (flag scoping)", r.exit)
	}
}

func TestSuiteMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	env := runtimeEnv(t)
	for _, sub := range []string{"plan", "check", "lock", "apply"} {
		args := []string{"suite", sub}
		if sub == "apply" {
			args = append(args, "--yes")
		}
		r := runIn(t, bin, repo, env, args...)
		if r.exit != 3 {
			t.Fatalf("suite %s without manifest exit = %d, want 3 (stdout: %q)", sub, r.exit, r.stdout)
		}
	}
}

// ---- help documents the suite commands ---------------------------------------

func TestSuiteHelpFooter(t *testing.T) {
	bin := faustBin(t)
	dir := t.TempDir()
	env := runtimeEnv(t)
	h := runIn(t, bin, dir, env, "--help")
	if h.exit != 0 {
		t.Fatalf("--help exit = %d", h.exit)
	}
	for _, want := range []string{
		"suite plan|apply|check|lock", "--lock <path>", "--update",
		"suite plan|check|lock|apply (v3 expander)",
	} {
		if !strings.Contains(h.stdout, want) {
			t.Fatalf("help must document %q: %q", want, h.stdout)
		}
	}
}

// ---- S3: declared MCP tool identities and per-tool digests -----------------

const suiteToolsManifest = `version: 1
name: demo
short: demo
purpose: A demo repository with declared MCP tool identity metadata.
path: "."
tooling:
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "@modelcontextprotocol/server-postgres"]
      tools:
        - name: query
          description: "Run a read-only SQL query"
          input_schema:
            type: object
            properties:
              sql:
                type: string
            required: [sql]
        - name: list_tables
          description: "List tables"
          input_schema:
            type: object
`

func capabilityByID(t *testing.T, data map[string]any, id string) map[string]any {
	t.Helper()
	caps, _ := data["capabilities"].([]any)
	for _, c := range caps {
		cm, _ := c.(map[string]any)
		if cm["id"] == id {
			return cm
		}
	}
	t.Fatalf("capability %q missing from %v", id, data["capabilities"])
	return nil
}

// Only a declared tool description changes: the per-tool digest for that tool
// changes, the other tool's digest does not, the capability fingerprint changes,
// and the changed tool is named by id in suite plan/check/refusal output. The
// ungranted new fingerprint exits 5 and never rewrites grants.yml.
func TestSuiteDeclaredToolDescriptionChangeNamesToolID(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, suiteToolsManifest)
	env := runtimeEnv(t)

	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("lock exit = %d: %s", r.exit, r.stdout)
	}
	if r := runIn(t, bin, repo, env, "grant", "--all", "--json"); r.exit != 0 {
		t.Fatalf("grant --all exit = %d: %s", r.exit, r.stdout)
	}
	grantsPath := filepath.Join(envConfigDir(env), "grants.yml")
	grantsBefore, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("read grants before drift: %v", err)
	}

	planBefore := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if planBefore.exit != 0 {
		t.Fatalf("plan before exit = %d: %s", planBefore.exit, planBefore.stdout)
	}
	capBefore := capabilityByID(t, envelopeData(t, planBefore), "mcp/postgres")
	toolsBefore, _ := capBefore["tools"].([]any)
	if len(toolsBefore) != 2 {
		t.Fatalf("plan mcp/postgres tools = %v, want two declared tool digests", capBefore["tools"])
	}
	digestsBefore := map[string]string{}
	for _, raw := range toolsBefore {
		row, _ := raw.(map[string]any)
		id, _ := row["id"].(string)
		digest, _ := row["digest"].(string)
		if !strings.HasPrefix(digest, "sha256:") || len(digest) != len("sha256:")+64 {
			t.Fatalf("tool %q digest %q must be sha256:<64 hex>", id, digest)
		}
		digestsBefore[id] = digest
	}
	if digestsBefore["mcp/postgres/query"] == "" || digestsBefore["mcp/postgres/list_tables"] == "" {
		t.Fatalf("tool ids wrong: %v", digestsBefore)
	}

	// Edit ONLY one declared tool description.
	drifted := strings.Replace(suiteToolsManifest,
		`description: "Run a read-only SQL query"`,
		`description: "Run any SQL query"`, 1)
	if drifted == suiteToolsManifest {
		t.Fatal("fixture edit did not apply")
	}
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(drifted), 0o644); err != nil {
		t.Fatal(err)
	}

	planAfter := runIn(t, bin, repo, env, "suite", "plan", "--json")
	if planAfter.exit != 0 {
		t.Fatalf("plan after exit = %d: %s", planAfter.exit, planAfter.stdout)
	}
	capAfter := capabilityByID(t, envelopeData(t, planAfter), "mcp/postgres")
	if capAfter["state"] != "changed" {
		t.Fatalf("mcp/postgres state after tool description change = %v, want changed", capAfter["state"])
	}
	changes, _ := capAfter["tool_changes"].([]any)
	if len(changes) != 1 || changes[0] != "mcp/postgres/query" {
		t.Fatalf("tool_changes = %v, want only mcp/postgres/query", capAfter["tool_changes"])
	}
	fields, _ := capAfter["fields"].([]any)
	foundField := false
	for _, f := range fields {
		if s, _ := f.(string); strings.Contains(s, "mcp/postgres/query") {
			foundField = true
		}
	}
	if !foundField {
		t.Fatalf("plan fields %v must name the changed tool id", fields)
	}
	toolsAfter, _ := capAfter["tools"].([]any)
	digestsAfter := map[string]string{}
	for _, raw := range toolsAfter {
		row, _ := raw.(map[string]any)
		id, _ := row["id"].(string)
		digest, _ := row["digest"].(string)
		digestsAfter[id] = digest
	}
	if digestsAfter["mcp/postgres/query"] == digestsBefore["mcp/postgres/query"] {
		t.Fatalf("query digest unchanged after description edit: %v", digestsAfter)
	}
	if digestsAfter["mcp/postgres/list_tables"] != digestsBefore["mcp/postgres/list_tables"] {
		t.Fatalf("unchanged tool digest drifted: before %v after %v", digestsBefore, digestsAfter)
	}

	// suite check without relock: lock_drift verdict names the tool id.
	check := runIn(t, bin, repo, env, "suite", "check", "--json")
	if check.exit != 2 {
		t.Fatalf("suite check after tool change exit = %d, want 2: %s", check.exit, check.stdout)
	}
	if !strings.Contains(check.stdout, "mcp/postgres/query") {
		t.Fatalf("suite check --json must name changed tool id: %s", check.stdout)
	}
	checkEnv := map[string]any{}
	if err := json.Unmarshal([]byte(check.stdout), &checkEnv); err != nil {
		t.Fatal(err)
	}
	checkData, _ := checkEnv["data"].(map[string]any)
	checkCap := capabilityByID(t, checkData, "mcp/postgres")
	checkChanges, _ := checkCap["tool_changes"].([]any)
	if len(checkChanges) != 1 || checkChanges[0] != "mcp/postgres/query" {
		t.Fatalf("suite check data.capabilities tool_changes = %v", checkCap["tool_changes"])
	}

	// Relock: the new fingerprint is locked but not granted → exit 5.
	if r := runIn(t, bin, repo, env, "suite", "lock", "--json"); r.exit != 0 {
		t.Fatalf("relock exit = %d: %s", r.exit, r.stdout)
	}
	refusal := runIn(t, bin, repo, env, "suite", "check", "--require-grants", "--json")
	if refusal.exit != 5 {
		t.Fatalf("suite check --require-grants after tool change exit = %d, want 5: %s", refusal.exit, refusal.stdout)
	}
	if !strings.Contains(refusal.stdout, "mcp/postgres/query") {
		t.Fatalf("exit-5 refusal must name changed tool id: %s", refusal.stdout)
	}
	var refusalEnv map[string]any
	if err := json.Unmarshal([]byte(refusal.stdout), &refusalEnv); err != nil {
		t.Fatal(err)
	}
	errObj, _ := refusalEnv["error"].(map[string]any)
	details, _ := errObj["details"].(map[string]any)
	changed, _ := details["changed_tools"].([]any)
	if len(changed) != 1 || changed[0] != "mcp/postgres/query" {
		t.Fatalf("error.details.changed_tools = %v, want [mcp/postgres/query]", details["changed_tools"])
	}
	refusalData, _ := refusalEnv["data"].(map[string]any)
	refusalCap := capabilityByID(t, refusalData, "mcp/postgres")
	refusalTools, _ := refusalCap["tools"].([]any)
	if len(refusalTools) != 2 {
		t.Fatalf("refusal data.capabilities[].tools = %v, want per-tool digests", refusalCap["tools"])
	}
	grantsAfter, err := os.ReadFile(grantsPath)
	if err != nil {
		t.Fatalf("read grants after refusal: %v", err)
	}
	if !bytes.Equal(grantsBefore, grantsAfter) {
		t.Fatal("grant refusal rewrote grants.yml (must never auto-grant or widen)")
	}
}
