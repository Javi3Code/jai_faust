package guard

// Guard explainability tests (T1, S3-S4): every violation carries a stable
// rule id naming the exact manifest field that fired and a reason that is
// failure-as-instruction text; the text form is one tight line per
// violation. Existing matching behavior and violation fields are preserved
// byte-for-byte (PRESERVE cases at the bottom).

import (
	"encoding/json"
	"strings"
	"testing"
)

// ---- rule id + reason on deny_commands ------------------------------------

func TestCheckCommandsCarriesRuleAndReason(t *testing.T) {
	rules := []Rule{
		{Pattern: "git push --force"},
		{Pattern: "kubectl apply", Why: "the production cluster is owned by the deploy pipeline"},
	}
	vs := CheckCommands("kubectl apply -f deploy.yaml", rules)
	if len(vs) != 1 {
		t.Fatalf("CheckCommands violations = %d, want 1: %+v", len(vs), vs)
	}
	v := vs[0]
	// Existing fields preserved (PRESERVE).
	if v.Code != "deny_command" {
		t.Errorf("code = %q, want deny_command", v.Code)
	}
	if v.Pattern != "kubectl apply" {
		t.Errorf("pattern = %q, want the manifest entry", v.Pattern)
	}
	if v.Input != "kubectl apply -f deploy.yaml" {
		t.Errorf("input = %q, want the command line", v.Input)
	}
	if v.Boundary != "boundaries.deny_commands[1]" {
		t.Errorf("boundary = %q, want boundaries.deny_commands[1]", v.Boundary)
	}
	// New additive fields (T1).
	if v.Rule != "deny_commands[1]" {
		t.Errorf("rule = %q, want deny_commands[1]", v.Rule)
	}
	if !strings.Contains(v.Reason, "denied by boundaries.deny_commands[1]") {
		t.Errorf("reason must name the boundary field: %q", v.Reason)
	}
	if !strings.Contains(v.Reason, "the production cluster is owned by the deploy pipeline") {
		t.Errorf("reason must carry the manifest why: %q", v.Reason)
	}
	if !strings.Contains(v.Reason, "ask the repo owner or use an allowed command") {
		t.Errorf("reason must be failure-as-instruction: %q", v.Reason)
	}
}

func TestCheckCommandsReasonWithoutWhy(t *testing.T) {
	rules := []Rule{{Pattern: "git push --force"}}
	vs := CheckCommands("git push --force origin main", rules)
	if len(vs) != 1 {
		t.Fatalf("CheckCommands violations = %d, want 1", len(vs))
	}
	v := vs[0]
	if v.Rule != "deny_commands[0]" {
		t.Errorf("rule = %q, want deny_commands[0]", v.Rule)
	}
	if v.Reason != "this command is denied by boundaries.deny_commands[0]; ask the repo owner or use an allowed command" {
		t.Errorf("reason = %q, want the instruction without a why", v.Reason)
	}
}

// ---- rule id + reason on deny_paths ---------------------------------------

func TestCheckPathsCarriesRuleAndReason(t *testing.T) {
	rules := []Rule{
		{Pattern: "docs/**"},
		{Pattern: "secrets/**", Why: "credentials must never be read by an agent"},
	}
	vs := CheckPaths([]string{"secrets/key.pem"}, rules)
	if len(vs) != 1 {
		t.Fatalf("CheckPaths violations = %d, want 1: %+v", len(vs), vs)
	}
	v := vs[0]
	// Existing fields preserved (PRESERVE).
	if v.Code != "deny_path" {
		t.Errorf("code = %q, want deny_path", v.Code)
	}
	if v.Pattern != "secrets/**" {
		t.Errorf("pattern = %q, want secrets/**", v.Pattern)
	}
	if v.Input != "secrets/key.pem" {
		t.Errorf("input = %q, want the judged path", v.Input)
	}
	if v.Boundary != "boundaries.deny_paths[1]" {
		t.Errorf("boundary = %q, want boundaries.deny_paths[1]", v.Boundary)
	}
	// New additive fields (T1).
	if v.Rule != "deny_paths[1]" {
		t.Errorf("rule = %q, want deny_paths[1]", v.Rule)
	}
	if v.Reason != "this path is denied by boundaries.deny_paths[1]: credentials must never be read by an agent; ask the repo owner or use an allowed path" {
		t.Errorf("reason = %q, want the failure-as-instruction text with the why", v.Reason)
	}
}

func TestCheckPathsReasonWithoutWhy(t *testing.T) {
	rules := []Rule{{Pattern: "secrets/**"}}
	vs := CheckPaths([]string{"secrets/key.pem"}, rules)
	if len(vs) != 1 {
		t.Fatalf("CheckPaths violations = %d, want 1", len(vs))
	}
	if want := "this path is denied by boundaries.deny_paths[0]; ask the repo owner or use an allowed path"; vs[0].Reason != want {
		t.Errorf("reason = %q, want %q", vs[0].Reason, want)
	}
}

// ---- pre-tool: both sides carry rule + reason ------------------------------

