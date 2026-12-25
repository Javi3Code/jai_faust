// Contract test for the public library surface (T5, S3+S4 of the
// faust-external-review-consolidation work, extended by S3 of the
// v2-lts-closure work; context: docs/ai/SPEC.md §15.6 and the CHANGELOG.md
// v1.9.0/v2.0.0 entries): the exported API of pkg/faust is a versioned
// contract (SPEC §15.6, additive-only inside a major version). This test pins
// the EXACT exported surface — every exported type alias, constant and
// function signature — by parsing the package's own non-test sources, and
// (v2-lts-closure S3) the exported field sets and exported methods of the
// core types behind every public type alias: the aliases preserve identity,
// so a field or method added, removed or re-typed on a core type changes the
// surface external consumers see. A future internal refactor that renames,
// removes or re-signatures any exported identifier fails here instead of
// silently breaking external consumers.
//
// The golden lists below ARE the public contract: adding to them is an
// additive change (allowed inside a major version); removing or changing an
// entry is a breaking change and requires a new major version and a SPEC
// revision first (§15.6).
package faust_test

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"regexp"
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
	"func ResolveProfiles(m *Manifest, profiles []string) (*Manifest, []Issue)",
	"func ResolveProfilesWithProvenance(m *Manifest, profiles []string) (*Manifest, *CompositionProvenance, []Issue)",
	"func Validate(opts ValidateOptions) (*ValidationResult)",
	"type AgentDecl = manifest.AgentDecl",
	"type AgentProfile = manifest.AgentProfile",
	"type CompositionProvenance = manifest.CompositionProvenance",
	"type CompositionSource = manifest.CompositionSource",
	"type ContractDocument = schema.Document",
	"type ExitCode = schema.ExitCode",
	"type Issue = manifest.Issue",
	"type Manifest = manifest.Manifest",
	"type ProfileSource = manifest.ProfileSource",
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

// pinnedType pairs one exported type alias of pkg/faust with the core type
// behind it. The alias preserves identity (the facade's types ARE the core
// types), so pinning the core type's exported fields and methods pins the
// public surface external consumers see through the alias.
type pinnedType struct {
	alias    string // the pkg/faust alias name (the public contract name)
	pkgDir   string // the core package directory, relative to pkg/faust
	typeName string // the core type name behind the alias
}

// pinnedTypes lists every exported type alias of pkg/faust and the core type
// behind it. Adding an alias to faust.go requires adding it here: the type
// surface contract covers the full public surface, aliases included.
// TestPinnedTypesMatchGoldenAliases enforces that cross-check against the
// alias entries goldenSurface pins and the parsed package sources, so a new
// alias forgotten in either list fails the test.
var pinnedTypes = []pinnedType{
	{"AgentDecl", "../../internal/manifest", "AgentDecl"},
	{"AgentProfile", "../../internal/manifest", "AgentProfile"},
	{"CompositionProvenance", "../../internal/manifest", "CompositionProvenance"},
	{"CompositionSource", "../../internal/manifest", "CompositionSource"},
	{"ContractDocument", "../../internal/schema", "Document"},
	{"ExitCode", "../../internal/schema", "ExitCode"},
	{"Issue", "../../internal/manifest", "Issue"},
	{"Manifest", "../../internal/manifest", "Manifest"},
	{"ProfileSource", "../../internal/manifest", "ProfileSource"},
	{"ValidateOptions", "../../internal/validate", "Options"},
	{"ValidationResult", "../../internal/validate", "Result"},
}

// aliasRewrite rewrites one core-qualified type spelling to its pkg/faust
// alias (e.g. "manifest.Manifest" -> "Manifest").
type aliasRewrite struct {
	re    *regexp.Regexp
	alias string
}

// aliasRewrites builds the rewrite table from pinnedTypes: the public alias
// spelling of every core type the facade serves. goldenTypeSurface pins the
// PUBLIC surface, so collected type strings are normalized through this table
// instead of depending on how each core package happens to spell its own
// field types (import-qualified names like *manifest.Manifest leaking into
// the pin).
func aliasRewrites() []aliasRewrite {
	rewrites := make([]aliasRewrite, 0, len(pinnedTypes))
	for _, pt := range pinnedTypes {
		qualified := path.Base(pt.pkgDir) + "." + pt.typeName
		rewrites = append(rewrites, aliasRewrite{
			re:    regexp.MustCompile(`\b` + regexp.QuoteMeta(qualified) + `\b`),
			alias: pt.alias,
		})
	}
	return rewrites
}

// normalizeTypeSpelling rewrites every core-qualified type reference in s to
// its public alias spelling. Only exact qualified names in the rewrite table
// are touched; anything else (including an unknown qualifier) is left
// verbatim, so a real type change still fails the pin loudly.
func normalizeTypeSpelling(s string, rewrites []aliasRewrite) string {
	for _, r := range rewrites {
		s = r.re.ReplaceAllString(s, r.alias)
	}
	return s
}

