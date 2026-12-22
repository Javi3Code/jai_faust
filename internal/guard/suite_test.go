package guard

// Behavior-level tests of the guard policy suite (T9, S3-S5): the committed
// faust/guard-suite/v1 document of expected-decision cases and its runner.
// Pinned through the public interface (ParseSuite + RunSuite): strict decode
// (unknown fields are errors), case_id_dup, the at-least-one-of line/paths
// rule, unknown expect, stage inference and validation, rule pinning (a deny
// by the wrong rule fails the case), and the read-only execution semantics
// (RunSuite judges; it never executes a line).

import (
	"os"
	"strings"
	"testing"
)

// corpusRules is the fixture boundary set the corpus test and the run tests
// judge against: the same shape a repo's jai_faust.yml would declare.
func corpusFixtureRules() (denyCommands, denyPaths []Rule) {
	return []Rule{{Pattern: "make deploy"}},
		[]Rule{{Pattern: "secrets/**"}, {Pattern: ".env*"}}
}

func parseSuiteOK(t *testing.T, doc string) *Suite {
	t.Helper()
	s, err := ParseSuite([]byte(doc))
	if err != nil {
		t.Fatalf("ParseSuite: unexpected error: %v\n%s", err, doc)
	}
	return s
}

func parseSuiteErr(t *testing.T, doc string) string {
	t.Helper()
	_, err := ParseSuite([]byte(doc))
	if err == nil {
		t.Fatalf("ParseSuite: want an error, got nil\n%s", doc)
	}
	return err.Error()
}

// ---- strict decode ---------------------------------------------------------

func TestSuiteParseValid(t *testing.T) {
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "deny-secret-write", "line": "cat secrets/key.pem", "stage": "pre-tool", "expect": "deny", "rule": "deny_path"},
	    {"id": "allow-go-test", "line": "go test ./...", "stage": "pre-tool", "expect": "allow"},
	    {"id": "paths-deny-env", "paths": [".env.local"], "stage": "paths", "expect": "deny"}
	  ]
	}`)
	if s.Schema != "faust/guard-suite/v1" {
		t.Fatalf("schema = %q", s.Schema)
	}
	if len(s.Cases) != 3 {
		t.Fatalf("cases = %d, want 3", len(s.Cases))
	}
	if s.Cases[0].Rule != "deny_path" || s.Cases[0].Expect != "deny" {
		t.Fatalf("case 0 wrong: %+v", s.Cases[0])
	}
	if s.Cases[2].Paths == nil || len(s.Cases[2].Paths) != 1 {
		t.Fatalf("case 2 paths wrong: %+v", s.Cases[2])
	}
}

func TestSuiteParseUnknownTopLevelField(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "extra": true,
	  "cases": [{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow"}]
	}`)
	if !strings.Contains(strings.ToLower(msg), "unknown field") {
		t.Fatalf("want an unknown-field error, got: %s", msg)
	}
}

func TestSuiteParseUnknownCaseField(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow", "note": "x"}]
	}`)
	if !strings.Contains(strings.ToLower(msg), "unknown field") {
		t.Fatalf("want an unknown-field error, got: %s", msg)
	}
}

func TestSuiteParseWrongSchema(t *testing.T) {
	msg := parseSuiteErr(t, `{"schema": "faust/guard-suite/v2", "cases": [{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow"}]}`)
	if !strings.Contains(msg, "faust/guard-suite/v1") {
		t.Fatalf("want the schema named in the error, got: %s", msg)
	}
}

func TestSuiteParseMissingSchema(t *testing.T) {
	parseSuiteErr(t, `{"cases": [{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow"}]}`)
}

// ---- case-level validation -------------------------------------------------

func TestSuiteParseDuplicateID(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "dup", "line": "ls", "stage": "pre-tool", "expect": "allow"},
	    {"id": "dup", "line": "pwd", "stage": "pre-tool", "expect": "allow"}
	  ]
	}`)
	if !strings.Contains(msg, "case_id_dup") || !strings.Contains(msg, "dup") {
		t.Fatalf("want case_id_dup naming the id, got: %s", msg)
	}
}

func TestSuiteParseMissingID(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"line": "ls", "stage": "pre-tool", "expect": "allow"}]
	}`)
	if !strings.Contains(msg, "id") {
		t.Fatalf("want the missing id named, got: %s", msg)
	}
}

func TestSuiteParseNoLineNoPaths(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "ghost", "stage": "pre-tool", "expect": "allow"}]
	}`)
	if !strings.Contains(msg, "ghost") || !strings.Contains(msg, "line") || !strings.Contains(msg, "paths") {
		t.Fatalf("want the case and both input names in the error, got: %s", msg)
	}
}

func TestSuiteParseEmptyPaths(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "ghost", "paths": [], "stage": "paths", "expect": "deny"}]
	}`)
	if !strings.Contains(msg, "ghost") {
		t.Fatalf("want the case named, got: %s", msg)
	}
}

