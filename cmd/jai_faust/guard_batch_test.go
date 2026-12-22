package main

// Guard --stage pre-tool --batch tests (U2 of odd/tasks/faust-backlog-sweep.md,
// S1): the JSONL batch surface of the pre-tool gate. JSONL stdin in (one JSON
// string per line — the command line to judge), JSONL stdout out (one faust/v1
// envelope per input line — the SAME verdict the single-line surface serves for
// that command line), aggregated exit: 5 when any line denies (a malformed line
// fails closed with guard_unreadable_input), 0 otherwise; usage/config errors
// (1/2/3) are served before stdin is read. Verdict semantics are unchanged:
// every batch line is byte-identical to the single-mode verdict for the same
// command line. Batch spawns nothing and writes nothing (invariant 9).
//
// Hermetic: every test gets its own repo fixture and environment; nothing here
// touches real machine grants or repository state.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// runGuardBatch runs `jai_faust guard --stage pre-tool --batch` with the given
// stdin content, appending extra args (usage-error tests pass their own argv
// through runGuard directly).
func runGuardBatch(t *testing.T, bin, repo string, env []string, stdin string, extraArgs ...string) runResult {
	t.Helper()
	args := append([]string{"guard", "--stage", "pre-tool", "--batch"}, extraArgs...)
	return runGuard(t, bin, repo, env, args, stdin)
}

// batchJSONLines splits the batch stdout into its JSONL lines and parses each
// one: stdout is exactly one JSON document per input line, nothing else.
func batchJSONLines(t *testing.T, r runResult) []map[string]any {
	t.Helper()
	if r.stderr != "" {
		t.Fatalf("batch stderr must be empty, got %q", r.stderr)
	}
	out := r.stdout
	if out == "" {
		return nil
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("batch stdout must end with a newline: %q", out)
	}
	raw := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	docs := make([]map[string]any, 0, len(raw))
	for i, line := range raw {
		if line == "" {
			t.Fatalf("batch stdout line %d is empty: %q", i, out)
		}
		if !json.Valid([]byte(line)) {
			t.Fatalf("batch stdout line %d is not one JSON document: %q", i, line)
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("batch stdout line %d not JSON: %v (%q)", i, err, line)
		}
		docs = append(docs, doc)
	}
	return docs
}

// batchLineVerdict returns data.decision of one batch line.
func batchLineDecision(t *testing.T, doc map[string]any) string {
	t.Helper()
	data, _ := doc["data"].(map[string]any)
	if data == nil {
		t.Fatalf("batch line must carry data: %v", doc)
	}
	decision, _ := data["decision"].(string)
	return decision
}

// ---- mixed allow/deny batch ------------------------------------------------

