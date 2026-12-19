package validate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const baseManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
`

// fixtureRepo creates a hermetic repo directory (with .git so path checks
// pass) and writes jai_faust.yml with the given content.
func fixtureRepo(t *testing.T, manifestYaml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if manifestYaml != "" {
		if err := os.WriteFile(filepath.Join(dir, "jai_faust.yml"), []byte(manifestYaml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// hermetic isolates every test from the real machine config and home dir.
// It returns the config directory (FAUST_CONFIG_DIR target).
func hermetic(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("FAUST_CONFIG_DIR", cfg)
	return cfg
}

func codes(res *Result) []string {
	var out []string
	for _, v := range res.Violations {
		out = append(out, v.Code)
	}
	return out
}

func warnPrefixes(res *Result) []string {
	var out []string
	for _, w := range res.Warnings {
		if i := strings.Index(w, ":"); i > 0 {
			out = append(out, w[:i])
		} else {
			out = append(out, w)
		}
	}
	return out
}

func runOn(t *testing.T, dir string, strict bool) *Result {
	t.Helper()
	return Run(Options{ManifestPath: filepath.Join(dir, "jai_faust.yml"), Strict: strict})
}

func TestValidateBaseOK(t *testing.T) {
	hermetic(t)
	dir := fixtureRepo(t, baseManifest)
	res := runOn(t, dir, false)
	if res.NotFound {
		t.Fatal("unexpected NotFound")
	}
	if len(res.Violations) != 0 {
		t.Fatalf("expected no violations, got %v", res.Violations)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", res.Warnings)
	}
}

func TestValidateNotFound(t *testing.T) {
	hermetic(t)
	dir := fixtureRepo(t, "")
	res := runOn(t, dir, false)
	if !res.NotFound {
		t.Fatalf("expected NotFound, got %+v", res)
	}
}

func TestValidateSymlinkedManifest(t *testing.T) {
	hermetic(t)
	dir := fixtureRepo(t, "")
	real := filepath.Join(dir, "faust-real.yml")
	if err := os.WriteFile(real, []byte(baseManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "jai_faust.yml")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	res := runOn(t, dir, false)
	if len(codes(res)) != 1 || codes(res)[0] != "symlinked_manifest" {
		t.Fatalf("expected only symlinked_manifest, got %v", res.Violations)
	}
}

func TestValidateRuleTable(t *testing.T) {
	cases := []struct {
		name       string
		manifest   string
		config     string // optional config.yml content for the machine config dir
		setup      func(t *testing.T, repo string)
		wantCodes  []string
		wantWarns  []string
		strict     bool
	}{
		{
			name:      "unknown_field",
			manifest:  baseManifest + "bogus: 1\n",
			wantCodes: []string{"unknown_field"},
		},
		{
			name: "unsupported_version",
			manifest: `version: 2
name: demo
short: demo
purpose: A demo repository.
path: "."
`,
			wantCodes: []string{"unsupported_version"},
		},
		{
			name:      "path_missing",
			manifest:  strings.Replace(baseManifest, `path: "."`, `path: "nope"`, 1),
			wantCodes: []string{"path_missing"},
		},
		{
			name:      "path_not_dir",
			manifest:  strings.Replace(baseManifest, `path: "."`, `path: "jai_faust.yml"`, 1),
			wantCodes: []string{"path_not_dir"},
		},
		{
			name:      "path_not_repo_root",
			manifest:  strings.Replace(baseManifest, `path: "."`, `path: "sub"`, 1),
			setup:     func(t *testing.T, repo string) { os.MkdirAll(filepath.Join(repo, "sub"), 0o755) },
			wantCodes: []string{"path_not_repo_root"},
		},
		{
			name: "path_via_repo_root_ok",
			manifest: `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "${REPO_ROOT}"
`,
		},
		{
			name: "deny_path_absolute",
			manifest: baseManifest + `boundaries:
  deny_paths:
    - "/etc/passwd"
`,
			wantCodes: []string{"deny_path_absolute"},
		},
		{
			name: "deny_path_escape",
			manifest: baseManifest + `boundaries:
  deny_paths:
    - "../outside"
    - "a/../../b"
