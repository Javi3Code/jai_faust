package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fullManifest = `
version: 1
name: acme-api
short: acme
purpose: Go HTTP API for the Acme billing product.
path: "."
stack:
  - go
  - postgres
commands:
  build: go build ./...
  test:
    cmd: go test ./... -race
    timeout_s: 900
    env:
      ACME_ENV: local
    stdin_mode: close
    max_output_bytes: 65536
    require_tools:
      - golangci-lint
services:
  - name: db
    cmd: docker compose up postgres
    readiness:
      port: 5432
    stop:
      signal: SIGTERM
      timeout_s: 20
boundaries:
  deny_paths:
    - "secrets/**"
  deny_commands:
    - "git push --force"
tooling:
  mcp:
    - name: postgres
      transport: stdio
      command: npx
      args: ["-y", "server", "${REPO_ROOT}"]
      env_allow: [PGHOST]
  skills:
    - skills/demo/SKILL.md
context:
  links:
    - title: Runbook
      url: https://wiki.internal.acme.dev/runbooks/acme-api
`

func TestParseFullManifestNoIssues(t *testing.T) {
	m, issues := Parse([]byte(fullManifest))
	if len(issues) != 0 {
		t.Fatalf("expected no issues, got %v", issues)
	}
	if m.Version != 1 || m.Name != "acme-api" || m.Short != "acme" {
		t.Fatalf("unexpected scalar fields: %+v", m)
	}
	build := m.Commands["build"]
	if build == nil || build.Shorthand != "go build ./..." || build.Cmd != "" {
		t.Fatalf("string shorthand not decoded: %+v", build)
	}
	test := m.Commands["test"]
	if test == nil || test.Cmd != "go test ./... -race" || test.Shorthand != "" {
		t.Fatalf("object command not decoded: %+v", test)
	}
	if test.TimeoutS == nil || *test.TimeoutS != 900 {
		t.Fatalf("timeout_s not decoded: %+v", test)
	}
	if test.Env["ACME_ENV"] != "local" || test.StdinMode != "close" {
		t.Fatalf("env/stdin_mode not decoded: %+v", test)
	}
	if len(m.Services) != 1 || m.Services[0].Readiness.Port == nil || *m.Services[0].Readiness.Port != 5432 {
		t.Fatalf("services not decoded: %+v", m.Services)
	}
	if len(m.Tooling.MCP) != 1 || m.Tooling.MCP[0].Args[1] != "server" {
		t.Fatalf("tooling not decoded: %+v", m.Tooling)
	}
}

func TestParseUnknownFieldsEveryLevel(t *testing.T) {
	src := `
version: 1
bogus_top: 1
name: demo
short: demo
purpose: p
path: "."
bogus_nested: 2
commands:
  test:
    cmd: go test
    bogus_cmd_field: 1
services:
  - name: db
    cmd: x
    readiness:
      port: 1
    bogus_service_field: 3
`
	_, issues := Parse([]byte(src))
	var unknown []Issue
	for _, iss := range issues {
		if iss.Code == "unknown_field" {
			unknown = append(unknown, iss)
		}
	}
	// yaml.v3 accumulates strict-decode errors: every unknown key must be
	// reported, not just the first.
	if len(unknown) < 4 {
		t.Fatalf("expected >=4 unknown_field issues, got %d: %v", len(unknown), issues)
	}
	joined := ""
	for _, iss := range unknown {
		joined += iss.Message
	}
	for _, want := range []string{"bogus_top", "bogus_nested", "bogus_cmd_field", "bogus_service_field"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("unknown field %q not reported: %v", want, unknown)
		}
	}
}

func TestParseVersionEnforcement(t *testing.T) {
	base := "name: demo\nshort: demo\npurpose: p\npath: \".\"\n"
	cases := []struct {
		name string
		src  string
	}{
		{"version_two", "version: 2\n" + base},
		{"version_zero", "version: 0\n" + base},
		{"version_missing", base},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, issues := Parse([]byte(tc.src))
			found := false
			for _, iss := range issues {
				if iss.Code == "unsupported_version" && iss.Field == "version" {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected unsupported_version, got %v", issues)
			}
		})
	}
}

func TestParseTypeErrorsAreDecodeErrors(t *testing.T) {
	src := "version: one\nname: demo\n"
	_, issues := Parse([]byte(src))
	if len(issues) == 0 || issues[0].Code != "decode_error" {
		t.Fatalf("expected decode_error for version: one, got %v", issues)
	}
}

