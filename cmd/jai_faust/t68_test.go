package main

// CLI tests for T68/S28: the instrument must not say more than it measured,
// and must not hand the agent a door it should not have.
//
// Each test here pins one of the eight defects an adversarial reviewer
// reproduced on eae4950, through the built binary and observable output only:
// the exit code, the stdout line, the JSON document, the state record's own
// contents and the marker file only an executed check writes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ── S28.1: no refusal and no committed block names `grant --all` ──────────

// TestT68RefusalNamesTheNarrowCapabilityOnly: the exit-5 refusal of the whole
// attribution family tells a human which capability is missing and the narrow
// command that grants it — never `jai_faust grant --all`, which would grant every
// capability the repository resolves (an MCP server, a service) on the strength
// of one refused `check`.
//
// The JSON side is stricter still: `next[]` is an ask-the-human entry with no
// runnable command at all, because granting on the human's behalf must never be
// one exec away from an agent that was told no.
func TestT68RefusalNamesTheNarrowCapabilityOnly(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, gateWithOtherCapabilitiesManifest)
	state := t.TempDir()
	grants := filepath.Join(t.TempDir(), "grants.yml")
	env := []string{"FAUST_GRANTS=" + grants}

	for _, cmd := range []string{"baseline", "check", "delta"} {
		text := runFaustExtra(t, bin, repo, env, "--state", state, cmd)
		if text.exit != 5 {
			t.Fatalf("%s exit = %d, want 5 (stdout: %q stderr: %q)", cmd, text.exit, text.stdout, text.stderr)
		}
		if !strings.Contains(text.stdout, "jai_faust grant --allow checks/declared") {
			t.Fatalf("%s exit-5 text must name the narrow capability command `jai_faust grant --allow checks/declared`: %q", cmd, text.stdout)
		}
		if namesGrantAll(text.stdout) {
			t.Fatalf("%s exit-5 text names `jai_faust grant --all`, which grants every capability the repository resolves (services, mcp/*): %q", cmd, text.stdout)
		}

		j := runFaustExtra(t, bin, repo, env, "--state", state, cmd, "--json")
		if j.exit != 5 {
			t.Fatalf("%s --json exit = %d, want 5 (stdout: %q)", cmd, j.exit, j.stdout)
		}
		if namesGrantAll(j.stdout) {
			t.Fatalf("%s --json document names `jai_faust grant --all`: %q", cmd, j.stdout)
		}
		envDoc := oneEnvelope(t, j)
		errObj, _ := envDoc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "capability_not_granted" {
			t.Fatalf("%s error = %v, want capability_not_granted", cmd, envDoc["error"])
		}
		next, _ := envDoc["next"].([]any)
		if len(next) == 0 {
			t.Fatalf("%s next is empty: the refusal must ask the human, with the capability named: %v", cmd, envDoc)
		}
		askedHuman := false
		for _, raw := range next {
			entry, _ := raw.(map[string]any)
			if entry == nil {
				t.Fatalf("%s next entry is not an object: %v", cmd, raw)
			}
			if grammar, _ := entry["command"].(string); grammar != "" {
				t.Fatalf("%s next[] carries the runnable command %q; the refusal must not hand the agent a command that grants", cmd, grammar)
			}
			if entry["by"] != "user" {
				t.Fatalf("%s next[] entry by = %v, want user (a grant is a human decision)", cmd, entry["by"])
			}
			if desc, _ := entry["description"].(string); strings.Contains(desc, "checks/declared") {
				askedHuman = true
			}
		}
		if !askedHuman {
			t.Fatalf("%s next[] does not name the capability the human has to grant: %v", cmd, envDoc["next"])
		}
		if n := counterLines(t, repo); n != 0 {
			t.Fatalf("%s executed a declared check without a grant (%d appends)", cmd, n)
		}
	}
}

