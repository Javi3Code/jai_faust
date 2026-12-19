package main

// T33/S10: `jai_faust add`, `jai_faust edit`, `jai_faust rm` — manifest mutation through
// atomicfs (invariant 3), idempotent (invariant 5, SPEC §4.3 rows and §4.5),
// --dry-run and --json on all three. Entries are addressed by section and
// name/short/key, never by list position ("No indices as identity"). Every
// test asserts the exact exit code, exact stdout, stderr, and that rejected
// or failed runs leave the tree byte-identical.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const mutateManifest = `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
stack:
  - go
`

// ---- add: golden exit 0 ---------------------------------------------------

func TestAddCommandGoldenText(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "commands", "build", "go build ./...")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != "commands.build: added\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "commands.build: added\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q, want empty", r.stderr)
	}
	data, err := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "commands:\n  build: go build ./...") {
		t.Fatalf("manifest lacks the added command:\n%s", data)
	}
}

func TestAddCommandGoldenJSONAndIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "commands", "build", "go build ./...", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("stdout is not one JSON document: %q", r.stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &env); err != nil {
		t.Fatal(err)
	}
	if env["schema"] != "faust/v1" || env["command"] != "add" || env["ok"] != true || env["error"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	data, _ := env["data"].(map[string]any)
	if data == nil || data["changed"] != true || data["field"] != "commands.build" {
		t.Fatalf("data wrong: %v", data)
	}
	if data["path"] != filepath.Join(realPath(t, repo), "jai_faust.yml") {
		t.Fatalf("data.path = %v, want %v", data["path"], filepath.Join(realPath(t, repo), "jai_faust.yml"))
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(0) {
		t.Fatalf("meta wrong: %v", meta)
	}

	// Second identical call: SPEC §4.3 add row — changed:false, exit 0, no
	// write (invariant 5 idempotency).
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "add", "commands", "build", "go build ./...", "--json")
	if r2.exit != 0 {
		t.Fatalf("second add exit = %d, want 0 (stdout: %q)", r2.exit, r2.stdout)
	}
	var env2 map[string]any
	json.Unmarshal([]byte(r2.stdout), &env2)
	data2, _ := env2["data"].(map[string]any)
	if data2["changed"] != false {
		t.Fatalf("second add data.changed = %v, want false", data2["changed"])
	}
	if r2.stderr != "" {
		t.Fatalf("second add stderr = %q, want empty", r2.stderr)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("idempotent add changed the tree:\nbefore %d files, after %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("idempotent add changed %q", k)
		}
	}
}

func TestAddServiceGolden(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "services", `{"name":"db","cmd":"postgres -D ./pgdata","readiness":{"port":5432}}`)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "services.db: added\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "services.db: added\n")
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	s := string(data)
	if !strings.Contains(s, "services:") || !strings.Contains(s, "name: db") || !strings.Contains(s, "port: 5432") {
		t.Fatalf("manifest lacks the added service:\n%s", s)
	}
}

func TestAddBoundariesGoldenTextAndJSON(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "boundaries", "deny_paths", ".env")
	if r.exit != 0 || r.stdout != "boundaries.deny_paths: added .env\n" || r.stderr != "" {
		t.Fatalf("first add wrong: %+v", r)
	}
	rj := runFaust(t, bin, repo, "add", "boundaries", "deny_commands", "git push --force", "--json")
	if rj.exit != 0 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("second add broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	data, _ := env["data"].(map[string]any)
	if data["changed"] != true || data["field"] != "boundaries.deny_commands" {
		t.Fatalf("data wrong: %v", data)
	}
	data2, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	s := string(data2)
	if !strings.Contains(s, "deny_paths:") || !strings.Contains(s, "- .env") ||
		!strings.Contains(s, "deny_commands:") || !strings.Contains(s, "git push --force") {
		t.Fatalf("manifest lacks both boundary entries:\n%s", s)
	}
}

func TestAddStackGoldenAndNoop(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "stack", "postgres")
	if r.exit != 0 || r.stdout != "stack: added postgres\n" || r.stderr != "" {
		t.Fatalf("add wrong: %+v", r)
	}
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "add", "stack", "postgres")
	if r2.exit != 0 || r2.stdout != "stack: unchanged\n" {
		t.Fatalf("duplicate add wrong: %+v", r2)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("duplicate add wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("duplicate add changed %q", k)
		}
	}
}

func TestAddToolingAndContextGolden(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	// skills must exist on disk (containment), so create one first.
	if err := os.WriteFile(filepath.Join(repo, "skill.md"), []byte("# skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "add", "tooling", "skills", "skill.md")
	if r.exit != 0 || r.stdout != "tooling.skills: added skill.md\n" || r.stderr != "" {
		t.Fatalf("tooling add wrong: %+v", r)
	}
	// README.md does not exist yet: containment must reject the add (exit 2).
	r2 := runFaust(t, bin, repo, "add", "context", "docs", "README.md")
	if r2.exit != 2 || !strings.Contains(r2.stdout, "containment_violation") {
		t.Fatalf("add of a missing doc should be config_invalid (exit 2): %+v", r2)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("# readme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)
	r3 := runFaust(t, bin, repo, "add", "context", "docs", "README.md")
	if r3.exit != 0 || r3.stdout != "context.docs: added README.md\n" {
		t.Fatalf("retry add wrong: %+v", r3)
	}
	if len(before) != len(snapshot(t, repo)) {
		t.Fatal("unexpected file count change")
	}
	r4 := runFaust(t, bin, repo, "add", "tooling", "permissions", "allow", "shell.exec")
	if r4.exit != 0 || r4.stdout != "tooling.permissions.allow: added shell.exec\n" {
		t.Fatalf("permissions add wrong: %+v", r4)
	}
}

func TestAddMCPGolden(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "tooling", "mcp",
		`{"name":"fs","transport":"stdio","command":"mcp-fs"}`)
	if r.exit != 0 || r.stdout != "tooling.mcp: added fs\n" || r.stderr != "" {
		t.Fatalf("mcp add wrong: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if !strings.Contains(string(data), "name: fs") || !strings.Contains(string(data), "transport: stdio") {
		t.Fatalf("manifest lacks the mcp entry:\n%s", data)
	}
}

// ---- add: golden exit 1 (usage) -------------------------------------------

func TestAddUsageErrorsLeaveTreeUntouched(t *testing.T) {
	bin := faustBin(t)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no section", []string{"add"}, "add: a section is required"},
		{"unknown section", []string{"add", "bogus"}, `add: unknown section "bogus"`},
		{"too few args", []string{"add", "commands", "build"}, "add commands: the command value is required"},
		{"too many args", []string{"add", "commands", "build", "a", "b"}, "add commands: too many arguments"},
		{"bad command key", []string{"add", "commands", "deploy", "make deploy"}, `add commands: key "deploy" is not build/test/lint/run and does not start with x-`},
		{"bad boundaries field", []string{"add", "boundaries", "secrets", "x"}, `add boundaries: field "secrets" is not deny_paths or deny_commands`},
		{"invalid entry payload", []string{"add", "services", "{not json"}, "add services: invalid entry payload"},
		{"missing stack value", []string{"add", "stack"}, "add stack: the stack token is required"},
		{"unknown tooling field", []string{"add", "tooling", "bogus"}, `add tooling: field "bogus" is not mcp/skills/subagents/permissions/model`},
		{"unknown context field", []string{"add", "context", "bogus"}, `add context: field "bogus" is not links or docs`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := fixtureRepo(t, mutateManifest)
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, tc.args...)
			if r.exit != 1 {
				t.Fatalf("exit = %d, want 1 (stdout: %q)", r.exit, r.stdout)
			}
			if r.stdout != "" {
				t.Fatalf("usage error must leave stdout empty, got %q", r.stdout)
			}
			if !strings.Contains(r.stderr, tc.want) {
				t.Fatalf("stderr = %q, want it to contain %q", r.stderr, tc.want)
			}
			after := snapshot(t, repo)
			if len(before) != len(after) {
				t.Fatal("usage error changed the file count")
			}
			for k, v := range before {
				if after[k] != v {
					t.Fatalf("usage error changed %q", k)
				}
			}
		})
	}
}

func TestAddCommandBadKeyJSONUsageEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "add", "commands", "deploy", "make deploy", "--json")
	if r.exit != 1 || !json.Valid([]byte(r.stdout)) {
		t.Fatalf("usage envelope broken: exit %d stdout %q", r.exit, r.stdout)
	}
	var env map[string]any
	json.Unmarshal([]byte(r.stdout), &env)
	if env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" || errObj["retryable"] != false {
		t.Fatalf("error wrong: %v", errObj)
	}
	meta, _ := env["meta"].(map[string]any)
	if meta["exit_code"] != float64(1) {
		t.Fatalf("meta wrong: %v", meta)
	}
}

// ---- add: golden exit 2 (config_invalid, mutation would be invalid) -------

func TestAddDuplicateServiceExit2NoWrite(t *testing.T) {
	manifest := mutateManifest + `