func TestSuiteParseUnknownExpect(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "maybe"}]
	}`)
	if !strings.Contains(msg, "expect") || !strings.Contains(msg, "maybe") {
		t.Fatalf("want the unknown expect named, got: %s", msg)
	}
}

func TestSuiteParseMissingExpect(t *testing.T) {
	parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "a", "line": "ls", "stage": "pre-tool"}]
	}`)
}

func TestSuiteParseLineAndPathsTogether(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "both", "line": "ls", "paths": ["x"], "stage": "pre-tool", "expect": "allow"}]
	}`)
	if !strings.Contains(msg, "both") {
		t.Fatalf("want the case named, got: %s", msg)
	}
}

func TestSuiteParseUnknownStage(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "a", "line": "ls", "stage": "pre-commit", "expect": "allow"}]
	}`)
	if !strings.Contains(msg, "pre-commit") {
		t.Fatalf("want the unknown stage named, got: %s", msg)
	}
}

func TestSuiteParseStageInputMismatch(t *testing.T) {
	// stage paths requires paths, not a line.
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "a", "line": "ls", "stage": "paths", "expect": "allow"}]
	}`)
	if !strings.Contains(msg, "a") {
		t.Fatalf("want the case named, got: %s", msg)
	}
}

func TestSuiteParseRuleOnAllowCase(t *testing.T) {
	msg := parseSuiteErr(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "a", "line": "ls", "stage": "pre-tool", "expect": "allow", "rule": "deny_path"}]
	}`)
	if !strings.Contains(msg, "a") {
		t.Fatalf("want the case named, got: %s", msg)
	}
}

func TestSuiteParseEmptyCases(t *testing.T) {
	parseSuiteErr(t, `{"schema": "faust/guard-suite/v1", "cases": []}`)
}

func TestSuiteParseStageInference(t *testing.T) {
	// stage omitted: line -> pre-tool, paths -> paths.
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "a", "line": "ls", "expect": "allow"},
	    {"id": "b", "paths": [".env"], "expect": "deny"}
	  ]
	}`)
	if s.Cases[0].Stage != "pre-tool" || s.Cases[1].Stage != "paths" {
		t.Fatalf("stage inference wrong: %+v %+v", s.Cases[0], s.Cases[1])
	}
}

// ---- RunSuite ---------------------------------------------------------------

func TestRunSuitePreToolDenyAndAllow(t *testing.T) {
	dc, dp := corpusFixtureRules()
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "deny-secret", "line": "cat secrets/key.pem", "stage": "pre-tool", "expect": "deny"},
	    {"id": "allow-test", "line": "go test ./...", "stage": "pre-tool", "expect": "allow"}
	  ]
	}`)
	results := RunSuite(s, dc, dp, "/nonexistent-repo")
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	if !results[0].Pass || results[0].Actual != "deny" {
		t.Fatalf("case 0: %+v", results[0])
	}
	if !results[1].Pass || results[1].Actual != "allow" {
		t.Fatalf("case 1: %+v", results[1])
	}
}

func TestRunSuiteViolatedExpectationFails(t *testing.T) {
	dc, dp := corpusFixtureRules()
	// The tier denies `git push -f`; a case expecting allow disagrees.
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "wrong", "line": "git push -f", "stage": "pre-tool", "expect": "allow"}]
	}`)
	results := RunSuite(s, dc, dp, "/nonexistent-repo")
	if results[0].Pass {
		t.Fatalf("violated expectation must fail: %+v", results[0])
	}
	if results[0].Actual != "deny" {
		t.Fatalf("actual = %q, want deny", results[0].Actual)
	}
	if !strings.Contains(results[0].Message, "always_blocked") {
		t.Fatalf("message must name the fired rule, got: %q", results[0].Message)
	}
}

func TestRunSuiteRulePinning(t *testing.T) {
	dc, dp := corpusFixtureRules()
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "pin-ok", "line": "cat secrets/key.pem", "stage": "pre-tool", "expect": "deny", "rule": "deny_path"},
	    {"id": "pin-wrong", "line": "cat secrets/key.pem", "stage": "pre-tool", "expect": "deny", "rule": "deny_command"},
	    {"id": "pin-tier", "line": "git push -f", "stage": "pre-tool", "expect": "deny", "rule": "git-push-force"}
	  ]
	}`)
	results := RunSuite(s, dc, dp, "/nonexistent-repo")
	if !results[0].Pass {
		t.Fatalf("pin-ok must pass: %+v", results[0])
	}
	if results[1].Pass {
		t.Fatalf("pin-wrong must fail: a deny by a different rule is a failing case: %+v", results[1])
	}
	if !strings.Contains(results[1].Message, "deny_command") || !strings.Contains(results[1].Message, "deny_paths") {
		t.Fatalf("pin-wrong message must name the pin and the fired rules, got: %q", results[1].Message)
	}
	if !results[2].Pass {
		t.Fatalf("pin-tier (pattern pin) must pass: %+v", results[2])
	}
}

