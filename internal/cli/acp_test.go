package cli

// The declarative ACP connector surface (T5 of odd/tasks/faust-harness-major.md,
// Spec S5): the additive top-level `acp` object declaring how a connector
// would speak ACP (Agent Client Protocol — the JSON-RPC editor↔agent standard,
// protocol v1). These golden tests pin, through the public interface (Main):
//
//   (a) a manifest declaring the surface decodes and show/session render it
//       (JSON declaration face + text face);
//   (b) the preservation floor: a manifest without acp renders byte-identically
//       — the new keys are absent, not empty;
//   (c) an unknown member under acp is unknown_field: exit 2;
//   (d) a wrong-typed enabled/endpoint/protocol is decode_error: exit 2;
//   (e) idempotency: reruns are byte-identical;
//   (f) nothing opens a socket or spawns: the repo tree is byte-identical
//       across runs.
//
// The surface is config/knowledge, never an activation surface: nothing
// connects, no socket is opened, no LLM is called, no grant, capability,
// fingerprint or spawn behavior is involved, and no exit-code meaning changes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// acpManifest declares the full surface: every member present.
const acpManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
acp:
  enabled: true
  endpoint: "ws://127.0.0.1:9000/acp"
  protocol: "1"
  capabilities:
    - prompt
    - cancel
`

// acpPlainManifest declares no acp: the preservation floor.
const acpPlainManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// acpFaceJSON is the decoded data.acp face of the show/session envelopes:
// the declared members only — an absent member is omitted, never empty.
type acpFaceJSON struct {
	Enabled      *bool    `json:"enabled"`
	Endpoint     string   `json:"endpoint"`
	Protocol     string   `json:"protocol"`
	Capabilities []string `json:"capabilities"`
}

// acpDataFrom decodes the faust/v1 envelope and returns its data.acp face.
func acpDataFrom(t *testing.T, stdout string) *acpFaceJSON {
	t.Helper()
	var env struct {
		Data struct {
			ACP *acpFaceJSON `json:"acp"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatal(err)
	}
	return env.Data.ACP
}

// --- (a) declared surface decodes and renders --------------------------------

func TestACPShowJSONRendersDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpManifest)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	a := acpDataFrom(t, out)
	if a == nil {
		t.Fatalf("data.acp = nil, want the declared surface:\n%s", out)
	}
	if a.Enabled == nil || !*a.Enabled {
		t.Fatalf("acp.enabled = %v, want pointer to true", a.Enabled)
	}
	if a.Endpoint != "ws://127.0.0.1:9000/acp" {
		t.Fatalf("acp.endpoint = %q", a.Endpoint)
	}
	if a.Protocol != "1" {
		t.Fatalf("acp.protocol = %q, want \"1\"", a.Protocol)
	}
	if len(a.Capabilities) != 2 || a.Capabilities[0] != "prompt" || a.Capabilities[1] != "cancel" {
		t.Fatalf("acp.capabilities = %v, want [prompt cancel]", a.Capabilities)
	}
}

