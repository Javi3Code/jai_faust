package manifest

// The harness-side invocation contract (faust-open-loops T6/S6, E3): the
// probabilistic (llm) stage may carry the deterministic invocation plan the
// harness executes — endpoint, prompt and budget_tokens — as OPTIONAL
// omitempty members. The contract is data: jai_faust never calls a model,
// never spawns and never opens a socket; these tests pin the decode side of
// the plan:
//
//   - a probabilistic stage carrying the plan decodes clean with every member;
//   - absent plan members decode as zero values (the key is absent, not
//     empty — the preservation floor);
//   - an unknown member under a stage is still unknown_field (strict decode
//     unchanged, exit 2 at every reader);
//   - encode/decode round-trips with the plan present are byte-stable.

import (
	"strings"
	"testing"
)

// harnessInvokeManifest declares one probabilistic stage carrying the full
// invocation plan: endpoint, prompt and budget_tokens.
const harnessInvokeManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: probabilistic
    stage: llm
    endpoint: http://127.0.0.1:8000
    prompt: summarize the diff
    budget_tokens: 2000
`

// --- decode: the plan decodes clean with every member -----------------------

func TestHarnessInvokeDecodePlan(t *testing.T) {
	m, issues := Parse([]byte(harnessInvokeManifest))
	if len(issues) != 0 {
		t.Fatalf("invocation-plan manifest must decode clean: %v", issues)
	}
	if len(m.Harness) != 1 {
		t.Fatalf("len(Harness) = %d, want 1", len(m.Harness))
	}
	s := m.Harness[0]
	if s.Kind != "probabilistic" || s.Stage != "llm" {
		t.Fatalf("harness[0] = %+v, want probabilistic/llm", s)
	}
	if s.Endpoint != "http://127.0.0.1:8000" {
		t.Fatalf("endpoint = %q, want the declared endpoint", s.Endpoint)
	}
	if s.Prompt != "summarize the diff" {
		t.Fatalf("prompt = %q, want the declared prompt", s.Prompt)
	}
	if s.BudgetTokens == nil || *s.BudgetTokens != 2000 {
		t.Fatalf("budget_tokens = %v, want 2000", s.BudgetTokens)
	}
}

// --- preservation floor: absent plan members are zero values ----------------

func TestHarnessInvokeAbsentMembersAreZero(t *testing.T) {
	m, issues := Parse([]byte(harnessManifest))
	if len(issues) != 0 {
		t.Fatalf("harness manifest must decode clean: %v", issues)
	}
	// harness[2] is the probabilistic stage without any plan member: the
	// absent members decode as zero values — the key is absent, not empty.
	s := m.Harness[2]
	if s.Kind != "probabilistic" || s.Stage != "llm" {
		t.Fatalf("harness[2] = %+v, want probabilistic/llm", s)
	}
	if s.Endpoint != "" {
		t.Fatalf("endpoint = %q, want the empty string (absent)", s.Endpoint)
	}
	if s.Prompt != "" {
		t.Fatalf("prompt = %q, want the empty string (absent)", s.Prompt)
	}
	if s.BudgetTokens != nil {
		t.Fatalf("budget_tokens = %v, want nil (absent)", *s.BudgetTokens)
	}
}

// --- strict decode unchanged: an unknown member under the stage --------------

func TestHarnessInvokeUnknownMemberStillRefused(t *testing.T) {
	_, issues := Parse([]byte(strings.Replace(harnessInvokeManifest,
		"    budget_tokens: 2000\n", "    budget_tokens: 2000\n    bogus: yes\n", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "unknown_field" {
		t.Fatalf("code = %q, want unknown_field (strict decode unchanged)", iss.Code)
	}
	if !strings.Contains(iss.Message, "bogus") {
		t.Fatalf("message = %q, want it to name the bogus member", iss.Message)
	}
}

// --- idempotency: the plan round-trips byte-stably --------------------------

func TestHarnessInvokeRoundTripByteStable(t *testing.T) {
	m, issues := Parse([]byte(harnessInvokeManifest))
	if len(issues) != 0 {
		t.Fatalf("invocation-plan manifest must decode clean: %v", issues)
	}
	first, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	m2, issues := Parse(first)
	if len(issues) != 0 {
		t.Fatalf("re-decode must be clean: %v", issues)
	}
	second, err := Encode(m2)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Fatalf("encode round-trip is not byte-stable:\nA: %s\nB: %s", first, second)
	}
	// The plan survives the round-trip with every member.
	s := m2.Harness[0]
	if s.Endpoint != "http://127.0.0.1:8000" || s.Prompt != "summarize the diff" ||
		s.BudgetTokens == nil || *s.BudgetTokens != 2000 {
		t.Fatalf("round-trip lost the invocation plan: %+v", s)
	}
}