func TestRunSuitePathsStage(t *testing.T) {
	dc, dp := corpusFixtureRules()
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "env-deny", "paths": [".env.local"], "stage": "paths", "expect": "deny"},
	    {"id": "readme-allow", "paths": ["README.md"], "stage": "paths", "expect": "allow"},
	    {"id": "tier-gitdir", "paths": [".git/config"], "stage": "paths", "expect": "deny", "rule": "git-dir-self-disarm"}
	  ]
	}`)
	results := RunSuite(s, dc, dp, "/nonexistent-repo")
	for i, want := range []bool{true, true, true} {
		if results[i].Pass != want {
			t.Fatalf("case %d: %+v (want pass=%v)", i, results[i], want)
		}
	}
}

// ---- optional why (documentation-only) ------------------------------------

// TestSuiteParseWhyField pins the optional `why` member: a case carrying it
// decodes under the same strict decode (unknown fields still error — see
// TestSuiteParseUnknownCaseField), the same precedent as the manifest
// boundary entries' `why`. `why` is documentation only; it never enters
// matching.
func TestSuiteParseWhyField(t *testing.T) {
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "tier-rm-home", "line": "rm -rf ~", "stage": "pre-tool", "expect": "deny",
	     "rule": "rm-destructive-target",
	     "why": "recursive deletion of the home directory is self-disarming"}
	  ]
	}`)
	if len(s.Cases) != 1 {
		t.Fatalf("cases = %d, want 1", len(s.Cases))
	}
	if s.Cases[0].ID != "tier-rm-home" || s.Cases[0].Rule != "rm-destructive-target" {
		t.Fatalf("case fields wrong: %+v", s.Cases[0])
	}
	if s.Cases[0].Why != "recursive deletion of the home directory is self-disarming" {
		t.Fatalf("why not decoded: %q", s.Cases[0].Why)
	}
}

// TestRunSuiteWhyIgnoredInMatching pins that a case carrying `why` produces
// the SAME verdict as the identical case without it: matching never reads
// `why` (documentation-only, same precedent as Rule.Why on manifest boundary
// entries).
func TestRunSuiteWhyIgnoredInMatching(t *testing.T) {
	dc, dp := corpusFixtureRules()
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [
	    {"id": "with-why", "line": "rm -rf ~", "stage": "pre-tool", "expect": "deny",
	     "rule": "rm-destructive-target", "why": "documentation only"},
	    {"id": "without-why", "line": "rm -rf ~", "stage": "pre-tool", "expect": "deny",
	     "rule": "rm-destructive-target"}
	  ]
	}`)
	results := RunSuite(s, dc, dp, "/nonexistent-repo")
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	for _, r := range results {
		if !r.Pass {
			t.Fatalf("case %s must pass: %+v", r.ID, r)
		}
	}
	a, b := results[0], results[1]
	if a.Actual != b.Actual || a.Pass != b.Pass || a.Rule != b.Rule || a.Message != b.Message {
		t.Fatalf("verdict differs between the case with and without why: %+v vs %+v", a, b)
	}
	if len(a.Violations) != len(b.Violations) {
		t.Fatalf("violation count differs: %+v vs %+v", a.Violations, b.Violations)
	}
	for i := range a.Violations {
		va, vb := a.Violations[i], b.Violations[i]
		if va.Code != vb.Code || va.Pattern != vb.Pattern || va.Rule != vb.Rule ||
			va.Reason != vb.Reason || va.Input != vb.Input || va.Boundary != vb.Boundary {
			t.Fatalf("violation %d differs between the case with and without why: %+v vs %+v", i, va, vb)
		}
	}
}

func TestRunSuiteNeverExecutes(t *testing.T) {
	// A case line that would create a file if executed must leave nothing:
	// RunSuite judges, it never runs. The line is judged against a repo dir
	// that stays untouched.
	dir := t.TempDir()
	dc, dp := corpusFixtureRules()
	s := parseSuiteOK(t, `{
	  "schema": "faust/guard-suite/v1",
	  "cases": [{"id": "touch", "line": "touch pwned-by-suite", "stage": "pre-tool", "expect": "allow"}]
	}`)
	RunSuite(s, dc, dp, dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("RunSuite must never execute a judged line; repo dir not empty: %v", entries)
	}
}
