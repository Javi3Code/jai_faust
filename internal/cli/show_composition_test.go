package cli

// Composition follow-up tests (faust-composition-resolver L3(a)): the CLI
// `show` face must reflect the EFFECTIVE composed config — the same merge the
// session faces compute from (session.resolveSession) — so show and session
// agree. A manifest without composition.refs renders byte-identically to
// before (pinned), and every composition failure (cycle, depth, unreadable or
// invalid ref) fails closed as the named config_invalid, exit 2, on the show
// path — no new exit code, no new envelope shape.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// showCompNearest is the nearest manifest: it declares composition.refs and
// its own boundaries; everything else it inherits from the refs.
const showCompNearest = `version: 1
name: composed-repo
short: composed
purpose: The referring contract.
path: "."
composition:
  refs:
    - base/jai_faust.yml
    - later/jai_faust.yml
boundaries:
  deny_paths:
    - "own-secret/**"
`

// showCompBaseRef is the earlier ref: it declares commands, boundaries and
// tools.
const showCompBaseRef = `version: 1
name: base-repo
short: base
purpose: The base contract.
path: "."
commands:
  build: go build ./...
  test: go test ./...
boundaries:
  deny_commands:
    - "rm -rf /"
tools:
  allowed:
    - name: rg
      why: "fast search"
      cost: cheap
`

// showCompLaterRef is the later ref: its commands map replaces the earlier
// ref's wholesale (a member is composed as a whole from the nearest layer
// that declares it).
const showCompLaterRef = `version: 1
name: later-repo
short: later
purpose: The later contract.
path: "."
commands:
  build: make build
`

// writeShowCompFile writes content at root/rel and returns the path.
func writeShowCompFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ---- the show face reflects the composed config ----------------------------

