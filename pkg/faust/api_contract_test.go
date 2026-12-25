// Contract test for the public library surface (T5, S3+S4 of the
// faust-external-review-consolidation work, extended by S3 of the
// v2-lts-closure work; context: SPEC.md §9 and the CHANGELOG.md
// v1.9.0/v2.0.0 entries): the exported API of pkg/faust is a versioned
// contract (SPEC §9, additive-only inside a major version). This test pins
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
// revision first (§9).
package faust_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path"
	"path/filepath"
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
	"func ResolveCompositionProfiles(m *Manifest, manifestPath string, profiles []string) (*Manifest, []Issue)",
	"func ResolveCompositionProfilesWithEncoding(m *Manifest, manifestPath string, profiles []string) (*Manifest, []byte, *CompositionProvenance, []Issue)",
	"func ResolveCompositionProfilesWithProvenance(m *Manifest, manifestPath string, profiles []string) (*Manifest, *CompositionProvenance, []Issue)",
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
	fset, files := parsePackageSources(t, ".")
	var got []string
	for _, f := range files {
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
		t.Errorf("the exported API surface changed; the public contract (SPEC §9, additive-only) is broken.\nwant:\n%s\ngot:\n%s",
			strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// parsePackageSources parses every non-test .go file of dir (skipping
// directories and _test.go files) and returns the parsed files with the
// FileSet they were parsed into. The surface pin, the alias cross-check and
// the core-package walks all derive their source set from this one walk, so
// the skip rules and the file naming live in a single place and the tests
// cannot drift apart (v2-lts-followups S2).
func parsePackageSources(t *testing.T, dir string) (*token.FileSet, []*ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("cannot read package directory %s: %v", dir, err)
	}
	var files []*ast.File
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, dir+"/"+name, nil, 0)
		if err != nil {
			t.Fatalf("cannot parse %s/%s: %v", dir, name, err)
		}
		files = append(files, f)
	}
	return fset, files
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

// buildAliasRewrites builds the rewrite table from the pinned types, keyed
// by their core-qualified name (<qualifier>.<TypeName>, the qualifier
// derived from each core package's own package clause). It returns the
// table and the duplicate qualified names it found (sorted): a duplicate
// means two pinned types claim the same qualified name and the table cannot
// represent them — the caller fails loudly instead of letting the
// normalized spelling depend on the order of pinnedTypes (v2-lts-followups
// S3). Pure (no *testing.T) so the duplicate-key contract is testable on
// its own.
func buildAliasRewrites(pinned []pinnedType, qualifierOf func(pkgDir string) string) (map[string]aliasRewrite, []string) {
	rewrites := make(map[string]aliasRewrite, len(pinned))
	var dups []string
	for _, pt := range pinned {
		qualified := qualifierOf(pt.pkgDir) + "." + pt.typeName
		if _, dup := rewrites[qualified]; dup {
			dups = append(dups, qualified)
			continue
		}
		rewrites[qualified] = aliasRewrite{
			re:    regexp.MustCompile(`\b` + regexp.QuoteMeta(qualified) + `\b`),
			alias: pt.alias,
		}
	}
	sort.Strings(dups)
	return rewrites, dups
}

// aliasRewrites builds the rewrite table from pinnedTypes: the public alias
// spelling of every core type the facade serves. goldenTypeSurface pins the
// PUBLIC surface, so collected type strings are normalized through this
// table instead of depending on how each core package happens to spell its
// own field types (import-qualified names like *manifest.Manifest leaking
// into the pin). The table is keyed by qualified name and fails the test
// when two pinned types claim the same key (v2-lts-followups S3).
func aliasRewrites(t *testing.T) map[string]aliasRewrite {
	t.Helper()
	rewrites, dups := buildAliasRewrites(pinnedTypes, func(pkgDir string) string {
		return coreQualifier(t, pkgDir)
	})
	if len(dups) != 0 {
		t.Fatalf("pinnedTypes maps two core types to the same qualified name(s) %v: the rewrite table is keyed by qualified name and cannot tell them apart", dups)
	}
	return rewrites
}

