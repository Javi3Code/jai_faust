package manifest

// The declarative harness surface (T3 of odd/tasks/faust-harness-major.md,
// Spec S3): the additive top-level `harness` list of stages composing
// deterministic and probabilistic stages as configuration. These tests pin
// the decode contract:
//
//   - a manifest declaring deterministic+probabilistic stages decodes clean,
//     in declaration order, with every member;
//   - an absent harness decodes clean and yields nil (the preservation
//     floor at the decode layer);
//   - an unknown stage kind is refused fail-closed (invalid_enum, exit 2 at
//     every reader);
//   - an unknown member under a stage is unknown_field (strict decode);
//   - the kind-specific reference is required and code-owned: a deterministic
//     stage needs a documented gate, a probabilistic stage a documented
//     stage, and the other kind's member does not belong to it;
//   - the optional when reuses the existing trigger grammar, restricted to
//     task_match|always;
//   - idempotency: encode/decode round-trips are byte-stable.

import (
	"strings"
	"testing"
)

const harnessManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: deterministic
    gate: guard
  - kind: deterministic
    gate: contract
    when: task_match
  - kind: probabilistic
    stage: llm
    when: always
`

const harnessPlainManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// --- decode: declared stages ----------------------------------------------

func TestHarnessDecodeDeclaredStages(t *testing.T) {
	m, issues := Parse([]byte(harnessManifest))
	if len(issues) != 0 {
		t.Fatalf("harness manifest must decode clean: %v", issues)
	}
	if len(m.Harness) != 3 {
		t.Fatalf("len(Harness) = %d, want 3", len(m.Harness))
	}
	// Declaration order is the composition order: the list is ordered.
	if m.Harness[0].Kind != "deterministic" || m.Harness[0].Gate != "guard" ||
		m.Harness[0].Stage != "" || m.Harness[0].When != "" {
		t.Fatalf("harness[0] = %+v, want deterministic/guard", m.Harness[0])
	}
	if m.Harness[1].Kind != "deterministic" || m.Harness[1].Gate != "contract" ||
		m.Harness[1].When != "task_match" {
		t.Fatalf("harness[1] = %+v, want deterministic/contract/task_match", m.Harness[1])
	}
	if m.Harness[2].Kind != "probabilistic" || m.Harness[2].Stage != "llm" ||
		m.Harness[2].Gate != "" || m.Harness[2].When != "always" {
		t.Fatalf("harness[2] = %+v, want probabilistic/llm/always", m.Harness[2])
	}
}

// --- preservation floor: absent harness ------------------------------------

func TestHarnessAbsentDecodesClean(t *testing.T) {
	m, issues := Parse([]byte(harnessPlainManifest))
	if len(issues) != 0 {
		t.Fatalf("plain manifest must decode clean: %v", issues)
	}
	if m.Harness != nil {
		t.Fatalf("Harness = %+v, want nil (the key is absent, not empty)", m.Harness)
	}
}

// --- strict decode: unknown stage kind -------------------------------------

func TestHarnessUnknownStageKind(t *testing.T) {
	_, issues := Parse([]byte(strings.Replace(harnessManifest,
		"kind: deterministic", "kind: magic", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "invalid_enum" {
		t.Fatalf("code = %q, want invalid_enum", iss.Code)
	}
	if iss.Field != "harness[0].kind" {
		t.Fatalf("field = %q, want harness[0].kind", iss.Field)
	}
}

// --- strict decode: unknown member under a stage ----------------------------

func TestHarnessUnknownMember(t *testing.T) {
	_, issues := Parse([]byte(strings.Replace(harnessManifest,
		"    gate: guard\n", "    gate: guard\n    bogus: yes\n", 1)))
	if len(issues) != 1 {
		t.Fatalf("issues = %v, want exactly one", issues)
	}
	iss := issues[0]
	if iss.Code != "unknown_field" {
		t.Fatalf("code = %q, want unknown_field", iss.Code)
	}
	// The strict-decode issue names the offending member in its message
	// (the Field is empty: the decoder reports the type path, not the index).
	if !strings.Contains(iss.Message, "bogus") {
		t.Fatalf("message = %q, want it to name the bogus member", iss.Message)
	}
}

// --- kind-specific reference: required and code-owned -----------------------

func TestHarnessDeterministicRequiresGate(t *testing.T) {
	_, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: deterministic
`))
	if len(issues) != 1 || issues[0].Code != "missing_field" || issues[0].Field != "harness[0].gate" {
		t.Fatalf("issues = %v, want one missing_field at harness[0].gate", issues)
	}
}

