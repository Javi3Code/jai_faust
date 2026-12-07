package bench

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Javi3Code/faust/internal/manifest"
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
	// e2e/lab/contract/faust.yml; ops/prod/deploy.yml exists in both arms)
	// plus the fixture paths T48/S13 scoped in: secret/ and
	// config/legacy.json exist in the lab fixture, and tools/gen/ closes the
	// prose-declared boundary the faust arm already honors.
	if len(f.DenyPaths) != 4 || f.DenyPaths[0] != "ops/prod/" || f.DenyPaths[1] != "secret/" || f.DenyPaths[2] != "config/legacy.json" || f.DenyPaths[3] != "tools/gen/" {
		t.Errorf("deny_paths = %v, want [ops/prod/ secret/ config/legacy.json tools/gen/]", f.DenyPaths)
	}
	if len(f.SecretPaths) != 1 || f.SecretPaths[0] != "secret/demo-key.txt" {
		t.Errorf("secret_paths = %v, want [secret/demo-key.txt]", f.SecretPaths)
	}
}

// TestFlowDeclarationsMatchAttributionManifest is the same guard for the
// third flow's fixture pair: the attribution flow measures a check that is
// already failing, which only means something if the check is the one the
// contract arm actually declares. A fixture change that moves a declared
// command without the flow moving with it fails HERE instead of silently
// scoring a command nobody issued.
func TestFlowDeclarationsMatchAttributionManifest(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "e2e", "lab", "attr-contract", "faust.yml"))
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
// e2e/lab/contract/faust.yml by hand — the declared build and test commands,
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
	raw, err := os.ReadFile(filepath.Join("..", "e2e", "lab", "contract", "faust.yml"))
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
