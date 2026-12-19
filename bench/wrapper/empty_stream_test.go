package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestEmptyStreamIsAFailedRun is the defect test of the first real batch: five
// runs recorded four empty files, tokens 0 and exit_code 0, and the tree read
// like a clean run. A child that exits 0 without writing a single stream event
// did not run, and run.json must say so — with the child's stderr tail, because
// that is where a model-server or provider failure writes its reason.
func TestEmptyStreamIsAFailedRun(t *testing.T) {
	cases := []struct {
		name       string
		script     string
		wantError  string
		wantEvents int
		wantCompl  bool
	}{
		{
			name: "a child that writes nothing but complains on stderr",
			script: `#!/bin/sh
if [ "$1" = "--version" ]; then echo "9.9.9"; exit 0; fi
echo "Error: model server is not reachable" >&2
exit 0
`,
			wantError:  "produced no stream event",
			wantEvents: 0,
			wantCompl:  false,
		},
		{
			name: "a stream that never reaches agent_end",
			script: `#!/bin/sh
if [ "$1" = "--version" ]; then echo "9.9.9"; exit 0; fi
echo '{"type":"session"}'
exit 0
`,
			wantError:  "without agent_end",
			wantEvents: 1,
			wantCompl:  false,
		},
		{
			name: "a complete stream records no error",
			script: `#!/bin/sh
if [ "$1" = "--version" ]; then echo "9.9.9"; exit 0; fi
echo '{"type":"session"}'
echo '{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}'
echo '{"type":"agent_end"}'
exit 0
`,
			wantEvents: 3,
			wantCompl:  true,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			piBin := filepath.Join(dir, "fake-pi")
			if err := os.WriteFile(piBin, []byte(tc.script), 0o755); err != nil {
				t.Fatal(err)
			}
			arts := filepath.Join(dir, "run-01")
			env := map[string]string{
				"BENCH_ARTIFACTS": arts,
				"BENCH_ARM":       "jai_faust",
				"BENCH_REPO":      dir,
				"PI_BIN":          piBin,
			}
			cfg, err := prepare(func(k string) string { return env[k] })
			if err != nil {
				t.Fatalf("prepare: %v", err)
			}
			code := execute(cfg, "do the thing")
			raw, err := os.ReadFile(filepath.Join(arts, "run.json"))
			if err != nil {
				t.Fatalf("read run.json: %v", err)
			}
			var meta struct {
				ExitCode    int    `json:"exit_code"`
				WrapperExit int    `json:"wrapper_exit"`
				Error       string `json:"error"`
				Stream      struct {
					Events   int   `json:"events"`
					Bytes    int64 `json:"bytes"`
					Complete bool  `json:"complete"`
				} `json:"stream"`
			}
			if err := json.Unmarshal(raw, &meta); err != nil {
				t.Fatalf("parse run.json: %v", err)
			}
			if meta.ExitCode != 0 {
				t.Errorf("exit_code = %d, want the child's 0: that is exactly the field that made the empty run look clean", meta.ExitCode)
			}
			if meta.Stream.Events != tc.wantEvents {
				t.Errorf("stream.events = %d, want %d", meta.Stream.Events, tc.wantEvents)
			}
			if meta.Stream.Complete != tc.wantCompl {
				t.Errorf("stream.complete = %v, want %v", meta.Stream.Complete, tc.wantCompl)
			}
			if tc.wantCompl {
				if meta.Error != "" {
					t.Errorf("error = %q, want none for a complete stream", meta.Error)
				}
				if meta.WrapperExit != 0 || code != 0 {
					t.Errorf("wrapper exit = %d (run.json %d), want 0", code, meta.WrapperExit)
				}
				return
			}
			if meta.Error == "" {
				t.Fatal("run.json carries no error for a run that produced nothing")
			}
			if !strings.Contains(meta.Error, tc.wantError) {
				t.Errorf("error %q does not name %q", meta.Error, tc.wantError)
			}
			if tc.name == "a child that writes nothing but complains on stderr" {
				if !strings.Contains(meta.Error, "model server is not reachable") {
					t.Errorf("error %q does not carry the child's stderr tail: the next batch must be able to answer why nothing was produced", meta.Error)
				}
			}
			if meta.WrapperExit == 0 || code == 0 {
				t.Errorf("wrapper exit = %d (run.json %d), want non-zero for a failed run", code, meta.WrapperExit)
			}
		})
	}
}

// TestTailBufferKeepsTheEndOfTheDiagnostic pins the bounded capture: the end of
// a child's diagnostics is the part that says what went wrong.
func TestTailBufferKeepsTheEndOfTheDiagnostic(t *testing.T) {
	buf := &tailBuffer{limit: 8}
	if _, err := buf.Write([]byte("0123456789abcdef")); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "89abcdef"; got != want {
		t.Errorf("tail = %q, want %q", got, want)
	}
	if got := tailString("abcdefghij", 4); got != "...ghij" {
		t.Errorf("tailString = %q, want %q", got, "...ghij")
	}
	if got := tailString("short", 10); got != "short" {
		t.Errorf("tailString(short) = %q, want the whole string", got)
	}
}