`,
			wantCodes: []string{"deny_path_escape", "deny_path_escape"},
		},
		{
			name: "deny_overflow",
			manifest: baseManifest + `tooling:
  permissions:
    allow:
      - "proc.exec:git push"
    deny:
      - "proc.exec:git push"
`,
			wantCodes: []string{"deny_overflow"},
		},
		{
			name: "service_name_dup",
			manifest: baseManifest + `services:
  - name: db
    cmd: x
    readiness:
      port: 1
  - name: db
    cmd: y
    readiness:
      port: 2
`,
			wantCodes: []string{"service_name_dup"},
		},
		{
			name: "readiness_ambiguous",
			manifest: baseManifest + `services:
  - name: db
    cmd: x
    readiness:
      port: 5432
      log:
        pattern: ready
`,
			wantCodes: []string{"readiness_ambiguous"},
		},
		{
			name: "readiness_missing",
			manifest: baseManifest + `services:
  - name: db
    cmd: x
    readiness: {}
`,
			wantCodes: []string{"readiness_missing"},
		},
		{
			name: "invalid_port",
			manifest: baseManifest + `services:
  - name: db
    cmd: x
    readiness:
      port: 70000
`,
			wantCodes: []string{"invalid_port"},
		},
		{
			name: "mcp_name_dup",
			manifest: baseManifest + `tooling:
  mcp:
    - name: db
      transport: http
      url: https://a.dev
    - name: db
      transport: http
      url: https://b.dev
`,
			wantCodes: []string{"mcp_name_dup"},
		},
		{
			name: "mcp_transport_fields",
			manifest: baseManifest + `tooling:
  mcp:
    - name: a
      transport: stdio
    - name: b
      transport: stdio
      command: npx
      url: https://b.dev
    - name: c
      transport: http
    - name: d
      transport: carrier
      url: https://d.dev
`,
			wantCodes: []string{
				"mcp_transport_fields",
				"mcp_transport_fields",
				"mcp_transport_fields",
				"mcp_transport_fields",
			},
		},
		{
			name: "containment_violation",
			manifest: baseManifest + `tooling:
  skills:
    - "../outside.md"
    - "/etc/passwd"
    - skills/missing/SKILL.md
`,
			wantCodes: []string{
				"containment_violation",
				"containment_violation",
				"containment_violation",
			},
		},
		{
			name: "containment_ok",
			manifest: baseManifest + `tooling:
  skills:
    - skills/demo/SKILL.md
`,
			setup: func(t *testing.T, repo string) {
				if err := os.MkdirAll(filepath.Join(repo, "skills", "demo"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, "skills", "demo", "SKILL.md"), []byte("# demo\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:      "env_var_not_whitelisted",
			manifest:  strings.Replace(baseManifest, `path: "."`, `path: "${AWS_SECRET_ACCESS_KEY}/repo"`, 1),
			wantCodes: []string{"env_var_invalid"},
		},
		{
			name:      "env_var_unterminated",
			manifest:  "version: 1\nname: demo\nshort: demo\npurpose: p\npath: \"${HOME\"\n",
			wantCodes: []string{"env_var_invalid"},
		},
		{
			name:      "env_var_default_form",
			manifest:  strings.Replace(baseManifest, `path: "."`, `path: "${HOME:-/tmp}"`, 1),
			wantCodes: []string{"env_var_invalid"},
		},
		{
			name:      "env_var_unset_is_warning",
			manifest:  strings.Replace(baseManifest, `path: "."`, `path: "${FAUST_TEST_UNSET}/repo"`, 1),
			config:    "env_allowed:\n  - FAUST_TEST_UNSET\n",
			wantCodes: nil,
			wantWarns: []string{"env_var_unset"},
		},
		{
			name: "missing_required_fields",
			manifest: `version: 1
path: "."
`,
			wantCodes: []string{"missing_field", "missing_field", "missing_field"},
		},
		{
			name: "invalid_name_and_short",
			manifest: `version: 1
name: "Demo Repo"
short: "way_too_long_handle"
purpose: A demo repository.
path: "."
`,
			wantCodes: []string{"invalid_name", "invalid_short"},
		},
		{
			name: "invalid_command_key",
			manifest: baseManifest + `commands:
  deploy:
    cmd: make deploy
