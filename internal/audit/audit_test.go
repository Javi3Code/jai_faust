package audit

// Unit tests of the append-only JSONL audit log (U3 of
// odd/tasks/faust-backlog-sweep.md, S2): one event per line, valid JSON with
// a stable field order, the sha256 fingerprint of the exact command line
// (never the command line itself — no secrets in clear), deterministic
// on-write rotation at the size threshold that keeps K generations and is
// idempotent (a second run at the same size does not rotate again), and an
// error (never a panic, never a verdict change) when the state dir is
// unwritable — the caller warns on stderr and keeps the verdict.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// knownSHA256 pins the fingerprint of the exact strings the CLI tests feed,
// computed independently (shasum -a 256) so the test does not re-implement
// the hash to agree with itself.
const (
	shaEmpty   = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	shaGoTest  = "1bb497e3e13a1105cf24e3359fa3ef75de08b66ff8a2839cd7f9ea97824d9eb3"
	shaNotJSON = "0c21a879c732a67910d80988df4919d794f6a070aab610ef865032a28046b021"
)

func testEvent(decision string, exitCode int) Event {
	return Event{
		Timestamp: "2026-12-22T00:00:00Z",
		Stage:     "pre-tool",
		Decision:  decision,
		CmdSHA256: shaGoTest,
		Rules:     []string{},
		Reasons:   []string{},
		ErrorCode: "",
		ExitCode:  exitCode,
	}
}

// ---- fingerprint: sha256 of the exact command line -------------------------

func TestFingerprintIsSHA256OfExactCommandLine(t *testing.T) {
	if got := Fingerprint(""); got != shaEmpty {
		t.Errorf("Fingerprint(\"\") = %s, want %s", got, shaEmpty)
	}
	if got := Fingerprint("go test ./..."); got != shaGoTest {
		t.Errorf("Fingerprint(\"go test ./...\") = %s, want %s", got, shaGoTest)
	}
	if got := Fingerprint("not-json"); got != shaNotJSON {
		t.Errorf("Fingerprint(\"not-json\") = %s, want %s", got, shaNotJSON)
	}
	// The fingerprint is of the EXACT bytes: a trailing space is a different
	// command line and must fingerprint differently.
	if Fingerprint("go test ./...") == Fingerprint("go test ./... ") {
		t.Error("fingerprint must depend on the exact command line, including trailing whitespace")
	}
}

// ---- append: one event per call, valid JSON, stable field order ------------

func TestAppendWritesOneEventPerCallWithStableFieldOrder(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	if err := a.Append(testEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	ev := testEvent("deny", 5)
	ev.Rules = []string{"deny_commands[0]"}
	ev.Reasons = []string{"this command is denied by boundaries.deny_commands[0]; ask the repo owner or use an allowed command"}
	ev.ErrorCode = "guard_violations"
	if err := a.Append(ev); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("audit file has %d lines, want 2 (one event per append):\n%s", len(lines), raw)
	}

	wantOrder := []string{"ts", "stage", "decision", "cmd_sha256", "rules", "reasons", "error_code", "exit_code"}
	// The additive hash-chain tail field (prev_sha256) appends at the END
	// only: the chain head (line 0) carries the pre-chain order unchanged,
	// every later event carries prev_sha256 as its last key.
	wantOrderChained := append(append([]string{}, wantOrder...), "prev_sha256")
	for i, line := range lines {
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Fatalf("line %d is not valid JSON: %v\n%s", i, err, line)
		}
		// Stable field order: decode the raw line and collect the keys in
		// wire order.
		dec := json.NewDecoder(strings.NewReader(line))
		if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
			t.Fatalf("line %d does not start an object: %v", i, err)
		}
		var keys []string
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				t.Fatal(err)
			}
			keys = append(keys, tok.(string))
			var v any
			if err := dec.Decode(&v); err != nil {
				t.Fatal(err)
			}
		}
		want := wantOrder
		if i > 0 {
			want = wantOrderChained
		}
		if strings.Join(keys, ",") != strings.Join(want, ",") {
			t.Errorf("line %d field order = %v, want %v", i, keys, want)
		}
	}

	// Values round-trip: the allow event and the deny event carry their
	// verdict fields; rules/reasons are arrays, never null.
	var first, second map[string]any
	json.Unmarshal([]byte(lines[0]), &first)
	json.Unmarshal([]byte(lines[1]), &second)
	if first["decision"] != "allow" || first["exit_code"] != float64(0) || first["error_code"] != "" {
		t.Errorf("first event wrong: %v", first)
	}
	if first["rules"] == nil || first["reasons"] == nil {
		t.Errorf("rules/reasons must be arrays, never null: %v", first)
	}
	if second["decision"] != "deny" || second["exit_code"] != float64(5) || second["error_code"] != "guard_violations" {
		t.Errorf("second event wrong: %v", second)
	}
	if second["cmd_sha256"] != shaGoTest {
		t.Errorf("cmd_sha256 = %v, want the fingerprint %s", second["cmd_sha256"], shaGoTest)
	}
}

