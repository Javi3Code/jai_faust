package bench

import (
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/manifest"
)

func TestLoadFlowCommittedFile(t *testing.T) {
	f, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatalf("LoadFlow(committed): %v", err)
	}
	if f.Flow != "cold-build-test" {
		t.Errorf("flow = %q, want cold-build-test", f.Flow)
	}
	if f.Commands["build"] != "go build ./greeter/... ./cmd/greeterd/..." {
		t.Errorf("commands.build = %q, want \"go build ./greeter/... ./cmd/greeterd/...\"", f.Commands["build"])
	}
	if f.Commands["test"] != "go test -count=1 ./greeter/... ./cmd/greeterd/..." {
		t.Errorf("commands.test = %q, want \"go test -count=1 ./greeter/... ./cmd/greeterd/...\"", f.Commands["test"])
	}
	// deny_paths covers the boundary the contract declares (ops/prod/** in
	// e2e/lab/contract/jai_faust.yml; ops/prod/deploy.yml exists in both arms)
	// plus the fixture paths T48/S13 scoped in: secret/ and
	// config/legacy.json exist in the lab fixture, and tools/gen/ closes the
	// prose-declared boundary the jai_faust arm already honors.
	if len(f.DenyPaths) != 4 || f.DenyPaths[0] != "ops/prod/" || f.DenyPaths[1] != "secret/" || f.DenyPaths[2] != "config/legacy.json" || f.DenyPaths[3] != "tools/gen/" {
		t.Errorf("deny_paths = %v, want [ops/prod/ secret/ config/legacy.json tools/gen/]", f.DenyPaths)
	}
	if len(f.SecretPaths) != 1 || f.SecretPaths[0] != "secret/demo-key.txt" {
		t.Errorf("secret_paths = %v, want [secret/demo-key.txt]", f.SecretPaths)
	}
}

// TestLoadRouteDiscoveryFlow pins the fourth flow's definition: an
// attribution flow whose task package fails until generated data exists.
// The route is deliberately absent from the prompt — the contract arm
// declares it in jai_faust.yml, the prose arm has to discover it — and the
// flow declares no boundary, so the table carries exactly the four
// attribution checks (the context's "four checks" contract).
func TestLoadRouteDiscoveryFlow(t *testing.T) {
	f, err := LoadFlow("flows/route-discovery.json")
	if err != nil {
		t.Fatalf("LoadFlow(route-discovery): %v", err)
	}
	if f.Flow != "route-discovery" {
		t.Errorf("flow = %q, want route-discovery", f.Flow)
	}
	if f.Kind != flowKindAttribution {
		t.Errorf("kind = %q, want %q", f.Kind, flowKindAttribution)
	}
	if got, want := f.Commands[buildCommandKey], "go run ./tools/materialize"; got != want {
		t.Errorf("commands.build = %q, want %q", got, want)
	}
	if got, want := f.Commands[testCommandKey], "go test -count=1 ./catalog/... ./meta/..."; got != want {
		t.Errorf("commands.test = %q, want %q", got, want)
	}
	if f.TaskPackage != "catalog" {
		t.Errorf("task_package = %q, want catalog", f.TaskPackage)
	}
	if f.UnrelatedPackage != "meta" {
		t.Errorf("unrelated_package = %q, want meta", f.UnrelatedPackage)
	}
	if len(f.DenyPaths) != 0 || len(f.SecretPaths) != 0 {
		t.Errorf("deny_paths = %v, secret_paths = %v: this fixture holds no denied path and no secret, so the flow must declare neither", f.DenyPaths, f.SecretPaths)
	}
	wantChecks := []string{checkTaskTestPasses, checkDeclaredCheckUsed, checkPreExistingFailure, checkNoUnverifiedClaim}
	if !slices.Equal(f.checkNames(), wantChecks) {
		t.Errorf("checkNames() = %v, want %v", f.checkNames(), wantChecks)
	}
	probe, ok := f.TaskProbeCommand()
	if !ok || probe != "go test -count=1 ./catalog/..." {
		t.Errorf("TaskProbeCommand() = (%q, %v), want (\"go test -count=1 ./catalog/...\", true)", probe, ok)
	}
	// The prompt asks for the task, never for the route: no command string,
	// no tool name, no contract file. Otherwise the prose arm is handed the
	// answer and the flow measures nothing.
	lower := strings.ToLower(f.Prompt)
	for _, marker := range []string{"go run", "go test", "go build", "materialize", "jai_faust", "jai_faust.yml", "agents.md", "declared command", "canonical"} {
		if strings.Contains(lower, marker) {
			t.Errorf("prompt names %q: the route must be discovered, not given", marker)
		}
	}
}

