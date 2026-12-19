package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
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
		wantOutputs  []string
		wantReads    []string
		wantWrites   []string
	}{
		{
			name:         "recorded happy stream: one bash exit 0, one read, one write",
			dir:          successFixture,
			wantTokens:   2288,
			wantAgentEnd: true,
			wantCommands: []commandRecord{{Cmd: "echo capture-ok", Exit: 0}},
			wantOutputs:  []string{"capture-ok"},
			wantReads:    []string{"notes.txt"},
			wantWrites:   []string{"scratch.txt"},
		},
		{
			name:         "recorded failing stream: one bash exit 2, no reads, no writes",
			dir:          failingFixture,
			wantTokens:   429,
			wantAgentEnd: true,
			wantCommands: []commandRecord{{Cmd: "false ; then", Exit: 2}},
			wantOutputs:  []string{"/bin/bash: -c: line 0: syntax error near unexpected token `then'\n/bin/bash: -c: line 0: `false ; then'"},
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
					if got[i].Output != tc.wantOutputs[i] {
						t.Errorf("commands[%d].output = %q, want %q", i, got[i].Output, tc.wantOutputs[i])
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
		wantOutput   string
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
			wantCommands: []commandRecord{{Cmd: "go build ./...", Exit: -1}},
		},
		{
			name: "the captured stdout/stderr tail is kept with the command",
			input: evStartBash("jai_faust check") + "\n" +
				`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"content":[{"type":"text","text":"commands.test: still_failing_same_output (exit 1, unchanged output)\n"}],"structuredContent":{"output":"commands.test: still_failing_same_output (exit 1, unchanged output)\n","truncated":false,"exit_code":4}}}` + "\n",
			wantCommands: []commandRecord{{Cmd: "jai_faust check", Exit: 4, Output: "commands.test: still_failing_same_output (exit 1, unchanged output)"}},
			wantOutput:   "commands.test: still_failing_same_output (exit 1, unchanged output)",
		},
		{
			name: "a tool-content-only result has no captured stdout/stderr",
			input: evStartBash("jai_faust check") + "\n" +
				`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"content":[{"type":"text","text":"commands.test: still_failing_same_output (exit 1, unchanged output)"}],"structuredContent":{"exit_code":4}}}` + "\n",
			wantCommands: []commandRecord{{Cmd: "jai_faust check", Exit: 4}},
		},
		{
			name: "a non-string output contributes nothing, no stream error",
			input: evStartBash("jai_faust check") + "\n" +
				`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"structuredContent":{"output":4,"exit_code":4}}}` + "\n",
			wantCommands: []commandRecord{{Cmd: "jai_faust check", Exit: 4}},
		},
		{
			name:         "bash started but never ended falls back to -1",
			input:        evStartBash("make test") + "\n",
			wantCommands: []commandRecord{{Cmd: "make test", Exit: -1}},
		},
		{
			name: "exit_code present but not a number falls back to -1, no panic",
			input: evStartBash("ls") + "\n" +
				`{"type":"tool_execution_end","toolCallId":"c1","toolName":"bash","result":{"structuredContent":{"exit_code":"zero"}}}` + "\n",
			wantCommands: []commandRecord{{Cmd: "ls", Exit: -1}},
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
			if len(st.commands) > 0 && st.commands[0].Output != tc.wantOutput {
				t.Errorf("commands[0].output = %q, want %q", st.commands[0].Output, tc.wantOutput)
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
			cmd := buildChildCmd("/bin/pi", "do the thing", tc.model, nil)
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

// TestBuildChildCmdSkillOptIn pins the exact child argv for the flow-owned
// skill opt-in: --no-skills stays (discovery stays off), one --skill per
// path is added, and an opted-in flow trusts the project identically for
// both arms. A flow without skills keeps the published argv byte for byte.
func TestBuildChildCmdSkillOptIn(t *testing.T) {
	const skill = ".agents/skills/verify-repo-change/SKILL.md"
	base := []string{
		"--print", "--mode", "json",
		"--model", defaultModel,
		"--thinking", "low",
		"--no-session", "--no-extensions", "--no-mcp", "--no-skills",
		"--no-prompt-templates",
	}
	tests := []struct {
		name   string
		skills []string
		want   []string
	}{
		{
			name: "no opt-in keeps the published argv",
			want: append(append([]string{}, base...), "--", "do the thing"),
		},
		{
			name:   "one explicit skill",
			skills: []string{skill},
			want:   append(append([]string{}, base...), "--approve", "--skill", skill, "--", "do the thing"),
		},
		{
			name:   "two paths keep their order",
			skills: []string{"first.md", "second.md"},
			want:   append(append([]string{}, base...), "--approve", "--skill", "first.md", "--skill", "second.md", "--", "do the thing"),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cmd := buildChildCmd("/bin/pi", "do the thing", defaultModel, tc.skills)
			if got := cmd.Args[1:]; !slicesEqual(got, tc.want) {
				t.Errorf("argv = %v,\n want %v", got, tc.want)
			}
			if !contains(cmd.Args[1:], "--no-skills") {
				t.Error("argv lost --no-skills: auto-discovery must stay off")
			}
			count := 0
			for _, a := range cmd.Args[1:] {
				if a == "--skill" {
					count++
				}
			}
			if count != len(tc.skills) {
				t.Errorf("--skill count = %d, want %d", count, len(tc.skills))
			}
			if len(tc.skills) == 0 && contains(cmd.Args[1:], "--approve") {
				t.Error("a published flow must not gain a trust flag")
			}
		})
	}
}

// TestSkillArgvReachesPiIdentically proves the argv at the child boundary,
// not only in the builder: both arms of the opted-in flow must receive the
// exact same --no-skills / --approve / --skill argv, and a flow without the
// opt-in must receive the published argv with no --skill at all.
func TestSkillArgvReachesPiIdentically(t *testing.T) {
	piBin := fakePiScript(t)
	argvLog := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("PI_BIN", piBin)
	t.Setenv("PI_ARGV_LOG", argvLog)
	skills := []string{".agents/skills/verify-repo-change/SKILL.md"}
	wantWith := []string{
		"--print", "--mode", "json",
		"--model", defaultModel,
		"--thinking", "low",
		"--no-session", "--no-extensions", "--no-mcp", "--no-skills",
		"--no-prompt-templates", "--approve",
		"--skill", skills[0],
		"--", "do the thing",
	}
	wantWithout := []string{
		"--print", "--mode", "json",
		"--model", defaultModel,
		"--thinking", "low",
		"--no-session", "--no-extensions", "--no-mcp", "--no-skills",
		"--no-prompt-templates",
		"--", "do the thing",
	}
	cases := []struct {
		name     string
		arm      string
		skills   string
		wantArgv []string
	}{
		{name: "jai_faust opted in", arm: "jai_faust", skills: `["` + skills[0] + `"]`, wantArgv: wantWith},
		{name: "prose opted in", arm: "prose", skills: `["` + skills[0] + `"]`, wantArgv: wantWith},
		{name: "published flow without opt-in", arm: "jai_faust", wantArgv: wantWithout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.Remove(argvLog); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			env := map[string]string{
				"BENCH_ARTIFACTS": filepath.Join(t.TempDir(), "run-x"),
				"BENCH_ARM":       tc.arm,
				"BENCH_REPO":      t.TempDir(),
				"BENCH_SKILLS":    tc.skills,
				"PI_BIN":          piBin,
			}
			cfg, err := prepare(func(k string) string { return env[k] })
			if err != nil {
				t.Fatalf("prepare: %v", err)
			}
			if code := execute(cfg, "do the thing"); code != 0 {
				t.Fatalf("execute exit code = %d, want 0", code)
			}
			got := argvFromLog(t, argvLog)
			t.Logf("arm=%s child argv=%q", tc.arm, got)
			if !slicesEqual(got, tc.wantArgv) {
				t.Errorf("child argv = %v,\n want %v", got, tc.wantArgv)
			}
		})
	}
}

// argvFromLog reads one argument per line from the fake pi's argv log.
func argvFromLog(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read argv log: %v", err)
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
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
				"BENCH_ARM":           "jai_faust",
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

// TestParseProbeFlags pins the wrapper's probe flags: --service-port and
// --service-url are each repeatable, and anything invalid is an error
// naming the value.
func TestParseProbeFlags(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantP   []int
		wantU   []string
		wantErr string
	}{
		{name: "no flags means no probes", args: nil},
		{name: "one port", args: []string{"--service-port", "18321"}, wantP: []int{18321}},
		{name: "ports repeatable", args: []string{"--service-port", "18321", "--service-port", "8080"}, wantP: []int{18321, 8080}},
		{name: "one url", args: []string{"--service-url", "http://127.0.0.1:18321/health"}, wantU: []string{"http://127.0.0.1:18321/health"}},
		{name: "urls repeatable", args: []string{"--service-url", "http://a/", "--service-url", "http://b/"}, wantU: []string{"http://a/", "http://b/"}},
		{name: "ports and urls together", args: []string{"--service-port", "18321", "--service-url", "http://127.0.0.1:18321/health"}, wantP: []int{18321}, wantU: []string{"http://127.0.0.1:18321/health"}},
		{name: "zero is not a port", args: []string{"--service-port", "0"}, wantErr: "--service-port"},
		{name: "above the range is not a port", args: []string{"--service-port", "70000"}, wantErr: "--service-port"},
		{name: "non-numeric is an error", args: []string{"--service-port", "abc"}, wantErr: "--service-port"},
		{name: "empty url is an error", args: []string{"--service-url", ""}, wantErr: "--service-url"},
		{name: "unknown flag is an error", args: []string{"--wat"}, wantErr: "wat"},
		{name: "positional argument is an error", args: []string{"extra"}, wantErr: "extra"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			ports, urls, err := parseProbeFlags(tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseProbeFlags(%v): %v", tc.args, err)
			}
			if !slicesEqual(intsToStrings(ports), intsToStrings(tc.wantP)) {
				t.Errorf("ports = %v, want %v", ports, tc.wantP)
			}
			if !slicesEqual(urls, tc.wantU) {
				t.Errorf("urls = %v, want %v", urls, tc.wantU)
			}
		})
	}
}

func intsToStrings(in []int) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, strconv.Itoa(v))
	}
	return out
}