// ---- rotation: threshold, K generations, idempotent second run -------------

func TestRotationAtThresholdAndIdempotentSecondRun(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	a.MaxBytes = 500 // each event line is ~201 bytes
	a.Keep = 3

	// Events 1-3 land in the live file (402 bytes, still under the
	// threshold when each is checked).
	for i := 0; i < 3; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "audit-1.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("audit-1.jsonl must not exist before the threshold is reached (err = %v)", err)
	}
	// Event 4 sees the live file at 603 bytes >= 500: it rotates first.
	if err := a.Append(testEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	rotated, err := os.ReadFile(filepath.Join(dir, "audit-1.jsonl"))
	if err != nil {
		t.Fatalf("audit-1.jsonl must exist after rotation: %v", err)
	}
	if n := len(strings.Split(strings.TrimSuffix(string(rotated), "\n"), "\n")); n != 3 {
		t.Errorf("rotated generation holds %d events, want 3", n)
	}
	live, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Split(strings.TrimSuffix(string(live), "\n"), "\n")); n != 1 {
		t.Errorf("live file holds %d events after rotation, want 1", n)
	}

	// Idempotence: a second run at the same size does not rotate again —
	// the live file is back under the threshold, so no new generation
	// appears.
	if err := a.Append(testEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "audit-2.jsonl")); !os.IsNotExist(err) {
		t.Errorf("a second run at the same size must not rotate again (audit-2.jsonl exists, err = %v)", err)
	}
	live, _ = os.ReadFile(filepath.Join(dir, FileName))
	if n := len(strings.Split(strings.TrimSuffix(string(live), "\n"), "\n")); n != 2 {
		t.Errorf("live file holds %d events, want 2", n)
	}
}

func TestRotationKeepsKGenerations(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	a.MaxBytes = 200 // every event (~201 bytes) puts the live file over the cap
	a.Keep = 2

	// Five appends force three rotations (events 2, 4 and 5 each rotate).
	for i := 0; i < 5; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	for _, gen := range []string{"audit-1.jsonl", "audit-2.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, gen)); err != nil {
			t.Errorf("%s must exist (Keep = 2 generations): %v", gen, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "audit-3.jsonl")); !os.IsNotExist(err) {
		t.Errorf("audit-3.jsonl must not exist: only K = 2 generations are kept (err = %v)", err)
	}
}

// ---- fail-open: an unwritable state dir is an error, never a panic ---------

func TestAppendToUnwritableDirReturnsError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New(filepath.Join(blocker, "state"))
	if err := a.Append(testEvent("allow", 0)); err == nil {
		t.Error("Append into an unwritable dir must return an error (the caller warns and keeps the verdict)")
	}
}

// ---- U6 execution events: same file, same rotation, same fail-open --------

func testExecutionEvent() ExecutionEvent {
	return ExecutionEvent{
		Kind:        "execution",
		Timestamp:   "2026-12-22T00:00:00Z",
		Command:     "memory put",
		Capability:  "memory/file",
		Fingerprint: "sha256:" + shaGoTest,
		Verdict:     "0",
		GrantState:  "granted",
	}
}

func TestAppendExecutionWritesOneEventWithStableFieldOrder(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	if err := a.AppendExecution(testExecutionEvent()); err != nil {
		t.Fatal(err)
	}
	// An event with no grant state (the gate did not run): grant_state is
	// omitted, never null.
	noState := testExecutionEvent()
	noState.GrantState = ""
	if err := a.AppendExecution(noState); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("audit file has %d lines, want 2 (one event per append):\n%s", len(lines), raw)
	}

	wantOrder := []string{"kind", "ts", "command", "capability", "fingerprint", "verdict", "grant_state"}
	dec := json.NewDecoder(strings.NewReader(lines[0]))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("line 0 does not start an object: %v", err)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(keys, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("line 0 field order = %v, want %v", keys, wantOrder)
	}

	var first, second map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if first["kind"] != "execution" || first["command"] != "memory put" || first["capability"] != "memory/file" {
		t.Errorf("first event wrong: %v", first)
	}
	if first["verdict"] != "0" || first["grant_state"] != "granted" {
		t.Errorf("first event verdict/grant_state wrong: %v", first)
	}
	if _, ok := second["grant_state"]; ok {
		t.Errorf("grant_state must be omitted when the gate did not run, never null: %v", second)
	}
}