// normalizeTypeSpelling rewrites every core-qualified type reference in s to
// its public alias spelling. Only exact qualified names in the rewrite table
// are touched; anything else (including an unknown qualifier) is left
// verbatim, so a real type change still fails the pin loudly. The table is
// keyed by qualified name and its \b-anchored patterns are mutually
// exclusive (a qualified name is a package identifier, a dot and a type
// identifier, so no key can match inside another key's match), so the
// result does not depend on map iteration order.
func normalizeTypeSpelling(s string, rewrites map[string]aliasRewrite) string {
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
// (SPEC §9).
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
	rewrites := aliasRewrites(t)
	var got []string
	for _, pt := range pinnedTypes {
		fset, files := parsePackageSources(t, pt.pkgDir)
		for _, f := range files {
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
		t.Errorf("the exported type surface changed (fields/methods of the types behind the pkg/faust aliases); the public contract (SPEC §9, additive-only) is broken.\nwant:\n%s\ngot:\n%s",
			strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}

// parsePackageSources walks the package's non-test sources — the same source
// set TestExportedSurfaceIsPinned pins — and returns the exported type
// aliases they declare, keyed by alias name with the qualified target as
// value ("manifest.Manifest"). TestPinnedTypesMatchGoldenAliases derives its
// alias set from this one walk instead of re-implementing the ReadDir/skip/
// ParseFile walk, so a future change to the skip rules or to the
// alias-detection predicate (s.Assign == token.NoPos, IsExported) cannot
// make the cross-check drift away from the pin it protects (v2-lts-followups
// S2).
func sourceAliasMap(t *testing.T) map[string]string {
	t.Helper()
	fset, files := parsePackageSources(t, ".")
	aliases := map[string]string{}
	for _, f := range files {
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
				aliases[s.Name.Name] = exprString(fset, s.Type)
			}
		}
	}
	return aliases
}

// coreQualifier returns the import qualifier of the core package rooted at
// dir, derived from the package clause of its parsed sources (v2-lts-
// followups S5): the rewrite table and the alias cross-check key core types
// by <qualifier>.<TypeName>, and the qualifier must be the package's own
// name. Equating it with the directory's base name would report a false
// mismatch — and silently stop normalizing — the moment a core package's
// directory base name stops matching its package qualifier.
func coreQualifier(t *testing.T, dir string) string {
	t.Helper()
	_, files := parsePackageSources(t, dir)
	if len(files) == 0 {
		t.Fatalf("core package dir %s declares no non-test Go source", dir)
	}
	return files[0].Name.Name
}

// aliasDivergences reports the divergences between two alias maps (alias ->
// qualified target) as sorted messages: for every alias, missing on the
// other side, or pinned differently. Sorting the messages makes repeated
// runs of a failing pin produce identical, diff-able diagnostics instead of
// map-iteration-order noise (v2-lts-followups S7).
func aliasDivergences(a, b map[string]string, aName, bName string) []string {
	var msgs []string
	for alias, av := range a {
		bv, ok := b[alias]
		if !ok {
			msgs = append(msgs, fmt.Sprintf("%s declares alias %s = %s but %s does not pin it", aName, alias, av, bName))
			continue
		}
		if bv != av {
			msgs = append(msgs, fmt.Sprintf("%s pins alias %s = %s but %s declares %s = %s", bName, alias, bv, aName, alias, av))
		}
	}
	for alias := range b {
		if _, ok := a[alias]; !ok {
			msgs = append(msgs, fmt.Sprintf("%s pins alias %s but %s no longer declares it", bName, alias, aName))
		}
	}
	sort.Strings(msgs)
	return msgs
}

// TestPinnedTypesMatchGoldenAliases cross-checks the alias lists this file
// maintains by hand: the "type X = core.Y" entries of goldenSurface and the
// pinnedTypes slice. It derives the alias set from the parsed pkg/faust
// sources (sourceAliasMap, the same walk the surface pin uses) and asserts
// that both lists cover exactly that set — each pinnedTypes entry pointing
// at the core type the alias actually names, keyed by the qualifier derived
// from the core package's own package clause (v2-lts-followups S5) — so a
// new alias added to faust.go and forgotten in either list fails here
// instead of silently leaving a hole. Every divergence is reported as a
// sorted message, so repeated runs of a failing pin produce identical,
// diff-able diagnostics (v2-lts-followups S7).
func TestPinnedTypesMatchGoldenAliases(t *testing.T) {
	// The alias set derived from the parsed package sources: alias -> the
	// core-qualified target ("manifest.Manifest").
	sourceAliases := sourceAliasMap(t)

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
	for _, msg := range aliasDivergences(sourceAliases, goldenAliases, "faust.go", "goldenSurface") {
		t.Error(msg)
	}

	// pinnedTypes must cover exactly the source alias set, each entry
	// pointing at the core type the alias actually names. The type surface
	// contract covers the full public surface, aliases included: a new alias
	// added to faust.go and forgotten in pinnedTypes fails here. The
	// qualifier is derived from the core package's package clause, not from
	// the directory base name (v2-lts-followups S5).
	pinned := map[string]pinnedType{}
	for _, pt := range pinnedTypes {
		if _, dup := pinned[pt.alias]; dup {
			t.Errorf("pinnedTypes lists alias %s more than once", pt.alias)
		}
		pinned[pt.alias] = pt
	}
	pinnedTargets := make(map[string]string, len(pinned))
	for alias, pt := range pinned {
		pinnedTargets[alias] = coreQualifier(t, pt.pkgDir) + "." + pt.typeName
	}
	for _, msg := range aliasDivergences(sourceAliases, pinnedTargets, "faust.go", "pinnedTypes") {
		t.Error(msg)
	}
}

// TestCoreQualifierDerivesFromPackageClause pins the v2-lts-followups S5
// fix: the qualifier the rewrite table and the alias cross-check key core
// types by comes from the package's own package clause, not from the
// directory's base name. The fixture directory's base name is a temp-dir
// number, so a base-name-based implementation would report it instead of
// "manifest".
func TestCoreQualifierDerivesFromPackageClause(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "doc.go"), []byte("package manifest\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := coreQualifier(t, dir); got != "manifest" {
		t.Errorf("coreQualifier(%s) = %q, want %q (the package clause name, not the directory base name %q)", dir, got, "manifest", filepath.Base(dir))
	}
}

