// Contract test for the public library surface (T5, S3+S4 of
// odd/tasks/faust-external-review-consolidation.md): the exported API of
// pkg/faust is a versioned contract (SPEC §15.6, additive-only inside a
// major version). This test pins the EXACT exported surface — every exported
// type alias, constant and function signature — by parsing the package's own
// non-test sources. A future internal refactor that renames, removes or
// re-signatures any exported identifier fails here instead of silently
// breaking external consumers.
//
// The golden list below IS the public contract: adding to it is an additive
// change (allowed inside a major version); removing or changing an entry is
// a breaking change and requires a new major version and a SPEC revision
// first (§15.6).
package faust_test

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
)

// goldenSurface is the pinned exported API of pkg/faust, one canonical
// declaration string per exported identifier, sorted. Keep in sync with the
// additive-only rule: entries may be added, never removed or re-signatured
// inside a major version.
var goldenSurface = []string{
	"const AgentInheritMaxDepth = manifest.AgentInheritMaxDepth",
	"const CompositionMaxDepth = manifest.CompositionMaxDepth",
	"func ComposedFingerprint(m *Manifest) (string, error)",
	"func Contract() (ContractDocument)",
	"func ContractGeneration() (string)",
	"func EncodeManifest(m *Manifest) ([]byte, error)",
	"func ExitCodes() ([]ExitCode)",
	"func ParseManifest(data []byte) (*Manifest, []Issue)",
	"func ResolveAgentSpecs(agents []AgentDecl) ([]AgentDecl, []Issue)",
	"func ResolveComposition(m *Manifest, manifestPath string) (*Manifest, []Issue)",
	"func ResolveCompositionWithProvenance(m *Manifest, manifestPath string) (*Manifest, *CompositionProvenance, []Issue)",
	"func Validate(opts ValidateOptions) (*ValidationResult)",
	"type AgentDecl = manifest.AgentDecl",
	"type AgentProfile = manifest.AgentProfile",
	"type CompositionProvenance = manifest.CompositionProvenance",
	"type CompositionSource = manifest.CompositionSource",
	"type ContractDocument = schema.Document",
	"type ExitCode = schema.ExitCode",
	"type Issue = manifest.Issue",
	"type Manifest = manifest.Manifest",
	"type ValidateOptions = validate.Options",
	"type ValidationResult = validate.Result",
}

// TestExportedSurfaceIsPinned parses every non-test source file of this
// package and compares the collected exported declarations against
// goldenSurface. It fails on any addition, removal, rename or signature
// change of the public surface.
func TestExportedSurfaceIsPinned(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("cannot read the package directory: %v", err)
	}
	var got []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("cannot parse %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil || !d.Name.IsExported() {
					continue
				}
				got = append(got, formatFunc(fset, d))
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if !s.Name.IsExported() {
							continue
						}
						if s.Assign != token.NoPos {
							got = append(got, "type "+s.Name.Name+" = "+exprString(fset, s.Type))
						} else {
							got = append(got, "type "+s.Name.Name+" "+exprString(fset, s.Type))
						}
					case *ast.ValueSpec:
						if d.Tok != token.CONST {
							continue
						}
						for i, n := range s.Names {
							if !n.IsExported() {
								continue
							}
							got = append(got, "const "+n.Name+" = "+exprString(fset, s.Values[i]))
						}
					}
				}
			}
		}
	}
	sort.Strings(got)
	want := append([]string(nil), goldenSurface...)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the exported API surface changed; the public contract (SPEC §15.6, additive-only) is broken.\nwant:\n%s\ngot:\n%s",
			strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// formatFunc renders a function declaration as its canonical contract string:
// "func Name(params) (results)" (the results paren always present when the
// function returns anything).
func formatFunc(fset *token.FileSet, d *ast.FuncDecl) string {
	var b strings.Builder
	b.WriteString("func ")
	b.WriteString(d.Name.Name)
	b.WriteString("(")
	b.WriteString(fieldListString(fset, d.Type.Params))
	b.WriteString(")")
	if d.Type.Results != nil && len(d.Type.Results.List) > 0 {
		b.WriteString(" (")
		b.WriteString(fieldListString(fset, d.Type.Results))
		b.WriteString(")")
	}
	return b.String()
}

func fieldListString(fset *token.FileSet, fl *ast.FieldList) string {
	if fl == nil {
		return ""
	}
	parts := make([]string, 0, len(fl.List))
	for _, f := range fl.List {
		var b strings.Builder
		if len(f.Names) > 0 {
			names := make([]string, 0, len(f.Names))
			for _, n := range f.Names {
				names = append(names, n.Name)
			}
			b.WriteString(strings.Join(names, ", "))
			b.WriteString(" ")
		}
		b.WriteString(exprString(fset, f.Type))
		parts = append(parts, b.String())
	}
	return strings.Join(parts, ", ")
}

func exprString(fset *token.FileSet, expr ast.Expr) string {
	var b strings.Builder
	if err := printer.Fprint(&b, fset, expr); err != nil {
		panic(err)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// TestPackageDirHasNoStraySources guards the contract test itself: it only
// inspects non-test .go files of the package directory, so a stray source
// file would silently join the surface check. This pins that the package is
// exactly doc.go + faust.go (the facade) plus this test.
func TestPackageDirHasNoStraySources(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("cannot read the package directory: %v", err)
	}
	var sources []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		sources = append(sources, name)
	}
	sort.Strings(sources)
	want := []string{"doc.go", "faust.go"}
	if strings.Join(sources, ",") != strings.Join(want, ",") {
		t.Fatalf("package sources = %v, want %v: the surface contract test only pins these files", sources, want)
	}
}
