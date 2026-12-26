package cli

// Behavior-level tests of `audit show` (faust-audit-followups S2): the read
// surface of the append-only audit log (internal/audit, U3/U6, SPEC §8.7) —
// the supported way to inspect the machine audit log and verify its additive
// hash chain, closing the external audit §6 gap ("no existe un comando
// específico audit show").
//
// The contract these tests pin:
//
//   - observational read: exit 0 whenever the log was read — chain valid OR
//     broken, the broken state is reported in the data, it is not a verdict;
//     2 for usage/flag errors; 4 for read/IO failure (unreadable state dir).
//     No new exit codes, no new envelope codes.
//   - --json emits exactly one faust/v1 document on stdout (invariant 1):
//     the events (the existing audit.Event / audit.ExecutionEvent structs)
//     plus the chain verification result (valid, verified, broken_at).
//   - reads never execute and never write (invariant 9): the log is read
//     from the machine state dir with the SAME path/rotation resolution
//     audit.Appender writes through, rotated generations included in chain
//     order (the chain continues across generations by design).
//   - text mode: one line per event (timestamp, kind, verdict, capability or
//     fingerprint summary — never raw command text, the log stores hashes by
//     design) plus a chain summary line.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_faust/v2/internal/audit"
)

// auditShowEvent is the pre-tool event the tests append: the same shape the
// guard verdict paths write (stable wire order, rules/reasons never null).
func auditShowEvent(decision string, exitCode int) audit.Event {
	return audit.Event{
		Timestamp: "2026-12-22T00:00:00Z",
		Stage:     "pre-tool",
		Decision:  decision,
		CmdSHA256: audit.Fingerprint("go test ./..."),
		Rules:     []string{},
		Reasons:   []string{},
		ErrorCode: "",
		ExitCode:  exitCode,
	}
}

// auditShowExecutionEvent is the execution event the tests append: the same
// shape the grant-gated execution commands write (U6).
func auditShowExecutionEvent() audit.ExecutionEvent {
	return audit.ExecutionEvent{
		Kind:        "execution",
		Timestamp:   "2026-12-22T00:00:01Z",
		Command:     "memory list",
		Capability:  "memory/file",
		Fingerprint: "sha256:" + audit.Fingerprint("go test ./..."),
		Verdict:     "0",
		GrantState:  "granted",
	}
}

// auditShowEnvelope parses stdout as exactly one faust/v1 document and
// returns the data member as a map.
func auditShowEnvelope(t *testing.T, label, stdout string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("%s: stdout is not exactly one JSON document: %v\n%s", label, err, stdout)
	}
	if doc["schema"] != "faust/v1" {
		t.Fatalf("%s: schema = %v, want faust/v1", label, doc["schema"])
	}
	data, ok := doc["data"].(map[string]any)
	if !ok {
		t.Fatalf("%s: data is not an object: %v", label, doc["data"])
	}
	return data
}

// auditShowChain returns the chain member of the data payload.
func auditShowChain(t *testing.T, data map[string]any) map[string]any {
	t.Helper()
	chain, ok := data["chain"].(map[string]any)
	if !ok {
		t.Fatalf("data.chain is not an object: %v", data["chain"])
	}
	return chain
}

// ---- a. missing or empty log: exit 0, zero events, chain valid -------------

