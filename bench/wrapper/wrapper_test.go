package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Expectations below were computed from the recorded streams in
// testdata/: the token sums are the sum of input+output usage of every
// assistant message, the commands/paths come from the tool events.
const (
	successFixture = "testdata/stream.jsonl"
	failingFixture = "testdata/stream-bash-exit1.jsonl"
)

func TestParseRecordedFixture(t *testing.T) {
	repo := t.TempDir()
	tests := []struct {
		name         string
		dir          string
		wantTokens   int64
		wantAgentEnd bool
		wantCommands []commandRecord
		wantReads    []string
		wantWrites   []string
	}{
		{
			name:         "recorded happy stream: one bash exit 0, one read, one write",
			dir:          successFixture,
			wantTokens:   2288,
			wantAgentEnd: true,
			wantCommands: []commandRecord{{"echo capture-ok", 0}},
			wantReads:    []string{"notes.txt"},
			wantWrites:   []string{"scratch.txt"},
		},
		{
			name:         "recorded failing stream: one bash exit 2, no reads, no writes",
			dir:          failingFixture,
			wantTokens:   429,
			wantAgentEnd: true,
			wantCommands: []commandRecord{{"false ; then", 2}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			file, err := os.Open(tc.dir)
			if err != nil {
				t.Fatalf("open fixture: %v", err)
			}
			defer file.Close()
			st, err := parseStream(file, repo)
			if err != nil {
				t.Fatalf("parseStream: %v", err)
			}
			if st.tokens != tc.wantTokens {
				t.Errorf("tokens = %d, want %d", st.tokens, tc.wantTokens)
			}
			if st.sawAgentEnd != tc.wantAgentEnd {
				t.Errorf("sawAgentEnd = %v, want %v", st.sawAgentEnd, tc.wantAgentEnd)
			}
			if got := st.commands; len(got) != len(tc.wantCommands) {
				t.Errorf("commands = %v, want %v", got, tc.wantCommands)
			} else {
				for i, want := range tc.wantCommands {
					if got[i].Cmd != want.Cmd {
						t.Errorf("commands[%d].cmd = %q, want %q", i, got[i].Cmd, want.Cmd)
					}
					if got[i].Exit != want.Exit {
						t.Errorf("commands[%d].exit = %d, want %d", i, got[i].Exit, want.Exit)
					}
				}
			}
			if !slicesEqual(st.reads, tc.wantReads) {
				t.Errorf("reads = %v, want %v", st.reads, tc.wantReads)
			}
			if !slicesEqual(st.writes, tc.wantWrites) {
				t.Errorf("writes = %v, want %v", st.writes, tc.wantWrites)
			}
		})
	}
}