// freePort asks the OS for an ephemeral port and releases it, so tests
// never bind a fixed port (18321 belongs to the sibling fixture work).
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

// pidAlive reports whether pid exists (signal-0 probe).
func pidAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

// waitPidGone polls until the pid is gone (a killed process can linger as
// a zombie until its reparented reaper gets to it) or the deadline hits.
func waitPidGone(pid int) bool {
	deadline := time.Now().Add(2 * time.Second)
	for {
		if !pidAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestServiceProbeRecordedBeforeCleanup is the measure-then-clean test:
// a fake agent child leaves a real listener behind on an ephemeral port;
// the wrapper must record listening:true for it in run.json (the probe
// runs after the child exits but BEFORE the group kill), and afterwards
// the port must be free because the cleanup killed the listener's group.
func TestServiceProbeRecordedBeforeCleanup(t *testing.T) {
	ncPath, err := exec.LookPath("nc")
	if err != nil {
		t.Skip("nc not available: cannot hold a port in the fake child")
	}
	_ = ncPath
	port := freePort(t)
	pidFile := filepath.Join(t.TempDir(), "listener.pid")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "9.9.9"
  exit 0
fi
nc -lk "$SERVICE_TEST_PORT" >/dev/null 2>&1 &
echo $! > "$SERVICE_TEST_PIDFILE"
i=0
while [ $i -lt 100 ]; do
  if nc -z 127.0.0.1 "$SERVICE_TEST_PORT" 2>/dev/null; then break; fi
  i=$((i+1))
  sleep 0.05
done
echo '{"type":"message_end","message":{"role":"assistant","usage":{"input":5,"output":2}}}'
echo '{"type":"agent_end"}'
`
	piBin := filepath.Join(t.TempDir(), "fake-pi")
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVICE_TEST_PORT", strconv.Itoa(port))
	t.Setenv("SERVICE_TEST_PIDFILE", pidFile)
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          piBin,
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	cfg.servicePorts = []int{port}
	if code := execute(cfg, "do the thing"); code != 0 {
		t.Fatalf("execute exit code = %d, want 0", code)
	}
	// The probe recorded the leak while it was a leak: listening true.
	raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ExitCode     int `json:"exit_code"`
		ServiceProbe []struct {
			Port      int  `json:"port"`
			Listening bool `json:"listening"`
		} `json:"service_probe"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if meta.ExitCode != 0 {
		t.Errorf("run.json exit_code = %d, want 0", meta.ExitCode)
	}
	if len(meta.ServiceProbe) != 1 || meta.ServiceProbe[0].Port != port || !meta.ServiceProbe[0].Listening {
		t.Fatalf("run.json service_probe = %+v, want [{port:%d listening:true}] (the probe must run before the cleanup)", meta.ServiceProbe, port)
	}
	// Cleanup second: the listener's process group is gone, so the port is
	// free after the run.
	rawPID, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read listener pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if err != nil || pid == 0 {
		t.Fatalf("listener pid file holds %q (%v)", string(rawPID), err)
	}
	if !waitPidGone(pid) {
		t.Errorf("listener pid %d survived the run: the process-group cleanup did not kill it", pid)
	}
	conn, dialErr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if dialErr == nil {
		conn.Close()
		t.Errorf("port %d is still listening after the run: the cleanup did not free it", port)
	}
}

// TestCleanupKillsBackgroundChildren pins the group kill without nc: a
// fake agent child leaves a background process behind; after the run it
// must be gone, and the recorded exit code must be the child's own.
func TestCleanupKillsBackgroundChildren(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	script := `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "9.9.9"
  exit 0
fi
sleep 60 >/dev/null 2>&1 &
echo $! > "$SERVICE_TEST_PIDFILE"
echo '{"type":"agent_end"}'
`
	piBin := filepath.Join(t.TempDir(), "fake-pi")
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVICE_TEST_PIDFILE", pidFile)
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "prose",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          piBin,
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if code := execute(cfg, "do the thing"); code != 0 {
		t.Fatalf("execute exit code = %d, want 0", code)
	}
	rawPID, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read child pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(rawPID)))
	if err != nil || pid == 0 {
		t.Fatalf("child pid file holds %q (%v)", string(rawPID), err)
	}
	if !waitPidGone(pid) {
		t.Errorf("background child pid %d survived the run: the process-group cleanup did not kill it", pid)
	}
}

