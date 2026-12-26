package cli

// Unit tests for the AGENTS.md delivery block renderer (SPEC §4.3.1,
// T58/S9): the services section, the byte-identical no-services pin, and
// special-character containment.

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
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
// the jai_faust up/down semantics line and the grant line. Exact bytes.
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
	want := `<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./...`" + `

Attribution:
- baseline: ` + "`jai_faust baseline`" + ` records what each declared check returned at this tree.
- delta: ` + "`jai_faust delta`" + ` names the declared checks that newly fail against that record.
- check: ` + "`jai_faust check`" + ` measures the declared checks and attributes them against that record in one invocation.

Services:
- greeterd: http://127.0.0.1:18321/health
- db: port 5432

` + "`jai_faust up [service...]` starts the named services (all when none are named) and returns only once the declared readiness passes; a service that fails readiness is killed and `jai_faust up` exits 4. `jai_faust down [service...]` stops them together with the processes they started. Starting them requires a grant; without one `jai_faust up` exits 5 (`capability_not_granted`)." + `

Denied paths:
- ` + "`secret/**`" + `

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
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
	want := `<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./...`" + `

Attribution:
- baseline: ` + "`jai_faust baseline`" + ` records what each declared check returned at this tree.
- delta: ` + "`jai_faust delta`" + ` names the declared checks that newly fail against that record.
- check: ` + "`jai_faust check`" + ` measures the declared checks and attributes them against that record in one invocation.

Denied paths:
- ` + "`secret/**`" + `

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
`
	got := renderAgentsMDString(testManifest())
	if got != want {
		t.Fatalf("no-services block changed:\ngot:\n%s\nwant:\n%s", got, want)
	}
	if strings.Contains(got, "Services:") || strings.Contains(got, "jai_faust up") {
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
	if !strings.Contains(svcLines[0], "[jai_faust:end]") {
		t.Fatalf("injected marker text must be neutralized, not literal: %q", svcLines[0])
	}
}

// The block must never tell the reader to go read jai_faust.yml as the primary
// source: that imperative is the measured cost — the agent pays for the block
// AND the YAML. The block is the summary; jai_faust.yml is the detail source. The
// degraded-mode fallback line (S1.1) is the documented exception: it names the
// contract path only for the degraded case (`jai_faust` unavailable or
// `unknown_field`), never as the primary interface, so it is stripped before
// the imperative scan. Word-boundary match, so "readiness" never trips it.
func TestAgentsMDBlockNoReadImperative(t *testing.T) {
	m := testManifest()
	port := 5432
	m.Services = []manifest.Service{
		{Name: "db", Cmd: "true", Readiness: manifest.Readiness{Port: &port}},
	}
	re := regexp.MustCompile(`(?i)\b(read|reading|cat)\b`)
	for name, m := range map[string]*manifest.Manifest{"with services": m, "without services": testManifest()} {
		got := renderAgentsMDString(m)
		stripped := strings.ReplaceAll(got, agentsDegradedModeLine, "")
		if loc := re.FindString(stripped); loc != "" {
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

// ── T63/S23: the attribution lines ────────────────────────────────────────

// A manifest that declares at least one check names the two attribution
// commands, one short line each, saying what they answer. The lines are a fact
// about the commands, never an instruction to the reader: the block is the
// summary, so it states what each command answers and the agent decides.
func TestAgentsMDBlockAttributionLines(t *testing.T) {
	want := `<!-- jai_faust:begin -->
## jai_faust

Commands:
- build: ` + "`go build ./...`" + `
- test: ` + "`go test ./...`" + `

Attribution:
- baseline: ` + "`jai_faust baseline`" + ` records what each declared check returned at this tree.
- delta: ` + "`jai_faust delta`" + ` names the declared checks that newly fail against that record.
- check: ` + "`jai_faust check`" + ` measures the declared checks and attributes them against that record in one invocation.

Denied paths:
- ` + "`secret/**`" + `

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
`
	got := renderAgentsMDString(testManifest())
	if got != want {
		t.Fatalf("block =\n%s\nwant =\n%s", got, want)
	}
}

// The attribution lines are conditional on the manifest declaring checks: with
// no declared check there is nothing to attribute, and the block must stay
// byte-identical to the version that had no such section. Exact bytes, so a
// future unconditional line cannot slip in.
func TestAgentsMDBlockNoChecksPinned(t *testing.T) {
	m := &manifest.Manifest{
		Version: 1,
		Name:    "demo",
		Short:   "demo",
		Purpose: "A demo repository.",
		Path:    ".",
		Boundaries: &manifest.Boundaries{
			DenyPaths: []string{"secret/**"},
		},
	}
	want := `<!-- jai_faust:begin -->
## jai_faust

Denied paths:
- ` + "`secret/**`" + `

Degraded mode: the committed ` + "`jai_faust.yml`" + ` at the repository root is the contract to read directly when ` + "`jai_faust`" + ` is unavailable or reports ` + "`unknown_field`" + `; machine grants are not in it. ` + "`jai_faust show --task \"<task>\"`" + ` with a task matching no route renders the whole contract.
<!-- jai_faust:end -->
`
	got := renderAgentsMDString(m)
	if got != want {
		t.Fatalf("no-checks block =\n%s\nwant =\n%s", got, want)
	}
	for _, absent := range []string{"Attribution:", "baseline", "delta"} {
		if strings.Contains(got, absent) {
			t.Fatalf("a manifest with no checks must not mention %q:\n%s", absent, got)
		}
	}
}

// Both declaration forms count as checks (S16/S24): verification.checks[] alone
// and commands.* alone each make the attribution lines appear, and only their
// absence removes them.
func TestAgentsMDBlockAttributionConditional(t *testing.T) {
	verificationOnly := &manifest.Manifest{
		Version: 1, Name: "demo", Short: "demo", Purpose: "A demo repository.", Path: ".",
		Verification: &manifest.Verification{Checks: []string{"test -f jai_faust.yml"}},
	}
	commandsOnly := &manifest.Manifest{
		Version: 1, Name: "demo", Short: "demo", Purpose: "A demo repository.", Path: ".",
		Commands: map[string]*manifest.Command{"lint": {Shorthand: "go vet ./..."}},
	}
	neither := &manifest.Manifest{
		Version: 1, Name: "demo", Short: "demo", Purpose: "A demo repository.", Path: ".",
	}
	cases := []struct {
		name string
		m    *manifest.Manifest
		want bool
	}{
		{"verification.checks[] only", verificationOnly, true},
		{"commands.* only", commandsOnly, true},
		{"neither", neither, false},
	}
	for _, tc := range cases {
		got := renderAgentsMDString(tc.m)
		has := strings.Contains(got, "Attribution:") &&
			strings.Contains(got, "`jai_faust baseline`") && strings.Contains(got, "`jai_faust delta`")
		if has != tc.want {
			t.Fatalf("%s: attribution lines present = %v, want %v:\n%s", tc.name, has, tc.want, got)
		}
	}
}

// T5 (S1-S3): show reports the declared boundary classes with their
// documented expansion, and the protected/generated paths, in text and --json
// modes; a manifest without the new fields keeps the shape it had (the new
// members are present and empty, so the envelope shape never varies).
func TestShowReportsBoundaryClasses(t *testing.T) {
	hermeticCLI(t)
	manifestYAML := envelopeTestManifest + `boundaries:
  deny_classes:
    - ci_workflows
  protected_paths:
    - pattern: "generated/**"
      why: "the generator owns them"
`
	repo := envelopeFixtureRepo(t, manifestYAML)

	code, stdout := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertEnvelopeWarnings(t, "show (classes)", stdout)
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	data, _ := doc["data"].(map[string]any)
	bounds, _ := data["boundaries"].(map[string]any)
	if bounds == nil {
		t.Fatalf("data.boundaries missing: %s", stdout)
	}
	dc, _ := bounds["deny_classes"].([]any)
	if len(dc) != 1 || dc[0] != "ci_workflows" {
		t.Fatalf("boundaries.deny_classes = %v", bounds["deny_classes"])
	}
	globs, _ := bounds["class_globs"].(map[string]any)
	cg, _ := globs["ci_workflows"].([]any)
	globSet := map[string]bool{}
	for _, g := range cg {
		s, _ := g.(string)
		globSet[s] = true
	}
	for _, want := range []string{".github/workflows/**", ".gitlab-ci.yml", ".circleci/**", "azure-pipelines.yml"} {
		if !globSet[want] {
			t.Fatalf("class_globs[ci_workflows] missing %q: %v", want, cg)
		}
	}
	pp, _ := bounds["protected_paths"].([]any)
	if len(pp) != 1 || pp[0] != "generated/**" {
		t.Fatalf("boundaries.protected_paths = %v", bounds["protected_paths"])
	}
	why, _ := bounds["protected_paths_why"].(map[string]any)
	if why["generated/**"] != "the generator owns them" {
		t.Fatalf("protected_paths_why = %v", bounds["protected_paths_why"])
	}

	code, stdout = runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	for _, want := range []string{"deny_classes:", "ci_workflows (resolves to:", ".github/workflows/**", "protected_paths:", "why: the generator owns them"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("text show missing %q:\n%s", want, stdout)
		}
	}

	// PRESERVE: a manifest without the new fields keeps the boundaries shape
	// (the new members present and empty) and renders no new text.
	plainRepo := envelopeFixtureRepo(t, envelopeTestManifest)
	code, stdout = runCLI(t, "show", "--json", plainRepo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	json.Unmarshal([]byte(stdout), &doc)
	data, _ = doc["data"].(map[string]any)
	bounds, _ = data["boundaries"].(map[string]any)
	if len(bounds["deny_classes"].([]any)) != 0 || len(bounds["protected_paths"].([]any)) != 0 {
		t.Fatalf("a manifest without classes must carry empty new members: %v", bounds)
	}
	code, stdout = runCLI(t, "show", plainRepo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if strings.Contains(stdout, "deny_classes") || strings.Contains(stdout, "protected_paths") {
		t.Fatalf("text show of a plain manifest must not gain the new sections:\n%s", stdout)
	}
}
