package agent

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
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

// ---- visual identity and config assist (second bounded unit of T4/S4) -------

func intPtr(v int) *int { return &v }

// declaredManifest carries one service, one hook, one procedure and one
// budgets member: every gadget slot mounts.
func declaredManifest() *manifest.Manifest {
	m := bareManifest()
	m.Services = []manifest.Service{{
		Name:      "db",
		Cmd:       "docker compose up -d db",
		Readiness: manifest.Readiness{Port: intPtr(5432)},
	}}
	m.Hooks = &manifest.Hooks{PreCommit: &manifest.HookEntry{Shorthand: "scripts/hooks/pre-commit.sh"}}
	m.Procedures = []manifest.Procedure{{
		ID:       "release",
		Triggers: []string{"release"},
		When:     "on tag",
		Path:     "docs/release.md",
	}}
	m.Budgets = &manifest.Budgets{MaxTokens: intPtr(1000)}
	return m
}

// ball is the constant "white ball with eyes" companion body; only the
// gadget line below it varies with the declared surfaces.
const ball = "     .-\"\"\"-.\n    /  o o  \\\n   |    -    |\n    \\  \\__/  /\n     '-...-'\n"

// TestRenderBannerDeclared pins the golden banner of a declared manifest:
// the ball plus one gadget per declared surface family and one per service.
func TestRenderBannerDeclared(t *testing.T) {
	got := RenderBanner(Derive(declaredManifest()))
	want := ball + "   gadgets: [hook] [procedure] [budget] [service:db]\n"
	if got != want {
		t.Fatalf("declared banner wrong:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestRenderBannerBare pins the golden minimal banner of a bare manifest:
// the same ball, no gadgets mounted.
func TestRenderBannerBare(t *testing.T) {
	got := RenderBanner(Derive(bareManifest()))
	want := ball + "   gadgets: none declared\n"
	if got != want {
		t.Fatalf("bare banner wrong:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

// TestSuggestedConfigDeclared pins the golden read-only suggested-config
// fragment of a declared manifest: it names every declared surface and the
// companion config, and is never written anywhere.
func TestSuggestedConfigDeclared(t *testing.T) {
	g := Derive(declaredManifest())
	want := "# faust suggested config — read-only; jai_faust agent never writes it\n" +
		"# paste into your harness/agent config to point it at this repo's contract\n" +
		"companion:\n" +
		"  manifest: jai_faust.yml\n" +
		"  services: [db]\n" +
		"  hooks: [pre_commit]\n" +
		"  procedures: [release]\n" +
		"  budgets:\n" +
		"    max_tokens: 1000\n"
	if g.SuggestedConfig != want {
		t.Fatalf("suggested config wrong:\ngot:\n%s\nwant:\n%s", g.SuggestedConfig, want)
	}
}

// TestSuggestedConfigBare pins the minimal suggested-config fragment of a
// bare manifest: the header and the manifest line only.
func TestSuggestedConfigBare(t *testing.T) {
	g := Derive(bareManifest())
	want := "# faust suggested config — read-only; jai_faust agent never writes it\n" +
		"# paste into your harness/agent config to point it at this repo's contract\n" +
		"companion:\n" +
		"  manifest: jai_faust.yml\n"
	if g.SuggestedConfig != want {
		t.Fatalf("bare suggested config wrong:\ngot:\n%s\nwant:\n%s", g.SuggestedConfig, want)
	}
}

// TestRenderTextCarriesBannerAndSuggestedConfig pins that the text face
// leads with the banner and carries the suggested-config fragment, while
// every pre-existing section stays (the additive floor).
func TestRenderTextCarriesBannerAndSuggestedConfig(t *testing.T) {
	text := RenderText(Derive(declaredManifest()))
	if !strings.HasPrefix(text, ball) {
		t.Fatalf("text face must lead with the banner:\n%s", text)
	}
	for _, want := range []string{
		"gadgets: [hook] [procedure] [budget] [service:db]",
		"jai_faust agent — companion guidance (read-only, non-resident)",
		"manifest: demo",
		"services:",
		"hooks:",
		"procedures:",
		"budgets: max_tokens=1000",
		"steps:",
		"companion config:",
		"suggested config:",
		"  # faust suggested config",
		"    max_tokens: 1000",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("text face missing %q:\n%s", want, text)
		}
	}
	bare := RenderText(Derive(bareManifest()))
	if !strings.Contains(bare, "gadgets: none declared") || !strings.Contains(bare, "suggested config:") {
		t.Fatalf("bare text face must carry the minimal banner and suggested config:\n%s", bare)
	}
}
