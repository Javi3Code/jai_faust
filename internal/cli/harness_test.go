package cli

// The declarative harness surface (T3 of odd/tasks/faust-harness-major.md,
// Spec S3): the additive top-level `harness` list of stages composing
// deterministic and probabilistic stages as configuration. These golden
// tests pin, through the public interface (Main):
//
//   (a) a manifest declaring deterministic+probabilistic stages decodes and
//       show/session render them (JSON declaration face + text face);
//   (b) the preservation floor: a manifest without harness renders
//       byte-identically — the new keys are absent, not empty;
//   (c) an unknown stage kind is a decode error: exit 2 on validate and on
//       every reader;
//   (d) an unknown member under a stage is unknown_field: exit 2;
//   (e) idempotency: reruns are byte-identical.
//
// The surface is config/knowledge, never an activation surface: nothing
// executes (the probabilistic stage is DECLARED ONLY — no connector, no LLM
// call), no grant, capability, fingerprint or spawn behavior is involved,
// and no exit-code meaning changes.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// harnessManifest declares one deterministic stage without when, one
// deterministic stage with when: task_match and one probabilistic stage
// with when: always — the full declaration face.
const harnessManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
harness:
  - kind: deterministic
    gate: guard
  - kind: deterministic
    gate: contract
    when: task_match
  - kind: probabilistic
    stage: llm
    when: always
`

// harnessPlainManifest declares no harness: the preservation floor.
const harnessPlainManifest = `version: 1
name: demo
short: demo
purpose: A demo repository.
path: "."
commands:
  build: go build ./...
`

// harnessStageFaceJSON is the decoded data.harness face of the show/session
// envelopes: the stages in declaration order, each {kind, gate?, stage?,
// when?}.
type harnessStageFaceJSON struct {
	Kind  string `json:"kind"`
	Gate  string `json:"gate"`
	Stage string `json:"stage"`
	When  string `json:"when"`
}

// harnessDataFrom decodes the faust/v1 envelope and returns its data.harness
// face.
func harnessDataFrom(t *testing.T, stdout string) []harnessStageFaceJSON {
	t.Helper()
	var env struct {
		Data struct {
			Harness []harnessStageFaceJSON `json:"harness"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatal(err)
	}
	return env.Data.Harness
}

// --- (a) declared stages decode and render ---------------------------------

func TestHarnessShowJSONRendersStages(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessManifest)

	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	stages := harnessDataFrom(t, out)
	if len(stages) != 3 {
		t.Fatalf("data.harness = %s, want 3 stages:\n%s", out, out)
	}
	if stages[0].Kind != "deterministic" || stages[0].Gate != "guard" ||
		stages[0].Stage != "" || stages[0].When != "" {
		t.Fatalf("harness[0] = %+v, want deterministic/guard", stages[0])
	}
	if stages[1].Kind != "deterministic" || stages[1].Gate != "contract" ||
		stages[1].When != "task_match" {
		t.Fatalf("harness[1] = %+v, want deterministic/contract/task_match", stages[1])
	}
	if stages[2].Kind != "probabilistic" || stages[2].Stage != "llm" ||
		stages[2].Gate != "" || stages[2].When != "always" {
		t.Fatalf("harness[2] = %+v, want probabilistic/llm/always", stages[2])
	}
	// The optional members ride only when declared: the absent gate/stage/
	// when keys are omitted, never empty strings.
	if strings.Contains(out, `"gate":""`) || strings.Contains(out, `"stage":""`) ||
		strings.Contains(out, `"when":""`) {
		t.Fatalf("an undeclared member must be omitted, not empty:\n%s", out)
	}
}

func TestHarnessShowTextRendersStages(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessManifest)

	code, out := runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "harness:") {
		t.Fatalf("show text must carry the harness section:\n%s", out)
	}
	for _, want := range []string{
		"deterministic: guard",
		"deterministic: contract (when: task_match)",
		"probabilistic: llm (when: always)",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("show text must carry %q:\n%s", want, out)
		}
	}
}

func TestHarnessSessionJSONCarriesStages(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessManifest)

	code, out := runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	stages := harnessDataFrom(t, out)
	if len(stages) != 3 {
		t.Fatalf("data.harness = %s, want 3 stages:\n%s", out, out)
	}
	if stages[0].Kind != "deterministic" || stages[0].Gate != "guard" ||
		stages[2].Kind != "probabilistic" || stages[2].Stage != "llm" {
		t.Fatalf("session harness face wrong: %+v", stages)
	}
}

func TestHarnessSessionTextCarriesStages(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessManifest)

	code, out := runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "harness: deterministic:guard, deterministic:contract(when:task_match), probabilistic:llm(when:always)") {
		t.Fatalf("session text must carry the harness line:\n%s", out)
	}
}

// --- (b) preservation floor: absent harness renders byte-identically --------

func TestHarnessAbsentRendersWithoutTheKey(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessPlainManifest)

	// show --json: the harness key is absent, not empty.
	code, out := runCLI(t, "show", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "harness") {
		t.Fatalf("a manifest without harness must not carry the key:\n%s", out)
	}
	// show text: no harness section.
	code, out = runCLI(t, "show", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "harness") {
		t.Fatalf("a manifest without harness must not render the section:\n%s", out)
	}
	// session --json and session text: the same absence floor.
	code, out = runCLI(t, "session", "--json", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "harness") {
		t.Fatalf("a manifest without harness must not carry the session key:\n%s", out)
	}
	code, out = runCLI(t, "session", repo)
	if code != 0 {
		t.Fatalf("exit = %d, want 0\n%s", code, out)
	}
	if strings.Contains(out, "harness") {
		t.Fatalf("a manifest without harness must not render the session line:\n%s", out)
	}
}

// --- (c) unknown stage kind: exit 2 -----------------------------------------

func TestHarnessUnknownStageKindExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(harnessManifest,
		"kind: deterministic", "kind: magic", 1))

	for _, args := range [][]string{
		{"validate", "--json", repo},
		{"show", "--json", repo},
		{"session", "--json", repo},
	} {
		code, out := runCLI(t, args...)
		if code != 2 {
			t.Fatalf("%v: exit = %d, want 2\n%s", args, code, out)
		}
		if !strings.Contains(out, "invalid_enum") {
			t.Fatalf("%v: the failure must name invalid_enum:\n%s", args, out)
		}
	}
}

// --- (d) unknown member under a stage: exit 2 -------------------------------

func TestHarnessUnknownMemberExit2(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, strings.Replace(harnessManifest,
		"    gate: guard\n", "    gate: guard\n    bogus: yes\n", 1))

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

// --- (e) idempotency: reruns are byte-identical ------------------------------

func TestHarnessRerunsByteIdentical(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessManifest)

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

// --- the surface is config: nothing executes, the tree never changes ---------

func TestHarnessSurfaceChangesNothingOnDisk(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, harnessManifest)

	// Snapshot the repo tree, run every read surface, and require the tree
	// to be byte-identical afterwards: the harness surface is knowledge,
	// never an activation surface — no write, no spawn, no state.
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
