package main

// Guard --stage pre-tool tests (T84, S47-S53).
//
// pre-tool reads ONE command line from stdin and serves a deterministic
// verdict judging BOTH sides of boundaries: deny_commands with the
// token-prefix rule and deny_paths against the lexical path tokens the
// command line names (S49/S50). It executes nothing (invariant 9), wraps
// nothing, and has no flag-based escape (S53). Exit 5 on deny, 0 on allow;
// no new exit code (invariant 2).
//
// Hermetic: every test gets its own repo fixture and environment; nothing
// here touches real machine grants or repository state.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runPreTool runs `faust guard --stage pre-tool` with one command line fed
// through stdin, exactly the way a harness would wire the gate.
func runPreTool(t *testing.T, bin, repo string, env []string, cmdline string, extraArgs ...string) runResult {
	t.Helper()
	args := append([]string{"guard", "--stage", "pre-tool"}, extraArgs...)
	return runGuard(t, bin, repo, env, args, cmdline)
}

// preToolJSON asserts the stdout is one faust/v1 envelope and returns it.
func preToolJSON(t *testing.T, r runResult) map[string]any {
	t.Helper()
	if !json.Valid([]byte(r.stdout)) {
		t.Fatalf("pre-tool stdout not valid JSON: %q", r.stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &doc); err != nil {
		t.Fatalf("pre-tool stdout not JSON: %v (%q)", err, r.stdout)
	}
	return doc
}

// ---- S51: deny a command line by deny_commands (token-prefix rule) --------

func TestGuardPreToolDenyCommandExit5(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "git push --force origin main", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool deny_command exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	doc := preToolJSON(t, r)
	if doc["schema"] != "faust/v1" || doc["command"] != "guard" {
		t.Fatalf("envelope wrong: %v", doc)
	}
	if doc["ok"] != false {
		t.Fatalf("ok = %v on deny, want false", doc["ok"])
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data must carry the verdict on deny (S51): %v", doc)
	}
	if data["stage"] != "pre-tool" {
		t.Fatalf("data.stage = %v, want pre-tool", data["stage"])
	}
	if data["decision"] != "deny" {
		t.Fatalf("data.decision = %v, want deny", data["decision"])
	}
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected 1 violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "deny_command" {
		t.Fatalf("violation code = %v, want deny_command", v["code"])
	}
	if v["pattern"] != "git push --force" {
		t.Fatalf("violation pattern = %v, want the deny_commands entry", v["pattern"])
	}
	if v["input"] != "git push --force origin main" {
		t.Fatalf("violation input = %v, want the command line", v["input"])
	}
	// S51: boundary names the EXACT manifest field.
	if v["boundary"] != "boundaries.deny_commands[0]" {
		t.Fatalf("violation boundary = %v, want boundaries.deny_commands[0]", v["boundary"])
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "guard_violations" {
		t.Fatalf("error code wrong: %v", doc["error"])
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(5) {
		t.Fatalf("meta.exit_code = %v, want 5", meta["exit_code"])
	}
}

// ---- S48/S50: a path named in the command line is judged against deny_paths

func TestGuardPreToolDenyPathNamedInLine(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// The gap this unit closes: `cat secrets/key.pem` touches a denied path
	// but never matches deny_commands, so today it is never judged.
	r := runPreTool(t, bin, repo, env, "cat secrets/key.pem", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool deny_path exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected 1 violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "deny_path" {
		t.Fatalf("violation code = %v, want deny_path", v["code"])
	}
	if v["pattern"] != "secrets/**" {
		t.Fatalf("violation pattern = %v, want secrets/**", v["pattern"])
	}
	if v["input"] != "secrets/key.pem" {
		t.Fatalf("violation input = %v, want the judged repo-relative path", v["input"])
	}
	if v["boundary"] != "boundaries.deny_paths[0]" {
		t.Fatalf("violation boundary = %v, want boundaries.deny_paths[0]", v["boundary"])
	}
}

// ---- S50: both sides judged in one verdict --------------------------------

func TestGuardPreToolJudgesBothSides(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// kubectl apply (deny_commands[1]) AND deploy/prod/app.yaml (deny_paths[2]).
	r := runPreTool(t, bin, repo, env, "kubectl apply -f deploy/prod/app.yaml", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool both-sides exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 2 {
		t.Fatalf("expected 2 violations (one per side), got %d: %v", len(vs), vs)
	}
	codes := map[string]bool{}
	boundaries := map[string]bool{}
	for _, item := range vs {
		v, _ := item.(map[string]any)
		codes[v["code"].(string)] = true
		boundaries[v["boundary"].(string)] = true
	}
	if !codes["deny_command"] || !codes["deny_path"] {
		t.Fatalf("expected both deny_command and deny_path, got %v", codes)
	}
	if !boundaries["boundaries.deny_commands[1]"] || !boundaries["boundaries.deny_paths[2]"] {
		t.Fatalf("expected boundaries.deny_commands[1] and boundaries.deny_paths[2], got %v", boundaries)
	}
}

// ---- S50 defect fix: quoted tokens containing whitespace -------------------
//
// The written rules split on whitespace, so a quoted argument containing a
// space became two tokens ("secrets/a and b.txt") and neither matched a
// deny_paths glob: a false negative the limits never declared. Quote-aware
// tokenization fixes it inside the lexical model: a quoted run is one token,
// and a quoted token containing whitespace is judged as both the whole
// token and its inner whitespace-separated pieces.

const quotedTokenManifest = `version: 1
name: demo
short: demo
purpose: Quoted-token pre-tool gate test.
path: "."
boundaries:
  deny_paths:
    - "secrets/**"
    - "*.pem"
`

func TestGuardPreToolQuotedSpacePathDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// The probe: one quoted argument with a space inside must be denied.
	// Declared model: the quoted token is judged as BOTH the whole token
	// and its inner pieces, so this line denies twice — the whole
	// `secrets/a b.txt` (which `secrets/**` absorbs) and the piece
	// `secrets/a`.
	for _, line := range []string{
		`cat "secrets/a b.txt"`,
		`cat 'secrets/a b.txt'`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (quoted path with a space must deny): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		if len(vs) != 2 {
			t.Fatalf("%s: expected 2 violations (whole token + inner piece), got %d: %v", line, len(vs), vs)
		}
		whole, _ := vs[0].(map[string]any)
		if whole["code"] != "deny_path" || whole["pattern"] != "secrets/**" ||
			whole["input"] != "secrets/a b.txt" || whole["boundary"] != "boundaries.deny_paths[0]" {
			t.Fatalf("%s: whole-token violation wrong: %v", line, whole)
		}
		piece, _ := vs[1].(map[string]any)
		if piece["code"] != "deny_path" || piece["pattern"] != "secrets/**" ||
			piece["input"] != "secrets/a" || piece["boundary"] != "boundaries.deny_paths[0]" {
			t.Fatalf("%s: inner-piece violation wrong: %v", line, piece)
		}
	}
}

func TestGuardPreToolQuotedShellCommandDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// A denied path hidden inside a quoted carrier command must be denied
	// through the inner pieces (no other interpretation).
	r := runPreTool(t, bin, repo, env, `sh -c "cat secrets/x"`, "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool sh -c quoted carrier exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected exactly 1 violation (the inner piece secrets/x), got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "deny_path" || v["input"] != "secrets/x" || v["boundary"] != "boundaries.deny_paths[0]" {
		t.Fatalf("violation wrong: %v", v)
	}
}

func TestGuardPreToolQuotedCleanPathAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// Quotes must not turn everything into a denial: a quoted path that
	// matches no glob still allows.
	r := runPreTool(t, bin, repo, env, `cat "docs/a b.md"`, "--json")
	if r.exit != 0 {
		t.Fatalf("pre-tool quoted clean path exit = %d, want 0 (quotes must not make everything deny): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	if data["decision"] != "allow" {
		t.Fatalf("decision = %v, want allow", data["decision"])
	}
	vs, ok := data["violations"].([]any)
	if !ok || len(vs) != 0 {
		t.Fatalf("violations = %v, want empty", data["violations"])
	}
}

// ---- verifier regressions: silent downgrade, `..` cleaning, symlink aliases --

// 1. Silent downgrade: --stage pre-tool combined with --stdin/--paths must
//    be a usage error, not a quiet run of the weaker mode (a caller asking
//    for the gate must get the gate, or be told no).
func TestGuardPreToolInputFlagConflictsExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// A line pre-tool would deny; the weaker --stdin mode would allow it.
	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-tool", "--stdin"}, `cat "secrets/a b.txt"`)
	if r.exit != 1 {
		t.Fatalf("--stage pre-tool --stdin exit = %d, want 1 (usage; the conflict must not silently downgrade to the weaker mode): stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	for _, want := range []string{"pre-tool", "--stdin", "mutually exclusive"} {
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("conflict message must name %q: %q", want, r.stderr)
		}
	}

	// Same for --paths: the whole line as one path would allow it.
	r = runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-tool", "--paths"}, "cat secrets/key.pem")
	if r.exit != 1 {
		t.Fatalf("--stage pre-tool --paths exit = %d, want 1 (usage): stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stderr, "--paths") {
		t.Fatalf("conflict message must name --paths: %q", r.stderr)
	}
}

// PRESERVE: the other stages keep today's precedence byte-for-byte — an
// explicit --stdin/--paths still wins over --stage for pre-commit/pre-push.
func TestGuardStageModePrecedencePreserved(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// pre-commit + --stdin: stdin mode judges the command line (deny side),
	// not the path list.
	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-commit", "--stdin"}, "kubectl apply -f deploy.yaml")
	if r.exit != 5 {
		t.Fatalf("pre-commit + --stdin exit = %d, want 5 (stdin mode must still win): stdout %q", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "deny_command") {
		t.Fatalf("pre-commit + --stdin must judge deny_commands: %q", r.stdout)
	}

	// pre-push + --paths: paths mode judges the path list.
	r = runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-push", "--paths"}, "secrets/key.pem")
	if r.exit != 5 {
		t.Fatalf("pre-push + --paths exit = %d, want 5 (paths mode must still win): stdout %q", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "deny_path") {
		t.Fatalf("pre-push + --paths must judge deny_paths: %q", r.stdout)
	}
}

// 2. `..` is cleaned lexically before matching, so `other/../secrets/key.pem`
//    is judged as `secrets/key.pem` and denied (the asymmetric allow it used
//    to produce was a whole class of miss, not a declared limit).
func TestGuardPreToolDotDotCleanedDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, wantInput string }{
		{"cat other/../secrets/key.pem", "secrets/key.pem"},
		{"cat secrets/../secrets/key.pem", "secrets/key.pem"},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (.. must be cleaned lexically): stdout %q", tc.line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		if len(vs) != 1 {
			t.Fatalf("%s: expected 1 violation, got %d: %v", tc.line, len(vs), vs)
		}
		v, _ := vs[0].(map[string]any)
		if v["code"] != "deny_path" || v["input"] != tc.wantInput || v["boundary"] != "boundaries.deny_paths[0]" {
			t.Fatalf("%s: violation wrong: %v", tc.line, v)
		}
	}
}

// `././secrets/x`: only ONE literal `./` strip is declared, but filepath.Clean
// then collapses the remaining `./` lexically, so the final rule genuinely
// produces a denial on `secrets/x` (before the cleaning fix this allowed).
func TestGuardPreToolDoubleDotSlashDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "cat ././secrets/x", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool ././secrets/x exit = %d, want 5 (one ./ strip is declared, then Clean collapses the rest): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected 1 violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "deny_path" || v["input"] != "secrets/x" || v["boundary"] != "boundaries.deny_paths[0]" {
		t.Fatalf("violation wrong: %v", v)
	}
}

// 3. Relative tokens are resolved for symlinks like absolute ones: an alias
//    into a denied directory is denied as what it points at.
func TestGuardPreToolRelativeSymlinkAliasDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	if err := os.MkdirAll(filepath.Join(repo, "secrets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("secrets", filepath.Join(repo, "alias")); err != nil {
		t.Fatal(err)
	}

	r := runPreTool(t, bin, repo, env, "cat alias/key.pem", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool relative symlink alias exit = %d, want 5 (alias into a denied dir must deny): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected 1 violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "deny_path" || v["input"] != "secrets/key.pem" || v["boundary"] != "boundaries.deny_paths[0]" {
		t.Fatalf("violation wrong: %v", v)
	}
}

// PRESERVE: a token that does not exist yet behaves as before — no failure,
// no false deny (resolution only rewrites symlinked components).
func TestGuardPreToolNonexistentTokenAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "cat newdir/key.pem", "--json")
	if r.exit != 0 {
		t.Fatalf("nonexistent token exit = %d, want 0 (no failure, no false deny): stdout %q", r.exit, r.stdout)
	}
}

