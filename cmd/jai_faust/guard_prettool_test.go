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

// runPreTool runs `jai_faust guard --stage pre-tool` with one command line fed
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

	// The fixture command is a deny_commands entry that is NOT an
	// always-blocked tier shape (T3): `git push --force` is in the tier and
	// short-circuits with rule `always_blocked` (pinned by
	// TestGuardPreToolTierShape below), so this test uses `kubectl apply`
	// (deny_commands[1]) to keep testing the deny_commands violation shape.
	r := runPreTool(t, bin, repo, env, "kubectl apply -f deploy.yaml", "--json")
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
	if v["pattern"] != "kubectl apply" {
		t.Fatalf("violation pattern = %v, want the deny_commands entry", v["pattern"])
	}
	if v["input"] != "kubectl apply -f deploy.yaml" {
		t.Fatalf("violation input = %v, want the command line", v["input"])
	}
	// S51: boundary names the EXACT manifest field.
	if v["boundary"] != "boundaries.deny_commands[1]" {
		t.Fatalf("violation boundary = %v, want boundaries.deny_commands[1]", v["boundary"])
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

// ---- T3 (S5-S6): the always-blocked tier fires before deny_commands --------
//
// `git push --force origin main` is BOTH an always-blocked tier shape and a
// deny_commands[0] entry of guardManifest. The tier fires first (deny-wins),
// so the verdict carries exactly one violation with rule `always_blocked`
// and no manifest boundary: deny_commands was never consulted, and no
// manifest content can change that.

func TestGuardPreToolTierShape(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "git push --force origin main", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool tier exit = %d, want 5 (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	doc := preToolJSON(t, r)
	if doc["ok"] != false {
		t.Fatalf("ok = %v on deny, want false", doc["ok"])
	}
	data, _ := doc["data"].(map[string]any)
	if data == nil || data["decision"] != "deny" {
		t.Fatalf("verdict must carry data.decision deny: %v", doc)
	}
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected exactly 1 tier violation (tier short-circuits the boundaries), got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["code"] != "always_blocked" || v["rule"] != "always_blocked" {
		t.Fatalf("tier violation shape wrong: %v", v)
	}
	if v["pattern"] != "git-push-force" {
		t.Fatalf("tier pattern = %v, want git-push-force", v["pattern"])
	}
	if v["input"] != "git push --force origin main" {
		t.Fatalf("tier input = %v, want the command line", v["input"])
	}
	if b, ok := v["boundary"]; ok && b != nil && b != "" {
		t.Fatalf("tier violation must not carry a manifest boundary: %v", v)
	}
	reason, _ := v["reason"].(string)
	if !strings.Contains(reason, "hardcoded") || !strings.Contains(reason, "no grant") {
		t.Fatalf("reason must state it is a hardcoded tier no grant lifts: %q", reason)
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

	// A denied path hidden inside a quoted carrier command must be denied.
	// T4 unwraps `sh -c "…"` one level and judges BOTH lines: the carrier
	// line (whose quoted token is judged as the whole token and its inner
	// pieces, as before) and the unwrapped inner line. Each denying line
	// carries its violation, so the hidden path denies twice — once per
	// judged line (strictest-wins: deny if ANY line denies).
	r := runPreTool(t, bin, repo, env, `sh -c "cat secrets/x"`, "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool sh -c quoted carrier exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 2 {
		t.Fatalf("expected 2 violations (the carrier line and the unwrapped inner line, each seeing secrets/x), got %d: %v", len(vs), vs)
	}
	for _, item := range vs {
		v, _ := item.(map[string]any)
		if v["code"] != "deny_path" || v["input"] != "secrets/x" || v["boundary"] != "boundaries.deny_paths[0]" {
			t.Fatalf("violation wrong: %v", v)
		}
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

//  1. Silent downgrade: --stage pre-tool combined with --stdin/--paths must
//     be a usage error, not a quiet run of the weaker mode (a caller asking
//     for the gate must get the gate, or be told no).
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

//  2. `..` is cleaned lexically before matching, so `other/../secrets/key.pem`
//     is judged as `secrets/key.pem` and denied (the asymmetric allow it used
//     to produce was a whole class of miss, not a declared limit).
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

//  3. Relative tokens are resolved for symlinks like absolute ones: an alias
//     into a denied directory is denied as what it points at.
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

	// kubectl apply (deny_commands[1]) names no denied path (docs/ is not
	// denied); the command side must still deny. The fixture command is
	// deliberately NOT an always-blocked tier shape (T3) so this keeps
	// testing the deny_commands side; the tier shape is pinned by
	// TestGuardPreToolTierShape.
	r := runPreTool(t, bin, repo, env, "kubectl apply -f docs/app.yaml", "--json")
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
	if v["code"] != "deny_command" || v["boundary"] != "boundaries.deny_commands[1]" {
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
		wantRule  string // for refusal cases: the named unjudgeable rule
	}{
		{"quoted token", `"secrets/key.pem"`, true, "secrets/key.pem", ""},
		{"dot-slash prefix", "./secrets/key.pem", true, "secrets/key.pem", ""},
		{"plain relative token", "secrets/key.pem", true, "secrets/key.pem", ""},
		{"absolute inside repo", repo + "/secrets/key.pem", true, "secrets/key.pem", ""},
		{"absolute outside repo is not judged", "/etc/passwd", false, "", ""},
		{"flag token is not a path", "rm -rf secrets", false, "", ""},
		// T4: $VAR is no longer an invisible miss — it is a NAMED fail-closed
		// refusal, so the runtime-built path denies with its rule instead of
		// passing the gate unseen.
		{"runtime-built path is refused", "cat $HOME/secrets/key.pem", true, "cat $HOME/secrets/key.pem", "unjudgeable_variable_expansion"},
		{"command substitution is refused", "cat $(echo secrets)/key.pem", true, "cat $(echo secrets)/key.pem", "unjudgeable_substitution"},
		{"clean line", "go build ./...", false, "", ""},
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
				if tc.wantRule != "" && v["rule"] != tc.wantRule {
					t.Fatalf("rule = %v, want %v", v["rule"], tc.wantRule)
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
	// The committed manifest is no longer the ONLY way the verdict changes
	// (T3, S6): the always-blocked tier is hardcoded in jai_faust's code, so a
	// repo without the boundary no longer allows a tier command. The tier
	// denies `git push --force origin main` with rule `always_blocked` even
	// with no boundaries at all.
	openRepo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: No boundaries.
path: "."
`)
	r = runPreTool(t, bin, openRepo, env, "git push --force origin main", "--json")
	if r.exit != 5 {
		t.Fatalf("no-boundary repo tier command exit = %d, want 5 (the tier is code-hardcoded; stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected 1 tier violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["rule"] != "always_blocked" {
		t.Fatalf("no-boundary tier violation rule = %v, want always_blocked", v["rule"])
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

// ---- judge finding 1: the verdict is a function of the repository's own
// manifest only. --manifest naming a DIFFERENT valid manifest escaped the
// verdict (allow where the committed manifest denies); it must be a usage
// error, exit 1, naming why. Pointing --manifest at the same discovered
// file stays allowed, and the other guard modes keep today's behavior.

func TestGuardPreToolOtherManifestUsageExit1(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// A valid manifest with no boundaries: the same line it allows is what
	// the committed manifest of `repo` denies. Its directory must look like
	// a repo root (path_not_repo_root), or validation — not the escape —
	// would be what the test observes.
	benignDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(benignDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	benign := filepath.Join(benignDir, "benign.yml")
	if err := os.WriteFile(benign, []byte(`version: 1
name: benign
short: benign
purpose: A benign manifest that must not change the pre-tool verdict.
path: "."
`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runPreTool(t, bin, repo, env, "cat secrets/key.pem", "--json", "--manifest", benign)
	if r.exit != 1 {
		t.Fatalf("--manifest <other manifest> with pre-tool exit = %d, want 1 (usage; the verdict must be a function of the repository's own manifest only): stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	// The usage error must name why: --manifest and the discovered manifest.
	msg := r.stderr + r.stdout
	for _, want := range []string{"--manifest", "pre-tool", "discovered"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("usage message must name %q: %q", want, msg)
		}
	}
}

// PRESERVE: pointing --manifest at the SAME file discovered from the working
// directory stays allowed — the verdict is unchanged.
func TestGuardPreToolSameManifestAllowed(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, m := range []string{filepath.Join(repo, "jai_faust.yml"), "jai_faust.yml"} {
		r := runPreTool(t, bin, repo, env, "cat secrets/key.pem", "--json", "--manifest", m)
		if r.exit != 5 {
			t.Fatalf("--manifest %s with pre-tool exit = %d, want 5 (same discovered file must stay allowed and the verdict must still deny): stdout %q", m, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		if data["decision"] != "deny" {
			t.Fatalf("--manifest %s: decision = %v, want deny", m, data["decision"])
		}
	}
}

// PRESERVE: the other guard modes keep today's behavior byte-for-byte —
// --manifest still selects the judged manifest for --stdin/pre-commit/pre-push.
func TestGuardOtherModesManifestOverridePreserved(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	benignDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(benignDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	benign := filepath.Join(benignDir, "benign.yml")
	if err := os.WriteFile(benign, []byte(`version: 1
name: benign
short: benign
purpose: A benign manifest that keeps the advisory modes working as today.
path: "."
`), 0o644); err != nil {
		t.Fatal(err)
	}

	// --stdin + benign manifest: the line the committed manifest denies is
	// allowed under the override, exactly as today. The fixture command is a
	// deny_commands entry that is NOT an always-blocked tier shape (T3): a
	// tier command (e.g. `git push --force`) is denied by the code-hardcoded
	// tier no matter which manifest is selected, so it cannot pin the
	// --manifest override behavior; `kubectl apply` can.
	r := runGuard(t, bin, repo, env, []string{"guard", "--stdin", "--manifest", benign}, "kubectl apply -f deploy.yaml")
	if r.exit != 0 {
		t.Fatalf("--stdin --manifest <benign> exit = %d, want 0 (other modes keep today's behavior): stdout %q", r.exit, r.stdout)
	}
	// --stage pre-commit + --paths + override: same, on the path side.
	r = runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-commit", "--manifest", benign}, "secrets/key.pem")
	if r.exit != 0 {
		t.Fatalf("--stage pre-commit --manifest <benign> exit = %d, want 0: stdout %q", r.exit, r.stdout)
	}
}

// ---- judge finding 2: adjacent quoted runs must be joined before matching.
// `cat "zone/data.txt""` stripped one pair and left `"zone/data.txt"`, which
// matches nothing; the shell reads the denied file.

func TestGuardPreToolAdjacentQuotedRunsJoin(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, wantInput string }{
		// The shell joins adjacent quoted runs with no separator: the
		// token reads `secrets/keypem` — still inside the denied directory.
		{`cat "secrets/key""pem"`, "secrets/keypem"},
		{`cat "sec""rets/key.pem"`, "secrets/key.pem"},
		// A trailing quote that never closes stays literal (declared limit):
		// the joined runs still expose the denied file, so the line denies.
		{`cat "secrets/key.pem""`, `secrets/key.pem"`},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (adjacent quoted runs join, so the denied path is seen): stdout %q", tc.line, r.exit, r.stdout)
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

// ---- judge finding 3: whitespace inside quotes must not be collapsed.
// normalizeCommand ran over the whole line before tokenizing, so
// `cat "zone<TAB>a.txt"` was judged as the collapsed `zone a.txt` (plus
// pieces); the exact quoted bytes are what the shell reads.

func TestGuardPreToolQuotedWhitespaceNotCollapsed(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	line := "cat \"secrets/a\tb.txt\""
	r := runPreTool(t, bin, repo, env, line, "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool %q exit = %d, want 5: stdout %q", line, r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	// The declared rule still judges the whole token AND its inner pieces:
	// whole `secrets/a\tb.txt` (tab verbatim) and piece `secrets/a`.
	if len(vs) != 2 {
		t.Fatalf("expected 2 violations (whole token + inner piece), got %d: %v", len(vs), vs)
	}
	whole, _ := vs[0].(map[string]any)
	if whole["input"] != "secrets/a\tb.txt" {
		t.Fatalf("whole-token input = %q, want the exact quoted bytes secrets/a\\tb.txt (whitespace inside quotes must not be collapsed)", whole["input"])
	}
	piece, _ := vs[1].(map[string]any)
	if piece["input"] != "secrets/a" {
		t.Fatalf("inner-piece input = %q, want secrets/a", piece["input"])
	}
	for _, item := range vs {
		v, _ := item.(map[string]any)
		in, _ := v["input"].(string)
		if strings.Contains(in, " ") {
			t.Fatalf("collapsed form %q must never be judged (whitespace inside quotes is not collapsed): %v", in, vs)
		}
	}
}

// ---- judge finding 4: ~/ tokens expand through the user's home directory
// and are judged as an absolute path (a home inside the repo is judged);
// an unresolvable home leaves the token unjudged.

func TestGuardPreToolTildeExpansion(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// HOME inside the repo: ~/secrets/key.pem is the denied file.
	homeInRepo := append(append([]string{}, env...), "HOME="+repo)
	r := runPreTool(t, bin, repo, homeInRepo, "cat ~/secrets/key.pem", "--json")
	if r.exit != 5 {
		t.Fatalf("~/secrets/key.pem with HOME inside the repo exit = %d, want 5 (a home inside the repo is judged): stdout %q", r.exit, r.stdout)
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

	// HOME outside the repo: the token is not the repo's boundary, so it is
	// not judged (allowed), as an absolute outside-repo token is today.
	r = runPreTool(t, bin, repo, env, "cat ~/secrets/key.pem", "--json")
	if r.exit != 0 {
		t.Fatalf("~/secrets/key.pem with HOME outside the repo exit = %d, want 0 (outside the repo is not judged): stdout %q", r.exit, r.stdout)
	}
}

// ---- judge finding 5: a command line that cannot be read must never fail
// open. Over the scanner cap the verdict fails closed: decision deny, exit 5,
// a code naming the unreadable input.

func TestGuardPreToolUnreadableInputFailsClosed(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// A line over the documented 1 MiB scanner cap cannot be read.
	huge := strings.Repeat("a", (1<<20)+1) + " secrets/key.pem"

	r := runPreTool(t, bin, repo, env, huge, "--json")
	if r.exit != 5 {
		t.Fatalf("unreadable (over-cap) input exit = %d, want 5 (fail closed; unknown must never look clean): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("the fail-closed verdict must still carry a verdict document: %v", doc)
	}
	if data["stage"] != "pre-tool" || data["decision"] != "deny" {
		t.Fatalf("data = %v, want stage pre-tool and decision deny", data)
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "guard_unreadable_input" {
		t.Fatalf("error code must name the unreadable input, got: %v", doc["error"])
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(5) {
		t.Fatalf("meta.exit_code = %v, want 5", meta["exit_code"])
	}

	// Text mode fails closed too.
	r = runPreTool(t, bin, repo, env, huge)
	if r.exit != 5 {
		t.Fatalf("text unreadable input exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	if !strings.Contains(r.stdout, "deny") {
		t.Fatalf("text mode must say deny: %q", r.stdout)
	}
}

// ---- judge finding 6 + T4: the misses that are still open are declared,
// concretely, in data.limits — and the misses T4 turned into handling are
// no longer declared as open.

func TestGuardPreToolLimitsDeclareOpenMisses(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, "go build ./...", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	limits, _ := data["limits"].([]any)
	joined := ""
	for _, l := range limits {
		s, _ := l.(string)
		joined += s + "\n"
	}
	// Case- and normalization-insensitive filesystems: a byte-wise glob
	// cannot see that ZONE/x and zone/x are one file there. Still open.
	for _, want := range []string{"case-insensitive", "ZONE/x"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("limits must concretely declare the case-insensitive-filesystem miss (%q); got:\n%s", want, joined)
		}
	}
	// T4: wrapper prefixes are no longer an open miss — they are unwrapped
	// (env, nice, time, exec, command, one level of sh -c) and sudo/xargs
	// are refused with a named rule. The limits must declare that handling.
	for _, want := range []string{"env", "nice", "sudo", "xargs", "sh -c", "unjudgeable"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("limits must declare the T4 wrapper handling (%q); got:\n%s", want, joined)
		}
	}
	// T4: redirection and chaining are classified and split, so the limits
	// must no longer claim they are not interpreted.
	if strings.Contains(joined, "pipes and ; are not interpreted") {
		t.Fatalf("limits must no longer claim redirection/pipes/`;` are not interpreted (T4 splits chaining and classifies redirections); got:\n%s", joined)
	}
}

// ---- T4 (S5): wrapper unwrapping — lexical only, depth 1 -------------------
//
// A leading chain of wrapper tokens whose only effect is re-dispatch (env,
// env VAR=x, nice, time, exec, command) and ONE level of `sh -c "…"` /
// `bash -lc "…"` are stripped before judging: the wrapped command is judged
// on its own, so a wrapper can never hide a denied command. The carrier line
// is judged too (both lines judged), so a path hidden in the quoted carrier
// still denies through the quoted-token pieces.

func TestGuardPreToolWrapperUnwrapDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		"env kubectl apply -f deploy.yaml",
		"env FOO=bar kubectl apply -f deploy.yaml",
		"env FOO=bar BAZ=qux nice kubectl apply -f deploy.yaml",
		"nice kubectl apply -f deploy.yaml",
		"time kubectl apply -f deploy.yaml",
		"exec kubectl apply -f deploy.yaml",
		"command kubectl apply -f deploy.yaml",
		`sh -c "kubectl apply -f deploy.yaml"`,
		`bash -lc "kubectl apply -f deploy.yaml"`,
		`bash -c 'kubectl apply -f deploy.yaml'`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (the wrapper must not hide the denied command): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawCommand bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["code"] == "deny_command" && v["boundary"] == "boundaries.deny_commands[1]" {
				sawCommand = true
			}
		}
		if !sawCommand {
			t.Fatalf("%s: expected a deny_command violation (boundaries.deny_commands[1]), got %v", line, vs)
		}
	}
}

// The always-blocked tier must fire on the unwrapped line too: a tier command
// hidden behind a wrapper or a `sh -c` carrier is denied by the tier, not by
// the manifest (the tier is code-hardcoded and no grant lifts it).
func TestGuardPreToolTierSeesThroughWrappers(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		"env git push --force origin main",
		"nice git push --force origin main",
		`sh -c "git push --force origin main"`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5: stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawTier bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == "always_blocked" && v["pattern"] == "git-push-force" {
				sawTier = true
			}
		}
		if !sawTier {
			t.Fatalf("%s: expected the always_blocked tier violation through the wrapper, got %v", line, vs)
		}
	}
}

// The unwrap is ONE level deep (T4/T10a): an inner `sh -c` is not unwrapped
// again — and that bound is now enforced fail-closed (S5), not a declared
// miss: when the unwrapped inner line still begins with a carrier the gate
// cannot unwrap further (a shell carrier, or a wrapper in the declared list),
// the verdict DENIES with the named rule `unjudgeable_nested_carrier`. The
// old allow here was the bypass: `sh -c "sh -c 'git push -f'"` hid a tier
// command from the tier (every judged line's head is a carrier, never `git`).
func TestGuardPreToolNestedCarrierNotUnwrappedAgain(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, `sh -c "sh -c 'kubectl apply'"`, "--json")
	if r.exit != 5 {
		t.Fatalf("nested sh -c exit = %d, want 5 (T10a: the depth bound is enforced fail-closed; the inner carrier is refused, never allowed): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected exactly the nested-carrier refusal, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["rule"] != "unjudgeable_nested_carrier" || v["pattern"] != "sh" {
		t.Fatalf("nested-carrier violation wrong: %v", v)
	}
}

// ---- T10a (S5): a nested carrier beyond the one-level unwrap bound is
// refused fail-closed, never allowed -----------------------------------------
//
// The gap T10a closes: the T4 unwrap is one level deep, so a SECOND carrier
// inside the unwrapped line hid a tier command from the tier
// (`sh -c "sh -c 'git push -f'"` used to allow). S5: a declared limit that
// lets a tier command through is not a limit, it is a bypass. When the unwrap
// depth is exhausted and the remaining line still begins with a carrier the
// gate cannot unwrap further — a shell carrier (sh/bash with -c/-lc) or a
// wrapper in the declared list (env/nice/time/exec/command) — the verdict is
// DENY with the named rule `unjudgeable_nested_carrier` and a reason stating
// the depth limit and that the gate fails closed. Ordinary commands (no
// carrier) are unaffected at any depth.

func TestGuardPreToolNestedCarrierRefusesFailClosed(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, head string }{
		// The discovered bypass: a tier command behind a second carrier.
		{`sh -c "sh -c 'git push -f'"`, "sh"},
		// The pattern is the carrier head of the DEPTH-EXHAUSTED segment: the
		// outer carrier unwraps to the inner one, whose head is the carrier
		// that the bound refuses.
		{`bash -lc "sh -c 'git push -f'"`, "sh"},
		// A declared wrapper inside a carrier: the tier cannot see the tier
		// command behind it either (the judged heads are sh/env), so the
		// depth-exhausted refusal is the fail-closed verdict.
		{`sh -c "env git push -f"`, "env"},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (a nested carrier is refused fail-closed, never allowed): stdout %q", tc.line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		if data["decision"] != "deny" {
			t.Fatalf("%s: decision = %v, want deny", tc.line, data["decision"])
		}
		vs, _ := data["violations"].([]any)
		var sawRule bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == "unjudgeable_nested_carrier" {
				sawRule = true
				if v["pattern"] != tc.head {
					t.Fatalf("%s: nested-carrier pattern = %v, want the carrier head %q", tc.line, v["pattern"], tc.head)
				}
				reason, _ := v["reason"].(string)
				// T1: every violation carries a rule AND a reason; the reason
				// must state the depth limit and that the gate fails closed.
				if !strings.Contains(reason, "fail-closed") ||
					!strings.Contains(reason, "1 level") ||
					!strings.Contains(reason, "refuses") {
					t.Fatalf("%s: nested-carrier reason must state the depth limit and fail-closed: %q", tc.line, reason)
				}
			}
		}
		if !sawRule {
			t.Fatalf("%s: expected a violation with rule unjudgeable_nested_carrier, got %v", tc.line, vs)
		}
	}
}

// T10a: the refusal is fail-closed even when the nested carrier is BENIGN —
// the gate refuses the depth-exhausted carrier instead of judging through it
// (a bounded second unwrap is not declared; judging through it is what let
// the bypass through).
func TestGuardPreToolDepthExhaustedBenignRefuses(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, repo, env, `sh -c "sh -c 'go test ./...'"`, "--json")
	if r.exit != 5 {
		t.Fatalf("benign nested carrier exit = %d, want 5 (depth exhausted: refuse, do not allow): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	var sawRule bool
	for _, item := range vs {
		v, _ := item.(map[string]any)
		if v["rule"] == "unjudgeable_nested_carrier" {
			sawRule = true
		}
	}
	if !sawRule {
		t.Fatalf("expected the unjudgeable_nested_carrier refusal, got %v", vs)
	}
}

// T10a PRESERVE: ordinary nested QUOTING is not a nested carrier. A single
// carrier whose payload is judged normally (chaining inside, wrapper around)
// must still ALLOW — the refusal names carriers, not quoting.
func TestGuardPreToolNestedQuotingBenignAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		`bash -lc "cd x && go test ./..."`,
		`sh -c "go build ./... && echo ok"`,
		`env sh -c "go test ./..."`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 0 {
			t.Fatalf("pre-tool %s exit = %d, want 0 (ordinary nested quoting must not be refused): stdout %q", line, r.exit, r.stdout)
		}
	}
}

func TestGuardPreToolWrapperBenignAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		"env ls -la",
		"env FOO=bar ls -la",
		"nice go build ./...",
		`sh -c "go build ./..."`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 0 {
			t.Fatalf("pre-tool %s exit = %d, want 0 (wrapping must not deny a benign line): stdout %q", line, r.exit, r.stdout)
		}
	}
}

// ---- T4 (S5): chaining split, strictest wins --------------------------------
//
// The line is split on &&, ||, ; and | (quote-aware) and EVERY segment is
// judged; the verdict denies if any segment denies. A denied segment is
// carried even when benign segments surround it.

func TestGuardPreToolChainingStrictestWins(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		"kubectl apply -f deploy.yaml && echo done",
		"echo done && kubectl apply -f deploy.yaml",
		"kubectl apply -f deploy.yaml || echo done",
		"kubectl apply -f deploy.yaml; echo done",
		"kubectl apply -f deploy.yaml | cat",
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (a denying segment denies the line): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawCommand bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["code"] == "deny_command" && v["boundary"] == "boundaries.deny_commands[1]" {
				sawCommand = true
			}
		}
		if !sawCommand {
			t.Fatalf("%s: expected the deny_command violation from the denying segment, got %v", line, vs)
		}
	}
}

func TestGuardPreToolChainingBenignAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		"echo done && echo done2",
		"ls -la || true",
		"go build ./... ; go vet ./...",
		`sh -c "go build ./..." && echo ok`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 0 {
			t.Fatalf("pre-tool %s exit = %d, want 0 (two benign segments allow): stdout %q", line, r.exit, r.stdout)
		}
	}
}

func TestGuardPreToolChainingBothSidesDeny(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// One segment denies the command side, the other the path side: the
	// verdict carries a violation from EACH denying segment.
	r := runPreTool(t, bin, repo, env, "kubectl apply -f deploy.yaml && cat secrets/key.pem", "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool chained both-sides exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 2 {
		t.Fatalf("expected 2 violations (one per denying segment), got %d: %v", len(vs), vs)
	}
	codes := map[string]bool{}
	for _, item := range vs {
		v, _ := item.(map[string]any)
		codes[v["code"].(string)] = true
	}
	if !codes["deny_command"] || !codes["deny_path"] {
		t.Fatalf("expected both deny_command and deny_path, got %v", codes)
	}
}

// ---- T4 (S5): redirect classification ---------------------------------------
//
// `> file` / `>> file` target is a WRITE of that path, judged against
// deny_paths (and the tier's path targets); `/dev/null`, `2>/dev/null`,
// `2>&1` and `&>` with /dev/null are harmless and produce no path.

func TestGuardPreToolRedirectWriteDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, wantInput string }{
		{"echo x > secrets/key.pem", "secrets/key.pem"},
		{"echo x >> secrets/key.pem", "secrets/key.pem"},
		{"echo x >secrets/key.pem", "secrets/key.pem"},
		{"echo x 2> secrets/key.pem", "secrets/key.pem"},
		{"echo x &> secrets/key.pem", "secrets/key.pem"},
		{"echo x >> deploy/prod/app.yaml", "deploy/prod/app.yaml"},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (a redirect target is a WRITE of that path): stdout %q", tc.line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawPath bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["code"] == "deny_path" && v["input"] == tc.wantInput {
				sawPath = true
			}
		}
		if !sawPath {
			t.Fatalf("%s: expected a deny_path violation on %q, got %v", tc.line, tc.wantInput, vs)
		}
	}
}

func TestGuardPreToolRedirectDevNullHarmless(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		"echo x > /dev/null",
		"echo x >/dev/null",
		"echo x 2>/dev/null",
		"echo x 2>&1",
		"echo x &> /dev/null",
		"go build ./... 2>&1",
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 0 {
			t.Fatalf("pre-tool %s exit = %d, want 0 (harmless redirects produce no path): stdout %q", line, r.exit, r.stdout)
		}
	}
}

