package cli

// The declarative memory protocol surface (T6 of odd/tasks/faust-harness-major.md,
// Spec S6): the additive top-level `memory` object — a user-configurable
// memory protocol pointer ({backend, endpoint?, scope?, ttl_seconds?}) that
// DECLARES how a memory protocol would be reached. This file owns the
// JSON/text faces shared by `show` and `session` — the same
// declaration-only discipline the acp face (acp.go) follows.
//
// The surface is config/knowledge, never an activation surface: nothing
// reads or writes memory, no socket is opened, nothing is started
// (execution is a later unit), no grant, capability, fingerprint or spawn
// behavior is involved, and no exit-code meaning changes. The whole key is
// omitted when the manifest declares no surface, so an undeclared manifest's
// envelope is byte-identical to what it was before the surface existed. The
// faces carry the declared members only — an absent member is omitted, never
// empty.

import (
	"fmt"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// memoryFace is the JSON face of the memory protocol surface: the declared
// members only. Backend, Endpoint and Scope ride only when declared;
// TTLSeconds is a pointer so a declared 0 rides as 0 (the pointer
// distinguishes declared-zero from absent). The whole key is omitted when the
// manifest declares no surface. Shared by the show and session faces.
type memoryFace struct {
	Backend    string `json:"backend,omitempty"`
	Endpoint   string `json:"endpoint,omitempty"`
	Scope      string `json:"scope,omitempty"`
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
}

// memoryFaceFrom maps the decoded manifest memory surface to its JSON face;
// nil when the manifest declares no surface (the key is absent, not empty).
func memoryFaceFrom(m *manifest.Manifest) *memoryFace {
	if m == nil || m.Memory == nil {
		return nil
	}
	mem := m.Memory
	return &memoryFace{
		Backend:    mem.Backend,
		Endpoint:   mem.Endpoint,
		Scope:      mem.Scope,
		TTLSeconds: mem.TTLSeconds,
	}
}

// memoryLine renders the declared memory surface as one compact session-text
// line: key=value per declared member in the fixed order backend, endpoint,
// scope, ttl_seconds (space-joined like the budgets line), "-" when the
// surface is declared but empty. Every declared string is flattened by
// agentsLineSafe so the surface stays one line.
func memoryLine(mem *memoryFace) string {
	if mem == nil {
		return "-"
	}
	var parts []string
	if mem.Backend != "" {
		parts = append(parts, "backend="+agentsLineSafe(mem.Backend))
	}
	if mem.Endpoint != "" {
		parts = append(parts, "endpoint="+agentsLineSafe(mem.Endpoint))
	}
	if mem.Scope != "" {
		parts = append(parts, "scope="+agentsLineSafe(mem.Scope))
	}
	if mem.TTLSeconds != nil {
		parts = append(parts, fmt.Sprintf("ttl_seconds=%d", *mem.TTLSeconds))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " ")
}