// TestT68AgentsMDBlockCarriesNoGrantCommand: AGENTS.md is committed repository
// content, so the block must never carry a capability-elevating command. It
// still states the fact that starting the services needs a grant.
func TestT68AgentsMDBlockCarriesNoGrantCommand(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, gateWithOtherCapabilitiesManifest)
	state := t.TempDir()
	env := []string{"FAUST_GRANTS=" + filepath.Join(t.TempDir(), "grants.yml")}

	r := runFaustExtra(t, bin, repo, env, "--state", state, "show", "--agents-md")
	if r.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stdout: %q stderr: %q)", r.exit, r.stdout, r.stderr)
	}
	block := agentsBlockOf(t, r.stdout)
	if namesGrantAll(block) {
		t.Fatalf("the committed block carries `jai_faust grant --all`:\n%s", block)
	}
	if strings.Contains(block, "jai_faust grant --allow") {
		t.Fatalf("the committed block carries a capability-elevating command:\n%s", block)
	}
	if !strings.Contains(block, "Starting them requires a grant") {
		t.Fatalf("the block must still state that starting the services needs a grant:\n%s", block)
	}

	// The refusal `show` states before it hurts names the narrow command too.
	text := runFaustExtra(t, bin, repo, env, "--state", state, "show")
	if text.exit != 0 {
		t.Fatalf("show exit = %d (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "jai_faust grant --allow checks/declared") {
		t.Fatalf("the S27.2 line must name the narrow grant command: %q", text.stdout)
	}
	if namesGrantAll(text.stdout) {
		t.Fatalf("the S27.2 line names `jai_faust grant --all`: %q", text.stdout)
	}
}

// namesGrantAll reports whether s names the blanket grant command. It is not a
// plain substring test: `jai_faust grant --allow <capability>` starts with the same
// bytes and is exactly the narrow command S28.1 requires, so an occurrence only
// counts when it is not continued by "ow".
func namesGrantAll(s string) bool {
	const blanket = "jai_faust grant --all"
	for i := 0; ; {
		j := strings.Index(s[i:], blanket)
		if j < 0 {
			return false
		}
		j += i
		if !strings.HasPrefix(s[j+len(blanket):], "ow") {
			return true
		}
		i = j + 1
	}
}

// agentsBlockOf returns the region between the delivery markers, which is the
// committed content: everything outside them states machine state and is never
// installed into AGENTS.md.
func agentsBlockOf(t *testing.T, out string) string {
	t.Helper()
	begin := strings.Index(out, "<!-- jai_faust:begin -->")
	end := strings.Index(out, "<!-- jai_faust:end -->")
	if begin < 0 || end < begin {
		t.Fatalf("output carries no delivery block: %q", out)
	}
	return out[begin : end+len("<!-- jai_faust:end -->")]
}

// ── S28.2: every check row says how many observations it stands for ───────