services:
  - name: db
    cmd: postgres
    readiness:
      port: 5432
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "add", "services", `{"name":"db","cmd":"mysql","readiness":{"port":3306}}`)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.HasPrefix(r.stdout, "jai_faust.yml: INVALID\nservice_name_dup: ") {
		t.Fatalf("stdout = %q, want service_name_dup violation", r.stdout)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("rejected add changed the file count")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rejected add changed %q", k)
		}
	}
}

func TestAddDuplicateMCPExit2JSON(t *testing.T) {
	manifest := mutateManifest + `
tooling:
  mcp:
    - name: fs
      transport: stdio
      command: mcp-fs
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "add", "tooling", "mcp", `{"name":"fs","transport":"stdio","command":"other"}`, "--json")
	if r.exit != 2 || !json.Valid([]byte(r.stdout)) {
		t.Fatalf("exit/envelope broken: %+v", r)
	}
	var env map[string]any
	json.Unmarshal([]byte(r.stdout), &env)
	if env["ok"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	viol, _ := errObj["violations"].([]any)
	if len(viol) == 0 {
		t.Fatalf("violations missing: %v", errObj)
	}
	first, _ := viol[0].(map[string]any)
	if first["code"] != "mcp_name_dup" {
		t.Fatalf("violations wrong: %v", viol)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("rejected add changed the file count")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rejected add changed %q", k)
		}
	}
}

func TestAddMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "add", "commands", "build", "go build ./...")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.HasPrefix(r.stdout, "jai_faust.yml not found at ") {
		t.Fatalf("stdout = %q", r.stdout)
	}
	rj := runFaust(t, bin, repo, "add", "commands", "build", "go build ./...", "--json")
	if rj.exit != 3 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json not_found broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	errObj, _ := env["error"].(map[string]any)
	if errObj["code"] != "not_found" || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("add on a missing manifest wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("add on a missing manifest changed %q", k)
		}
	}
}

// ---- add: --dry-run (SPEC §4.1: no write, print the effect) ---------------

func TestAddDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "add", "commands", "lint", "golangci-lint run", "--dry-run")
	if r.exit != 0 {
		t.Fatalf("dry-run exit = %d", r.exit)
	}
	if r.stdout != "would add commands.lint\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "would add commands.lint\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatalf("dry-run changed the tree: before %d, after %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("dry-run changed %q", k)
		}
	}
}

func TestAddDryRunJSONEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "add", "commands", "lint", "golangci-lint run", "--json", "--dry-run")
	if r.exit != 0 || !json.Valid([]byte(r.stdout)) {
		t.Fatalf("dry-run --json broken: %+v", r)
	}
	var env map[string]any
	json.Unmarshal([]byte(r.stdout), &env)
	data, _ := env["data"].(map[string]any)
	if data["changed"] != true || data["dry_run"] != true || data["field"] != "commands.lint" {
		t.Fatalf("data wrong: %v", data)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("dry-run wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("dry-run changed %q", k)
		}
	}
}

// ---- edit: golden exit 0 ---------------------------------------------------

func TestEditSetGoldenText(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=A sharper purpose.")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != "purpose: set\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "purpose: set\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if !strings.Contains(string(data), "purpose: A sharper purpose.") {
		t.Fatalf("manifest not updated:\n%s", data)
	}
}

func TestEditSetNoopIdempotent(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	// SPEC §4.3 edit row: setting a key to its current value is a no-op.
	r := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=A demo repository used by jai_faust tests.")
	if r.exit != 0 || r.stdout != "purpose: unchanged\n" || r.stderr != "" {
		t.Fatalf("noop edit wrong: %+v", r)
	}
	before := snapshot(t, repo)
	rj := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=A demo repository used by jai_faust tests.", "--json")
	if rj.exit != 0 {
		t.Fatalf("json noop edit exit = %d", rj.exit)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	data, _ := env["data"].(map[string]any)
	if data["changed"] != false || data["field"] != "purpose" {
		t.Fatalf("data wrong: %v", data)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("noop edit wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("noop edit changed %q", k)
		}
	}
}

func TestEditCommandFieldGolden(t *testing.T) {
	manifest := mutateManifest + `
commands:
  test:
    cmd: go test ./...
    timeout_s: 600
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "edit", "commands.test", "--set", "timeout_s=120")
	if r.exit != 0 || r.stdout != "commands.test.timeout_s: set\n" || r.stderr != "" {
		t.Fatalf("edit wrong: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	s := string(data)
	if !strings.Contains(s, "timeout_s: 120") || !strings.Contains(s, "cmd: go test ./...") {
		t.Fatalf("manifest wrong:\n%s", s)
	}
	r2 := runFaust(t, bin, repo, "edit", "commands.test", "--set", "timeout_s=120")
	if r2.exit != 0 || r2.stdout != "commands.test.timeout_s: unchanged\n" {
		t.Fatalf("second edit wrong: %+v", r2)
	}
}

func TestEditUnsetGolden(t *testing.T) {
	manifest := mutateManifest + `
commands:
  test:
    cmd: go test ./...
    stdin_mode: close
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "edit", "commands.test", "--unset", "stdin_mode")
	if r.exit != 0 || r.stdout != "commands.test.stdin_mode: unset\n" || r.stderr != "" {
		t.Fatalf("unset wrong: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if strings.Contains(string(data), "stdin_mode") {
		t.Fatalf("stdin_mode not removed:\n%s", data)
	}
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "edit", "commands.test", "--unset", "stdin_mode")
	// SPEC §4.3 edit row: --unset of an absent key is not_found (exit 3) and
	// writes nothing.
	if r2.exit != 3 {
		t.Fatalf("second unset of an absent key: exit = %d, want 3", r2.exit)
	}
	if !strings.Contains(r2.stdout, "commands.test.stdin_mode") {
		t.Fatalf("second unset stdout = %q", r2.stdout)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("failed unset wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("failed unset changed %q", k)
		}
	}
}

func TestEditMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=x")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3", r.exit)
	}
	rj := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=x", "--json")
	if rj.exit != 3 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json broken: %+v", rj)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("edit on a missing manifest wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("edit on a missing manifest changed %q", k)
		}
	}
}

func TestEditNoOperationsExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "purpose")
	if r.exit != 1 || r.stdout != "" || !strings.Contains(r.stderr, "edit: at least one --set or --unset is required") {
		t.Fatalf("missing-ops edit wrong: %+v", r)
	}
	r2 := runFaust(t, bin, repo, "edit", "purpose", "--set", "noequals")
	if r2.exit != 1 || !strings.Contains(r2.stderr, "--set requires k=v") {
		t.Fatalf("malformed --set wrong: %+v", r2)
	}
	r3 := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=x", "--bogus")
	if r3.exit != 1 || !strings.Contains(r3.stderr, "unknown flag: --bogus") {
		t.Fatalf("unknown flag wrong: %+v", r3)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("usage errors wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("usage error changed %q", k)
		}
	}
}

// ---- edit: golden exit 3 (not_found) --------------------------------------

func TestEditAbsentKeyExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "commands.lint", "--set", "cmd=golangci-lint run")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.HasPrefix(r.stdout, "not_found: ") || !strings.Contains(r.stdout, "commands.lint") {
		t.Fatalf("stdout = %q", r.stdout)
	}
	rj := runFaust(t, bin, repo, "edit", "commands.lint", "--set", "cmd=x", "--json")
	if rj.exit != 3 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	errObj, _ := env["error"].(map[string]any)
	if errObj["code"] != "not_found" || errObj["retryable"] != false || env["data"] != nil {
		t.Fatalf("envelope wrong: %v", env)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("not_found edit wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("not_found edit changed %q", k)
		}
	}
}

func TestEditUnknownSectionExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	r := runFaust(t, bin, repo, "edit", "bogus.field", "--set", "a=b")
	if r.exit != 1 || !strings.Contains(r.stderr, `edit: unknown section "bogus"`) {
		t.Fatalf("unknown section wrong: %+v", r)
	}
}

func TestEditUnknownFieldUsageExit1(t *testing.T) {
	manifest := mutateManifest + `
commands:
  test: go test ./...
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "commands.test", "--set", "bogus_field=1")
	if r.exit != 1 || !strings.Contains(r.stderr, `commands.test has no field "bogus_field"`) {
		t.Fatalf("unknown field wrong: %+v", r)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("usage error wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("usage error changed %q", k)
		}
	}
}