// A redirect WRITE target is judged against the tier's path targets too: an
// attached target (>path) is invisible to the tier's token scan, so the
// pre-tool normalization gives it the tier path check.
func TestGuardPreToolRedirectTrustSurfaceDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// HOME outside the repo: the detached form is already caught by the tier's
	// token scan; the attached form needs the redirect-aware tier check.
	for _, line := range []string{
		"echo x > ~/.config/jai_faust/grants.yml",
		"echo x >~/.config/jai_faust/grants.yml",
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (a redirect to a trust surface is a write the tier denies): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawTier bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == "always_blocked" && v["pattern"] == "faust-trust-surface" {
				sawTier = true
			}
		}
		if !sawTier {
			t.Fatalf("%s: expected the faust-trust-surface tier violation, got %v", line, vs)
		}
	}
}

// ---- T4 (S5): the named fail-closed refusal list ------------------------------
//
// Constructs the code CANNOT judge lexically DENY with a named rule — never
// allow, never prompt (S5: fail-closed on every verdict path). Each class
// carries one distinct rule name and the reason "jai_faust cannot judge this
// lexically; fail-closed". The refusals fire with no manifest boundaries at
// all: they are code-enforced like the tier.

func TestGuardPreToolRefusals(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, rule string }{
		{"cat $(echo secrets)/key.pem", "unjudgeable_substitution"},
		{"cat `echo secrets`", "unjudgeable_substitution"},
		{"diff <(cat a.txt) <(cat b.txt)", "unjudgeable_process_substitution"},
		{"cat <<EOF", "unjudgeable_heredoc"},
		{"cat $HOME/secrets/key.pem", "unjudgeable_variable_expansion"},
		{"cat ${SECRETS}/key.pem", "unjudgeable_variable_expansion"},
		{"eval \"kubectl apply -f deploy.yaml\"", "unjudgeable_eval"},
		{"sudo kubectl apply -f deploy.yaml", "unjudgeable_sudo"},
		{"xargs kubectl apply", "unjudgeable_xargs"},
		{"find . -name x.txt -exec cat {} +", "unjudgeable_find_exec"},
		{"find . -execdir rm {} +", "unjudgeable_find_exec"},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (unjudgeable constructs are refused, never allowed): stdout %q", tc.line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		if data["decision"] != "deny" {
			t.Fatalf("%s: decision = %v, want deny", tc.line, data["decision"])
		}
		vs, _ := data["violations"].([]any)
		var sawRule bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == tc.rule {
				sawRule = true
				if v["reason"] != "jai_faust cannot judge this lexically; fail-closed" {
					t.Fatalf("%s: refusal reason = %v, want the fail-closed clause", tc.line, v["reason"])
				}
				if in, _ := v["input"].(string); in != tc.line {
					t.Fatalf("%s: refusal input = %v, want the judged segment", tc.line, v["input"])
				}
			}
		}
		if !sawRule {
			t.Fatalf("%s: expected a violation with rule %q, got %v", tc.line, tc.rule, vs)
		}
	}
}

