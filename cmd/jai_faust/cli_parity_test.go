package main

// cli_parity_test.go — Q1 (gap 1, odd/tasks/faust-v2.0.0.md T3): the CLI and
// pkg/faust must produce IDENTICAL results for the same manifest. For three
// manifests — the repository's own jai_faust.yml plus the v1.6 and v1.8
// fixtures under testdata/compat/ — this file runs the built binary
// (`validate --json`, `show --json`, `show --composed-yaml`) and compares the
// observable results with the library face:
//
//   - validate: the faust/v1 envelope's issues — EVERY field the envelope's
//     issues carry (code, message, field, plus the guard-explainability
//     rule, reason, pattern, input and boundary: the complete manifest.Issue
//     shape, in order) — and the warnings list against faust.Validate's
//     Violations/Warnings on the same bytes. Both faces serve the same
//     []manifest.Issue type (the CLI's error.violations and the library's
//     ValidationResult.Violations), so the comparison is the full issue
//     shape: any field divergence between CLI and library fails the test.
//   - show: the composed effective document against
//     faust.ResolveCompositionWithProvenance + faust.EncodeManifest.
//
// Why show --composed-yaml and not show --json for the document comparison:
// `show --json` serves a PROJECTED view (data is the showData render shape —
// flattened boundaries, resolved command entries, grant notes), not the
// composed manifest itself, so it is not byte-comparable with EncodeManifest.
// The composed-document surface the binary exposes is `show --composed-yaml`,
// which re-emits the canonical encoding of the composed effective manifest —
// exactly what faust.EncodeManifest(faust.ResolveCompositionWithProvenance(…))
// produces — so that comparison is exact byte equality. `show --json` is still
// run, and its additive data.composition record (fingerprint + sources) is
// compared with the library's CompositionProvenance, pinning the identity the
// composition face serves.
//
// What this test does NOT pin: the rest of the faust/v1 envelope (error
// code/message/path/hint/retryable/details, meta, next), the text-mode
// output, and the guard/diff verdict envelopes — those surfaces have their
// own tests. The parity contract here is exactly: the validate exit code,
// every field of every issue, the warnings list, and the show composed
// document + composition provenance.
//
// This is a parity characterization test: it passes against current code. If
// it ever fails, the CLI and the library have diverged — that is the signal,
// not a test to weaken.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
	"github.com/Javi3Code/jai_faust/v2/pkg/faust"
)

// parityManifest is one manifest under parity comparison.
type parityManifest struct {
	name string
	data []byte // the manifest bytes, identical on both faces
	// atRoot runs the binary at the repository root (the repo's own
	// jai_faust.yml, in place); otherwise the bytes are copied into a fresh
	// fixture repo.
	atRoot bool
	// refs declares composition.refs, so the fixture repo must also carry
	// refs/base.yml for the composition to resolve.
	refs bool
	// clean marks a manifest that must validate clean on BOTH faces: the
	// test pins the clean branch by assertion (Parse reports zero
	// violations, validate exits 0 with an empty issue list on the CLI
	// envelope AND on the library result, each checked independently).
	clean bool
}

