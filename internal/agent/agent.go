// Package agent derives the read-only companion guidance of
// `jai_faust agent` (harness-major T4 of odd/tasks/faust-harness-major.md,
// Spec S4): a minimal, ISOLATED, NON-RESIDENT companion surface that helps
// with faust install/config. It prints and exits — it never starts a daemon,
// never spawns a long-lived process, never writes into .git/ (invariant 11),
// never touches grants, capabilities or fingerprints, and makes no network
// call (invariant 9).
//
// The guidance is a pure function of the validated manifest: the services it
// would set up, the hooks/procedures/budgets it declares, the short companion
// config it would use, and the next steps. A manifest without any companion
// config still works: every list is an empty array (never null) and the
// budgets key is omitted, so the surface is additive.
package agent

import (
	"fmt"
	"strings"

	"github.com/Javi3Code/jai_faust/internal/manifest"
)

// Guide is the companion guidance derived from one validated manifest. Every
// list is always present (an empty array when the manifest declares none);
// Budgets is the one omitted key (nil when the manifest declares no budgets
// group), matching the additive convention of the other faces.
type Guide struct {
	Manifest   ManifestFace    `json:"manifest"`
	Services   []ServiceFace   `json:"services"`
	Hooks      []HookFace      `json:"hooks"`
	Procedures []ProcedureFace `json:"procedures"`
	Budgets    *BudgetsFace    `json:"budgets,omitempty"`
	Companion  CompanionFace   `json:"companion"`
	Steps      []string        `json:"steps"`
}

// ManifestFace is the identity block of the guidance.
type ManifestFace struct {
	Name    string `json:"name"`
	Short   string `json:"short"`
	Purpose string `json:"purpose"`
	Path    string `json:"path"`
}

// ServiceFace is one declared service the companion would help set up.
type ServiceFace struct {
	Name      string `json:"name"`
	Readiness string `json:"readiness"`
	Cmd       string `json:"cmd"`
}

// HookFace is one declared hooks entry: Key the canonical hook key, Form the
// entry form (path | cmd), Value the declared script path or inline command.
type HookFace struct {
	Key   string `json:"key"`
	Form  string `json:"form"`
	Value string `json:"value"`
}

// ProcedureFace is one declared procedures entry.
type ProcedureFace struct {
	ID       string   `json:"id"`
	When     string   `json:"when"`
	Match    string   `json:"match"`
	Triggers []string `json:"triggers"`
	Path     string   `json:"path"`
}

// BudgetsFace carries the declared budget members; a member is present only
// when the manifest declares it (absence means unlimited).
type BudgetsFace struct {
	MaxTokens      *int `json:"max_tokens,omitempty"`
	MaxCommands    *int `json:"max_commands,omitempty"`
	MaxWallSeconds *int `json:"max_wall_seconds,omitempty"`
	MaxWritesBytes *int `json:"max_writes_bytes,omitempty"`
}

// CompanionFace is the short companion manifest/config the surface would use:
// the manifest it reads, the declared surfaces it names, and the config text
// itself (deterministic, derived from the manifest — never written anywhere).
type CompanionFace struct {
	Manifest   string   `json:"manifest"`
	Services   []string `json:"services"`
	Hooks      []string `json:"hooks"`
	Procedures []string `json:"procedures"`
	Config     string   `json:"config"`
}

// CompanionManifestName is the manifest the companion config names.
const CompanionManifestName = "jai_faust.yml"

// companionConfigHeader is the first line of the companion config text.
const companionConfigHeader = "# faust companion config — read-only guidance; jai_faust agent never writes it"

// Derive builds the companion guidance from a validated manifest. It is a
// pure read: no writes, no spawns, no network, no grant or fingerprint
// interaction; the same manifest always yields the same Guide.
func Derive(m *manifest.Manifest) Guide {
	g := Guide{
		Manifest: ManifestFace{
			Name:    m.Name,
			Short:   m.Short,
			Purpose: m.Purpose,
			Path:    m.Path,
		},
		Services:   []ServiceFace{},
		Hooks:      []HookFace{},
		Procedures: []ProcedureFace{},
	}

	for _, svc := range m.Services {
		g.Services = append(g.Services, ServiceFace{
			Name:      svc.Name,
			Readiness: readinessSummary(svc.Readiness),
			Cmd:       svc.Cmd,
		})
	}

	if m.Hooks != nil {
		add := func(key string, e *manifest.HookEntry) {
			if e == nil {
				return
			}
			if e.Cmd != "" {
				g.Hooks = append(g.Hooks, HookFace{Key: key, Form: "cmd", Value: e.Cmd})
				return
			}
			g.Hooks = append(g.Hooks, HookFace{Key: key, Form: "path", Value: e.Shorthand})
		}
		add("pre_commit", m.Hooks.PreCommit)
		add("pre_push", m.Hooks.PrePush)
		add("ci", m.Hooks.Ci)
	}

	for _, p := range m.Procedures {
		match := p.Match
		if match == "" {
			match = manifest.MatchSubstring
		}
		triggers := p.Triggers
		if triggers == nil {
			triggers = []string{}
		}
		g.Procedures = append(g.Procedures, ProcedureFace{
			ID:       p.ID,
			When:     p.When,
			Match:    match,
			Triggers: triggers,
			Path:     p.Path,
		})
	}

	if m.Budgets != nil {
		g.Budgets = &BudgetsFace{
			MaxTokens:      m.Budgets.MaxTokens,
			MaxCommands:    m.Budgets.MaxCommands,
			MaxWallSeconds: m.Budgets.MaxWallSeconds,
			MaxWritesBytes: m.Budgets.MaxWritesBytes,
		}
	}

	// The companion config: the manifest it reads plus the declared surfaces,
	// one line per declared surface (omitted when none), deterministic.
	comp := CompanionFace{
		Manifest:   CompanionManifestName,
		Services:   []string{},
		Hooks:      []string{},
		Procedures: []string{},
	}
	for _, svc := range g.Services {
		comp.Services = append(comp.Services, svc.Name)
	}
	for _, h := range g.Hooks {
		comp.Hooks = append(comp.Hooks, h.Key)
	}
	for _, p := range g.Procedures {
		comp.Procedures = append(comp.Procedures, p.ID)
	}
	comp.Config = companionConfig(comp)
	g.Companion = comp

	// The next steps: the base pair always, then one step per declared
	// surface that has a command for it.
	g.Steps = []string{"jai_faust validate", "jai_faust plan"}
	if len(g.Hooks) > 0 {
		g.Steps = append(g.Steps, "jai_faust hooks emit")
	}
	for _, svc := range g.Services {
		g.Steps = append(g.Steps, "jai_faust up "+svc.Name)
	}
	return g
}

