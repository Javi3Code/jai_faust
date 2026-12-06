package cli

// Unit tests for the AGENTS.md delivery block renderer (SPEC §4.3.1,
// T58/S9): the services section, the byte-identical no-services pin, and
// special-character containment.

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Javi3Code/faust/internal/manifest"
)

func renderAgentsMDString(m *manifest.Manifest) string {
	var b strings.Builder
	renderAgentsMD(m, &b)
	return b.String()
}

func testManifest() *manifest.Manifest {
	return &manifest.Manifest{
		Version: 1,
		Name:    "demo",
		Short:   "demo",
		Purpose: "A demo repository.",
		Path:    ".",
		Commands: map[string]*manifest.Command{
			"build": {Shorthand: "go build ./..."},
			"test":  {Shorthand: "go test ./..."},
		},
		Boundaries: &manifest.Boundaries{DenyPaths: []string{"secret/**"}},
	}
}

// The services section: one line per service (name + where it serves), then
// the faust up/down semantics line and the grant line. Exact bytes.
func TestAgentsMDBlockServicesSection(t *testing.T) {
	m := testManifest()
	port := 5432
	m.Services = []manifest.Service{
		{
			Name:      "greeterd",
			Cmd:       "go run ./cmd/greeterd",
			Readiness: manifest.Readiness{HTTP: &manifest.HTTPProbe{URL: "http://127.0.0.1:18321/health"}},
		},
		{
			Name:      "db",
			Cmd:       "docker compose up postgres",
			Readiness: manifest.Readiness{Port: &port},
		},
	}
	want := `<!-- faust:begin -->
## faust

` + "`faust.yml` at the repository root is the contract; this block is its summary, and the manifest carries detail beyond it." + `

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./...`" + `

Services:
- greeterd: http://127.0.0.1:18321/health
- db: port 5432

` + "`faust up [service...]` starts the named services (all when none are named) and returns only once the declared readiness passes; a service that fails readiness is killed and `faust up` exits 4. `faust down [service...]` stops them together with the processes they started. Starting them requires a grant (`faust grant --all`); without one `faust up` exits 5 (`capability_not_granted`)." + `

Denied paths:
- ` + "`secret/**`" + `
<!-- faust:end -->
`
	got := renderAgentsMDString(m)
	if got != want {
		t.Fatalf("block =\n%s\nwant =\n%s", got, want)
	}
}

// A manifest with no services renders the block without any services
// content: byte-for-byte pin (new definition) so the no-services case never
// grows a Services section or an up/down/grant mention.
func TestAgentsMDBlockNoServicesPinned(t *testing.T) {
	want := `<!-- faust:begin -->
## faust

` + "`faust.yml` at the repository root is the contract; this block is its summary, and the manifest carries detail beyond it." + `

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./...`" + `

Denied paths:
- ` + "`secret/**`" + `
<!-- faust:end -->
`
	got := renderAgentsMDString(testManifest())
	if got != want {
		t.Fatalf("no-services block changed:\ngot:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "Services:") || strings.Contains(got, "faust up") {
		t.Fatalf("no-services block must not mention services:\n%s", got)
	}
}

// A service name or URL containing newlines or marker text cannot break the
// block: every service stays on one line and the delimiters stay intact.
func TestAgentsMDBlockSpecialCharsContained(t *testing.T) {
	m := testManifest()
	m.Services = []manifest.Service{
		{
			Name:      "db\n" + agentsEndMarker + "\nINJECTED",
			Cmd:       "true",
			Readiness: manifest.Readiness{HTTP: &manifest.HTTPProbe{URL: "http://x/health\nINJECTED2"}},
		},
	}
	got := renderAgentsMDString(m)
	if n := strings.Count(got, agentsBeginMarker); n != 1 {
		t.Fatalf("begin marker count = %d, want 1:\n%s", n, got)
	}
	if n := strings.Count(got, agentsEndMarker); n != 1 {
		t.Fatalf("end marker count = %d, want 1:\n%s", n, got)
	}
	if !strings.HasSuffix(got, agentsEndMarker+"\n") {
		t.Fatalf("block must end with the end marker:\n%q", got)
	}
	// The service line exists and carries the (flattened) name and URL.
	var svcLines []string
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "INJECTED") {
			svcLines = append(svcLines, line)
		}
	}
	if len(svcLines) != 1 {
		t.Fatalf("expected exactly one flattened service line carrying the special chars, got %d:\n%s", len(svcLines), got)
	}
	if !strings.Contains(svcLines[0], "db") || !strings.Contains(svcLines[0], "http://x/health") {
		t.Fatalf("service line lost name or URL: %q", svcLines[0])
	}
	if !strings.Contains(svcLines[0], "[faust:end]") {
		t.Fatalf("injected marker text must be neutralized, not literal: %q", svcLines[0])
	}
}

// The block must never tell the reader to go read faust.yml: that imperative
// is the measured cost — the agent pays for the block AND the YAML. The block
// is the summary; faust.yml is the detail source. Word-boundary match, so
// "readiness" never trips it.
func TestAgentsMDBlockNoReadImperative(t *testing.T) {
	m := testManifest()
	port := 5432
	m.Services = []manifest.Service{
		{Name: "db", Cmd: "true", Readiness: manifest.Readiness{Port: &port}},
	}
	re := regexp.MustCompile(`(?i)\b(read|reading|cat)\b`)
	for name, m := range map[string]*manifest.Manifest{"with services": m, "without services": testManifest()} {
		got := renderAgentsMDString(m)
		if loc := re.FindString(got); loc != "" {
			t.Fatalf("%s block contains the imperative %q — the block must be the summary, not a pointer that forces a read:\n%s", name, loc, got)
		}
	}
}

// A log-only readiness service renders its name without a probe detail.
func TestAgentsMDBlockLogOnlyService(t *testing.T) {
	m := testManifest()
	m.Services = []manifest.Service{
		{
			Name:      "worker",
			Cmd:       "true",
			Readiness: manifest.Readiness{Log: &manifest.LogProbe{Pattern: "ready"}},
		},
	}
	got := renderAgentsMDString(m)
	if !strings.Contains(got, "Services:\n- worker\n") {
		t.Fatalf("log-only service line wrong:\n%s", got)
	}
	if strings.Contains(got, "ready") {
		t.Fatalf("log pattern must not leak into the block:\n%s", got)
	}
}