// TestT68CheckRowsCarrySamples: a row that summarises one observation and a
// row that summarises two must not look alike. `samples` is the integer, and
// the text line says the count whenever it is greater than one.
func TestT68CheckRowsCarrySamples(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	first := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if first.exit != 3 {
		t.Fatalf("first check exit = %d, want 3 (registered the base) (stdout: %q)", first.exit, first.stdout)
	}
	for _, row := range envelopeChecks(t, oneEnvelope(t, first)) {
		if got, ok := row["samples"].(float64); !ok || int(got) != 1 {
			t.Fatalf("%v: samples = %v, want 1 on the run that recorded the base", row["name"], row["samples"])
		}
	}

	// The same identity measured again: two observations, kept beside each
	// other, and both rows stand for two.
	again := runBaselineCLI(t, bin, repo, state, "check", "--remeasure", "--json")
	if again.exit != 0 {
		t.Fatalf("check --remeasure exit = %d, want 0 (both pass, nothing was compared against a different tree) (stdout: %q)", again.exit, again.stdout)
	}
	for _, row := range envelopeChecks(t, oneEnvelope(t, again)) {
		if got, ok := row["samples"].(float64); !ok || int(got) != 2 {
			t.Fatalf("%v: samples = %v, want 2 after measuring the same identity twice", row["name"], row["samples"])
		}
		if row["attribution"] != "passed" {
			t.Fatalf("%v: attribution = %v, want passed (two agreeing observations of one identity)", row["name"], row["attribution"])
		}
	}
	for _, path := range stateFiles(t, state) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var f struct {
			Entries []map[string]any `json:"entries"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("state record is not readable JSON: %v", err)
		}
		if len(f.Entries) != 2 {
			t.Fatalf("state record holds %d entries, want both observations: %s", len(f.Entries), raw)
		}
	}

	// Text: one line per check, and the count when it is greater than one.
	text := runBaselineCLI(t, bin, repo, state, "check")
	if text.exit != 4 {
		t.Fatalf("check replay exit = %d, want 4 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, "commands.build: passed (exit 0, 2 samples)") {
		t.Fatalf("text must say the count when it is greater than one: %q", text.stdout)
	}
}

// ── S28.3: --remeasure never attributes an identity against itself ────────

// TestT68RemeasureNeverAttributesAnIdentityAgainstItself: a check that flaps
// with no edit at all must not be reported as `fixed` or `newly_failing`. On a
// clean tree whose own record is the base, `--remeasure` compares the same
// identity with itself: a disagreement is instability, the original base stays
// the base, and both observations stay in the store.
func TestT68RemeasureNeverAttributesAnIdentityAgainstItself(t *testing.T) {
	bin := faustBin(t)
	state := t.TempDir()
	flip := filepath.Join(state, "flip")
	// The flip file lives outside the repository, so the identity never moves
	// between observations: the check alternates failed, passed, failed.
	manifest := `version: 1
name: demo
short: demo
purpose: A check that flaps with no edit.
path: "."
commands:
  x-flaky: if [ -f ` + flip + ` ]; then rm -f ` + flip + `; exit 0; fi; printf x > ` + flip + `; exit 3
`
	repo := attributionRepo(t, manifest)
	grantAllCLI(t, bin, repo, state)

	first := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if first.exit != 3 {
		t.Fatalf("first check exit = %d, want 3 (registered the base) (stdout: %q)", first.exit, first.stdout)
	}
	firstRow := envelopeChecks(t, oneEnvelope(t, first))[0]
	if firstRow["head_status"] != "failed" {
		t.Fatalf("the fixture did not record the failing observation: %v", firstRow)
	}

	second := runBaselineCLI(t, bin, repo, state, "check", "--remeasure", "--json")
	if second.exit != 4 {
		t.Fatalf("check --remeasure exit = %d, want 4: one identity observed twice, disagreeing, is never green (stdout: %q)",
			second.exit, second.stdout)
	}
	env := oneEnvelope(t, second)
	data := env["data"].(map[string]any)
	row := envelopeChecks(t, env)[0]
	for _, never := range []string{"newly_failing", "fixed"} {
		if row["attribution"] == never {
			t.Fatalf("attribution = %q: the tree did not change, so no edit can be blamed (row: %v)", never, row)
		}
	}
	if row["attribution"] != "unstable" {
		t.Fatalf("attribution = %v, want unstable: the same identity measured twice, disagreeing", row["attribution"])
	}
	if got, _ := row["samples"].(float64); int(got) != 2 {
		t.Fatalf("samples = %v, want 2", row["samples"])
	}
	if got := row["base_status"]; got != "failed" {
		t.Fatalf("base_status = %v, want the original base (failed): the original observation stays the base (S28.3)", got)
	}
	identity, _ := data["identity"].(map[string]any)
	baseIdentity, _ := data["base_identity"].(map[string]any)
	if identity == nil || baseIdentity == nil {
		t.Fatalf("identity/base_identity missing: %v", data)
	}
	for _, field := range []string{"sha", "tree_hash", "diff_hash", "dirty"} {
		if identity[field] != baseIdentity[field] {
			t.Fatalf("base identity %v is not the head identity %v: --remeasure re-based the comparison", baseIdentity, identity)
		}
	}

	// Both observations are still in the record: the evidence a flake would
	// otherwise destroy.
	entries := recordEntries(t, state)
	if len(entries) != 2 {
		t.Fatalf("the record holds %d entries, want both observations: %+v", len(entries), entries)
	}
}

// recordEntries returns the entries of the single state record, as raw objects.
func recordEntries(t *testing.T, state string) []map[string]any {
	t.Helper()
	paths := stateFiles(t, state)
	if len(paths) != 1 {
		t.Fatalf("state holds %d record files, want 1: %v", len(paths), paths)
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("state record is not readable JSON: %v (%s)", err, raw)
	}
	return f.Entries
}

// ── S28.4: the exit-4 summary tells the truth ─────────────────────────────

// mixedManifest declares one check that passes on the base and fails after the
// edit, and one that passes on the base and times out after it: the head run
// then has one failing check and one check that could not be measured at all.
const mixedManifest = `version: 1
name: demo
short: demo
purpose: One failing check and one unmeasurable check.
path: "."
commands:
  test: grep -q ok src.txt
  x-slow:
    cmd: grep -q ok src.txt || sleep 5
    timeout_s: 1
`

// TestT68Exit4SummarySeparatesFailingFromUnmeasured: the sentence names how
// many declared checks are in the red and how many could not be measured, with
// both numbers. It used to say "were not measured now and passing" for a run in
// which everything was measured and one check had failed.
func TestT68Exit4SummarySeparatesFailingFromUnmeasured(t *testing.T) {
	bin := faustBin(t)
	const want = "1 of 2 declared check(s) failed and 1 could not be measured"

	// check: the sentence in text and in the JSON envelope.
	repo := attributionRepo(t, mixedManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)
	if r := runBaselineCLI(t, bin, repo, state, "baseline"); r.exit != 0 {
		t.Fatalf("baseline exit = %d, want 0 (both checks pass on the clean tree) (stdout: %q)", r.exit, r.stdout)
	}
	writeRepoFile(t, filepath.Join(repo, "src.txt"), "bad\n")

	text := runBaselineCLI(t, bin, repo, state, "check")
	if text.exit != 4 {
		t.Fatalf("check exit = %d, want 4 (stdout: %q)", text.exit, text.stdout)
	}
	if !strings.Contains(text.stdout, want) {
		t.Fatalf("exit-4 summary = %q, want it to separate the two counts (%q)", text.stdout, want)
	}
	if strings.Contains(text.stdout, "were not measured now and passing") {
		t.Fatalf("exit-4 summary still claims nothing was measured, when a check was measured and failed: %q", text.stdout)
	}

	// The same sentence for the sibling command that renders it.
	other := attributionRepo(t, mixedManifest)
	otherState := t.TempDir()
	grantAllCLI(t, bin, other, otherState)
	if r := runBaselineCLI(t, bin, other, otherState, "baseline"); r.exit != 0 {
		t.Fatalf("second baseline exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	writeRepoFile(t, filepath.Join(other, "src.txt"), "bad\n")
	// delta states the sentence in its envelope: its text mode keeps one line
	// per check and says nothing else on a comparison.
	dj := runBaselineCLI(t, bin, other, otherState, "delta", "--json")
	if dj.exit != 4 {
		t.Fatalf("delta exit = %d, want 4 (stdout: %q)", dj.exit, dj.stdout)
	}
	errObj, _ := oneEnvelope(t, dj)["error"].(map[string]any)
	msg, _ := errObj["message"].(string)
	if !strings.Contains(msg, want) {
		t.Fatalf("delta error message = %q, want the same two counts (%q)", msg, want)
	}
	if strings.Contains(msg, "were not measured here and passing") {
		t.Fatalf("delta error message still claims nothing was measured: %q", msg)
	}
}

// ── S28.5 / S28.6: retryability ───────────────────────────────────────────

// TestT68Retryability: a check that was measured and failed is not retryable —
// the failure is the answer — while the base registration is, because repeating
// the same command is exactly the documented next action. Neither the error
// code nor the exit code changes with the flag.
func TestT68Retryability(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, mixedManifest)
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	// Exit 3, the registration: retryable, still not_found, still 3.
	registered := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if registered.exit != 3 {
		t.Fatalf("check with no base exit = %d, want 3 (stdout: %q)", registered.exit, registered.stdout)
	}
	regErr, _ := oneEnvelope(t, registered)["error"].(map[string]any)
	if regErr["code"] != "not_found" {
		t.Fatalf("registration error.code = %v, want not_found (the code does not change with the flag)", regErr["code"])
	}
	if regErr["retryable"] != true {
		t.Fatalf("registration retryable = %v, want true: repeating the same command is the documented next action", regErr["retryable"])
	}

	writeRepoFile(t, filepath.Join(repo, "src.txt"), "bad\n")

	// Exit 4 with a measured failure: not retryable.
	failed := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if failed.exit != 4 {
		t.Fatalf("check after the edit exit = %d, want 4 (stdout: %q)", failed.exit, failed.stdout)
	}
	failErr, _ := oneEnvelope(t, failed)["error"].(map[string]any)
	if failErr["retryable"] != false {
		t.Fatalf("retryable = %v on a run with a measured failing check, want false (S28.5)", failErr["retryable"])
	}
	if failErr["code"] != "external_failure" {
		t.Fatalf("error.code = %v, want external_failure (unchanged)", failErr["code"])
	}

	// delta keeps the same contract on both paths.
	other := attributionRepo(t, mixedManifest)
	state2 := t.TempDir()
	grantAllCLI(t, bin, other, state2)
	d3 := runBaselineCLI(t, bin, other, state2, "delta", "--json")
	if d3.exit != 3 {
		t.Fatalf("delta with no baseline exit = %d, want 3 (stdout: %q)", d3.exit, d3.stdout)
	}
	d3Err, _ := oneEnvelope(t, d3)["error"].(map[string]any)
	if d3Err["code"] != "not_found" || d3Err["retryable"] != true {
		t.Fatalf("delta registration error = %v, want not_found and retryable:true", d3Err)
	}

	// A run whose only unclean checks could not be measured at all is
	// retryable: the cause may simply be gone next time.
	holeRepo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: A check that cannot start.
path: "."
commands:
  x-escaping:
    cmd: "true"
    cwd: ../outside-attribution
`)
	holeState := t.TempDir()
	grantAllCLI(t, bin, holeRepo, holeState)
	hole := runBaselineCLI(t, bin, holeRepo, holeState, "check", "--json")
	if hole.exit != 4 {
		t.Fatalf("check with an unmeasurable check exit = %d, want 4 (stdout: %q)", hole.exit, hole.stdout)
	}
	holeErr, _ := oneEnvelope(t, hole)["error"].(map[string]any)
	if holeErr["retryable"] != true {
		t.Fatalf("retryable = %v where nothing failed and the check could not be measured, want true", holeErr["retryable"])
	}
}

