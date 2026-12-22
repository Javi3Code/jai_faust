package agent

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/internal/manifest"
)

// bareManifest is a manifest with no companion surfaces at all.
func bareManifest() *manifest.Manifest {
	return &manifest.Manifest{
		Version: 1,
		Name:    "demo",
		Short:   "demo",
		Purpose: "A demo repository.",
		Path:    ".",
	}
}

// TestDeriveBareNeverNulls pins the additive floor: every list is an empty
// array (never nil, so the JSON face never carries null), the budgets key is
// omitted, and the companion config carries only the manifest line.
func TestDeriveBareNeverNulls(t *testing.T) {
	g := Derive(bareManifest())
	if g.Services == nil || g.Hooks == nil || g.Procedures == nil || g.Steps == nil {
		t.Fatalf("lists must never be nil: %+v", g)
	}
	if len(g.Services) != 0 || len(g.Hooks) != 0 || len(g.Procedures) != 0 {
		t.Fatalf("bare manifest must declare no surfaces: %+v", g)
	}
	if g.Budgets != nil {
		t.Fatalf("budgets key must be omitted when undeclared: %+v", g.Budgets)
	}
	if len(g.Steps) != 2 || g.Steps[0] != "jai_faust validate" || g.Steps[1] != "jai_faust plan" {
		t.Fatalf("steps wrong: %v", g.Steps)
	}
	cfg := g.Companion.Config
	if len(g.Companion.Services) != 0 || len(g.Companion.Hooks) != 0 || len(g.Companion.Procedures) != 0 {
		t.Fatalf("companion lists must be empty: %+v", g.Companion)
	}
	if !strings.Contains(cfg, "manifest: jai_faust.yml") || strings.Contains(cfg, "services:") ||
		strings.Contains(cfg, "hooks:") || strings.Contains(cfg, "procedures:") {
		t.Fatalf("companion config wrong: %q", cfg)
	}
}

// TestDeriveDeterministic pins that the same manifest always yields the same
// guidance, byte for byte (the non-resident surface is a pure function).
func TestDeriveDeterministic(t *testing.T) {
	m := bareManifest()
	m.Services = []manifest.Service{{Name: "db", Cmd: "run db", Readiness: manifest.Readiness{}}}
	a := Derive(m)
	b := Derive(m)
	if RenderText(a) != RenderText(b) {
		t.Fatalf("RenderText is not deterministic:\n%q\n%q", RenderText(a), RenderText(b))
	}
	if len(a.Services) != 1 || a.Services[0].Name != "db" {
		t.Fatalf("services wrong: %+v", a.Services)
	}
	if len(a.Steps) != 3 || a.Steps[2] != "jai_faust up db" {
		t.Fatalf("steps wrong: %v", a.Steps)
	}
}