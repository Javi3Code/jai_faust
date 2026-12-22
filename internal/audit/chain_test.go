package audit

// Tests for the additive hash chain (audit priority 3): every event carries,
// as a TAIL field (prev_sha256, omitempty), the sha256 of the previous
// event's serialized form — the exact JSON line bytes as written, without the
// trailing newline — so an external reader can detect tampering. The chain is
// strictly additive and backward-compatible: events without the field (logs
// written before the chain existed) remain valid, the first event of a fresh
// log carries no prev, and the chain continues across rotations (the prev is
// taken from the last line of the live file BEFORE the rotation, so the first
// event of a new generation links to the last event of the previous one).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// knownLineSHA256 pins the digest of a fixed line, computed independently
// (shasum -a 256) so the test does not re-implement the hash to agree with
// itself.
const (
	knownLineSHA256  = "015abd7f5cc57a2dd94b7590f04ad8084273905ee33ec5cebeae62276a97f862" // {"a":1}
	knownLine2SHA256 = "1580d24dd61eb58f9cf1b47f5708d943a1eab0dcc34702bb084ee89181651e20" // {"ts":"x"}
)

// readAuditLines returns the raw lines of the live audit file (no trailing
// newlines), one per event.
func readAuditLines(t *testing.T, dir string) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatalf("audit log not written: %v", err)
	}
	text := strings.TrimSuffix(string(raw), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// wireKeys returns the JSON keys of one line in wire order.
func wireKeys(t *testing.T, line string) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(line))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("line does not start an object: %v\n%s", err, line)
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
	return keys
}

// ---- ChainDigest: sha256 of the exact line bytes ----------------------------

func TestChainDigestIsSHA256OfTheLineBytes(t *testing.T) {
	if got := ChainDigest([]byte(`{"a":1}`)); got != knownLineSHA256 {
		t.Errorf("ChainDigest({\"a\":1}) = %s, want %s", got, knownLineSHA256)
	}
	if got := ChainDigest([]byte(`{"ts":"x"}`)); got != knownLine2SHA256 {
		t.Errorf("ChainDigest({\"ts\":\"x\"}) = %s, want %s", got, knownLine2SHA256)
	}
	// The digest is of the EXACT bytes: a trailing newline is a different
	// serialized form and must digest differently.
	if ChainDigest([]byte(`{"a":1}`)) == ChainDigest([]byte("{\"a\":1}\n")) {
		t.Error("ChainDigest must depend on the exact line bytes, including a trailing newline")
	}
}

// ---- the chain links each event to the previous one --------------------------