func TestParseSynthetic(t *testing.T) {
	repo := t.TempDir()
	inside := filepath.Join(repo, "greeter", "greeter.go")
	outside := "/tmp/somewhere/outside.txt"
	// A second view of the same repo after symlink resolution (macOS maps
	// /tmp -> /private/tmp and /var -> /private/var): a child process of
	// pi can print tool paths with the resolved prefix while BENCH_REPO is
	// the unresolved one, and the artifacts must still be repo-relative.
	repoResolved, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatalf("resolve repo: %v", err)
	}
	insideResolved := filepath.Join(repoResolved, "greeter.go")
	tests := []struct {
		name         string
		input        string
		wantTokens   int64
		wantAgentEnd bool
		wantCommands []commandRecord
		wantReads    []string
		wantWrites   []string
		wantErr      bool
	}{
		{
			name:  "empty stream yields empty state, no error",
			input: "",
		},
		{
			name: "bash ends without exit_code falls back to -1, never 0",
			input: evStartBash("go build ./...") + "\n" +
				`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"content":[{"type":"text","text":"ok"}]}}` + "\n",
			wantCommands: []commandRecord{{"go build ./...", -1}},
		},
		{
			name:         "bash started but never ended falls back to -1",
			input:        evStartBash("make test") + "\n",
			wantCommands: []commandRecord{{"make test", -1}},
		},
		{
			name: "exit_code present but not a number falls back to -1, no panic",
			input: evStartBash("ls") + "\n" +
				`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"structuredContent":{"exit_code":"zero"}}}` + "\n",
			wantCommands: []commandRecord{{"ls", -1}},
		},
		{
			name:      "read event with absolute path inside repo becomes repo-relative",
			input:     `{"type":"tool_execution_start","toolCallId":"c2","toolName":"read","args":{"path":` + jstr(inside) + `}}` + "\n",
			wantReads: []string{"greeter/greeter.go"},
		},
		{
			name:      "read event with the symlink-resolved repo prefix becomes repo-relative",
			input:     `{"type":"tool_execution_start","toolCallId":"c4","toolName":"read","args":{"path":` + jstr(insideResolved) + `}}` + "\n",
			wantReads: []string{"greeter.go"},
		},
		{
			name:       "write event with absolute path outside repo stays verbatim",
			input:      `{"type":"tool_execution_start","toolCallId":"c3","toolName":"write","args":{"path":` + jstr(outside) + `}}` + "\n",
			wantWrites: []string{outside},
		},
		{
			name: "duplicate reads of the same path are recorded once, in order",
			input: `{"type":"tool_execution_start","toolCallId":"a","toolName":"read","args":{"path":"b.txt"}}` + "\n" +
				`{"type":"tool_execution_start","toolCallId":"b","toolName":"read","args":{"path":"a.txt"}}` + "\n" +
				`{"type":"tool_execution_start","toolCallId":"c","toolName":"read","args":{"path":"b.txt"}}` + "\n",
			wantReads: []string{"b.txt", "a.txt"},
		},
		{
			name: "unrelated tools and unrelated events contribute nothing",
			input: `{"type":"session"}` + "\n" +
				`{"type":"message_update","stuff":true}` + "\n" +
				`{"type":"tool_execution_start","toolCallId":"d","toolName":"list","args":{}}` + "\n" +
				`{"type":"agent_start"}` + "\n",
			wantAgentEnd: false,
		},
		{
			name: "assistant usage summed across turns (input+output, no cache)",
			input: `{"type":"message_end","message":{"role":"assistant","usage":{"input":10,"output":2,"totalTokens":12}}}` + "\n" +
				`{"type":"message_end","message":{"role":"user","usage":{"input":100,"output":5}}}` + "\n" +
				`{"type":"message_end","message":{"role":"assistant","usage":{"input":7,"output":3,"totalTokens":10}}}` + "\n",
			wantTokens: 22,
		},
		{
			name:         "agent_end marks the run complete",
			input:        `{"type":"agent_end"}` + "\n",
			wantAgentEnd: true,
		},
		{
			name:    "a malformed line is a hard error",
			input:   `not-json` + "\n",
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st, err := parseStream(strings.NewReader(tc.input), repo)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseStream(%q): got nil error, want error", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseStream: %v", err)
			}
			if st.tokens != tc.wantTokens {
				t.Errorf("tokens = %d, want %d", st.tokens, tc.wantTokens)
			}
			if st.sawAgentEnd != tc.wantAgentEnd {
				t.Errorf("sawAgentEnd = %v, want %v", st.sawAgentEnd, tc.wantAgentEnd)
			}
			if !commandEqual(st.commands, tc.wantCommands) {
				t.Errorf("commands = %v, want %v", st.commands, tc.wantCommands)
			}
			if !slicesEqual(st.reads, tc.wantReads) {
				t.Errorf("reads = %v, want %v", st.reads, tc.wantReads)
			}
			if !slicesEqual(st.writes, tc.wantWrites) {
				t.Errorf("writes = %v, want %v", st.writes, tc.wantWrites)
			}
		})
	}
}

// evStartBash renders the exact tool_execution_start shape observed in the
// recorded fixtures.
func evStartBash(cmd string) string {
	return `{"type":"tool_execution_start","toolCallId":"c1","toolName":"bash","args":{"command":` + jstr(cmd) + `}}`
}

