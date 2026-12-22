package manifest

// The declarative harness surface (T3 of odd/tasks/faust-harness-major.md,
// Spec S3): the additive top-level `harness` list of stages that composes
// deterministic and probabilistic stages as configuration — "faust states,
// harness loads".
//
// Each stage has a kind:
//
//   - deterministic: references an existing deterministic gate (guard,
//     contract, grant) — evaluated read-only to a verdict by the harness
//     that loads the document; it does not change guard behavior;
//   - probabilistic: declares an LLM stage (llm) — DECLARED ONLY: jai_faust
//     never executes it, never calls a connector or an LLM (that is a later
//     unit); the declaration renders as a declaration.
//
// The surface is config/knowledge, never an activation surface: nothing here
// is executed, resolved to a binary path, spawned or granted — no
// capability, no fingerprint, no grant interaction, no exit-code change, no
// spawn behavior (invariant 9). The enums live in code and the served schema
// derives from them, so a manifest can use a value, never invent one: an
// unknown stage kind, gate, stage or when is invalid_enum (exit 2 at decode,
// fail-closed), a missing kind-specific reference is missing_field (exit 2),
// and the other kind's member does not belong to a stage (decode_error,
// exit 2). A manifest without the surface decodes and encodes exactly as
// before (additive within version 1): the key is absent, not empty.

import (
	"fmt"
	"strings"
)

// HarnessStageKindOrder is the documented stage-kind enum: the values a
// harness stage may declare. The list lives in code and the served schema
// derives its enum from it, so the schema cannot drift from the decoder; a
// manifest can use a value, never invent one (an outside value is
// invalid_enum, exit 2 at decode).
var HarnessStageKindOrder = []string{"deterministic", "probabilistic"}

const (
	// HarnessStageDeterministic references an existing deterministic gate
	// (HarnessGateOrder), evaluated read-only to a verdict by the harness
	// that loads the document. It does not change guard behavior.
	HarnessStageDeterministic = "deterministic"
	// HarnessStageProbabilistic declares an LLM stage (HarnessStageOrder).
	// DECLARED ONLY: jai_faust never executes it and never calls a
	// connector or an LLM — the declaration renders as a declaration.
	HarnessStageProbabilistic = "probabilistic"
)

// HarnessGateOrder is the documented deterministic-gate set: the existing
// deterministic gates a deterministic stage may reference. Like the class
// table (BoundaryClassOrder) the set lives in code and a manifest can use a
// gate, never invent one (an outside value is invalid_enum, exit 2). The
// gate is a reference: jai_faust evaluates nothing here — the harness that
// loads the document reads the declaration (invariant 9).
var HarnessGateOrder = []string{"guard", "contract", "grant"}

// HarnessStageOrder is the documented probabilistic-stage set: the LLM
// stages a probabilistic stage may declare. The set lives in code and the
// served schema derives from it; a manifest can use a value, never invent
// one (an outside value is invalid_enum, exit 2). DECLARED ONLY in this
// unit: nothing executes a probabilistic stage — no connector, no LLM call.
var HarnessStageOrder = []string{"llm"}

// HarnessWhenOrder is the documented when enum for harness stages: the
// subset of the existing trigger grammar (PromptWhenOrder) a stage may
// carry — task_match | always. check_failed is not a harness-stage
// condition. The list lives in code and the served schema derives from it;
// an outside value is invalid_enum, exit 2. Absent means unconditional (the
// stage participates always).
var HarnessWhenOrder = []string{"task_match", "always"}

// HarnessStage is one harness[] entry (harness-major T3): a stage of the
// declarative composition. kind (HarnessStageKindOrder) is required; the
// kind-specific reference is required and code-owned — gate
// (HarnessGateOrder) for a deterministic stage, stage (HarnessStageOrder)
// for a probabilistic stage — and the other kind's member does not belong to
// a stage; when (HarnessWhenOrder) is optional. The stage is data: `show`
// and `session` render it, nothing executes it (invariant 9).
//
// The invocation-plan members (faust-open-loops T6/S6, E3) are the
// harness-side invocation contract: endpoint, prompt and budget_tokens are
// the deterministic plan the harness executes for a probabilistic (llm)
// stage. They are optional and omitempty — absent means the member does not
// ride — and follow the existing budget member precedent (ContextTask.
// BudgetTokens, manifest.go): a pointer int, nil meaning absent/unlimited,
// like the U7 budgets group. DECLARED ONLY: jai_faust never calls a model,
// never spawns and never opens a socket to serve the plan — the contract is
// data, emitted on the show/session JSON faces and executed by the harness
// that loads the document.
type HarnessStage struct {
	Kind  string `yaml:"kind"`
	Gate  string `yaml:"gate,omitempty"`
	Stage string `yaml:"stage,omitempty"`
	When  string `yaml:"when,omitempty"`
	// Endpoint names where the model would be reached (a URL or host:port
	// the harness resolves). Pure data: jai_faust never connects.
	Endpoint string `yaml:"endpoint,omitempty"`
	// Prompt is the prompt text the harness would send. Pure data: never an
	// injected prompt, never executed by jai_faust.
	Prompt string `yaml:"prompt,omitempty"`
	// BudgetTokens is the stage's token ceiling (U7 style): nil means
	// absent/unlimited. Declarative: jai_faust never enforces it.
	BudgetTokens *int `yaml:"budget_tokens,omitempty"`
}