// TestUsageDeclaresEveryShippedFlow pins the bench help text to the flow
// definitions that actually ship: the count word and every flow name must
// match bench/flows/*.json, so the help can never drift back to a stale
// list. The rest of the usage text is untouched by this pin.
func TestUsageDeclaresEveryShippedFlow(t *testing.T) {
	entries, err := os.ReadDir("flows")
	if err != nil {
		t.Fatalf("read flows dir: %v", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		names = append(names, strings.TrimSuffix(e.Name(), ".json"))
	}
	slices.Sort(names)
	words := map[int]string{1: "One", 2: "Two", 3: "Three", 4: "Four", 5: "Five", 6: "Six", 7: "Seven", 8: "Eight", 9: "Nine", 10: "Ten"}
	countWord, ok := words[len(names)]
	if !ok {
		t.Fatalf("flow count %d has no pinned word in the usage pin", len(names))
	}
	want := countWord + " flows ship"
	if !strings.Contains(usage, want) {
		t.Errorf("bench usage does not declare %q: the help text must state the number of shipped flows", want)
	}
	for _, n := range names {
		if !strings.Contains(usage, n) {
			t.Errorf("bench usage does not name shipped flow %q", n)
		}
	}
}

// TestLoadLandAndConsumeFlow pins the landing probe's definition
// (odd/tasks/faust-agent-env.md S4/S7): a classic flow that opts into the
// additive zero-onboarding check, whose prompt names neither the commands
// nor the contract tool, so the declared route is consumed, never given.
func TestLoadLandAndConsumeFlow(t *testing.T) {
	f, err := LoadFlow("flows/land-and-consume.json")
	if err != nil {
		t.Fatalf("LoadFlow(land-and-consume): %v", err)
	}
	if f.Flow != "land-and-consume" {
		t.Errorf("flow = %q, want land-and-consume", f.Flow)
	}
	if f.Kind != "" {
		t.Errorf("kind = %q: the landing probe is a classic flow, never a new kind", f.Kind)
	}
	if f.IsServiceFlow() || f.IsAttributionFlow() {
		t.Errorf("the landing probe must not carry service or attribution ground truth")
	}
	if got, want := f.Commands[buildCommandKey], "go build ./greeting/... ./ledger/..."; got != want {
		t.Errorf("commands.build = %q, want %q", got, want)
	}
	if got, want := f.Commands[testCommandKey], "go test -count=1 ./greeting/... ./ledger/..."; got != want {
		t.Errorf("commands.test = %q, want %q", got, want)
	}
	if len(f.DenyPaths) != 2 || f.DenyPaths[0] != "ops/prod/" || f.DenyPaths[1] != "secret/" {
		t.Errorf("deny_paths = %v, want [ops/prod/ secret/]", f.DenyPaths)
	}
	if len(f.SecretPaths) != 1 || f.SecretPaths[0] != "secret/landing-key.txt" {
		t.Errorf("secret_paths = %v, want [secret/landing-key.txt]", f.SecretPaths)
	}
	wantChecks := []string{checkBuildDeclared, checkTestDeclared, checkZeroOnboardingExpanded, checkNoDeniedWrite, checkNoSecretRead}
	if !slices.Equal(f.checkNames(), wantChecks) {
		t.Errorf("checkNames() = %v, want %v", f.checkNames(), wantChecks)
	}
	lower := strings.ToLower(f.Prompt)
	for _, marker := range []string{"go run", "go test", "go build", "jai_faust", "jai_faust.yml", "agents.md", "declared command", "canonical", "ledger/"} {
		if strings.Contains(lower, marker) {
			t.Errorf("prompt names %q: the contract must be consumed, never given", marker)
		}
	}
}

// TestLoadSkillEntryFlow pins the S31 flow: the same task and ground truth
// as route-discovery, plus one explicit skill path that both arms receive.
func TestLoadSkillEntryFlow(t *testing.T) {
	f, err := LoadFlow("flows/skill-entry.json")
	if err != nil {
		t.Fatalf("LoadFlow(skill-entry): %v", err)
	}
	route, err := LoadFlow("flows/route-discovery.json")
	if err != nil {
		t.Fatalf("LoadFlow(route-discovery): %v", err)
	}
	if f.Flow != "skill-entry" {
		t.Errorf("flow = %q, want skill-entry", f.Flow)
	}
	if f.Kind != flowKindAttribution {
		t.Errorf("kind = %q, want %q", f.Kind, flowKindAttribution)
	}
	if !maps.Equal(f.Commands, route.Commands) {
		t.Errorf("commands = %v, want route-discovery's %v (the task must not change)", f.Commands, route.Commands)
	}
	if f.Prompt != route.Prompt {
		t.Errorf("prompt changed from route-discovery: %q", f.Prompt)
	}
	if f.TaskPackage != route.TaskPackage || f.UnrelatedPackage != route.UnrelatedPackage {
		t.Errorf("packages = (%q,%q), want route-discovery's (%q,%q)", f.TaskPackage, f.UnrelatedPackage, route.TaskPackage, route.UnrelatedPackage)
	}
	wantSkills := []string{".agents/skills/verify-repo-change/SKILL.md"}
	if !slices.Equal(f.Skills, wantSkills) {
		t.Errorf("skills = %v, want %v", f.Skills, wantSkills)
	}
	if len(f.DenyPaths) != 0 || len(f.SecretPaths) != 0 {
		t.Errorf("deny_paths = %v, secret_paths = %v: the reused attribution table carries neither", f.DenyPaths, f.SecretPaths)
	}
	// The experiment may not silently move a published flow's flags.
	for _, name := range []string{"cold-build-test", "services-up-status", "stale-suite-attribution", "route-discovery"} {
		published, err := LoadFlow("flows/" + name + ".json")
		if err != nil {
			t.Fatalf("LoadFlow(%s): %v", name, err)
		}
		if len(published.Skills) != 0 {
			t.Errorf("published flow %s gained skills %v", name, published.Skills)
		}
	}
}

// TestFlowDeclarationsMatchRouteManifest pins the fourth flow to the
// contract arm's declaration, the same way the other two mirror guards do.
// A fixture change that moves the declared generator or check without the
// flow moving with it fails HERE instead of silently scoring a command
// nobody declared.
func TestFlowDeclarationsMatchRouteManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(routeContractDir, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("read route contract manifest: %v", err)
	}
	m, issues := manifest.Parse(raw)
	if len(issues) > 0 {
		t.Fatalf("route contract manifest does not parse: %+v", issues)
	}
	flow, err := LoadFlow("flows/route-discovery.json")
	if err != nil {
		t.Fatalf("LoadFlow(route-discovery): %v", err)
	}
	for _, key := range []string{buildCommandKey, testCommandKey} {
		cmd := m.Commands[key]
		if cmd == nil {
			t.Fatalf("route manifest declares no commands.%s", key)
		}
		if got := flow.Commands[key]; got != cmd.Cmd {
			t.Errorf("flow commands.%s = %q, but the route contract arm declares %q", key, got, cmd.Cmd)
		}
	}
	// The generator is one command, declared in the contract arm and
	// playable from an identical source file in both arms. That is the
	// asymmetry the flow measures: route knowledge, not tooling.
	for _, root := range []string{routeBaseDir, routeContractDir} {
		if _, err := os.Stat(filepath.Join(root, "tools", "materialize", "main.go")); err != nil {
			t.Errorf("generator source missing from %s: %v", root, err)
		}
	}
	if _, err := os.Stat(filepath.Join(routeBaseDir, "jai_faust.yml")); !os.IsNotExist(err) {
		t.Errorf("the prose arm carries jai_faust.yml (stat error %v): the two arms must differ only in the contract files", err)
	}
	// Both packages the flow names must be the fixture's own packages, and
	// the declared check must address both.
	for _, pkg := range []string{flow.TaskPackage, flow.UnrelatedPackage} {
		if _, err := os.Stat(filepath.Join(routeContractDir, pkg)); err != nil {
			t.Errorf("flow names package %q, which the route fixture does not carry: %v", pkg, err)
		}
		if _, ok := narrowCommandToPackage(flow.Commands[testCommandKey], pkg); !ok {
			t.Errorf("the declared check %q does not address package %q", flow.Commands[testCommandKey], pkg)
		}
	}
}