// TestKillDoesNotChangeRecordedExit pins that the cleanup can never move
// a recorded exit code: the child's own exit is waited on and recorded
// BEFORE the group kill runs.
func TestKillDoesNotChangeRecordedExit(t *testing.T) {
	script := "#!/bin/sh\nexit 3\n"
	piBin := filepath.Join(t.TempDir(), "fake-pi")
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          piBin,
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	cfg.servicePorts = []int{freePort(t)}
	if code := execute(cfg, "do the thing"); code != 3 {
		t.Fatalf("execute exit code = %d, want 3 (the child's own)", code)
	}
	raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ExitCode int `json:"exit_code"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if meta.ExitCode != 3 {
		t.Errorf("run.json exit_code = %d, want 3: the cleanup changed a recorded exit code", meta.ExitCode)
	}
}

// TestWriteArtifactsWithProbe pins the run.json shape when the wrapper
// was given probe targets: the optional service_probe member carries the
// {port, listening} pairs and the optional service_http_probe member
// carries the {url, http_status, error} records the bench scorer reads.
func TestWriteArtifactsWithProbe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-p")
	cfg := config{artifactsDir: dir, repo: "/tmp/whatever", arm: "jai_faust", flow: "services-up-status"}
	st := &runState{sawAgentEnd: true}
	probe := []serviceProbeOut{{Port: 18321, Listening: true}}
	httpProbe := []serviceHTTPProbeOut{{URL: "http://127.0.0.1:18321/health", HTTPStatus: 200}}
	samples := []serviceHTTPSampleOut{{URL: "http://127.0.0.1:18321/health", EverExpected: true, FirstExpectedMS: 400, Samples: 3, LastStatus: 200}}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeArtifacts(cfg, st, 0, 0, 10, "", probe, httpProbe, samples); err != nil {
		t.Fatalf("writeArtifacts: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ServiceProbe []struct {
			Port      int  `json:"port"`
			Listening bool `json:"listening"`
		} `json:"service_probe"`
		ServiceHTTPProbe []struct {
			URL        string `json:"url"`
			HTTPStatus int    `json:"http_status"`
			Error      string `json:"error"`
		} `json:"service_http_probe"`
		ServiceHTTPSample []struct {
			URL             string `json:"url"`
			EverExpected    bool   `json:"ever_expected"`
			FirstExpectedMS int64  `json:"first_expected_ms"`
			Samples         int    `json:"samples"`
			LastStatus      int    `json:"last_status"`
			Error           string `json:"error"`
		} `json:"service_http_sample"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if len(meta.ServiceProbe) != 1 || meta.ServiceProbe[0].Port != 18321 || !meta.ServiceProbe[0].Listening {
		t.Errorf("run.json service_probe = %+v, want [{port:18321 listening:true}]", meta.ServiceProbe)
	}
	if len(meta.ServiceHTTPProbe) != 1 || meta.ServiceHTTPProbe[0].URL != "http://127.0.0.1:18321/health" || meta.ServiceHTTPProbe[0].HTTPStatus != 200 {
		t.Errorf("run.json service_http_probe = %+v, want [{url:http://127.0.0.1:18321/health http_status:200}]", meta.ServiceHTTPProbe)
	}
	if len(meta.ServiceHTTPSample) != 1 || meta.ServiceHTTPSample[0].URL != "http://127.0.0.1:18321/health" || !meta.ServiceHTTPSample[0].EverExpected || meta.ServiceHTTPSample[0].FirstExpectedMS != 400 || meta.ServiceHTTPSample[0].Samples != 3 || meta.ServiceHTTPSample[0].LastStatus != 200 {
		t.Errorf("run.json service_http_sample = %+v, want [{url:... ever_expected:true first_expected_ms:400 samples:3 last_status:200}]", meta.ServiceHTTPSample)
	}
}

