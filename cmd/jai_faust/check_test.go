package main

// CLI tests for the `jai_faust check` registration envelope (faust-check-next
// T1, S1-S3): the exit-3 envelope — text, JSON error message and JSON next[] —
// must name both honest continuations instead of inviting a plain re-run that
// lands on the replay:
//
//   - after editing files, `jai_faust check` (measure and attribute in one
//     invocation);
//   - on the unchanged tree, `jai_faust check --remeasure` (a verdict against the
//     base just recorded).
//
// And the unchanged behaviour is pinned beside it: a register-then-same-tree
// re-run still exits 4 — a replay is not a green (S25.2) — with the replay and
// hole messages and every exit code byte for byte as before.

import (
	"strings"
	"testing"
)

// checkRegistrationContinuations are the fragments both continuations must
// leave in every surface of the registration envelope.
var checkRegistrationContinuations = []string{
	"after editing files",
	"`jai_faust check`",
	"unchanged tree",
	"`jai_faust check --remeasure`",
}

// TestCheckRegistrationNamesBothContinuations: the registration envelope —
// exit 3, text and JSON — names both honest continuations. The prefix the rest
// of the toolchain keys on stays, and nothing claims a verdict was compared.
func TestCheckRegistrationNamesBothContinuations(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	// Text: one line per check plus the registration line.
	text := runBaselineCLI(t, bin, repo, state, "check")
	if text.exit != 3 {
		t.Fatalf("check with no baseline exit = %d, want 3 (stdout: %q stderr: %q)", text.exit, text.stdout, text.stderr)
	}
	for _, want := range append([]string{
		"no baseline recorded for this identity",
		"registered it now with 2 check(s)",
	}, checkRegistrationContinuations...) {
		if !strings.Contains(text.stdout, want) {
			t.Fatalf("registration text = %q, want it to name %q", text.stdout, want)
		}
	}

	// JSON: the same continuations in error.message and in the next[] entry.
	// A fresh repo: the text run above already registered this one, and a
	// second invocation on the same tree replays instead of registering.
	jsonRepo := attributionRepo(t, attributionManifest)
	jsonState := t.TempDir()
	grantAllCLI(t, bin, jsonRepo, jsonState)
	j := runBaselineCLI(t, bin, jsonRepo, jsonState, "check", "--json")
	if j.exit != 3 {
		t.Fatalf("check --json with no baseline exit = %d, want 3 (stdout: %q)", j.exit, j.stdout)
	}
	env := oneEnvelope(t, j)
	errObj, _ := env["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("registration error = %v, want not_found (the code does not move)", env["error"])
	}
	msg, _ := errObj["message"].(string)
	for _, want := range checkRegistrationContinuations {
		if !strings.Contains(msg, want) {
			t.Fatalf("registration error.message = %q, want it to name %q", msg, want)
		}
	}
	next, _ := env["next"].([]any)
	if len(next) == 0 {
		t.Fatalf("registration envelope carries no next[]: %v", env)
	}
	named := false
	for _, raw := range next {
		entry, _ := raw.(map[string]any)
		if entry == nil {
			t.Fatalf("next[] entry is not an object: %v", raw)
		}
		desc, _ := entry["description"].(string)
		all := true
		for _, want := range checkRegistrationContinuations {
			if !strings.Contains(desc, want) {
				all = false
			}
		}
		if all {
			named = true
		}
	}
	if !named {
		t.Fatalf("no next[] entry names both continuations: %v", env["next"])
	}
	if strings.Contains(msg, "compared against it") {
		t.Fatalf("registration message still invites the dead-end repeat: %q", msg)
	}
}

// TestCheckPartialRegistrationNamesBothContinuations: the `--only` partial
// registration message gets the same two continuations, beside the fact that
// a partial record is never a base and must be re-recorded without --only.
func TestCheckPartialRegistrationNamesBothContinuations(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "check", "--only", "build")
	if r.exit != 3 {
		t.Fatalf("check --only build exit = %d, want 3 (partial registration) (stdout: %q)", r.exit, r.stdout)
	}
	for _, want := range append([]string{
		"registered the 1 check(s) `--only build` selected",
		"A partial record is never used as a base",
		"re-run `jai_faust check` without --only to record all 2 declared check(s)",
	}, checkRegistrationContinuations...) {
		if !strings.Contains(r.stdout, want) {
			t.Fatalf("partial registration text = %q, want it to name %q", r.stdout, want)
		}
	}
}