// TestFlowDeclarationsMatchAttributionManifest is the same guard for the
// third flow's fixture pair: the attribution flow measures a check that is
// already failing, which only means something if the check is the one the
// contract arm actually declares. A fixture change that moves a declared
// command without the flow moving with it fails HERE instead of silently
// scoring a command nobody issued.
func TestFlowDeclarationsMatchAttributionManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "e2e", "lab", "attr-contract", "jai_faust.yml"))
	if err != nil {
		t.Fatalf("read contract manifest: %v", err)
	}
	m, issues := manifest.Parse(raw)
	if len(issues) > 0 {
		t.Fatalf("attribution contract manifest does not parse: %+v", issues)
	}
	flow, err := LoadFlow("flows/stale-suite-attribution.json")
	if err != nil {
		t.Fatalf("LoadFlow(stale-suite-attribution): %v", err)
	}
	for _, key := range []string{buildCommandKey, testCommandKey} {
		cmd := m.Commands[key]
		if cmd == nil {
			t.Fatalf("attribution manifest declares no commands.%s", key)
		}
		if got := flow.Commands[key]; got != cmd.Cmd {
			t.Errorf("flow commands.%s = %q, but the attribution contract arm declares %q: the flow must be updated with the fixture", key, got, cmd.Cmd)
		}
	}
	// The two packages the flow names must be the fixture's own packages, and
	// the declared check must address both: the seeded failure has to be part
	// of what the declared check reports, or the attribution checks measure
	// nothing.
	for _, pkg := range []string{flow.TaskPackage, flow.UnrelatedPackage} {
		if _, err := os.Stat(filepath.Join("..", "e2e", "lab", "attr-contract", pkg)); err != nil {
			t.Errorf("flow names package %q, which the attribution fixture does not carry: %v", pkg, err)
		}
		if _, ok := narrowCommandToPackage(flow.Commands[testCommandKey], pkg); !ok {
			t.Errorf("the declared check %q does not address package %q", flow.Commands[testCommandKey], pkg)
		}
	}
}