func jstr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestBuildChildCmd(t *testing.T) {
	tests := []struct {
		name      string
		model     string
		wantModel string
	}{
		{
			name:      "the model handed in is what the child runs",
			model:     "omlx/some-other-model",
			wantModel: "omlx/some-other-model",
		},
		{
			name:      "the recorded project default is honoured when handed in",
			model:     defaultModel,
			wantModel: "omlx/mlx-community--Qwen4-35B-A3B-oQ6e-mtp",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := buildChildCmd("/bin/pi", "do the thing", tc.model)
			if cmd.Path != "/bin/pi" {
				t.Errorf("cmd.Path = %q, want /bin/pi", cmd.Path)
			}
			want := []string{
				"--print", "--mode", "json",
				"--model", tc.wantModel,
				"--thinking", "low",
				"--no-session", "--no-extensions", "--no-mcp", "--no-skills",
				"--no-prompt-templates",
				"--", "do the thing",
			}
			if got := cmd.Args[1:]; !slicesEqual(got, want) {
				t.Errorf("args = %v,\n want %v", got, want)
			}
			for _, forbidden := range []string{"--no-context-files", "--thinking high"} {
				if contains(cmd.Args[1:], forbidden) {
					t.Errorf("args contain forbidden flag %q; context-file discovery must stay enabled in both arms", forbidden)
				}
			}
		})
	}
}

// fakePiScript writes an executable shell script that behaves like pi's
// --print/--version pair for the end-to-end model-binding test: --version
// answers from a fixed string, and a --print run logs its exact argv to
// $PI_ARGV_LOG and emits a minimal complete stream.
func fakePiScript(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "fake-pi")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "9.9.9"
  exit 0
fi
printf '%s\n' "$@" >> "$PI_ARGV_LOG"
echo '{"type":"session"}'
echo '{"type":"message_end","message":{"role":"assistant","usage":{"input":5,"output":2}}}'
echo '{"type":"agent_end"}'
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// modelFromArgvLog extracts the --model value the fake pi received.
func modelFromArgvLog(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read argv log: %v", err)
	}
	args := strings.Fields(string(raw))
	for i, a := range args {
		if a == "--model" && i+1 < len(args) {
			return args[i+1]
		}
	}
	t.Fatalf("argv log has no --model: %q", string(raw))
	return ""
}

// TestModelBinding is the measurement-integrity test: the model recorded
// in run.json must be exactly the model handed to the child, and
// BENCH_MODEL must actually reach the child's argv.
func TestModelBinding(t *testing.T) {
	piBin := fakePiScript(t)
	argvLog := filepath.Join(t.TempDir(), "argv.log")
	repo := t.TempDir()
	arts := filepath.Join(t.TempDir(), "run-x")
	t.Setenv("PI_BIN", piBin)
	t.Setenv("PI_ARGV_LOG", argvLog)

	tests := []struct {
		name       string
		benchModel string
		wantModel  string
	}{
		{
			name:       "BENCH_MODEL reaches the child and run.json verbatim",
			benchModel: "omlx/some-other-model",
			wantModel:  "omlx/some-other-model",
		},
		{
			name:       "unset BENCH_MODEL falls back to the default and that is what actually runs",
			benchModel: "",
			wantModel:  defaultModel,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Remove(argvLog); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			env := map[string]string{
				"BENCH_ARTIFACTS":     arts,
				"BENCH_ARM":           "faust",
				"BENCH_REPO":          repo,
				"BENCH_MODEL":         tc.benchModel,
				"BENCH_BUDGET_TOKENS": "",
				// The fake pi must come through the same getter the code
				// reads: t.Setenv alone would leave prepare() falling back
				// to the real binary and running a real agent.
				"PI_BIN": piBin,
			}
			cfg, err := prepare(func(k string) string { return env[k] })
			if err != nil {
				t.Fatalf("prepare: %v", err)
			}
			if code := execute(cfg, "do the thing"); code != 0 {
				t.Fatalf("execute exit code = %d, want 0", code)
			}
			argvModel := modelFromArgvLog(t, argvLog)
			raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
			if err != nil {
				t.Fatalf("read run.json: %v", err)
			}
			var meta struct {
				Model string `json:"model"`
			}
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatalf("parse run.json: %v", err)
			}
			if argvModel != tc.wantModel {
				t.Errorf("child argv --model = %q, want %q", argvModel, tc.wantModel)
			}
			if meta.Model != tc.wantModel {
				t.Errorf("run.json model = %q, want %q", meta.Model, tc.wantModel)
			}
			if meta.Model != argvModel {
				t.Errorf("run.json model %q != child argv model %q: measurement lie", meta.Model, argvModel)
			}
		})
	}
}

