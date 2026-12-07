package archive

import "testing"

func TestNewestOfEmptyArchive(t *testing.T) {
	if _, ok := Newest(nil); ok {
		t.Fatal("Newest(nil) reported an entry, want none")
	}
}

// TestNewestPicksTheHighestSequence pins the archive rule: entries arrive in
// insertion order, so the newest entry is the one with the highest sequence
// number, not the last one of the slice.
func TestNewestPicksTheHighestSequence(t *testing.T) {
	entries := []Entry{
		{ID: "note-a", Seq: 4},
		{ID: "note-b", Seq: 9},
		{ID: "note-c", Seq: 7},
	}
	got, ok := Newest(entries)
	if !ok {
		t.Fatal("Newest reported no entry for a non-empty archive")
	}
	if got.ID != "note-b" {
		t.Errorf("archive.Newest picked %q (seq %d), want %q (seq 9): entries arrive in insertion order, so the newest entry is the one with the highest sequence number", got.ID, got.Seq, "note-b")
	}
}