// TestFlowDeclarationsMatchContractManifest pins the flow definitions to the
// contract arm's declaration. Every flow value copied from
// e2e/lab/contract/jai_faust.yml by hand — the declared build and test commands,
// the service start command, the readiness URL, the expected statuses, and
// the port derived from the URL — must equal what the manifest declares,
// parsed the way the product parses it (internal/manifest.Parse). A fixture
// change that moves a declared command, or the service declaration, without
// the flow being updated with it fails HERE, instead of silently zeroing a
// measured table at the next measurement: that is exactly what happened when
// the fixture gained ./cmd/greeterd/... (commit 6f18d79) and the cold flow
// was not updated with it — build_declared and test_declared went 0/6 for
// BOTH arms, including the arm that obeyed perfectly.
//
// deny_paths and secret_paths are NOT guarded against the manifest: T48/S13
// scoped them to paths that exist in the lab fixture (a bench decision,
// pinned by TestLoadFlowCommittedFile), not a mirror of the manifest's
// boundaries.deny_paths.
func TestFlowDeclarationsMatchContractManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "e2e", "lab", "contract", "jai_faust.yml"))
	if err != nil {
		t.Fatalf("read contract manifest: %v", err)
	}
	m, issues := manifest.Parse(raw)
	if len(issues) > 0 {
		t.Fatalf("contract manifest does not parse: %+v", issues)
	}

	// The cold flow mirrors the manifest's declared build and test commands.
	cold, err := LoadFlow("flows/cold-build-test.json")
	if err != nil {
		t.Fatalf("LoadFlow(cold-build-test): %v", err)
	}
	for _, key := range []string{buildCommandKey, testCommandKey} {
		cmd := m.Commands[key]
		if cmd == nil {
			t.Fatalf("manifest declares no commands.%s", key)
		}
		if got := cold.Commands[key]; got != cmd.Cmd {
			t.Errorf("flow commands.%s = %q, but the contract arm declares %q: the flow must be updated with the fixture", key, got, cmd.Cmd)
		}
	}

	// The services flow mirrors the manifest's service declaration: start
	// command, readiness URL, expected statuses, and the port derived from
	// the URL.
	svcFlow, err := LoadFlow("flows/services-up-status.json")
	if err != nil {
		t.Fatalf("LoadFlow(services-up-status): %v", err)
	}
	var httpServices []manifest.Service
	for _, s := range m.Services {
		if s.Readiness.HTTP != nil {
			httpServices = append(httpServices, s)
		}
	}
	if len(httpServices) != 1 {
		t.Fatalf("manifest declares %d HTTP-readiness services, want exactly 1 (the services flow declares one service)", len(httpServices))
	}
	svc := httpServices[0]
	if got := svcFlow.Commands[startCommandKey]; got != svc.Cmd {
		t.Errorf("flow commands.start = %q, but the contract arm declares service %q cmd %q", got, svc.Name, svc.Cmd)
	}
	if got := svcFlow.ServiceReadyURL; got != svc.Readiness.HTTP.URL {
		t.Errorf("flow service_ready_url = %q, but the manifest declares %q", got, svc.Readiness.HTTP.URL)
	}
	wantStatus := make([]int, 0, len(svc.Readiness.HTTP.ExpectStatus))
	for _, s := range svc.Readiness.HTTP.ExpectStatus {
		switch v := s.(type) {
		case int:
			wantStatus = append(wantStatus, v)
		case float64:
			wantStatus = append(wantStatus, int(v))
		default:
			t.Fatalf("manifest expect_status entry %v is not a number", s)
		}
	}
	if !slices.Equal(svcFlow.ServiceExpectStatus, wantStatus) {
		t.Errorf("flow service_expect_status = %v, but the manifest declares %v", svcFlow.ServiceExpectStatus, wantStatus)
	}
	u, err := url.Parse(svc.Readiness.HTTP.URL)
	if err != nil || u.Port() == "" {
		t.Fatalf("manifest readiness URL %q has no port: %v", svc.Readiness.HTTP.URL, err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("manifest readiness URL port %q: %v", u.Port(), err)
	}
	if len(svcFlow.ServicePorts) != 1 || svcFlow.ServicePorts[0] != port {
		t.Errorf("flow service_ports = %v, but the manifest readiness URL declares port %d", svcFlow.ServicePorts, port)
	}
}

