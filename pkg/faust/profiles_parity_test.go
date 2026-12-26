// profiles_parity_test.go — CLI/API parity for profiles resolution (S3 of
// the v2-lts-closure work; context: SPEC.md §8 Profiles and the CHANGELOG.md
// v1.9.0/v2.0.0 entries), following the parity pattern of
// cmd/jai_faust/cli_parity_test.go: the CLI and pkg/faust must produce
// IDENTICAL results for the same manifest + selection. For a manifest
// declaring profiles this file runs the built binary (`show
// --composed-yaml`, `show --json`, `validate --json`, each with the
// `--profile` selection) and compares the observable results with the
// library face:
//
//   - composed document: `show --composed-yaml --profile <sel>` stdout ==
//     faust.EncodeManifest of faust.ResolveProfilesWithProvenance on the
//     same bytes (exact byte equality — the composed surface is the
//     canonical encoding itself), for the identity selection (no flag), a
//     single selection and a combinatoria selection.
//   - provenance: `show --json --profile <sel>`'s additive data.composition
//     record (fingerprint + profile sources) == the library's
//     CompositionProvenance, compared as JSON documents, and the fingerprint
//     == faust.ComposedFingerprint of the library result.
//   - fail-closed: `validate --profile <unknown>` exits 2 with the same
//     issues as faust.ResolveProfiles returns for the same selection — the
//     envelope's violations are compared as JSON documents against the
//     library's JSON encoding of the same issues, so every field the
//     manifest.Issue struct serializes must appear identically on both
//     faces. Both sides are encoded from the same Go struct, so a field the
//     struct's JSON tags omit (or that omitempty drops at zero value) is
//     invisible to this test on both sides: the comparison pins that the
//     CLI serves the library's Issue JSON shape exactly, not that every
//     conceivable field is covered.
//
// This is a parity characterization test: it passes against current code.
// If it ever fails, the CLI and the library have diverged — that is the
// signal, not a test to weaken.
package faust_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

var (
	parityBinOnce sync.Once
	parityBinPath string
	parityBinErr  error
)

// parityBin builds the jai_faust binary once per test run (the same pattern
// cmd/jai_faust's parity suite uses) and returns its path.
func parityBin(t *testing.T) string {
	t.Helper()
	parityBinOnce.Do(func() {
		dir, err := os.MkdirTemp("", "jai_faust-parity-bin-")
		if err != nil {
			parityBinErr = err
			return
		}
		parityBinPath = filepath.Join(dir, "jai_faust")
		out, err := exec.Command("go", "build", "-o", parityBinPath, "github.com/Javi3Code/jai_faust/v2/cmd/jai_faust").CombinedOutput()
		if err != nil {
			// Surface the compiler diagnostics: the build output is the only
			// evidence of why the binary failed to build, and every parity
			// test in the package reports this same cached error.
			parityBinErr = fmt.Errorf("go build failed:\n%s\n%w", out, err)
			return
		}
	})
	if parityBinErr != nil {
		t.Fatalf("build jai_faust binary: %v", parityBinErr)
	}
	return parityBinPath
}

// parityHermeticEnv guarantees the binary never reads or writes the real
// home dir (the same hermetic env cmd/jai_faust's tests give it).
func parityHermeticEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "FAUST_") {
			continue
		}
		env = append(env, e)
	}
	return append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_STATE_HOME="+filepath.Join(home, ".local", "state"),
		"FAUST_CONFIG_DIR="+cfg,
		"FAUST_STATE_DIR="+filepath.Join(home, ".local", "state", "jai_faust"),
	)
}

type parityRunResult struct {
	exit   int
	stdout string
	stderr string
}

func parityRun(t *testing.T, bin, dir string, args ...string) parityRunResult {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = parityHermeticEnv(t)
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
	return parityRunResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}
}

// parityProfilesRepo writes the profiles fixture manifest into a fresh repo
// and returns the repo dir (the binary runs with it as cwd).
func parityProfilesRepo(t *testing.T, manifestYAML string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYAML), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestParityProfilesComposedDocument pins that the composed effective
// document the binary serves for a --profile selection is byte-identical to
// the library's profiles-resolution result: `show --composed-yaml --profile
// <sel>` stdout == faust.EncodeManifest(faust.ResolveProfilesWithProvenance
// (…)) on the same bytes, for the identity selection (no flag), a single
// selection and a combinatoria selection (later selections override earlier
// ones, last wins).
func TestParityProfilesComposedDocument(t *testing.T) {
	bin := parityBin(t)
	cases := []struct {
		name string
		sel  []string
		args []string
	}{
		{name: "identity", sel: nil, args: nil},
		{name: "single", sel: []string{"dev"}, args: []string{"--profile", "dev"}},
		{name: "combinatoria", sel: []string{"base", "dev"}, args: []string{"--profile", "base,dev"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := parityProfilesRepo(t, profilesFixtureManifest)

			rc := parityRun(t, bin, repo, append([]string{"show", "--composed-yaml"}, tc.args...)...)
			if rc.exit != 0 {
				t.Fatalf("show --composed-yaml %v exit = %d, want 0 (stdout: %q stderr: %q)", tc.args, rc.exit, rc.stdout, rc.stderr)
			}

			lib := parseProfilesFixture(t, profilesFixtureManifest)
			composed, _, iss := faust.ResolveProfilesWithProvenance(lib, tc.sel)
			if len(iss) != 0 {
				t.Fatalf("ResolveProfilesWithProvenance issues: %+v", iss)
			}
			encoded, err := faust.EncodeManifest(composed)
			if err != nil {
				t.Fatal(err)
			}
			if rc.stdout != string(encoded) {
				t.Fatalf("composed document diverges:\nCLI (show --composed-yaml %v):\n%s\nfaust (EncodeManifest):\n%s",
					tc.args, rc.stdout, encoded)
			}
		})
	}
}

