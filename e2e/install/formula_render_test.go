package install

// R3-D: offline render test for the Homebrew formula pipeline. It executes
// the exact run script of the release workflow's "Render Homebrew formula"
// step — extracted from .github/workflows/release.yml, so the test can never
// drift from the workflow — against packaging/homebrew/jai_faust.rb.tmpl and
// a synthetic dist/SHA256SUMS. No network, no release.
//
// Covered:
//   - positive: no __...__ placeholder survives, version and all four sha256
//     values are substituted, and `ruby -c` passes when ruby is available;
//   - negative (the round-2 defect): a missing SHA256SUMS entry fails the
//     step loudly under bash -e and NO formula file is written — the old
//     shape let sha()'s `exit 1` die inside a $(...) feeding a sed argument,
//     which does not propagate, rendering `sha256 ""` past the guard.

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// renderStepScript returns the `run` script of the workflow's
// "Render Homebrew formula" step, verbatim.
func renderStepScript(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string `yaml:"name"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatalf("release.yml does not parse: %v", err)
	}
	for _, step := range wf.Jobs["release"].Steps {
		if step.Name == "Render Homebrew formula" {
			if strings.TrimSpace(step.Run) == "" {
				t.Fatal("render step has no run script")
			}
			return step.Run
		}
	}
	t.Fatal("release.yml has no 'Render Homebrew formula' step")
	return ""
}

// runRender executes the workflow render script in a fresh workspace holding
// a copy of the template and dist/SHA256SUMS with the given lines, under the
// same bash -e -o pipefail shell GitHub Actions uses for bash steps. Returns
// the run result plus the workspace path so callers can inspect dist/.
func runRender(t *testing.T, tag string, sumsLines []string) (runResult, string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	ws := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "dist"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, "packaging", "homebrew"), 0o755); err != nil {
		t.Fatal(err)
	}
	tmpl, err := os.ReadFile(filepath.Join(repoRoot(t), "packaging", "homebrew", "jai_faust.rb.tmpl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "packaging", "homebrew", "jai_faust.rb.tmpl"), tmpl, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "dist", "SHA256SUMS"), []byte(strings.Join(sumsLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// The workflow step uses GNU `sed -i`; on a BSD-sed host translate to
	// `sed -i.bak` (accepted by both GNU and BSD sed) via a PATH shim.
	realSed, err := exec.LookPath("sed")
	if err != nil {
		t.Fatal("no sed on host")
	}
	shimDir := filepath.Join(ws, "shim")
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatal(err)
	}
	shim := "#!/bin/sh\nif [ \"$1\" = \"-i\" ]; then shift; exec " + realSed + " -i.bak \"$@\"; fi\nexec " + realSed + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shimDir, "sed"), []byte(shim), 0o755); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", "-e", "-o", "pipefail", "-c", renderStepScript(t))
	cmd.Dir = ws
	cmd.Env = append(os.Environ(), "PATH="+shimDir+string(os.PathListSeparator)+os.Getenv("PATH"), "TAG="+tag)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	exit := 0
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run render step: %v", err)
		}
		exit = ee.ExitCode()
	}
	return runResult{exit: exit, stdout: stdout.String(), stderr: stderr.String()}, ws
}

func TestFormulaRenderSubstitutesEverything(t *testing.T) {
	sums := []string{
		strings.Repeat("a", 64) + "  jai_faust_v1.2.3_darwin_amd64",
		strings.Repeat("b", 64) + "  jai_faust_v1.2.3_darwin_arm64",
		strings.Repeat("c", 64) + "  jai_faust_v1.2.3_linux_amd64",
		strings.Repeat("d", 64) + "  jai_faust_v1.2.3_linux_arm64",
	}
	r, ws := runRender(t, "v1.2.3", sums)
	if r.exit != 0 {
		t.Fatalf("render exit=%d stderr=%q", r.exit, r.stderr)
	}
	out, err := os.ReadFile(filepath.Join(ws, "dist", "jai_faust.rb"))
	if err != nil {
		t.Fatal(err)
	}
	formula := string(out)
	if re := regexp.MustCompile(`__[A-Za-z0-9_]+__`); re.MatchString(formula) {
		t.Fatalf("placeholders survive rendering: %v", re.FindAllString(formula, -1))
	}
	for _, want := range []string{
		`version "1.2.3"`,
		strings.Repeat("a", 64),
		strings.Repeat("b", 64),
		strings.Repeat("c", 64),
		strings.Repeat("d", 64),
		"releases/download/v1.2.3/jai_faust_v1.2.3_darwin_arm64",
	} {
		if !strings.Contains(formula, want) {
			t.Fatalf("rendered formula missing %q", want)
		}
	}
	// Syntax check when ruby is available (it is on the CI image and here).
	if ruby, err := exec.LookPath("ruby"); err == nil {
		out, err := exec.Command(ruby, "-c", filepath.Join(ws, "dist", "jai_faust.rb")).CombinedOutput()
		if err != nil {
			t.Fatalf("ruby -c failed: %v: %s", err, out)
		}
	}
}

func TestFormulaRenderMissingShaFailsLoudlyAndWritesNoFormula(t *testing.T) {
	// linux_arm64 entry absent from SHA256SUMS.
	sums := []string{
		strings.Repeat("a", 64) + "  jai_faust_v1.2.3_darwin_amd64",
		strings.Repeat("b", 64) + "  jai_faust_v1.2.3_darwin_arm64",
		strings.Repeat("c", 64) + "  jai_faust_v1.2.3_linux_amd64",
	}
	r, ws := runRender(t, "v1.2.3", sums)
	if r.exit == 0 {
		t.Fatalf("missing sha256 entry must fail the step under bash -e, got exit 0 (stdout: %q)", r.stdout)
	}
	if !strings.Contains(r.stderr, "missing sha256 for jai_faust_v1.2.3_linux_arm64") {
		t.Fatalf("failure must name the missing entry, got stderr %q", r.stderr)
	}
	// The defect rendered `sha256 ""` past the placeholder guard; the fixed
	// step must fail before any formula file exists.
	if _, err := os.Stat(filepath.Join(ws, "dist", "jai_faust.rb")); !os.IsNotExist(err) {
		t.Fatalf("a failed render must write no formula, got stat err=%v", err)
	}
}
