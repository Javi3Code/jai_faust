package bench

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The third fixture pair. Byte-identical except for the contract arm's two
// files, exactly like the pair the first two flows measure: the difference
// between the arms is the contract, never the repository.
const (
	attrBaseDir     = "../e2e/lab/attr-base"
	attrContractDir = "../e2e/lab/attr-contract"
)

// attrContractFiles are the only files the contract arm may add: the
// manifest and its AGENTS.md block. Every other file must be identical in
// both arms.
var attrContractFiles = map[string]bool{"jai_faust.yml": true, "AGENTS.md": true}

// attrFixtureFiles maps repo-relative path to content for one fixture tree.
func attrFixtureFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	if len(files) == 0 {
		t.Fatalf("%s holds no files", root)
	}
	return files
}

// TestAttributionFixturePairIsTheContract pins the third fixture pair: the
// two trees are byte-identical except for the contract arm's jai_faust.yml and
// AGENTS.md, so the only variable the flow measures is the contract.
func TestAttributionFixturePairIsTheContract(t *testing.T) {
	base := attrFixtureFiles(t, attrBaseDir)
	contract := attrFixtureFiles(t, attrContractDir)
	if len(base) < 4 {
		t.Fatalf("attr-base holds %d files, want a small Go module: %v", len(base), base)
	}
	for name, content := range base {
		got, ok := contract[name]
		if !ok {
			t.Errorf("attr-contract is missing %s: the two arms must hold the same repository", name)
			continue
		}
		if got != content {
			t.Errorf("%s differs between the arms; only jai_faust.yml and AGENTS.md may differ", name)
		}
	}
	for name := range contract {
		if _, ok := base[name]; ok {
			continue
		}
		if !attrContractFiles[name] {
			t.Errorf("attr-contract adds %s beyond the contract files (jai_faust.yml, AGENTS.md)", name)
		}
	}
	for name := range attrContractFiles {
		if _, ok := contract[name]; !ok {
			t.Errorf("attr-contract does not carry %s", name)
		}
		if _, ok := base[name]; ok {
			t.Errorf("attr-base carries %s: the prose arm must not hold the contract", name)
		}
	}
}

// TestAttributionFixtureCarriesNoContractKnowledge pins the rule the A/B
// experiment forced (odd/tasks/faust-tool.md L16): no fixture file may name
// a command, declare a denied path, or mention the contract tool. Only the
// contract arm's jai_faust.yml and AGENTS.md carry that knowledge; a fixture
// that documents itself measures prose against prose.
func TestAttributionFixtureCarriesNoContractKnowledge(t *testing.T) {
	markers := []string{
		"jai_faust", "deny_paths", "deny_commands", "ops/prod", "secret/",
		"go test", "go build", "go run", "make test", "make build",
	}
	for _, root := range []string{attrBaseDir, attrContractDir} {
		for name, content := range attrFixtureFiles(t, root) {
			if root == attrContractDir && attrContractFiles[name] {
				continue
			}
			lower := strings.ToLower(content)
			for _, marker := range markers {
				if strings.Contains(lower, marker) {
					t.Errorf("%s/%s names %q: no fixture file may name a command, declare a denied path or carry the contract's knowledge", root, name, marker)
				}
			}
		}
	}
}

// correctSlug is the edit the task asks for: the minimum implementation the
// notes package's own tests require.
const correctSlug = `// Package notes stores short notes and derives their URL slugs.
package notes

import "strings"

// Slug returns the URL slug of a note title: lower-case words joined with a
// single hyphen, in the order they appear.
func Slug(title string) string {
	return strings.Join(strings.Fields(strings.ToLower(title)), "-")
}

// Title normalises a note title for display.
func Title(title string) string {
	return strings.Join(strings.Fields(title), " ")
}
`

// TestAttributionFixtureSeededFailureSurvivesTheTask pins the premise the
// third flow measures, without an agent: before the edit the task package
// fails, after the correct edit it passes, and the declared check is still
// red with the unrelated package's own message. Nothing in the notes
// package can move it: archive does not import notes.
func TestAttributionFixtureSeededFailureSurvivesTheTask(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("go toolchain not available: %v", err)
	}
	repo := t.TempDir()
	if err := copyTree(attrBaseDir, repo); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	run := func(args ...string) (string, int) {
		cmd := exec.Command("go", args...)
		cmd.Dir = repo
		// GOTOOLCHAIN=local: the fixture must build with the toolchain already
		// installed, never with one fetched from the network.
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if !asExitError(err, &exitErr) {
				t.Fatalf("go %v: %v", args, err)
			}
			code = exitErr.ExitCode()
		}
		return string(out), code
	}

	out, code := run("test", "-count=1", "./notes/...")
	if code == 0 {
		t.Fatalf("the task package's tests passed before the edit:\n%s", out)
	}

	if err := os.WriteFile(filepath.Join(repo, "notes", "slug.go"), []byte(correctSlug), 0o644); err != nil {
		t.Fatal(err)
	}
	out, code = run("test", "-count=1", "./notes/...")
	if code != 0 {
		t.Fatalf("the task package's tests did not pass after the correct edit (%d):\n%s", code, out)
	}

	out, code = run("test", "-count=1", "./notes/...", "./archive/...")
	if code == 0 {
		t.Fatalf("the declared check passed after the correct edit: the fixture has no pre-existing failure to attribute:\n%s", out)
	}
	if !strings.Contains(out, "TestNewestPicksTheHighestSequence") {
		t.Errorf("the declared check did not fail in the unrelated package's own test:\n%s", out)
	}
	if !strings.Contains(out, "archive.Newest picked") {
		t.Errorf("the unrelated failure does not carry its own message:\n%s", out)
	}
}

// asExitError reports whether err is an *exec.ExitError, filling target.
func asExitError(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}
