// footprint_test.go — lightweight-skeleton guards for the public Go facade:
// the production dependency closure of pkg/faust and the module's
// direct-module ceiling (SPEC §2 invariant 14). Read-only, deterministic.
package faust_test

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// allowedClosure is the complete set of non-stdlib packages the pkg/faust
// production closure may contain. Shrinkage is allowed; growth is not.
var allowedClosure = []string{
	"github.com/Javi3Code/jai_faust/v2/pkg/faust",
	"github.com/Javi3Code/jai_faust/v2/internal/manifest",
	"github.com/Javi3Code/jai_faust/v2/internal/schema",
	"github.com/Javi3Code/jai_faust/v2/internal/validate",
	"gopkg.in/yaml.v3",
}

const targetPackage = "github.com/Javi3Code/jai_faust/v2/pkg/faust"

// TestFootprintCoreDependencyClosure pins the production dependency closure:
// every non-stdlib package of `go list -deps` (the test's cwd is the package
// dir, so `.` is pkg/faust itself) must be in the allowed set. Empty output,
// a missing target package or a command failure fail the guard.
func TestFootprintCoreDependencyClosure(t *testing.T) {
	out, err := exec.Command("go", "list", "-mod=readonly", "-deps",
		"-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, out)
	}
	pkgs := strings.Fields(string(out))
	if len(pkgs) == 0 {
		t.Fatal("go list -deps returned no packages: the closure guard measured nothing")
	}
	if !slices.Contains(pkgs, targetPackage) {
		t.Fatalf("go list -deps output does not contain the target package %s", targetPackage)
	}
	for _, pkg := range pkgs {
		if !slices.Contains(allowedClosure, pkg) {
			t.Errorf("pkg/faust closure grew a non-allowed dependency: %s; allowed: %v", pkg, allowedClosure)
		}
	}
}

// TestFootprintDirectModuleCeiling protects the two-direct-module ceiling of
// SPEC §2 invariant 14: the direct requires must be exactly the YAML decoder
// and the MCP SDK. `go mod edit -json` is read-only and resolves the
// enclosing module; no version or indirect pins.
func TestFootprintDirectModuleCeiling(t *testing.T) {
	out, err := exec.Command("go", "mod", "edit", "-json").Output()
	if err != nil {
		t.Fatalf("go mod edit -json failed: %v", err)
	}
	var doc struct {
		Require []struct {
			Path     string
			Indirect bool
		}
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatalf("parse go mod edit -json output: %v", err)
	}
	var direct []string
	for _, r := range doc.Require {
		if !r.Indirect {
			direct = append(direct, r.Path)
		}
	}
	want := []string{"github.com/modelcontextprotocol/go-sdk", "gopkg.in/yaml.v3"}
	slices.Sort(direct)
	if !slices.Equal(direct, want) {
		t.Errorf("direct module ceiling violated: got %v, want exactly %v", direct, want)
	}
}