// companionConfig renders the short companion config text deterministically:
// the header, the manifest line, then one line per declared surface (omitted
// when the manifest declares none).
func companionConfig(comp CompanionFace) string {
	var b strings.Builder
	b.WriteString(companionConfigHeader)
	b.WriteString("\ncompanion:\n")
	b.WriteString("  manifest: " + comp.Manifest + "\n")
	if len(comp.Services) > 0 {
		b.WriteString("  services: [" + strings.Join(comp.Services, ", ") + "]\n")
	}
	if len(comp.Hooks) > 0 {
		b.WriteString("  hooks: [" + strings.Join(comp.Hooks, ", ") + "]\n")
	}
	if len(comp.Procedures) > 0 {
		b.WriteString("  procedures: [" + strings.Join(comp.Procedures, ", ") + "]\n")
	}
	return b.String()
}

// readinessSummary renders one readiness probe as a short deterministic
// string (the same vocabulary `show` and `ls` use).
func readinessSummary(r manifest.Readiness) string {
	switch {
	case r.Port != nil:
		return fmt.Sprintf("port %d", *r.Port)
	case r.HTTP != nil:
		return "http " + r.HTTP.URL
	case r.Log != nil:
		stream := r.Log.Stream
		if stream == "" {
			stream = "stdout"
		}
		return fmt.Sprintf("log %s (%s)", r.Log.Pattern, stream)
	}
	return "unknown"
}

// RenderText renders the guidance as the deterministic text face of
// `jai_faust agent`: the identity line, one block per declared surface (or
// "none declared"), the steps, and the companion config indented under its
// label. The same Guide always renders the same bytes.
func RenderText(g Guide) string {
	var b strings.Builder
	b.WriteString("jai_faust agent — companion guidance (read-only, non-resident)\n\n")
	fmt.Fprintf(&b, "manifest: %s (%s) — %s\n", g.Manifest.Name, g.Manifest.Short, g.Manifest.Purpose)

	if len(g.Services) == 0 {
		b.WriteString("services: none declared\n")
	} else {
		b.WriteString("services:\n")
		for _, s := range g.Services {
			fmt.Fprintf(&b, "  %s: %s — %s\n", s.Name, s.Readiness, s.Cmd)
		}
	}

	if len(g.Hooks) == 0 {
		b.WriteString("hooks: none declared\n")
	} else {
		b.WriteString("hooks:\n")
		for _, h := range g.Hooks {
			fmt.Fprintf(&b, "  %s: %s %s\n", h.Key, h.Form, h.Value)
		}
	}

	if len(g.Procedures) == 0 {
		b.WriteString("procedures: none declared\n")
	} else {
		b.WriteString("procedures:\n")
		for _, p := range g.Procedures {
			fmt.Fprintf(&b, "  %s: when=%s match=%s triggers=%s path=%s\n",
				p.ID, p.When, p.Match, strings.Join(p.Triggers, ","), p.Path)
		}
	}

	if g.Budgets == nil {
		b.WriteString("budgets: none declared\n")
	} else {
		var parts []string
		add := func(name string, v *int) {
			if v != nil {
				parts = append(parts, fmt.Sprintf("%s=%d", name, *v))
			}
		}
		add("max_tokens", g.Budgets.MaxTokens)
		add("max_commands", g.Budgets.MaxCommands)
		add("max_wall_seconds", g.Budgets.MaxWallSeconds)
		add("max_writes_bytes", g.Budgets.MaxWritesBytes)
		if len(parts) == 0 {
			b.WriteString("budgets: none declared\n")
		} else {
			b.WriteString("budgets: " + strings.Join(parts, " ") + "\n")
		}
	}

	b.WriteString("steps:\n")
	for i, s := range g.Steps {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, s)
	}

	b.WriteString("companion config:\n")
	for _, line := range strings.Split(strings.TrimRight(g.Companion.Config, "\n"), "\n") {
		b.WriteString("  " + line + "\n")
	}
	return b.String()
}