// PRESERVE: an absolute token naming the repo root itself is allowed (the
// root is not a file inside the boundary).
func TestGuardPreToolAbsoluteRepoRootTokenAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "ls "+repo, "--json")
	if r.exit != 0 {
		t.Fatalf("absolute repo-root token exit = %d, want 0: stdout %q", r.exit, r.stdout)
	}
}

// PRESERVE: deny_commands still denies when the path side would allow.
func TestGuardPreToolDenyCommandWithCleanPaths(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// origin/main name no denied path; the command side must still deny.
	r := runPreTool(t, bin, repo, env, "git push --force origin main", "--json")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected exactly the command-side violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "deny_command" || v["boundary"] != "boundaries.deny_commands[0]" {
		t.Fatalf("violation wrong: %v", v)
	}
}

// ---- S50: the exact lexical rules, each falsifiable -------------------------

func TestGuardPreToolTokenRules(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	cases := []struct {
		name      string
		cmdline   string
		wantDeny  bool
		wantInput string // for deny cases: the judged repo-relative path
	}{
		{"quoted token", `"secrets/key.pem"`, true, "secrets/key.pem"},
		{"dot-slash prefix", "./secrets/key.pem", true, "secrets/key.pem"},
		{"plain relative token", "secrets/key.pem", true, "secrets/key.pem"},
		{"absolute inside repo", repo + "/secrets/key.pem", true, "secrets/key.pem"},
		{"absolute outside repo is not judged", "/etc/passwd", false, ""},
		{"flag token is not a path", "rm -rf secrets", false, ""},
		{"runtime-built path is invisible", "cat $HOME/secrets/key.pem", false, ""},
		{"command substitution is invisible", "cat $(echo secrets)/key.pem", false, ""},
		{"clean line", "go build ./...", false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := runPreTool(t, bin, repo, env, tc.cmdline, "--json")
			if tc.wantDeny {
				if r.exit != 5 {
					t.Fatalf("exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
				}
				doc := preToolJSON(t, r)
				data, _ := doc["data"].(map[string]any)
				vs, _ := data["violations"].([]any)
				if len(vs) == 0 {
					t.Fatalf("expected a violation: %v", doc)
				}
				v, _ := vs[0].(map[string]any)
				if v["input"] != tc.wantInput {
					t.Fatalf("input = %v, want %v", v["input"], tc.wantInput)
				}
			} else {
				if r.exit != 0 {
					t.Fatalf("exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
				}
			}
		})
	}
}

// ---- S51: allow verdict shape ----------------------------------------------

func TestGuardPreToolAllowEnvelope(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "go build ./...", "--json")
	if r.exit != 0 {
		t.Fatalf("pre-tool allow exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	if doc["ok"] != true {
		t.Fatalf("ok = %v on allow, want true", doc["ok"])
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data must be present on allow: %v", doc)
	}
	if data["stage"] != "pre-tool" || data["decision"] != "allow" {
		t.Fatalf("data = %v, want stage pre-tool and decision allow", data)
	}
	vs, ok := data["violations"].([]any)
	if !ok || vs == nil {
		t.Fatalf("violations must be an empty (non-null) list on allow: %v", data["violations"])
	}
	if len(vs) != 0 {
		t.Fatalf("violations = %v, want empty", vs)
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(0) {
		t.Fatalf("meta.exit_code = %v, want 0", meta["exit_code"])
	}
}

func TestGuardPreToolEmptyStdinAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "", "--json")
	if r.exit != 0 {
		t.Fatalf("empty stdin exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	if data["decision"] != "allow" {
		t.Fatalf("decision = %v, want allow", data["decision"])
	}
}

// ---- S50: the verdict declares its limits in `limits` ----------------------

func TestGuardPreToolDeclaresLimits(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "go build ./...", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	limits, ok := data["limits"].([]any)
	if !ok || len(limits) == 0 {
		t.Fatalf("data.limits must declare the gate's limits: %v", data["limits"])
	}
	joined := ""
	for _, l := range limits {
		s, _ := l.(string)
		if s == "" {
			t.Fatalf("limits entries must be non-empty strings: %v", limits)
		}
		joined += s + "\n"
	}
	// The declared limits must not imply a sandbox or a shell parser (S50).
	for _, want := range []string{"sandbox", "shell", "$VAR", "wraps"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("limits must name %q; got:\n%s", want, joined)
		}
	}
}