// ── S28.8: a red base cannot be read as green, and the block carries behaviour ──

// TestT68BaselineTextLeadsWithTheFailingCount: `baseline` exits 0 when a base
// exists, so its text must not let a red base look green. The summary leads
// with how many declared checks failed, on the recording and on the replay.
func TestT68BaselineTextLeadsWithTheFailingCount(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, onlyManifest) // build passes, test fails
	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	r := runBaselineCLI(t, bin, repo, state, "baseline")
	if r.exit != 0 {
		t.Fatalf("baseline exit = %d, want 0 (a base exists) (stdout: %q)", r.exit, r.stdout)
	}
	const want = "baseline: 1 of 2 declared check(s) failed"
	if !strings.Contains(r.stdout, want) {
		t.Fatalf("baseline text = %q, want the summary to lead with the failing count (%q)", r.stdout, want)
	}
	lines := strings.Split(strings.TrimRight(r.stdout, "\n"), "\n")
	if !strings.HasPrefix(lines[len(lines)-1], want) {
		t.Fatalf("last line = %q, want it to lead with %q: ok:true must not read as a green result", lines[len(lines)-1], want)
	}

	replay := runBaselineCLI(t, bin, repo, state, "baseline")
	if replay.exit != 0 {
		t.Fatalf("replay exit = %d, want 0 (stdout: %q)", replay.exit, replay.stdout)
	}
	if !strings.Contains(replay.stdout, "1 of 2 declared check(s) failed; replayed the record recorded for") {
		t.Fatalf("replay text = %q, want the failing count stated too", replay.stdout)
	}
}