func TestParseNonMappingAndEmpty(t *testing.T) {
	if _, issues := Parse([]byte("- a\n- b\n")); len(issues) == 0 || issues[0].Code != "decode_error" {
		t.Fatalf("expected decode_error for a YAML list, got %v", issues)
	}
	if _, issues := Parse([]byte("")); len(issues) == 0 || issues[0].Code != "decode_error" {
		t.Fatalf("expected decode_error for empty input, got %v", issues)
	}
}

func TestParseCommandBadShape(t *testing.T) {
	src := "version: 1\ncommands:\n  build: 42\n"
	_, issues := Parse([]byte(src))
	found := false
	for _, iss := range issues {
		if iss.Code == "decode_error" && strings.Contains(iss.Message, "commands.build") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected decode_error for numeric command shorthand, got %v", issues)
	}
}

func TestCheckVars(t *testing.T) {
	allowed := map[string]bool{"HOME": true, "USER": true, "REPO_ROOT": true, "FAUST_STATE": true}
	cases := []struct {
		name  string
		src   string
		want  int // expected number of env_var_invalid issues
	}{
		{"whitelisted", "${HOME}/x", 0},
		{"repo_root", "${REPO_ROOT}", 0},
		{"two_vars", "${HOME}/${USER}", 0},
		{"not_whitelisted", "${AWS_SECRET_ACCESS_KEY}/x", 1},
		{"default_form", "${HOME:-/tmp}", 1},
		{"unterminated", "prefix ${HOME", 1},
		{"bad_name", "${1HOME}", 1},
		{"nested", "${${HOME}}", 1},
		{"bare_dollar_is_literal", "$HOME/x", 0},
		{"command_substitution_is_literal", "$(whoami)", 0},
		{"plain_text", "/etc/passwd", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			issues := CheckVars(tc.src, allowed)
			n := 0
			for _, iss := range issues {
				if iss.Code == "env_var_invalid" {
					n++
				}
			}
			if n != tc.want {
				t.Fatalf("CheckVars(%q): got %d env_var_invalid issues (%v), want %d", tc.src, n, issues, tc.want)
			}
		})
	}
}

func TestResolveVars(t *testing.T) {
	vars := map[string]string{"HOME": "/h", "REPO_ROOT": "/r"}
	got, unresolved := ResolveVars("${HOME}/work/${REPO_ROOT}", vars)
	if got != "/h/work//r" || len(unresolved) != 0 {
		t.Fatalf("ResolveVars expanded wrong: %q %v", got, unresolved)
	}
	got, unresolved = ResolveVars("${NOPE}/x", vars)
	if got != "${NOPE}/x" || len(unresolved) != 1 || unresolved[0] != "NOPE" {
		t.Fatalf("ResolveVars unresolved wrong: %q %v", got, unresolved)
	}
	got, unresolved = ResolveVars("$HOME literal", vars)
	if got != "$HOME literal" || len(unresolved) != 0 {
		t.Fatalf("ResolveVars literal wrong: %q %v", got, unresolved)
	}
}

func TestLoadWhitelistDefaults(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("FAUST_CONFIG_DIR", "")
	allowed, err := LoadWhitelist("")
	if err != nil {
		t.Fatalf("LoadWhitelist: %v", err)
	}
	for _, name := range []string{"HOME", "USER", "REPO_ROOT", "FAUST_STATE"} {
		if !allowed[name] {
			t.Fatalf("default whitelist missing %s: %v", name, allowed)
		}
	}
}

func TestLoadWhitelistFromConfigDir(t *testing.T) {
	cfgDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yml"), []byte("env_allowed:\n  - PROJECT_DIR\n  - DATA_DIR\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_CONFIG_DIR", cfgDir)
	allowed, err := LoadWhitelist("")
	if err != nil {
		t.Fatalf("LoadWhitelist: %v", err)
	}
	if !allowed["PROJECT_DIR"] || !allowed["DATA_DIR"] {
		t.Fatalf("config whitelist not loaded: %v", allowed)
	}
	if !allowed["REPO_ROOT"] {
		t.Fatalf("REPO_ROOT must always be allowed: %v", allowed)
	}
	if allowed["HOME"] {
		t.Fatalf("env_allowed replaces defaults: %v", allowed)
	}
}

func TestConfigDirOverride(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("FAUST_CONFIG_DIR", cfgDir)
	if got := ConfigDir(); got != cfgDir {
		t.Fatalf("ConfigDir() = %q, want %q", got, cfgDir)
	}
	home := t.TempDir()
	t.Setenv("FAUST_CONFIG_DIR", "")
	t.Setenv("HOME", home)
	if got, want := ConfigDir(), filepath.Join(home, ".config", "jai_faust"); got != want {
		t.Fatalf("ConfigDir() = %q, want %q", got, want)
	}
}