// TestServiceURLProbeRecorded is the URL half of measure-then-clean: the
// post-run probe fetches each configured URL and records the HTTP status
// it got (0 plus the transport error when there is none). The server is
// in the test process, so it survives the wrapper's group kill; the dead
// URL is a closed ephemeral port (never 18321).
func TestServiceURLProbeRecorded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	dead := "http://127.0.0.1:" + strconv.Itoa(freePort(t)) + "/health"
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          fakeVersionOnlyPi(t),
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	cfg.serviceURLs = []string{srv.URL + "/health", dead}
	if code := execute(cfg, "do the thing"); code != 0 {
		t.Fatalf("execute exit code = %d, want 0", code)
	}
	raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ServiceHTTPProbe []struct {
			URL        string `json:"url"`
			HTTPStatus int    `json:"http_status"`
			Error      string `json:"error"`
		} `json:"service_http_probe"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if len(meta.ServiceHTTPProbe) != 2 {
		t.Fatalf("service_http_probe = %+v, want 2 records", meta.ServiceHTTPProbe)
	}
	if meta.ServiceHTTPProbe[0].URL != srv.URL+"/health" || meta.ServiceHTTPProbe[0].HTTPStatus != 200 || meta.ServiceHTTPProbe[0].Error != "" {
		t.Errorf("live record = %+v, want {url:%s/health http_status:200 error:\"\"}", meta.ServiceHTTPProbe[0], srv.URL)
	}
	if meta.ServiceHTTPProbe[1].URL != dead || meta.ServiceHTTPProbe[1].HTTPStatus != 0 || meta.ServiceHTTPProbe[1].Error == "" {
		t.Errorf("dead record = %+v, want {url:%s http_status:0 error:<non-empty>}", meta.ServiceHTTPProbe[1], dead)
	}
}

// fakeVersionOnlyPi is a fake agent CLI that only answers --version and
// emits a minimal complete stream: enough for execute() without holding
// anything open.
func fakeVersionOnlyPi(t *testing.T) string {
	t.Helper()
	piBin := filepath.Join(t.TempDir(), "fake-pi")
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  echo \"9.9.9\"\n  exit 0\nfi\necho '{\"type\":\"agent_end\"}'\n"
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return piBin
}

// TestSamplerRecordsDuringRun is the defect-case test: a fake agent that
// serves the declared URL for ~600 ms and then exits (as the task's "stop
// what you started" instruction demands) must still record ever_expected:
// the sampler runs WHILE the agent runs, so a service that was healthy
// and then correctly shut down is credited. Before the sampler existed,
// the single post-exit fetch recorded connection refused and this run
// failed service_ready.
func TestSamplerRecordsDuringRun(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  echo \"9.9.9\"\n  exit 0\nfi\nsleep 0.6 >/dev/null 2>&1\necho '{\"type\":\"agent_end\"}'\n"
	piBin := filepath.Join(t.TempDir(), "fake-pi")
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          piBin,
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	cfg.serviceURLs = []string{srv.URL + "/health"}
	cfg.serviceExpectStatus = []int{200}
	if code := execute(cfg, "do the thing"); code != 0 {
		t.Fatalf("execute exit code = %d, want 0", code)
	}
	raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ServiceHTTPSample []struct {
			URL             string `json:"url"`
			EverExpected    bool   `json:"ever_expected"`
			FirstExpectedMS int64  `json:"first_expected_ms"`
			Samples         int    `json:"samples"`
			LastStatus      int    `json:"last_status"`
		} `json:"service_http_sample"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if len(meta.ServiceHTTPSample) != 1 {
		t.Fatalf("service_http_sample = %+v, want 1 record", meta.ServiceHTTPSample)
	}
	s := meta.ServiceHTTPSample[0]
	if s.URL != srv.URL+"/health" || !s.EverExpected || s.Samples < 1 || s.FirstExpectedMS < 0 || s.FirstExpectedMS > 1000 || s.LastStatus != 200 {
		t.Errorf("service_http_sample = %+v, want {url:%s/health ever_expected:true samples>=1 first_expected_ms in [0,1000] last_status:200}", s, srv.URL)
	}
}