func isHarnessStageKind(s string) bool {
	for _, k := range HarnessStageKindOrder {
		if k == s {
			return true
		}
	}
	return false
}

func isHarnessGate(s string) bool {
	for _, g := range HarnessGateOrder {
		if g == s {
			return true
		}
	}
	return false
}

func isHarnessStage(s string) bool {
	for _, st := range HarnessStageOrder {
		if st == s {
			return true
		}
	}
	return false
}

func isHarnessWhen(s string) bool {
	for _, w := range HarnessWhenOrder {
		if w == s {
			return true
		}
	}
	return false
}

// validateHarness reports every structural problem of the harness section as
// an Issue, fail-closed at decode time:
//
//   - kind: required, one of HarnessStageKindOrder (missing_field /
//     invalid_enum)
//   - deterministic: gate required, one of HarnessGateOrder (missing_field /
//     invalid_enum); stage does not belong to the kind (decode_error)
//   - probabilistic: stage required, one of HarnessStageOrder (missing_field
//     / invalid_enum); gate does not belong to the kind (decode_error)
//   - when: when present, one of HarnessWhenOrder (invalid_enum)
//
// Every problem is reported with exit 2 at every manifest reader (validate,
// show, session, …). An unknown kind refuses the stage itself: the
// kind-specific reference checks are skipped for it, so one invented value
// never cascades into a pile of derived violations.
func validateHarness(stages []HarnessStage) []Issue {
	var issues []Issue
	for i := range stages {
		s := &stages[i]
		kindField := fmt.Sprintf("harness[%d].kind", i)
		switch {
		case s.Kind == "":
			issues = append(issues, Issue{
				Code:    "missing_field",
				Message: "harness[].kind is required",
				Field:   kindField,
			})
		case !isHarnessStageKind(s.Kind):
			issues = append(issues, Issue{
				Code: "invalid_enum",
				Message: fmt.Sprintf("harness stage kind %q is not one of the documented values: %s",
					s.Kind, strings.Join(HarnessStageKindOrder, ", ")),
				Field: kindField,
			})
		}
		switch s.Kind {
		case HarnessStageDeterministic:
			gateField := fmt.Sprintf("harness[%d].gate", i)
			switch {
			case s.Gate == "":
				issues = append(issues, Issue{
					Code:    "missing_field",
					Message: "harness[].gate is required when kind is deterministic",
					Field:   gateField,
				})
			case !isHarnessGate(s.Gate):
				issues = append(issues, Issue{
					Code: "invalid_enum",
					Message: fmt.Sprintf("harness gate %q is not one of the documented values: %s",
						s.Gate, strings.Join(HarnessGateOrder, ", ")),
					Field: gateField,
				})
			}
			if s.Stage != "" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("harness[%d].stage does not belong to a deterministic stage", i),
					Field:   fmt.Sprintf("harness[%d].stage", i),
				})
			}
		case HarnessStageProbabilistic:
			stageField := fmt.Sprintf("harness[%d].stage", i)
			switch {
			case s.Stage == "":
				issues = append(issues, Issue{
					Code:    "missing_field",
					Message: "harness[].stage is required when kind is probabilistic",
					Field:   stageField,
				})
			case !isHarnessStage(s.Stage):
				issues = append(issues, Issue{
					Code: "invalid_enum",
					Message: fmt.Sprintf("harness stage %q is not one of the documented values: %s",
						s.Stage, strings.Join(HarnessStageOrder, ", ")),
					Field: stageField,
				})
			}
			if s.Gate != "" {
				issues = append(issues, Issue{
					Code:    "decode_error",
					Message: fmt.Sprintf("harness[%d].gate does not belong to a probabilistic stage", i),
					Field:   fmt.Sprintf("harness[%d].gate", i),
				})
			}
		}
		if s.When != "" && !isHarnessWhen(s.When) {
			issues = append(issues, Issue{
				Code: "invalid_enum",
				Message: fmt.Sprintf("harness when %q is not one of the documented values: %s",
					s.When, strings.Join(HarnessWhenOrder, ", ")),
				Field: fmt.Sprintf("harness[%d].when", i),
			})
		}
	}
	return issues
}