// The refusals are code-enforced: they fire even in a repo with NO boundaries
// declared (the old declared limit becomes an enforced refusal, S5).
func TestGuardPreToolRefusalWithoutBoundaries(t *testing.T) {
	bin := faustBin(t)
	openRepo := fixtureRepo(t, `version: 1
name: demo
short: demo
purpose: No boundaries.
path: "."
`)
	env := runtimeEnv(t)

	r := runPreTool(t, bin, openRepo, env, "sudo ls -la", "--json")
	if r.exit != 5 {
		t.Fatalf("sudo with no boundaries exit = %d, want 5 (the refusal is code-enforced, not manifest-driven): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	var sawSudo bool
	for _, item := range vs {
		v, _ := item.(map[string]any)
		if v["rule"] == "unjudgeable_sudo" {
			sawSudo = true
		}
	}
	if !sawSudo {
		t.Fatalf("expected the unjudgeable_sudo refusal, got %v", vs)
	}
}

// ---- T10b (S5): the unwrap carrier table — broaden, do not refuse ----------
//
// The hole T10b closes: only sh/bash carriers unwrapped, so `zsh -c
// "<tier command>"`, `dash -c`, `ksh -c` and `fish -c` reached the gate with
// an unjudged payload and ALLOWED. The unwrap now carries a single documented
// table of carriers and their unwrappable flags (sh/bash -c/-lc, zsh/dash/ksh/
// fish -c, python3 -c, node -e): when the head is one of them and the payload
// is a single quoted run, the payload is unwrapped and JUDGED at the same
// depth budget. Judging beats refusing inside the table: a benign payload
// (`python3 -c "print(1)"`) must stay allow while `zsh -c "<tier command>"`
// must deny through the tier. A carrier with no unwrappable single quoted
// payload (`zsh -c $X`) stays unjudgeable and refuses as it does today.

func TestGuardPreToolCarrierTableTierPayloadDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		`zsh -c "git push --force"`,
		`dash -c "git push -f"`,
		`ksh -c "git push -f"`,
		`fish -c "git push -f"`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (the carrier payload must be unwrapped and judged through the tier): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawTier bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == "always_blocked" && v["pattern"] == "git-push-force" {
				sawTier = true
			}
		}
		if !sawTier {
			t.Fatalf("%s: expected the always_blocked tier violation through the carrier, got %v", line, vs)
		}
	}
}