// goldenTypeSurface pins the exported field sets and exported methods of the
// core types behind the pkg/faust aliases, one canonical entry per field or
// method, sorted. Field entries read "field <Alias>.<Name> <type>"; method
// entries read "method <Alias>.<Name>(params) (results)". Type strings are
// written in the PUBLIC alias spelling: collected type strings are
// normalized through the pinnedTypes alias table (normalizeTypeSpelling), so
// the pin tracks the public surface instead of how each core package happens
// to spell its own field types. Like goldenSurface, entries may be added
// (additive) but never removed or re-typed inside a major version
// (SPEC §15.6).
var goldenTypeSurface = []string{
	"field AgentDecl.Capabilities []string",
	"field AgentDecl.Cmd string",
	"field AgentDecl.Constraints *AgentProfile",
	"field AgentDecl.Cwd string",
	"field AgentDecl.Description string",
	"field AgentDecl.Env map[string]string",
	"field AgentDecl.ID string",
	"field AgentDecl.Inherits string",
	"field AgentDecl.Name string",
	"field AgentDecl.References []string",
	"field AgentDecl.Version string",
	"field AgentDecl.Why string",
	"field AgentDecl.When string",
	"field AgentProfile.DenyClasses []string",
	"field AgentProfile.DenyCommands []string",
	"field AgentProfile.DenyPaths []string",
	"field AgentProfile.Why string",
	"field CompositionProvenance.Fingerprint string",
	"field CompositionProvenance.Profiles []ProfileSource",
	"field CompositionProvenance.Sources []CompositionSource",
	"field CompositionSource.Members []string",
	"field CompositionSource.Path string",
	"field CompositionSource.Ref string",
	"field CompositionSource.Role string",
	"field ContractDocument.Commands []Command",
	"field ContractDocument.ContractGeneration string",
	"field ContractDocument.ErrorCodes ErrorCodes",
	"field ContractDocument.ExitCodes []ExitCode",
	"field ContractDocument.GlobalFlags []GlobalFlag",
	"field ContractDocument.ManifestSchema map[string]any",
	"field ContractDocument.ManifestVersion int",
	"field ContractDocument.ReceiptSchema map[string]any",
	"field ExitCode.Code int",
	"field ExitCode.Meaning string",
	"field ExitCode.Name string",
	"field Issue.Boundary string",
	"field Issue.Code string",
	"field Issue.Field string",
	"field Issue.Input string",
	"field Issue.Message string",
	"field Issue.Pattern string",
	"field Issue.Reason string",
	"field Issue.Rule string",
	"field Manifest.ACP *ACP",
	"field Manifest.AgentProfile *AgentProfile",
	"field Manifest.Audit *Audit",
	"field Manifest.Boundaries *Boundaries",
	"field Manifest.Budgets *Budgets",
	"field Manifest.Commands map[string]*Command",
	"field Manifest.Composition *Composition",
	"field Manifest.Context *Context",
	"field Manifest.Guard *Guard",
	"field Manifest.Handoff *Handoff",
	"field Manifest.Harness []HarnessStage",
	"field Manifest.Hooks *Hooks",
	"field Manifest.Jobs []Job",
	"field Manifest.Memory *Memory",
	"field Manifest.Name string",
	"field Manifest.Path string",
	"field Manifest.Prompts []Prompt",
	"field Manifest.Procedures []Procedure",
	"field Manifest.Profiles []Profile",
	"field Manifest.Purpose string",
	"field Manifest.RegistrySignature string",
	"field Manifest.Services []Service",
	"field Manifest.Setup *Setup",
	"field Manifest.Short string",
	"field Manifest.Stack []string",
	"field Manifest.Tooling *Tooling",
	"field Manifest.Tools *Tools",
	"field Manifest.Version int",
	"field Manifest.Verification *Verification",
	"field ProfileSource.Inherits []string",
	"field ProfileSource.Members []string",
	"field ProfileSource.Name string",
	"field ValidationResult.Manifest *Manifest",
	"field ValidationResult.ManifestPath string",
	"field ValidationResult.NotFound bool",
	"field ValidationResult.Violations []Issue",
	"field ValidationResult.Warnings []string",
	"field ValidateOptions.ConfigPath string",
	"field ValidateOptions.ManifestPath string",
	"field ValidateOptions.Strict bool",
	"method Manifest.MarshalYAML() (any, error)",
}

