package cli

// The declarative ACP connector surface (T5 of odd/tasks/faust-harness-major.md,
// Spec S5): the additive top-level `acp` object declaring how a connector
// would speak ACP (Agent Client Protocol — the JSON-RPC editor↔agent standard,
// protocol v1). This file owns the JSON/text faces shared by `show` and
// `session` — the same declaration-only discipline the harness face (harness.go)
// follows.
//
// The surface is config/knowledge, never an activation surface: nothing
// connects, no socket is opened, no LLM is called (execution is a later unit),
// no grant, capability, fingerprint or spawn behavior is involved, and no
// exit-code meaning changes. The whole key is omitted when the manifest
// declares no surface, so an undeclared manifest's envelope is byte-identical
// to what it was before the surface existed. The faces carry the declared
// members only — an absent member is omitted, never empty, and the protocol
// default (manifest.ACPDefaultProtocol) is documented, never materialized.

import (
	"fmt"
	"strings"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

// acpFace is the JSON face of the acp connector surface: the declared members
// only. Enabled is a pointer so a declared `enabled: false` rides as false
// (the pointer distinguishes declared-false from absent); Endpoint, Protocol
// and Capabilities ride only when declared. The whole key is omitted when the
// manifest declares no surface. Shared by the show and session faces.
type acpFace struct {
	Enabled      *bool    `json:"enabled,omitempty"`
	Endpoint     string   `json:"endpoint,omitempty"`
	Protocol     string   `json:"protocol,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// acpFaceFrom maps the decoded manifest acp surface to its JSON face; nil
// when the manifest declares no surface (the key is absent, not empty).
func acpFaceFrom(m *manifest.Manifest) *acpFace {
	if m == nil || m.ACP == nil {
		return nil
	}
	a := m.ACP
	return &acpFace{
		Enabled:      a.Enabled,
		Endpoint:     a.Endpoint,
		Protocol:     a.Protocol,
		Capabilities: a.Capabilities,
	}
}

// acpLine renders the declared acp surface as one compact session-text line:
// key=value per declared member in the fixed order enabled, endpoint,
// protocol, capabilities (space-joined like the budgets line), "-" when the
// surface is declared but empty. Every declared string is flattened by
// agentsLineSafe so the surface stays one line.
func acpLine(a *acpFace) string {
	if a == nil {
		return "-"
	}
	var parts []string
	if a.Enabled != nil {
		parts = append(parts, fmt.Sprintf("enabled=%t", *a.Enabled))
	}
	if a.Endpoint != "" {
		parts = append(parts, "endpoint="+agentsLineSafe(a.Endpoint))
	}
	if a.Protocol != "" {
		parts = append(parts, "protocol="+agentsLineSafe(a.Protocol))
	}
	if len(a.Capabilities) > 0 {
		parts = append(parts, "capabilities="+strings.Join(a.Capabilities, ","))
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, " ")
}
