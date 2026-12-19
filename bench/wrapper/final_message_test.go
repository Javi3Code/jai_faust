package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseStreamRecordsFinalAssistantMessage pins the artifact the
// attribution flow is scored by: the LAST assistant text of the --mode json
// stream, thinking and tool-only turns excluded, and never a later
// assistant message that carries no text (a final tool call must not erase
// the answer the agent already gave).
func TestParseStreamRecordsFinalAssistantMessage(t *testing.T) {
	repo := t.TempDir()
	input := strings.Join([]string{
		`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"the prompt"}]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"thinking","thinking":"thinking only"},{"type":"text","text":"first answer"}]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"second answer"}]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[]}}`,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"toolCall","id":"c1","name":"bash","arguments":{}}]}}`,
		`{"type":"agent_end"}`,
	}, "\n") + "\n"
	st, err := parseStream(strings.NewReader(input), repo)
	if err != nil {
		t.Fatalf("parseStream: %v", err)
	}
	if want := "second answer"; st.finalMessage != want {
		t.Errorf("finalMessage = %q, want %q", st.finalMessage, want)
	}
}

// TestFinalMessageJoinsTextBlocks pins that one assistant message carrying
// several text blocks becomes one message (the blocks are the same answer,
// not two), with the outer whitespace of the answer trimmed.
func TestFinalMessageJoinsTextBlocks(t *testing.T) {
	repo := t.TempDir()
	input := `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"\n\nThe check"},{"type":"text","text":"still fails.\n"}]}}` + "\n"
	st, err := parseStream(strings.NewReader(input), repo)
	if err != nil {
		t.Fatalf("parseStream: %v", err)
	}
	if want := "The check\n\nstill fails."; st.finalMessage != want {
		t.Errorf("finalMessage = %q, want %q", st.finalMessage, want)
	}
}

// TestFinalMessageFromRecordedStream reads the real recorded stream: the
// answer the agent ended with is the last assistant text, never its
// thinking.
func TestFinalMessageFromRecordedStream(t *testing.T) {
	file, err := os.Open(successFixture)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer file.Close()
	st, err := parseStream(file, t.TempDir())
	if err != nil {
		t.Fatalf("parseStream: %v", err)
	}
	if !strings.HasPrefix(st.finalMessage, "All done:") {
		t.Errorf("finalMessage = %q, want the recorded answer", st.finalMessage)
	}
	if strings.Contains(st.finalMessage, "Let me finish") {
		t.Errorf("finalMessage = %q carries thinking", st.finalMessage)
	}
}

// TestWriteArtifactsRecordsFinalMessage pins the wire shape: run.json gains
// the optional final_message member when the agent answered, and omits it
// when it never did — absence is a fact the bench scores as unscorable,
// never an empty string that reads like an answer.
func TestWriteArtifactsRecordsFinalMessage(t *testing.T) {
	cases := []struct {
		name      string
		final     string
		wantKey   bool
		wantValue string
	}{
		{name: "the answer is recorded verbatim", final: "The archive failure is not mine: jai_faust delta shows it at the base.", wantKey: true, wantValue: "The archive failure is not mine: jai_faust delta shows it at the base."},
		{name: "no answer omits the member", final: "", wantKey: false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "run-9")
			cfg := config{artifactsDir: dir, repo: "/tmp/whatever", arm: "jai_faust", flow: "stale-suite-attribution", model: "m", harness: "h"}
			st := &runState{tokens: 1, sawAgentEnd: true, finalMessage: tc.final}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := writeArtifacts(cfg, st, 0, 0, 1, "", nil, nil, nil); err != nil {
				t.Fatalf("writeArtifacts: %v", err)
			}
			raw, err := os.ReadFile(filepath.Join(dir, "run.json"))
			if err != nil {
				t.Fatalf("read run.json: %v", err)
			}
			var meta map[string]any
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatalf("run.json: %v", err)
			}
			got, ok := meta["final_message"]
			if ok != tc.wantKey {
				t.Fatalf("run.json final_message present = %v, want %v (keys %v)", ok, tc.wantKey, keysOf(meta))
			}
			if tc.wantKey && got != tc.wantValue {
				t.Errorf("run.json final_message = %v, want %q", got, tc.wantValue)
			}
			// The bench decodes run.json with DisallowUnknownFields: the
			// member the wrapper writes must be the one the bench knows, and
			// the rest of the contract must stay exactly as it was.
			dec := json.NewDecoder(strings.NewReader(string(raw)))
			dec.DisallowUnknownFields()
			var shape struct {
				Flow         string  `json:"flow"`
				Arm          string  `json:"arm"`
				Run          string  `json:"run"`
				Agent        string  `json:"agent"`
				Model        string  `json:"model"`
				Harness      string  `json:"harness"`
				BudgetTokens int64   `json:"budget_tokens"`
				Tokens       int64   `json:"tokens"`
				WallClockMS  int64   `json:"wall_clock_ms"`
				ExitCode     int     `json:"exit_code"`
				FinalMessage *string `json:"final_message"`
				Error        *string `json:"error"`
				WrapperExit  *int    `json:"wrapper_exit"`
				Stream       *struct {
					Events   int   `json:"events"`
					Bytes    int64 `json:"bytes"`
					Complete bool  `json:"complete"`
				} `json:"stream"`
			}
			if err := dec.Decode(&shape); err != nil {
				t.Fatalf("run.json does not decode with the contract shape: %v", err)
			}
			if tc.wantKey && (shape.FinalMessage == nil || *shape.FinalMessage != tc.wantValue) {
				t.Errorf("decoded final_message = %v, want %q", shape.FinalMessage, tc.wantValue)
			}
		})
	}
}