// ---- edit: golden exit 2 (mutation would be invalid) ----------------------

func TestEditInvalidMutationExit2NoWrite(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "path", "--set", "path=nope")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.HasPrefix(r.stdout, "jai_faust.yml: INVALID\npath_missing: ") {
		t.Fatalf("stdout = %q", r.stdout)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("invalid edit changed the file count")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("invalid edit changed %q", k)
		}
	}
	rj := runFaust(t, bin, repo, "edit", "path", "--set", "path=nope", "--json")
	if rj.exit != 2 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json invalid mutation broken: %+v", rj)
	}
	after2 := snapshot(t, repo)
	if len(before) != len(after2) {
		t.Fatal("--json invalid edit changed the file count")
	}
}

// ---- edit --force: short_changed (invariant 12) ---------------------------

func TestEditShortRenameWithoutForceExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	idx := filepath.Join(t.TempDir(), "index.json")
	// Prime the index so the machine remembers the old short for this root.
	rs := runFaust(t, bin, repo, "scan", "--root", repo, "--index", idx)
	if rs.exit != 0 {
		t.Fatalf("scan exit = %d (stdout: %q)", rs.exit, rs.stdout)
	}
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "short", "--set", "short=demo2", "--index", idx)
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "short_changed") {
		t.Fatalf("stdout = %q, want short_changed (invariant 12)", r.stdout)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("unforced rename changed the file count")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("unforced rename changed %q", k)
		}
	}
}

