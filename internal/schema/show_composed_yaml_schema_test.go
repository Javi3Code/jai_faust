package schema

// Tests for the show command's flag mirror (faust-review-consolidation T7/S4):
// SPEC §4.3 documents `show --composed-yaml`, so the served command tree must
// list it too — `schema --json` and §4.3 must not disagree. The test pins the
// full show flag set in BOTH directions: forward, every flag §4.3 documents
// for show is present in the served registry (--composed-yaml included);
// reverse, every flag the served registry lists is documented in §4.3, so an
// extra/undocumented served flag fails here instead of diverging silently.
// The list below is the mirror contract and must accurately reflect §4.3.

import "testing"

// showFlags43 is the show flag set SPEC §4.3 documents for the show command,
// in the §4.3 table's order. The served command tree must carry every one,
// and must carry no flag §4.3 does not document.
var showFlags43 = []string{
	"--profile <name>",
	"--json",
	"--field <path>",
	"--section <name>",
	"--agents-md",
	"--task <s>",
	"--routes",
	"--mode <pointer|compiled>",
	"--cost",
	"--toolkit",
	"--composed-yaml",
}

// TestCommandTreeShowComposedYAMLFlag: the served schema lists
// --composed-yaml for show (the §4.3 mirror), alongside every other show flag
// §4.3 documents.
func TestCommandTreeShowComposedYAMLFlag(t *testing.T) {
	doc := Build()
	var show *Command
	for i := range doc.Commands {
		if doc.Commands[i].Name == "show" {
			show = &doc.Commands[i]
		}
	}
	if show == nil {
		t.Fatal("show command missing")
	}
	for _, want := range showFlags43 {
		found := false
		for _, f := range show.Flags {
			if f == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("show flags must document %s (SPEC §4.3 mirror): %v", want, show.Flags)
		}
	}
	// Reverse drift guard: every flag the served registry lists must be
	// documented in §4.3 — an extra/undocumented served flag fails here.
	for _, f := range show.Flags {
		found := false
		for _, want := range showFlags43 {
			if f == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("served show flag %s is not documented in SPEC §4.3 (reverse drift): %v", f, showFlags43)
		}
	}
}