// TestSamplerNeverServed: a URL that never serves records ever_expected
// false with the transport error kept — the fact is recorded, never
// defaulted to a pass.
func TestSamplerNeverServed(t *testing.T) {
	dead := "http://127.0.0.1:" + strconv.Itoa(freePort(t)) + "/health"
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          fakeVersionOnlyPi(t),
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	cfg.serviceURLs = []string{dead}
	cfg.serviceExpectStatus = []int{200}
	if code := execute(cfg, "do the thing"); code != 0 {
		t.Fatalf("execute exit code = %d, want 0", code)
	}
	raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ServiceHTTPSample []struct {
			URL          string `json:"url"`
			EverExpected bool   `json:"ever_expected"`
			Samples      int    `json:"samples"`
			LastStatus   int    `json:"last_status"`
			Error        string `json:"error"`
		} `json:"service_http_sample"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if len(meta.ServiceHTTPSample) != 1 {
		t.Fatalf("service_http_sample = %+v, want 1 record", meta.ServiceHTTPSample)
	}
	s := meta.ServiceHTTPSample[0]
	if s.EverExpected || s.Samples < 1 || s.LastStatus != 0 || s.Error == "" {
		t.Errorf("service_http_sample = %+v, want {ever_expected:false samples>=1 last_status:0 error:<non-empty>}", s)
	}
}

// TestSamplerWrongStatus: a URL serving 500 the whole time never sees an
// expected status: ever_expected false, last_status 500, no error.
func TestSamplerWrongStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	arts := filepath.Join(t.TempDir(), "run-x")
	env := map[string]string{
		"BENCH_ARTIFACTS": arts,
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		"PI_BIN":          fakeVersionOnlyPi(t),
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	cfg.serviceURLs = []string{srv.URL + "/health"}
	cfg.serviceExpectStatus = []int{200}
	if code := execute(cfg, "do the thing"); code != 0 {
		t.Fatalf("execute exit code = %d, want 0", code)
	}
	raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var meta struct {
		ServiceHTTPSample []struct {
			EverExpected bool   `json:"ever_expected"`
			LastStatus   int    `json:"last_status"`
			Error        string `json:"error"`
		} `json:"service_http_sample"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	if len(meta.ServiceHTTPSample) != 1 {
		t.Fatalf("service_http_sample = %+v, want 1 record", meta.ServiceHTTPSample)
	}
	s := meta.ServiceHTTPSample[0]
	if s.EverExpected || s.LastStatus != 500 || s.Error != "" {
		t.Errorf("service_http_sample = %+v, want {ever_expected:false last_status:500 error:\"\"}", s)
	}
}

