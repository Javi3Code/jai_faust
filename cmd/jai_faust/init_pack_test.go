package main

// Golden tests for `jai_faust init --pack <lang>` (SPEC §4.2/§4.3, T42/S11,
// improvement 3 from L26: packs Go/Python/Node/Rust): language pack templates
// that declare build/test/lint commands for common ecosystems, so a fresh repo
// gets a factual scaffold in one command. Tests cover pack detection (marker
// files must exist), exit codes 0/1/2, idempotency, --dry-run/--print, and
// that pack-generated manifests are byte-identical to auto-detection.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---- pack definitions (expected outputs) ----------------------------------

const packGoScaffold = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: .
stack:
  - go
commands:
  build: go build ./...
  test: go test ./...
`

const packPythonScaffold = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: .
stack:
  - python
commands:
  build: python -m build
  test: python -m pytest
`

const packNodeScaffold = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: .
stack:
  - node
commands:
  build: npm install
  test: npm test
`

const packRustScaffold = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: .
stack:
  - rust
commands:
  build: cargo build
  test: cargo test
`

// ---- pack detection: marker files must exist ------------------------------

func TestInitPackGoWithGoMod(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module demo\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "go")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "jai_faust.yml: created\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "jai_faust.yml: created\n")
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != packGoScaffold {
		t.Fatalf("jai_faust.yml = %q, want %q", got, packGoScaffold)
	}
	after := snapshot(t, repo)
	if len(after) != len(before)+1 {
		t.Fatalf("repo tree changed by %d entries, want exactly 1 (jai_faust.yml)", len(after)-len(before))
	}
	assertNoLitter(t, repo)
}

func TestInitPackGoWithoutGoModExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "go")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (marker file missing, stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "config_invalid") {
		t.Fatalf("stdout = %q, want config_invalid violation", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(repo, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Fatalf("rejected run wrote jai_faust.yml")
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitPackPythonWithPyproject(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "pyproject.toml"), []byte("[project]\nname = \"demo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "python")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != packPythonScaffold {
		t.Fatalf("jai_faust.yml = %q, want %q", got, packPythonScaffold)
	}
	assertNoLitter(t, repo)
}

func TestInitPackPythonWithRequirements(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "requirements.txt"), []byte("pytest\nblack\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "python")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (requirements.txt is a valid marker, stdout: %q)", r.exit, r.stdout)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != packPythonScaffold {
		t.Fatalf("jai_faust.yml = %q, want %q", got, packPythonScaffold)
	}
}

func TestInitPackPythonWithSetupPy(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "setup.py"), []byte("from setuptools import setup\nsetup()\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "python")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (setup.py is a valid marker, stdout: %q)", r.exit, r.stdout)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != packPythonScaffold {
		t.Fatalf("jai_faust.yml = %q, want %q", got, packPythonScaffold)
	}
}

func TestInitPackPythonWithoutMarkersExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "python")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (no marker files, stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "config_invalid") {
		t.Fatalf("stdout = %q, want config_invalid violation", r.stdout)
	}
	assertSnapshotUnchanged(t, repo, before)
	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "python", "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json failure path broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "config_invalid" {
		t.Fatalf("error wrong: %v", errObj)
	}
}

func TestInitPackNodeWithPackageJSON(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name":"demo","scripts":{"build":"echo build","test":"echo test"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "node")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != packNodeScaffold {
		t.Fatalf("jai_faust.yml = %q, want %q", got, packNodeScaffold)
	}
}

func TestInitPackNodeWithoutPackageJSONExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "node")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitPackRustWithCargoToml(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "Cargo.toml"), []byte("[package]\nname = \"demo\"\nversion = \"0.1.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "rust")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != packRustScaffold {
		t.Fatalf("jai_faust.yml = %q, want %q", got, packRustScaffold)
	}
}

func TestInitPackRustWithoutCargoTomlExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "rust")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitPackBogusExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "bogus")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (unknown pack, stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stderr, "unknown pack") {
		t.Fatalf("stderr = %q, want 'unknown pack' message", r.stderr)
	}
	assertSnapshotUnchanged(t, repo, before)
	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "bogus", "--json")
	if rj.exit != 1 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json usage envelope broken: exit %d stdout %q", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("error wrong: %v", errObj)
	}
}

// ---- pack --pack go == default detection (byte-identical) ------------------