func TestACPShowJSONCarriesDeclaredMembersOnly(t *testing.T) {
	hermeticCLI(t)
	// A partial declaration: enabled:false + endpoint only. The face carries
	// the declared members only — protocol and capabilities are omitted, and
	// a declared enabled:false rides as false (never dropped as empty).
	repo := envelopeFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
acp:
  enabled: false
  endpoint: "ws://127.0.0.1:9000/acp"
`)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	a := acpDataFrom(t, out)
	if a == nil {
		t.Fatalf("data.acp = nil, want the declared surface:\n%s", out)
	}
	if a.Enabled == nil || *a.Enabled {
		t.Fatalf("acp.enabled = %v, want pointer to false", a.Enabled)
	}
	if a.Endpoint != "ws://127.0.0.1:9000/acp" {
		t.Fatalf("acp.endpoint = %q", a.Endpoint)
	}
	if strings.Contains(out, `"protocol"`) || strings.Contains(out, `"capabilities"`) {
		t.Fatalf("an undeclared member must be omitted, not empty:\n%s", out)
	}
}

func TestACPShowTextRendersDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpManifest)

	code, out := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "acp:") {
		t.Fatalf("show text must carry the acp section:\n%s", out)
	}
	for _, want := range []string{
		"enabled: true",
		"endpoint: ws://127.0.0.1:9000/acp",
		"protocol: 1",
		"capabilities: prompt, cancel",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("show text must carry %q:\n%s", want, out)
		}
	}
}

func TestACPSessionJSONCarriesDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpManifest)

	code, out := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	a := acpDataFrom(t, out)
	if a == nil {
		t.Fatalf("data.acp = nil, want the declared surface:\n%s", out)
	}
	if a.Enabled == nil || !*a.Enabled || a.Protocol != "1" ||
		len(a.Capabilities) != 2 || a.Capabilities[0] != "prompt" {
		t.Fatalf("session acp face wrong: %+v", a)
	}
}

func TestACPSessionTextCarriesDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpManifest)

	code, out := runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "acp: enabled=true endpoint=ws://127.0.0.1:9000/acp protocol=1 capabilities=prompt,cancel") {
		t.Fatalf("session text must carry the acp line:\n%s", out)
	}
}

// --- (b) preservation floor: absent acp renders byte-identically -------------

func TestACPAbsentRendersWithoutTheKey(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpPlainManifest)

	// show --json: the acp key is absent, not empty.
	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "acp") {
		t.Fatalf("a manifest without acp must not carry the key:\n%s", out)
	}
	// show text: no acp section.
	code, out = runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "acp") {
		t.Fatalf("a manifest without acp must not render the section:\n%s", out)
	}
	// session --json and session text: the same absence floor.
	code, out = runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "acp") {
		t.Fatalf("a manifest without acp must not carry the session key:\n%s", out)
	}
	code, out = runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "acp") {
		t.Fatalf("a manifest without acp must not render the session line:\n%s", out)
	}
}

// --- (c) unknown member under acp: exit 2 -------------------------------------

func TestACPUnknownMemberExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(acpManifest,
		"  protocol: \"1\"\n", "  protocol: \"1\"\n  bogus: yes\n", 1))

	for _, args := range [][]string{
		{"validate", "--json", repo},
		{"show", "--json", repo},
		{"session", "--json", repo},
	} {
		code, out := runCLI(t, args...)
		if code != 2 {
			t.Fatalf("%v: exit = %d, want 2\n%s", args, code, out)
		}
		if !strings.Contains(out, "unknown_field") {
			t.Fatalf("%v: the failure must name unknown_field:\n%s", args, out)
		}
	}
}

// --- (d) wrong-typed members: exit 2 ------------------------------------------

func TestACPWrongTypedMembersExit2(t *testing.T) {
	hermeticCLI(t)
	cases := []struct {
		name     string
		manifest string
	}{
		{"enabled non-boolean", strings.Replace(acpManifest,
			"  enabled: true\n", "  enabled: \"yes\"\n", 1)},
		{"endpoint non-string", strings.Replace(acpManifest,
			"  endpoint: \"ws://127.0.0.1:9000/acp\"\n", "  endpoint: 5\n", 1)},
		{"protocol non-string", strings.Replace(acpManifest,
			"  protocol: \"1\"\n", "  protocol: true\n", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := envelopeFixtureRepo(t, tc.manifest)
			for _, args := range [][]string{
				{"validate", "--json", repo},
				{"show", "--json", repo},
				{"session", "--json", repo},
			} {
				code, out := runCLI(t, args...)
				if code != 2 {
					t.Fatalf("%v: exit = %d, want 2\n%s", args, code, out)
				}
				if !strings.Contains(out, "decode_error") {
					t.Fatalf("%v: the failure must name decode_error:\n%s", args, out)
				}
			}
		})
	}
}

// --- (e) idempotency: reruns are byte-identical --------------------------------

func TestACPRerunsByteIdentical(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpManifest)

	for _, args := range [][]string{
		{"show", "--json", repo},
		{"show", repo},
		{"session", "--json", repo},
		{"session", repo},
	} {
		code1, out1 := runCLI(t, args...)
		if code1 != 0 {
			t.Fatalf("%v: exit = %d, want 0\n%s", args, code1, out1)
		}
		code2, out2 := runCLI(t, args...)
		if code2 != 0 {
			t.Fatalf("%v: second exit = %d, want 0\n%s", args, code2, out2)
		}
		if out1 != out2 {
			t.Fatalf("%v: reruns are not byte-identical:\nA: %s\nB: %s", args, out1, out2)
		}
	}
}

// --- (f) the surface is config: nothing connects, the tree never changes --------

func TestACPSurfaceChangesNothingOnDisk(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, acpManifest)

	// Snapshot the repo tree, run every read surface, and require the tree
	// to be byte-identical afterwards: the acp surface is knowledge, never
	// an activation surface — no write, no spawn, no socket, no state.
	snapshot := func() map[string]string {
		files := map[string]string{}
		err := filepath.Walk(repo, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			data, rerr := os.ReadFile(path)
			if rerr != nil {
				return rerr
			}
			files[path] = string(data)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := snapshot()
	for _, args := range [][]string{
		{"validate", "--json", repo},
		{"show", "--json", repo},
		{"session", "--json", repo},
	} {
		if code, out := runCLI(t, args...); code != 0 {
			t.Fatalf("%v: exit = %d, want 0\n%s", args, code, out)
		}
	}
	after := snapshot()
	if len(before) != len(after) {
		t.Fatalf("the repo tree changed: %d files before, %d after", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			t.Fatalf("the repo tree changed at %s", path)
		}
	}
}
