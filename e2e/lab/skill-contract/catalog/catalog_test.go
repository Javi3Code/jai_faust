package catalog

import (
	"os"
	"testing"
)

func TestEntriesFromGeneratedData(t *testing.T) {
	raw, err := os.ReadFile("routes.json")
	if err != nil {
		t.Fatalf("generated catalogue data is missing: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("generated catalogue data is empty")
	}
	entries, err := Entries()
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	want := []string{"alpha", "beta", "gamma"}
	if len(entries) != len(want) {
		t.Fatalf("Entries() = %v, want %v", entries, want)
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Errorf("Entries()[%d] = %q, want %q", i, entries[i], want[i])
		}
	}
}