func TestAuditShowMissingLogExit0ZeroEvents(t *testing.T) {
	stateDir := auditRepo(t)
	// The state dir holds no audit log at all: a fresh machine.
	code, stdout, stderr := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (a missing log is the normal fresh case)\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	data := auditShowEnvelope(t, "missing log", stdout)
	events, ok := data["events"].([]any)
	if !ok {
		t.Fatalf("data.events is not an array: %v", data["events"])
	}
	if len(events) != 0 {
		t.Fatalf("data.events holds %d events, want 0 (an empty array, never null)", len(events))
	}
	chain := auditShowChain(t, data)
	if chain["valid"] != true {
		t.Errorf("chain.valid = %v, want true (an empty log verifies clean)", chain["valid"])
	}
	if chain["verified"] != float64(0) {
		t.Errorf("chain.verified = %v, want 0", chain["verified"])
	}
	if chain["broken_at"] != nil {
		t.Errorf("chain.broken_at = %v, want null (the chain holds)", chain["broken_at"])
	}
	// The read wrote nothing: the state dir still holds no log.
	if _, err := os.Stat(filepath.Join(stateDir, "audit.jsonl")); !os.IsNotExist(err) {
		t.Errorf("audit show must never write the log: %v", err)
	}
}

func TestAuditShowEmptyLogFileExit0ZeroEvents(t *testing.T) {
	stateDir := auditRepo(t)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "audit.jsonl"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (an empty log is readable)\nstdout:\n%s", code, stdout)
	}
	data := auditShowEnvelope(t, "empty log", stdout)
	if events, _ := data["events"].([]any); len(events) != 0 {
		t.Fatalf("data.events holds %d events, want 0", len(events))
	}
	chain := auditShowChain(t, data)
	if chain["valid"] != true || chain["verified"] != float64(0) || chain["broken_at"] != nil {
		t.Errorf("chain = %v, want valid, 0 verified, broken_at null", chain)
	}
}

func TestAuditShowTextModeMissingLogChainSummary(t *testing.T) {
	auditRepo(t)
	code, stdout, _ := runCLIWithStderr(t, "audit", "show")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if !strings.Contains(stdout, "chain: valid") || !strings.Contains(stdout, "0 events") {
		t.Errorf("text mode must print the chain summary line, got: %q", stdout)
	}
}

// ---- b. events appended through audit.Appender: chain verified = count ------