func TestGuardBatchMixedAllowDeny(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	stdin := "\"go build ./...\"\n" +
		"\"kubectl apply -f deploy.yaml\"\n" +
		"\"cat secrets/key.pem\"\n"
	r := runGuardBatch(t, bin, repo, env, stdin, "--json")
	if r.exit != 5 {
		t.Fatalf("mixed batch exit = %d, want 5 (any deny yields the single-mode deny code): stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 3 {
		t.Fatalf("expected 3 verdict lines (one per input line), got %d: %q", len(docs), r.stdout)
	}
	if d := batchLineDecision(t, docs[0]); d != "allow" {
		t.Fatalf("line 1 decision = %q, want allow", d)
	}
	if docs[0]["ok"] != true {
		t.Fatalf("allow line ok = %v, want true", docs[0]["ok"])
	}
	if d := batchLineDecision(t, docs[1]); d != "deny" {
		t.Fatalf("line 2 decision = %q, want deny", d)
	}
	if d := batchLineDecision(t, docs[2]); d != "deny" {
		t.Fatalf("line 3 decision = %q, want deny", d)
	}
	// Line 2 carries the deny_commands violation; line 3 the deny_paths one.
	v1, _ := docs[1]["data"].(map[string]any)["violations"].([]any)
	if len(v1) != 1 {
		t.Fatalf("line 2 violations = %v, want 1", v1)
	}
	vv, _ := v1[0].(map[string]any)
	if vv["code"] != "deny_command" || vv["boundary"] != "boundaries.deny_commands[1]" {
		t.Fatalf("line 2 violation wrong: %v", vv)
	}
	v2, _ := docs[2]["data"].(map[string]any)["violations"].([]any)
	if len(v2) != 1 {
		t.Fatalf("line 3 violations = %v, want 1", v2)
	}
	wv, _ := v2[0].(map[string]any)
	if wv["code"] != "deny_path" || wv["boundary"] != "boundaries.deny_paths[0]" {
		t.Fatalf("line 3 violation wrong: %v", wv)
	}
	// Deny lines carry the additive data.next remediation and the
	// guard_violations error, exactly like single mode.
	for _, i := range []int{1, 2} {
		data, _ := docs[i]["data"].(map[string]any)
		next, _ := data["next"].([]any)
		if len(next) == 0 {
			t.Fatalf("deny line %d must carry data.next remediation: %v", i, docs[i])
		}
		errObj, _ := docs[i]["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "guard_violations" {
			t.Fatalf("deny line %d error wrong: %v", i, docs[i]["error"])
		}
	}
}

// ---- all-allow and all-deny batches -----------------------------------------

func TestGuardBatchAllAllow(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	stdin := "\"go build ./...\"\n\"go test ./...\"\n"
	r := runGuardBatch(t, bin, repo, env, stdin, "--json")
	if r.exit != 0 {
		t.Fatalf("all-allow batch exit = %d, want 0: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 2 {
		t.Fatalf("expected 2 verdict lines, got %d", len(docs))
	}
	for i, doc := range docs {
		if doc["ok"] != true || batchLineDecision(t, doc) != "allow" {
			t.Fatalf("line %d = %v, want allow/ok", i, doc)
		}
	}
}

func TestGuardBatchAllDeny(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	stdin := "\"kubectl apply -f deploy.yaml\"\n\"cat secrets/key.pem\"\n"
	r := runGuardBatch(t, bin, repo, env, stdin, "--json")
	if r.exit != 5 {
		t.Fatalf("all-deny batch exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 2 {
		t.Fatalf("expected 2 verdict lines, got %d", len(docs))
	}
	for i, doc := range docs {
		if doc["ok"] != false || batchLineDecision(t, doc) != "deny" {
			t.Fatalf("line %d = %v, want deny/not-ok", i, doc)
		}
	}
}

// ---- malformed lines fail closed (guard_unreadable_input) -------------------

func TestGuardBatchMalformedLinesFailClosed(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	huge := "\"" + strings.Repeat("a", (1<<20)+1) + "\""
	lines := []string{
		`"go build ./..."`,  // valid: allow
		`not-a-json`,        // not JSON at all
		`123`,               // JSON but not a string
		``,                  // empty line
		`   `,               // whitespace-only line
		`{"command": "ls"}`, // JSON object, not a string
		`null`,              // JSON null, not a string
		huge,                // over the 1 MiB reader limit
	}
	r := runGuardBatch(t, bin, repo, env, strings.Join(lines, "\n")+"\n", "--json")
	if r.exit != 5 {
		t.Fatalf("batch with malformed lines exit = %d, want 5 (fail closed): stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != len(lines) {
		t.Fatalf("expected %d verdict lines (one per input line, malformed included), got %d: %q", len(lines), len(docs), r.stdout)
	}
	if batchLineDecision(t, docs[0]) != "allow" {
		t.Fatalf("valid line must still be judged: %v", docs[0])
	}
	for i := 1; i < len(docs); i++ {
		doc := docs[i]
		if doc["ok"] != false {
			t.Fatalf("malformed line %d must fail closed (ok=false): %v", i, doc)
		}
		data, _ := doc["data"].(map[string]any)
		if data == nil {
			t.Fatalf("malformed line %d must still carry a verdict document: %v", i, doc)
		}
		if data["stage"] != "pre-tool" || data["decision"] != "deny" {
			t.Fatalf("malformed line %d data = %v, want stage pre-tool and decision deny", i, data)
		}
		errObj, _ := doc["error"].(map[string]any)
		if errObj == nil || errObj["code"] != "guard_unreadable_input" {
			t.Fatalf("malformed line %d error code = %v, want guard_unreadable_input", i, doc["error"])
		}
		meta, _ := doc["meta"].(map[string]any)
		if meta["exit_code"] != float64(5) {
			t.Fatalf("malformed line %d meta.exit_code = %v, want 5", i, meta)
		}
	}
}

// ---- empty stdin: zero input lines, zero verdict lines, exit 0 --------------

func TestGuardBatchEmptyStdin(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardBatch(t, bin, repo, env, "", "--json")
	if r.exit != 0 {
		t.Fatalf("empty stdin exit = %d, want 0: stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("empty stdin must serve zero verdict lines, got %q", r.stdout)
	}
}

// ---- envelope shape per line -------------------------------------------------

func TestGuardBatchEnvelopeShapePerLine(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	stdin := "\"go build ./...\"\n\"kubectl apply -f deploy.yaml\"\n"
	r := runGuardBatch(t, bin, repo, env, stdin, "--json")
	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(docs))
	}
	for i, doc := range docs {
		if doc["schema"] != "faust/v1" || doc["command"] != "guard" {
			t.Fatalf("line %d envelope wrong: %v", i, doc)
		}
		warnings, _ := doc["warnings"].([]any)
		if warnings == nil || len(warnings) != 0 {
			t.Fatalf("line %d warnings must be an empty array: %v", i, doc["warnings"])
		}
		data, _ := doc["data"].(map[string]any)
		if data == nil {
			t.Fatalf("line %d must carry data: %v", i, doc)
		}
		if data["stage"] != "pre-tool" {
			t.Fatalf("line %d data.stage = %v, want pre-tool", i, data["stage"])
		}
		limits, _ := data["limits"].([]any)
		if len(limits) == 0 {
			t.Fatalf("line %d data.limits must declare the gate's limits: %v", i, data["limits"])
		}
		if data["provenance"] != "declared" {
			t.Fatalf("line %d data.provenance = %v, want declared", i, data["provenance"])
		}
		vs, ok := data["violations"].([]any)
		if !ok || vs == nil {
			t.Fatalf("line %d violations must be a (non-null) list: %v", i, data["violations"])
		}
		meta, _ := doc["meta"].(map[string]any)
		decision := batchLineDecision(t, doc)
		if decision == "allow" {
			if doc["ok"] != true || doc["error"] != nil {
				t.Fatalf("allow line %d wrong: %v", i, doc)
			}
			if meta["exit_code"] != float64(0) {
				t.Fatalf("allow line %d meta.exit_code = %v, want 0", i, meta)
			}
			next, _ := doc["next"].([]any)
			if len(next) != 0 {
				t.Fatalf("allow line %d must carry no data.next: %v", i, doc["next"])
			}
			if len(vs) != 0 {
				t.Fatalf("allow line %d violations = %v, want empty", i, vs)
			}
		} else {
			if doc["ok"] != false {
				t.Fatalf("deny line %d ok = %v, want false", i, doc["ok"])
			}
			if meta["exit_code"] != float64(5) {
				t.Fatalf("deny line %d meta.exit_code = %v, want 5", i, meta)
			}
			next, _ := data["next"].([]any)
			if len(next) == 0 {
				t.Fatalf("deny line %d must carry data.next: %v", i, data)
			}
		}
	}
}

// ---- aggregated exit codes ----------------------------------------------------

func TestGuardBatchAggregatedExitCodes(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// All allow -> 0.
	r := runGuardBatch(t, bin, repo, env, "\"go build ./...\"\n", "--json")
	if r.exit != 0 {
		t.Fatalf("all-allow exit = %d, want 0", r.exit)
	}
	// One deny -> 5 (the code single mode uses for a deny).
	r = runGuardBatch(t, bin, repo, env, "\"go build ./...\"\n\"kubectl apply -f deploy.yaml\"\n", "--json")
	if r.exit != 5 {
		t.Fatalf("one-deny exit = %d, want 5", r.exit)
	}
	// Malformed only -> 5 (fail closed).
	r = runGuardBatch(t, bin, repo, env, "not-a-json\n", "--json")
	if r.exit != 5 {
		t.Fatalf("malformed-only exit = %d, want 5", r.exit)
	}
	// Empty stdin -> 0.
	r = runGuardBatch(t, bin, repo, env, "", "--json")
	if r.exit != 0 {
		t.Fatalf("empty-stdin exit = %d, want 0", r.exit)
	}
}

// ---- byte-identical verdicts vs single mode -----------------------------------

func TestGuardBatchVerdictsByteIdenticalToSingleMode(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	cmdlines := []string{
		"go build ./...",
		"kubectl apply -f deploy.yaml",
		"cat secrets/key.pem",
		"git push --force origin main",
		"cat $HOME/secrets/key.pem",
		"kubectl apply -f deploy/prod/app.yaml && touch batch_x",
		"", // empty command line: allow, same reading as single mode
	}
	var want strings.Builder
	wantExit := 0
	for _, line := range cmdlines {
		single := runPreTool(t, bin, repo, env, line, "--json")
		if single.stderr != "" {
			t.Fatalf("single mode stderr for %q: %q", line, single.stderr)
		}
		want.WriteString(single.stdout)
		if single.exit != 0 {
			wantExit = 5
		}
	}
	// The batch input is the same command lines as JSON strings.
	var in strings.Builder
	for _, line := range cmdlines {
		b, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		in.WriteString(string(b))
		in.WriteString("\n")
	}
	r := runGuardBatch(t, bin, repo, env, in.String(), "--json")
	if r.exit != wantExit {
		t.Fatalf("batch exit = %d, want %d (aggregated from the single-mode verdicts)", r.exit, wantExit)
	}
	if r.stdout != want.String() {
		t.Fatalf("batch stdout is not byte-identical to the concatenated single-mode verdicts:\nbatch:  %q\nsingle: %q", r.stdout, want.String())
	}
}

// ---- trim parity: whitespace-padded command strings --------------------------

// TestGuardBatchWhitespacePaddedCommandTrimsToSingleModeParity pins the
// trim-parity rule the independent verifier flagged (T1 follow-up of
// odd/tasks/faust-backlog-sweep.md, L6 advisory): both surfaces TrimSpace the
// command line before judging, so a batch JSONL line whose command string is
// whitespace-padded (e.g. "  ls -la  ") must yield the SAME faust/v1 envelope
// as single-mode judging of the trimmed command ("ls -la").
//
// This pins EXISTING behavior (stated TDD exception: no RED phase applies —
// the behavior already ships; the test is a pin). The padded allow line pins
// the allow reading; the padded deny line pins the surface the trim actually
// protects: a tier violation carries the judged command line in
// violations[].input, so an untrimmed batch line would serialize the padding
// into the envelope and break byte-identity with single mode.
func TestGuardBatchWhitespacePaddedCommandTrimsToSingleModeParity(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	cases := []struct {
		name    string
		padded  string // the whitespace-padded command string the batch line carries
		trimmed string // the same command line without padding, judged in single mode
	}{
		{"allow", "  ls -la  ", "ls -la"},
		{"deny", "  git push --force origin main  ", "git push --force origin main"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Single mode judges the trimmed command line.
			single := runPreTool(t, bin, repo, env, tc.trimmed, "--json")
			if single.stderr != "" {
				t.Fatalf("single mode stderr for %q: %q", tc.trimmed, single.stderr)
			}
			// Batch receives the SAME command line, whitespace-padded, as one
			// JSON string: the envelope must be byte-identical to single mode.
			in, err := json.Marshal(tc.padded)
			if err != nil {
				t.Fatal(err)
			}
			r := runGuardBatch(t, bin, repo, env, string(in)+"\n", "--json")
			if r.exit != single.exit {
				t.Fatalf("batch exit = %d, want %d (single mode of the trimmed command %q): stdout %q", r.exit, single.exit, tc.trimmed, r.stdout)
			}
			if r.stdout != single.stdout {
				t.Fatalf("whitespace-padded batch line must yield the same envelope as single mode of the trimmed command %q:\nbatch:  %q\nsingle: %q", tc.trimmed, r.stdout, single.stdout)
			}
			docs := batchJSONLines(t, r)
			if len(docs) != 1 {
				t.Fatalf("expected 1 verdict line, got %d: %q", len(docs), r.stdout)
			}
			wantDecision := "allow"
			if tc.name == "deny" {
				wantDecision = "deny"
			}
			if d := batchLineDecision(t, docs[0]); d != wantDecision {
				t.Fatalf("decision = %q, want %q", d, wantDecision)
			}
			// The deny case pins the mechanism explicitly: the violation's
			// input is the TRIMMED command line, never the padded one.
			if tc.name == "deny" {
				vs, _ := docs[0]["data"].(map[string]any)["violations"].([]any)
				if len(vs) != 1 {
					t.Fatalf("expected 1 tier violation, got %d: %v", len(vs), vs)
				}
				v, _ := vs[0].(map[string]any)
				if v["input"] != tc.trimmed {
					t.Fatalf("violation input = %v, want the trimmed command line %q (padding must not ride into the envelope)", v["input"], tc.trimmed)
				}
			}
		})
	}
}

// ---- usage errors: --batch requires --stage pre-tool and --json ---------------

func TestGuardBatchUsageErrors(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// --batch without --stage pre-tool: exit 1 (JSON mode: envelope on stdout).
	r := runGuard(t, bin, repo, env, []string{"guard", "--batch", "--json"}, "")
	if r.exit != 1 {
		t.Fatalf("--batch without --stage exit = %d, want 1: stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	var envDoc map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &envDoc); err != nil {
		t.Fatalf("usage envelope not JSON: %v (%q)", err, r.stdout)
	}
	errObj, _ := envDoc["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "usage" {
		t.Fatalf("usage error wrong: %v", envDoc["error"])
	}
	if !strings.Contains(errObj["message"].(string), "pre-tool") {
		t.Fatalf("usage message must name --stage pre-tool: %v", errObj["message"])
	}

	// --stage pre-commit + --batch: exit 1.
	r = runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-commit", "--batch", "--json"}, "")
	if r.exit != 1 {
		t.Fatalf("--stage pre-commit --batch exit = %d, want 1: stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}

	// --batch without --json: exit 1 (text mode: message on stderr).
	r = runGuard(t, bin, repo, env, []string{"guard", "--stage", "pre-tool", "--batch"}, "")
	if r.exit != 1 {
		t.Fatalf("--batch without --json exit = %d, want 1: stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	if !strings.Contains(r.stderr, "--json") {
		t.Fatalf("usage message must name --json: %q", r.stderr)
	}

	// --batch with the other input modes: exit 1, no silent downgrade.
	for _, extra := range [][]string{
		{"--stdin"},
		{"--paths"},
		{"--suite"},
		{"--hook", "git"},
	} {
		argv := append([]string{"guard", "--stage", "pre-tool", "--batch", "--json"}, extra...)
		r = runGuard(t, bin, repo, env, argv, "")
		if r.exit != 1 {
			t.Fatalf("--batch with %v exit = %d, want 1: stdout %q stderr %q", extra, r.exit, r.stdout, r.stderr)
		}
	}
}

// ---- the manifest gate runs before stdin is read -------------------------------

func TestGuardBatchManifestGate(t *testing.T) {
	bin := faustBin(t)
	env := runtimeEnv(t)

	// Missing manifest: exit 3, one envelope, no verdict lines.
	repo := fixtureRepo(t, "")
	r := runGuardBatch(t, bin, repo, env, "\"go build ./...\"\n", "--json")
	if r.exit != 3 {
		t.Fatalf("missing manifest exit = %d, want 3: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 1 {
		t.Fatalf("the manifest gate must serve one envelope and read no stdin, got %d lines", len(docs))
	}

	// Invalid manifest: exit 2.
	bad := fixtureRepo(t, strings.Replace(guardManifest, "boundaries:", "bogus_field:\n  x: 1\nboundaries:", 1))
	r = runGuardBatch(t, bin, bad, env, "\"go build ./...\"\n", "--json")
	if r.exit != 2 {
		t.Fatalf("invalid manifest exit = %d, want 2: stdout %q", r.exit, r.stdout)
	}
}

// ---- the always-blocked tier fires in batch too --------------------------------

func TestGuardBatchTierDenies(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardBatch(t, bin, repo, env, "\"git push --force origin main\"\n", "--json")
	if r.exit != 5 {
		t.Fatalf("tier batch exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 1 {
		t.Fatalf("expected 1 line, got %d", len(docs))
	}
	vs, _ := docs[0]["data"].(map[string]any)["violations"].([]any)
	if len(vs) != 1 {
		t.Fatalf("expected 1 tier violation, got %d: %v", len(vs), vs)
	}
	v, _ := vs[0].(map[string]any)
	if v["rule"] != "always_blocked" || v["pattern"] != "git-push-force" {
		t.Fatalf("tier violation wrong: %v", v)
	}
}

// ---- batch executes nothing and writes nothing ---------------------------------

func TestGuardBatchExecutesNothing(t *testing.T) {
	bin := faustBin(t)
	manifest := `version: 1
name: demo
short: demo
purpose: Batch execution-free gate test.
path: "."
boundaries:
  deny_commands:
    - "touch"
`
	repo := fixtureRepo(t, manifest)
	env := runtimeEnv(t)
	sentinel := filepath.Join(repo, "batch_sentinel.txt")

	before := snapshot(t, repo)
	r := runGuardBatch(t, bin, repo, env, "\"touch batch_sentinel.txt\"\n\"go build ./...\"\n", "--json")
	after := snapshot(t, repo)

	if r.exit != 5 {
		t.Fatalf("exit = %d, want 5: stdout %q", r.exit, r.stdout)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("a judged line was EXECUTED: sentinel file exists")
	}
	if len(before) != len(after) {
		t.Fatalf("batch wrote files: before %d, after %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("batch changed %q", k)
		}
	}
}

// ---- determinism: two runs, byte-identical --------------------------------------

func TestGuardBatchDeterministic(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	stdin := "\"go build ./...\"\n\"kubectl apply -f deploy.yaml\"\n\"cat secrets/key.pem\"\nnot-a-json\n"
	r1 := runGuardBatch(t, bin, repo, env, stdin, "--json")
	r2 := runGuardBatch(t, bin, repo, env, stdin, "--json")
	if r1.exit != r2.exit || r1.stdout != r2.stdout || r1.stderr != r2.stderr {
		t.Fatalf("batch is not deterministic:\n%+v\n%+v", r1, r2)
	}
}

// ---- an empty JSON string is the empty command line: allow ---------------------

func TestGuardBatchEmptyJSONStringAllows(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	// `""` is a valid JSON string carrying the empty command line — the same
	// reading single mode gives empty input: nothing to judge, allow.
	r := runGuardBatch(t, bin, repo, env, "\"\"\n", "--json")
	if r.exit != 0 {
		t.Fatalf("empty JSON string exit = %d, want 0: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 1 || batchLineDecision(t, docs[0]) != "allow" {
		t.Fatalf("empty JSON string must allow: %v", docs)
	}
}

// ---- no flag-based escape: --manifest naming a different manifest is exit 1 -----

func TestGuardBatchOtherManifestUsageExit1(t *testing.T) {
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
purpose: A benign manifest that must not change the batch verdict.
path: "."
`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := runGuardBatch(t, bin, repo, env, "\"cat secrets/key.pem\"\n", "--json", "--manifest", benign)
	if r.exit != 1 {
		t.Fatalf("--manifest <other> with batch exit = %d, want 1 (the verdict is a function of the repository's own manifest only): stdout %q stderr %q", r.exit, r.stdout, r.stderr)
	}
	msg := r.stderr + r.stdout
	for _, want := range []string{"--manifest", "pre-tool", "discovered"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("usage message must name %q: %q", want, msg)
		}
	}
}

// ---- the last line without a trailing newline is still judged -------------------

func TestGuardBatchLastLineWithoutTrailingNewline(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	r := runGuardBatch(t, bin, repo, env, "\"go build ./...\"", "--json")
	if r.exit != 0 {
		t.Fatalf("exit = %d, want 0: stdout %q", r.exit, r.stdout)
	}
	docs := batchJSONLines(t, r)
	if len(docs) != 1 || batchLineDecision(t, docs[0]) != "allow" {
		t.Fatalf("the last line without a trailing newline must be judged: %v", docs)
	}
}

// ---- the help text describes --batch ---------------------------------------------

func TestGuardBatchHelpNamesBatch(t *testing.T) {
	bin := faustBin(t)
	repo := fixtureRepo(t, guardManifest)
	env := runtimeEnv(t)

	h := runIn(t, bin, repo, env, "--help")
	if h.exit != 0 {
		t.Fatalf("--help exit = %d", h.exit)
	}
	if !strings.Contains(h.stdout, "--batch") {
		t.Fatalf("help must name --batch: %q", h.stdout)
	}
	if !strings.Contains(h.stdout, "JSONL") {
		t.Fatalf("help must describe the JSONL batch surface: %q", h.stdout)
	}
}