// TestT68AgentsMDBlockCarriesBehaviour: the block names `jai_faust check` in one
// factual line of the same shape as the others, and drops the overview sentence
// that carried no behaviour. `init --agents-md` still installs exactly what
// `show --agents-md` renders, byte for byte and idempotently.
func TestT68AgentsMDBlockCarriesBehaviour(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, attributionManifest)
	state := t.TempDir()
	env := []string{"FAUST_GRANTS=" + filepath.Join(t.TempDir(), "grants.yml")}

	shown := runFaustExtra(t, bin, repo, env, "--state", state, "show", "--agents-md")
	if shown.exit != 0 {
		t.Fatalf("show --agents-md exit = %d (stdout: %q stderr: %q)", shown.exit, shown.stdout, shown.stderr)
	}
	block := agentsBlockOf(t, shown.stdout)
	if want := "- check: `jai_faust check` measures the declared checks and attributes them against that record in one invocation."; !strings.Contains(block, want) {
		t.Fatalf("the block must name `jai_faust check` in one factual line:\n%s", block)
	}
	if strings.Contains(block, "this block is its summary") {
		t.Fatalf("the block still carries its provenance/overview sentence, which states no behaviour:\n%s", block)
	}

	// The installed block is the rendered block, and a second install changes
	// nothing.
	if r := runFaustExtra(t, bin, repo, env, "--state", state, "init", "--agents-md"); r.exit != 0 {
		t.Fatalf("init --agents-md exit = %d (stdout: %q)", r.exit, r.stdout)
	}
	installed, err := os.ReadFile(filepath.Join(repo, "AGENTS.md"))
	if err != nil {
		t.Fatalf("init --agents-md wrote no AGENTS.md: %v", err)
	}
	if string(installed) != block+"\n" {
		t.Fatalf("the installed block diverges from show --agents-md:\n%q\n%q", installed, block+"\n")
	}
	again := runFaustExtra(t, bin, repo, env, "--state", state, "init", "--agents-md", "--json")
	if again.exit != 0 {
		t.Fatalf("second init --agents-md exit = %d (stdout: %q)", again.exit, again.stdout)
	}
	if data := envelopeData(t, again); data["agents_md_changed"] != false {
		t.Fatalf("second init --agents-md changed the file: %v", data["agents_md_changed"])
	}
}