// ---- F2: an empty fingerprint is omitted, never an empty string ------------
//
// The launch fail-safe path (resolveAgentCapability failure) appends an
// execution event with no capability document resolved: the fingerprint field
// is omitempty, so that event omits it instead of writing "". Every other
// event keeps its fingerprint.

func TestAppendExecutionOmitsEmptyFingerprint(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	noFP := testExecutionEvent()
	noFP.Fingerprint = ""
	if err := a.AppendExecution(noFP); err != nil {
		t.Fatal(err)
	}
	if err := a.AppendExecution(testExecutionEvent()); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("audit file has %d lines, want 2:\n%s", len(lines), raw)
	}
	var first, second map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &second); err != nil {
		t.Fatal(err)
	}
	if _, ok := first["fingerprint"]; ok {
		t.Errorf("fingerprint must be omitted when no capability document resolved, never an empty string: %v", first)
	}
	if second["fingerprint"] != "sha256:"+shaGoTest {
		t.Errorf("every other event keeps its fingerprint: %v", second)
	}
}

func TestExecutionAndPreToolEventsShareOneFileAndRotation(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	// Event lines are 201 bytes (the chain head) to 305 bytes (a chained
	// execution event): 700 bytes forces exactly one rotation after the
	// third event.
	a.MaxBytes = 700
	a.Keep = 2

	// Pre-tool and execution events interleave in the SAME file and count
	// together toward the rotation threshold.
	for i := 0; i < 2; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
		if err := a.AppendExecution(testExecutionEvent()); err != nil {
			t.Fatal(err)
		}
	}
	// The 4th append sees the live file over the threshold (785 bytes >= 700)
	// and rotates first: the rotated generation holds the first 3 events, the
	// live file the 4th; the 5th append lands in the live file.
	if err := a.AppendExecution(testExecutionEvent()); err != nil {
		t.Fatal(err)
	}
	rotated, err := os.ReadFile(filepath.Join(dir, "audit-1.jsonl"))
	if err != nil {
		t.Fatalf("audit-1.jsonl must exist after rotation: %v", err)
	}
	if n := len(strings.Split(strings.TrimSuffix(string(rotated), "\n"), "\n")); n != 3 {
		t.Errorf("rotated generation holds %d events, want 3 (both kinds share the rotation)", n)
	}
	live, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Split(strings.TrimSuffix(string(live), "\n"), "\n")); n != 2 {
		t.Errorf("live file holds %d events after rotation, want 2", n)
	}
	// Both kinds are present in the rotated generation, distinguished by the
	// kind field (execution events carry it; pre-tool events carry stage):
	// the two kinds share the file and the rotation.
	if !strings.Contains(string(rotated), `"kind":"execution"`) {
		t.Error("rotated generation must carry execution events: " + string(rotated))
	}
	if !strings.Contains(string(rotated), `"stage":"pre-tool"`) {
		t.Error("rotated generation must carry pre-tool events: " + string(rotated))
	}
}

func TestAppendExecutionToUnwritableDirReturnsError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := New(filepath.Join(blocker, "state"))
	if err := a.AppendExecution(testExecutionEvent()); err == nil {
		t.Error("AppendExecution into an unwritable dir must return an error (the caller warns and keeps the verdict)")
	}
}

func TestDefaultNumbersAreDocumented(t *testing.T) {
	// The documented rotation numbers (SPEC §8.7): 1 MiB per generation,
	// 5 generations kept.
	if MaxBytes != 1<<20 {
		t.Errorf("MaxBytes = %d, want 1 MiB (1048576)", MaxBytes)
	}
	if Keep != 5 {
		t.Errorf("Keep = %d, want 5", Keep)
	}
	if FileName != "audit.jsonl" {
		t.Errorf("FileName = %q, want audit.jsonl", FileName)
	}
}