// ---- determinism: two runs, byte-identical (S49) ---------------------------

func TestGuardPreToolDeterministic(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, line := range []string{"kubectl apply -f deploy/prod/app.yaml", "go build ./..."} {
		r1 := runPreTool(t, bin, repo, env, line, "--json")
		r2 := runPreTool(t, bin, repo, env, line, "--json")
		if r1.exit != r2.exit || r1.stdout != r2.stdout || r1.stderr != r2.stderr {
			t.Fatalf("pre-tool not deterministic for %q:\n%+v\n%+v", line, r1, r2)
		}
	}
}

// ---- nothing is executed: sentinel file must not appear (S49, invariant 9) -

func TestGuardPreToolExecutesNothing(t *testing.T) {
	bin := faustBin(t)
	// A manifest whose deny_commands would catch the command if the gate ran.
	manifest := `version: 1
name: demo
short: demo
purpose: Pre-tool execution-free gate test.
path: "."
boundaries:
  deny_commands:
    - "touch"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	sentinel := filepath.Join(repo, "pretool_sentinel.txt")

	before := snapshot(t, repo)
	r := runPreTool(t, bin, repo, env, "touch pretool_sentinel.txt", "--json")
	after := snapshot(t, repo)

	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("the command line was EXECUTED: sentinel file exists")
	}
	if len(before) != len(after) {
		t.Fatalf("pre-tool wrote files: before %d, after %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("pre-tool changed %q", k)
		}
	}
}

// ---- S53: no flag-based escape ----------------------------------------------

func TestGuardPreToolNoFlagEscape(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// --force is not a guard flag at all: the verdict has no escape hatch.
	r := runPreTool(t, bin, repo, env, "git push --force origin main", "--json", "--force")
	if r.exit != 1 {
		t.Fatalf("--force with pre-tool exit = %d, want 1 (usage; S53: no flag escape)", r.exit)
	}
	r = runPreTool(t, bin, repo, env, "git push --force origin main", "--allow")
	if r.exit != 1 {
		t.Fatalf("--allow with pre-tool exit = %d, want 1 (usage; S53)", r.exit)
	}
	// The only way to change the verdict is the committed manifest: a repo
	// without the boundary allows the same line.
	openRepo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: No boundaries.
path: "."
`)
	r = runPreTool(t, bin, openRepo, env, "git push --force origin main", "--json")
	if r.exit != 0 {
		t.Fatalf("no-boundary repo exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
}

// ---- text mode: one line per violation with rule, pattern, input, field ----

func TestGuardPreToolTextMode(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "kubectl apply -f deploy/prod/app.yaml")
	if r.exit != 5 {
		t.Fatalf("text deny exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
	if len(lines) != 3 { // one summary + one line per violation (2)
		t.Fatalf("text mode must be one line per violation, got %d lines: %q", len(lines), r.stdout)
	}
	for _, want := range []string{
		"deny_command", "kubectl apply", "boundaries.deny_commands[1]",
		"deny_path", "deploy/prod/app.yaml", "boundaries.deny_paths[2]",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("text mode must carry %q: %q", want, r.stdout)
		}
	}

	r = runPreTool(t, bin, repo, env, "go build ./...")
	if r.exit != 0 {
		t.Fatalf("text allow exit = %d, want 0 (stdout: %q)", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "allow") {
		t.Fatalf("text allow must say allow: %q", r.stdout)
	}
}

// ---- S52: pre-tool does not move the other surfaces -------------------------

func TestGuardPreToolUnknownStageMessageNamesAllStages(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-merge"}, "test")
	if r.exit != 1 {
		t.Fatalf("unknown stage exit = %d, want 1", r.exit)
	}
	for _, want := range []string{"pre-commit", "pre-push", "pre-tool"} {
		if !strings.Contains(r.stderr, want) {
			t.Fatalf("unknown-stage message must name %q: %q", want, r.stderr)
		}
	}

	// The help text describes the same option and must not lie about it:
	// it has to name pre-tool and say what it does (help text that omits
	// an option is the same defect class as an unknown-stage message that
	// does not list it).
	h := runIn(t, bin, repo, env, "--help")
	if h.exit != 0 {
		t.Fatalf("--help exit = %d (stdout: %q)", h.exit, h.stdout)
	}
	if !strings.Contains(h.stdout, "pre-tool") {
		t.Fatalf("help must name the pre-tool stage: %q", h.stdout)
	}
	if !strings.Contains(h.stdout, "both boundary sides") {
		t.Fatalf("help must say pre-tool judges both boundary sides: %q", h.stdout)
	}
	if !strings.Contains(h.stdout, "command line from stdin") {
		t.Fatalf("help must say pre-tool reads one command line from stdin: %q", h.stdout)
	}
}

func TestGuardPreToolHookMutuallyExclusive(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuard(t, bin, repo, env, []string{"guard", "--hook", "git", "--stage", "pre-tool"}, "")
	if r.exit != 1 {
		t.Fatalf("--hook with --stage pre-tool exit = %d, want 1 (mutually exclusive)", r.exit)
	}
}

func TestGuardPreToolManifestGate(t *testing.T) {
	bin := faustBin(t)
	env := runtimeEnv(t)

	// Missing manifest: exit 3, same gate as every other guard mode.
	repo := fixtureRepo(t, "")
	r := runPreTool(t, bin, repo, env, "go build ./...")
	if r.exit != 3 {
		t.Fatalf("missing manifest exit = %d, want 3", r.exit)
	}

	// Invalid manifest: exit 2.
	bad := fixtureRepo(t, strings.Replace(guardManifest, "boundaries:", "bogus_field:\n  x: 1\nboundaries:", 1))
	r = runPreTool(t, bin, bad, env, "go build ./...")
	if r.exit != 2 {
		t.Fatalf("invalid manifest exit = %d, want 2 (stdout: %q)", r.exit, r.stdout)
	}
}