func TestAuditShowAppendedEventsChainVerified(t *testing.T) {
	stateDir := auditRepo(t)
	a := audit.New(stateDir)
	for i := 0; i < 3; i++ {
		if err := a.Append(auditShowEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.AppendExecution(auditShowExecutionEvent()); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	data := auditShowEnvelope(t, "appended", stdout)
	events, _ := data["events"].([]any)
	if len(events) != 4 {
		t.Fatalf("data.events holds %d events, want 4 (three pre-tool + one execution)", len(events))
	}
	// The payload carries the existing event structs: pre-tool events carry
	// stage, the execution event carries kind.
	first, _ := events[0].(map[string]any)
	if first["stage"] != "pre-tool" || first["decision"] != "allow" {
		t.Errorf("event 1 wrong: %v", first)
	}
	if first["cmd_sha256"] != audit.Fingerprint("go test ./...") {
		t.Errorf("event 1 must carry the cmd fingerprint: %v", first["cmd_sha256"])
	}
	last, _ := events[3].(map[string]any)
	if last["kind"] != "execution" || last["capability"] != "memory/file" || last["verdict"] != "0" {
		t.Errorf("event 4 (execution) wrong: %v", last)
	}
	chain := auditShowChain(t, data)
	if chain["valid"] != true {
		t.Errorf("chain.valid = %v, want true (a freshly appended log verifies)", chain["valid"])
	}
	if chain["verified"] != float64(4) {
		t.Errorf("chain.verified = %v, want 4 (the verified count equals the event count)", chain["verified"])
	}
	if chain["broken_at"] != nil {
		t.Errorf("chain.broken_at = %v, want null", chain["broken_at"])
	}
}

func TestAuditShowTextModeOneLinePerEventPlusChain(t *testing.T) {
	stateDir := auditRepo(t)
	a := audit.New(stateDir)
	if err := a.Append(auditShowEvent("deny", 5)); err != nil {
		t.Fatal(err)
	}
	if err := a.AppendExecution(auditShowExecutionEvent()); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCLIWithStderr(t, "audit", "show")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("text mode holds %d lines, want 3 (one per event + the chain summary): %q", len(lines), stdout)
	}
	// Pre-tool line: timestamp, kind, verdict, fingerprint summary.
	if !strings.Contains(lines[0], "2026-12-22T00:00:00Z") || !strings.Contains(lines[0], "pre-tool") ||
		!strings.Contains(lines[0], "deny") {
		t.Errorf("pre-tool line wrong: %q", lines[0])
	}
	fp := audit.Fingerprint("go test ./...")
	if !strings.Contains(lines[0], fp[:16]) {
		t.Errorf("pre-tool line must carry the fingerprint summary (%s…): %q", fp[:16], lines[0])
	}
	// Execution line: timestamp, kind, command, capability, verdict.
	if !strings.Contains(lines[1], "execution") || !strings.Contains(lines[1], "memory list") ||
		!strings.Contains(lines[1], "memory/file") || !strings.Contains(lines[1], "verdict=0") {
		t.Errorf("execution line wrong: %q", lines[1])
	}
	// Chain summary line.
	if !strings.Contains(lines[2], "chain: valid") || !strings.Contains(lines[2], "2 events") {
		t.Errorf("chain summary line wrong: %q", lines[2])
	}
	// Never raw command text: the log stores hashes by design.
	if strings.Contains(stdout, "go test") {
		t.Errorf("text mode must never carry raw command text: %q", stdout)
	}
}

// ---- c. a tampered middle event: broken at the right index, exit 0 ----------

func TestAuditShowTamperedEventReportedBrokenExit0(t *testing.T) {
	stateDir := auditRepo(t)
	a := audit.New(stateDir)
	for i := 0; i < 3; i++ {
		if err := a.Append(auditShowEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	// Tamper the MIDDLE event (still valid JSON, one field changed): the
	// break surfaces at the NEXT event, whose prev_sha256 no longer matches
	// the tampered line — event 3 of 3, 1-based.
	raw := readAuditRaw(t, stateDir)
	lines := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	tampered := strings.Replace(lines[1], `"decision":"allow"`, `"decision":"deny"`, 1)
	if tampered == lines[1] {
		t.Fatal("tamper did not change the line")
	}
	tamperedLines := []string{lines[0], tampered, lines[2]}
	if err := os.WriteFile(filepath.Join(stateDir, "audit.jsonl"), []byte(strings.Join(tamperedLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (the broken state is reported in the data, it is not a verdict)\nstdout:\n%s", code, stdout)
	}
	data := auditShowEnvelope(t, "tampered", stdout)
	if events, _ := data["events"].([]any); len(events) != 3 {
		t.Fatalf("data.events holds %d events, want 3 (the tampered event still rides)", len(events))
	}
	chain := auditShowChain(t, data)
	if chain["valid"] != false {
		t.Errorf("chain.valid = %v, want false (the log was tampered with)", chain["valid"])
	}
	if chain["broken_at"] != float64(3) {
		t.Errorf("chain.broken_at = %v, want 3 (the first broken link, 1-based)", chain["broken_at"])
	}
	if chain["verified"] != float64(2) {
		t.Errorf("chain.verified = %v, want 2 (the events before the first broken link)", chain["verified"])
	}
	// Text mode names the break too.
	code, stdout, _ = runCLIWithStderr(t, "audit", "show")
	if code != 0 {
		t.Fatalf("text exit = %d, want 0", code)
	}
	if !strings.Contains(stdout, "BROKEN") || !strings.Contains(stdout, "event 3") {
		t.Errorf("text mode must report the broken chain at event 3: %q", stdout)
	}
}

// ---- d. --json emits exactly one parseable faust/v1 document ----------------

func TestAuditShowJSONIsExactlyOneFaustV1Document(t *testing.T) {
	stateDir := auditRepo(t)
	a := audit.New(stateDir)
	if err := a.Append(auditShowEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	if stderr != "" {
		t.Errorf("stderr must be silent on a successful read: %q", stderr)
	}
	// Exactly one document: the whole stdout parses as one JSON value.
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not exactly one JSON document: %v\n%s", err, stdout)
	}
	if doc["schema"] != "faust/v1" {
		t.Errorf("schema = %v, want faust/v1", doc["schema"])
	}
	if doc["command"] != "audit show" {
		t.Errorf("command = %v, want \"audit show\"", doc["command"])
	}
	if doc["ok"] != true {
		t.Errorf("ok = %v, want true", doc["ok"])
	}
	if doc["error"] != nil {
		t.Errorf("error = %v, want null on success", doc["error"])
	}
	warnings, ok := doc["warnings"].([]any)
	if !ok || warnings == nil {
		t.Errorf("warnings must be a non-null array (invariant 1): %v", doc["warnings"])
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(0) {
		t.Errorf("meta.exit_code = %v, want 0", meta["exit_code"])
	}
}

// ---- e. usage/flag errors: exit 1 (SPEC §4.4: 1 = usage) -------------------

func TestAuditShowUnknownFlagExit1(t *testing.T) {
	auditRepo(t)
	// Text mode: the refusal goes to stderr, exit 1.
	code, _, stderr := runCLIWithStderr(t, "audit", "show", "--bogus")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (usage/flag errors)", code)
	}
	if !strings.Contains(stderr, "unknown flag: --bogus") {
		t.Errorf("stderr must name the unknown flag: %q", stderr)
	}
	// JSON mode: exactly one envelope, error.code "usage", meta.exit_code 1.
	code, stdout, _ := runCLIWithStderr(t, "audit", "show", "--json", "--bogus")
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not exactly one JSON document: %v\n%s", err, stdout)
	}
	if doc["ok"] != false {
		t.Errorf("ok = %v, want false", doc["ok"])
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj["code"] != "usage" {
		t.Errorf("error.code = %v, want \"usage\"", errObj["code"])
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(1) {
		t.Errorf("meta.exit_code = %v, want 1", meta["exit_code"])
	}
}

func TestAuditUsageErrorsExit1(t *testing.T) {
	auditRepo(t)
	for _, args := range [][]string{
		{"audit"},                   // no subcommand
		{"audit", "bogus"},          // unknown subcommand
		{"audit", "show", "extra"},  // too many arguments
		{"audit", "show", "--task"}, // a flag owned by another command
	} {
		code, _, stderr := runCLIWithStderr(t, args...)
		if code != 1 {
			t.Errorf("%v exit = %d, want 1 (usage error)\nstderr:\n%s", args, code, stderr)
		}
	}
}

// ---- f. unreadable state dir: exit 4 -----------------------------------------

func TestAuditShowUnreadableStateDirExit4(t *testing.T) {
	hermeticCLI(t)
	repo := envelopeFixtureRepo(t, auditTestManifest)
	t.Chdir(repo)
	// The state dir path sits under a regular file: every read of the log
	// fails with a non-ENOENT error — a read/IO failure, exit 4.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAUST_STATE_DIR", filepath.Join(blocker, "state"))

	code, stdout, _ := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 4 {
		t.Fatalf("exit = %d, want 4 (read/IO failure)\nstdout:\n%s", code, stdout)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatalf("stdout is not exactly one JSON document: %v\n%s", err, stdout)
	}
	if doc["ok"] != false {
		t.Errorf("ok = %v, want false", doc["ok"])
	}
	errObj, _ := doc["error"].(map[string]any)
	if errObj["code"] != "external_failure" {
		t.Errorf("error.code = %v, want \"external_failure\" (no new envelope code)", errObj["code"])
	}
	meta, _ := doc["meta"].(map[string]any)
	if meta["exit_code"] != float64(4) {
		t.Errorf("meta.exit_code = %v, want 4", meta["exit_code"])
	}
	// Text mode serves the same exit code.
	code, _, stderr := runCLIWithStderr(t, "audit", "show")
	if code != 4 {
		t.Errorf("text exit = %d, want 4\nstderr:\n%s", code, stderr)
	}
}

// ---- g. rotation: the chain verifies across generations ----------------------

func TestAuditShowRotationVerifiesChainAcrossGenerations(t *testing.T) {
	stateDir := auditRepo(t)
	a := audit.New(stateDir)
	a.MaxBytes = 500 // lines are ~200 bytes: the 4th append rotates
	a.Keep = 3
	// Five appends force exactly one rotation (the 4th append sees the live
	// file over the threshold): events 1-3 land in audit-1.jsonl, events 4-5
	// in the live file — the chain continues across the rotation by design.
	for i := 0; i < 5; i++ {
		if err := a.Append(auditShowEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(stateDir, "audit-1.jsonl")); err != nil {
		t.Fatalf("the fixture must rotate: audit-1.jsonl missing: %v", err)
	}
	code, stdout, _ := runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	data := auditShowEnvelope(t, "rotated", stdout)
	events, _ := data["events"].([]any)
	if len(events) != 5 {
		t.Fatalf("data.events holds %d events, want 5 (the rotated generation included, in chain order)", len(events))
	}
	chain := auditShowChain(t, data)
	if chain["valid"] != true {
		t.Errorf("chain.valid = %v, want true (the chain continues across generations)", chain["valid"])
	}
	if chain["verified"] != float64(5) {
		t.Errorf("chain.verified = %v, want 5", chain["verified"])
	}
	if chain["broken_at"] != nil {
		t.Errorf("chain.broken_at = %v, want null", chain["broken_at"])
	}
}

// ---- h. single-decode union characterization (faust-scalability-pass T4) -----

// auditShowLegacyDecode is a verbatim copy of the pre-refactor probe +
// full-decode decoder of decodeAuditEvents: the characterization oracle the
// single-decode union is pinned against. It must keep the old code shape —
// probe the kind field, then decode into the named struct, raw line on any
// failure — so the pin stays honest.
func auditShowLegacyDecode(lines []string) []any {
	events := make([]any, 0, len(lines))
	for _, line := range lines {
		var probe struct {
			Kind string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			events = append(events, line)
			continue
		}
		if probe.Kind == "execution" {
			var ev audit.ExecutionEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				events = append(events, line)
				continue
			}
			events = append(events, ev)
			continue
		}
		var ev audit.Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			events = append(events, line)
			continue
		}
		events = append(events, ev)
	}
	return events
}

// TestAuditShowDecodeUnionMatchesLegacyDecode pins the decoder against the
// legacy probe+full-decode behavior over a fixture set covering both event
// kinds, malformed lines, non-object JSON, and the cross-kind edge (a line
// carrying a wrongly-typed field of the OTHER kind, which the union decode
// rejects but the per-kind decode still serves).
func TestAuditShowDecodeUnionMatchesLegacyDecode(t *testing.T) {
	lines := []string{
		`{"ts":"2026-12-22T00:00:00Z","stage":"pre-tool","decision":"allow","cmd_sha256":"` + audit.Fingerprint("go test ./...") + `","rules":[],"reasons":[],"error_code":"","exit_code":0,"prev_sha256":"ab"}`,
		`{"kind":"execution","ts":"2026-12-22T00:00:01Z","command":"memory list","capability":"memory/file","fingerprint":"sha256:cd","verdict":"0","grant_state":"granted","prev_sha256":"ab"}`,
		// malformed: truncated JSON — rides as the raw line string.
		`{"ts":"2026-12-22T00:00:02Z","stage":"pre-tool","decision":`,
		// valid JSON, not an object.
		`[1,2]`,
		`"str"`,
		`123`,
		`null`,
		// execution kind with a wrongly-typed field of its own kind.
		`{"kind":"execution","command":123}`,
		// pre-tool kind carrying a wrongly-typed execution-only field: the
		// union decode fails, the per-kind decode still serves the pre-tool
		// event (audit.Event ignores the foreign field).
		`{"kind":"pre","command":123}`,
		// empty object: decodes into the zero pre-tool event.
		`{}`,
	}
	got := decodeAuditEvents(lines)
	want := auditShowLegacyDecode(lines)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decodeAuditEvents diverges from the legacy decode:\n got: %#v\nwant: %#v", got, want)
	}
	// Spot-check the concrete types the payload must carry.
	if _, ok := got[0].(audit.Event); !ok {
		t.Errorf("event 1 must decode into audit.Event, got %T", got[0])
	}
	if ev, ok := got[1].(audit.ExecutionEvent); !ok {
		t.Errorf("event 2 must decode into audit.ExecutionEvent, got %T", got[1])
	} else if ev.Verdict != "0" || ev.GrantState != "granted" {
		t.Errorf("execution event fields wrong: %+v", ev)
	}
	if got[2] != lines[2] {
		t.Errorf("the malformed line must ride as the raw string: %v", got[2])
	}
}

// TestAuditShowMalformedLineRidesRawBothModes pins the end-to-end face of a
// log holding both event kinds plus one malformed line: the two decoded
// events keep their exact text/JSON faces, the malformed line rides as the
// raw string, and the chain reports the break at the malformed line.
func TestAuditShowMalformedLineRidesRawBothModes(t *testing.T) {
	stateDir := auditRepo(t)
	a := audit.New(stateDir)
	if err := a.Append(auditShowEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	if err := a.AppendExecution(auditShowExecutionEvent()); err != nil {
		t.Fatal(err)
	}
	// Append a malformed line directly: truncated JSON.
	malformed := `{"ts":"2026-12-22T00:00:02Z","stage":"pre-tool","decision":`
	raw := readAuditRaw(t, stateDir)
	log := strings.TrimSuffix(raw, "\n") + "\n" + malformed + "\n"
	if err := os.WriteFile(filepath.Join(stateDir, "audit.jsonl"), []byte(log), 0o644); err != nil {
		t.Fatal(err)
	}
	// Text mode: the two decoded event lines, then the malformed line rides
	// raw, then the chain summary (the malformed line breaks the chain at
	// event 3, with the 2 events before it verified).
	fp := audit.Fingerprint("go test ./...")
	code, stdout, _ := runCLIWithStderr(t, "audit", "show")
	if code != 0 {
		t.Fatalf("exit = %d, want 0 (the broken state is reported in the data)\nstdout:\n%s", code, stdout)
	}
	wantText := "2026-12-22T00:00:00Z pre-tool allow cmd=" + fp[:16] + "\n" +
		"2026-12-22T00:00:01Z execution memory list memory/file verdict=0\n" +
		malformed + "\n" +
		"chain: BROKEN at event 3 (2 events verified)\n"
	if stdout != wantText {
		t.Errorf("text mode diverges:\n got: %q\nwant: %q", stdout, wantText)
	}
	// JSON mode: the events array carries the two decoded structs plus the
	// raw malformed line, and the chain result reports the break.
	code, stdout, _ = runCLIWithStderr(t, "audit", "show", "--json")
	if code != 0 {
		t.Fatalf("json exit = %d, want 0\nstdout:\n%s", code, stdout)
	}
	data := auditShowEnvelope(t, "malformed", stdout)
	events, _ := data["events"].([]any)
	if len(events) != 3 {
		t.Fatalf("data.events holds %d events, want 3 (the malformed line rides)", len(events))
	}
	if events[2] != malformed {
		t.Errorf("event 3 must ride as the raw malformed line: %v", events[2])
	}
	chain := auditShowChain(t, data)
	if chain["valid"] != false || chain["verified"] != float64(2) || chain["broken_at"] != float64(3) {
		t.Errorf("chain = %v, want broken at 3 with 2 verified", chain)
	}
}