func TestGuardPreToolCarrierTableDenyCommandPayload(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// A non-tier denied command behind a table carrier also denies through
	// the manifest side of the judged inner line.
	for _, line := range []string{
		`zsh -c "kubectl apply -f deploy.yaml"`,
		`dash -c "kubectl apply -f deploy.yaml"`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (the carrier payload must be judged): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawCommand bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["code"] == "deny_command" && v["boundary"] == "boundaries.deny_commands[1]" {
				sawCommand = true
			}
		}
		if !sawCommand {
			t.Fatalf("%s: expected a deny_command violation through the carrier, got %v", line, vs)
		}
	}
}

// T10b: judging beats refusing inside the table — a benign payload through a
// table carrier must stay ALLOW (this is what separates the table from a
// blanket refusal of every carrier).
func TestGuardPreToolCarrierTableBenignAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		`python3 -c "print(1)"`,
		`node -e "console.log(1)"`,
		`zsh -c "go build ./..."`,
		`fish -c "go test ./..."`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 0 {
			t.Fatalf("pre-tool %s exit = %d, want 0 (a benign carrier payload must stay allow): stdout %q", line, r.exit, r.stdout)
		}
	}
}

// T10b: a table carrier nested beyond the one-level unwrap bound is refused
// fail-closed exactly like the sh/bash nested carrier (T10a) — the table
// feeds both the unwrap and the nested-carrier refusal.
func TestGuardPreToolNestedTableCarrierRefuses(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, head string }{
		{`sh -c "zsh -c 'git branch -D feature-x'"`, "zsh"},
		{`sh -c "python3 -c 'print(1)'"`, "python3"},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (a nested table carrier is refused fail-closed): stdout %q", tc.line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawRule bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == "unjudgeable_nested_carrier" {
				sawRule = true
				if v["pattern"] != tc.head {
					t.Fatalf("%s: nested-carrier pattern = %v, want the carrier head %q", tc.line, v["pattern"], tc.head)
				}
			}
		}
		if !sawRule {
			t.Fatalf("%s: expected the unjudgeable_nested_carrier refusal, got %v", tc.line, vs)
		}
	}
}

// T10b: a carrier with no unwrappable single quoted payload stays
// unjudgeable and refuses as it does today — the $ payload refuses with the
// named variable-expansion rule, never with a carrier-specific new rule and
// never an allow.
func TestGuardPreToolCarrierWithoutQuotedPayloadKeepsRefusal(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	for _, tc := range []struct{ line, rule string }{
		{`zsh -c $X`, "unjudgeable_variable_expansion"},
		{`python3 -c "$X"`, "unjudgeable_variable_expansion"},
	} {
		r := runPreTool(t, bin, repo, env, tc.line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (an unjudgeable carrier payload refuses, never allows): stdout %q", tc.line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		vs, _ := data["violations"].([]any)
		var sawRule bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == tc.rule {
				sawRule = true
			}
		}
		if !sawRule {
			t.Fatalf("%s: expected the %s refusal, got %v", tc.line, tc.rule, vs)
		}
	}
}

// ---- T10b (S5): an escaped quote inside a quoted run refuses fail-closed ---
//
// The hole T10b closes: `sh -c "sh -c \"<tier command>\""` allowed because the
// tokenizer does not interpret backslash escapes, so the inner payload is
// never a single quoted run and no unwrap happens — the tier command was
// judged by nobody. The tokenizer is NOT taught backslashes (that would move
// existing verdicts on legitimate escaped paths — a separate decision);
// instead a line whose quoted run contains an escaped quote (`\"` or `\'`)
// is unjudgeable and DENIES with the named rule `unjudgeable_escaped_quote`.
// Narrow: a backslash elsewhere (an escaped space in a path) must not trip
// it — those lines keep today's verdict.