// TestAliasRewriteTableRejectsDuplicateQualifiedNames pins the
// v2-lts-followups S3 fix: the rewrite table is keyed by qualified name,
// and two pinned types claiming the same qualified name are reported as
// duplicates instead of silently making the normalized spelling depend on
// the order of pinnedTypes.
func TestAliasRewriteTableRejectsDuplicateQualifiedNames(t *testing.T) {
	pinned := []pinnedType{
		{"Manifest", "../../internal/manifest", "Manifest"},
		{"ManifestDup", "../../internal/manifest", "Manifest"},
		{"ExitCode", "../../internal/schema", "ExitCode"},
	}
	qualifierOf := func(pkgDir string) string { return path.Base(pkgDir) }
	table, dups := buildAliasRewrites(pinned, qualifierOf)
	if len(dups) != 1 || dups[0] != "manifest.Manifest" {
		t.Errorf("duplicate qualified names = %v, want exactly [manifest.Manifest]", dups)
	}
	if len(table) != 2 {
		t.Errorf("table size = %d, want 2 (manifest.Manifest and schema.ExitCode)", len(table))
	}
	if r, ok := table["manifest.Manifest"]; !ok || r.alias != "Manifest" {
		t.Errorf("table[manifest.Manifest] = %+v, want the first entry's alias", r)
	}
}

// TestNormalizeTypeSpellingUsesAliasTable pins the normalization contract:
// exact qualified names in the table are rewritten to their public alias,
// anything else (unknown qualifiers, word-boundary extensions) is left
// verbatim, and the result does not depend on map iteration order.
func TestNormalizeTypeSpellingUsesAliasTable(t *testing.T) {
	table, dups := buildAliasRewrites([]pinnedType{
		{"Manifest", "../../internal/manifest", "Manifest"},
		{"ExitCode", "../../internal/schema", "ExitCode"},
	}, func(pkgDir string) string { return path.Base(pkgDir) })
	if len(dups) != 0 {
		t.Fatalf("unexpected duplicate qualified names: %v", dups)
	}
	in := "field Manifest.ACP *manifest.ACP, []schema.ExitCode, manifest.Manifest and manifest.ManifestX"
	want := "field Manifest.ACP *manifest.ACP, []ExitCode, Manifest and manifest.ManifestX"
	for i := 0; i < 20; i++ {
		if got := normalizeTypeSpelling(in, table); got != want {
			t.Fatalf("normalizeTypeSpelling = %q, want %q (iteration %d)", got, want, i)
		}
	}
}

// TestAliasDivergencesAreSortedAndComplete pins the v2-lts-followups S7
// fix: the divergence diagnostics are sorted and complete, so repeated runs
// of a failing pin produce identical, diff-able messages instead of
// map-iteration-order noise.
func TestAliasDivergencesAreSortedAndComplete(t *testing.T) {
	source := map[string]string{"b": "pkg.B", "a": "pkg.A", "c": "pkg.C"}
	pinned := map[string]string{"a": "pkg.A", "c": "pkg.WRONG", "d": "pkg.D"}
	got := aliasDivergences(source, pinned, "faust.go", "goldenSurface")
	want := []string{
		"faust.go declares alias b = pkg.B but goldenSurface does not pin it",
		"goldenSurface pins alias c = pkg.WRONG but faust.go declares c = pkg.C",
		"goldenSurface pins alias d but faust.go no longer declares it",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("aliasDivergences =\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Identical maps diverge in neither direction.
	if msgs := aliasDivergences(source, source, "faust.go", "goldenSurface"); len(msgs) != 0 {
		t.Errorf("identical maps produced divergences: %v", msgs)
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