// TestPublicTypeSurfaceIsPinned parses the core packages behind every public
// type alias of pkg/faust and compares the collected exported fields and
// exported methods of the aliased types against goldenTypeSurface. It fails
// on any addition, removal, rename or type change of a field or method on
// the types the facade serves — the full public surface, aliases included
// (v2-lts-closure S3).
func TestPublicTypeSurfaceIsPinned(t *testing.T) {
	fset := token.NewFileSet()
	rewrites := aliasRewrites()
	var got []string
	for _, pt := range pinnedTypes {
		entries, err := os.ReadDir(pt.pkgDir)
		if err != nil {
			t.Fatalf("cannot read core package dir %s: %v", pt.pkgDir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, pt.pkgDir+"/"+name, nil, 0)
			if err != nil {
				t.Fatalf("cannot parse %s/%s: %v", pt.pkgDir, name, err)
			}
			for _, decl := range f.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if d.Recv == nil || len(d.Recv.List) != 1 || !d.Name.IsExported() {
						continue
					}
					if receiverTypeName(d.Recv.List[0].Type) != pt.typeName {
						continue
					}
					got = append(got, "method "+pt.alias+"."+normalizeTypeSpelling(methodSig(fset, d), rewrites))
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						s, ok := spec.(*ast.TypeSpec)
						if !ok || s.Name.Name != pt.typeName {
							continue
						}
						st, ok := s.Type.(*ast.StructType)
						if !ok {
							continue
						}
						for _, field := range st.Fields.List {
							for _, n := range field.Names {
								if !n.IsExported() {
									continue
								}
								got = append(got, "field "+pt.alias+"."+n.Name+" "+normalizeTypeSpelling(exprString(fset, field.Type), rewrites))
							}
						}
					}
				}
			}
		}
	}
	sort.Strings(got)
	want := append([]string(nil), goldenTypeSurface...)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the exported type surface changed (fields/methods of the types behind the pkg/faust aliases); the public contract (SPEC §15.6, additive-only) is broken.\nwant:\n%s\ngot:\n%s",
			strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// TestPinnedTypesMatchGoldenAliases cross-checks the alias lists this file
// maintains by hand: the "type X = core.Y" entries of goldenSurface and the
// pinnedTypes slice. It derives the alias set from the parsed pkg/faust
// sources and asserts that both lists cover exactly that set — each
// pinnedTypes entry pointing at the core type the alias actually names — so
// a new alias added to faust.go and forgotten in either list fails here
// instead of silently leaving a hole (v2-lts-followups S7).
func TestPinnedTypesMatchGoldenAliases(t *testing.T) {
	// The alias set derived from the parsed package sources: alias -> the
	// core-qualified target ("manifest.Manifest").
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("cannot read the package directory: %v", err)
	}
	sourceAliases := map[string]string{}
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
			d, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range d.Specs {
				s, ok := spec.(*ast.TypeSpec)
				if !ok || s.Assign == token.NoPos || !s.Name.IsExported() {
					continue
				}
				sourceAliases[s.Name.Name] = exprString(fset, s.Type)
			}
		}
	}

	// The alias set pinned by goldenSurface's "type X = core.Y" entries.
	goldenAliases := map[string]string{}
	for _, entry := range goldenSurface {
		rest, ok := strings.CutPrefix(entry, "type ")
		if !ok {
			continue
		}
		alias, target, ok := strings.Cut(rest, " = ")
		if !ok {
			t.Fatalf("goldenSurface entry %q is not a canonical alias entry", entry)
		}
		goldenAliases[alias] = target
	}

	// goldenSurface must cover exactly the source alias set.
	for alias, target := range sourceAliases {
		got, ok := goldenAliases[alias]
		if !ok {
			t.Errorf("faust.go declares alias %s = %s but goldenSurface does not pin it", alias, target)
			continue
		}
		if got != target {
			t.Errorf("goldenSurface pins %s = %s but faust.go declares %s = %s", alias, got, alias, target)
		}
	}
	for alias := range goldenAliases {
		if _, ok := sourceAliases[alias]; !ok {
			t.Errorf("goldenSurface pins alias %s but the package sources no longer declare it", alias)
		}
	}

	// pinnedTypes must cover exactly the source alias set, each entry
	// pointing at the core type the alias actually names.
	pinned := map[string]pinnedType{}
	for _, pt := range pinnedTypes {
		if _, dup := pinned[pt.alias]; dup {
			t.Errorf("pinnedTypes lists alias %s more than once", pt.alias)
		}
		pinned[pt.alias] = pt
	}
	for alias, target := range sourceAliases {
		pt, ok := pinned[alias]
		if !ok {
			t.Errorf("faust.go declares alias %s = %s but pinnedTypes does not list it: the type surface contract covers the full public surface, aliases included", alias, target)
			continue
		}
		if want := path.Base(pt.pkgDir) + "." + pt.typeName; want != target {
			t.Errorf("pinnedTypes entry for %s points at %s, but faust.go aliases %s = %s", alias, want, alias, target)
		}
	}
	for alias := range pinned {
		if _, ok := sourceAliases[alias]; !ok {
			t.Errorf("pinnedTypes lists alias %s but the package sources no longer declare it", alias)
		}
	}
}

// receiverTypeName renders the base type name of a method receiver
// expression (stripping the pointer star).
func receiverTypeName(expr ast.Expr) string {
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// methodSig renders a method declaration as its canonical contract string:
// "Name(params) (results)" (the results paren always present when the method
// returns anything), without the receiver.
func methodSig(fset *token.FileSet, d *ast.FuncDecl) string {
	var b strings.Builder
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