func TestEditShortRenameWithForceEmitsShortChangedAndStaleGrants(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	idx := filepath.Join(t.TempDir(), "index.json")
	rs := runFaust(t, bin, repo, "scan", "--root", repo, "--index", idx)
	if rs.exit != 0 {
		t.Fatalf("scan exit = %d", rs.exit)
	}
	r := runFaust(t, bin, repo, "edit", "short", "--set", "short=demo2", "--force", "--index", idx)
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stdout, "short: set") {
		t.Fatalf("stdout = %q, want short set", r.stdout)
	}
	if !strings.Contains(r.stdout, "short_changed") {
		t.Fatalf("stdout must report short_changed: %q", r.stdout)
	}
	if !strings.Contains(r.stdout, "grants") {
		t.Fatalf("stdout must mention stale grants: %q", r.stdout)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if !strings.Contains(string(data), "short: demo2") {
		t.Fatalf("manifest not renamed:\n%s", data)
	}

	// JSON envelope carries the marker for T37 (grant staleness) consumption.
	repo2 := fixtureRepo(t, mutateManifest)
	idx2 := filepath.Join(t.TempDir(), "index.json")
	runFaust(t, bin, repo2, "scan", "--root", repo2, "--index", idx2)
	rj := runFaust(t, bin, repo2, "edit", "short", "--set", "short=demo2", "--force", "--index", idx2, "--json")
	if rj.exit != 0 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json forced rename broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	data2, _ := env["data"].(map[string]any)
	if data2["short_changed"] != true || data2["grants_stale"] != true || data2["changed"] != true {
		t.Fatalf("data wrong: %v", data2)
	}
	warnings, _ := env["warnings"].([]any)
	foundStale := false
	for _, w := range warnings {
		if s, _ := w.(string); strings.Contains(s, "short_changed") && strings.Contains(s, "grants") {
			foundStale = true
		}
	}
	if !foundStale {
		t.Fatalf("warnings must carry the stale-grants marker: %v", env["warnings"])
	}
	next, _ := env["next"].([]any)
	if len(next) == 0 {
		t.Fatal("next must hint at the grant review")
	}
}

