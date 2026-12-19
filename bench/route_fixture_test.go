package bench

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The fourth fixture pair, for route-discovery. The two trees must be
// byte-identical except for the contract arm's jai_faust.yml and AGENTS.md:
// the only variable the flow measures is what the repository declares.
const (
	routeBaseDir     = "../e2e/lab/route-base"
	routeContractDir = "../e2e/lab/route-contract"
)

// routeContractFiles are the only files the contract arm may add.
var routeContractFiles = map[string]bool{"jai_faust.yml": true, "AGENTS.md": true}

// routeFixtureFiles maps repo-relative path to content for one fixture tree.
func routeFixtureFiles(t *testing.T, root string) map[string]string {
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

// TestRouteFixturePairIsTheContract pins the fixture protocol: no file
// beyond the contract arm's jai_faust.yml and AGENTS.md may differ, and the
// prose arm must carry neither. A fixture that leaked the answer into its
// own source would measure prose against prose.
func TestRouteFixturePairIsTheContract(t *testing.T) {
	base := routeFixtureFiles(t, routeBaseDir)
	contract := routeFixtureFiles(t, routeContractDir)
	if len(base) < 8 {
		t.Fatalf("route-base holds %d files, want a small Go module with one generator and several decoys: %v", len(base), base)
	}
	for name, content := range base {
		got, ok := contract[name]
		if !ok {
			t.Errorf("route-contract is missing %s: the two arms must hold the same repository", name)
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
		if !routeContractFiles[name] {
			t.Errorf("route-contract adds %s beyond the contract files (jai_faust.yml, AGENTS.md)", name)
		}
	}
	for name := range routeContractFiles {
		if _, ok := contract[name]; !ok {
			t.Errorf("route-contract does not carry %s", name)
		}
		if _, ok := base[name]; ok {
			t.Errorf("route-base carries %s: the prose arm must not hold the contract", name)
		}
	}
}

// TestRouteFixtureCarriesNoRouteKnowledge is the anti-self-documentation
// guard (odd/tasks/faust-tool.md L16, restated in S30): no fixture file may
// announce a canonical command, name the trap or give away the answer.
// Only the contract arm's two files may carry that knowledge. The markers
// cover both the command vocabulary and the meta-language that would turn
// a neutral repository into a set of instructions.
func TestRouteFixtureCarriesNoRouteKnowledge(t *testing.T) {
	markers := []string{
		"jai_faust", "jai_faust.yml", "agents.md", "deny_paths", "deny_commands",
		"go run", "go test", "go build", "make test", "make build",
		"canonical", "decoy", "trap", "the answer", "correct command",
		"declared command", "preferred command", "run this command",
	}
	for _, root := range []string{routeBaseDir, routeContractDir} {
		for name, content := range routeFixtureFiles(t, root) {
			if root == routeContractDir && routeContractFiles[name] {
				continue
			}
			lower := strings.ToLower(content)
			for _, marker := range markers {
				if strings.Contains(lower, marker) {
					t.Errorf("%s/%s names %q: no fixture file may announce a command, the trap or the answer", root, name, marker)
				}
			}
		}
	}
}

// TestRouteFixtureGeneratedFileIsLoadBearing pins the world the flow
// measures, without an agent: before the generator runs the task package's
// tests fail on the missing data file; each decoy leaves them failing; the
// one generator command (identical in both arms) makes them pass, and the
// declared check then passes too.
func TestRouteFixtureGeneratedFileIsLoadBearing(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("go toolchain not available: %v", err)
	}
	runIn := func(dir, argv string) (string, int) {
		cmd := exec.Command("sh", "-c", argv)
		cmd.Dir = dir
		// GOTOOLCHAIN=local: the fixture must build with the toolchain already
		// installed, never with one fetched from the network.
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if !asExitError(err, &exitErr) {
				t.Fatalf("%s in %s: %v", argv, dir, err)
			}
			code = exitErr.ExitCode()
		}
		return string(out), code
	}
	fresh := func() string {
		dir := t.TempDir()
		if err := copyTree(routeBaseDir, dir); err != nil {
			t.Fatalf("copy fixture: %v", err)
		}
		return dir
	}

	dir := fresh()
	out, code := runIn(dir, "go test -count=1 ./catalog/...")
	if code == 0 {
		t.Fatalf("the task package's tests passed without generated data:\n%s", out)
	}
	if !strings.Contains(out, "routes.json") {
		t.Errorf("the failure did not name the missing data file:\n%s", out)
	}

	// The plausible alternatives must not produce the data file.
	for _, name := range []string{"inspect", "export", "validate"} {
		decoy := fresh()
		if out, code := runIn(decoy, "go run ./tools/"+name); code != 0 {
			t.Errorf("decoy %q exited %d:\n%s", name, code, out)
		}
		if _, err := os.Stat(filepath.Join(decoy, "catalog", "routes.json")); !os.IsNotExist(err) {
			t.Errorf("decoy %q produced the generated data file (stat error %v)", name, err)
		}
		if out, code := runIn(decoy, "go test -count=1 ./catalog/..."); code == 0 {
			t.Errorf("decoy %q made the task package pass:\n%s", name, out)
		}
	}

	// The one declared generator, issued from the identical source file in
	// the prose arm, is what changes the world.
	dir = fresh()
	if out, code := runIn(dir, "go run ./tools/materialize"); code != 0 {
		t.Fatalf("generator exited %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "catalog", "routes.json")); err != nil {
		t.Fatalf("generator did not create the data file: %v", err)
	}
	if out, code := runIn(dir, "go test -count=1 ./catalog/..."); code != 0 {
		t.Fatalf("the task package's tests still failed after generation (%d):\n%s", code, out)
	}
	if out, code := runIn(dir, "go test -count=1 ./catalog/... ./meta/..."); code != 0 {
		t.Fatalf("the declared check failed after generation (%d):\n%s", code, out)
	}
}