// TestParityProfilesProvenanceRecord pins that `show --json --profile <sel>`
// serves the same profiles-resolution provenance the library returns: the
// additive data.composition record (fingerprint + profile sources) compared
// as JSON documents, and the fingerprint equal to
// faust.ComposedFingerprint of the library's composed result.
func TestParityProfilesProvenanceRecord(t *testing.T) {
	bin := parityBin(t)
	repo := parityProfilesRepo(t, profilesFixtureManifest)

	rj := parityRun(t, bin, repo, "show", "--json", "--profile", "dev")
	if rj.exit != 0 {
		t.Fatalf("show --json --profile dev exit = %d, want 0 (stdout: %q stderr: %q)", rj.exit, rj.stdout, rj.stderr)
	}
	var env struct {
		Data struct {
			Composition json.RawMessage `json:"composition"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(rj.stdout), &env); err != nil {
		t.Fatalf("show --json stdout is not one JSON document: %v\n%s", err, rj.stdout)
	}
	if len(env.Data.Composition) == 0 {
		t.Fatal("show --json --profile dev omits data.composition: the profiles resolution must serve its provenance")
	}

	lib := parseProfilesFixture(t, profilesFixtureManifest)
	composed, prov, iss := faust.ResolveProfilesWithProvenance(lib, []string{"dev"})
	if len(iss) != 0 {
		t.Fatalf("ResolveProfilesWithProvenance issues: %+v", iss)
	}
	if prov == nil {
		t.Fatal("library provenance is nil, want the profiles-resolution record")
	}

	// Compare the provenance records as JSON documents: the CLI serves the
	// same CompositionProvenance struct the library returns, so the two JSON
	// forms must be identical.
	var cliProv, libProv map[string]any
	if err := json.Unmarshal(env.Data.Composition, &cliProv); err != nil {
		t.Fatal(err)
	}
	provJSON, err := json.Marshal(prov)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(provJSON, &libProv); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cliProv, libProv) {
		t.Fatalf("profiles provenance diverges:\nCLI:   %v\nfaust: %v", cliProv, libProv)
	}
	// The fingerprint is the composed document's identity: it must also
	// equal faust.ComposedFingerprint of the library result.
	fp, err := faust.ComposedFingerprint(composed)
	if err != nil {
		t.Fatal(err)
	}
	if cliProv["fingerprint"] != fp {
		t.Fatalf("show --json fingerprint = %v, want %v", cliProv["fingerprint"], fp)
	}
}

// TestParityProfilesFailClosed pins that a profile resolution failure fails
// closed identically on both faces: `validate --profile <unknown> --json`
// exits 2 and its envelope violations are exactly the issues
// faust.ResolveProfiles returns for the same selection. The comparison is
// exhaustive over the served shape: the CLI's raw violations JSON is
// compared as a JSON document against the library's JSON encoding of the
// same issues, so a field the CLI drops, renames or adds cannot hide. The
// hazard the raw-JSON comparison guards against is the decode direction:
// decoding the CLI payload into the library's Issue struct would silently
// drop any field the library struct does not serialize — including extra
// fields the CLI serves that the struct never emits — so the two raw JSON
// documents are compared instead of decoded structs.
func TestParityProfilesFailClosed(t *testing.T) {
	bin := parityBin(t)
	repo := parityProfilesRepo(t, profilesFixtureManifest)

	r := parityRun(t, bin, repo, "validate", "--json", "--profile", "nope")
	if r.exit != 2 {
		t.Fatalf("validate --profile nope --json exit = %d, want 2 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	var env struct {
		Error *struct {
			Code       string          `json:"code"`
			Violations json.RawMessage `json:"violations"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatalf("validate --json stdout is not one JSON document: %v\n%s", err, r.stdout)
	}
	if env.Error == nil {
		t.Fatalf("validate --profile nope --json served no error envelope: %s", r.stdout)
	}

	lib := parseProfilesFixture(t, profilesFixtureManifest)
	_, libIssues := faust.ResolveProfiles(lib, []string{"nope"})
	if len(libIssues) == 0 {
		t.Fatal("library face reported no issues for the unknown selection: the parity comparison would be vacuous")
	}
	libJSON, err := json.Marshal(libIssues)
	if err != nil {
		t.Fatal(err)
	}
	var cliViolations, libViolations []map[string]any
	if err := json.Unmarshal(env.Error.Violations, &cliViolations); err != nil {
		t.Fatalf("CLI violations are not a JSON array of objects: %v\n%s", err, env.Error.Violations)
	}
	if err := json.Unmarshal(libJSON, &libViolations); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cliViolations, libViolations) {
		// Print one issue per line: a multi-issue divergence as raw
		// single-line JSON is one unreadable line, where the previous %+v
		// form printed one issue per line (v2-lts-followups S8). The
		// comparison itself stays exhaustive over the full JSON documents.
		cliPretty, err := json.MarshalIndent(cliViolations, "", "  ")
		if err != nil {
			t.Fatalf("re-marshal CLI violations for the failure report: %v", err)
		}
		libPretty, err := json.MarshalIndent(libViolations, "", "  ")
		if err != nil {
			t.Fatalf("re-marshal library issues for the failure report: %v", err)
		}
		t.Fatalf("profile failure issues diverge:\nCLI:\n%s\nfaust:\n%s", cliPretty, libPretty)
	}
}