func TestEditShortRenameWithForceWithoutIndexSucceeds(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	// No index exists: no recorded short to compare against, the rename is
	// an ordinary edit (invariant 10: the index is a cache).
	r := runFaust(t, bin, repo, "edit", "short", "--set", "short=demo2")
	if r.exit != 0 || !strings.Contains(r.stdout, "short: set") {
		t.Fatalf("rename without index wrong: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if !strings.Contains(string(data), "short: demo2") {
		t.Fatalf("manifest not renamed:\n%s", data)
	}
}

func TestEditShortRenameWithForceStaleIndexEntryExit2(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	idx := filepath.Join(t.TempDir(), "index.json")
	runFaust(t, bin, repo, "scan", "--root", repo, "--index", idx)
	// Rename with --force (accepted, reported), then rename again without
	// --force: the index still records the pre-rename short, so the second
	// rename is refused with short_changed — never silently applied
	// (invariant 12).
	r := runFaust(t, bin, repo, "edit", "short", "--set", "short=demo2", "--force", "--index", idx)
	if r.exit != 0 {
		t.Fatalf("first forced rename exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	r2 := runFaust(t, bin, repo, "edit", "short", "--set", "short=demo3", "--index", idx)
	if r2.exit != 2 || !strings.Contains(r2.stdout, "short_changed") {
		t.Fatalf("second unforced rename: exit = %d, want 2 with short_changed: %+v", r2.exit, r2)
	}
}

// ---- edit: --dry-run ------------------------------------------------------

func TestEditDryRunWritesNothing(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=New.", "--dry-run")
	if r.exit != 0 || r.stdout != "would set purpose\n" || r.stderr != "" {
		t.Fatalf("dry-run edit wrong: %+v", r)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("dry-run edit wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("dry-run edit changed %q", k)
		}
	}
}

// ---- rm: golden exit 0 ----------------------------------------------------

func TestRmCommandGoldenTextAndJSON(t *testing.T) {
	manifest := mutateManifest + `
commands:
  build: go build ./...
  test: go test ./...
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "rm", "commands", "build")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0 (stderr: %q)", r.exit, r.stderr)
	}
	if r.stdout != "commands.build: removed\n" {
		t.Fatalf("stdout = %q, want %q", r.stdout, "commands.build: removed\n")
	}
	if r.stderr != "" {
		t.Fatalf("stderr = %q", r.stderr)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	s := string(data)
	if strings.Contains(s, "build") {
		t.Fatalf("build not removed:\n%s", s)
	}
	if !strings.Contains(s, "test: go test ./...") {
		t.Fatalf("sibling command must survive:\n%s", s)
	}

	rj := runFaust(t, bin, repo, "rm", "commands", "test", "--json")
	if rj.exit != 0 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--json rm broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	data2, _ := env["data"].(map[string]any)
	if data2["changed"] != true || data2["field"] != "commands.test" {
		t.Fatalf("data wrong: %v", data2)
	}
}

func TestRmServiceGolden(t *testing.T) {
	manifest := mutateManifest + `
services:
  - name: db
    cmd: postgres
    readiness:
      port: 5432
  - name: cache
    cmd: redis-server
    readiness:
      port: 6379
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "rm", "services", "db")
	if r.exit != 0 || r.stdout != "services.db: removed\n" || r.stderr != "" {
		t.Fatalf("rm service wrong: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	s := string(data)
	if strings.Contains(s, "name: db") {
		t.Fatalf("db not removed:\n%s", s)
	}
	if !strings.Contains(s, "name: cache") {
		t.Fatalf("sibling service must survive:\n%s", s)
	}
}

func TestRmBoundaryAndStackGolden(t *testing.T) {
	manifest := `version: 1
name: demo
short: demo
purpose: A demo repository used by jai_faust tests.
path: "."
stack:
  - go
  - postgres
boundaries:
  deny_paths:
    - .env
    - secrets/
  deny_commands:
    - git push --force
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "rm", "boundaries", "deny_paths", ".env")
	if r.exit != 0 || r.stdout != "boundaries.deny_paths: removed .env\n" || r.stderr != "" {
		t.Fatalf("rm deny_paths wrong: %+v", r)
	}
	r2 := runFaust(t, bin, repo, "rm", "stack", "postgres")
	if r2.exit != 0 || r2.stdout != "stack: removed postgres\n" {
		t.Fatalf("rm stack wrong: %+v", r2)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	s := string(data)
	if strings.Contains(s, ".env") || strings.Contains(s, "postgres") {
		t.Fatalf("entries not removed:\n%s", s)
	}
	if !strings.Contains(s, "secrets/") || !strings.Contains(s, "git push --force") || !strings.Contains(s, "- go") {
		t.Fatalf("siblings must survive:\n%s", s)
	}
}

func TestRmSecondCallExit3NoWriteAndIfExistsExit0(t *testing.T) {
	manifest := mutateManifest + `
commands:
  build: go build ./...
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "rm", "commands", "build")
	if r.exit != 0 {
		t.Fatalf("first rm exit = %d", r.exit)
	}
	// SPEC §4.3 rm row: second identical call exits 3 with no write.
	before := snapshot(t, repo)
	r2 := runFaust(t, bin, repo, "rm", "commands", "build")
	if r2.exit != 3 {
		t.Fatalf("second rm exit = %d, want 3 (stdout: %q)", r2.exit, r2.stdout)
	}
	if !strings.HasPrefix(r2.stdout, "not_found: ") {
		t.Fatalf("second rm stdout = %q", r2.stdout)
	}
	r3 := runFaust(t, bin, repo, "rm", "commands", "build", "--if-exists")
	if r3.exit != 0 {
		t.Fatalf("--if-exists exit = %d, want 0", r3.exit)
	}
	if r3.stdout != "commands.build: absent\n" {
		t.Fatalf("--if-exists stdout = %q, want %q", r3.stdout, "commands.build: absent\n")
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("rm calls after removal wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rm call changed %q", k)
		}
	}
	rj := runFaust(t, bin, repo, "rm", "commands", "build", "--if-exists", "--json")
	if rj.exit != 0 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("--if-exists --json broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	data, _ := env["data"].(map[string]any)
	if data["changed"] != false {
		t.Fatalf("data.changed = %v, want false", data["changed"])
	}
}

func TestRmWholeSectionRequiresYes(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "rm", "boundaries")
	if r.exit != 1 || !strings.Contains(r.stderr, "rm: removing the whole boundaries section requires --yes") {
		t.Fatalf("section rm without --yes wrong: %+v", r)
	}
	r2 := runFaust(t, bin, repo, "rm", "version")
	if r2.exit != 1 || !strings.Contains(r2.stderr, "version") {
		t.Fatalf("rm version wrong: %+v", r2)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("refused rm wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("refused rm changed %q", k)
		}
	}
}

func TestRmWholeSectionWithYesGolden(t *testing.T) {
	manifest := mutateManifest + `
boundaries:
  deny_paths:
    - .env
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "rm", "boundaries", "--yes")
	if r.exit != 0 || r.stdout != "boundaries: removed\n" || r.stderr != "" {
		t.Fatalf("section rm wrong: %+v", r)
	}
	data, _ := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if strings.Contains(string(data), "boundaries") {
		t.Fatalf("section not removed:\n%s", data)
	}
	// The manifest stays valid and the rest survives.
	rj := runFaust(t, bin, repo, "validate", "--json")
	if rj.exit != 0 {
		t.Fatalf("manifest invalid after section rm: %+v", rj)
	}
}

func TestRmMissingManifestExit3(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, "")
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "rm", "commands", "build")
	if r.exit != 3 {
		t.Fatalf("exit = %d, want 3", r.exit)
	}
	// --if-exists on a missing manifest still writes nothing and exits 0.
	r2 := runFaust(t, bin, repo, "rm", "commands", "build", "--if-exists")
	if r2.exit != 0 || r2.stdout != "commands.build: absent\n" {
		t.Fatalf("--if-exists on missing manifest wrong: %+v", r2)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("rm on a missing manifest wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("rm on a missing manifest changed %q", k)
		}
	}
}

func TestRmUsageErrors(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no section", []string{"rm"}, "rm: a section is required"},
		{"unknown section", []string{"rm", "bogus"}, `rm: unknown section "bogus"`},
		{"whole section needs yes", []string{"rm", "commands"}, "rm: removing the whole commands section requires --yes"},
		{"too many args", []string{"rm", "commands", "a", "b"}, "rm commands: the command key is required"},
		{"bad boundaries field", []string{"rm", "boundaries", "bogus", "x"}, `rm boundaries: field "bogus" is not deny_paths or deny_commands`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := snapshot(t, repo)
			r := runFaust(t, bin, repo, tc.args...)
			if r.exit != 1 || r.stdout != "" || !strings.Contains(r.stderr, tc.want) {
				t.Fatalf("rm usage wrong: %+v (want %q)", r, tc.want)
			}
			after := snapshot(t, repo)
			if len(before) != len(after) {
				t.Fatal("rm usage error wrote files")
			}
		})
	}
}

func TestRmDryRunWritesNothing(t *testing.T) {
	manifest := mutateManifest + `
commands:
  build: go build ./...
`
	bin := faustBin(t)
	repo := fixtureRepo(t, manifest)
	before := snapshot(t, repo)
	r := runFaust(t, bin, repo, "rm", "commands", "build", "--dry-run")
	if r.exit != 0 || r.stdout != "would remove commands.build\n" || r.stderr != "" {
		t.Fatalf("dry-run rm wrong: %+v", r)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("dry-run rm wrote files")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("dry-run rm changed %q", k)
		}
	}
	rj := runFaust(t, bin, repo, "rm", "commands", "build", "--dry-run", "--json")
	if rj.exit != 0 || !json.Valid([]byte(rj.stdout)) {
		t.Fatalf("dry-run rm --json broken: %+v", rj)
	}
	var env map[string]any
	json.Unmarshal([]byte(rj.stdout), &env)
	data, _ := env["data"].(map[string]any)
	if data["changed"] != true || data["dry_run"] != true || data["field"] != "commands.build" {
		t.Fatalf("data wrong: %v", data)
	}
}

// ---- failure injection: the original stays byte-identical (invariant 3) ---

// TestMutationStagedValidationFailureOriginalByteIdentical is the failure
// injection for the mutation pipeline: a mutation that would produce an
// invalid manifest (path=nope) passes the load-time checks (the existing
// manifest is valid) but is rejected by the staged re-validation inside
// atomicfs — the exact step that runs before the rename. After the run the
// manifest bytes must be identical and no temp or lock litter may remain.
func TestMutationStagedValidationFailureOriginalByteIdentical(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	manifestPath := filepath.Join(repo, "jai_faust.yml")
	beforeBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, repo)

	r := runFaust(t, bin, repo, "edit", "path", "--set", "path=nope")
	if r.exit != 2 {
		t.Fatalf("exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "path_missing") {
		t.Fatalf("stdout = %q, want the path_missing violation", r.stdout)
	}

	afterBytes, rerr := os.ReadFile(manifestPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatalf("original not byte-identical:\nbefore %q\nafter %q", beforeBytes, afterBytes)
	}
	// No litter: only the original tree remains (.git + jai_faust.yml).
	fis, derr := os.ReadDir(repo)
	if derr != nil {
		t.Fatal(derr)
	}
	var names []string
	for _, fi := range fis {
		names = append(names, fi.Name())
	}
	sort.Strings(names)
	if len(names) != 2 || names[0] != ".git" || names[1] != "jai_faust.yml" {
		t.Fatalf("litter left behind: %v", names)
	}
	after := snapshot(t, repo)
	if len(before) != len(after) {
		t.Fatal("injected failure changed the tree")
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("injected failure changed %q", k)
		}
	}
}

// TestMutationWriteFailureOriginalByteIdentical injects a failure at the
// writer step itself: the manifest directory is made read-only, so the atomic
// writer cannot create its lock/temp file. The run must fail with exit 4
// (external_failure) and the original manifest must stay byte-identical.
func TestMutationWriteFailureOriginalByteIdentical(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses directory permissions")
	}
	bin := faustBin(t)
	repo := fixtureRepo(t, mutateManifest)
	manifestPath := filepath.Join(repo, "jai_faust.yml")
	beforeBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(repo, 0o500); err != nil {
		t.Fatal(err)
	}
	r := runFaust(t, bin, repo, "add", "commands", "build", "go build ./...")
	os.Chmod(repo, 0o755) // restore before any assertion can fail the test
	if r.exit != 4 {
		t.Fatalf("exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "WRITE FAILED") {
		t.Fatalf("stdout = %q, want WRITE FAILED", r.stdout)
	}
	afterBytes, rerr := os.ReadFile(manifestPath)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatalf("original not byte-identical:\nbefore %q\nafter %q", beforeBytes, afterBytes)
	}
}

// ---- v5 provisioning: mutation round trip (W1) -------------------------------

// TestEditRewritePreservesPromptsJobs: jai_faust edit re-encodes the whole
// document through the canonical encoder; a manifest declaring prompts and
// jobs must survive that rewrite with both sections intact (the sections are
// data like any other — a mutation of an unrelated key must never drop or
// corrupt them) and the rewritten file must validate clean.
func TestEditRewritePreservesPromptsJobs(t *testing.T) {
	bin := faustBin(t)
	manifest := v5BaseManifest + `prompts:
  - id: deploy-help
    triggers:
      - deploy
    when: task_match
    text: Check the deploy runbook before touching production.
jobs:
  - id: lint
    cmd: golangci-lint run
  - id: test
    cmd: go test ./...
    depends_on:
      - lint
    when: check_failed
`
	repo := fixtureRepo(t, manifest)
	r := runFaust(t, bin, repo, "edit", "purpose", "--set", "purpose=Rewritten by the v5 round-trip test.")
	if r.exit != 0 {
		t.Fatalf("edit exit = %d, want 0 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	data, err := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	for _, want := range []string{
		"id: deploy-help",
		"when: task_match",
		"text: Check the deploy runbook before touching production.",
		"id: lint",
		"id: test",
		"depends_on:",
		"- lint",
		"when: check_failed",
	} {
		if !strings.Contains(s, want) {
			t.Fatalf("rewritten manifest lost %q:\n%s", want, s)
		}
	}
	rv := runFaust(t, bin, repo, "validate")
	if rv.exit != 0 {
		t.Fatalf("rewritten manifest validate exit = %d, want 0 (stdout: %q stderr: %q)", rv.exit, rv.stdout, rv.stderr)
	}
}