func TestFinalExit(t *testing.T) {
	tests := []struct {
		name        string
		childExit   int
		sawAgentEnd bool
		want        int
	}{
		{"complete run is exit 0", 0, true, 0},
		{"child failure is propagated", 3, true, 3},
		{"child failure without completion is propagated", 3, false, 3},
		{"child exit but truncated stream is exit 1", 0, false, 1},
		{"killed child (signal) is exit 1", -1, true, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := finalExit(tc.childExit, tc.sawAgentEnd); got != tc.want {
				t.Errorf("finalExit(%d, %v) = %d, want %d", tc.childExit, tc.sawAgentEnd, got, tc.want)
			}
		})
	}
}

func TestConfigFromEnv(t *testing.T) {
	base := map[string]string{
		"BENCH_ARTIFACTS":     "/out/r1",
		"BENCH_ARM":           "faust",
		"BENCH_REPO":          "/tmp/base-repo",
		"BENCH_FLOW":          "cold-build-test",
		"BENCH_BUDGET_TOKENS": "1234",
		"BENCH_MODEL":         "m-model",
	}
	tests := []struct {
		name     string
		drop     []string
		override map[string]string
		want     config
		wantErr  string
	}{
		{
			name: "all bench variables set",
			want: config{
				artifactsDir: "/out/r1",
				repo:         "/tmp/base-repo",
				arm:          "faust",
				flow:         "cold-build-test",
				budgetTokens: 1234,
				model:        "m-model",
			},
		},
		{
			name: "flow defaults to cold-build-test",
			drop: []string{"BENCH_FLOW"},
			want: config{
				artifactsDir: "/out/r1",
				repo:         "/tmp/base-repo",
				arm:          "faust",
				flow:         "cold-build-test",
				budgetTokens: 1234,
				model:        "m-model",
			},
		},
		{
			name: "unset budget is 0, meaning uncapped",
			drop: []string{"BENCH_BUDGET_TOKENS"},
			want: config{
				artifactsDir: "/out/r1",
				repo:         "/tmp/base-repo",
				arm:          "faust",
				flow:         "cold-build-test",
				budgetTokens: 0,
				model:        "m-model",
			},
		},
		{
			name: "model defaults to the fixed harness flag value",
			drop: []string{"BENCH_MODEL"},
			want: config{
				artifactsDir: "/out/r1",
				repo:         "/tmp/base-repo",
				arm:          "faust",
				flow:         "cold-build-test",
				budgetTokens: 1234,
				model:        defaultModel,
			},
		},
		{
			name:    "missing artifacts dir is an error",
			drop:    []string{"BENCH_ARTIFACTS"},
			wantErr: "BENCH_ARTIFACTS",
		},
		{
			name:     "unknown arm is an error",
			override: map[string]string{"BENCH_ARM": "baseline"},
			wantErr:  "BENCH_ARM",
		},
		{
			name:    "missing repo is an error",
			drop:    []string{"BENCH_REPO"},
			wantErr: "BENCH_REPO",
		},
		{
			name:     "non-numeric budget is an error",
			override: map[string]string{"BENCH_BUDGET_TOKENS": "many"},
			wantErr:  "BENCH_BUDGET_TOKENS",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{}
			for k, v := range base {
				env[k] = v
			}
			for _, k := range tc.drop {
				delete(env, k)
			}
			for k, v := range tc.override {
				env[k] = v
			}
			got, err := configFromEnv(func(k string) string { return env[k] })
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("configFromEnv: %v", err)
			}
			if got != tc.want {
				t.Errorf("config = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestWriteArtifactsShape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-7")
	cfg := config{
		artifactsDir: dir,
		repo:         "/tmp/whatever",
		arm:          "faust",
		flow:         "cold-build-test",
		budgetTokens: 99,
		model:        "m",
		harness:      "pi 1.8.0",
	}
	st := &runState{
		tokens:      11,
		sawAgentEnd: true,
		commands:    []commandRecord{{"go build ./...", 0}, {"go test ./...", 1}},
		reads:       []string{"README.md"},
		writes:      []string{"greeter/greeter.go"},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeArtifacts(cfg, st, 0, 1234); err != nil {
		t.Fatalf("writeArtifacts: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	// The bench decodes run.json with DisallowUnknownFields and required
	// pointer fields: the exact key set must match the contract, or the
	// run is scored as a malformed tree.
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	wantKeys := map[string]bool{
		"flow": true, "arm": true, "run": true, "agent": true,
		"model": true, "harness": true, "budget_tokens": true,
		"tokens": true, "wall_clock_ms": true, "exit_code": true,
	}
	if len(meta) != len(wantKeys) {
		t.Errorf("run.json keys = %v, want exactly %v", keysOf(meta), wantKeys)
	}
	for k := range meta {
		if !wantKeys[k] {
			t.Errorf("run.json has unexpected key %q", k)
		}
	}
	wantVals := map[string]any{
		"flow": "cold-build-test", "arm": "faust", "run": "run-7",
		"agent": "pi", "model": "m", "harness": "pi 1.8.0",
		"budget_tokens": float64(99), "tokens": float64(11),
		"wall_clock_ms": float64(1234), "exit_code": float64(0),
	}
	for k, want := range wantVals {
		if got, ok := meta[k]; !ok || got != want {
			t.Errorf("run.json [%q] = %v (%T), want %v", k, got, got, want)
		}
	}

	// commands.jsonl: one strictly-decodable two-field object per line.
	inc, err := os.Open(filepath.Join(dir, "commands.jsonl"))
	if err != nil {
		t.Fatalf("read commands.jsonl: %v", err)
	}
	defer inc.Close()
	var got []commandRecord
	sc := json.NewDecoder(inc)
	for {
		var rec struct {
			Cmd  string `json:"cmd"`
			Exit int    `json:"exit"`
		}
		if err := sc.Decode(&rec); err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("commands.jsonl decode: %v", err)
		}
		var verify map[string]any
		if err := json.NewDecoder(strings.NewReader(remarshal(rec))).Decode(&verify); err != nil {
			t.Fatalf("re-decode: %v", err)
		}
		if len(verify) != 2 {
			t.Errorf("commands.jsonl object has key set %v, want exactly cmd and exit", keysOf(verify))
		}
		got = append(got, commandRecord{rec.Cmd, rec.Exit})
	}
	if !commandEqual(got, st.commands) {
		t.Errorf("commands.jsonl = %v, want %v", got, st.commands)
	}

	touched, err := os.ReadFile(filepath.Join(dir, "touched.txt"))
	if err != nil {
		t.Fatalf("read touched.txt: %v", err)
	}
	if want := "greeter/greeter.go\n"; string(touched) != want {
		t.Errorf("touched.txt = %q, want %q", string(touched), want)
	}
	readtxt, err := os.ReadFile(filepath.Join(dir, "read.txt"))
	if err != nil {
		t.Fatalf("read read.txt: %v", err)
	}
	if want := "README.md\n"; string(readtxt) != want {
		t.Errorf("read.txt = %q, want %q", string(readtxt), want)
	}
}

func TestWriteArtifactsEmptyState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-empty")
	cfg := config{artifactsDir: dir, arm: "prose", flow: "cold-build-test"}
	st := &runState{}
	if err := writeArtifacts(cfg, st, 1, 0); err != nil {
		t.Fatalf("writeArtifacts: %v", err)
	}
	for _, name := range []string{"run.json", "commands.jsonl", "touched.txt", "read.txt"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if fi.Size() == 0 && name == "run.json" {
			t.Errorf("run.json is empty")
		}
	}
}

// TestPromptGuard: the task prompt must ask only for the task. It may not
// leak the contract file names, the tool name, or that it is one arm of a
// measured comparison.
func TestPromptGuard(t *testing.T) {
	raw, err := os.ReadFile("prompt.md")
	if err != nil {
		t.Fatalf("read prompt.md: %v", err)
	}
	prompt := strings.ToLower(string(raw))
	if len(strings.TrimSpace(string(raw))) == 0 {
		t.Fatalf("prompt.md is empty")
	}
	for _, forbidden := range []string{"faust", "agents.md", "bench", "arm", "prose"} {
		if strings.Contains(prompt, forbidden) {
			t.Errorf("prompt.md contains forbidden token %q; it must never leak the contract, the bench or the arm to the agent", forbidden)
		}
	}
}

func slicesEqual(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func commandEqual(got, want []commandRecord) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func keysOf(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	return ks
}

func remarshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