func TestHarnessProbabilisticRequiresStage(t *testing.T) {
	_, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: probabilistic
`))
	if len(issues) != 1 || issues[0].Code != "missing_field" || issues[0].Field != "harness[0].stage" {
		t.Fatalf("issues = %v, want one missing_field at harness[0].stage", issues)
	}
}

func TestHarnessUnknownGate(t *testing.T) {
	_, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: deterministic
    gate: deploy
`))
	if len(issues) != 1 || issues[0].Code != "invalid_enum" || issues[0].Field != "harness[0].gate" {
		t.Fatalf("issues = %v, want one invalid_enum at harness[0].gate", issues)
	}
}

func TestHarnessUnknownProbabilisticStage(t *testing.T) {
	_, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: probabilistic
    stage: gpt
`))
	if len(issues) != 1 || issues[0].Code != "invalid_enum" || issues[0].Field != "harness[0].stage" {
		t.Fatalf("issues = %v, want one invalid_enum at harness[0].stage", issues)
	}
}

func TestHarnessGateDoesNotBelongToProbabilisticStage(t *testing.T) {
	_, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: probabilistic
    stage: llm
    gate: guard
`))
	if len(issues) != 1 || issues[0].Code != "decode_error" || issues[0].Field != "harness[0].gate" {
		t.Fatalf("issues = %v, want one decode_error at harness[0].gate", issues)
	}
}

func TestHarnessStageDoesNotBelongToDeterministicStage(t *testing.T) {
	_, issues := Parse([]byte(`version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
harness:
  - kind: deterministic
    gate: guard
    stage: llm
`))
	if len(issues) != 1 || issues[0].Code != "decode_error" || issues[0].Field != "harness[0].stage" {
		t.Fatalf("issues = %v, want one decode_error at harness[0].stage", issues)
	}
}

// --- the optional when reuses the existing trigger grammar ------------------

func TestHarnessWhenEnum(t *testing.T) {
	for _, when := range HarnessWhenOrder {
		src := strings.Replace(harnessManifest, "    when: task_match\n",
			"    when: "+when+"\n", 1)
		if _, issues := Parse([]byte(src)); len(issues) != 0 {
			t.Fatalf("when=%s must parse clean: %v", when, issues)
		}
	}
	_, issues := Parse([]byte(strings.Replace(harnessManifest,
		"    when: task_match\n", "    when: check_failed\n", 1)))
	if len(issues) != 1 || issues[0].Code != "invalid_enum" || issues[0].Field != "harness[1].when" {
		t.Fatalf("issues = %v, want one invalid_enum at harness[1].when", issues)
	}
}

// --- idempotency: encode/decode round-trip is byte-stable -------------------

func TestHarnessEncodeRoundTrip(t *testing.T) {
	m, issues := Parse([]byte(harnessManifest))
	if len(issues) != 0 {
		t.Fatalf("harness manifest must decode clean: %v", issues)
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
	// The harness section survives the round-trip with its members and order.
	if len(m2.Harness) != 3 || m2.Harness[0].Gate != "guard" ||
		m2.Harness[2].Kind != "probabilistic" || m2.Harness[2].Stage != "llm" {
		t.Fatalf("round-trip lost the harness surface: %+v", m2.Harness)
	}
}