`,
			wantCodes: []string{"invalid_command_key"},
		},
		{
			name: "invalid_stdin_mode_enum",
			manifest: baseManifest + `commands:
  test:
    cmd: go test
    stdin_mode: tty
`,
			wantCodes: []string{"invalid_enum"},
		},
		{
			name: "invalid_max_output_bytes",
			manifest: baseManifest + `commands:
  test:
    cmd: go test
    max_output_bytes: 512
`,
			wantCodes: []string{"invalid_max_output_bytes"},
		},
		{
			name:      "require_tools_missing_is_warning",
			manifest:  baseManifest + "commands:\n  test:\n    cmd: go test\n    require_tools:\n      - faust-definitely-missing-tool\n",
			wantWarns: []string{"require_tools_missing"},
		},
		{
			name:      "require_tools_missing_strict_is_error",
			manifest:  baseManifest + "commands:\n  test:\n    cmd: go test\n    require_tools:\n      - faust-definitely-missing-tool\n",
			strict:    true,
			wantCodes: []string{"require_tools_missing"},
		},
		{
			name:      "unknown_stack_token_is_warning",
			manifest:  baseManifest + "stack:\n  - go\n  - bogusstack\n",
			wantWarns: []string{"unknown_stack_token"},
		},
		{
			name:      "unknown_stack_token_strict_is_error",
			manifest:  baseManifest + "stack:\n  - go\n  - bogusstack\n",
			strict:    true,
			wantCodes: []string{"unknown_stack_token"},
		},
		{
			name:      "x_prefix_stack_token_ok",
			manifest:  baseManifest + "stack:\n  - go\n  - x-rust\n",
			wantCodes: nil,
			wantWarns: nil,
		},
		{
			name: "invalid_link_url",
			manifest: baseManifest + `context:
  links:
    - title: ftp link
      url: ftp://example.dev
`,
			wantCodes: []string{"invalid_link_url"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := hermetic(t)
			if tc.config != "" {
				if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte(tc.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			dir := fixtureRepo(t, tc.manifest)
			if tc.setup != nil {
				tc.setup(t, dir)
			}
			res := runOn(t, dir, tc.strict)
			got := codes(res)
			if len(got) != len(tc.wantCodes) {
				t.Fatalf("codes mismatch: got %v (full: %v), want %v", got, res.Violations, tc.wantCodes)
			}
			sortStrings(got)
			want := append([]string(nil), tc.wantCodes...)
			sortStrings(want)
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("codes mismatch: got %v, want %v (full: %v)", got, want, res.Violations)
				}
			}
			gotWarns := warnPrefixes(res)
			if len(gotWarns) != len(tc.wantWarns) {
				t.Fatalf("warnings mismatch: got %v, want %v", res.Warnings, tc.wantWarns)
			}
			for i := range gotWarns {
				if gotWarns[i] != tc.wantWarns[i] {
					t.Fatalf("warnings mismatch: got %v, want %v", res.Warnings, tc.wantWarns)
				}
			}
		})
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func TestValidateDeterministicOrder(t *testing.T) {
	hermetic(t)
	manifest := baseManifest + `services:
  - name: db
    cmd: x
    readiness: {}
  - name: cache
    cmd: y
    readiness: {}
tooling:
  mcp:
    - name: dup
      transport: stdio
    - name: dup
      transport: stdio
`
	dir := fixtureRepo(t, manifest)
	first := codes(runOn(t, dir, false))
	for i := 0; i < 20; i++ {
		next := codes(runOn(t, dir, false))
		if strings.Join(first, "|") != strings.Join(next, "|") {
			t.Fatalf("violation order not deterministic:\n%v\n%v", first, next)
		}
	}
}

func TestValidateConfigInvalidMachineConfig(t *testing.T) {
	home := t.TempDir()
	cfg := filepath.Join(home, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.yml"), []byte("env_allowed: [unclosed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("FAUST_CONFIG_DIR", cfg)
	dir := fixtureRepo(t, baseManifest)
	res := runOn(t, dir, false)
	if len(codes(res)) != 1 || codes(res)[0] != "config_invalid" {
		t.Fatalf("expected config_invalid for malformed machine config, got %v", res.Violations)
	}
}