func TestChainFirstEventCarriesNoPrev(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	if err := a.Append(testEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	lines := readAuditLines(t, dir)
	if len(lines) != 1 {
		t.Fatalf("audit file has %d lines, want 1", len(lines))
	}
	keys := wireKeys(t, lines[0])
	for _, k := range keys {
		if k == "prev_sha256" {
			t.Errorf("the first event of a fresh log must carry no prev_sha256 (no predecessor): %v", keys)
		}
	}
	if err := VerifyChain(lines); err != nil {
		t.Errorf("VerifyChain on a single-event log must hold: %v", err)
	}
}

func TestChainLinksEachEventToThePreviousSerializedForm(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	for i := 0; i < 3; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	lines := readAuditLines(t, dir)
	if len(lines) != 3 {
		t.Fatalf("audit file has %d lines, want 3", len(lines))
	}
	// The documented wire order with the chain tail: the pre-existing fields
	// keep their order and names, prev_sha256 is appended at the END only.
	wantOrder := []string{"ts", "stage", "decision", "cmd_sha256", "rules", "reasons", "error_code", "exit_code", "prev_sha256"}
	for i, line := range lines {
		keys := wireKeys(t, line)
		want := wantOrder
		if i == 0 {
			// The chain head carries no prev: the wire order is the
			// pre-chain order, unchanged.
			want = wantOrder[:len(wantOrder)-1]
		}
		if strings.Join(keys, ",") != strings.Join(want, ",") {
			t.Errorf("event %d field order = %v, want %v", i, keys, want)
		}
	}
	// The first event carries no prev; every later event carries the digest
	// of the serialized form of the event before it.
	for i := 1; i < len(lines); i++ {
		var doc map[string]any
		if err := json.Unmarshal([]byte(lines[i]), &doc); err != nil {
			t.Fatal(err)
		}
		prev, present := doc["prev_sha256"]
		if !present {
			t.Fatalf("event %d must carry prev_sha256 (a predecessor exists): %v", i, doc)
		}
		if want := ChainDigest([]byte(lines[i-1])); prev != want {
			t.Errorf("event %d prev_sha256 = %v, want the digest of the previous line %s", i, prev, want)
		}
	}
	if err := VerifyChain(lines); err != nil {
		t.Errorf("VerifyChain on a freshly written log must hold: %v", err)
	}
}

func TestChainLinksExecutionEventsToo(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	if err := a.Append(testEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	if err := a.AppendExecution(testExecutionEvent()); err != nil {
		t.Fatal(err)
	}
	lines := readAuditLines(t, dir)
	if len(lines) != 2 {
		t.Fatalf("audit file has %d lines, want 2", len(lines))
	}
	// The execution event's wire order: the pre-existing fields unchanged,
	// prev_sha256 appended at the end.
	wantOrder := []string{"kind", "ts", "command", "capability", "fingerprint", "verdict", "grant_state", "prev_sha256"}
	if keys := wireKeys(t, lines[1]); strings.Join(keys, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("execution event field order = %v, want %v", keys, wantOrder)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["prev_sha256"] != ChainDigest([]byte(lines[0])) {
		t.Errorf("execution event prev_sha256 = %v, want the digest of the pre-tool event line", doc["prev_sha256"])
	}
	if err := VerifyChain(lines); err != nil {
		t.Errorf("VerifyChain over a mixed-kind log must hold: %v", err)
	}
}

// ---- tamper detection ---------------------------------------------------------

func TestChainDetectsATamperedEvent(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	for i := 0; i < 3; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	lines := readAuditLines(t, dir)
	if err := VerifyChain(lines); err != nil {
		t.Fatalf("VerifyChain must hold on the untouched log: %v", err)
	}
	// Tamper: flip the decision of the MIDDLE event (still valid JSON, one
	// field changed). The next event's prev_sha256 no longer matches.
	tampered := strings.Replace(lines[1], `"decision":"allow"`, `"decision":"deny"`, 1)
	if tampered == lines[1] {
		t.Fatal("tamper did not change the line")
	}
	lines[1] = tampered
	err := VerifyChain(lines)
	if err == nil {
		t.Fatal("VerifyChain must detect a tampered event")
	}
	if !strings.Contains(err.Error(), "2") {
		t.Errorf("the error must name the broken link (event 2): %v", err)
	}
}

func TestChainDetectsARemovedEvent(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	for i := 0; i < 3; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	lines := readAuditLines(t, dir)
	// Remove the middle event: the third event's prev_sha256 now points at a
	// line that is gone — the digest of the first line does not match.
	spliced := append([]string{}, lines[0], lines[2])
	if err := VerifyChain(spliced); err == nil {
		t.Fatal("VerifyChain must detect a removed event")
	}
}

func TestChainDetectsReorderedEvents(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	for i := 0; i < 3; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	lines := readAuditLines(t, dir)
	swapped := append([]string{}, lines[1], lines[0], lines[2])
	if err := VerifyChain(swapped); err == nil {
		t.Fatal("VerifyChain must detect reordered events")
	}
}

// ---- backward compatibility: old events without the field stay valid ----------

func TestChainOldEventsWithoutTheFieldStayValid(t *testing.T) {
	dir := t.TempDir()
	// A log written before the chain existed: plain event lines with no
	// prev_sha256, exactly the pre-chain wire shape.
	oldLines := []string{
		`{"ts":"2026-12-22T00:00:00Z","stage":"pre-tool","decision":"allow","cmd_sha256":"` + shaGoTest + `","rules":[],"reasons":[],"error_code":"","exit_code":0}`,
		`{"ts":"2026-12-22T00:00:01Z","stage":"pre-tool","decision":"deny","cmd_sha256":"` + shaGoTest + `","rules":["deny_commands[0]"],"reasons":["denied"],"error_code":"guard_violations","exit_code":5}`,
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(strings.Join(oldLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An old log verifies clean: every event carries no prev, so no link is
	// constrained.
	if err := VerifyChain(oldLines); err != nil {
		t.Fatalf("a pre-chain log must verify clean: %v", err)
	}
	// A new event appended to the old log chains onto the last old line: the
	// chain starts at the first event that carries the field.
	a := New(dir)
	if err := a.Append(testEvent("allow", 0)); err != nil {
		t.Fatal(err)
	}
	lines := readAuditLines(t, dir)
	if len(lines) != 3 {
		t.Fatalf("audit file has %d lines, want 3", len(lines))
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(lines[2]), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["prev_sha256"] != ChainDigest([]byte(oldLines[1])) {
		t.Errorf("the first chained event must link to the last old event: %v", doc["prev_sha256"])
	}
	if err := VerifyChain(lines); err != nil {
		t.Fatalf("a mixed old/new log must verify clean: %v", err)
	}
}

// ---- the chain continues across rotations --------------------------------------

func TestChainContinuesAcrossRotation(t *testing.T) {
	dir := t.TempDir()
	a := New(dir)
	a.MaxBytes = 500 // lines are 201-279 bytes: the 4th append rotates
	a.Keep = 3
	// Five appends force exactly one rotation (the 4th append sees the live
	// file over the threshold): events 1-3 land in audit-1.jsonl, events 4-5
	// in the live file.
	for i := 0; i < 5; i++ {
		if err := a.Append(testEvent("allow", 0)); err != nil {
			t.Fatal(err)
		}
	}
	rotated, err := os.ReadFile(filepath.Join(dir, "audit-1.jsonl"))
	if err != nil {
		t.Fatalf("audit-1.jsonl must exist after rotation: %v", err)
	}
	var seq []string
	seq = append(seq, strings.Split(strings.TrimSuffix(string(rotated), "\n"), "\n")...)
	live := readAuditLines(t, dir)
	seq = append(seq, live...)
	if len(seq) != 5 {
		t.Fatalf("full sequence has %d events, want 5", len(seq))
	}
	// The full sequence, oldest first, must verify: the first event of the
	// new generation links to the last event of the rotated one — the prev is
	// taken from the live file BEFORE the rotation.
	if err := VerifyChain(seq); err != nil {
		t.Errorf("the chain must continue across the rotation: %v", err)
	}
	// The first event of the live file (event 4) links to the last event of
	// the rotated generation (event 3).
	var doc map[string]any
	if err := json.Unmarshal([]byte(live[0]), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["prev_sha256"] != ChainDigest([]byte(seq[2])) {
		t.Errorf("the first event after rotation must link to the last rotated event: %v", doc["prev_sha256"])
	}
}