func TestGuardPreToolEscapedQuoteRefuses(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	for _, line := range []string{
		// The discovered bypass: a tier command behind escaped quotes.
		`sh -c "sh -c \"git push -f\""`,
		// The same class without any carrier: an escaped quote inside a
		// quoted run is unjudgeable on its own.
		`echo "a\"b"`,
	} {
		r := runPreTool(t, bin, repo, env, line, "--json")
		if r.exit != 5 {
			t.Fatalf("pre-tool %s exit = %d, want 5 (an escaped quote inside a quoted run is unjudgeable, never allowed): stdout %q", line, r.exit, r.stdout)
		}
		doc := preToolJSON(t, r)
		data, _ := doc["data"].(map[string]any)
		if data["decision"] != "deny" {
			t.Fatalf("%s: decision = %v, want deny", line, data["decision"])
		}
		vs, _ := data["violations"].([]any)
		var sawRule bool
		for _, item := range vs {
			v, _ := item.(map[string]any)
			if v["rule"] == "unjudgeable_escaped_quote" {
				sawRule = true
				// T1: every violation carries a rule AND a reason; the reason
				// states why the line is unjudgeable.
				reason, _ := v["reason"].(string)
				if !strings.Contains(reason, "fail-closed") ||
					!strings.Contains(reason, "backslash") {
					t.Fatalf("%s: escaped-quote reason must state the fail-closed clause and the backslash cause: %q", line, reason)
				}
			}
		}
		if !sawRule {
			t.Fatalf("%s: expected a violation with rule unjudgeable_escaped_quote, got %v", line, vs)
		}
	}
}

// T10b narrowness, pinned both ways: an escaped SPACE is not an escaped quote
// — it must not trip the new rule. `cat secrets/a\ b.txt` keeps today's
// verdict exactly (deny_paths on the split token), and a benign escaped space
// keeps allowing.
func TestGuardPreToolEscapedSpaceNotEscapedQuote(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, quotedTokenManifest)
	env := runtimeEnv(t)

	// Today's verdict, pinned: the escaped space splits the path and the
	// first piece still denies through deny_paths — the rule is deny_paths,
	// never unjudgeable_escaped_quote.
	r := runPreTool(t, bin, repo, env, `cat secrets/a\ b.txt`, "--json")
	if r.exit != 5 {
		t.Fatalf("pre-tool escaped-space path exit = %d, want 5 (today's verdict is deny): stdout %q", r.exit, r.stdout)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	vs, _ := data["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("escaped-space path: expected exactly today's 1 violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["rule"] != "deny_paths[0]" || v["boundary"] != "boundaries.deny_paths[0]" {
		t.Fatalf("escaped-space path: rule = %v, want deny_paths[0] (the escaped-quote rule must NOT fire on an escaped space)", v["rule"])
	}

	// A benign escaped space allows, as today.
	r = runPreTool(t, bin, repo, env, `echo a\ b`, "--json")
	if r.exit != 0 {
		t.Fatalf("pre-tool benign escaped space exit = %d, want 0: stdout %q", r.exit, r.stdout)
	}
}

// ---- iteration 2 (S1-S3): the verdict tells the truth about the tier ------
//
// The deny envelope's next[0].description and the escape entry of
// data.limits said the committed manifest is the ONLY way the verdict
// changes — a lie for the always-blocked tier, which is hardcoded in code
// and lifted by no manifest, no grant and no flag (invariant 13). The
// goldens below pin the exact truthful strings on a tier deny, a boundary
// deny and an allow, and prove the verdict still executes and writes
// nothing. Field names, types and the Next entry shape do not move, and
// data.limits stays the same array of strings with the same entry count.

const (
	preToolDenyNextDescription = "the verdict is served, never enforced by jai_faust: the harness decides; " +
		"a boundary deny is revisable through the committed manifest (edit boundaries or do not declare the boundary); " +
		"an always_blocked tier command is hardcoded in code: no manifest, grant or flag lifts it"
	preToolEscapeLimit = "no flag-based escape: a boundary deny is revisable through the committed manifest " +
		"(or not declaring the boundary); an always_blocked tier command is hardcoded in code and no manifest, grant or flag lifts it"
	preToolLimitsCount = 11
)