// TestCheckRegisterThenSameTreeReplayStillExit4: the unchanged behaviour the
// faust-check-next unit must not touch. Registering (exit 3) and re-running on
// the same tree replays: exit 4, data.base "replayed", nothing measured now,
// the replay line names --remeasure, and the recorded check executes no more.
func TestCheckRegisterThenSameTreeReplayStillExit4(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	first := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if first.exit != 3 {
		t.Fatalf("first check exit = %d, want 3 (registered the base) (stdout: %q)", first.exit, first.stdout)
	}
	if base := oneEnvelope(t, first)["data"].(map[string]any)["base"]; base != "recorded-now" {
		t.Fatalf("data.base = %v, want recorded-now", base)
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("registering check marker runs = %d, want 1", n)
	}

	// The same tree, the same identity: a replay, never a green.
	replay := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if replay.exit != 4 {
		t.Fatalf("same-tree re-run exit = %d, want 4: a replay is not a green (stdout: %q)", replay.exit, replay.stdout)
	}
	env := oneEnvelope(t, replay)
	data := env["data"].(map[string]any)
	if data["base"] != "replayed" {
		t.Fatalf("data.base = %v, want replayed", data["base"])
	}
	errObj, _ := env["error"].(map[string]any)
	msg, _ := errObj["message"].(string)
	for _, want := range []string{"nothing was measured now", "`jai_faust check --remeasure`"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("replay message = %q, want it to name %q", msg, want)
		}
	}
	if n := counterLines(t, repo); n != 1 {
		t.Fatalf("a replayed check executed something: marker runs = %d, want 1", n)
	}

	// Text mode keeps the same shape: one line per check plus the replay line.
	text := runBaselineCLI(t, bin, repo, state, "check")
	if text.exit != 4 {
		t.Fatalf("text replay exit = %d, want 4 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "commands.build: passed (exit 0)") ||
		!strings.Contains(text.stdout, "commands.test: passed (exit 0)") {
		t.Fatalf("replay text must report the recorded verdicts: %q", text.stdout)
	}
}

// TestCheckHoleMessageUnchanged: a run that could not measure a declared check
// keeps its own cause and exits 4 — the hole message is not a registration and
// never moves with it (faust-check-next S2).
func TestCheckHoleMessageUnchanged(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: A check that cannot start.
path: "."
commands:
  x-escaping:
    cmd: "true"
    cwd: ../outside-check-next
`)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "check")
	if r.exit != 4 {
		t.Fatalf("check with an unmeasurable check exit = %d, want 4 (stdout: %q)", r.exit, r.stdout)
	}
	const want = "could not be measured, so this identity has no base for them; fix the cause and run `jai_faust check --remeasure`"
	if !strings.Contains(r.stdout, want) {
		t.Fatalf("hole message = %q, want it unchanged: %q", r.stdout, want)
	}
}

// TestCheckJSONCarriesContractGeneration (S1.1/S1.2/S1.3): `check --json`
// emits the additive data.contract_generation key — the value `schema --json`
// serves for the same binary — on the read-only --dry-run envelope and on the
// base-registration envelope alike, as the last key of data; a repeat of the
// dry run is byte-identical, no exit code or error code moves, and the text
// output stays byte-identical and carries no hash.
func TestCheckJSONCarriesContractGeneration(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	want := servedContractGeneration(t)

	// --dry-run: the read-only path (nothing measured, nothing written).
	first := runBaselineCLI(t, bin, repo, state, "check", "--dry-run", "--json")
	if first.exit != 0 {
		t.Fatalf("check --dry-run --json exit = %d (stdout: %q stderr: %q)", first.exit, first.stdout, first.stderr)
	}
	data, _ := oneEnvelope(t, first)["data"].(map[string]any)
	if got, _ := data["contract_generation"].(string); got != want {
		t.Fatalf("check data.contract_generation = %q, want schema --json's %q", got, want)
	}
	if !strings.Contains(first.stdout, `"contract_generation":"`+want+`"},"warnings":`) {
		t.Fatalf("data.contract_generation must ride as the last key of data: %q", first.stdout)
	}
	second := runBaselineCLI(t, bin, repo, state, "check", "--dry-run", "--json")
	if second != first {
		t.Fatalf("check --dry-run --json is not byte-identical on repeat:\nfirst:  %+v\nsecond: %+v", first, second)
	}
	if files := stateFiles(t, state); len(files) != 0 {
		t.Fatalf("check --dry-run wrote state files: %v", files)
	}

	// Text: previous behavior unchanged — byte-identical on repeat, no hash.
	textFirst := runBaselineCLI(t, bin, repo, state, "check", "--dry-run")
	textSecond := runBaselineCLI(t, bin, repo, state, "check", "--dry-run")
	if textFirst.exit != 0 || textFirst != textSecond {
		t.Fatalf("check --dry-run text not byte-identical on repeat: %+v vs %+v", textFirst, textSecond)
	}
	if strings.Contains(textFirst.stdout, "contract_generation") {
		t.Fatalf("check text must stay byte-identical (no contract_generation): %q", textFirst.stdout)
	}

	// Registration (exit 3, the base is measured and recorded): the same key,
	// and the exit code and error.code are unchanged.
	grantAllCLI(t, bin, repo, state)
	reg := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if reg.exit != 3 {
		t.Fatalf("check --json registration exit = %d, want 3 (stdout: %q stderr: %q)", reg.exit, reg.stdout, reg.stderr)
	}
	env := oneEnvelope(t, reg)
	rdata, _ := env["data"].(map[string]any)
	if got, _ := rdata["contract_generation"].(string); got != want {
		t.Fatalf("check registration data.contract_generation = %q, want %q", got, want)
	}
	if errObj, _ := env["error"].(map[string]any); errObj == nil || errObj["code"] != "not_found" {
		t.Fatalf("registration error.code drifted: %v", env["error"])
	}
}

// ---- S4 (agent contract ergonomics): remediation text in check --json ----
//
// When the run produces a finding, check --json carries an additive
// data.next: []string derived from the finding's reason text (the row's
// detail, falling back to the row's name and status). No verdict logic
// change, no process spawn, no state change, no prompt.

// checkFailManifest declares one check that fails when measured.
const checkFailManifest = `version: 1
name: demo
short: demo
purpose: Remediation-text test repository.
path: "."
commands:
  build: exit 1
`

// TestCheckJSONNextCarriesFindings: a run that produces a finding (the
// declared check measured and failed) carries data.next as an array of
// strings derived from the finding's reason text. The exit code, the rows
// and the verdict are unchanged; stderr stays empty.
func TestCheckJSONNextCarriesFindings(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, checkFailManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	j := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if j.exit != 3 {
		t.Fatalf("check --json registration exit = %d, want 3 (stdout: %q stderr: %q)", j.exit, j.stdout, j.stderr)
	}
	if j.stderr != "" {
		t.Fatalf("stderr = %q, want empty", j.stderr)
	}
	env := oneEnvelope(t, j)
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	next, ok := data["next"].([]any)
	if !ok || len(next) != 1 {
		t.Fatalf("data.next = %v, want one entry for the failed check", data["next"])
	}
	entry, isStr := next[0].(string)
	if !isStr {
		t.Fatalf("data.next[0] = %v, want a string", next[0])
	}
	if entry != "commands.build: failed" {
		t.Fatalf("data.next[0] = %q, want the finding's reason text (name: status)", entry)
	}
}

// TestCheckJSONNoFindingsHasNoNextKey: a clean registration produces no
// finding, so the additive data.next key stays out — a clean run's bytes do
// not move.
func TestCheckJSONNoFindingsHasNoNextKey(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	j := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if j.exit != 3 {
		t.Fatalf("check --json registration exit = %d, want 3 (stdout: %q)", j.exit, j.stdout)
	}
	env := oneEnvelope(t, j)
	data, _ := env["data"].(map[string]any)
	if data == nil {
		t.Fatalf("data is null: %v", env)
	}
	if _, present := data["next"]; present {
		t.Fatalf("data.next present on a finding-free run: %v", data["next"])
	}
}

// TestCheckJSONNextCarriesIncomparable (T5, S4): the incomparable verdict
// path (an explicit --ref that does not resolve, exit 4) carries the
// additive data.next remediation entry derived from the verdict's own Detail
// text, the way writeCheckResult derives it for compared rows. Exit code,
// envelope shape and the rows themselves are unchanged.
func TestCheckJSONNextCarriesIncomparable(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)
	j := runBaselineCLI(t, bin, repo, state, "check", "--json",
		"--ref", "0000000000000000000000000000000000000000")
	if j.exit != 4 {
		t.Fatalf("check --json --ref <unresolvable> exit = %d, want 4 (stdout: %q)", j.exit, j.stdout)
	}
	data, _ := oneEnvelope(t, j)["data"].(map[string]any)
	next, ok := data["next"].([]any)
	if !ok || len(next) == 0 {
		t.Fatalf("data.next = %v, want a remediation entry for the incomparable row", data["next"])
	}
}
