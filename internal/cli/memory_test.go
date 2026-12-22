package cli

// The declarative memory protocol surface (T6 of odd/tasks/faust-harness-major.md,
// Spec S6): the additive top-level `memory` object — a user-configurable
// memory protocol pointer ({backend, endpoint?, scope?, ttl_seconds?}) that
// DECLARES how a memory protocol would be reached. These golden tests pin,
// through the public interface (Main):
//
//   (a) a manifest declaring the surface decodes and show/session render it
//       (JSON declaration face + text face);
//   (b) the preservation floor: a manifest without memory renders
//       byte-identically — the new keys are absent, not empty;
//   (c) an unknown member under memory is unknown_field: exit 2;
//   (d) a wrong-typed backend/endpoint/scope/ttl_seconds is decode_error:
//       exit 2; a memory surface without a backend is missing_field: exit 2;
//   (e) idempotency: reruns are byte-identical;
//   (f) nothing reads or writes memory and nothing opens a socket: the repo
//       tree is byte-identical across runs.
//
// The surface is config/knowledge, never an activation surface: jai_faust
// never reads or writes memory, never opens a socket, never starts anything
// (execution is a later unit), no grant, capability, fingerprint or spawn
// behavior is involved, and no exit-code meaning changes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// memoryManifest declares the full surface: every member present.
const memoryManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
memory:
  backend: engram
  endpoint: "http://127.0.0.1:7331"
  scope: "project"
  ttl_seconds: 3600
`

// memoryPlainManifest declares no memory: the preservation floor.
const memoryPlainManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// memoryFaceJSON is the decoded data.memory face of the show/session
// envelopes: the declared members only — an absent member is omitted, never
// empty.
type memoryFaceJSON struct {
	Backend    string `json:"backend"`
	Endpoint   string `json:"endpoint"`
	Scope      string `json:"scope"`
	TTLSeconds *int   `json:"ttl_seconds"`
}

// memoryDataFrom decodes the faust/v1 envelope and returns its data.memory
// face.
func memoryDataFrom(t *testing.T, stdout string) *memoryFaceJSON {
	t.Helper()
	var env struct {
		Data struct {
			Memory *memoryFaceJSON `json:"memory"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatal(err)
	}
	return env.Data.Memory
}

// --- (a) declared surface decodes and renders --------------------------------

func TestMemoryShowJSONRendersDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryManifest)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	mem := memoryDataFrom(t, out)
	if mem == nil {
		t.Fatalf("data.memory = nil, want the declared surface:\n%s", out)
	}
	if mem.Backend != "engram" {
		t.Fatalf("memory.backend = %q, want \"engram\"", mem.Backend)
	}
	if mem.Endpoint != "http://127.0.0.1:7331" {
		t.Fatalf("memory.endpoint = %q", mem.Endpoint)
	}
	if mem.Scope != "project" {
		t.Fatalf("memory.scope = %q, want \"project\"", mem.Scope)
	}
	if mem.TTLSeconds == nil || *mem.TTLSeconds != 3600 {
		t.Fatalf("memory.ttl_seconds = %v, want pointer to 3600", mem.TTLSeconds)
	}
}

func TestMemoryShowJSONCarriesDeclaredMembersOnly(t *testing.T) {
	hermeticCLI(t)
	// A partial declaration: backend + ttl_seconds only. The face carries
	// the declared members only — endpoint and scope are omitted, never
	// empty.
	repo := envelopeFixtureRepo(t, `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
memory:
  backend: file
  ttl_seconds: 60
`)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	mem := memoryDataFrom(t, out)
	if mem == nil {
		t.Fatalf("data.memory = nil, want the declared surface:\n%s", out)
	}
	if mem.Backend != "file" {
		t.Fatalf("memory.backend = %q, want \"file\"", mem.Backend)
	}
	if mem.TTLSeconds == nil || *mem.TTLSeconds != 60 {
		t.Fatalf("memory.ttl_seconds = %v, want pointer to 60", mem.TTLSeconds)
	}
	if strings.Contains(out, `"endpoint"`) || strings.Contains(out, `"scope"`) {
		t.Fatalf("an undeclared member must be omitted, not empty:\n%s", out)
	}
}

func TestMemoryShowTextRendersDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryManifest)

	code, out := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "memory:") {
		t.Fatalf("show text must carry the memory section:\n%s", out)
	}
	for _, want := range []string{
		"backend: engram",
		"endpoint: http://127.0.0.1:7331",
		"scope: project",
		"ttl_seconds: 3600",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("show text must carry %q:\n%s", want, out)
		}
	}
}

func TestMemorySessionJSONCarriesDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryManifest)

	code, out := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	mem := memoryDataFrom(t, out)
	if mem == nil {
		t.Fatalf("data.memory = nil, want the declared surface:\n%s", out)
	}
	if mem.Backend != "engram" || mem.Endpoint != "http://127.0.0.1:7331" ||
		mem.Scope != "project" || mem.TTLSeconds == nil || *mem.TTLSeconds != 3600 {
		t.Fatalf("session memory face wrong: %+v", mem)
	}
}

func TestMemorySessionTextCarriesDeclaration(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryManifest)

	code, out := runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "memory: backend=engram endpoint=http://127.0.0.1:7331 scope=project ttl_seconds=3600") {
		t.Fatalf("session text must carry the memory line:\n%s", out)
	}
}

// --- (b) preservation floor: absent memory renders byte-identically ----------

func TestMemoryAbsentRendersWithoutTheKey(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryPlainManifest)

	// show --json: the memory key is absent, not empty.
	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "memory") {
		t.Fatalf("a manifest without memory must not carry the key:\n%s", out)
	}
	// show text: no memory section.
	code, out = runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "memory") {
		t.Fatalf("a manifest without memory must not render the section:\n%s", out)
	}
	// session --json and session text: the same absence floor.
	code, out = runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "memory") {
		t.Fatalf("a manifest without memory must not carry the session key:\n%s", out)
	}
	code, out = runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "memory") {
		t.Fatalf("a manifest without memory must not render the session line:\n%s", out)
	}
}

// --- (c) unknown member under memory: exit 2 ----------------------------------

func TestMemoryUnknownMemberExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(memoryManifest,
		"  scope: \"project\"\n", "  scope: \"project\"\n  bogus: yes\n", 1))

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

// --- (d) wrong-typed members and a missing backend: exit 2 ---------------------

func TestMemoryWrongTypedMembersExit2(t *testing.T) {
	hermeticCLI(t)
	cases := []struct {
		name     string
		manifest string
	}{
		{"backend non-string", strings.Replace(memoryManifest,
			"  backend: engram\n", "  backend: 5\n", 1)},
		{"endpoint non-string", strings.Replace(memoryManifest,
			"  endpoint: \"http://127.0.0.1:7331\"\n", "  endpoint: 5\n", 1)},
		{"scope non-string", strings.Replace(memoryManifest,
			"  scope: \"project\"\n", "  scope: true\n", 1)},
		{"ttl_seconds non-integer", strings.Replace(memoryManifest,
			"  ttl_seconds: 3600\n", "  ttl_seconds: \"soon\"\n", 1)},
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

func TestMemoryMissingBackendExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(memoryManifest,
		"  backend: engram\n", "", 1))

	for _, args := range [][]string{
		{"validate", "--json", repo},
		{"show", "--json", repo},
		{"session", "--json", repo},
	} {
		code, out := runCLI(t, args...)
		if code != 2 {
			t.Fatalf("%v: exit = %d, want 2\n%s", args, code, out)
		}
		if !strings.Contains(out, "missing_field") {
			t.Fatalf("%v: the failure must name missing_field:\n%s", args, out)
		}
	}
}

// --- (e) idempotency: reruns are byte-identical --------------------------------

func TestMemoryRerunsByteIdentical(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryManifest)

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

// --- (f) the surface is config: nothing reads/writes memory, the tree never
// changes ----------------------------------------------------------------------

func TestMemorySurfaceChangesNothingOnDisk(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, memoryManifest)

	// Snapshot the repo tree, run every read surface, and require the tree
	// to be byte-identical afterwards: the memory surface is knowledge,
	// never an activation surface — no read of any memory store, no write,
	// no spawn, no socket, no state.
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