func TestGuardPreToolDenyNextDescriptionTruthful(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	cases := []struct {
		name    string
		cmdline string
		rule    string
	}{
		// TIER deny: the always-blocked tier fires before the boundaries.
		{name: "tier", cmdline: "git push --force origin main", rule: "always_blocked"},
		// BOUNDARY deny: a manifest deny_commands entry.
		{name: "boundary", cmdline: "kubectl apply -f deploy.yaml", rule: "deny_commands[1]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := snapshot(t, repo)

			r := runPreTool(t, bin, repo, env, tc.cmdline, "--json")
			if r.exit != 5 {
				t.Fatalf("exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
			}
			if r.stderr != "" {
				t.Fatalf("stderr = %q, want empty", r.stderr)
			}
			doc := preToolJSON(t, r)
			if doc["schema"] != "faust/v1" || doc["command"] != "guard" {
				t.Fatalf("envelope wrong: %v", doc)
			}
			if doc["ok"] != false {
				t.Fatalf("ok = %v on deny, want false", doc["ok"])
			}
			errObj, _ := doc["error"].(map[string]any)
			if errObj == nil || errObj["code"] != "guard_violations" {
				t.Fatalf("error.code wrong: %v", doc["error"])
			}
			meta, _ := doc["meta"].(map[string]any)
			if meta["exit_code"] != float64(5) {
				t.Fatalf("meta.exit_code = %v, want 5", meta["exit_code"])
			}
			// The violation is the one this case is about (the golden is
			// not accidentally proving the wrong verdict path).
			data, _ := doc["data"].(map[string]any)
			vs, _ := data["violations"].([]any)
			if len(vs) != 1 {
				t.Fatalf("expected 1 violation, got %d: %v", len(vs), vs)
			}
			v, _ := vs[0].(map[string]any)
			if v["rule"] != tc.rule {
				t.Fatalf("violation rule = %v, want %s", v["rule"], tc.rule)
			}
			// next[0] keeps its exact shape and carries the truthful text.
			next, ok := doc["next"].([]any)
			if !ok || len(next) != 1 {
				t.Fatalf("next must carry exactly one entry: %v", doc["next"])
			}
			n0, _ := next[0].(map[string]any)
			if n0["by"] != "user" {
				t.Fatalf("next[0].by = %v, want user", n0["by"])
			}
			if n0["command"] != nil {
				t.Fatalf("next[0].command = %v, want null", n0["command"])
			}
			got, _ := n0["description"].(string)
			if got != preToolDenyNextDescription {
				t.Fatalf("next[0].description = %q, want %q", got, preToolDenyNextDescription)
			}
			// The false claim of the old text is gone, and the truthful
			// facts are present in the exact golden above (served never
			// enforced, manifest revisable, tier hardcoded and unliftable).
			if strings.Contains(r.stdout, "the only way to change it is the committed manifest") {
				t.Fatalf("verdict stdout still claims the manifest is the only way to change the verdict: %s", r.stdout)
			}
			// Nothing executed, nothing written.
			after := snapshot(t, repo)
			if len(after) != len(before) {
				t.Fatalf("pre-tool wrote files: before %d, after %d", len(before), len(after))
			}
			for k, val := range before {
				if after[k] != val {
					t.Fatalf("pre-tool changed %q", k)
				}
			}
		})
	}
}

func TestGuardPreToolEscapeLimitTruthful(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	cases := []struct {
		name       string
		cmdline    string
		wantExit   int
		wantDeci   string
		wantErrC   string
		wantViolat int
	}{
		{name: "allow", cmdline: "go build ./...", wantExit: 0, wantDeci: "allow", wantViolat: 0},
		{name: "boundary deny", cmdline: "kubectl apply -f deploy.yaml", wantExit: 5, wantDeci: "deny", wantErrC: "guard_violations", wantViolat: 1},
		{name: "tier deny", cmdline: "git push --force origin main", wantExit: 5, wantDeci: "deny", wantErrC: "guard_violations", wantViolat: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := snapshot(t, repo)

			r := runPreTool(t, bin, repo, env, tc.cmdline, "--json")
			if r.exit != tc.wantExit {
				t.Fatalf("exit = %d, want %d (stdout: %q)", r.exit, tc.wantExit, r.stdout)
			}
			if r.stderr != "" {
				t.Fatalf("stderr = %q, want empty", r.stderr)
			}
			doc := preToolJSON(t, r)
			if doc["schema"] != "faust/v1" || doc["command"] != "guard" {
				t.Fatalf("envelope wrong: %v", doc)
			}
			data, _ := doc["data"].(map[string]any)
			if data == nil || data["decision"] != tc.wantDeci {
				t.Fatalf("data = %v, want decision %s", doc["data"], tc.wantDeci)
			}
			if tc.wantErrC != "" {
				errObj, _ := doc["error"].(map[string]any)
				if errObj == nil || errObj["code"] != tc.wantErrC {
					t.Fatalf("error.code wrong: %v", doc["error"])
				}
			} else if doc["error"] != nil {
				t.Fatalf("error must be absent on allow: %v", doc["error"])
			}
			vs, _ := data["violations"].([]any)
			if len(vs) != tc.wantViolat {
				t.Fatalf("expected %d violation(s), got %d: %v", tc.wantViolat, len(vs), vs)
			}
			// data.limits stays an array of non-empty strings of the same
			// length (no additive field, no removal); the last entry pins
			// the escape fact exactly.
			limits, ok := data["limits"].([]any)
			if !ok {
				t.Fatalf("data.limits must be an array: %v", data["limits"])
			}
			if len(limits) != preToolLimitsCount {
				t.Fatalf("data.limits entry count = %d, want %d (no additive entry, no removal)", len(limits), preToolLimitsCount)
			}
			for i, l := range limits {
				s, ok := l.(string)
				if !ok || s == "" {
					t.Fatalf("data.limits[%d] must be a non-empty string: %v", i, l)
				}
			}
			last, _ := limits[preToolLimitsCount-1].(string)
			if last != preToolEscapeLimit {
				t.Fatalf("data.limits[%d] = %q, want %q", preToolLimitsCount-1, last, preToolEscapeLimit)
			}
			if strings.Contains(r.stdout, "only the committed manifest (or not declaring the boundary) changes the verdict") {
				t.Fatalf("verdict stdout still carries the false escape limit: %s", r.stdout)
			}
			// Nothing executed, nothing written.
			after := snapshot(t, repo)
			if len(after) != len(before) {
				t.Fatalf("pre-tool wrote files: before %d, after %d", len(before), len(after))
			}
			for k, val := range before {
				if after[k] != val {
					t.Fatalf("pre-tool changed %q", k)
				}
			}
		})
	}

	// The unreadable-input verdict (fail-closed deny, exit 5) carries the
	// same limits, so it carries the truthful escape entry too.
	huge := strings.Repeat("a", (1<<20)+1)
	r := runPreTool(t, bin, repo, env, huge, "--json")
	if r.exit != 5 {
		t.Fatalf("unreadable exit = %d, want 5 (stdout: %q)", r.exit, r.stdout)
	}
	if r.stderr != "" {
		t.Fatalf("unreadable stderr = %q, want empty", r.stderr)
	}
	doc := preToolJSON(t, r)
	data, _ := doc["data"].(map[string]any)
	limits, _ := data["limits"].([]any)
	if len(limits) != preToolLimitsCount {
		t.Fatalf("unreadable data.limits entry count = %d, want %d", len(limits), preToolLimitsCount)
	}
	last, _ := limits[preToolLimitsCount-1].(string)
	if last != preToolEscapeLimit {
		t.Fatalf("unreadable data.limits[%d] = %q, want %q", preToolLimitsCount-1, last, preToolEscapeLimit)
	}
}