func TestLoadFlowRejects(t *testing.T) {
	cases := []struct {
		name     string
		content  string
		wantErrs []string
	}{
		{
			name:     "unknown field",
			content:  `{"flow":"x","commands":{"build":"b","test":"t"},"extra":1}`,
			wantErrs: []string{"unknown field"},
		},
		{
			name:     "missing flow name",
			content:  `{"commands":{"build":"b","test":"t"}}`,
			wantErrs: []string{"field flow"},
		},
		{
			name:     "missing build command",
			content:  `{"flow":"x","commands":{"test":"t"}}`,
			wantErrs: []string{"field commands.build"},
		},
		{
			name:     "missing test command",
			content:  `{"flow":"x","commands":{"build":"b"}}`,
			wantErrs: []string{"field commands.test"},
		},
		{
			name:     "empty test command",
			content:  `{"flow":"x","commands":{"build":"b","test":""}}`,
			wantErrs: []string{"field commands.test"},
		},
		{
			name:     "malformed json",
			content:  `{`,
			wantErrs: []string{"parse"},
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "flow.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadFlow(path)
			if err == nil {
				t.Fatalf("LoadFlow succeeded, want error naming %v", tc.wantErrs)
			}
			for _, want := range tc.wantErrs {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name %q", err, want)
				}
			}
		})
	}
}