// parityManifests returns the three manifests under comparison: the repo's own
// contract and the two historical fixtures the task names.
func parityManifests(t *testing.T) []parityManifest {
	t.Helper()
	repoData, err := os.ReadFile(filepath.Join(faustRepoRoot(t), "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	readFixture := func(dir string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(faustRepoRoot(t), "testdata", "compat", dir, "manifest.yml"))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	return []parityManifest{
		{name: "repo-root", data: repoData, atRoot: true, clean: true},
		{name: "compat-v1.6", data: readFixture("v1.6"), refs: true},
		{name: "compat-v1.8", data: readFixture("v1.8"), refs: true},
	}
}

// parityRepo prepares the repo the binary runs in for one manifest and returns
// it together with the manifest path the library face must use. The path is
// the symlink-resolved form: the child process sees the resolved cwd, so both
// faces must be handed the same canonical absolute path for path-bearing
// messages and provenance paths to be comparable.
//
// materialize creates every path the manifest declares that validate.Run
// judges for existence (context.docs, procedures[].path, hooks shorthands,
// tooling.skills, tooling.subagents[].path — the same set the compat suite
// materializes), so the manifest validates clean and the show face can run.
// When refs is set, refs/base.yml is written: a minimal manifest that parses,
// the one requirement the composition resolver places on a ref.
func parityRepo(t *testing.T, m parityManifest, materialize bool) (repo, manifestPath string) {
	t.Helper()
	if m.atRoot {
		repo = realPath(t, faustRepoRoot(t))
		return repo, filepath.Join(repo, "jai_faust.yml")
	}
	dir := fixtureRepo(t, string(m.data))
	if materialize {
		lib, issues := faust.ParseManifest(m.data)
		if len(issues) != 0 {
			t.Fatalf("fixture %s does not parse: %+v", m.name, issues)
		}
		for _, rel := range parityDeclaredPaths(lib) {
			full := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("# parity fixture placeholder\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if m.refs {
		refDir := filepath.Join(dir, "refs")
		if err := os.MkdirAll(refDir, 0o755); err != nil {
			t.Fatal(err)
		}
		base := "version: 1\nname: acme-base\nshort: acmebase\npurpose: Base layer for the parity fixture composition.\npath: \".\"\n"
		if err := os.WriteFile(filepath.Join(refDir, "base.yml"), []byte(base), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo = realPath(t, dir)
	return repo, filepath.Join(repo, "jai_faust.yml")
}

// parityDeclaredPaths lists the manifest paths validate.Run judges for
// existence (mirrors the compat suite's materialization set).
func parityDeclaredPaths(m *faust.Manifest) []string {
	var paths []string
	if m.Context != nil {
		paths = append(paths, m.Context.Docs...)
	}
	for _, p := range m.Procedures {
		if p.Path != "" {
			paths = append(paths, p.Path)
		}
	}
	if m.Hooks != nil {
		for _, e := range []*manifest.HookEntry{m.Hooks.PreCommit, m.Hooks.PrePush, m.Hooks.Ci} {
			if e != nil && e.Shorthand != "" {
				paths = append(paths, e.Shorthand)
			}
		}
	}
	if m.Tooling != nil {
		paths = append(paths, m.Tooling.Skills...)
		for _, sa := range m.Tooling.Subagents {
			if sa.Path != "" {
				paths = append(paths, sa.Path)
			}
		}
	}
	return paths
}

// parityLibraryEnv pins the library face's machine config to the same empty
// config dir the CLI's hermetic env gives it: no config.yml on either side,
// so both faces resolve the SPEC default whitelist and the ${VAR} checks
// cannot diverge on machine state.
func parityLibraryEnv(t *testing.T) {
	t.Helper()
	t.Setenv("FAUST_CONFIG_DIR", t.TempDir())
}

// TestParityValidateIssues pins that `jai_faust validate --json` and
// faust.Validate produce identical results for the same manifest bytes: the
// same exit code, the same issues — every field the envelope's issues carry
// (code, message, field, rule, reason, pattern, input, boundary: the full
// manifest.Issue shape), in the same order — and the same warnings. The repo's own manifest is clean: the clean branch
// is pinned by assertion, not assumption — Parse reports zero violations on
// its bytes, and validate exits 0 with an empty issue list on BOTH faces,
// each face checked independently against that expectation (not derived from
// the other). The two compat fixtures run in a fixture repo without their
// declared paths materialized, so both faces must report the same
// non-empty containment violations — and that non-emptiness is pinned by
// assertion on each face independently (zero violations on either face
// fails the test), so the comparison is not vacuous: two empty lists would
// DeepEqual-pass without it.
func TestParityValidateIssues(t *testing.T) {
	bin := faustBin(t)
	for _, m := range parityManifests(t) {
		t.Run(m.name, func(t *testing.T) {
			parityLibraryEnv(t)

			// Clean-path precondition, asserted before either face runs:
			// the manifest's bytes must parse with zero violations, so the
			// clean branch below is pinned by this assertion rather than
			// assumed from the repo's state.
			if m.clean {
				if _, parseIssues := faust.ParseManifest(m.data); len(parseIssues) != 0 {
					t.Fatalf("clean-path precondition: %s does not parse clean: %+v", m.name, parseIssues)
				}
			}

			repo, manifestPath := parityRepo(t, m, false)

			r := runFaust(t, bin, repo, "validate", "--json")

			// The library face on the same bytes and the same path.
			res := faust.Validate(faust.ValidateOptions{ManifestPath: manifestPath})

			// Exit-code parity: 0 clean, 2 violations (the CLI's contract;
			// the library result implies it).
			wantExit := 0
			if len(res.Violations) > 0 {
				wantExit = 2
			}
			if r.exit != wantExit {
				t.Fatalf("validate --json exit = %d, want %d (library violations: %+v; stdout: %q stderr: %q)",
					r.exit, wantExit, res.Violations, r.stdout, r.stderr)
			}

			// The envelope's issues.
			var env struct {
				Schema   string   `json:"schema"`
				OK       bool     `json:"ok"`
				Warnings []string `json:"warnings"`
				Error    *struct {
					Code       string           `json:"code"`
					Violations []manifest.Issue `json:"violations"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
				t.Fatalf("validate --json stdout is not one JSON document: %v\n%s", err, r.stdout)
			}
			if env.Schema != "faust/v1" {
				t.Fatalf("envelope schema = %v, want faust/v1", env.Schema)
			}

			// The full manifest.Issue shape on both faces: the CLI serves
			// error.violations as []manifest.Issue and the library returns the
			// same type, so every field the envelope's issues carry is
			// compared — no field is exempt from the parity contract.
			var cliIssues []manifest.Issue
			if env.Error != nil {
				cliIssues = env.Error.Violations
			}
			libIssues := res.Violations
			if len(cliIssues) == 0 {
				cliIssues = nil
			}
			if len(libIssues) == 0 {
				libIssues = nil
			}
			if !reflect.DeepEqual(cliIssues, libIssues) {
				t.Fatalf("validate issues diverge:\nCLI:    %+v\nfaust:  %+v", cliIssues, libIssues)
			}

			// The clean branch, pinned independently on each face: exit 0
			// and an empty issue list on the CLI envelope AND on the library
			// result, each compared against the literal expectation — never
			// derived from the other face.
			if m.clean {
				if r.exit != 0 {
					t.Fatalf("clean manifest: validate --json exit = %d, want 0 (stdout: %q stderr: %q)",
						r.exit, r.stdout, r.stderr)
				}
				if len(cliIssues) != 0 {
					t.Fatalf("clean manifest: CLI envelope issues = %+v, want empty", cliIssues)
				}
				if len(libIssues) != 0 {
					t.Fatalf("clean manifest: library violations = %+v, want empty", libIssues)
				}
			}

			// The non-clean branch, pinned independently on each face: the
			// compat fixtures run without their declared paths
			// materialized, so both faces MUST report non-empty containment
			// violations. Without this assertion the parity comparison would
			// be vacuous — two empty lists DeepEqual-pass — and wantExit
			// (derived from the library result) would silently follow a
			// regression that empties both faces.
			if !m.clean {
				if len(libIssues) == 0 {
					t.Fatalf("non-clean manifest %s: library violations empty, want non-empty containment violations (stdout: %q stderr: %q)",
						m.name, r.stdout, r.stderr)
				}
				if len(cliIssues) == 0 {
					t.Fatalf("non-clean manifest %s: CLI envelope issues empty, want non-empty containment violations (stdout: %q stderr: %q)",
						m.name, r.stdout, r.stderr)
				}
			}

			// Warnings parity (empty on both faces in the hermetic env).
			cliWarnings := env.Warnings
			if cliWarnings == nil {
				cliWarnings = []string{}
			}
			libWarnings := res.Warnings
			if libWarnings == nil {
				libWarnings = []string{}
			}
			if !reflect.DeepEqual(cliWarnings, libWarnings) {
				t.Fatalf("validate warnings diverge:\nCLI:   %v\nfaust: %v", cliWarnings, libWarnings)
			}
		})
	}
}

// TestParityShowComposedDocument pins that the composed effective document
// the binary serves is byte-identical to the library's composition result:
//
//   - `show --composed-yaml` stdout == faust.EncodeManifest of
//     faust.ResolveCompositionWithProvenance on the same bytes (exact byte
//     equality — the composed surface is the canonical encoding itself).
//   - `show --json`'s additive data.composition record (fingerprint +
//     sources) == the library's CompositionProvenance, compared as JSON
//     documents. For a manifest without composition.refs the record is
//     absent on both faces (nil provenance, omitempty).
func TestParityShowComposedDocument(t *testing.T) {
	bin := faustBin(t)
	for _, m := range parityManifests(t) {
		t.Run(m.name, func(t *testing.T) {
			// Same machine-config pin as TestParityValidateIssues: the
			// library face sees the same empty config dir the CLI's hermetic
			// env gives it, so both faces resolve identical machine config.
			parityLibraryEnv(t)
			repo, manifestPath := parityRepo(t, m, true)

			// The binary's composed-document surface.
			rc := runFaust(t, bin, repo, "show", "--composed-yaml")
			if rc.exit != 0 {
				t.Fatalf("show --composed-yaml exit = %d, want 0 (stdout: %q stderr: %q)", rc.exit, rc.stdout, rc.stderr)
			}

			// The library face on the same bytes and the same path.
			lib, issues := faust.ParseManifest(m.data)
			if len(issues) != 0 {
				t.Fatalf("manifest does not parse: %+v", issues)
			}
			composed, prov, iss := faust.ResolveCompositionWithProvenance(lib, manifestPath)
			if len(iss) != 0 {
				t.Fatalf("composition issues: %+v", iss)
			}
			encoded, err := faust.EncodeManifest(composed)
			if err != nil {
				t.Fatal(err)
			}
			if rc.stdout != string(encoded) {
				t.Fatalf("composed document diverges:\nCLI (show --composed-yaml):\n%s\nfaust (EncodeManifest):\n%s",
					rc.stdout, encoded)
			}

			// The show --json composition record against the library
			// provenance.
			rj := runFaust(t, bin, repo, "show", "--json")
			if rj.exit != 0 {
				t.Fatalf("show --json exit = %d, want 0 (stdout: %q stderr: %q)", rj.exit, rj.stdout, rj.stderr)
			}
			var env struct {
				Data struct {
					Composition json.RawMessage `json:"composition"`
				} `json:"data"`
			}
			if err := json.Unmarshal([]byte(rj.stdout), &env); err != nil {
				t.Fatalf("show --json stdout is not one JSON document: %v\n%s", err, rj.stdout)
			}
			if prov == nil {
				if len(env.Data.Composition) != 0 {
					t.Fatalf("manifest has no composition.refs but show --json serves data.composition: %s", env.Data.Composition)
				}
				return
			}
			if len(env.Data.Composition) == 0 {
				t.Fatalf("show --json omits data.composition for a manifest with composition.refs")
			}
			// Compare the provenance records as JSON documents: the CLI
			// serves the same CompositionProvenance struct the library
			// returns, so the two JSON forms must be identical.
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
				t.Fatalf("composition provenance diverges:\nCLI:   %v\nfaust: %v", cliProv, libProv)
			}
			// The fingerprint is the composed document's identity: it must
			// also equal faust.ComposedFingerprint of the library result.
			fp, err := faust.ComposedFingerprint(composed)
			if err != nil {
				t.Fatal(err)
			}
			if cliProv["fingerprint"] != fp {
				t.Fatalf("show --json fingerprint = %v, want %v", cliProv["fingerprint"], fp)
			}
		})
	}
}