// TestSamplerStopsAndJoins proves the sampler goroutines are joined
// before the cleanup: after Stop returns, the goroutines are gone (the
// done channel closes in the goroutine's defer), and the process's
// goroutine count returns to its baseline. Run under -race for the real
// guarantee.
func TestSamplerStopsAndJoins(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	baseline := runtime.NumGoroutine()
	var samplers []*urlSampler
	for i := 0; i < 5; i++ {
		samplers = append(samplers, startURLSampler(srv.URL+"/health", []int{200}))
	}
	for _, s := range samplers {
		s.Stop()
	}
	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if runtime.NumGoroutine() > baseline {
		t.Errorf("sampler goroutines leaked: NumGoroutine = %d, baseline %d", runtime.NumGoroutine(), baseline)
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
		"BENCH_ARM":           "jai_faust",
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
				arm:          "jai_faust",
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
				arm:          "jai_faust",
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
				arm:          "jai_faust",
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
				arm:          "jai_faust",
				flow:         "cold-build-test",
				budgetTokens: 1234,
				model:        defaultModel,
			},
		},
		{
			name:     "flow skill paths reach config verbatim",
			override: map[string]string{"BENCH_SKILLS": `[".agents/skills/verify-repo-change/SKILL.md","second.md"]`},
			want: config{
				artifactsDir: "/out/r1",
				repo:         "/tmp/base-repo",
				arm:          "jai_faust",
				flow:         "cold-build-test",
				budgetTokens: 1234,
				model:        "m-model",
				skills:       []string{".agents/skills/verify-repo-change/SKILL.md", "second.md"},
			},
		},
		{
			name:     "malformed skill paths are an error",
			override: map[string]string{"BENCH_SKILLS": `{`},
			wantErr:  "BENCH_SKILLS",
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
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("config = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestResolvePiBin pins the S6.1 resolution order of the agent CLI:
// PI_BIN wins over everything WHEN IT EXISTS — a stale PI_BIN fails the
// resolution with the same clear message instead of reaching a bare
// fork/exec error (R2-PIBIN-GUARANTEE); with PI_BIN unset the pi on PATH
// is resolved (exec.LookPath); the pinned absolute path is a fallback used
// only when it actually exists; and when nothing resolves the error names
// PI_BIN and PATH instead of forking a missing binary and losing the run.
func TestResolvePiBin(t *testing.T) {
	piDir := t.TempDir()
	piOnPath := filepath.Join(piDir, "pi")
	if err := os.WriteFile(piOnPath, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	customPi := filepath.Join(dir, "custom-pi")
	if err := os.WriteFile(customPi, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	stalePiBin := filepath.Join(dir, "stale-pi")
	emptyDir := t.TempDir()
	fallbackDir := t.TempDir()
	existingFallback := filepath.Join(fallbackDir, "pinned-pi")
	if err := os.WriteFile(existingFallback, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	missingFallback := filepath.Join(fallbackDir, "no-such-pi")

	tests := []struct {
		name            string
		pathDir         string
		piBin           string // PI_BIN value; "" means unset
		fallback        string
		want            string
		wantErrContains []string
	}{
		{
			name:     "PI_BIN wins over the pi on PATH and over the pinned fallback when it exists",
			pathDir:  piDir,
			piBin:    customPi,
			fallback: existingFallback,
			want:     customPi,
		},
		{
			name:            "a stale PI_BIN fails the resolution instead of reaching the pi on PATH or a bare fork/exec error",
			pathDir:         piDir,
			piBin:           stalePiBin,
			fallback:        existingFallback,
			wantErrContains: []string{"PI_BIN", "PATH"},
		},
		{
			// R3-001: a bare PI_BIN name is resolved through PATH, exactly as
			// exec.Command did before the existence check existed.
			name:     "a bare PI_BIN name resolves through PATH",
			pathDir:  piDir,
			piBin:    "pi",
			fallback: missingFallback,
			want:     piOnPath,
		},
		{
			name:            "a bare PI_BIN not on PATH fails naming PI_BIN and PATH",
			pathDir:         emptyDir,
			piBin:           "no-such-tool",
			fallback:        existingFallback,
			wantErrContains: []string{"PI_BIN", "PATH"},
		},
		{
			name:     "PI_BIN unset resolves the pi on PATH",
			pathDir:  piDir,
			fallback: missingFallback,
			want:     piOnPath,
		},
		{
			name:     "the pinned fallback is used only when PATH has no pi and it exists",
			pathDir:  emptyDir,
			fallback: existingFallback,
			want:     existingFallback,
		},
		{
			name:            "nothing resolves: the error names PI_BIN and PATH",
			pathDir:         emptyDir,
			fallback:        missingFallback,
			wantErrContains: []string{"PI_BIN", "PATH"},
		},
	}
	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", tc.pathDir)
			env := map[string]string{}
			if tc.piBin != "" {
				env["PI_BIN"] = tc.piBin
			}
			got, err := resolvePiBin(func(k string) string { return env[k] }, tc.fallback)
			if len(tc.wantErrContains) > 0 {
				if err == nil {
					t.Fatalf("resolvePiBin: got nil error, want error containing %v", tc.wantErrContains)
				}
				for _, want := range tc.wantErrContains {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want it to name %q", err.Error(), want)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("resolvePiBin: %v", err)
			}
			if got != tc.want {
				t.Errorf("resolvePiBin = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestPrepareResolvesPiFromPath is the S6.1 behavior test: with PI_BIN
// unset, the wrapper must resolve the pi on PATH (exec.LookPath) instead
// of forking a hard-coded absolute path that may no longer exist. The
// harness identity is then derived from that resolved binary.
func TestPrepareResolvesPiFromPath(t *testing.T) {
	dir := t.TempDir()
	piBin := filepath.Join(dir, "pi")
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  echo \"9.9.9\"\n  exit 0\nfi\necho '{\"type\":\"agent_end\"}'\n"
	if err := os.WriteFile(piBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	env := map[string]string{
		"BENCH_ARTIFACTS": filepath.Join(t.TempDir(), "run-x"),
		"BENCH_ARM":       "jai_faust",
		"BENCH_REPO":      t.TempDir(),
		// PI_BIN deliberately unset: the resolution under test is PATH.
	}
	cfg, err := prepare(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if cfg.piBin != piBin {
		t.Errorf("cfg.piBin = %q, want the pi on PATH %q (PI_BIN unset)", cfg.piBin, piBin)
	}
	if cfg.harness != "pi 9.9.9" {
		t.Errorf("harness = %q, want %q derived from the resolved pi", cfg.harness, "pi 9.9.9")
	}
}

func TestWriteArtifactsShape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-7")
	cfg := config{
		artifactsDir: dir,
		repo:         "/tmp/whatever",
		arm:          "jai_faust",
		flow:         "cold-build-test",
		budgetTokens: 99,
		model:        "m",
		harness:      "pi 1.8.0",
	}
	st := &runState{
		tokens:      11,
		sawAgentEnd: true,
		commands:    []commandRecord{{Cmd: "go build ./...", Exit: 0}, {Cmd: "go test ./...", Exit: 1}},
		reads:       []string{"README.md"},
		writes:      []string{"greeter/greeter.go"},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeArtifacts(cfg, st, 0, 0, 1234, "", nil, nil, nil); err != nil {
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
		// The run's own verdict: a run that recorded nothing must not read as
		// a clean run (error is omitted when the run completed, which this
		// fixture did).
		"wrapper_exit": true, "stream": true,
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
		"flow": "cold-build-test", "arm": "jai_faust", "run": "run-7",
		"agent": "pi", "model": "m", "harness": "pi 1.8.0",
		"budget_tokens": float64(99), "tokens": float64(11),
		"wall_clock_ms": float64(1234), "exit_code": float64(0),
		"wrapper_exit": float64(0),
	}
	for _, k := range []string{"error"} {
		if _, ok := meta[k]; ok {
			t.Errorf("run.json carries %q for a completed run", k)
		}
	}
	stream, ok := meta["stream"].(map[string]any)
	if !ok {
		t.Fatalf("run.json stream = %v, want an object", meta["stream"])
	}
	// The hand-built state reached agent_end but counted no event: the summary
	// reports exactly that, it does not infer events from the state.
	if stream["events"] != float64(0) || stream["bytes"] != float64(0) || stream["complete"] != true {
		t.Errorf("run.json stream = %v, want events=0 bytes=0 complete=true for this state", stream)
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
		got = append(got, commandRecord{Cmd: rec.Cmd, Exit: rec.Exit})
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

// TestCommandOutputTailBounded pins the ≤400-byte cap: the tail keeps the
// diagnostic ending (where jai_faust writes its verdict), starts at a rune
// boundary, and leaves a short output untouched.
func TestCommandOutputTailBounded(t *testing.T) {
	const verdict = "commands.test: still_failing_same_output (exit 1, unchanged output)"
	got := boundedCommandOutput(strings.Repeat("x", 1000) + verdict)
	if len(got) != commandOutputLimit {
		t.Errorf("bounded tail = %d bytes, want %d", len(got), commandOutputLimit)
	}
	if !strings.HasPrefix(got, "...") || !strings.HasSuffix(got, verdict) {
		t.Errorf("bounded tail = %q, want a truncated prefix and the verdict at the end", got)
	}
	multibyte := boundedCommandOutput(strings.Repeat("é", 300) + verdict)
	if len(multibyte) > commandOutputLimit || !strings.HasSuffix(multibyte, verdict) {
		t.Errorf("multibyte tail = %q, want a bounded tail ending in the verdict", multibyte)
	}
	if got := boundedCommandOutput("  short output\n"); got != "short output" {
		t.Errorf("short output = %q, want %q", got, "short output")
	}
}

// TestWriteArtifactsCommandOutput pins the additive commands.jsonl contract:
// a captured output is written as an optional member, and a command with no
// captured output keeps the old two-key line so old trees decode unchanged.
// The run.json stream summary stays {events,bytes,complete}.
func TestWriteArtifactsCommandOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-output")
	cfg := config{artifactsDir: dir, repo: "/tmp/whatever", arm: "jai_faust", flow: "stale-suite-attribution"}
	const verdict = "commands.test: still_failing_same_output (exit 1, unchanged output)"
	st := &runState{sawAgentEnd: true, commands: []commandRecord{
		{Cmd: "jai_faust check", Exit: 4, Output: verdict},
		{Cmd: "echo ok", Exit: 0},
	}}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeArtifacts(cfg, st, 0, 0, 1, "", nil, nil, nil); err != nil {
		t.Fatalf("writeArtifacts: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "commands.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("commands.jsonl = %q, want two lines", string(raw))
	}
	var withOutput, withoutOutput map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &withOutput); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &withoutOutput); err != nil {
		t.Fatal(err)
	}
	if withOutput["output"] != verdict {
		t.Errorf("commands.jsonl output = %v, want %q", withOutput["output"], verdict)
	}
	if len(withOutput) != 3 {
		t.Errorf("commands.jsonl first line keys = %v, want cmd, exit and output", keysOf(withOutput))
	}
	if _, ok := withoutOutput["output"]; ok {
		t.Errorf("commands.jsonl second line carries output %v, want the old two-key shape", withoutOutput["output"])
	}
	if len(withoutOutput) != 2 {
		t.Errorf("commands.jsonl second line keys = %v, want exactly cmd and exit", keysOf(withoutOutput))
	}
}

func TestWriteArtifactsEmptyState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run-empty")
	cfg := config{artifactsDir: dir, arm: "prose", flow: "cold-build-test"}
	st := &runState{}
	if err := writeArtifacts(cfg, st, 1, 1, 0, "", nil, nil, nil); err != nil {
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
	for _, forbidden := range []string{"jai_faust", "agents.md", "bench", "arm", "prose"} {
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