func TestShowReflectsComposedConfig(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, showCompNearest)
	writeShowCompFile(t, repo, "base/jai_faust.yml", showCompBaseRef)
	writeShowCompFile(t, repo, "later/jai_faust.yml", showCompLaterRef)
	mp := filepath.Join(repo, "jai_faust.yml")

	// JSON face: the composed effective config populates the existing
	// effective-state fields — no new envelope shape.
	code, stdout := runCLI(t, "show", "--json", mp)
	if code != 0 {
		t.Fatalf("show --json: exit = %d, want 0\n%s", code, stdout)
	}
	var doc struct {
		OK   bool `json:"ok"`
		Data struct {
			Name     string `json:"name"`
			Commands map[string]struct {
				Cmd string `json:"cmd"`
			} `json:"commands"`
			Boundaries struct {
				DenyPaths    []string `json:"deny_paths"`
				DenyCommands []string `json:"deny_commands"`
			} `json:"boundaries"`
			Tools *struct {
				Allowed []struct {
					Name string `json:"name"`
				} `json:"allowed"`
			} `json:"tools"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if !doc.OK {
		t.Fatalf("ok = false: %s", stdout)
	}
	// The referring manifest's own members override all refs (nearest wins).
	if doc.Data.Name != "composed-repo" {
		t.Fatalf("name = %q, want composed-repo (nearest wins)", doc.Data.Name)
	}
	// Sections are composed as a whole from the nearest layer that declares
	// them: the nearest's boundaries win whole — the ref's deny_commands
	// never concatenate.
	if len(doc.Data.Boundaries.DenyPaths) != 1 || doc.Data.Boundaries.DenyPaths[0] != "own-secret/**" {
		t.Fatalf("deny_paths = %v, want [own-secret/**]", doc.Data.Boundaries.DenyPaths)
	}
	if len(doc.Data.Boundaries.DenyCommands) != 0 {
		t.Fatalf("deny_commands = %v, want empty (boundaries composed as a whole from the nearest layer)", doc.Data.Boundaries.DenyCommands)
	}
	// Later refs override earlier refs, and the commands map is replaced
	// wholesale by the nearest layer that declares it: build comes from the
	// later ref, the earlier ref's test entry does not survive.
	if len(doc.Data.Commands) != 1 {
		t.Fatalf("commands = %v, want exactly build (the later ref's commands map replaces the earlier ref's wholesale)", doc.Data.Commands)
	}
	if doc.Data.Commands["build"].Cmd != "make build" {
		t.Fatalf("commands.build = %q, want make build (later ref overrides earlier)", doc.Data.Commands["build"].Cmd)
	}
	// Sections the nearest does not declare inherit from the refs.
	if doc.Data.Tools == nil || len(doc.Data.Tools.Allowed) != 1 || doc.Data.Tools.Allowed[0].Name != "rg" {
		t.Fatalf("tools = %+v, want the base ref's rg (inherited)", doc.Data.Tools)
	}
	// The composed manifest does not carry the composition member: the refs
	// are consumed by the resolution and never render as manifest content.
	// The additive data.composition provenance face (faust-external-review-
	// consolidation T2/S2) records the resolution — fingerprint + sources —
	// and is not the member, so the pin is on the refs, not the word.
	if strings.Contains(stdout, "\"refs\"") {
		t.Fatalf("the composed manifest does not carry the composition member; show must not render it: %s", stdout)
	}

	// Text face: the same composed config.
	code, stdout = runCLI(t, "show", mp)
	if code != 0 {
		t.Fatalf("show: exit = %d, want 0\n%s", code, stdout)
	}
	for _, want := range []string{
		"composed (composed-repo)",
		"  build: make build",
		"own-secret/**",
	} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("text show must contain %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "rm -rf /") {
		t.Fatalf("text show must not render the replaced deny_commands:\n%s", stdout)
	}
}

// ---- the no-composition byte-identity pin ----------------------------------

// showNoCompManifest is the byte-identity pin fixture: a valid manifest
// without the composition section.
const showNoCompManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// showNoCompTextGolden is the exact text face of the pin fixture, captured
// before the composition wiring: a manifest without composition.refs renders
// byte-identically.
const showNoCompTextGolden = `demo (demo)
purpose: A demo repository.
path: .

commands:
  build: go build ./...
declared checks: not granted on this machine (checks/declared); ` + "`jai_faust grant --allow checks/declared`" + ` grants them
`

// showNoCompJSONGolden is the exact JSON face of the pin fixture (the
// manifest_path placeholder is substituted with the fixture's absolute path).
const showNoCompJSONGolden = `{"schema":"faust/v1","command":"show","ok":true,"data":{"manifest_path":"__MANIFEST_PATH__","version":1,"name":"demo","short":"demo","purpose":"A demo repository.","path":".","stack":[],"commands":{"build":{"cmd":"go build ./...","cwd":".","timeout_s":600,"env":{},"stdin_mode":"close","max_output_bytes":65536,"require_tools":[]}},"services":[],"boundaries":{"deny_paths":[],"deny_commands":[],"deny_paths_why":{},"deny_commands_why":{},"deny_classes":[],"class_globs":{},"protected_paths":[],"protected_paths_why":{}},"tooling":{"mcp":[],"skills":[],"subagents":[],"permissions":{"allow":[],"deny":[]},"model":null},"context":{"links":[],"docs":[]}},"warnings":["declared checks: not granted on this machine (checks/declared); ` + "`jai_faust grant --allow checks/declared`" + ` grants them"],"error":null,"meta":{"exit_code":0},"next":[]}` + "\n"

func TestShowNoCompositionRendersByteIdentical(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, showNoCompManifest)
	mp := filepath.Join(repo, "jai_faust.yml")

	code, stdout := runCLI(t, "show", mp)
	if code != 0 || stdout != showNoCompTextGolden {
		t.Fatalf("text show: exit = %d, want 0 and byte-identical output\ngot:\n%s\nwant:\n%s", code, stdout, showNoCompTextGolden)
	}

	code, stdout = runCLI(t, "show", "--json", mp)
	want := strings.Replace(showNoCompJSONGolden, "__MANIFEST_PATH__", mp, 1)
	if code != 0 || stdout != want {
		t.Fatalf("show --json: exit = %d, want 0 and byte-identical envelope\ngot:\n%s\nwant:\n%s", code, stdout, want)
	}
}

// ---- composition failures fail closed: config_invalid, exit 2 ---------------

func TestShowCompositionFailuresExit2(t *testing.T) {
	cases := []struct {
		name     string
		nearest  string
		refs     map[string]string // rel path -> content
		wantCode string            // violation code the failure must carry
		wantMsg  string            // substring the violation message must carry
	}{
		{
			name: "cycle",
			nearest: `version: 1
name: cycle-repo
short: cycle
purpose: Self-referencing composition.
path: "."
composition:
  refs:
    - jai_faust.yml
`,
			wantCode: "composition_cycle",
			wantMsg:  "already in the resolution chain",
		},
		{
			name: "unreadable ref",
			nearest: `version: 1
name: missing-repo
short: missing
purpose: Composition with a missing ref.
path: "."
composition:
  refs:
    - gone/jai_faust.yml
`,
			wantCode: "decode_error",
			wantMsg:  "cannot read",
		},
		{
			name: "invalid ref",
			nearest: `version: 1
name: invalid-repo
short: invalid
purpose: Composition with an invalid ref.
path: "."
composition:
  refs:
    - bad/jai_faust.yml
`,
			refs:     map[string]string{"bad/jai_faust.yml": "version: 1\nbogus_key: true\n"},
			wantCode: "unknown_field",
			wantMsg:  "bogus_key",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hermeticCLI(t)
			repo := envelopeFixtureRepo(t, tc.nearest)
			for rel, content := range tc.refs {
				writeShowCompFile(t, repo, rel, content)
			}
			mp := filepath.Join(repo, "jai_faust.yml")

			// JSON: the named config_invalid envelope, exit 2 — no new exit
			// code, no new error code.
			code, stdout := runCLI(t, "show", "--json", mp)
			if code != 2 {
				t.Fatalf("exit = %d, want 2 (config_invalid)\n%s", code, stdout)
			}
			var doc struct {
				OK    bool `json:"ok"`
				Error *struct {
					Code       string `json:"code"`
					Violations []struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"violations"`
				} `json:"error"`
			}
			if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
				t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
			}
			if doc.OK || doc.Error == nil || doc.Error.Code != "config_invalid" {
				t.Fatalf("envelope wrong: %s", stdout)
			}
			var found bool
			for _, v := range doc.Error.Violations {
				if v.Code == tc.wantCode && strings.Contains(v.Message, tc.wantMsg) {
					found = true
				}
			}
			if !found {
				t.Fatalf("no %s violation carrying %q: %s", tc.wantCode, tc.wantMsg, stdout)
			}

			// Text: the same named failure, exit 2.
			code, stdout = runCLI(t, "show", mp)
			if code != 2 {
				t.Fatalf("text exit = %d, want 2\n%s", code, stdout)
			}
			if !strings.Contains(stdout, tc.wantCode) {
				t.Fatalf("text output must name %q:\n%s", tc.wantCode, stdout)
			}
		})
	}
}