func TestCheckCommandLineBothSidesCarryRuleAndReason(t *testing.T) {
	// The fixture command is deliberately NOT an always-blocked tier shape
	// (T3): the tier short-circuits CheckCommandLine, so a tier command would
	// never reach the manifest-boundary explainability this test pins. A
	// non-tier command keeps testing the deny_commands + deny_paths pair.
	cmdRules := []Rule{{Pattern: "kubectl apply", Why: "the production cluster is owned by the deploy pipeline"}}
	pathRules := []Rule{{Pattern: "secrets/**"}}
	vs := CheckCommandLine("kubectl apply -f deploy.yaml && cat secrets/key.pem", cmdRules, pathRules, t.TempDir())
	if len(vs) != 2 {
		t.Fatalf("CheckCommandLine violations = %d, want 2 (one per side): %+v", len(vs), vs)
	}
	var sawCommand, sawPath bool
	for _, v := range vs {
		switch v.Code {
		case "deny_command":
			sawCommand = true
			if v.Rule != "deny_commands[0]" {
				t.Errorf("command rule = %q, want deny_commands[0]", v.Rule)
			}
			if !strings.Contains(v.Reason, "the production cluster is owned by the deploy pipeline") {
				t.Errorf("command reason must carry the why: %q", v.Reason)
			}
			if !strings.Contains(v.Reason, "ask the repo owner or use an allowed command") {
				t.Errorf("command reason must be failure-as-instruction: %q", v.Reason)
			}
		case "deny_path":
			sawPath = true
			if v.Rule != "deny_paths[0]" {
				t.Errorf("path rule = %q, want deny_paths[0]", v.Rule)
			}
			if !strings.Contains(v.Reason, "ask the repo owner or use an allowed path") {
				t.Errorf("path reason must be failure-as-instruction: %q", v.Reason)
			}
		default:
			t.Errorf("unexpected code %q", v.Code)
		}
	}
	if !sawCommand || !sawPath {
		t.Fatalf("expected one violation per side, got %+v", vs)
	}
}

// ---- JSON: additive fields on the existing violation object ---------------

func TestViolationJSONIsAdditive(t *testing.T) {
	v := Violation{
		Code:     "deny_path",
		Pattern:  "secrets/**",
		Input:    "secrets/key.pem",
		Boundary: "boundaries.deny_paths[0]",
		Rule:     "deny_paths[0]",
		Reason:   "this path is denied by boundaries.deny_paths[0]; ask the repo owner or use an allowed path",
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Existing fields keep their names; new fields are additive.
	for _, k := range []string{"code", "pattern", "input", "boundary", "rule", "reason"} {
		if _, ok := m[k]; !ok {
			t.Errorf("violation JSON missing %q: %s", k, b)
		}
	}
	if m["code"] != "deny_path" || m["pattern"] != "secrets/**" || m["input"] != "secrets/key.pem" ||
		m["boundary"] != "boundaries.deny_paths[0]" || m["rule"] != "deny_paths[0]" {
		t.Errorf("violation JSON values wrong: %s", b)
	}
}

// ---- text: one tight line per violation (S4) -------------------------------

func TestViolationTextLine(t *testing.T) {
	v := Violation{
		Rule:    "deny_paths[0]",
		Pattern: "secrets/**",
		Input:   "secrets/key.pem",
		Reason:  "this path is denied by boundaries.deny_paths[0]: credentials must never be read by an agent; ask the repo owner or use an allowed path",
	}
	line := v.TextLine()
	if strings.Contains(line, "\n") {
		t.Errorf("text line must be one line, never a dump: %q", line)
	}
	for _, want := range []string{"deny_paths[0]", "secrets/key.pem", "secrets/**", "credentials must never be read by an agent", "ask the repo owner or use an allowed path"} {
		if !strings.Contains(line, want) {
			t.Errorf("text line %q must carry %q", line, want)
		}
	}
}

// ---- PRESERVE: existing matching behavior is unchanged ---------------------

func TestPreserveTokenPrefixMatching(t *testing.T) {
	rules := []Rule{{Pattern: "git push --force"}}
	// Whitespace normalization still matches.
	if vs := CheckCommands("git  push  --force  origin main", rules); len(vs) != 1 {
		t.Errorf("normalized spaces must still match: %+v", vs)
	}
	// Reordered flags still do NOT match (honest limit, SPEC §3.2).
	if vs := CheckCommands("git --no-pager push --force", rules); len(vs) != 0 {
		t.Errorf("reordered flags must not match: %+v", vs)
	}
	// Empty entries still skipped.
	if vs := CheckCommands("anything", []Rule{{Pattern: "   "}}); len(vs) != 0 {
		t.Errorf("empty entry must be skipped: %+v", vs)
	}
}

func TestPreserveGlobMatching(t *testing.T) {
	rules := []Rule{{Pattern: "secrets/**"}, {Pattern: ".env*"}}
	vs := CheckPaths([]string{"secrets/a/b.txt", ".env.local", "src/main.go"}, rules)
	if len(vs) != 2 {
		t.Fatalf("CheckPaths violations = %d, want 2: %+v", len(vs), vs)
	}
	if vs[0].Rule != "deny_paths[0]" || vs[1].Rule != "deny_paths[1]" {
		t.Errorf("rule ids wrong: %+v", vs)
	}
}

func TestPreserveNoRulesNoViolations(t *testing.T) {
	if vs := CheckCommands("git push --force", nil); len(vs) != 0 {
		t.Errorf("no rules must yield no violations: %+v", vs)
	}
	if vs := CheckPaths([]string{"secrets/a"}, nil); len(vs) != 0 {
		t.Errorf("no rules must yield no violations: %+v", vs)
	}
}
