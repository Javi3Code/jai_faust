package cli

// Unit tests for the `check` remediation hints (checkNext), the faust-check-next
// unit: the registration hint (exit 3) must name BOTH honest continuations —
// after editing files, `jai_faust check`; on the unchanged tree,
// `jai_faust check --remeasure` — instead of inviting a plain re-run that lands on
// the replay (exit 4, S25.2: a replay is not a green).
//
// The replay and failure hints are pinned unchanged beside them: only the
// registration envelope moves (faust-check-next S1/S2).

import (
	"strings"
	"testing"
)

// TestCheckNextRegistrationNamesBothContinuations: the registration hint names
// both continuations — the edited path and the unchanged-tree path — without
// ever claiming a verdict was compared (the registration run compared
// nothing, S25.9).
func TestCheckNextRegistrationNamesBothContinuations(t *testing.T) {
	next := checkNext(3, checkBaseRecordedNow)
	if len(next) != 1 {
		t.Fatalf("registration next = %v, want exactly one entry", next)
	}
	entry := next[0]
	if entry.By != "agent" {
		t.Fatalf("registration next entry by = %q, want agent", entry.By)
	}
	if entry.Command == nil || *entry.Command != "jai_faust check" {
		t.Fatalf("registration next command = %v, want `jai_faust check`", entry.Command)
	}
	desc := entry.Description
	for _, want := range []string{
		"a base is now recorded for this identity",
		"after editing files",
		"`jai_faust check`",
		"unchanged tree",
		"`jai_faust check --remeasure`",
		"verdict",
	} {
		if !strings.Contains(desc, want) {
			t.Fatalf("registration next description = %q, want it to name %q", desc, want)
		}
	}
	if strings.Contains(desc, "compared") {
		t.Fatalf("registration next description claims a comparison: %q", desc)
	}
}

// TestCheckNextReplayHintUnchanged: the replay hint is untouched by the
// faust-check-next unit — it already offers the way out of the replay.
func TestCheckNextReplayHintUnchanged(t *testing.T) {
	next := checkNext(4, checkBaseReplayed)
	if len(next) != 1 {
		t.Fatalf("replay next = %v, want exactly one entry", next)
	}
	entry := next[0]
	if entry.By != "agent" {
		t.Fatalf("replay next entry by = %q, want agent", entry.By)
	}
	if entry.Command == nil || *entry.Command != "jai_faust check --remeasure" {
		t.Fatalf("replay next command = %v, want `jai_faust check --remeasure`", entry.Command)
	}
	const want = "nothing was measured now: --remeasure measures the declared checks against the recorded base instead of replaying the record"
	if entry.Description != want {
		t.Fatalf("replay next description = %q, want it unchanged: %q", entry.Description, want)
	}
}

// TestCheckNextFailureHintUnchanged: the exit-4 failure hint is untouched —
// it names the JSON re-run after the next edit, never a plain repeat.
func TestCheckNextFailureHintUnchanged(t *testing.T) {
	next := checkNext(4, checkBaseCompared)
	if len(next) != 1 {
		t.Fatalf("failure next = %v, want exactly one entry", next)
	}
	entry := next[0]
	if entry.Command == nil || *entry.Command != "jai_faust check --json" {
		t.Fatalf("failure next command = %v, want `jai_faust check --json`", entry.Command)
	}
	const want = "re-run check after the next edit to see whether the failure moved"
	if entry.Description != want {
		t.Fatalf("failure next description = %q, want it unchanged: %q", entry.Description, want)
	}
}