// TestShowCompositionDepthExits2 pins the depth bound on the show path: a
// chain beyond manifest.CompositionMaxDepth is composition_depth, exit 2.
func TestShowCompositionDepthExits2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, `version: 1
name: depth-root
short: depthroot
purpose: Depth chain root.
path: "."
composition:
  refs:
    - chain/1.yml
`)
	// chain/1..N: each link refs the next; the chain grows beyond the depth
	// limit, so the root's resolution fails with composition_depth.
	for i := 1; i <= manifest.CompositionMaxDepth; i++ {
		content := fmt.Sprintf(`version: 1
name: depth-%d
short: depth
purpose: Depth chain link %d.
path: "."
`, i, i)
		if i < manifest.CompositionMaxDepth {
			content += fmt.Sprintf("composition:\n  refs:\n    - %d.yml\n", i+1)
		}
		writeShowCompFile(t, repo, fmt.Sprintf("chain/%d.yml", i), content)
	}
	mp := filepath.Join(repo, "jai_faust.yml")

	code, stdout := runCLI(t, "show", "--json", mp)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (config_invalid)\n%s", code, stdout)
	}
	var doc struct {
		OK    bool `json:"ok"`
		Error *struct {
			Code       string `json:"code"`
			Violations []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"violations"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, stdout)
	}
	if doc.OK || doc.Error == nil || doc.Error.Code != "config_invalid" {
		t.Fatalf("envelope wrong: %s", stdout)
	}
	var found bool
	for _, v := range doc.Error.Violations {
		if v.Code == "composition_depth" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no composition_depth violation: %s", stdout)
	}

	code, stdout = runCLI(t, "show", mp)
	if code != 2 || !strings.Contains(stdout, "composition_depth") {
		t.Fatalf("text: exit = %d, want 2 naming composition_depth\n%s", code, stdout)
	}
}