// ── S28.7: `${VAR}` resolves in checks as it does in services ─────────────

// TestT68VarResolvesInChecksAndValidateRefusesOthers is the pair S28.7 asks
// for: a whitelisted `${VAR}` in `commands.*.cwd` and in a declared environment
// value resolves through the same whitelist path services use, so the check
// really starts, and a name outside the whitelist is refused by `validate` with
// exit 2 — a manifest that validates can never produce a check that can never
// start.
func TestT68VarResolvesInChecksAndValidateRefusesOthers(t *testing.T) {
	bin := faustBin(t)
	repo := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: A declared cwd and a declared value built from whitelisted variables.
path: "."
commands:
  build:
    cmd: test -f marker.txt && test -n "$T68_TAG"
    cwd: ${REPO_ROOT}/sub
    env:
      T68_TAG: ${REPO_ROOT}/tag
`)
	writeRepoFile(t, filepath.Join(repo, "sub", "marker.txt"), "ok\n")
	attributionGit(t, repo, "add", "-A")
	attributionGit(t, repo, "-c", "user.name=jai_faust", "-c", "user.email=jai_faust@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-q", "-m", "sub")

	state := t.TempDir()
	grantAllCLI(t, bin, repo, state)

	// The check runs in the resolved cwd with the resolved value: it passes, so
	// the manifest that validated produced a check that can start.
	r := runBaselineCLI(t, bin, repo, state, "check", "--json")
	if r.exit != 3 {
		t.Fatalf("check exit = %d, want 3 with the check measured and passing (stdout: %q)", r.exit, r.stdout)
	}
	row := envelopeChecks(t, oneEnvelope(t, r))[0]
	if row["head_status"] != "passed" {
		t.Fatalf("head_status = %v (%v), want passed: ${REPO_ROOT} in a declared cwd must resolve like it does in services",
			row["head_status"], row["detail"])
	}

	// The same construction with a name the whitelist refuses is exit 2, and
	// nothing is measured.
	bad := attributionRepo(t, `version: 1
name: demo
short: demo
purpose: A declared cwd built from a name the whitelist refuses.
path: "."
commands:
  build:
    cmd: "true"
    cwd: ${NOT_WHITELISTED}/sub
`)
	badState := t.TempDir()
	v := runBaselineCLI(t, bin, bad, badState, "validate")
	if v.exit != 2 {
		t.Fatalf("validate exit = %d, want 2: a ${VAR} outside the whitelist is refused (stdout: %q stderr: %q)", v.exit, v.stdout, v.stderr)
	}
	if !strings.Contains(v.stdout, "NOT_WHITELISTED") {
		t.Fatalf("validate must name the refused variable: %q", v.stdout)
	}
	c := runBaselineCLI(t, bin, bad, badState, "check")
	if c.exit != 2 {
		t.Fatalf("check on that manifest exit = %d, want 2 (the manifest is invalid) (stdout: %q)", c.exit, c.stdout)
	}
	if n := counterLines(t, bad); n != 0 {
		t.Fatalf("an invalid manifest executed a check (%d appends)", n)
	}
}