func TestInitPackGoMatchesAutoDetection(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true) // with go.mod
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "go")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	withPack := readFileExact(t, filepath.Join(repo, "jai_faust.yml"))
	if withPack != packGoScaffold {
		t.Fatalf("--pack go scaffold = %q, want %q", withPack, packGoScaffold)
	}
	// Now without --pack: auto-detection should produce byte-identical output.
	repo2 := initRepo(t, true)
	r2 := runFaust(t, bin, repo2, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.")
	if r2.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r2.exit, r2.stdout)
	}
	autoDetected := readFileExact(t, filepath.Join(repo2, "jai_faust.yml"))
	if autoDetected != withPack {
		t.Fatalf("auto-detected = %q, --pack go = %q; must be byte-identical", autoDetected, withPack)
	}
}

// ---- idempotency: second run unchanged ------------------------------------

func TestInitPackIdempotentSecondRun(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module demo\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "go")
	if first.exit != 0 || first.stdout != "jai_faust.yml: created\n" {
		t.Fatalf("first run wrong: %+v", first)
	}
	before := snapshot(t, repo)
	second := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "go")
	if second.exit != 0 {
		t.Fatalf("second run exit = %d, want 0 (SPEC §4.3: existing valid manifest without --force: no write, exit 0)", second.exit)
	}
	if second.stdout != "jai_faust.yml: unchanged\n" {
		t.Fatalf("second run stdout = %q, want %q", second.stdout, "jai_faust.yml: unchanged\n")
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- --dry-run and --print write nothing ----------------------------------

func TestInitPackDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name":"demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "node", "--dry-run")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != packNodeScaffold {
		t.Fatalf("stdout = %q, want the manifest that would be written %q", r.stdout, packNodeScaffold)
	}
	assertSnapshotUnchanged(t, repo, before)

	rj := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "node", "--dry-run", "--json")
	if rj.exit != 0 {
		t.Fatalf("--json --dry-run exit = %d (stdout: %q)", rj.exit, rj.stdout)
	}
	env := requireEnvelope(t, rj)
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != false || data["manifest"] != packNodeScaffold {
		t.Fatalf("data wrong: %v", env["data"])
	}
	assertSnapshotUnchanged(t, repo, before)
}

func TestInitPackPrintWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "Cargo.toml"), []byte("[package]\nname = \"demo\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "rust", "--print")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != packRustScaffold {
		t.Fatalf("stdout = %q, want %q", r.stdout, packRustScaffold)
	}
	assertSnapshotUnchanged(t, repo, before)
}

// ---- --json envelope with pack data ---------------------------------------

func TestInitPackJSONEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module demo\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", "A demo repository.", "--pack", "go", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" || env["command"] != "init" || env["ok"] != true {
		t.Fatalf("envelope wrong: %v", env)
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != true {
		t.Fatalf("data.changed must be true on creation: %v", env["data"])
	}
	if data["pack"] != "go" {
		t.Fatalf("data.pack must be 'go': %v", env["data"])
	}
}

// ---- help text documents --pack ------------------------------------------

func TestHelpDocumentsPackFlag(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	h := runFaust(t, bin, repo, "--help")
	if h.exit != 0 {
		t.Fatalf("exit = %d, want 0", h.exit)
	}
	if !strings.Contains(h.stdout, "--pack") {
		t.Fatalf("--help must document --pack flag, got: %q", h.stdout)
	}
	if !strings.Contains(h.stdout, "go") || !strings.Contains(h.stdout, "python") || !strings.Contains(h.stdout, "node") || !strings.Contains(h.stdout, "rust") {
		t.Fatalf("--help must list valid packs: %q", h.stdout)
	}
}

// ---- pack does not leak to other commands --------------------------------

func TestInitPackDoesNotLeakToOtherCommands(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	r := runFaust(t, bin, repo, "validate", "--pack", "go")
	if r.exit != 1 {
		t.Fatalf("exit = %d, want 1 (pack flag must not be accepted by validate)", r.exit)
	}
	if !strings.Contains(r.stderr, "unknown flag: --pack") {
		t.Fatalf("stderr = %q, want 'unknown flag: --pack'", r.stderr)
	}
}

// ---- existing init tests still pass (PRESERVE) ----------------------------

func TestInitExistingBehaviorPreserved(t *testing.T) {
	bin := faustBin(t)
	repo := initRepo(t, true)
	r := runFaust(t, bin, repo, "init", "--name", "demo", "--short", "demo", "--purpose", initPurpose)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if got := readFileExact(t, filepath.Join(repo, "jai_faust.yml")); got != wantScaffoldGo {
		t.Fatalf("jai_faust.yml = %q, want %q", got, wantScaffoldGo)
	}
}
