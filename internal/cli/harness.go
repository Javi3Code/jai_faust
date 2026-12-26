package cli

// The declarative harness surface (T3 of odd/tasks/faust-harness-major.md,
// Spec S3): the additive top-level `harness` list of stages composing
// deterministic and probabilistic stages as configuration. This file owns
// the JSON/text faces shared by `show` and `session` — the same
// declaration-only discipline the hooks face (hooks.go) follows.
//
// The surface is config/knowledge, never an activation surface: nothing
// executes (a probabilistic stage is DECLARED ONLY — no connector, no LLM
// call), no grant, capability, fingerprint or spawn behavior is involved,
// and no exit-code meaning changes. The whole key is omitted when the
// manifest declares no stages, so an undeclared manifest's envelope is
// byte-identical to what it was before the surface existed.

import (
	"fmt"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// harnessStageFace is the JSON face of one harness[] stage: the declaration
// as declarative knowledge. The kind-specific reference (gate for a
// deterministic stage, stage for a probabilistic one) and the optional when
// ride only when declared; the whole key is omitted when the manifest
// declares no stages. Shared by the show and session faces.
//
// The invocation-plan members (faust-open-loops T6/S6, E3) — endpoint,
// prompt and budget_tokens — are the harness-side invocation contract: the
// deterministic plan the harness executes for a probabilistic (llm) stage.
// They ride only when declared (omitempty, never empty) and are emitted on
// the show/session JSON faces ONLY — the text faces stay unchanged. The
// emission is pure data: encoding/json renders struct fields in declaration
// order, so the plan is byte-stable (same input → same bytes), and nothing
// here calls a model, spawns or opens a socket.
type harnessStageFace struct {
	Kind  string `json:"kind"`
	Gate  string `json:"gate,omitempty"`
	Stage string `json:"stage,omitempty"`
	When  string `json:"when,omitempty"`
	// Endpoint, Prompt and BudgetTokens are the invocation-plan members:
	// optional, omitempty, emitted only when declared. BudgetTokens is a
	// pointer so an absent budget is omitted, never zero.
	Endpoint     string `json:"endpoint,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
	BudgetTokens *int   `json:"budget_tokens,omitempty"`
}

// harnessFaceFrom maps the decoded manifest harness surface to its JSON
// face; nil when the manifest declares no stages (the key is absent, not
// empty). The mapping is pure data: it takes no client and makes no request
// (the invocation plan is DECLARED ONLY — jai_faust never calls a model).
func harnessFaceFrom(m *manifest.Manifest) []harnessStageFace {
	if m == nil || len(m.Harness) == 0 {
		return nil
	}
	stages := make([]harnessStageFace, 0, len(m.Harness))
	for _, s := range m.Harness {
		stages = append(stages, harnessStageFace{
			Kind:         s.Kind,
			Gate:         s.Gate,
			Stage:        s.Stage,
			When:         s.When,
			Endpoint:     s.Endpoint,
			Prompt:       s.Prompt,
			BudgetTokens: s.BudgetTokens,
		})
	}
	return stages
}

// harnessLine renders the declared harness surface as one compact session
// text line: one `<kind>:<ref>` entry per stage in declaration order, the
// when annotation riding only when declared — "-" when the surface is
// declared but empty.
func harnessLine(stages []harnessStageFace) string {
	if len(stages) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(stages))
	for _, s := range stages {
		ref := s.Gate
		if ref == "" {
			ref = s.Stage
		}
		entry := s.Kind + ":" + ref
		if s.When != "" {
			entry += "(when:" + s.When + ")"
		}
		parts = append(parts, entry)
	}
	return strings.Join(parts, ", ")
}

// harnessStageTextLine renders one declared harness stage as one compact
// show text line: `- <kind>: <ref>` with the when annotation only when
// declared. Every declared value is flattened by agentsLineSafe so one
// stage stays one line.
func harnessStageTextLine(s harnessStageFace) string {
	ref := s.Gate
	if ref == "" {
		ref = s.Stage
	}
	line := fmt.Sprintf("- %s: %s", agentsLineSafe(s.Kind), agentsLineSafe(ref))
	if s.When != "" {
		line += fmt.Sprintf(" (when: %s)", agentsLineSafe(s.When))
	}
	return line
}
